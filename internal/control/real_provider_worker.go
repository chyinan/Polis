// pattern: Imperative Shell
package control

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"

	"polis/internal/codex"
	"polis/internal/core"
	"polis/internal/kernel"
	"polis/internal/maintenance"
	"polis/internal/organization"
	"polis/internal/provider"
	"polis/internal/runner"
)

type RealProviderWorkerAdapter struct {
	localCodex *provider.CodexRuntimeConfig
	runtime    provider.Runtime
	kernel     *kernel.Kernel
	mu         sync.Mutex
	workers    map[string]*providerWorker
	dispatchMu sync.Mutex
	// memory holds each employee's long-term MEMORY.md; nil disables it.
	memory *kernel.EmployeeMemoryStore
}

type providerWorker struct {
	flowTask         kernel.Task
	maintenanceTools *kernel.MaintenanceEmployeeTools
	runtime          provider.Runtime
	binding          kernel.Binding
	authorization    provider.ExecutionAuthorization
	reservation      provider.Reservation
	session          provider.Session
	cancel           context.CancelFunc
	cleanupOnce      sync.Once
	done             chan struct{}
	mu               sync.Mutex
	cleanupErr       error
}

func NewRealProviderWorkerAdapter(runtime *kernel.Kernel, providerRuntime provider.Runtime) (*RealProviderWorkerAdapter, error) {
	if runtime == nil || providerRuntime == nil {
		return nil, errors.New("real provider worker adapter dependencies are incomplete")
	}
	return &RealProviderWorkerAdapter{runtime: providerRuntime, kernel: runtime, workers: make(map[string]*providerWorker), memory: kernel.NewEmployeeMemoryStoreFromBlobRoot(os.Getenv("POLIS_BLOB_ROOT"))}, nil
}

// The desktop keeps the default transport until the company saves a local provider.
func NewLocalWorkerAdapter(k *kernel.Kernel, initial provider.Runtime, config provider.CodexRuntimeConfig) (*RealProviderWorkerAdapter, error) {
	a, err := NewRealProviderWorkerAdapter(k, initial)
	if err == nil {
		a.localCodex = &config
	}
	return a, err
}
func (a *RealProviderWorkerAdapter) runtimeForCompany(company kernel.CompanyDetails) provider.Runtime {
	if a.localCodex == nil || !company.RuntimeConfigured {
		return a.runtime
	}
	switch company.Provider {
	case "opencode":
		return provider.NewOpenCodeRuntime(company.Model, company.Effort, a.localCodex.ToolCallLimit)
	case "codex":
		c := *a.localCodex
		c.Model = company.Model
		c.Effort = company.Effort
		return provider.NewCodexRuntime(c)
	default:
		return a.runtime
	}
}
func missionMembers(roster []organization.EmployeeDraft, collaborative bool, pinnedEmployee string) []organization.EmployeeDraft {
	var members []organization.EmployeeDraft
	for _, member := range roster {
		if member.Standby || (pinnedEmployee != "" && pinnedEmployee != member.ID) {
			continue
		}
		members = append(members, member)
		if !collaborative {
			break
		}
	}
	return members
}

func (a *RealProviderWorkerAdapter) rosterReadiness(ctx context.Context, companyID string, collaborative bool, pinnedEmployee string) error {
	company, err := a.kernel.CompanyDetails(ctx, companyID)
	if err != nil {
		return err
	}
	base := a.runtimeForCompany(company)
	members := missionMembers(company.Roster, collaborative, pinnedEmployee)
	if len(members) == 0 {
		return validateWorkerRuntime(ctx, base)
	}
	for _, member := range members {
		selected, err := provider.EmployeeRuntime(base, member.ModelProfile, a.localCodex)
		if err == nil && company.UnlimitedTools {
			selected = provider.WithUnlimitedTools(selected)
		}
		if err == nil {
			err = validateWorkerRuntime(ctx, selected)
		}
		if err != nil {
			return fmt.Errorf("employee %s: %w", member.ID, err)
		}
	}
	return nil
}
func (a *RealProviderWorkerAdapter) Mode() string { return "real" }
func (a *RealProviderWorkerAdapter) ToolSurface() provider.ToolSurface {
	return a.runtime.ToolSurface()
}
func (a *RealProviderWorkerAdapter) Readiness(ctx context.Context) error {
	return validateWorkerRuntime(ctx, a.runtime)
}

