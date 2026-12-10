package control

import (
	"context"
	"errors"
	"os"
	"strings"

	"polis/internal/core"
	"polis/internal/kernel"
	"polis/internal/maintenance"
	"polis/internal/organization"
	"polis/internal/provider"
)

// An employee must be assigned to the mission. Their supervisor can be on
// standby: the reporting workflow wakes that supervisor for planning/review.
func (s *Service) repairEmployee(ctx context.Context, company kernel.CompanyDetails, engine maintenance.Engine, pinned string, managed bool) (string, error) {
	// Consider every eligible candidate before binding a single employee.
	members := missionMembers(company.Roster, true, pinned)
	if len(members) == 0 {
		return "", core.ConflictError{Reason: "请在员工编制中启用参与使命的员工。", CurrentState: "employee_unavailable"}
	}
	workers, ok := s.worker.(*RealProviderWorkerAdapter)
	if !ok {
		return "", core.ConflictError{Reason: "请配置本机的 Codex 或 OpenCode 员工。", CurrentState: "worker_unavailable"}
	}
	base := workers.runtimeForCompany(company)
	roster := make(map[string]organization.EmployeeDraft, len(company.Roster))
	for _, member := range company.Roster {
		roster[member.ID] = member
	}
	var reason error = core.ConflictError{Reason: "请在员工编制中为至少一名参与使命的员工指定直属上级，由上级规划工作并审查补丁。", CurrentState: "manager_unavailable"}
	for _, member := range members {
		manager, hasManager := roster[member.ManagerID]
		if managed && (!hasManager || manager.ID == member.ID) {
			continue
		}
		selected, err := provider.EmployeeRuntime(base, member.ModelProfile, workers.localCodex)
		if err == nil {
			selected, err = provider.MaintenanceRuntime(selected, engine.Verification.Timeout)
		}
		if err == nil {
			err = validateWorkerRuntime(ctx, selected)
		}
		if err != nil {
			reason = core.ConflictError{Reason: "请检查员工 " + member.DisplayName + " 的模型和本机 CLI 登录状态。", CurrentState: "worker_unavailable"}
			continue
		}
		if hasManager {
			supervisor, err := provider.EmployeeRuntime(base, manager.ModelProfile, workers.localCodex)
			if err == nil {
				err = validateWorkerRuntime(ctx, supervisor)
			}
			if err != nil || provider.EmployeeRuntimeTransport(supervisor) == "" {
				reason = core.ConflictError{Reason: "请检查直属上级 " + manager.DisplayName + " 的模型和本机 CLI 登录状态。", CurrentState: "manager_unavailable"}
				continue
			}
		}
		return member.ID, nil
	}
	return "", reason
}

func (s *Service) SetEvolution(ctx context.Context, companyID string, enabled bool, requestID string) (kernel.EvolutionState, error) {
	if err := validateRequestID(requestID); err != nil {
		return kernel.EvolutionState{}, err
	}
	current, err := s.runtime.GetEvolution(ctx, companyID)
	if err != nil {
		return kernel.EvolutionState{}, err
	}
	// Pausing stays available when the runtime or Docker is offline.
	if !enabled {
		return s.runtime.SetEvolution(ctx, companyID, false, "", requestID)
	}
	engine, err := s.maintenanceEngine()
	if err != nil {
		return kernel.EvolutionState{}, err
	}
	company, err := s.runtime.CompanyDetails(ctx, companyID)
	if err != nil {
		return kernel.EvolutionState{}, err
	}
	if _, err = s.repairEmployee(ctx, company, engine, "", true); err != nil {
		return kernel.EvolutionState{}, err
	}
	base := current.BaseCommit
	if base == "" {
		base = os.Getenv("POLIS_MAINTENANCE_BASE_COMMIT")
	}
	base, err = engine.ResolveBase(ctx, base)
	if err != nil {
		return kernel.EvolutionState{}, core.ConflictError{Reason: "当前自进化基线在登记的源码仓库中不可用。", CurrentState: "workspace_unavailable"}
	}
	if err = engine.CheckVerifier(ctx); err != nil {
		return kernel.EvolutionState{}, core.ConflictError{Reason: err.Error(), CurrentState: "verifier_unavailable"}
	}
	if err = checkMaintenanceTrial(ctx); err != nil {
		return kernel.EvolutionState{}, core.ConflictError{Reason: err.Error(), CurrentState: "trial_setup_unavailable"}
	}
	return s.runtime.SetEvolution(ctx, companyID, true, base, requestID)
}

// Only a leased, manager-approved candidate may advance the source baseline.
// The trusted trial runs outside the kernel's transaction; Finish rechecks the
// policy, lease and candidate before recording the outcome.
func (s *Service) trialEvolution(ctx context.Context, companyID string, trial kernel.EvolutionTrial) error {
	repair, err := s.runtime.GetMaintenanceCase(ctx, companyID, trial.CaseID)
	if err != nil {
		return err
	}
	reason := s.checkEvolutionCandidate(ctx, repair, trial)
	if ctx.Err() != nil {
		return ctx.Err()
	} // The next controller recovers the interrupted trial.
	_, err = s.runtime.FinishEvolutionTrial(ctx, companyID, trial.CaseID, trial.CandidateCommit, trial.LeaseID, reason == "promoted", reason)
	return err
}

func (s *Service) checkEvolutionCandidate(ctx context.Context, repair kernel.MaintenanceCase, trial kernel.EvolutionTrial) string {
	evidence := repair.Evidence
	if !repair.IsEvolution || repair.Status != "approved" || repair.TrialStatus != "testing" || !evidence.Passed ||
		repair.ID != trial.CaseID || repair.Revision != trial.Revision || repair.ReviewedCommit != trial.CandidateCommit ||
		evidence.BaseCommit != trial.BaseCommit || evidence.CandidateCommit != trial.CandidateCommit {
		return "evidence_mismatch"
	}
	engine, err := s.maintenanceEngine()
	if err != nil {
		return "repository_unavailable"
	}
	err = engine.CheckPromotion(ctx, trial.BaseCommit, trial.CandidateCommit, evidence.Diff, evidence.TestEvidence, repair.Category == "request")
	switch {
	case errors.Is(err, maintenance.ErrInsufficientRegressionEvidence):
		return "insufficient_regression_evidence"
	case errors.Is(err, maintenance.ErrVerificationCoverage):
		return withReasonDetail("insufficient_verification_coverage", err)
	case errors.Is(err, maintenance.ErrIneligibleChange):
		return withReasonDetail("ineligible_change", err)
	case err != nil:
		return withReasonDetail("evidence_mismatch", err)
	}
	err = runMaintenanceTrial(ctx, repair.CompanyID, trial.CaseID, trial.BaseCommit, trial.CandidateCommit)
	if err == nil {
		return "promoted"
	}
	var failure core.ConflictError
	if errors.As(err, &failure) && strings.HasPrefix(failure.CurrentState, "trial_") {
		return failure.CurrentState
	}
	return "trial_failed"
}

// withReasonDetail keeps the reason code first so the kernel can classify it,
// and appends a bounded single-line detail (e.g. the offending path).
func withReasonDetail(code string, err error) string {
	detail := []rune(strings.Join(strings.Fields(err.Error()), " "))
	if len(detail) > 300 {
		detail = append(detail[:300], '…')
	}
	if len(detail) == 0 {
		return code
	}
	return code + ": " + string(detail)
}
