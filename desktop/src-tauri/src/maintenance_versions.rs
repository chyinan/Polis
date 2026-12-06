use crate::supervisor::SupervisorState;
use serde::Deserialize;
use std::io::Read;
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};
use std::sync::Mutex;
use tauri::State;

static VERSION_ACTION: Mutex<()> = Mutex::new(());

#[derive(Clone, Copy, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum VersionAction {
    Trial,
    Activate,
    Revert,
}

#[derive(Clone)]
pub(crate) struct VersionTools {
    directory: PathBuf,
    repository: PathBuf,
    data_root: PathBuf,
}

impl VersionTools {
    pub(crate) fn for_profile(
        directory: PathBuf,
        repository: PathBuf,
        data_root: PathBuf,
    ) -> Option<Self> {
        if !cfg!(windows) {
            return None;
        }
        if !directory.is_absolute()
            || !repository.is_absolute()
            || !repository.is_dir()
            || !data_root.is_absolute()
        {
            return None;
        }
        let scripts = directory.canonicalize().ok()?;
        if data_root
            .canonicalize()
            .is_ok_and(|root| scripts.starts_with(root))
        {
            return None;
        }
        for name in [
            "try-maintenance-version.ps1",
            "reset-maintenance-version.ps1",
            "maintenance-backend.Dockerfile",
            "maintenance-trial-proxy.conf",
        ] {
            let path = scripts.join(name);
            if !path.is_file() || path.canonicalize().ok()? != path {
                return None;
            }
        }
        Some(Self {
            directory,
            repository,
            data_root,
        })
    }

    fn command(
        &self,
        action: VersionAction,
        company: &str,
        case: &str,
        endpoint: &str,
        token: &str,
    ) -> Result<Command, String> {
        validate_id(company)?;
        validate_id(case)?;
        let system = std::env::var_os("SystemRoot").ok_or("Windows PowerShell is unavailable")?;
        let mut command =
            Command::new(Path::new(&system).join("System32/WindowsPowerShell/v1.0/powershell.exe"));
        #[cfg(windows)]
        {
            use std::os::windows::process::CommandExt;
            command.creation_flags(0x0800_0000);
        }
        command
            .args([
                "-NoLogo",
                "-NoProfile",
                "-NonInteractive",
                "-ExecutionPolicy",
                "Bypass",
                "-File",
            ])
            .current_dir(&self.directory)
            .env_remove("PSModulePath")
            .env_remove("POLIS_DESKTOP_SESSION_TOKEN")
            .stdin(Stdio::null())
            .stdout(Stdio::null())
            .stderr(Stdio::piped());
        if endpoint
            .strip_prefix("http://127.0.0.1:")
            .and_then(|s| s.parse::<u16>().ok())
            .is_none_or(|port| port == 0)
            || token.is_empty()
        {
            return Err("维护工作台后端尚未就绪。".into());
        }
        command
            .arg(self.directory.join("try-maintenance-version.ps1"))
            .arg("-Repository")
            .arg(&self.repository)
            .arg("-WorkbenchUrl")
            .arg(endpoint)
            .arg("-SmokeOnly")
            .env("POLIS_MAINTENANCE_TRIAL_COMPANY", company)
            .env("POLIS_MAINTENANCE_TRIAL_CASE", case)
            .env("POLIS_DESKTOP_SESSION_TOKEN", token);
        if let Some(image) = std::env::var_os("POLIS_MAINTENANCE_IMAGE") {
            command.arg("-BuilderImage").arg(image);
        }
        match action {
            VersionAction::Trial => {}
            VersionAction::Activate => {
                command.arg("-ActivateForMaintenance").arg(&self.data_root);
            }
            VersionAction::Revert => {
                command.arg("-RevertForMaintenance").arg(&self.data_root);
            }
        }
        Ok(command)
    }
}

fn validate_id(id: &str) -> Result<(), String> {
    if (1..=80).contains(&id.len())
        && id
            .bytes()
            .all(|c| c.is_ascii_alphanumeric() || matches!(c, b'-' | b'_'))
    {
        Ok(())
    } else {
        Err("公司或工单编号无效。".into())
    }
}

#[tauri::command]
pub fn maintenance_version_available(state: State<'_, SupervisorState>) -> bool {
    state
        .inner
        .try_lock()
        .is_ok_and(|supervisor| supervisor.version_tools.is_some())
}