func validateWorkerRuntime(ctx context.Context, runtime provider.Runtime) error {
	if err := runtime.Readiness(ctx); err != nil {
		return fmt.Errorf("real provider runtime unavailable: %w", err)
	}
	profile := runtime.ExecutionProfile()
	if profile.Model == "" || profile.Effort == "" || profile.ToolCallLimit < 0 || profile.Purpose == "" {
		return errors.New("real provider execution profile is unavailable")
	}
	return nil
}

func (a *RealProviderWorkerAdapter) Start(ctx context.Context, companyID, missionID string) error {
	a.dispatchMu.Lock()
	defer a.dispatchMu.Unlock()
	return a.dispatchRoster(ctx, companyID, missionID)
}

// Re-read membership under the same lock used for mission start and stop.
func (a *RealProviderWorkerAdapter) UpdateRoster(ctx context.Context, draft organization.CompanyDraft, key string) error {
	a.dispatchMu.Lock()
	defer a.dispatchMu.Unlock()
	companyID := draft.ID
	if _, err := a.kernel.TXUpdateCompanyWithOrganization(ctx, draft, key); err != nil {
		return err
	}
	id, err := a.kernel.ActiveMissionID(ctx, companyID)
	if err != nil || id == "" {
		return err
	}
	if err := a.dispatchRoster(ctx, companyID, id); err != nil {
		return fmt.Errorf("roster saved; worker update: %w", err)
	}
	return nil
}

func (a *RealProviderWorkerAdapter) dispatchRoster(ctx context.Context, companyID, missionID string) error {
	scope := a.kernel.LocalScope(companyID)
	details, err := a.kernel.MissionDetails(ctx, scope, missionID)
	if err != nil {
		return err
	}
	company, err := a.kernel.CompanyDetails(ctx, companyID)
	if err != nil {
		return err
	}
	var maintenanceCase *kernel.MaintenanceCase
	linked, lookupErr := a.kernel.GetMaintenanceCaseForMission(ctx, companyID, missionID)
	if lookupErr == nil {
		maintenanceCase = &linked
	} else if !errors.Is(lookupErr, core.OutOfScope) {
		return lookupErr
	}
	selected := map[string]bool{}
	pinnedEmployee := ""
	if maintenanceCase != nil {
		pinnedEmployee = maintenanceCase.EmployeeID
	}
	members := missionMembers(company.Roster, details.Collaborative, pinnedEmployee)
	for _, member := range members {
		selected[member.ID] = true
	}
	prefix := companyID + "/" + missionID + "/"
	a.mu.Lock()
	retired := map[string]*providerWorker{}
	for key, worker := range a.workers {
		if worker.flowTask.FlowPhase == "impact" || worker.flowTask.FlowPhase == "acceptance" || worker.flowTask.FlowPhase == "review" || worker.flowTask.FlowPhase == "plan" {
			for _, member := range company.Roster {
				if member.ID == worker.binding.EmployeeID() {
					selected[member.ID] = true
					break
				}
			}
		}
		if strings.HasPrefix(key, prefix) && !selected[worker.binding.EmployeeID()] {
			retired[key] = worker
			worker.cancel()
		}
	}
	a.mu.Unlock()
	for key, w := range retired {
		if err := a.cleanup(ctx, key, w); err != nil {
			return err
		}
	}
	base := a.runtimeForCompany(company)
	var maintenanceTools *kernel.MaintenanceEmployeeTools
	if maintenanceCase != nil {
		if len(members) == 0 {
			return errors.New("the assigned maintenance employee must be participating in the company")
		}
		engine, err := maintenance.EnvironmentEngine()
		if err != nil {
			return err
		}
		maintenanceTools = &kernel.MaintenanceEmployeeTools{Case: *maintenanceCase, Engine: engine}
	}
	var tasks []kernel.Task
	var runtimes []provider.Runtime
	for _, member := range members {
		selected, err := provider.EmployeeRuntime(base, member.ModelProfile, a.localCodex)
		if err == nil && company.UnlimitedTools {
			selected = provider.WithUnlimitedTools(selected)
		}
		if err == nil && maintenanceTools != nil {
			selected, err = provider.MaintenanceTaskRuntime(selected, maintenanceTools.Engine.Verification.Timeout, "", maintenanceCase.Category == "evolution")
		}
		if err != nil {
			return fmt.Errorf("employee %s: %w", member.ID, err)
		}
		runtimes = append(runtimes, selected)
		key := "product-task-" + missionID
		if member.ID != "emp-backend" {
			key += "-" + member.ID
		}
		if len(key) > 80 {
			key = fmt.Sprintf("assignment-%x", sha256.Sum256([]byte(missionID+"/"+member.ID)))
		}
		task, err := a.kernel.PrepareAssignedProductTask(ctx, scope, missionID, details.Goal, key, member.ID)
		if err != nil {
			return err
		}
		tasks = append(tasks, task)
	}
	var failures error
	for i, task := range tasks {
		_, err := a.startBusinessWorker(ctx, companyID, missionID, task, members[i], runtimes[i], maintenanceTools)
		failures = errors.Join(failures, err)
	}
	return failures
}

