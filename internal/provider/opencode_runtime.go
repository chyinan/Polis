package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"polis/internal/codex"
	"polis/internal/runner"
)

type OpenCodeRuntime struct {
	workerReservations
	binary  string
	profile ExecutionProfile
	surface ToolSurface
}

func FindOpenCode() (string, error) {
	if path := os.Getenv("POLIS_OPENCODE_BINARY"); path != "" {
		return filepath.Abs(path)
	}
	if runtime.GOOS != "windows" {
		return exec.LookPath("opencode")
	}
	if path, err := exec.LookPath("opencode.exe"); err == nil {
		return path, nil
	}
	// npm installs a cmd/PowerShell launcher. Run its native executable directly.
	var dirs []string
	if shim, err := exec.LookPath("opencode.cmd"); err == nil {
		dirs = append(dirs, filepath.Dir(shim))
	}
	dirs = append(dirs, filepath.Join(os.Getenv("APPDATA"), "npm"))
	for _, dir := range dirs {
		p := filepath.Join(dir, "node_modules", "@opencode", "cli", "bin", "opencode.exe")
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
			return p, nil
		}
	}
	return "", errors.New("OpenCode executable not found; install OpenCode or set POLIS_OPENCODE_BINARY")
}

func NewOpenCodeRuntime(model, effort string, limit int) *OpenCodeRuntime {
	bin, _ := FindOpenCode()
	surface := ProductToolSurface()
	return &OpenCodeRuntime{binary: bin, surface: surface, profile: ExecutionProfile{Model: model, Effort: effort, Profile: model + "/" + effort, Purpose: "product-artifact", ToolCallLimit: limit, ExecutionEnvelope: surface.ManifestDigest, ToolSurfaceQualification: ProductToolSurfaceQualification, TransportPolicy: codex.DefaultTransportPolicy()}}
}
// NewProductOpenCodeRuntime is the product-worker OpenCode runtime used by
// cmd/polis: NewOpenCodeRuntime with the delegation-enabled product surface,
// so real employees are offered polis_task_delegate and polis_task_redirect.
// Maintenance runtimes are
// derived separately and keep their own tool surfaces.
func NewProductOpenCodeRuntime(model, effort string, limit int) *OpenCodeRuntime {
	r := NewOpenCodeRuntime(model, effort, limit)
	r.surface = ProductToolSurfaceWithDelegation()
	r.profile.ExecutionEnvelope = r.surface.ManifestDigest
	return r
}
func (r *OpenCodeRuntime) Mode() string                       { return "opencode" }
func (r *OpenCodeRuntime) ToolSurface() ToolSurface           { return r.surface }
func (r *OpenCodeRuntime) ExecutionProfile() ExecutionProfile { return r.profile }
func (r *OpenCodeRuntime) Readiness(ctx context.Context) error {
	if r.binary == "" {
		return errors.New("OpenCode is not installed")
	}
	if info, err := os.Stat(r.binary); err != nil || !info.Mode().IsRegular() {
		return errors.New("OpenCode executable is unavailable")
	}
	if runtime.GOOS == "linux" {
		if _, err := exec.LookPath(r.binary); err != nil {
			return fmt.Errorf("OpenCode executable is unavailable: %w", err)
		}
	}
	if !strings.Contains(r.profile.Model, "/") || strings.TrimSpace(r.profile.Effort) == "" || r.profile.ToolCallLimit < 0 {
		return errors.New("OpenCode requires provider/model and an effort or default")
	}
	return ctx.Err()
}
func (r *OpenCodeRuntime) Reserve(ctx context.Context, a ExecutionAuthorization) (Reservation, error) {
	return r.reserve(ctx, a, r.Mode(), r.profile, r.surface)
}
func (r *OpenCodeRuntime) Start(ctx context.Context, o SessionStartOptions) (Session, error) {
	if err := r.consumeBusinessStartReservation(o); err != nil {
		return nil, err
	}
	if err := r.Readiness(ctx); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "polis-opencode-")
	if err != nil {
		return nil, err
	}
	perms := []map[string]string{{"action": "*", "resource": "*", "effect": "deny"}, {"action": "polis_*", "resource": "*", "effect": "allow"}}
	agent := map[string]any{"mode": "primary", "system": "You are a Polis employee. Use only the supplied polis tools to read assignments, collaborate, validate and submit the requested artifact.", "permissions": perms}
	bridge, err := serveOpenCodeTools(o.ToolSurface, r.profile.ToolCallLimit)
	if err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	localServer := map[string]any{"type": "remote", "url": bridge.endpoint, "headers": map[string]string{"Authorization": "Bearer {env:POLIS_OPENCODE_SESSION}"}, "oauth": false, "codemode": false}
	if r.profile.ToolSurfaceQualification == maintenanceToolSurfaceQualification {
		localServer["timeout"] = map[string]int64{"execution": r.profile.TransportPolicy.TotalTurnDeadline.Milliseconds()}
	}
	model := r.profile.Model
	if r.profile.Effort != "default" {
		model += "#" + r.profile.Effort
	}
	config, _ := json.Marshal(map[string]any{"model": model, "warming": false, "mcp": map[string]any{"servers": map[string]any{"polis": localServer}}, "default_agent": "polis", "agents": map[string]any{"polis": agent}})
	if err = os.WriteFile(filepath.Join(dir, "opencode.json"), config, 0600); err != nil {
		bridge.server.Close()
		os.RemoveAll(dir)
		return nil, err
	}
	env := openCodeEnvironment()
	env = append(env, "POLIS_OPENCODE_SESSION="+bridge.token)
	proc, err := runner.StartWithWorkingDir(o.SessionID, []string{r.binary, "acp"}, env, dir)
	if err != nil {
		bridge.server.Close()
		os.RemoveAll(dir)
		return nil, err
	}
	session := &openCodeSession{process: proc, dir: dir, bridge: bridge, profile: r.profile, messages: make(chan acpMessage, 32), stop: make(chan struct{})}
	go io.Copy(io.Discard, proc.Err)
	go session.read()
	return session, nil
}

type acpMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *struct {
		Code    int
		Message string
	} `json:"error,omitempty"`
}
type openCodeSession struct {
	process        *runner.Process
	dir            string
	profile        ExecutionProfile
	bridge         *openCodeTools
	messages       chan acpMessage
	stop           chan struct{}
	catalogSession string
	next           int
	once           sync.Once
}

func (s *openCodeSession) Process() *runner.Process { return s.process }
func (s *openCodeSession) read() {
	defer close(s.messages)
	scan := bufio.NewScanner(s.process.Out)
	scan.Buffer(make([]byte, 64<<10), 8<<20)
	for scan.Scan() {
		var msg acpMessage
		if err := json.Unmarshal(scan.Bytes(), &msg); err != nil {
			return
		}
		select {
		case s.messages <- msg:
		case <-s.stop:
			return
		}
	}
}
func (s *openCodeSession) write(ctx context.Context, message any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	written := make(chan error, 1)
	go func() {
		written <- json.NewEncoder(s.process.In).Encode(message)
	}()
	select {
	case <-ctx.Done():
		// An interrupted write may leave a partial ACP message. Close this
		// session's input and wait for the writer to exit before returning.
		_ = s.process.In.Close()
		<-written
		return ctx.Err()
	case err := <-written:
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return err
		}
	}
	return nil
}
func (s *openCodeSession) request(ctx context.Context, method string, params any, out any) error {
	s.next++
	id := s.next
	if err := s.write(ctx, map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-s.stop:
			return context.Canceled
		case msg, ok := <-s.messages:
			if !ok {
				return errors.New("OpenCode ACP disconnected")
			}
			if msg.Method != "" {
				if err := s.handleAgentMessage(ctx, msg); err != nil {
					return err
				}
				continue
			}
			if string(msg.ID) != fmt.Sprint(id) {
				continue
			}
			if msg.Error != nil {
				return fmt.Errorf("OpenCode %s failed (ACP %d): %s", method, msg.Error.Code, msg.Error.Message)
			}
			return json.Unmarshal(msg.Result, out)
		}
	}
}
func (s *openCodeSession) handleAgentMessage(ctx context.Context, msg acpMessage) error {
	if msg.Method == "session/update" {
		var p struct {
			SessionID string
			Update    struct {
				SessionUpdate     string
				AvailableCommands []struct{ Name string }
			}
		}
		if json.Unmarshal(msg.Params, &p) == nil && p.Update.SessionUpdate == "available_commands_update" {
			for _, command := range p.Update.AvailableCommands {
				if command.Name == "polis:assignment" {
					s.catalogSession = p.SessionID
					break
				}
			}
		}
	}
	if len(msg.ID) != 0 {
		reply := map[string]any{"jsonrpc": "2.0", "id": msg.ID}
		if msg.Method == "session/request_permission" {
			reply["result"] = map[string]any{"outcome": map[string]string{"outcome": "cancelled"}}
		} else {
			reply["error"] = map[string]any{"code": -32601, "message": "unsupported client request"}
		}
		return s.write(ctx, reply)
	}
	return nil
}
func (s *openCodeSession) Initialize(ctx context.Context, policy codex.TransportPolicy) error {
	ctx, cancel := context.WithTimeout(ctx, policy.InitializeTimeout)
	defer cancel()
	var reply struct {
		ProtocolVersion   int
		AgentCapabilities struct{ MCPCapabilities struct{ HTTP bool } }
	}
	if err := s.request(ctx, "initialize", map[string]any{"protocolVersion": 1, "clientCapabilities": map[string]any{}, "clientInfo": map[string]string{"name": "Polis", "version": "1"}}, &reply); err != nil {
		return err
	}
	if reply.ProtocolVersion != 1 || !reply.AgentCapabilities.MCPCapabilities.HTTP {
		return errors.New("OpenCode must support ACP v1 with HTTP MCP servers")
	}
	return nil
}

