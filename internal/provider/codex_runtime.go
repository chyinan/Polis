// pattern: Imperative Shell
package provider

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"polis/internal/codex"
	"polis/internal/runner"
)

type CodexRuntimeConfig struct {
	Binary              string
	HelperBinary        string
	RuntimeManifestPath string
	AuthFile            string
	Root                string
	EvidenceRoot        string
	Model               string
	Effort              string
	ExpectedVersion     string
	BinarySHA256        string
	HelperSHA256        string
	TransportPolicy     codex.TransportPolicy
	ToolSurface         ToolSurface
	Purpose             string

	ExecutionEnvelope        string
	ToolSurfaceQualification string

	ToolCallLimit int
}

type CodexRuntime struct {
	config  CodexRuntimeConfig
	surface ToolSurface
	workerReservations
}

func NewCodexRuntime(config CodexRuntimeConfig) *CodexRuntime {
	if config.ToolSurface.ToolCount == 0 {
		config.ToolSurface = ProductToolSurface()
	}
	if config.Purpose == "" {
		config.Purpose = "product-artifact"
	}
	if config.ExecutionEnvelope == "" {
		config.ExecutionEnvelope = config.ToolSurface.ManifestDigest
	}
	if config.ToolSurfaceQualification == "" {
		config.ToolSurfaceQualification = ProductToolSurfaceQualification
	}
	if config.Effort == "" {
		config.Effort = "medium"
	}
	return &CodexRuntime{config: config, surface: config.ToolSurface}
}