func (a *RealProviderWorkerAdapter) startBusinessWorker(ctx context.Context, companyID, missionID string, task kernel.Task, member organization.EmployeeDraft, runtime provider.Runtime, maintenanceTools *kernel.MaintenanceEmployeeTools) (*providerWorker, error) {
	scope := a.kernel.LocalScope(companyID)
	key := companyID + "/" + missionID + "/" + task.Owner
	a.mu.Lock()
	live := a.workers[key] != nil
	a.mu.Unlock()
	if task.FlowPhase == "awaiting_plan" {
		return nil, nil
	}
	if live {
		return nil, nil
	}
	if !task.IsProductProviderExecutable() || task.Mission != missionID || !task.HasValidProductValidationBinding() {
		return nil, errors.New("prepared product Task is not provider-executable for this Mission")
	}
	if task.State != "ready" {
		return nil, nil
	}
	if err := runtime.Readiness(ctx); err != nil {
		return nil, err
	}
	profile := runtime.ExecutionProfile()
	binding, err := a.kernel.TXNewProductProviderWorkerWithToolBudget(ctx, scope, task.ID, profile.Profile, int64(profile.ToolCallLimit))
	if err != nil {
		return nil, err
	}
	var reservation provider.Reservation
	closeReservation := func(reason string) error {
		if reservation.ID == "" {
			return nil
		}
		return runtime.CloseReservation(context.Background(), reservation, reason)
	}
	failStart := func(startErr error, session provider.Session) error {
		if session == nil {
			finalizeErr := a.kernel.TXFinalizeWorkerBeforeProcess(context.Background(), binding, startErr.Error(), "worker-start-failed-"+binding.SessionID())
			closeErr := closeReservation("start_failed")
			if finalizeErr != nil {
				return fmt.Errorf("%v; worker finalization failed: %w", startErr, finalizeErr)
			}
			if closeErr != nil {
				return fmt.Errorf("%v; reservation cleanup failed: %w", startErr, closeErr)
			}
			return startErr
		}
		if cleanupErr := a.stopUnactivated(context.Background(), binding, session); cleanupErr != nil {
			return fmt.Errorf("%v; worker cleanup failed: %w", startErr, cleanupErr)
		}
		if closeErr := closeReservation("start_failed"); closeErr != nil {
			return fmt.Errorf("%v; reservation cleanup failed: %w", startErr, closeErr)
		}
		return startErr
	}
	if err = a.recordLifecycle(binding, "adapter_start_entered", "", 0, false, false); err != nil {
		return nil, failStart(fmt.Errorf("provider start lifecycle persistence failed: %w", err), nil)
	}
	if binding.TaskID() != task.ID || binding.EmployeeID() != task.Owner || binding.TaskValidationBindingDigest() != task.ValidationBinding.ConfigurationDigest {
		_ = a.recordLifecycleFailure(binding, "authorization_became_invalid", "provider WorkerSession binding does not match its Task")
		return nil, failStart(errors.New("provider WorkerSession binding does not match its Task assignment"), nil)
	}
	surface := runtime.ToolSurface()
	authorization := provider.ExecutionAuthorization{CompanyID: companyID, MissionID: missionID, TaskID: binding.TaskID(), TaskKind: task.Kind, TaskOwnerID: task.Owner, EmployeeID: binding.EmployeeID(), EmployeeRole: member.Role, SessionID: binding.SessionID(), Epoch: binding.Epoch(), Incarnation: binding.Incarnation(), Model: profile.Model, Profile: profile.Profile, Effort: profile.Effort, ProviderMode: runtime.Mode(), Purpose: profile.Purpose, ToolSurfaceDigest: surface.ManifestDigest, ToolSurfaceQualification: profile.ToolSurfaceQualification, ToolCount: surface.ToolCount, AggregateSchemaBytes: surface.AggregateSchemaBytes, AggregateSchemaDigest: surface.AggregateSchemaDigest, TaskValidationBindingDigest: binding.TaskValidationBindingDigest(), WorkspaceDigest: binding.WorkspaceDigest(), WorkspaceRevision: binding.WorkspaceRevision(), ExecutionEnvelope: profile.ExecutionEnvelope, TransportPolicyRevision: profile.TransportPolicy.Revision, ToolCallLimit: profile.ToolCallLimit}
	if err = provider.ValidateExecutionAuthorization(authorization); err != nil {
		_ = a.recordLifecycleFailure(binding, "authorization_became_invalid", "provider authorization validation failed")
		return nil, failStart(err, nil)
	}
	if err = a.kernel.ValidateProductProviderAuthorizationBinding(ctx, binding, profile.Profile, int64(profile.ToolCallLimit)); err != nil {
		_ = a.recordLifecycleFailure(binding, lifecycleFailureCategory(err, "authorization_became_invalid"), "provider authorization binding became invalid before reservation")
		return nil, failStart(fmt.Errorf("provider authorization binding became stale before reservation: %w", err), nil)
	}
	reservation, err = runtime.Reserve(ctx, authorization)
	if err != nil {
		_ = a.recordLifecycleFailure(binding, lifecycleFailureCategory(err, "reservation_invalid"), "provider reservation was not accepted")
		return nil, failStart(err, nil)
	}
	if err = a.recordLifecycle(binding, "reservation_bound", "", 0, false, false); err != nil {
		return nil, failStart(fmt.Errorf("provider reservation lifecycle persistence failed: %w", err), nil)
	}
	// Missing or unreadable memory must not block the worker; it starts without it.
	memory, memoryErr := a.memory.Read(companyID, binding.EmployeeID())
	if memoryErr != nil {
		memory = ""
	}
	session, err := runtime.Start(ctx, provider.SessionStartOptions{SessionID: binding.SessionID(), Model: profile.Model, Effort: profile.Effort, Profile: profile.Profile, MissionID: missionID, TaskID: task.ID, ToolSurface: runtime.ToolSurface(), Memory: memory})
	if err != nil {
		_ = a.recordLifecycleFailure(binding, lifecycleFailureCategory(err, "process_handle_lost"), "provider process was not attached")
		return nil, failStart(err, nil)
	}
	if session.Process() == nil {
		_ = a.recordLifecycleFailure(binding, "process_handle_lost", "provider session returned no process handle")
		return nil, failStart(errors.New("real provider session has no process handle"), nil)
	}
	if err = a.recordLifecycle(binding, "process_created", "", session.Process().PID(), true, false); err != nil {
		return nil, failStart(fmt.Errorf("provider process lifecycle persistence failed: %w", err), session)
	}
	if err = a.kernel.TXAttachWorker(ctx, binding, session.Process()); err != nil {
		_ = a.recordLifecycleFailure(binding, lifecycleFailureCategory(err, "writer_fenced"), "provider process attachment was fenced")
		return nil, failStart(err, session)
	}
	if err = a.recordLifecycle(binding, "process_attached", "", session.Process().PID(), true, true); err != nil {
		return nil, failStart(fmt.Errorf("provider process attach lifecycle persistence failed: %w", err), session)
	}
	if err = a.kernel.TXValidateWorker(ctx, binding); err != nil {
		_ = a.recordLifecycleFailure(binding, lifecycleFailureCategory(err, "writer_fenced"), "WorkerSession validation was fenced before initialize")
		return nil, failStart(err, session)
	}
	if err = a.kernel.TXActivateWorker(ctx, binding, profile.Model+"/"+profile.Effort); err != nil {
		_ = a.recordLifecycleFailure(binding, lifecycleFailureCategory(err, "writer_fenced"), "WorkerSession activation was fenced before initialize")
		return nil, failStart(err, session)
	}
	if err = a.recordLifecycle(binding, "worker_activated", "", session.Process().PID(), true, true); err != nil {
		return nil, failStart(fmt.Errorf("provider activation lifecycle persistence failed: %w", err), session)
	}
	runCtx, cancel := context.WithCancel(context.Background())
	worker := &providerWorker{flowTask: task, runtime: runtime, binding: binding, authorization: authorization, reservation: reservation, session: session, cancel: cancel, done: make(chan struct{}), maintenanceTools: maintenanceTools}
	a.mu.Lock()
	if _, exists := a.workers[key]; exists {
		a.mu.Unlock()
		_ = a.recordLifecycleFailure(binding, "duplicate_stop", "duplicate worker ownership was detected before initialize")
		cancel()
		_, _ = session.Stop(context.Background())
		_ = closeReservation("duplicate_stop")
		return nil, nil
	}
	a.workers[key] = worker
	a.mu.Unlock()
	go a.run(runCtx, key, worker, profile, member)
	return worker, nil
}

