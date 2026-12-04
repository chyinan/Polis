package control

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"

	"polis/internal/core"
	"polis/internal/kernel"
	"polis/internal/maintenance"
)

type MaintenanceOverview struct {
	GroupRuntime string                             `json:"groupRuntime,omitempty"`
	GithubStatus string                             `json:"githubStatus,omitempty"`
	Cases        []kernel.MaintenanceCase           `json:"cases"`
	Configured   bool                               `json:"configured"`
	Readiness    string                             `json:"readiness"`
	AutoDispatch kernel.MaintenanceAutomationPolicy `json:"autoDispatch"`
	Evolution    kernel.EvolutionState              `json:"evolution"`
}

type MaintenanceService interface {
	ListMaintenance(context.Context, string) (MaintenanceOverview, error)
	GetMaintenance(context.Context, string, string) (kernel.MaintenanceCase, error)
	CreateMaintenance(context.Context, string, string, string, string) (kernel.MaintenanceCase, error)
	StartMaintenance(context.Context, string, string, string) (kernel.MaintenanceCase, error)
	ApproveMaintenance(context.Context, string, string, string, string) (kernel.MaintenanceCase, error)
	RejectMaintenance(context.Context, string, string, string, string) (kernel.MaintenanceCase, error)
	SetMaintenanceAutoDispatch(context.Context, string, bool, string) (kernel.MaintenanceAutomationPolicy, error)
	SetEvolution(context.Context, string, bool, string) (kernel.EvolutionState, error)
}

func (s *Service) maintenanceEngine() (maintenance.Engine, error) {
	if s.worker == nil || s.worker.Mode() != "real" {
		return maintenance.Engine{}, core.ConflictError{Reason: "改进任务需要 Codex 或 OpenCode 员工。请在真实员工模式下启动 Polis，并配置一名参与使命的员工。", CurrentState: "worker_unavailable"}
	}
	engine, err := maintenance.EnvironmentEngine()
	if err != nil {
		reason := err.Error()
		if os.Getenv("POLIS_MAINTENANCE_REPOSITORY") == "" && os.Getenv("POLIS_MAINTENANCE_SETUP_REASON") != "" {
			reason = os.Getenv("POLIS_MAINTENANCE_SETUP_REASON")
		}
		return maintenance.Engine{}, core.ConflictError{Reason: reason, CurrentState: "maintenance_unconfigured"}
	}
	return engine, nil
}

func (s *Service) ListMaintenance(ctx context.Context, companyID string) (MaintenanceOverview, error) {
	cases, err := s.runtime.ListMaintenanceCases(ctx, companyID)
	if err != nil {
		return MaintenanceOverview{}, err
	}
	if cases == nil {
		cases = []kernel.MaintenanceCase{}
	}
	policy, err := s.runtime.GetMaintenanceAutomation(ctx, companyID)
	if err != nil {
		return MaintenanceOverview{}, err
	}
	evolution, err := s.runtime.GetEvolution(ctx, companyID)
	if err != nil {
		return MaintenanceOverview{}, err
	}
	overview := MaintenanceOverview{Cases: cases, Configured: true, AutoDispatch: policy, Evolution: evolution}
	if _, err = s.maintenanceEngine(); err != nil {
		overview.Configured = false
		overview.Readiness = err.Error()
	}
	if status := s.publication.latest.Load(); status != nil && status.company == companyID {
		overview.GithubStatus = status.message
	}
	if os.Getenv("POLIS_GROUP_RUNTIME") == "1" {
		overview.GroupRuntime = core.MaintenanceRevision
	}
	return overview, nil
}

func (s *Service) GetMaintenance(ctx context.Context, companyID, caseID string) (kernel.MaintenanceCase, error) {
	return s.runtime.GetMaintenanceCase(ctx, companyID, caseID)
}

func (s *Service) CreateMaintenance(ctx context.Context, companyID, title, description, requestID string) (kernel.MaintenanceCase, error) {
	return s.runtime.CreateMaintenanceCase(ctx, companyID, title, description, requestID)
}

func (s *Service) ApproveMaintenance(ctx context.Context, companyID, caseID, candidateCommit, requestID string) (kernel.MaintenanceCase, error) {
	return s.runtime.ApproveMaintenanceCandidate(ctx, companyID, caseID, candidateCommit, requestID)
}

func (s *Service) RejectMaintenance(ctx context.Context, companyID, caseID, candidateCommit, requestID string) (kernel.MaintenanceCase, error) {
	return s.runtime.RejectMaintenanceCandidate(ctx, companyID, caseID, candidateCommit, requestID)
}

func (s *Service) SetMaintenanceAutoDispatch(ctx context.Context, companyID string, enabled bool, requestID string) (kernel.MaintenanceAutomationPolicy, error) {
	return s.runtime.SetMaintenanceAutomation(ctx, companyID, enabled, requestID)
}