#[tauri::command]
pub async fn run_maintenance_version(
    state: State<'_, SupervisorState>,
    company_id: String,
    case_id: String,
    action: VersionAction,
) -> Result<String, String> {
    let (tools, runtime) = {
        let mut supervisor = state
            .inner
            .try_lock()
            .map_err(|_| "本地服务正在切换状态，请稍后重试。")?;
        let tools = supervisor
            .version_tools
            .clone()
            .ok_or("请登记匹配安装版的维修源码或配置本地维修环境。")?;
        (tools, supervisor.snapshot())
    };
    let mut command = tools.command(
        action,
        &company_id,
        &case_id,
        runtime.api_base_url.as_deref().unwrap_or(""),
        runtime.session_token.as_deref().unwrap_or(""),
    )?;
    tauri::async_runtime::spawn_blocking(move || {
        let _running = VERSION_ACTION
            .try_lock()
            .map_err(|_| "已有版本操作正在执行。")?;
        let mut child = command
            .spawn()
            .map_err(|_| "无法启动本地 PowerShell 维护脚本。")?;
        let mut tail = Vec::new();
        if let Some(mut stderr) = child.stderr.take() {
            let mut buf = [0; 4096];
            while let Ok(n) = stderr.read(&mut buf) {
                if n == 0 {
                    break;
                }
                let discard = (tail.len() + n).saturating_sub(8192);
                tail.drain(..discard);
                tail.extend_from_slice(&buf[..n]);
            }
        }
        let status = child.wait().map_err(|_| "无法读取维护脚本的退出状态。")?;
        if !status.success() {
            return Err(action_failure(&tail).to_owned());
        }
        Ok(match action {
            VersionAction::Trial => "候选版本已通过启动、迁移和健康检查。",
            VersionAction::Activate => "已选用候选版本。退出并重新打开维护工作台后生效。",
            VersionAction::Revert => "已选用原始版本。退出并重新打开维护工作台后生效。",
        }
        .to_owned())
    })
    .await
    .map_err(|_| "维护脚本执行中断。")?
}

// Docker and candidate process output may contain credentials or arbitrary text.
fn action_failure(stderr: &[u8]) -> &'static str {
    let error = String::from_utf8_lossy(stderr).to_ascii_lowercase();
    if error.contains("current maintenance owner") {
        "请在当前自进化公司的维护工单中操作。"
    } else if error.contains("different approved case")
        || error.contains("no selected maintenance version")
    {
        "请选择当前启用版本对应的工单。"
    } else if error.contains("approved base differs") {
        "候选的基线与已选版本不同。请基于当前版本重新发起维修。"
    } else if error.contains("go-only backend") {
        "启用只支持数据库与桌面文件保持兼容的 Go 后端修复。"
    } else {
        let stage = error
            .lines()
            .find_map(|line| line.trim().strip_prefix("polis_trial_error "));
        match stage {
            Some("tools") => "无法读取维护工具。请重新安装与桌面程序配套的维护脚本。",
            Some("approval") => "无法核对审批。请刷新工单，确认当前公司与已批准的提交。",
            Some("source") => "本地仓库缺少该工单对应的源码。请检查维护仓库中的候选提交与基线。",
            Some("docker") => "无法连接本机 Docker。请启动 Docker Desktop 的 Linux 引擎。",
            Some("builder") => "缺少审批记录中的 Go 验证镜像。请恢复该镜像或重新验证工单。",
            Some("database_image") => {
                "缺少 PostgreSQL 18 试运行镜像。请运行 docker pull postgres:18。"
            }
            Some("proxy_image") => "缺少试运行代理镜像。请运行 docker pull nginx:1.27-alpine。",
            Some("build") => "候选后端编译失败。请检查候选提交是否可在验证镜像中构建。",
            Some("database") => "临时 PostgreSQL 初始化失败。请检查 Docker 可用内存与磁盘空间。",
            Some("migration") => "候选在临时数据库上迁移失败。请检查该提交的数据库版本。",
            Some("proxy") => "无法连接本机试运行端口。请检查 Docker 的回环端口和目录共享。",
            Some("health") => "候选启动或版本校验失败。请检查后端启动逻辑及工单提交。",
            Some("workload") => "候选未通过临时公司的任务启动与取消测试。",
            Some("selection") => "版本选择失败。请核对当前基线与原始后端的备份。",
            Some("cleanup") => "临时容器清理失败。请检查 Docker Desktop 中的试运行资源。",
            _ if error.contains("join-path") => {
                "维护工具路径无法解析。请升级桌面程序及其维护脚本。"
            }
            _ => "维护脚本执行失败。请检查本地维护工具和工单详情。",
        }
    }
}

