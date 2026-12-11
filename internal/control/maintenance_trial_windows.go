package control

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"polis/internal/core"
	"polis/internal/maintenance"
)

var trialCommit = regexp.MustCompile("^(?:[0-9a-f]{40}|[0-9a-f]{64})$")

// The Windows supervisor supplies the operator scripts separately from every
// employee worktree. Neither commands nor script paths come from an employee.
func trialCommand(ctx context.Context) (*exec.Cmd, error) {
	engine, err := maintenance.EnvironmentEngine()
	if err != nil {
		return nil, errors.New("请配置自进化公司的维修源码和工作区")
	}
	directory := os.Getenv("POLIS_MAINTENANCE_OPERATOR_SCRIPTS")
	if !filepath.IsAbs(directory) {
		return nil, errors.New("请使用已登记维修源码的 Windows Polis 桌面版试跑")
	}
	directory, err = filepath.EvalSymlinks(directory)
	if err != nil {
		return nil, errors.New("独立试跑工具目录不可用")
	}
	for _, root := range []string{engine.Repository, engine.StateRoot} {
		resolved, err := filepath.EvalSymlinks(root)
		if os.IsNotExist(err) && root == engine.StateRoot {
			continue // Created on first dispatch.
		}
		if err != nil {
			return nil, errors.New("维修源码或工作区不可用")
		}
		if relative, err := filepath.Rel(resolved, directory); err == nil && filepath.IsLocal(relative) {
			return nil, errors.New("试跑工具必须位于维修仓库和员工工作区之外")
		}
	}
	for _, name := range []string{"try-maintenance-version.ps1", "maintenance-backend.Dockerfile", "maintenance-trial-proxy.conf"} {
		path := filepath.Join(directory, name)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			return nil, errors.New("安装目录中的隔离试跑工具不完整")
		}
	}
	addr, err := netip.ParseAddrPort(os.Getenv("POLIS_WORKBENCH_ADDR"))
	if err != nil || addr.Addr().String() != "127.0.0.1" || addr.Port() == 0 || os.Getenv("POLIS_DESKTOP_SESSION_TOKEN") == "" {
		return nil, errors.New("隔离试跑需要已登录的本地桌面会话")
	}
	shell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	if !filepath.IsAbs(shell) || strings.HasPrefix(engine.Verification.Image, "-") {
		return nil, errors.New("请检查 Windows PowerShell 和验证镜像设置")
	}
	cmd := exec.CommandContext(ctx, shell, "-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass",
		"-File", filepath.Join(directory, "try-maintenance-version.ps1"),
		"-Repository", engine.Repository, "-WorkbenchUrl", "http://"+addr.String(),
		"-BuilderImage", engine.Verification.Image, "-SmokeOnly")
	cmd.Dir = directory
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	cmd.WaitDelay = 5 * time.Second
	for _, key := range []string{
		"SystemRoot", "WINDIR", "PATH", "PATHEXT", "ComSpec", "USERPROFILE", "LOCALAPPDATA", "APPDATA",
		"TEMP", "TMP", "ProgramData", "ProgramFiles", "ProgramFiles(x86)", "DOCKER_HOST", "DOCKER_CONTEXT", "DOCKER_CONFIG",
	} {
		if value, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	return cmd, nil
}

func checkMaintenanceTrial(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd, err := trialCommand(ctx)
	if err != nil {
		return core.ConflictError{CurrentState: "trial_setup_unavailable", Reason: err.Error()}
	}
	cmd.Args = append(cmd.Args, "-CheckTrialReady")
	return runTrialScript(ctx, cmd, "POLIS_TRIAL_READY")
}

