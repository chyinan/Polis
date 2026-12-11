package control

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"polis/internal/core"
	"polis/internal/provider"
)

// RunMaintenanceDispatcher schedules only companies that opted in. The caller
// cancels and joins this loop before closing the worker adapter or database.
func (s *Service) RunMaintenanceDispatcher(ctx context.Context) {
	// Source trials can take minutes. Keep normal employee handoffs moving
	// independently and join both loops when the server stops.
	var reporting sync.WaitGroup
	reporting.Go(func() { s.runtime.RunNotificationDelivery(ctx) })
	if workers, ok := s.worker.(*RealProviderWorkerAdapter); ok {
		if workers.localCodex != nil {
			reporting.Go(func() {
				s.runtime.RunQQLiaisons(ctx, func(ctx context.Context, companyID, input string) (string, string, error) {
					// Use the company's saved model, as employees do through runtimeForCompany.
					config := *workers.localCodex
					company, err := s.runtime.CompanyDetails(ctx, companyID)
					if err != nil {
						return "", "", err
					}
					if company.RuntimeConfigured {
						if company.Provider != "codex" {
							return "", "", fmt.Errorf("QQ liaison requires the codex provider; company uses %q", company.Provider)
						}
						config.Model = company.Model
					}
					if config.Model == "" {
						return "", "", errors.New("QQ liaison model is not configured; save a Codex model in company runtime settings")
					}
					return provider.RouteQQ(ctx, config, input)
				})
			})
		}
		reporting.Go(func() { s.runPublisher(ctx) })
		reporting.Go(func() { runDispatchLoop(ctx, "employee handoffs", workers.dispatchReportingWork) })
		reporting.Go(func() {
			runDispatchLoop(ctx, "stop sweep", func(ctx context.Context) error {
				n, err := s.runtime.SweepAbandonedStops(ctx, workers.ownsSession)
				if n > 0 {
					slog.Warn("finalized abandoned worker stops", "count", n)
				}
				return err
			})
		})
	}
	runDispatchLoop(ctx, "maintenance", s.dispatchQueuedMaintenance)
	reporting.Wait()
}

func runDispatchLoop(ctx context.Context, queue string, dispatch func(context.Context) error) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	wasUnavailable := false
	for ctx.Err() == nil {
		err := dispatch(ctx)
		if err != nil && ctx.Err() == nil && !wasUnavailable {
			slog.Warn("dispatch queue will retry", "queue", queue)
		}
		wasUnavailable = err != nil
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) dispatchQueuedMaintenance(ctx context.Context) error {
	companies, err := s.runtime.ListMaintenanceAutomationCompanies(ctx)
	if err != nil {
		return err
	}
	var pollErr error
	for _, companyID := range companies {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err = s.dispatchCompanyMaintenance(ctx, companyID); err != nil {
			pollErr = errors.Join(pollErr, err)
		}
	}
	return pollErr
}

func (s *Service) dispatchCompanyMaintenance(ctx context.Context, companyID string) error {
	trial, err := s.runtime.ClaimEvolutionTrial(ctx, companyID)
	if err != nil {
		return err
	}
	if trial != nil {
		return s.trialEvolution(ctx, companyID, *trial)
	}
	claim, err := s.runtime.ClaimAutomaticMaintenance(ctx, companyID)
	if err != nil || claim == nil {
		return err
	}
	state, reason := "started", "started"
	if claim.HasPriorWorker {
		// Recovery can mark unfinished work ready again. Its durable worker
		// session still consumes this case's one automatic assignment.
		reason = "worker_already_started"
	} else {
		startCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		_, startErr := s.startMaintenance(startCtx, companyID, claim.CaseID, claim.RequestID, true)
		cancel()
		if ctx.Err() != nil {
			return ctx.Err()
		} // Resume the durable claim on restart.
		if startErr != nil {
			state, reason = automaticDispatchFailure(startErr)
		}
	}
	return s.runtime.FinishAutomaticMaintenance(ctx, companyID, *claim, state, reason)
}

// Only stable reason codes enter the company audit record. Provider and
// verifier errors can include process output and private local filenames.
func automaticDispatchFailure(err error) (string, string) {
	var conflict core.ConflictError
	if errors.As(err, &conflict) {
		switch conflict.CurrentState {
		case "occupied", "paused":
			return "deferred", conflict.CurrentState
		case "worker_unavailable", "provider_unavailable":
			return "failed", "provider_unavailable"
		case "verifier_unavailable", "trial_setup_unavailable", "manager_unavailable", "employee_unavailable":
			return "failed", conflict.CurrentState
		case "workspace_unavailable", "maintenance_unconfigured":
			return "failed", "repository_unavailable"
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "failed", "dispatch_timeout"
	}
	return "failed", "dispatch_failed"
}