func (r *CodexRuntime) Mode() string             { return "real" }
func (r *CodexRuntime) ToolSurface() ToolSurface { return r.surface }
func (r *CodexRuntime) ExecutionProfile() ExecutionProfile {
	return ExecutionProfile{Model: r.config.Model, Effort: r.config.Effort, Profile: r.config.Model + "/" + r.config.Effort, ToolCallLimit: r.config.ToolCallLimit, Purpose: r.config.Purpose, ExecutionEnvelope: r.config.ExecutionEnvelope, ToolSurfaceQualification: r.config.ToolSurfaceQualification, TransportPolicy: r.config.TransportPolicy}
}
func (r *CodexRuntime) Readiness(ctx context.Context) error {
	if r.config.Binary == "" || r.config.AuthFile == "" || r.config.Root == "" || r.config.EvidenceRoot == "" || r.config.Model == "" || r.config.Effort == "" {
		return errors.New("real provider runtime configuration is incomplete")
	}
	binaryInfo, err := os.Stat(r.config.Binary)
	if err != nil {
		return fmt.Errorf("real provider binary unavailable: %w", err)
	}
	if !binaryInfo.Mode().IsRegular() {
		return errors.New("real provider binary unavailable: expected a regular file")
	}
	authInfo, err := os.Stat(r.config.AuthFile)
	if err != nil {
		return fmt.Errorf("real provider auth source unavailable: %w", err)
	}
	if !authInfo.Mode().IsRegular() {
		return errors.New("real provider auth source unavailable: expected a regular file")
	}
	rootInfo, err := os.Stat(r.config.Root)
	if err == nil {
		if !rootInfo.IsDir() {
			return errors.New("real provider runtime root unavailable: expected a directory")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("real provider runtime root unavailable: %w", err)
	}
	evidenceInfo, err := os.Stat(r.config.EvidenceRoot)
	if err == nil {
		if !evidenceInfo.IsDir() {
			return errors.New("real provider evidence root unavailable: expected a directory")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("real provider evidence root unavailable: %w", err)
	}
	if err := r.config.TransportPolicy.Validate(); err != nil {
		return err
	}
	return ctx.Err()
}

func (r *CodexRuntime) Reserve(ctx context.Context, authorization ExecutionAuthorization) (Reservation, error) {
	return r.reserve(ctx, authorization, r.Mode(), r.ExecutionProfile(), r.surface)
}

func (r *CodexRuntime) Start(ctx context.Context, options SessionStartOptions) (Session, error) {
	if err := r.consumeBusinessStartReservation(options); err != nil {
		return nil, err
	}
	if err := r.Readiness(ctx); err != nil {
		return nil, err
	}
	session, err := r.startNativeProcessSession(options.SessionID, "cmd/polis serve -> RealProviderWorkerAdapter -> CodexRuntime.Start", false, options.TaskID, options.Memory)
	if err != nil {
		return nil, err
	}
	return session, nil
}

func (r *CodexRuntime) startModelCatalogSession(sessionID, launcher string) (*codexSession, error) {
	return r.startNativeProcessSession(sessionID, launcher, true, "", "")
}

func (r *CodexRuntime) startNativeProcessSession(sessionID, launcher string, modelCatalog bool, taskID, memory string) (*codexSession, error) {
	home := filepath.Join(r.config.Root, sessionID, "home")
	authSnapshotPath := ""
	if runtime.GOOS == "windows" && r.config.AuthFile != "" {
		authSnapshotPath = filepath.Join(home, "auth.json")
		if _, err := os.Stat(authSnapshotPath); err == nil {
			return nil, errors.New("provider credential snapshot already exists; refusing to overwrite or retry")
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	if err := os.MkdirAll(home, 0700); err != nil {
		return nil, err
	}
	if !modelCatalog {
		if err := writeSessionMemory(home, memory); err != nil {
			_ = removeCredentialSnapshot(authSnapshotPath)
			return nil, err
		}
	}
	args, err := runner.NativeArgsWithTransportPolicy(r.config.Binary, home, r.config.AuthFile, "", runner.NativeTransportPolicyNativeDefault)
	if err != nil {
		if cleanupErr := removeCredentialSnapshot(authSnapshotPath); cleanupErr != nil {
			return nil, fmt.Errorf("%v; credential snapshot cleanup failed: %w", runner.ClassifyRuntimePreparationFailure(err), cleanupErr)
		}
		return nil, runner.ClassifyRuntimePreparationFailure(err)
	}
	var recovery *codex.CompactionRecovery
	if !modelCatalog {
		recovery, err = codex.NewCompactionRecovery(home, taskID)
		if err != nil {
			_ = removeCredentialSnapshot(authSnapshotPath)
			return nil, err
		}
		args = append(args, "-c", "features.hooks=true")
	}
	environment := runner.NativeEnvironment(home)
	spec, err := runner.NewProcessLaunchSpec(args, environment, "", runner.ProcessLaunchDirectories{
		RuntimeRoot: r.config.Root, RuntimeHome: home, TempDirectory: filepath.Join(home, "tmp"), EvidenceRoot: filepath.Join(r.config.EvidenceRoot, sessionID),
	})
	if err != nil {
		if cleanupErr := removeCredentialSnapshot(authSnapshotPath); cleanupErr != nil {
			return nil, fmt.Errorf("%v; credential snapshot cleanup failed: %w", err, cleanupErr)
		}
		return nil, err
	}
	spec.Launcher = "cmd/polis serve -> RealProviderWorkerAdapter -> CodexRuntime.Start"
	spec.PreLaunchLifecycle = []string{"session_reservation", "readiness", "credential_snapshot", "native_args", "canonical_process_launch", "protocol_client"}
	if modelCatalog {
		spec.Launcher = "cmd/polis settings -> Codex model/list"
		spec.PreLaunchLifecycle = []string{"credential_snapshot", "native_args", "canonical_process_launch", "protocol_client", "model_list_only"}
	}
	if launcher != "" {
		spec.Launcher = launcher
	}
	process, err := runner.StartWithLaunchSpec(sessionID, spec)
	if err != nil {
		if cleanupErr := removeCredentialSnapshot(authSnapshotPath); cleanupErr != nil {
			return nil, fmt.Errorf("%v; credential snapshot cleanup failed: %w", err, cleanupErr)
		}
		return nil, err
	}
	evidence := filepath.Join(r.config.EvidenceRoot, sessionID)
	var client *codex.Client
	if modelCatalog {
		client, err = codex.NewForModelCatalog(process, evidence, r.config.ExpectedVersion)
	} else {
		client, err = codex.NewWithModelAndVersion(process, evidence, r.config.Model, r.config.ExpectedVersion)
	}
	if err != nil {
		failure := runner.ClassifyPostStartFailure(err, true, process.PID(), process.HasExited())
		if _, stopErr := process.Stop(); stopErr != nil {
			return nil, fmt.Errorf("%v; provider process stop failed: %w", failure, stopErr)
		}
		if cleanupErr := removeCredentialSnapshot(authSnapshotPath); cleanupErr != nil {
			return nil, fmt.Errorf("%v; credential snapshot cleanup failed: %w", failure, cleanupErr)
		}
		return nil, failure
	}
	client.UseCompactionRecovery(recovery)
	return &codexSession{client: client, process: process, config: r.config, credentialSnapshotPath: authSnapshotPath}, nil
}

type codexSession struct {
	client                 *codex.Client
	process                *runner.Process
	config                 CodexRuntimeConfig
	credentialSnapshotPath string
}

func (s *codexSession) Process() *runner.Process { return s.process }
func (s *codexSession) InitializationEvidence() codex.InitializeLifecycleEvidence {
	return s.client.InitializationEvidence()
}
func (s *codexSession) Initialize(ctx context.Context, policy codex.TransportPolicy) error {
	return s.client.InitializeWithPolicy(ctx, policy)
}
func (s *codexSession) StartThread(ctx context.Context, options ThreadStartOptions) (string, error) {
	return s.startThreadWithInstructions(ctx, options, "You are one Polis product employee. Use only the registered Polis employee tools; do not use shell, web, native sub-agent delegation, external MCP or account tools; use polis_task_delegate to hand a sub-goal to a teammate; use polis_task_redirect to change or withdraw a sub-goal you delegated yourself (it only acts on your own delegated child tasks).")
}
func (s *codexSession) startThreadWithInstructions(ctx context.Context, options ThreadStartOptions, instructions string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, s.config.TransportPolicy.StartAcknowledgement)
	defer cancel()
	return s.client.StartThreadWithTools(ctx, options.Effort, options.Tools, instructions)
}
func (s *codexSession) Turn(ctx context.Context, thread, prompt string, options codex.TurnOptions, handler ToolHandler) (TurnResult, error) {
	started := time.Now().UTC()
	result, err := s.client.TurnWithOptions(ctx, thread, s.config.Effort, prompt, options, handler)
	return TurnResult{State: result.State, Outcome: codex.ClassifyTurnOutcome(result, err), ProviderEgress: 1, ReconnectAttemptCount: result.ReconnectAttemptCount, TurnCompleted: result.State == "completed", Usage: result.Usage, StartedAt: started, FinishedAt: time.Now().UTC()}, err
}
func (s *codexSession) Stop(_ context.Context) (runner.StopProof, error) {
	s.client.Close()
	return stopCodexProcessAndRemoveCredentialSnapshot(s.process, s.credentialSnapshotPath)
}

func stopCodexProcessAndRemoveCredentialSnapshot(process *runner.Process, snapshotPath string) (runner.StopProof, error) {
	proof, err := process.Stop()
	if err != nil {
		return proof, err
	}
	if err = removeCredentialSnapshot(snapshotPath); err != nil {
		return proof, fmt.Errorf("credential snapshot cleanup failed: %w", err)
	}
	return proof, nil
}

func removeCredentialSnapshot(path string) error {
	if path == "" {
		return nil
	}
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
