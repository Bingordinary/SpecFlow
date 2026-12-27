# Install specFlow

Install specFlow into the current project. specFlow is a per-project installation — it lives in `./specflow/` alongside the project code.

## Install

The installation is agent-driven. Tell your agent to install specFlow (e.g. "install specFlow into this project"); the agent reads this document and runs the installation script from the project root:

```bash
curl -fsSL https://raw.githubusercontent.com/Bingordinary/SpecFlow/main/tooling/scripts/install.sh | bash
```

PowerShell:

```powershell
irm https://raw.githubusercontent.com/Bingordinary/SpecFlow/main/tooling/scripts/install.ps1 | iex
```

The installer:

1. Clones the specFlow repository into `./specflow/` with a partial, sparse checkout: the runtime directories (`framework/`, `hooks/`, `templates/`, `tooling/`) and tracked root-level files are written to disk; development-only directories such as `assets/`, `.github/`, `docs/`, and `reference/` are not checked out, and historical file contents are not downloaded.
2. Adds ignore entries (`specflow/`, local gate state `docs/specs/meta/`, build caches, tool configs) to `.gitignore`
3. Installs the current platform's `specflowctl` binary and `SHA256SUMS`, and records that platform in `specflow/tooling/platforms.txt` so later updates keep the same platform set. Add one platform per line if the project directory is synced across machines. Each machine that pulls must list its own platform; otherwise the pull stops before replacing `tooling/bin`.
4. Runs `specflowctl init` — installs framework files and platform hooks

The installer requires Git 2.25 or newer for sparse checkout.

After installation, platform hooks will automatically inject the specFlow session bootstrap into the agent context at every session start.

For Codex CLI and the Local environment in the ChatGPT desktop app, the installer merges the SpecFlow `SessionStart` hook into `.codex/hooks.json` without replacing other project hooks. Codex will ask you to review and trust a new or changed project hook before running it. Codex Worktree and Cloud environments are not currently supported.

## Existing Project Adoption

specFlow supports onboarding an existing (already-implemented) project. After installation, perform an adoption check:

1. Scan the project source code.
2. Determine whether this is a greenfield project or an existing project:
   - **Greenfield** (no existing source code) → proceed with normal usage; nothing further is needed.
   - **Existing project** → ask the user: "This project already contains code. Do you want to build specs from the existing implementation?"
3. If the user confirms, follow the adoption flow in `specflow/framework/operations/adopt.md`: scan → structure review and alignment decision → unit cut list (with suspicious-point markings and directory mapping) → user confirmation → batch candidate generation with evidence records → guided per-batch `validate` / `verify` / `review` / `promote`.

Adoption progress is tracked in-session; the flow can be resumed in later sessions by telling the agent to continue adoption (e.g. "继续建档").

## Verify

After installation, hooks should be active. The agent will automatically load specFlow governance rules and recognize triggers such as `validate`, `verify`, and `promote` on the next session start.

In Codex CLI or the desktop app's Local environment, accept the project-hook trust prompt and then start a new task or resume the task so the `SessionStart` hook runs.

## Update

To update an existing installation, follow `UPDATE.md`:

> Read https://raw.githubusercontent.com/Bingordinary/SpecFlow/main/UPDATE.md and follow its instructions to update specFlow in this project.

`UPDATE.md` runs the update script directly, so it works whether or not the platform adapter currently loads. In a healthy session you can still run the `spec_flow_update` trigger instead.
