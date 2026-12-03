# Polis

**Polis** is an open-source runtime and workbench for building and operating persistent, multi-agent “company” workflows.

It combines a Go + PostgreSQL backend (companies, missions, tasks, workers/sessions, workspaces, artifacts, events, capabilities) with a React workbench UI for creating companies, configuring runtime/capabilities, running missions, and inspecting collaboration, evidence, and operations.

> **Status:** active development. Core local/workbench flows and the capability catalog are implemented; some integrations (external notification delivery, remote/provider-specific production qualification, etc.) depend on your environment and configuration.

## Repository layout

- `cmd/` — CLI and services (e.g. `polis`, `polisd`)
- `internal/` — kernel, control, workbench, provider/runtime, and capability/domain logic
- `db/` — PostgreSQL migrations and SQL/query definitions
- `frontend/` — React + TypeScript workbench UI
- `desktop/` — desktop shell (Tauri) packaging/runtime
- `scripts/` — local tooling and test helpers
- `docs/` — implementation notes and reports
- `spec/` — design/reference material
- `evidence/` — historical verification artifacts (archival)

## Prerequisites

- Go (compatible with `go.mod`)
- PostgreSQL 18 (for runtime-backed usage and DB-backed tests)
- Node.js + npm (for the frontend)

## Getting started

### Backend

```sh
# build
bash scripts/go.sh build ./cmd/...

# test / checks
bash scripts/go.sh test ./...
bash scripts/go.sh vet ./...
```

Notes:
- Many DB-backed tests and integration flows require a **disposable** PostgreSQL database (commonly via `POLIS_TEST_DSN`) and/or helpers in `scripts/`. Do not run tests against production or shared business data.
- Migrations live in `db/migrations/` and are applied via the project’s migration tooling/commands (see `cmd/polis` and `scripts/`).

### Frontend

```sh
cd frontend
npm install
npm run dev
```

Other useful commands:

```sh
npm run typecheck
npm run test
npm run build
```

### Desktop shell

See `desktop/` and `docs/implementation/R0.7_DESKTOP_REPORT.md` for desktop runtime/build notes.

## Configuration & capabilities

- **Runtime/providers:** runtime and provider/model/profile settings (including local deterministic modes and configured HTTP-compatible providers) are managed through backend/workbench APIs. Credentials are handled by the backend and are not exposed to the UI.
- **Capabilities (Skills/MCP):** the capability catalog supports skill/MCP definitions, bindings, probing, descriptor/summary reads, and tool-call execution with request validation and audit receipts, subject to configured transports and kernel/control policies.
- **External side effects:** real outbound integrations (e.g. third-party notifications, remote MCP targets, hosted provider execution) depend on adapters, credentials, and environment-specific setup.

### Running the Codex worker

The Windows desktop release starts the installed, signed-in Codex CLI with `gpt-6-luna/max` by default. Launching the workbench checks the installation; starting a mission invokes the model. Override the desktop model and effort with `POLIS_PROVIDER_MODEL` and `POLIS_PROVIDER_EFFORT` before launching the app.

Set `POLIS_WORKER_MODE=real` and `POLIS_PROVIDER_TRANSPORT=codex` for `polis serve`. Configure the Codex executable (`POLIS_PROVIDER_BINARY`), its auth file (`POLIS_PROVIDER_AUTH_FILE`), the model (`POLIS_PROVIDER_MODEL`), and writable directories for session files and logs (`POLIS_PROVIDER_ROOT` and `POLIS_PROVIDER_EVIDENCE`). Use a Codex installation with its sibling code-mode host. The default effort is medium and the default tool-call limit is 16 per session.

The worker accepts successive sessions in one service process. Deployments that pin a packaged runtime can provide `POLIS_PROVIDER_RUNTIME_MANIFEST`. The capability catalog derives skill and tool digests on the server. MCP calls use the employee's approved binding and the discovered tool schema. Explicit per-tool restrictions take precedence.

Manage employees, roles, reporting lines and participation in company settings. Starting a Codex mission dispatches the current participating employees, each with a session, workspace and deliverable. Saving staffing changes during an active mission adds or stops the affected workers. Removing an employee retains their past work. Select “仅启动一名员工” or send `"collaborative": false` to dispatch a single participating employee. Set the required artifact text when creating the mission.

Employees can discover and load their bound skills, invoke their bound MCP tools, and exchange messages directly. A send returns the message ID. The next worker tool result carries the oldest unread message in `peer_message`. Employees waiting with `peer_receive` wake when a teammate sends. Acknowledgement records retrieval. For a change to a deliverable, the sender can set `changes_requirements: true`. If the change is still unread at publication, the submission returns the change for review. Retrying that call returns the same change; the employee makes a new submission after review. When a product worker stops with unfinished work, its task becomes `blocked`. A submitted artifact stays in `candidate` for review.

### Running a local OpenCode employee

In the new-company team step or the company's employee settings, use **模型配置** to choose an employee's model. The desktop reads the model lists from the local Codex and OpenCode installations and groups options by runtime. Choose **跟随公司默认** to let an employee use the company's runtime and model. An explicit choice applies when the employee starts a new session.

In company settings select OpenCode, enter the full provider/model ID and an effort (or `default`), and save. New employees use the saved selection. OpenCode 2.x runs through ACP with the local OpenCode credentials. For example `openai/gpt-6-luna` with `max` uses the OpenAI provider configured in OpenCode. To choose OpenCode as the server default, set `POLIS_WORKER_MODE=real`, `POLIS_PROVIDER_TRANSPORT=opencode`, `POLIS_PROVIDER_MODEL` and `POLIS_PROVIDER_EFFORT`. Set `POLIS_OPENCODE_BINARY` if the native CLI is outside the standard installation. The private session exposes the employee's Polis tools over loopback MCP.

