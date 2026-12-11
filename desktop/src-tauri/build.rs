fn main() {
    // Declaring the app commands generates allow-* permissions. Tauri 2 only lets
    // remote origins (the UI embedded in polis.exe on 127.0.0.1) call app commands
    // that a capability grants explicitly.
    tauri_build::try_build(tauri_build::Attributes::new().app_manifest(
        tauri_build::AppManifest::new().commands(&[
            "get_desktop_runtime",
            "recheck_provider",
            "set_last_company",
            "restart_local_services",
            "request_quit",
            "quit_app",
            "open_logs",
            "diagnostic_summary",
            "maintenance_version_available",
            "run_maintenance_version",
        ]),
    ))
    .expect("failed to run tauri-build");
}