func (a *RealProviderWorkerAdapter) run(ctx context.Context, key string, worker *providerWorker, profile provider.ExecutionProfile, member organization.EmployeeDraft) {
	state, outcome := "inconclusive", "runtime_failure"
	var usage map[string]any
	if err := worker.session.Initialize(ctx, profile.TransportPolicy); err != nil {
		_, _ = a.kernel.TXRecordProviderInitializationFailure(context.Background(), worker.binding, initializationFailureEvidence(worker.session, err), "provider-initialization-failed-"+worker.binding.SessionID())
		a.cleanupAndLog(key, worker)
		return
	}
	thread, threadErr := worker.session.StartThread(ctx, provider.ThreadStartOptions{Model: profile.Model, Effort: profile.Effort, Tools: worker.runtime.ToolSurface().Tools})
	if threadErr != nil {
		_, _ = a.kernel.TXRecordProviderThreadStartFailure(context.Background(), worker.binding, map[string]any{
			"phase":        "thread_start",
			"reason_code":  "thread_start_failed",
			"safe_message": "provider thread/start failed before a turn was started",
		}, "provider-thread-start-failed-"+worker.binding.SessionID())
		a.cleanupAndLog(key, worker)
		return
	}
	prompt := "Read your assigned task and its workspace. Follow the mission goal using the registered Polis tools. Submit your own artifact when the requested work is complete. If blocked or asked to hand off, record progress and stop."
	prompt += fmt.Sprintf(" Your employee ID is %s, display name %s, role %s. Use team_list for the current roster and reporting lines; address teammates by ID with peer_send. Read any peer_message attached to a tool result before choosing your next action. A receipt acknowledges retrieval; only report applying a change after you have done so.", member.ID, member.DisplayName, member.Role)
	if worker.maintenanceTools != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, profile.TransportPolicy.TotalTurnDeadline)
		defer cancel()
	}
	prompt = worker.assignmentPrompt(prompt) + "\nRead operator_instructions attached to tool results. Before submitting, acknowledge each with instruction_reply (id and substantive Chinese reply), and incorporate relevant guidance in the plan or work."
	turnOptions := codexTurnOptions(profile)
	turnOptions.CompactionState = func(ctx context.Context) (json.RawMessage, error) {
		return a.kernel.CompactionState(ctx, worker.binding)
	}
	var maintenanceCommands map[string]bool
	if worker.maintenanceTools != nil {
		maintenanceCommands = make(map[string]bool)
		for _, raw := range worker.runtime.ToolSurface().Tools {
			tool := raw.(map[string]any)
			maintenanceCommands[strings.TrimPrefix(tool["name"].(string), "polis_")] = true
		}
	}
	turn, turnErr := worker.session.Turn(ctx, thread, prompt, turnOptions, func(name, callID string, raw json.RawMessage) (json.RawMessage, bool) {
		if maintenanceCommands != nil && !maintenanceCommands[name] {
			return json.RawMessage(`{"error":"DENIED"}`), false
		}
		tools := kernel.EmployeeTools{Kernel: a.kernel, Binding: worker.binding, ProductSurface: true, Maintenance: worker.maintenanceTools, CommandRoot: os.Getenv("POLIS_COMMAND_ROOT")}
		result := tools.Call(ctx, name, callID, raw)
		encoded, _ := json.Marshal(result)
		return encoded, false
	})
	usage = map[string]any{"authorization": worker.authorization, "token_usage": turn.Usage, "tool_calls": turn.ToolCalls, "provider_egress": turn.ProviderEgress, "started_at": turn.StartedAt, "finished_at": turn.FinishedAt}
	if turn.NativeSessionID != "" {
		usage["native_session_id"] = turn.NativeSessionID
	}
	if turnErr != nil {
		var detail map[string]any
		state = "inconclusive"
		outcome, detail = classifyTurnFailure(turn, turnErr, ctx.Err())
		for k, v := range detail {
			usage[k] = v
		}
		if ctx.Err() == nil && turn.Outcome != "" {
			// The provider answered but stopped early (max_tokens, refusal, ...).
			// Keep its real stop reason instead of reporting a transport failure;
			// the classified failure_kind stays in usage.
			state, outcome = "failed", turn.Outcome
		}
	} else if turn.State == "completed" {
		state, outcome = "completed", turn.Outcome
	} else {
		state, outcome = "failed", turn.Outcome
	}
	_, _ = a.kernel.TXRecordProviderTerminal(context.Background(), worker.binding, state, outcome, usage, "provider-terminal-"+worker.binding.SessionID())
	a.cleanupAndLog(key, worker)
}

