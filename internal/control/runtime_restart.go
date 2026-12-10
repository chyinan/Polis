// pattern: Imperative Shell
package control

import (
	"context"
	"errors"
	"fmt"

	"polis/internal/core"
)

// maxRestartReceipts bounds the in-memory idempotency cache for restart requests.
const maxRestartReceipts = 256

// RestartRuntimeRequest is the body of the one-click runtime restart command.
type RestartRuntimeRequest struct {
	RequestID string `json:"requestId"`
}

// RuntimeRestartService restarts the worker runtime of one company.
type RuntimeRestartService interface {
	RestartRuntime(ctx context.Context, companyID, requestID string) (CommandReceipt, error)
}

// WorkerRestarter is an optional capability of a WorkerAdapter. Adapters that
// do not implement it report the restart as unverified.
type WorkerRestarter interface {
	Restart(ctx context.Context, companyID string) error
}

// RestartRuntime stops the company's employee sessions, rebuilds them from the
// current company settings and recomputes runtime readiness. The same
// requestId replays the original receipt without restarting again.
func (s *Service) RestartRuntime(ctx context.Context, companyID, requestID string) (CommandReceipt, error) {
	if !core.ValidID(companyID) {
		return CommandReceipt{}, core.Malformed
	}
	if err := validateRequestID(requestID); err != nil {
		return CommandReceipt{}, err
	}
	s.restartMu.Lock()
	defer s.restartMu.Unlock()
	key := companyID + "/" + requestID
	if receipt, ok := s.restarts[key]; ok {
		return receipt, nil
	}
	if s.worker == nil || s.runtime == nil {
		return CommandReceipt{}, errors.New("worker adapter is unavailable")
	}
	company, err := s.runtime.CompanyDetails(ctx, companyID)
	if err != nil {
		return CommandReceipt{}, err
	}
	if company.State == "archived" {
		return CommandReceipt{}, fmt.Errorf("%w: archived company cannot restart its runtime", core.Denied)
	}
	state := "unverified"
	if restarter, ok := s.worker.(WorkerRestarter); ok {
		if err = restarter.Restart(ctx, companyID); err != nil {
			return CommandReceipt{}, err
		}
		settings, settingsErr := s.GetRuntimeSettings(ctx, companyID)
		if settingsErr != nil {
			return CommandReceipt{}, settingsErr
		}
		state = restartResultState(settings.RuntimeReadiness)
	}
	receipt := commandReceiptForTarget("runtime.restart", requestID, "company", companyID, state)
	if s.restarts == nil || len(s.restarts) >= maxRestartReceipts {
		s.restarts = make(map[string]CommandReceipt)
	}
	s.restarts[key] = receipt
	return receipt, nil
}

// Restart stops every worker session of the company and re-dispatches the
// active mission from the company's current settings.
func (a *RealProviderWorkerAdapter) Restart(ctx context.Context, companyID string) error {
	a.dispatchMu.Lock()
	defer a.dispatchMu.Unlock()
	if err := a.stopWorkers(ctx, companyID+"/"); err != nil {
		return err
	}
	missionID, err := a.kernel.ActiveMissionID(ctx, companyID)
	if err != nil || missionID == "" {
		return err
	}
	if err = a.dispatchRoster(ctx, companyID, missionID); err != nil {
		return fmt.Errorf("runtime stopped; worker restart: %w", err)
	}
	return nil
}

// restartResultState maps a runtime readiness onto the company command states.
func restartResultState(readiness string) string {
	switch readiness {
	case "restart_required":
		return "restart_required"
	case "unavailable", "invalid", "missing":
		return "failed"
	}
	return "ready"
}

var _ RuntimeRestartService = (*Service)(nil)
var _ WorkerRestarter = (*RealProviderWorkerAdapter)(nil)