type acpOption struct {
	ID           string
	CurrentValue string
}

func (s *openCodeSession) StartThread(ctx context.Context, o ThreadStartOptions) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, s.profile.TransportPolicy.StartAcknowledgement)
	defer cancel()
	var reply struct {
		SessionID     string
		ConfigOptions []acpOption
	}
	if err := s.request(ctx, "session/new", map[string]any{"cwd": s.dir, "mcpServers": []any{}}, &reply); err != nil {
		return "", err
	}
	if reply.SessionID == "" {
		return "", errors.New("OpenCode returned an empty session ID")
	}
	options := reply.ConfigOptions
	for _, setting := range []acpOption{{"mode", "polis"}, {"model", o.Model}, {"effort", o.Effort}} {
		found := false
		alreadySelected := false
		for _, option := range options {
			if option.ID == setting.ID {
				found = true
				alreadySelected = option.CurrentValue == setting.CurrentValue
				break
			}
		}
		if alreadySelected {
			continue
		}
		if !found && setting.ID == "effort" && setting.CurrentValue == "default" {
			continue
		}
		var result struct{ ConfigOptions []acpOption }
		if err := s.request(ctx, "session/set_config_option", map[string]any{"sessionId": reply.SessionID, "configId": setting.ID, "value": setting.CurrentValue}, &result); err != nil {
			return "", err
		}
		options = result.ConfigOptions
		matched := false
		for _, option := range options {
			if option == setting {
				matched = true
				break
			}
		}
		if !matched {
			return "", fmt.Errorf("OpenCode did not select requested %s %q", setting.ID, setting.CurrentValue)
		}
	}
	// The session/new acknowledgement can precede OpenCode installing MCP
	// tools into the model catalog. Its command update confirms discovery.
	for s.catalogSession != reply.SessionID {
		select {
		case <-ctx.Done():
			return "", fmt.Errorf("OpenCode did not load the Polis tools: %w", ctx.Err())
		case <-s.stop:
			return "", context.Canceled
		case msg, ok := <-s.messages:
			if !ok {
				return "", errors.New("OpenCode disconnected during discovery")
			}
			if err := s.handleAgentMessage(ctx, msg); err != nil {
				return "", err
			}
		}
	}
	// OpenCode 2.1 publishes available_commands_update before its model tool
	// cache refreshes. Immediate prompts reproducibly received zero tools on
	// 2.1.2 even after MCP discovery. Allow that debounce to finish once.
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
		return "", ctx.Err()
	case <-s.stop:
		return "", context.Canceled
	}
	return reply.SessionID, nil
}
func (s *openCodeSession) Turn(ctx context.Context, thread, prompt string, opts codex.TurnOptions, h ToolHandler) (TurnResult, error) {
	ctx, cancel := context.WithTimeout(ctx, s.profile.TransportPolicy.TotalTurnDeadline)
	defer cancel()
	res := TurnResult{NativeSessionID: thread, StartedAt: time.Now().UTC(), State: "failed"}
	if err := ctx.Err(); err != nil {
		res.FinishedAt = time.Now().UTC()
		return res, err
	}
	res.ProviderEgress = 1
	handler := h
	if opts.CompactionState != nil {
		handler = withOpenCodeCompactionRecovery(ctx, opts.CompactionState, res.StartedAt, h)
	}
	s.bridge.setHandler(handler)
	var reply struct {
		StopReason string
		Usage      struct{ InputTokens, OutputTokens, TotalTokens int64 }
	}
	err := s.request(ctx, "session/prompt", map[string]any{"sessionId": thread, "prompt": []any{map[string]string{"type": "text", "text": prompt}}}, &reply)
	res.ToolCalls = s.bridge.setHandler(nil)
	res.FinishedAt = time.Now().UTC()
	res.Usage.Total.InputTokens = reply.Usage.InputTokens
	res.Usage.Total.OutputTokens = reply.Usage.OutputTokens
	res.Usage.Total.TotalTokens = reply.Usage.TotalTokens
	if err != nil {
		return res, err
	}
	res.Outcome = reply.StopReason
	if reply.StopReason != "end_turn" {
		return res, fmt.Errorf("OpenCode stopped: %s", reply.StopReason)
	}
	res.State = "completed"
	res.TurnCompleted = true
	return res, nil
}
func (s *openCodeSession) Stop(ctx context.Context) (runner.StopProof, error) {
	s.once.Do(func() {
		close(s.stop)
		s.bridge.server.Close()
		s.process.In.Close()
		done := make(chan struct{})
		go func() { _ = s.process.WaitError(); close(done) }()
		select {
		case <-done:
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	})
	proof, err := s.process.Stop()
	if err == nil {
		_ = s.process.Out.Close()
		_ = s.process.Err.Close()
		// Termination is confirmed; remove this session's private runtime
		// directory including any files the child wrote into it.
		if s.dir != "" && strings.HasPrefix(filepath.Base(s.dir), "polis-opencode-") {
			_ = os.RemoveAll(s.dir)
		}
	}
	return proof, err
}

func openCodeEnvironment() []string {
	var env []string
	var bypass []string
	for _, entry := range append(os.Environ(), openCodeSystemProxy()...) {
		key, value, _ := strings.Cut(entry, "=")
		key = strings.ToUpper(key)
		switch {
		case key == "NO_PROXY":
			bypass = append(bypass, value)
		case strings.HasPrefix(key, "POLIS_"), strings.HasPrefix(key, "PG"), key == "DATABASE_URL": // backend-only
		default:
			env = append(env, entry)
		}
	}
	bypass = append(bypass, "localhost", "127.0.0.1", "::1")
	noProxy := strings.Join(bypass, ",")
	env = append(env, "NO_PROXY="+noProxy)
	if runtime.GOOS != "windows" {
		env = append(env, "no_proxy="+noProxy)
	}
	return env
}

func ListOpenCodeModels(ctx context.Context) (CodexModelCatalog, error) {
	var catalog CodexModelCatalog
	bin, err := FindOpenCode()
	if err != nil {
		return catalog, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := openCodeCommand(ctx, bin, "models", "--standalone")
	cmd.Env = openCodeEnvironment()
	cmd.Dir = os.TempDir()
	output, err := cmd.Output()
	if err != nil {
		return catalog, errors.New("OpenCode model catalog unavailable; check opencode models")
	}
	return openCodeModelCatalog(string(output)), nil
}

func openCodeModelCatalog(output string) CodexModelCatalog {
	catalog := CodexModelCatalog{Models: []CodexModelOption{}}
	seen := make(map[string]bool)
	for _, line := range strings.Split(output, "\n") {
		id := strings.TrimSpace(line)
		name, model, ok := strings.Cut(id, "/")
		if !ok || name == "" || model == "" || strings.ContainsAny(id, " \t\x1b") || seen[id] {
			continue
		}
		seen[id] = true
		catalog.Models = append(catalog.Models, CodexModelOption{Model: id, DisplayName: id, DefaultReasoningEffort: "default", SupportedReasoningEfforts: []CodexReasoningEffortOption{}})
	}
	return catalog
}