func initializationFailureEvidence(session provider.Session, err error) map[string]any {
	evidence := initializationEvidence(session, err)
	return map[string]any{
		"phase":                         evidence.Phase,
		"reason_code":                   evidence.ReasonCode,
		"failure_category":              evidence.FailureCategory,
		"safe_message":                  evidence.SafeMessage,
		"process_created":               evidence.ProcessCreated,
		"pid_present":                   evidence.PIDPresent,
		"child_exit_observed":           evidence.ChildExitObserved,
		"initialize_request_sent":       evidence.InitializeRequestSent,
		"initialize_ack_received":       evidence.InitializeAckReceived,
		"initialized_notification_sent": evidence.InitializedNotificationSent,
		"stdout_pipe_state":             evidence.StdoutPipeState,
		"stderr_category":               evidence.StderrCategory,
		"lifecycle":                     evidence.Lifecycle,
	}
}

func initializationEvidence(session provider.Session, err error) codex.InitializeLifecycleEvidence {
	evidence := codex.InitializeLifecycleEvidence{Phase: "initialize", ReasonCode: "initialization_failed", SafeMessage: "provider initialization failed before a turn was started"}
	if observed, ok := session.(interface {
		InitializationEvidence() codex.InitializeLifecycleEvidence
	}); ok {
		evidence = observed.InitializationEvidence()
	}
	var failure *codex.InitializationFailure
	if errors.As(err, &failure) {
		evidence = failure.InitializeLifecycleEvidence
	}
	if evidence.FailureCategory == "" && err != nil {
		evidence.FailureCategory = codex.ClassifyInitializationFailureCategory(err, evidence)
	}
	return evidence
}