pub fn check_reported_revision(body: &[u8], expected: &str) -> Result<(), String> {
    let health: serde_json::Value =
        serde_json::from_slice(body).map_err(|_| "无法读取后端构建版本。")?;
    if health["runtimeRevision"].as_str() == Some(expected) {
        Ok(())
    } else {
        Err("后端报告的构建版本与已选源码不同。".into())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn confirms_exact_health_revision() {
        let body = br#"{"runtimeRevision":"abcd"}"#;
        assert!(check_reported_revision(body, "abcd").is_ok());
        assert!(check_reported_revision(body, "abc").is_err());
        assert!(check_reported_revision(b"{}", "abcd").is_err());
    }

    #[cfg(windows)]
    #[test]
    fn powershell_receives_identifiers_as_data() {
        let directory = std::env::temp_dir().join(format!("Polis tool {}", uuid::Uuid::new_v4()));
        std::fs::create_dir(&directory).unwrap();
        let script = directory.join("try-maintenance-version.ps1");
        std::fs::write(&script, r#"param([string]$Repository,[uri]$WorkbenchUrl,[switch]$SmokeOnly,[string]$BuilderImage)
if ($SmokeOnly -and $WorkbenchUrl.Port -eq 1234 -and $env:POLIS_DESKTOP_SESSION_TOKEN -ceq 'test-session' -and $env:POLIS_MAINTENANCE_TRIAL_COMPANY -ceq '-ActivateForMaintenance' -and $env:POLIS_MAINTENANCE_TRIAL_CASE -ceq 'case_A') { exit 0 }
exit 5"#).unwrap();
        let tools = VersionTools {
            directory: directory.clone(),
            repository: directory.clone(),
            data_root: directory.clone(),
        };
        let status = tools
            .command(
                VersionAction::Trial,
                "-ActivateForMaintenance",
                "case_A",
                "http://127.0.0.1:1234",
                "test-session",
            )
            .unwrap()
            .status()
            .unwrap();
        std::fs::remove_file(script).unwrap();
        std::fs::remove_dir(directory).unwrap();
        assert!(status.success());
    }

    #[test]
    fn reports_static_errors_and_rejects_path_shaped_ids() {
        assert!(validate_id("-case_15").is_ok());
        for invalid in ["", "a/b", " x", "a;exit", &"x".repeat(81)] {
            assert!(validate_id(invalid).is_err());
        }
        assert!(!action_failure(b"private-token-value in approval failure")
            .contains("private-token-value"));
        assert!(action_failure(b"Join-Path maintenance-backend.Dockerfile").contains("路径"));
        assert!(action_failure(b"POLIS_TRIAL_ERROR builder\r\nprivate").contains("验证镜像"));
        assert!(action_failure(b"POLIS_TRIAL_ERROR migration\r\ndocker failed").contains("迁移"));
    }

    #[cfg(windows)]
    #[test]
    fn source_identifiers_and_token_stay_out_of_powershell_arguments() {
        let tools = VersionTools {
            directory: "C:/scripts".into(),
            repository: "C:/repository".into(),
            data_root: "C:/maintenance".into(),
        };
        let token = "token-for-test";
        let cmd = tools
            .command(
                VersionAction::Activate,
                "-CaseId",
                "case-test",
                "http://127.0.0.1:1234",
                token,
            )
            .unwrap();
        assert!(cmd
            .get_args()
            .all(|arg| arg != token && arg != "-CaseId" && arg != "case-test"));
        assert!(cmd.get_args().any(|arg| arg == "-ActivateForMaintenance"));
        assert!(cmd
            .get_envs()
            .any(|(key, value)| key == "POLIS_DESKTOP_SESSION_TOKEN"
                && value == Some(token.as_ref())));
        assert!(tools
            .command(
                VersionAction::Trial,
                "id",
                "case",
                "http://localhost.example:1234",
                token
            )
            .is_err());
        assert!(tools
            .command(VersionAction::Revert, "id", "case", "", "")
            .is_err());
        let reset = tools
            .command(
                VersionAction::Revert,
                "id",
                "case",
                "http://127.0.0.1:1234",
                token,
            )
            .unwrap();
        assert!(reset.get_args().any(|arg| arg == "-RevertForMaintenance"));
        assert!(reset
            .get_envs()
            .any(|(key, value)| key == "POLIS_DESKTOP_SESSION_TOKEN"
                && value == Some(token.as_ref())));
    }
}
