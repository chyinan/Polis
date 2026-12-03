use crate::maintenance_versions::VersionTools;
use serde::Deserialize;
use sha2::{Digest, Sha256};
use std::fs::File;
use std::io;
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};

#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
struct RegisteredStock {
    scope_revision: String,
    base_commit: String,
    tree: String,
    sha256: String,
}

fn full_git_id(value: &str) -> bool {
    matches!(value.len(), 40 | 64)
        && value
            .bytes()
            .all(|c| c.is_ascii_hexdigit() && !c.is_ascii_uppercase())
}

fn binary_hash(path: &Path) -> Result<String, String> {
    let mut file = File::open(path).map_err(|_| "无法读取已登记的后端程序。")?;
    let mut sha = Sha256::new();
    io::copy(&mut file, &mut sha).map_err(|_| "无法核对后端程序摘要。")?;
    Ok(format!("{:x}", sha.finalize()))
}

fn verify_registration(root: &Path, installed: &Path) -> Result<(PathBuf, String), String> {
    let setup = "请登记与当前 Polis 安装版匹配的维修源码快照，或在启动前配置 POLIS_MAINTENANCE_REPOSITORY 和 POLIS_MAINTENANCE_STATE_ROOT。";
    let registered = root.canonicalize().map_err(|_| setup)?;
    let manifest = registered.join("stock-backend.json");
    let repository = registered.join("repository");
    if manifest.canonicalize().ok().as_ref() != Some(&manifest)
        || repository.canonicalize().ok().as_ref() != Some(&repository)
    {
        return Err(setup.into());
    }
    let stock: RegisteredStock =
        serde_json::from_reader(File::open(&manifest).map_err(|_| setup)?).map_err(|_| setup)?;
    if stock.scope_revision != "group-evolution-company@1"
        || !full_git_id(&stock.base_commit)
        || !full_git_id(&stock.tree)
        || stock.sha256.len() != 64
        || !full_git_id(&stock.sha256)
    {
        return Err(setup.into());
    }
    if binary_hash(installed)? != stock.sha256 {
        return Err(
            "当前安装版与已登记的维修源码版本不同。请登记当前安装版对应的构建与源码。".into(),
        );
    }
    let stored_binary = registered
        .join("versions")
        .join(&stock.base_commit)
        .join("polis.exe");
    if stored_binary.canonicalize().ok().as_ref() != Some(&stored_binary)
        || binary_hash(&stored_binary)? != stock.sha256
    {
        return Err("维修版本库的原始后端副本需要重新登记。".into());
    }
    let mut git = Command::new("git");
    #[cfg(windows)]
    {
        use std::os::windows::process::CommandExt;
        git.creation_flags(0x0800_0000);
    }
    // Resolve the frozen object even when a newer source snapshot is at HEAD.
    let output = git
        .arg("--git-dir")
        .arg(root.join("repository").join(".git"))
        .args([
            "rev-parse",
            "--verify",
            &format!("{}^{{tree}}", stock.base_commit),
        ])
        .env_remove("GIT_COMMON_DIR")
        .env_remove("GIT_NAMESPACE")
        .env_remove("GIT_OBJECT_DIRECTORY")
        .env_remove("GIT_ALTERNATE_OBJECT_DIRECTORIES")
        .stdin(Stdio::null())
        .output()
        .map_err(|_| "请安装 Git 并重启 Polis，以读取已登记的维修源码。")?;
    if !output.status.success() || String::from_utf8_lossy(&output.stdout).trim() != stock.tree {
        return Err("维修源码快照与登记的 Git 提交不一致，请重新登记。".into());
    }
    Ok((root.join("repository"), stock.base_commit))
}

fn bind_registered_source(
    command: &mut Command,
    profile: &Path,
    backend: &Path,
    desktop: &Path,
) -> Result<PathBuf, String> {
    let (repository, commit) = verify_registration(profile, backend)?;
    command
        .env("POLIS_MAINTENANCE_REPOSITORY", &repository)
        .env(
            "POLIS_MAINTENANCE_STATE_ROOT",
            desktop.join("runtime").join("maintenance-worktrees"),
        )
        .env("POLIS_MAINTENANCE_BASE_COMMIT", commit);
    Ok(repository)
}