func runMaintenanceTrial(ctx context.Context, companyID, caseID, baseCommit, candidateCommit string) error {
	if !core.ValidID(companyID) || !core.ValidID(caseID) || !trialCommit.MatchString(baseCommit) ||
		!trialCommit.MatchString(candidateCommit) || baseCommit == candidateCommit {
		return core.ConflictError{CurrentState: "trial_source_failed", Reason: "试跑需要有效的公司、工单和源码提交"}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// Let the operator script tear down its disposable database and network
	// on cancellation. The hard timeout is shorter than the promotion lease.
	run, cancel := context.WithTimeout(context.WithoutCancel(ctx), 25*time.Minute)
	defer cancel()
	cmd, err := trialCommand(run)
	if err != nil {
		return core.ConflictError{CurrentState: "trial_setup_unavailable", Reason: err.Error()}
	}
	cmd.Args = append(cmd.Args, "-AutomaticTrial")
	cmd.Env = append(cmd.Env, "POLIS_DESKTOP_SESSION_TOKEN="+os.Getenv("POLIS_DESKTOP_SESSION_TOKEN"),
		"POLIS_MAINTENANCE_TRIAL_COMPANY="+companyID, "POLIS_MAINTENANCE_TRIAL_CASE="+caseID,
		"POLIS_MAINTENANCE_TRIAL_BASE_COMMIT="+baseCommit, "POLIS_MAINTENANCE_TRIAL_CANDIDATE_COMMIT="+candidateCommit)
	receipt := strings.Join([]string{"POLIS_TRIAL_PASSED", companyID, caseID, baseCommit, candidateCommit}, " ")
	if err := runTrialScript(run, cmd, receipt); err != nil {
		return err
	}
	return ctx.Err()
}

type trialLogTail []byte

func (b *trialLogTail) Write(data []byte) (int, error) {
	const limit = 8192
	n := len(data)
	if len(data) > limit {
		data = data[len(data)-limit:]
	}
	keep := min(len(*b), limit-len(data))
	copy(*b, (*b)[len(*b)-keep:])
	*b = append((*b)[:keep], data...)
	return n, nil
}

func runTrialScript(ctx context.Context, cmd *exec.Cmd, receipt string) error {
	var stdout, stderr trialLogTail
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return core.ConflictError{CurrentState: "trial_timeout", Reason: "隔离试跑超时"}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return trialFailure(stderr)
	}
	last := strings.TrimRight(string(stdout), "\r\n")
	if last[strings.LastIndexByte(last, '\n')+1:] != receipt {
		return core.ConflictError{CurrentState: "trial_failed", Reason: "试跑回执与当前工单或源码版本不一致"}
	}
	return nil
}

// Only fixed stage descriptions cross the workbench boundary.
func trialFailure(stderr []byte) error {
	stages := map[string]string{
		"tools": "本地试跑工具", "approval": "自进化公司与审批记录", "source": "源码版本",
		"docker": "本地 Docker 服务", "builder": "Go 验证镜像", "database_image": "PostgreSQL 18 镜像",
		"proxy_image": "nginx:1.27-alpine 镜像", "frontend_image": "polis-maintenance-node:local 镜像（运行 prepare-maintenance-image.ps1 生成）", "build": "候选构建", "database": "临时数据库",
		"migration": "数据库迁移", "proxy": "本地试跑入口", "health": "候选启动与版本检查",
		"workload": "候选工作负载", "cleanup": "临时环境清理",
		"scope": "改动范围（只允许 Go 后端、SQL 迁移与前端文件）",
	}
	for _, line := range strings.Split(string(stderr), "\n") {
		stage, found := strings.CutPrefix(strings.TrimSpace(line), "POLIS_TRIAL_ERROR ")
		if name := stages[stage]; found && name != "" {
			code := "trial_" + stage + "_failed"
			switch stage {
			case "tools", "docker", "builder", "database_image", "proxy_image", "frontend_image":
				code = "trial_setup_unavailable"
			}
			return core.ConflictError{CurrentState: code, Reason: "隔离试跑失败，请检查" + name}
		}
	}
	return core.ConflictError{CurrentState: "trial_failed", Reason: "隔离试跑失败，请检查桌面试跑工具和 Docker"}
}