func (a *RealProviderWorkerAdapter) Stop(ctx context.Context, companyID, missionID string) error {
	a.dispatchMu.Lock()
	defer a.dispatchMu.Unlock()
	return a.stopWorkers(ctx, companyID+"/"+missionID+"/")
}

func (a *RealProviderWorkerAdapter) stopWorkers(ctx context.Context, prefix string) error {
	a.mu.Lock()
	selected := map[string]*providerWorker{}
	for key, w := range a.workers {
		if strings.HasPrefix(key, prefix) {
			selected[key] = w
			w.cancel()
		}
	}
	a.mu.Unlock()
	var err error
	for key, w := range selected {
		err = errors.Join(err, a.cleanup(ctx, key, w))
	}
	return err
}

func (a *RealProviderWorkerAdapter) cleanup(ctx context.Context, key string, worker *providerWorker) error {
	worker.cleanupOnce.Do(func() {
		var err error
		if err = a.kernel.TXBeginStop(ctx, worker.binding); err == nil {
			var proofErr error
			var proof runner.StopProof
			proof, proofErr = worker.session.Stop(ctx)
			if proofErr != nil {
				err = proofErr
			} else {
				err = a.kernel.TXConfirmStopped(ctx, worker.binding, proof)
			}
		}
		if closeErr := worker.runtime.CloseReservation(context.Background(), worker.reservation, "worker_cleanup"); err == nil {
			err = closeErr
		}
		worker.mu.Lock()
		worker.cleanupErr = err
		worker.mu.Unlock()
		close(worker.done)
	})
	select {
	case <-worker.done:
	case <-ctx.Done():
		return ctx.Err()
	}
	a.mu.Lock()
	if a.workers[key] == worker {
		delete(a.workers, key)
	}
	a.mu.Unlock()
	worker.mu.Lock()
	defer worker.mu.Unlock()
	return worker.cleanupErr
}