pub fn configure_backend(
    command: &mut Command,
    backend: &Path,
    desktop_root: &Path,
    resources: Option<PathBuf>,
) -> Option<VersionTools> {
    command.env_remove("POLIS_MAINTENANCE_OPERATOR_SCRIPTS");
    let trial_root = std::env::var_os("POLIS_MAINTENANCE_TRIAL_ROOT")
        .map(PathBuf::from)
        .or_else(|| {
            std::env::var_os("LOCALAPPDATA")
                .map(|root| PathBuf::from(root).join("PolisMaintenance"))
        })?;
    let repository = if let Some(explicit) = std::env::var_os("POLIS_MAINTENANCE_REPOSITORY") {
        // The local operator's explicit backend configuration is authoritative.
        PathBuf::from(explicit)
    } else if std::env::var_os("POLIS_MAINTENANCE_STATE_ROOT").is_some() {
        return None;
    } else {
        match bind_registered_source(command, &trial_root, backend, desktop_root) {
            Ok(repository) => repository,
            Err(reason) => {
                command.env("POLIS_MAINTENANCE_SETUP_REASON", reason);
                return None;
            }
        }
    };
    let directory = std::env::var_os("POLIS_MAINTENANCE_OPERATOR_SCRIPTS")
        .map(PathBuf::from)
        .or_else(|| resources.map(|r| r.join("maintenance-tools")))?;
    let tools = VersionTools::for_profile(directory.clone(), repository, trial_root)?;
    command.env("POLIS_MAINTENANCE_OPERATOR_SCRIPTS", directory);
    Some(tools)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn registered_source_must_match_installed_binary_and_commit_tree() {
        let root = std::env::temp_dir().join(format!("polis-source-{}", uuid::Uuid::new_v4()));
        let repo = root.join("repository");
        std::fs::create_dir_all(&repo).unwrap();
        let git = |args: &[&str]| {
            let out = Command::new("git")
                .arg("-C")
                .arg(&repo)
                .args(args)
                .output()
                .unwrap();
            assert!(out.status.success());
            String::from_utf8(out.stdout).unwrap().trim().to_owned()
        };
        git(&["init", "-q"]);
        git(&[
            "-c",
            "user.name=Polis",
            "-c",
            "user.email=test@localhost",
            "-c",
            "commit.gpgSign=false",
            "commit",
            "--allow-empty",
            "-qm",
            "stock",
        ]);
        let commit = git(&["rev-parse", "HEAD"]);
        let tree = git(&["rev-parse", "HEAD^{tree}"]);
        let installed = root.join("installed.exe");
        std::fs::write(&installed, b"matching test binary").unwrap();
        let digest = binary_hash(&installed).unwrap();
        let version_dir = root.join("versions").join(&commit);
        std::fs::create_dir_all(&version_dir).unwrap();
        std::fs::copy(&installed, version_dir.join("polis.exe")).unwrap();
        let publish = |tree: &str, scope: &str| {
            std::fs::write(root.join("stock-backend.json"), serde_json::json!({"scopeRevision":scope,"baseCommit":commit,"tree":tree,"sha256":digest}).to_string()).unwrap()
        };
        assert!(verify_registration(&root, &installed).is_err());
        publish(&tree, "legacy");
        assert!(verify_registration(&root, &installed).is_err());
        publish(&tree, "group-evolution-company@1");
        // A trial selection must never select an executable or database for the normal group.
        std::fs::write(
            root.join("company-active-backend.json"),
            b"unrelated trial selection",
        )
        .unwrap();
        let group = root.join("normal-group");
        let mut command = Command::new(&installed);
        assert_eq!(
            bind_registered_source(&mut command, &root, &installed, &group).unwrap(),
            repo
        );
        let configured: Vec<_> = command.get_envs().collect();
        assert_eq!(configured.len(), 3);
        assert!(configured.contains(&(
            "POLIS_MAINTENANCE_BASE_COMMIT".as_ref(),
            Some(commit.as_ref())
        )));
        assert!(configured.contains(&(
            "POLIS_MAINTENANCE_STATE_ROOT".as_ref(),
            Some(
                group
                    .join("runtime")
                    .join("maintenance-worktrees")
                    .as_os_str()
            )
        )));
        assert_eq!(command.get_program(), installed.as_os_str());
        publish(&"a".repeat(40), "group-evolution-company@1");
        assert!(verify_registration(&root, &installed).is_err());
        publish(&tree, "group-evolution-company@1");
        std::fs::write(&installed, b"different build").unwrap();
        assert!(verify_registration(&root, &installed).is_err());
        std::fs::remove_dir_all(root).unwrap();
    }
}