func (s *Service) StartMaintenance(ctx context.Context, companyID, caseID, requestID string) (kernel.MaintenanceCase, error) {
	return s.startMaintenance(ctx, companyID, caseID, requestID, false)
}

func (s *Service) startMaintenance(ctx context.Context, companyID, caseID, requestID string, automatic bool) (kernel.MaintenanceCase, error) {
	if err := validateRequestID(requestID); err != nil {
		return kernel.MaintenanceCase{}, err
	}
	repair, err := s.runtime.GetMaintenanceCase(ctx, companyID, caseID)
	if err != nil {
		return kernel.MaintenanceCase{}, err
	}
	if repair.Status == "approved" || repair.Status == "candidate" {
		return repair, nil
	}
	if repair.MissionState != "" && repair.MissionState != "draft" && repair.MissionState != "active" {
		return kernel.MaintenanceCase{}, core.ConflictError{Reason: "The maintenance mission is " + repair.MissionState + ".", CurrentState: repair.MissionState}
	}
	engine, err := s.maintenanceEngine()
	if err != nil {
		return kernel.MaintenanceCase{}, err
	}
	if err = engine.CheckVerifier(ctx); err != nil {
		return kernel.MaintenanceCase{}, core.ConflictError{Reason: err.Error(), CurrentState: "verifier_unavailable"}
	}
	company, err := s.runtime.CompanyDetails(ctx, companyID)
	if err != nil {
		return kernel.MaintenanceCase{}, err
	}
	evolution, err := s.runtime.GetEvolution(ctx, companyID)
	if err != nil {
		return kernel.MaintenanceCase{}, err
	}
	if repair.IsEvolution && !evolution.Enabled {
		return kernel.MaintenanceCase{}, core.ConflictError{Reason: "持续自进化已暂停。恢复后可继续这项使命。", CurrentState: "paused"}
	}
	pinned := repair.EmployeeID
	manager, err := s.runtime.QQCaseManager(ctx, companyID, caseID)
	if err != nil {
		return kernel.MaintenanceCase{}, err
	}
	if manager != "" {
		found := false
		for _, e := range company.Roster {
			if !e.Standby && e.ManagerID == manager && (pinned == "" || pinned == e.ID) {
				pinned = e.ID
				found = true
				break
			}
		}
		if !found {
			return kernel.MaintenanceCase{}, core.Conflict
		}
	}
	employee, err := s.repairEmployee(ctx, company, engine, pinned, repair.IsEvolution || manager != "")
	if err != nil {
		return kernel.MaintenanceCase{}, err
	}
	if repair.IsEvolution {
		if err = checkMaintenanceTrial(ctx); err != nil {
			return kernel.MaintenanceCase{}, core.ConflictError{Reason: err.Error(), CurrentState: "trial_setup_unavailable"}
		}
	}
	base := repair.Evidence.BaseCommit
	if base == "" && evolution.Enabled {
		base = evolution.BaseCommit
	}
	if base == "" {
		base = os.Getenv("POLIS_MAINTENANCE_BASE_COMMIT")
	}
	workspace, err := engine.Prepare(ctx, repair.WorkspaceID(), base)
	if err != nil {
		return kernel.MaintenanceCase{}, core.ConflictError{Reason: "Cannot prepare the maintenance worktree: " + err.Error(), CurrentState: "workspace_unavailable"}
	}
	// All attempts for this case use the same construction keys, including retries
	// after process loss between worktree setup, mission creation and dispatch.
	key := fmt.Sprintf("maint-%x", sha256.Sum256([]byte(companyID+"/"+caseID)))
	if repair.MissionID == "" {
		repair, err = s.runtime.PrepareMaintenanceMission(ctx, companyID, caseID, employee, workspace.BaseCommit, key+"-bind")
		if err != nil {
			return kernel.MaintenanceCase{}, err
		}
	}
	collaborative := false
	_, err = s.activateMission(ctx, companyID, MissionCommandRequest{MissionID: repair.MissionID, RequestID: key + "-start", Collaborative: &collaborative}, employee)
	if err != nil {
		return kernel.MaintenanceCase{}, err
	}
	// Only an explicit operator retry reopens blocked work. The scheduler uses
	// its single durable dispatch claim, including after process recovery.
	if !automatic {
		retryKey := fmt.Sprintf("maint-retry-%x", sha256.Sum256([]byte(companyID+"/"+caseID+"/"+requestID)))
		if err = s.runtime.RetryMaintenanceWork(ctx, companyID, caseID, retryKey); err != nil {
			return kernel.MaintenanceCase{}, err
		}
	}
	if err = s.worker.Start(ctx, companyID, repair.MissionID); err != nil {
		return kernel.MaintenanceCase{}, err
	}
	return s.runtime.GetMaintenanceCase(ctx, companyID, caseID)
}