// cleanupAndLog surfaces cleanup failures that used to be discarded; a session
// left in 'stopping' is finalized later by the kernel stop sweep.
func (a *RealProviderWorkerAdapter) cleanupAndLog(key string, worker *providerWorker) {
	if err := a.cleanup(context.Background(), key, worker); err != nil {
		slog.Error("worker cleanup failed; stop sweep will finalize once the process is gone", "session", worker.binding.SessionID(), "error", err)
	}
}

// ownsSession reports whether a worker of this adapter still manages the session.
func (a *RealProviderWorkerAdapter) ownsSession(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, w := range a.workers {
		if w.binding.SessionID() == id {
			return true
		}
	}
	return false
}

func (a *RealProviderWorkerAdapter) stopUnactivated(ctx context.Context, binding kernel.Binding, session provider.Session) error {
	if err := a.kernel.TXBeginStop(ctx, binding); err != nil {
		return err
	}
	proof, err := session.Stop(ctx)
	if err != nil {
		return err
	}
	return a.kernel.TXConfirmStopped(ctx, binding, proof)
}

func (a *RealProviderWorkerAdapter) Close() {
	a.dispatchMu.Lock()
	defer a.dispatchMu.Unlock()
	_ = a.stopWorkers(context.Background(), "")
}

func codexTurnOptions(profile provider.ExecutionProfile) codex.TurnOptions {
	return codex.TurnOptions{Policy: &profile.TransportPolicy, UnlimitedTools: profile.ToolCallLimit == 0, ToolCallLimit: profile.ToolCallLimit}
}

func (a *RealProviderWorkerAdapter) recordLifecycle(binding kernel.Binding, phase, reason string, pid int, processCreated, pidAttached bool) error {
	_, err := a.kernel.TXRecordProviderLifecycle(context.Background(), binding, kernel.ProviderLifecycleEvent{Phase: phase, ReasonCode: reason, ProcessPID: pid, ProcessCreated: processCreated, PIDAttached: pidAttached}, "provider-lifecycle-"+phase+"-"+binding.SessionID())
	return err
}

func (a *RealProviderWorkerAdapter) recordLifecycleFailure(binding kernel.Binding, category, safeMessage string) error {
	_, err := a.kernel.TXRecordProviderLifecycle(context.Background(), binding, kernel.ProviderLifecycleEvent{Phase: "pre_initialize_failure", ReasonCode: category, SafeMessage: safeMessage}, "lifecycle-failure-"+category+"-"+binding.SessionID())
	return err
}

func lifecycleFailureCategory(err error, fallback string) string {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return "context_cancelled"
	}
	return fallback
}

var _ WorkerAdapter = (*RealProviderWorkerAdapter)(nil)