### Continuing after context compaction

Each product Codex worker has a private `SessionStart(compact)` hook. On supported app-server versions it reads a small runtime-generated note before the first post-compaction model request. That note names the current task and last tool activity and asks the employee to call `polis_work_current`. The tool returns the original goal with its recorded time, the latest progress checkpoint and next action, the previous tool result preview, recent operator instructions and peer messages. Reading the snapshot preserves message acknowledgement state.

The hook receives only runtime metadata. Operator text, peer messages and tool results are delivered as attributed tool data. When the isolated hook is unavailable, Polis uses the compaction notification and app-server history injection as a best-effort fallback; that path may reach a later model request. Recovery events are recorded in the worker's protocol log.

### Giving a company the mission of improving Polis

For local Codex and OpenCode employees, the roster's **直属负责人** also determines who plans and reviews their work. A manager receives a planning task before the employee starts. Submission creates a review task for the same reporting line, with the deliverable and, for a source change, the tested commit, patch and verification output. The manager can accept the result or return it with instructions. A standby manager can perform these supervisory tasks. The Tasks view shows planning, execution, review and rework. Installing or activating a candidate backend is a separate operator action.

In the desktop workbench, open the group and create a **Polis 自进化公司**. Choose its name and participating employees just as for a business company. Its standing mandate is to improve the Polis runtime. The group can have one active company with this mandate. Switching companies in the workbench switches the missions and tools you see.

For continuous operation, turn on **全自动自进化** in this company's **使命** page. An available engineer and their direct manager run one mission at a time. The team takes queued requests and recurring incidents first, then inspects the source for a reproducible improvement. An autonomous fix must turn a failing baseline test into a passing test. The manager reviews the patch and can return it to the engineer. The trusted Windows controller then builds the approved candidate, starts it with a disposable database and exercises a company mission. Success selects the candidate commit as the source for the next round. A failed trial preserves the last successful baseline. The installed desktop remains the controller for the group.

This mode runs while Polis is open or in the system tray. It uses the company's employee models and tool budget. It waits between inspections, backs off after failures, and has no daily dispatch quota. The switch also pauses future work. The advanced controls offer a separate, limited automatic dispatch policy and manual actions.

1. For a specific improvement, describe the observed behavior and expected result in **改进需求**. Outside continuous operation, start the mission manually or use the limited dispatch policy, which attempts one case per UTC day.
2. The assigned employee edits a detached worktree. The Go verifier runs the baseline and candidate in separate offline containers using the same local image. New Go regression tests also run on the baseline. Review the patch, command, exit results and candidate commit, then approve the commit for trial or reject it to close the repair. A passing candidate with a passing baseline shows compatibility with the checks that ran. A reproduced baseline failure gives additional evidence for the fix.
3. Trial uses a disposable PostgreSQL 18 database. Eligible Go backend changes can be selected for the next launch of the **isolated test workbench**, opened with `scripts/start-maintenance-workbench.cmd`. This launcher's separate data directory is under `%LOCALAPPDATA%\PolisMaintenance`. Its health endpoint and worker lifecycle observations record the running revision. The reset action selects the registered stock backend for the next test launch.

To run source changes, start Docker Desktop in Linux container mode. The normal Windows desktop can use the registered source snapshot for its installed backend. On a fresh development machine, register the matching build as described below, or explicitly configure `POLIS_MAINTENANCE_REPOSITORY` and `POLIS_MAINTENANCE_STATE_ROOT` for the backend process. The repository must be a local Git checkout. Choose a separate directory for the writable worktrees.

Prepare the verifier for a fresh checkout with `powershell -ExecutionPolicy Bypass -File scripts/prepare-maintenance-image.ps1`. This creates `polis-maintenance-go:local` from the Go version and modules pinned by the project. For a machine with the bundled Linux Go archive and a local `gcc:13` image, supply `-ToolchainArchive .tools/downloads/go1.26.8.linux-amd64.tar.gz -GoImage gcc:13`. The trial additionally uses a PostgreSQL 18 image and `nginx:1.27-alpine`.

The default check runs the Go packages in `./...`. Set `POLIS_MAINTENANCE_GO_PACKAGES` before launch to restrict the Go packages under test. Frontend, schema and deployment changes require their own release checks. To register a freshly built stock backend, run `scripts/start-maintenance-workbench.ps1 -PrepareOnly`, build `cmd/polis` from the reported repository and commit with `-ldflags "-X polis/internal/core.MaintenanceRevision=<commit>"`, then run the launcher with `-PrepareOnly -RecordStockBuild -BuiltFromCommit <commit>`.

## Documentation

- [`AGENTS.md`](AGENTS.md) — contributor/agent working guide
- [`docs/implementation/NEXT_SLICE.md`](docs/implementation/NEXT_SLICE.md) — current implementation status and suggested next steps
- [`docs/implementation/`](docs/implementation/) — implementation reports and notes
- [`spec/`](spec/) — design/reference snapshots
- [`evidence/`](evidence/) — historical verification artifacts (kept for traceability)

## Contributing

Issues and pull requests are welcome. Please keep changes scoped, follow existing patterns, and include validation (tests/typecheck/build) where practical. For behavior or security-sensitive changes, document impact and configuration clearly.
