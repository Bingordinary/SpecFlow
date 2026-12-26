# SpecFlow Tooling

This directory contains the standalone Go CLI that performs deterministic governance actions for `specFlow`.

The tooling layer exists only for fixed execution work whose meaning is already constrained by governance rules.
It validates spec files mechanically, but it does not judge business semantics.

In tooling contracts, `<tooling-root>` means `tooling/` in a `source_repo` layout and `specflow/tooling/` in an `installed_project` layout.
Installed-project usage examples below continue to show `specflow/tooling/...` directly.

## Build

`<tooling-root>/bin/` is a local binary cache.
It is ignored by git and must not be committed.
Besides the `specflowctl-<os>-<arch>` binaries it holds two generated launchers, `specflowctl` (POSIX shell) and `specflowctl.cmd` (Windows batch), written by `build-release` and `update_tooling_binaries`.
The launchers detect the current platform and execute the matching binary; they carry no governance logic.

Installed-project rebuild example from the repository root:

```bash
cd specflow/tooling
go run ./cmd/specflowctl build-release --repo-root ../..
```

Source-repository rebuild example from the repository root:

```bash
cd tooling
go run ./cmd/specflowctl build-release --repo-root ..
```

Official platform binaries are GitHub Release assets.
Release tags use the tooling fingerprint form `specflow-tooling-<12-character-fingerprint>`.
The release workflow builds binaries from the tagged source and uploads the binaries plus `SHA256SUMS`.
The release is tied to the tooling input fingerprint, not to every source commit.
The fingerprint includes Go command code, Go internal code, and required tooling metadata.

Pull the repository and install specflowctl binaries for the pulled tooling source:

```bash
specflow/tooling/scripts/pull_with_release.sh
```

PowerShell:

```powershell
.\specflow\tooling\scripts\pull_with_release.ps1
```

The script runs a fast-forward pull (fetch + reset to the remote branch), re-applies the runtime sparse checkout declared in `tooling/runtime-paths.txt`, reads the recorded tooling fingerprint from `tooling/fingerprint.txt`, and downloads specflowctl binaries and `SHA256SUMS` only when required binaries are missing, stale, or missing checksums. It downloads the platforms recorded in `tooling/platforms.txt`; the installer records the current platform there. Add one platform per line when the project directory is synced across machines. If the file is missing, binaries for all platforms are downloaded (linux-amd64, linux-arm64, darwin-amd64, darwin-arm64, windows-amd64.exe, windows-arm64.exe). The file is a local per-checkout preference — it is itself git-ignored (`.gitignore`: `tooling/platforms.txt`), is not committed, and may differ per user or per checkout; it survives pulls and is shared by directory-sync tools. An explicit `--current-only` / `-CurrentOnly` / `--all` / `-All` flag bypasses the file. Use `--current-only` / `-CurrentOnly` to download only the current platform's binary. The pull requires the current platform's binary: if the file exists and does not list it, the pull stops before replacing `tooling/bin`; add the platform or rerun with `--all`. The pull verifies checksums before replacing binaries, so a failed update leaves the previous working binaries in place. Note that the pull resets the local SpecFlow repository to the remote branch; unpushed local commits in `specflow/` are discarded.

Push the current branch and publish a tooling release when the current `main` fingerprint has no release tag. Must be run on the `main` branch of the SpecFlow source repository — both scripts reject non-main branches:

```bash
specflow/tooling/scripts/push_with_release.sh
```

PowerShell:

```powershell
.\specflow\tooling\scripts\push_with_release.ps1
```

## Governance Boundary

The tooling layer may:

1. collect
2. parse
3. validate
4. rebuild
5. compare
6. cleanup
7. preflight
8. transition
9. sync
10. render read-only local views
11. maintain mechanical review run-state fields and validate fixed review finding block metadata
12. relation calculation
13. operation scope state

The tooling layer must not:

1. invent new governance semantics
2. replace governance judgment
3. replace shared-boundary judgment
4. replace review severity or final conclusion judgment owned by the active review policy
5. become a second semantic source of truth
6. write reader-derived conclusions back into project files

A mechanical record such as the promise state under `docs/specs/meta/validation/` is not a reader-derived conclusion; it is durable gate state governed by the write rules in `framework/validation_cache.md`.

### Governed write zones (`validate write`)

`validate write --path <path>` first resolves the repository layout, then matches the normalized repository-relative path against the following zones in order. The classifier evaluates both the lexical repository path and its symlink-resolved repository path whenever either identity is inside the repository; a denied result for either identity is final, so a symlink cannot hide a protected source or target behind an allowed prefix. A path whose symlink identity cannot be resolved — a broken or dangling link on the path — is **denied**, not classified by its lexical identity alone: a write through the link would land in the unresolved location. Absolute paths are converted to repository-relative before matching; a path whose lexical and resolved identities are both outside the repository root (or cannot be relativized) is outside the write-zone contract and takes the default result. A missing or ambiguous SpecFlow layout is an error — the classifier does not guess a layout or fall through to the default allowed result.

| Order | Path prefix | Result |
|---|---|---|
| 1 | the resolved layout's framework root (`framework/` in `source_repo`; `specflow/framework/` in `installed_project`) | **denied** — framework files are never writable via `validate write` |
| 2 | `docs/specs/units/stable/` | **denied** — use `promote` to write stable specs |
| 3 | `docs/specs/rules/stable/` | **denied** — use the rule governance flows |
| 4 | `docs/specs/units/candidate/` | **allowed** — candidate spec file |
| 5 | `docs/specs/rules/candidate/` | **allowed** — candidate rule file |
| 6 | anything else | **allowed** — "not governed by specFlow write restrictions" (includes implementation source code) |

This table is the authoritative contract for the `validate write` zone check (`tooling/internal/writezone/writezone.go` implements it verbatim; `tooling/cmd/specflowctl/validate.go` holds the CLI surface and delegates to it). Any change to the zone table is a governance-boundary change and must update this section in the same change.

The zone table is the **global static policy layer**: it applies at write time and independently of any operation scope. The tooling resolves the layout once for the command and uses that layout's framework root consistently during declaration and final checking. An open operation never weakens it — a changed path inside a denied zone is reported as a static-policy violation by `operation check` even when some declaration allowed it.

### Target names

Unit names and rule ids are external input that the CLI turns into repository paths, so one grammar governs them everywhere:

- **Unit names** match `^[A-Za-z0-9][A-Za-z0-9_-]*$`.
- **Rule ids** match the same grammar and carry the `g_rule_`/`b_rule_` prefix convention (the operation-scope target contract additionally enforces the prefix).

Every CLI entry that accepts a unit name or rule id (`--unit`, `--rule`, and `validate rule --id`) validates it with `tooling/internal/specpaths.ValidateTargetName` before any path construction or filesystem access; a name outside the grammar fails the command without reading or writing anything. The gate-run planner, the validation-cache paths, and the operation-scope target share the same predicate. A path separator, traversal segment, whitespace, or any character outside the grammar is invalid, not normalized — external names must not reach a path builder unvalidated.

### Operation scope (`operation ...`)

`specflowctl operation` maintains a declared, frozen change scope for one bounded piece of work and verifies the final working-tree change mechanically against that scope. It is runtime-neutral: nothing intercepts writes; the comparison happens when the caller runs the check. The mechanism requires git (repository-content enumeration) and the repository root passed as `--repo-root` must be the git worktree top level.

State is one JSON file per operation at `meta/operations/<operation_id>.json` (local process state, not committed — the same class as `meta/gate_runs/`). Operation ids use the tooling-generated `YYYYMMDD-HHMMSS-<6 lowercase hex>` form. A supplied id that does not match that form, a state file whose embedded `operation_id` does not equal the requested id, or a state path that does not remain inside `meta/operations/` after normalization is malformed state and fails closed before any read-modify-write transition. Normalization resolves symlinks under the same rule as scope entries below: the path's nearest existing ancestor is resolved before the missing suffix is reattached, an unresolvable (dangling) symlink component fails closed, and the resolved location must remain inside the repository — in-repository symlinks whose real target stays inside the repository are valid. Loading also validates the complete state object: unknown JSON fields, invalid status/target/source values, non-canonical paths, invalid content hashes, invalid required-spec declarations, malformed timestamps, and lifecycle-inconsistent open/closed fields or update history are rejected before the state can be checked, listed, or changed.

`close` and `update` are read-modify-write transitions on one state file. Each enters the repository-local operating-system lock (`meta/.operations.lock`) before loading the state and holds it until the write commits, so concurrent transitions in a shared working tree serialize: an update cannot overwrite a committed close with a stale copy of the open state, and no update event is lost. The operating system releases the lock when the process exits, so a crash cannot leave a stale ownership marker.

The state object's exact fields (this table is the schema contract for `operation open` / `update` / `close`):

| Field | Type | Contract |
|---|---|---|
| `operation_id` | string | `YYYYMMDD-HHMMSS-<6 lowercase hex>`; must equal the requested id; no surrounding whitespace |
| `status` | string | `open` or `closed` |
| `target` | object | `{kind, name?}` — `kind` is `unit`, `rule`, or `none`; `none` must not carry a name; `unit`/`rule` names match §Target names; rule names carry the `g_rule_`/`b_rule_` prefix |
| `baseline` | object | `{ref, sha, recorded_at}` — `ref` is the requested ref (non-empty); `sha` is the resolved full lowercase commit id (40 or 64 hex); `recorded_at` is UTC `YYYY-MM-DDTHH:MM:SSZ` and not after `opened_at`. This is recorded provenance — the commit the operation was opened at — not the comparison point a check measures against (the report prints it as `Starting commit`) |
| `snapshot` | array | sorted by `path`, no duplicates; each `{path, hash}` — `path` is a canonical repository-relative path; `hash` is the SHA-256 of that path's normalized content (64 lowercase hex) when the operation opened. The snapshot is the comparison point of every `check` (see Baseline and change set below) |
| `allowed_paths` | array | non-empty, sorted by `path`, no duplicates; each `{path, source}` — `path` is a canonical repository-relative path that resolves inside the repository; `source` is `spec:file` (must match the target's spec path), `spec:implementation_surface` / `spec:affects.files` (unit targets only), or `declared` |
| `required_spec_paths` | array | canonical candidate spec paths (see Required spec paths), unique and sorted |
| `parent_operation` | string, optional | id of the predecessor operation recorded as declared lineage; must not equal `operation_id`; only the id form is validated — the predecessor state is not required to exist (a closed predecessor may have been swept) |
| `opened_at` / `updated_at` | string | UTC `YYYY-MM-DDTHH:MM:SSZ`; `updated_at` must not be before `opened_at` |
| `closed_at` | string, optional | required on `closed`; must equal `updated_at` and not be before `opened_at`; forbidden on `open` |
| `close_outcome` | string, optional | `passed` or `abandoned`; required on `closed`; forbidden on `open` |
| `updates` | array, optional | one event per `operation update`: `{at, declared_allowed_paths, required_spec_paths}` — each list canonical/unique/sorted, events monotonic in `at` and within the operation timeline, never removing a path recorded by the previous event; the latest event must equal the frozen declared scope (`declared_allowed_paths` = the frozen `declared`-source entries, `required_spec_paths` = the frozen set) |

Unknown JSON fields and trailing JSON values are rejected, so every field a state file carries is defined above.

| Command | Effect |
|---|---|
| `operation open` | Declare an operation: resolve the scope sources, freeze the allowed scope, record the starting commit and the working-tree snapshot, write the state file. Prints the operation id. |
| `operation check` | Read-only evaluation of the frozen scope against the current change set. Exit code 1 when the result is `FAIL`. |
| `operation close` | The same evaluation as `check`; on `PASS` ends the operation and removes its state. On `FAIL` it refuses the close and leaves the state unchanged (exit code 1). With `--abandon`, a violating operation is ended explicitly: the state is removed and the `abandoned` close outcome is printed with the violation report — an operation is never silently passed, but it is also never a trap. |
| `operation update` | Add caller-declared scope and/or required spec paths to the frozen values, recording the resulting union as an update event. Only while the operation is open; an update never removes an existing path. |
| `operation status` | Read-only listing of open operations, or detail for one `--id`. |

**Scope sources (explicit by construction).** `allowed_paths` entries come from exactly two sources, and every entry records its source label:

1. **spec-derived** — from the target's spec: the candidate spec file and its candidate evidence record (`spec:file`), the acceptance items' `implementation_surface` values (`spec:implementation_surface`), and the `affects.files` values (`spec:affects.files`). For a rule target the derived entry is the candidate rule file (`spec:file`). When only a stable spec exists, the scope carries the deterministic candidate paths — the fork targets (candidate main spec and the candidate evidence record) — instead of the never-writable stable files; the fork is the standard first step of a spec change, so its output must already be in scope. The spec-derived part is frozen at `open` — a later spec edit cannot silently widen an open operation; `operation update` can only add caller-declared paths.
2. **caller-declared** — repeatable `--allow` flags (`declared`), representing the additional scope explicitly declared in the user-approved plan. `operation update` unions new entries with this frozen part; it never removes an existing entry.

A scope entry is accepted only when both its lexical path and its symlink-resolved location remain inside the repository. For a path that does not exist yet, the nearest existing ancestor is resolved before the missing suffix is reattached, so an escaping parent symlink is still rejected. This containment rule applies to every source: candidate specs and evidence records, `implementation_surface`, `affects.files`, `--allow`, and `--require-spec`. It is re-evaluated whenever persisted operation state is loaded, so replacing an allowed directory with an escaping symlink makes `check`/`close` fail closed. In-repository symlinks whose real target remains inside the same repository are valid.

A `--allow` or `--require-spec` entry that falls inside a denied write zone or inside the exclusions below is rejected at `open`/`update` time (fail closed at declaration). Spec-derived entries remain subject to the static policy layer at check time.

**Required spec paths.** Repeatable `--require-spec` entries declare candidate spec files this operation must change. Accepted paths are unit mains under `docs/specs/units/candidate/unit_*.md`, unit evidence records under `docs/specs/units/candidate/evidence/unit_*.md`, and rule candidates matching `docs/specs/rules/candidate/g_rule_*.md` or `docs/specs/rules/candidate/b_rule_*.md`. Ordinary code, stable specs, meta files, directories, and other Markdown files are rejected at `open`/`update`; the candidate file need not exist yet because creating it may be part of the operation. An update unions new required paths with the frozen set and cannot remove an existing spec-first obligation. `check`/`close` fail when any required path is absent from the change set **or no longer exists in the working tree** — a deletion is not a change of the spec's content, so it satisfies neither half — the spec-first obligation is verified mechanically, not by prose.

**Baseline and change set.** The change set of an operation is the difference between the working tree as it is now and the working tree as it was when the operation opened — nothing wider. `open` records that comparison point as a snapshot: every repository-content file (the `repofiles` Git definition: tracked, or untracked and not ignored) with the SHA-256 of its normalized content, excluding `meta/` and `docs/specs/meta/` — the tooling's own process state and derived caches are not operation deliverables. `check` recomputes the same file set and reports every path that appeared, disappeared, or changed content against the snapshot. An empty snapshot is valid and degenerate (an empty tree): it can only make the change set larger, never smaller.

`open` also records the starting commit (`--baseline REF`, default `HEAD`) as the resolved commit SHA. That commit is provenance — what the operation began from — and no longer defines the change set, so a commit that later disappears does not trap an open operation: the tree stays fully evaluable against the snapshot.

The snapshot is recorded by the tooling version that opened the operation. A state written by an earlier version carries no snapshot, so it evaluates against an empty comparison point: every repository-content file reads as changed and the operation fails closed until it is abandoned and reopened. It can never pass on a weaker comparison point than its own.

**Matching.** Every entry is a path scope, not a file snapshot: a changed path is in scope when it equals the entry or starts with `entry + "/"`. Directory entries therefore cover files created during the operation. There is no glob support.

**Result.** `PASS` requires all three lists empty: out-of-scope changed paths, static-policy violations, and missing required spec paths. On `FAIL` the caller resolves each list by its own options: `out_of_scope` paths may be reverted, abandoned, or widened through `operation update` after explicit user approval; `static_violations` cannot be widened (the static policy rejects them at declaration time) — revert them or end the operation with `operation close --abandon` (the close prints the `abandoned` outcome and removes the state); `missing_required` paths must be written before close. Whether an expansion was approved is declared by the caller — the tooling records the update and cannot verify authorization.

**Concurrency and attribution.** The comparison is a mechanical working-tree diff between the snapshot and the current tree. Because the snapshot is taken at `open`, changes that already existed then belong to no operation and are never reported; everything that changes afterwards counts, and it is deliberately not attributed: when other sessions or processes change the same working tree, every out-of-scope path change is reported conservatively. The residual case is a path that was clean at `open` and is changed by another writer afterwards — the tooling cannot distinguish that from the operation's own work. For reliable attribution, run the operation in a dedicated `git worktree` — operation state is per working tree, and the snapshot is that worktree's tree.

**Fail closed.** A missing git repository, a missing operation, a repository root that is not the git worktree top level, a malformed state file, an invalid or mismatched operation id, an operation-state path outside `meta/operations/`, a scope path that currently resolves outside the repository, a working-tree file that cannot be read or hashed, or a git error makes `check`/`close` fail with exit code 1. `check` never modifies project files; `close` removes only its own validated state file.

**Closed-state lifecycle.** The close command is the operation's lifecycle end: a successful close removes the operation state, and a crash during the close simply leaves the operation open — its state was never rewritten — so the close can be re-run. The only surviving closed states come from an older tooling version that persisted them; `specflowctl clean` sweeps them, previewing the removal with `--dry-run` and holding the operation mutation lock so a concurrent close or update cannot lose its write to a file selected for removal. Open states are live state and are never swept, and a state that does not load as a complete, valid state is unprovable and stays.

## Current Command Surface

1. `init`
   - bootstrap framework-managed files
2. `doctor`
   - inspect installation and binary freshness health
3. `build-release`
   - rebuild cross-platform binaries
4. `next`
   - discover a unit's files and dependencies
   - `next --unit <name>`: outputs candidate/stable spec files, evidence records, rule refs, the promise model (each promise and its `depends_on`), and the acceptance-item-derived fields (implementation surfaces, affects files, acceptance item ids — when the spec declares them)
   - a spec without `## Promises`, or with a malformed promise section, is reported as `Promise model: INVALID — ...`
   - this is a render action: read-only, does not modify any project file
5. `fork`
   - copy a stable spec/rule (and the evidence record for units) to the candidate layer
   - `fork --unit <name>` / `fork --rule <id>`: rejects if a candidate already exists or the stable source does not exist
   - unit fork resolves the evidence-record destination before any write; an existing destination must declare the same unit owner. A foreign owner or unreadable/missing/inconsistent ownership rejects the operation with the path and leaves all files unchanged, including caches.  A stable promise state record is copied to the candidate layer.
   - this is the only allowed fork path (see HARD RULE 5 in `framework/concepts.md`)
6. `consumers`
   - list units that reference a given rule in their `rule_refs`
   - `consumers --rule <id> [--impact [--layer candidate|stable]]` (add `--impact` for changed clause keys and unconfirmed gates; comparisons use the active rule by default and label previews, including first global drafts; select `--layer candidate` to preview a modified global draft): for global rules (`g_rule_*`) returns every current-layer unit; for bound rules (`b_rule_*`) returns only matching units (empty output means no consumers); a global rule with no rule file is reported as not found (same contract as `deps --rule`)
7. `deps`
   - read-only dependency analysis over the in-scope units' promise `depends_on` edges
   - `deps [--scope all|candidate|stable]` (default `all` — current-layer units, candidate preferred, stable fallback; `candidate` and `stable` read exactly that layer): reports the structural dependency order (dependencies first — computed over every in-scope edge). A group of mutually dependent units (through different promises; validate fails every unit on the cycle) is annotated `(unit dependency cycle — invalid)` inline in the order. The default report prints only that order, plus `WARNING:` lines above it when the promise graph has issues, and every calculation honors the selected scope.
   - `deps --unit <name>`: the unit's promise provider refs, publication blockers (provider contract not published stable), unit dependency cycle state, bound rules, referrers (promise consumers), and publication cycle state, with promise-graph issues printed as `WARNING:` lines above the report; `deps --rule <id>`: the units bound to the rule — explicit `rule_refs` consumers for a bound rule (`b_rule_*`), every current-layer unit for a global rule (`g_rule_*`, which applies by default and is not repeated in `rule_refs`); a global rule with no rule file is reported as not found
   - pure mechanical computation: only explicit `rule_refs`/promise `depends_on` edges count, no prose inference, no judgment, no file writes
   - corresponds to the `deps@all` / `deps@{unit}` / `deps@{rule}` agent triggers (see `framework/verification_scope.md` §Dependency Analysis)
8. `lint`

   - `lint --paths PATH[,PATH...] [--format text|json] [--repo-root PATH]`: read-only mechanical code-hygiene diagnostics over repository-relative code files. Reports Go formatting, trailing whitespace, trailing blank lines, and missing final newline. Never writes files, never judges semantic quality, and its diagnostics are never gate findings or cache entries.

9. `surfaces`
   - read-only view of code-surface associations and the immutable per-file judgments behind them
   - `surfaces [--json] [--repo-root PATH]`: derives each in-scope unit's effective code surface from its `implementation_surface` and `affects.files` (a directory declaration expands to its repository-content files; `implementation_surface` wins when both fields name the same file), reports the audited unit layers and the shared-file count, and prints per-file judgments — the valid public code records and each associated unit's design result, or `not checked or stale` when no valid current record exists; `--json` emits the audit report plus the judgment view
   - pure display: sharing a file creates no behavioral dependency, an unfinished candidate never replaces a unit's stable requirements, invalid declarations remain the anchor checks' responsibility, and the command never writes
   - corresponds to the agent-facing surface-association evidence behind validate Check 9 (see `framework/unit_validate_checklist.md` Check 9, `framework/spec_writing_guide.md` §14.4, and `framework/shared_judgments.md` §File associations)
10. `fresh`
   - report cache freshness, promise readiness, and promote readiness without executing any quality gate; candidate unit readiness also includes the read-only rule publication check
    - `fresh --scope candidate|stable|all` (default `candidate`): candidate scope reports every unit/rule with a candidate file and its gate statuses plus a `done:` column and the `READY FOR PROMOTE: N of M` count; stable scope reports every stable target's confirmation states (validate: dependencies/rules, verify: alignment + quality lenses — rule targets report validate only), the per-unit `done:` column, the global `DONE` count, and the baseline drift state (`OK` / `CHANGED` / `MISSING`, see Stable Drift Baseline in `framework/validation_cache.md`); all scope reports both (`READY FOR PROMOTE` covers the candidate section only). Unit rows in each layer section follow that layer's structural dependency order (matching `deps --scope <layer>`, dependencies first; cycle members in name order); rules remain sorted by id
     - `done: YES` requires the promise state record, a `CLOSED` contract closure, and fresh validate + verify caches for the layer; `READY FOR PROMOTE` additionally requires the same promise readiness plus every pinned provider promise published in the stable layer at the same fingerprint, so a missing state, an unpublished provider, or a `REOPENED`/invalid promise model is visible before promote rejects it
     - `fresh --unit <name>` / `fresh --rule <id>`: detail for one target (cannot be combined with `--scope`) — candidate gate statuses, or confirmation states + drift for a stable-only target (no candidate file); every STALE unit gate appends a `CHANGE REPORT (<gate>)` section — the mechanically detected change set from the recorded chunk evidence (changed files with localized change kinds and line spans, removed files, added required inputs — a new own evidence record or a newly published stable global rule — entries whose recorded evidence contradicts itself, and a provider contract change as a `promise <id>` entry); an INVALID gate lacks the promise-pin format marker or its `promise_pins` block, so no partial run may carry its judgments (a validate plan covers the full scope; a verify plan directs the full command); the re-run scope itself is derived when a partial run is planned (validate from the per-object catalog, read sets, and Check 8 clause rule pins/basis pins; verify from each conclusion's judgment-record pins); a unit with pending deferred findings shows their count and source in a note (the next verify disposes them)
    - strictly read-only: never writes or deletes caches, promise state, or baselines, never triggers validate/verify; a `fresh` report and a `promote` run agree on applicable cache requirements, direct rule publication, and promise readiness because both use the same checks, including the requirement that pinned provider promises are published in the stable layer; normal candidate details show publication blockers/global advisories, candidate summaries show `rules: OK | BLOCKED` and list each blocking rule ID/reason and each global advisory once at rule level (a rule that blocks any unit is reported as a blocker, never also as an advisory); stable confirmations gain no publication condition
   - corresponds to the `fresh@{target}` / `fresh@candidate` / `fresh@stable` / `fresh@all` agent triggers (see `framework/concepts.md` and `framework/validation_cache.md` §Freshness Check)
  11. `gate-plan`
    - fix the immutable input snapshot and compute the coverage set for a quality-gate run before any executor reads input (see `framework/verification_scope.md` §Coverage Model and `framework/validation_cache.md` §Write Rules → Tooled writes)
    - `gate-plan --gate validate|verify (--unit NAME | --rule ID) --target candidate|stable [--relationships NAMES|none] [--mode full|delta] [--focus KEY]... [--preview] [--inputs-file PATH] [--rerun CHECK_KEY]... [--replace-open]`: fixes the snapshot and computes the coverage set. For candidate validation, the planner repeats the unit or rule mechanical pre-pass before creating or replacing a run. A failed pre-pass leaves the open run intact. `--mode delta` is the incremental entry and the planner derives the mode from the baseline state: a clean pass baseline plans a delta, a failure record (unit validate or verify) upgrades the plan to a repair, and a salvaged pass cache upgrades verify to a repair (the repair states record `basis: repair`) while a unit validate salvaged pass cache plans a delta that includes the pending checks — repair is a derived state, not a command-line value. Full unit runs require `--relationships name[,name...]|none`, selected from the current change by the coordinator; delta runs accept it optionally. Unchanged passing relationships carry mechanically when nothing changed; validate re-runs them mechanically when the unit changed, and verify re-runs a standing relationship only when one of its recorded consumed keys re-runs (falling back to its coarse key classes when no consumed-key line was recorded), a pinned synthesis evidence input changes, its recorded status failed, or the final-synthesis standard moved. A relationship-only validate delta runs no local check sessions and goes straight to the synthesis; a relationship-only verify run re-checks those relationships directly. Before a verify plan, the coordinator discovers paths for related tests, direct callers/callees, and context dependencies for every acceptance item without judging them, and supplies every discovered file through the `--inputs-file` manifest, including files already in the declared implementation surface (validate uses the delta baseline comparison; verify reuse is conclusion-bound). Unit plans resolve bound `rule_refs` from the current layer (candidate first, stable fallback) and promise provider units in the target layer's promise scope (current layer for a candidate, published stable layer for a stable run); a candidate validate whose provider has a candidate also carries the provider's published stable main spec as read-only comparison evidence, not as a dependency pin. Unit plans enumerate global rules only from the stable layer; candidate global rules remain unpublished until promotion. Manifest entries are evidence available to sessions; physical paths must resolve inside the project root, and files and directories expanded to their repository-content files never create coverage keys. The manifest itself is scratch input and must not be a repository-content file — keep it under `meta/plan_inputs/` or outside the repository. In a verify delta run (including a derived repair), a physical input file absent from the baseline cache's recorded evidence is background material: it creates no coverage key and re-runs no conclusion — the plan notice names the new paths. Coverage keys are validated before run state is written; duplicate acceptance-item ids therefore reject the plan. A verify plan also fails closed on the declared code surface: every acceptance item's non-`<pending>` `implementation_surface` must be a single repository-relative code path resolving to at least one real file (a directory expands to its repository-content files: the files Git tracks plus untracked files that are not ignored) and must not name a spec document — a semicolon list, wildcard pattern, nonexistent path, a directory with no repository-content files, or a spec-document value (`docs/specs/` holds reference objects, not code surfaces) rejects the plan with the item id, the value, and the reason before run state is written (the same rule is mechanical validate Check 3). A spec-document `affects.files` value rejects the plan on the same field-role rule; that field keeps its divergence tolerance, so a path that does not exist yet is still accepted. An all-`<pending>` spec that resolves no code file has no verifiable object and is rejected before run state is written; a partially backfilled spec still plans, and its remaining `<pending>` items are judged by verify Step 6 as MISMATCH. They require a promise-model-valid spec as well: `gate-plan` runs the promise-model checks first and rejects a promise-invalid spec before run state is written — a unit without a real `promises:` list fails the shape check and an item-less set cannot cover its promises, so a verify run never lacks a verifiable object (the same spec fails mechanical `specflowctl validate promise-model`). A verify plan also loads the unit's pending deferred findings from `docs/specs/meta/validation/deferred_findings.json` into the run (immutable input; the final synthesis must dispose them) and prints them in the plan output; a malformed ledger rejects the plan. Session ids remain logical identities in state; their per-session filenames are fixed-length lowercase SHA-256 values, so colons, separators, Unicode, and long paths never become platform-specific filenames. A verify plan's coverage is the alignment keys (acceptance item ids plus one `unit:<unit>` for the whole-unit scan of Steps 1 and 5) plus the quality keys (declared code files); the tooling computes the reviewer units for them (one per report kind and lens — so the `unit:<unit>` key forms its own unit — and one per reviewed file for verify quality), and the coordinator joins the units of one lens and kind into a session; a session's key set is split only when a session declares itself over capacity. Validate delta plans compare each current per-object key's read set against the baseline catalog and the recorded change set: an object re-runs when it is not in the baseline catalog, its read set changed, or a read ref's region changed (a missing baseline ref counts as changed; a removed object leaves the catalog); every evidence-record `##` section declares a `Keys:` block with exactly one `item:` key; rule alignment is one object per rule × section/evidence section plus one `global:rule-interactions` object, cross-unit consistency is one object per consumer × provider promise, a `file:` read compares the recorded `file_presence`, and rule/provider/evidence-record changes are matched to actual references rather than path substrings; a coverage group is selected when any of its objects re-runs, but its session receives only the re-run objects and every other object carries; Check 8 clause decisions are also a freshness unit: a clause re-runs when its rule pins or recorded unit-spec basis pins changed, a clause-only change selects the external group even with no object re-runs, and a missing or malformed basis record fails closed to its rule's clauses; a unit validate failure record derives a repair (failed objects re-run, all objects of an unattributed failed check, each baseline P0/P1 finding forces its bound objects (all objects of its check when unattributed), unchanged pass checks carry, `basis: repair`; a catalog object added or removed follows the same object comparison — a new object re-runs, a carried check containing one is re-judged over that batch, and a removed object leaves the catalog — instead of widening the repair); every object changed, or a moved standard, unusable baseline, unrecorded current input, or an input the plan cannot attribute to the unit's own spec union, covers the full scope; a salvaged pass cache with pending invalidations re-runs those checks in the delta plan; the planner upgrades to full when the estimated delta/repair cost is not lower and prints forced checks or bound objects and carried counts, cost inputs, and on a full upgrade the carried checks/objects it would have given up. Verify delta plans derive the re-run set from each conclusion's own judgment-record pins. Mechanically forced keys: failure-record `fail` keys and `invalidated_checks` (a derived unit validate or verify repair), current keys the baseline never declared, and explicit `--rerun` overrides. A cache without the required chunk evidence is unusable as a baseline: a validate plan covers the full scope, while a verify plan refuses the delta run and directs a full run. Delta plans (including a derived unit validate or verify repair) snapshot carried structured judgments for the final synthesis; no validate cache records a review. `--rerun` remains an explicit additional override, not the persistence mechanism for targeted findings; it applies to full and delta plans. A plan refuses to replace an open run with missioned but unaccepted sessions, or accepted reviewer sessions without pending records; `--replace-open` explicitly discards them. The final synthesis is a derived conclusion, not a coverage key: it has no pending record and a replacement plan re-derives it. Accepted session judgments are stored per coverage key under `meta/pending_judgments/` and a replacement plan imports every key whose standard and evidence pins still hold and whose recorded read set covers the key's current required evidence, except keys the plan explicitly forces with `--rerun` and, over a failure-record or invalidated baseline, any coverage key intersecting the mandatory execution set (failed local judgments, mapped persisted invalidations, finding-bound checks; for unit validate the whole containing check group) — which always re-execute unless an accepted focused judgment's recorded reviewed baseline matches the current blocking baseline digest and its pins and coverage still hold; if the baseline's structured state is unusable or a mandatory key does not map, nothing is imported; a unit validate check-group record additionally must cover every group check the new plan does not carry and every object the new plan requires (a full plan requires the group's whole object catalog), with each `file:` object's recorded presence still current, or its group re-runs; a unit-scan record additionally must have judged exactly the row set the new plan assigns — the full catalog for a full plan, the re-run rows for a row-scoped plan — or the scan re-runs; the imported checks and findings are narrowed to the checks the new plan requires. The replacement and creation form one repository-locked transition, so concurrent plans cannot leave two live runs.
    - `--preview` prints the derived scope without opening or replacing a run. `--focus` forces selected unit report keys. The status action `checkpoint` means the requested work was saved with other keys still outstanding. Only complete coverage can finalize.
    - Check 8 and the verify unit scan report one `Clause: <rule/id> PASS|FAIL|NA <evidence>` per assigned clause. A unit declares bound rules through `rule_refs`. Each gate records applicability separately. Unit validate clauses also report `Clause basis: <rule/id> = <anchor>` lines naming the unit-spec regions their judgment relied on (acceptance item `item:<id>`, promise id, section/narrative heading text, or `whole-unit`); those resolved basis pins let a partial Check 8 mission carry unchanged clauses and re-run only clauses whose rule pins or recorded basis changed, while missing or malformed basis records fail closed. A clause-only change selects the external coverage group and re-judges Check 8 even when no catalog object re-runs.
    - For a coordinator, use `--format json` before session reads. The response includes the run id, coverage progress (covered/uncovered keys), accepted/rejected sessions, `next_action`, and the complete `deferred_findings` array (empty when none are pending). Text format remains available for human inspection.
    - A baseline failure record's blocking P0/P1 `needs_decision` findings do not block planning and no user-answer state is persisted: a full run re-judges the current content from scratch, and a derived repair re-judges the failed and affected conclusions (a unit validate repair injects the record's local P0/P1 findings into re-run check sessions for disposition). A decision that still applies is re-reported as a finding; P2/P3 `needs_decision` findings stay non-blocking advisories.
    - rule targets support the validate gate only
  12. `gate-extend`
    - extend an open quality-gate run's immutable input snapshot in place under the repository mutation lock, without replacing the run
    - `gate-extend --run RUN_ID (--paths PATH[,PATH...] | --inputs-file PATH) [--repo-root PATH]`: files become snapshot refs, directories become expanded surfaces, and logical references stay logical; the run id, the coverage set, and every accepted session stay fixed, and the uncovered keys re-mission with the extended read refs. Supplemental rules are reference material; they never change formal clause coverage or the scan catalog. This is the recovery path when a reviewer reports `missing read ref`; a new `gate-plan` would replace the run instead
    - corresponds to the `specflowctl gate-extend` command row (see `framework/commands.md` and `framework/verification_scope.md` §Verify evidence discovery before planning)
  13. `gate-mission`
    - Encode `--keys` as a single CSV record and pass it as one shell argument. For example, `--keys '"code:src/a,b.go","design:auth:src/a,b.go"'` assigns both keys for one file. The status and mission commands print ready-to-run arguments. `--paths`, scan `files:` and `Finding affects:` lists use the same CSV encoding. Keep `File:` headers literal.
    - `gate-mission --run RUN_ID --keys K1,K2,... --format prompt`: generate the complete mission for one joined, lens-pure key set (join the tooling's `reviewer_batches` units of one lens and kind; split a session's key set only when a session declares `Session over capacity`), including its read refs, scope, and accepted dependency results/digests. Send the output verbatim to an independent reviewer; do not assemble another prompt. `--final` builds the optional final synthesis mission (run only when the run requires one: unit validate — relationships assigned, blocking P0/P1 findings, or a moved recorded final-synthesis standard; verify — relationships assigned, blocking P0/P1 findings, or a moved final-synthesis standard; rule targets never synthesize; refused while any coverage key is still uncovered — the same closure `gate-finalize` enforces). `--out PATH` writes the mission to a file (outside the repository, or under `meta/gate_runs/<run_id>/`) and prints only a confirmation, so the coordinator never reads the mission body into its own context. `--format json` returns the complete mission as structured data. A public mission claims its batch under the repository mutation lock; the mission assigns a `Report path` and contains the reviewer's own `gate-submit` command, so the reviewer writes and submits its report and the coordinator never copies it. A report-kind rejected session's regenerated mission carries its latest rejection reason; a session rejected for an input/run-state failure is refused because the coordinator must replan the run instead. A reviewer that cannot complete returns the incomplete-completion line to the coordinator without writing or submitting a report; the coordinator resolves the blocker (for a missing read ref, with `gate-extend`) and re-missions. A missioned but unaccepted session protects the run from replacement.
  14. `gate-status`
    - JSON and text share one next-action decision. Assigned unit relationships require `synthesize` before `finalize`; for unit validate and verify, blocking P0/P1 findings or a moved recorded final-synthesis standard also require it (their P2/P3 advisories do not); rule targets never synthesize and reject final-synthesis missions and submissions. There is no review-escalation abandon state.
    - After each session submission, use `gate-status --run RUN_ID --format json` to read coverage progress (which coverage keys are still uncovered), the accepted/rejected sessions (including `last_rejection_kind`), the complete `deferred_findings` array, and `next_action` (`replan`, `execute`, `synthesize`, `finalize`, or `none`), plus — while the action is `execute` — the computed reviewer units (`reviewer_batches`, which the coordinator joins by lens and kind) and the keys whose batch a session declared over capacity (`split_required_keys`). An input/run-state rejection makes the next action `replan`: the rejected session's keys leave `reviewer_batches`, `gate-mission` refuses it, and the coordinator replans the run with `gate-plan --replace-open`. The text report remains available: without `--run`, it lists open runs and supports `--gate` / `--unit` / `--rule` filters (`--unit` and `--rule` are mutually exclusive); with `--run`, it shows attempts, rejection reasons, result digests, and the next action.
    - the recovery point after an interrupted run — progress is readable from the run state alone
  15. `gate-submit`
    - record one session report after mechanical validation, then make it visible to `gate-status`/`gate-finalize`
    - Quality reports contain one `File: PATH` block per assigned file, including single-file sessions. Each block owns its conclusion, six assessments, gate findings, and findings. Validate findings in a multi-check session declare their exact check keys with `Finding affects: FINDING_ID = KEY[,KEY...]`; alignment findings are bound to their report key (the acceptance item, or `unit:<unit>` for the unit-level scan). Batching never copies verdicts or finding keys between judgments.
    - `gate-submit --run RUN_ID --session SESSION_ID --keys K1,K2,... --report PATH`: validates that the report's keys equal the assigned coverage keys (within one lens), persists the verbatim report and parsed result, binds dependency result digests, and writes the accepted judgment per coverage key to `meta/pending_judgments/`. The reviewer normally submits its own report; the coordinator verifies the accepted state. There is no review-session submission. The command holds the gate-run mutation lock from state load through the complete write, so a concurrent submission observes an already accepted session as terminal instead of replacing it. A submission is preflighted before writing: an accepted submission commits its public record, shared-task binding, pending records, run state, and session state together with rollback on a write failure; a rejected attempt records `rejection_kind` `report` (reviewer-fixable) or `input` (input drift or run state changed — the coordinator must replan). Final-synthesis submissions check only assigned relationships; local audits are not repeated. New relationship findings link to a failed assigned relationship and affect its key; every new synthesis finding carries the same `(actionable|needs_decision)` resolution label as every other gate finding. They must also cover every input finding and logical status — input findings include the unit's pending deferred findings — and every ownership record must name a terminal retained finding, cite evidence inside the final-synthesis session's read refs, and name a unit that exists in the repository (ownership records apply only to findings whose affected keys all belong to the quality lens, including carried and merged keys). Every merge chain must terminate at a retained input or new cross finding. Every evidence path must be in the final-synthesis session's read refs. A non-cross key is `fail` if and only if at least one gate-driving retained finding of any severity affects it — a finding deferred to another unit is retained and routed but marks no key. The cross key must mirror the cross verdict, and a `FAIL` verdict requires a gate-driving P0/P1 cross finding. Rule validate has no final synthesis, so its single session carries every finding.
  16. `gate-finalize`
    - render the gate cache from the run's accepted session reports after coverage-closure and snapshot checks, validate the candidate with the gate's own freshness chain, then publish it atomically
    - `gate-finalize --run RUN_ID [--timestamp T]`: reapplies the accepted ownership records and canonical severities to the terminal finding set, then derives result, blocking, severity counts, resolution counts, logical statuses, and the judgment baseline from the gate-driving canonical findings (or the rule-validate session merged with carried baseline judgments). Deferred findings are recorded in `GATE_JUDGMENTS.deferred_findings` for audit but are excluded from counts, blocking, statuses, and the carry chain. A verify finalize additionally synchronizes the deferred-findings ledger: it consumes the pending deferrals the run disposed, supersedes the unit's own older deferrals for re-verified files, and records the run's new deferrals under their owner unit; the ledger write is idempotent and a failure after cache publication leaves the run open for a retry. It holds the gate-run mutation lock from the fresh run load through cache publication, ledger synchronization, and run consumption, so a replacement plan cannot overtake an in-flight finalize and an already replaced run cannot publish. It assembles and validates the complete cache before atomically publishing it. A rejected candidate never changes or removes the prior canonical cache. Rule validate has no partial run, so its single checks session supplies all six logical statuses. A validate delta cache records no review: the tooling derives its scope mechanically; a verify delta cache records none. The coordinator supplies no judgment values. A candidate full-run FAIL writes a failure record for every gate (validate/verify: per-check `status` map); no full-run FAIL deletes a cache — the record is the failure-recovery baseline. Finalize also performs judgment store collection inside the same mutation lock, after cache publication and before the run is marked consumed: it deletes stale-protocol judgment records that no published cache binding, no current decision of the deployed standard, and no open run reaches (transitively through record references), prints `Judgment collection: N record(s) / X MB reclaimed` when anything was collected, retains same-protocol history, and a collection failure leaves the run open for a retry. A record's standard is the first component of its slot, so collection decides staleness from where a record is filed and never from its body.
    - A passing unit verify finalize also records `docs/specs/meta/validation/unit/<unit>/promise_state_<layer>.yaml` from the verified spec and the provider fingerprints the run read. The write happens after cache publication; a write failure leaves the run open for a retry.
    - corresponds to the tooled cache write of every complete-coverage quality-gate run (see `framework/commands.md` and `framework/validation_cache.md` §Write Rules → Tooled writes)
  17. `gate-invalidate`
    - `gate-invalidate --gate validate|verify (--unit NAME | --rule ID) --target candidate|stable --check CHECK_KEY [--check CHECK_KEY]...`: record a targeted P0/P1 without publishing a targeted result cache
    - under the gate-run mutation lock, persists sorted, duplicate-free `invalidated_checks` on a matching pass or failure record; also removes matching open gate runs, so an earlier plan cannot later overwrite the targeted finding. Verify invalidates selected immutable judgments and their consumers without deleting history. Acceptance-item ids normalize to `item:<unit>:<item>` and select the requested spec context's current decision even without a cache; different candidate and stable contexts stay independent
    - the recovery plan reads the persisted keys automatically (unit validate and verify revisit pending keys, rule validate covers the whole rule). An unmappable key degrades to the full coverage set; successful finalize clears the handled invalidations, while rejected finalize leaves the failure record unchanged
  18. `promote`
   - unit publication and `validate candidate` share the required-frontmatter check: `id` and `rule_refs` must be non-empty, `id` must match the requested unit, and `status` must be absent or `active`. Missing fields and identity mismatches reject before publication writes; the tool never fills missing references or changes the id.
   - unit publication and `validate candidate` share the same per-item acceptance schema check: every real item must supply its own non-empty required fields, a unique id, a documented `verification_type`, and `runnable: yes|no`; `runnable: no` also requires `not_runnable_reason`. Fields in other items, fenced examples, nested data or later sections cannot satisfy a missing field. Schema rejection identifies the item and field and precedes publication writes; path resolution and semantic review remain separate checks.
   - unit publication preflights the evidence-record destination before any write. An existing destination must belong to the same unit under the deterministic filename/frontmatter rule; foreign or unresolved ownership rejects with the path and leaves main specs, evidence records, candidates, caches and baselines unchanged.
    - validate candidate spec format, mirror the candidate file set into stable (copy the candidate main spec and evidence record, and delete the stable-owned evidence record the candidate dropped when it was declared with `--drop-evidence`), remove candidate files, and rewrite the candidate gate caches into stable confirmation caches
   - `promote --unit <name>`: before cache checks, inspects the candidate unit's direct `rule_refs` and pending global drafts. Missing stable explicit refs block; for a bound candidate/stable pair, clause IDs and applicability conditions must match, a changed constraint blocks unless both unit gates recorded `NA` for the same condition, explanatory edits and unrelated bound drafts do not block, and global drafts are advisory. The internal promote operation repeats the shared check before writes; read errors stop with the failing path. The unit must carry `## Promises`; promote also requires a current `promise_state_candidate.yaml`, verifies the state's own promises and dependency pins against the candidate truth, and requires every pinned provider promise to exist in the stable layer at the same fingerprint (a candidate-only or changed provider is rejected with guidance to promote the provider first). Before any write, it repeats the full candidate pre-pass and rejects any mechanical failure. After publication it identifies consumers in each layer (candidate and stable independently) whose validate or verify records pin a replaced promise and directs the coordinator to `impact_sync`. The stable confirmation summary is separate. The tool independently checks validate+verify+evidence cache freshness before promoting; if any cache is missing, stale, or blocking, promote is rejected with guidance to re-run the appropriate step. The merged verify cache must cover both the alignment and quality lenses and be non-blocking (no P0/P1 findings). The candidate evidence record must be listed in the validate cache. On success, the candidate gate caches are rewritten into stable confirmation caches (`target: stable`, paths rewritten to `stable/`) — the stable delta-recovery baseline for `fresh@stable`, `re*`, and `fork` — and the stable promise state is staged in the same publication transaction as the spec and baseline. Promote retains all rules; deleting a spec file is an ordinary candidate edit, and promote mirrors the candidate file set into stable.
   - `promote --rule <id>`: repeats the full candidate rule pre-pass, copies candidate→stable, deletes candidate, and rewrites the rule validate cache into a stable confirmation cache. Consumer impact assessment is the agent's responsibility. Any mechanical failure blocks the copy. The tool independently checks the rule validate cache freshness. If the cache is missing or stale, promote is rejected with guidance to re-run `validate@{rule}`
   - this is the only write gate
  20. `review collect-default-scope --flow <review_flow>`
    - collect the deterministic default scope for the explicit review flow
  21. `review run-init --flow <review_flow>`
    - create or reuse the full-scope run-state file for the explicit review flow
  22. `review run-validate --flow <review_flow>`
    - validate required run-state fields, timestamps, all fixed statuses including closed statuses, baseline slices, score state when present, dynamic slice parent links, and the fixed `## Findings` block metadata (including severity-derived blocking consistency)
  23. `review run-refresh --flow <review_flow>`
    - recompute slice input fingerprints for an open run-state file, mark changed `passed` slices as `stale`, and refresh `last_updated_at`
  24. `review run-touch --flow <review_flow>`
    - refresh only `last_updated_at`
  25. `review findings-check --file PATH [--repo-root PATH]`
    - read-only validation of a review output file's `## Findings` section (full-scope run-state, design-review run-state, or scoped review report)
    - parses the fixed report finding blocks and rejects malformed blocks, duplicate finding IDs, missing or empty `blocking`/`evidence`/`recommended fix` fields, heading/field `blocking` disagreement, and any declared `blocking` that disagrees with the severity mapping (`P0/P1 -> yes`, `P2/P3 -> no`), naming the finding and required value
    - prints each finding's severity-derived blocking value, `blocking_findings`, and `any_blocking`; never writes files, judges severity, evidence sufficiency, or finding truth, or decides the final review conclusion
  26. `validate write`
    - check whether a file path may be written under current governance constraints
    - `validate write --path <path>` checks whether a path is in an allowed write zone under current governance constraints. The path may be absolute or relative to the current working directory; in-repository paths are matched against the governed write zones enumerated under §Governed write zones above
  27. `validate candidate --unit UNIT`
    - validate candidate spec structure (17 checks: frontmatter; acceptance items; anchor integrity; references; evidence record; body layer-path check; region locatability; surface associations; prose path hygiene; environment agnosticism; reserved content headings; process traces; test doubles; `verification_method` shape; promise model — shape, schema, coverage, and graph; narrative coverage — direct-content narrative blocks are sourced or declared `non_behavior_blocks`; evidence keys — every `##` section declares a resolving `Keys:` block with exactly one `item:` key, and the removed `affects.appendices` field is rejected; a unit without `## Promises` fails)
    - `validate keys --unit UNIT [--layer candidate|stable] [--format text|json]` prints the per-object judgment catalog derived from the spec's existing item/promise/source/affects fields and the current stable global rules that apply by default (each key with its read set; bindings declared in `rule_refs` are already spec fields; supplemental rule files are reference material; every evidence-record `Keys:` section is bound to its item/design objects); read-only — no gate runs and no state is written
    - the unit validate check structure — check ids, allowed verdict tokens, coverage groups, object units, and read selectors — is declared in `framework/unit_validate_checks.yaml`; the tooling embeds a synced copy and a generic engine consumes it. Edit the YAML for structural or verdict changes, then run `cd tooling && go generate ./internal/validatekeys`; the prose checklist remains the judgment standard and tests keep the two aligned
  28. `validate promise-model --unit UNIT [--layer candidate|stable]`
    - validate the three-section unit shape, promise schema, promise coverage, and promise dependency graph for one unit layer (default `candidate`); provider promises resolve in that layer's promise scope (current layer for a candidate, published stable layer for a stable target)
    - a unit without `## Promises` fails; the same checks run inside `validate candidate` Check 15
  29. `validate rule --id RULE_ID`
    - validate candidate rule structure (checks: frontmatter, file path consistency, ID/scope consistency, promotion_owner_unit warning, prohibited fields, final `## Clauses` document)
    - the File path consistency check enforces the candidate-layer condition of checklist Check 3 mechanically (canonical candidate path plus filename/`rule_id` frontmatter agreement); the stable-layer condition of Check 3 and Rule Body Quality (Check 6) are agent-only, not covered by this command
  30. `operation open`
    - declare a bounded change scope and freeze it (see §Operation scope): `operation open (--unit NAME | --rule ID)? [--allow PATH]... [--require-spec PATH]... [--baseline REF] [--parent OP_ID]`
    - resolves the spec-derived scope (target spec files, `implementation_surface`, `affects.files`) plus the caller-declared `--allow` entries, rejects entries inside denied write zones or the exclusions, records the starting commit and the working-tree snapshot that later checks measure against, writes `meta/operations/<operation_id>.json`, and prints the operation id and the frozen scope
    - a path-only operation (no `--unit`/`--rule`) requires at least one `--allow` entry; `--unit`/`--rule` are mutually exclusive
    - `--parent OP_ID` records the predecessor's id as declared lineage and validates the id form only, so a predecessor state already swept by `clean` does not block the re-authorization link
  31. `operation check --id OP_ID`
    - read-only evaluation of the frozen scope against the change set between the open-time snapshot and the current working tree: reports out-of-scope paths, static-policy violations, missing required spec paths, and the `PASS`/`FAIL` result; exit code 1 on `FAIL` or on any fail-closed error (missing operation, git error)
  32. `operation close --id OP_ID [--abandon]`
    - runs the same evaluation; on `PASS` ends the operation and removes its state, printing the close outcome `passed`; on `FAIL` refuses (exit code 1) and leaves the state unchanged, unless `--abandon` is given — then the operation is ended explicitly, printing the close outcome `abandoned` with the violation report, and the state is removed (exit code 0)
  33. `operation update --id OP_ID [--allow PATH]... [--require-spec PATH]...`
    - adds caller-declared allowed paths and/or required spec paths to the frozen values while the operation is open, records the resulting union as an update event, and keeps the spec-derived part unchanged; it never removes an existing path and rejects a closed operation, a denied/excluded entry, or an update with neither flag
  34. `operation status [--id OP_ID]`
    - read-only: without `--id`, lists every open operation (id, target, starting commit, opened_at); with `--id`, prints the frozen scope, starting commit, open-time snapshot, required spec paths, status, and update history
  35. `clean [--dry-run] [--repo-root PATH]`
    - remove disposable state: run directories whose target spec no longer exists or whose open state can no longer resume, terminal run leftovers (a concluded run removes its own state; a surviving consumed or invalidated run is a crash leftover or pre-policy state), shared task files no surviving run references, the consumed scratch input manifests under `meta/plan_inputs/`, undeclared entries under `meta/` (strays — the framework-owned tree holds only the declared layout), the durable per-target records of a target whose spec files are gone from both layers (its validation cache directory, promise state, pending judgments under `meta/pending_judgments/`, and publication baseline, plus the deferred findings it owned), and closed operation states under `meta/operations/` (whose normal lifecycle ends in the close command itself). The same sweep also runs automatically after `gate-plan` and after a successful `promote`; `clean` adds the closed-operation sweep. It never touches shared judgment records, review run-state, or lock files (see `framework/verification_scope.md` §Input roles and `framework/validation_cache.md` §Run lifecycle)
    - `--dry-run` previews the same plan and deletes nothing. Shared judgment records, review run-state, and lock files are never touched; a target's per-target records are reclaimed only once its spec files are gone from both layers. See `framework/validation_cache.md` §Run lifecycle
  36. `resolve --target NAME`
    - read-only three-stage target resolution (`framework/commands.md` §Target Resolution): classifies a target text as `unit`, `rule`, `ambiguous`, or `not_found` and lists every matched path; prints the full `rule_id` for a rule result and marks a rule-prefixed target with no spec files as a new target
    - exits 0 on a single classification; exits 1 on `ambiguous` (matches listed — ask the user to choose) and on `not_found`
## Local State Lifecycle

`meta/` is the framework-owned disposable tree for machine-local state. It holds only work in progress: every state ends when the command that concluded it runs, and the sweep reclaims crash leftovers, unconsumed scratch, and undeclared entries. `docs/specs/meta/` (validation caches, baselines, judgment records, and promise state) is durable, version-controlled project state: the sweep reclaims a target's per-target records (validation caches, promise state, baseline, and its deferred findings) only once its spec files are gone from both layers, and never touches shared judgment records.

Promise state lives at `docs/specs/meta/validation/unit/<unit>/promise_state_<layer>.yaml`. `verify` finalize writes it, `promote` stages the stable record in its publication transaction, and `fork` copies it to candidate; `fresh --unit` is the only read view. See `framework/validation_cache.md` §Promise State Records.

| Entry under `meta/` | Content | Lifecycle end |
|---|---|---|
| `gate_runs/<run_id>/` (open) | Immutable input snapshot, coverage set, session states | Removed by `gate-finalize` on success or by `gate-invalidate`; replaced by the next `gate-plan` for the same (gate, target, layer); swept when the target spec is gone or the run can no longer resume |
| `gate_runs/<run_id>/` (terminal) | Concluded run | Removed by the concluding command; a surviving consumed or invalidated run is a crash leftover or pre-policy state and is swept at every sweep point |
| `gate_runs/shared/*.json` | Cross-run public task records | Removed when no surviving run references the task |
| `pending_judgments/` | Accepted judgments for keys whose run has not finalized, keyed by target/layer/key; a unit validate check-group entry also records its object batch and file-presence pins | Removed by `gate-finalize` after the cache or failure record is published; removed with a retired target's durable records |
| `plan_inputs/` | Scratch `--inputs-file` manifests | Consumed once by `gate-plan`; the sweep clears the directory at every sweep point |
| `operations/<id>.json` | Frozen operation scope | Removed by `operation close` (passed or abandoned); a surviving closed state is swept by `clean` |
| `governance_review/` | Review run-state (full-scope and design reviews) and the fixed scoped review report (`scoped_review_report.md`) | Owned by the review flows: `review run-init` deletes a closed state or an open state older than seven days before starting a new run; each scoped review overwrites its report file |
| `.update-baseline` | Pre-update `specflow/` commit used by `spec_flow_update` | Removed by the update procedure's Step 6 after the format update and impact classification complete; kept across sessions when an update stops for user input |
| Anything else | Undeclared entry (misplaced working file, editor artifact) | Removed as a stray at every sweep point; hidden entries and the lock files (`.gate_runs.lock`, `.operations.lock`) are preserved |
| Undecodable or unprovable state | State that does not load as a complete, valid state | Never deleted — unprovable state is never acted on |

Sweep points: after `gate-plan`, after a successful `promote`, and on demand through `specflowctl clean` (`--dry-run` previews) — the same points also reclaim the durable per-target records of a target whose spec files are gone from both layers. Do not store personal files under `meta/`: it is disposable by contract — use `.tmp/` or a path outside the repository. `meta/.update-baseline` is the update flow's hidden carry: it is preserved by the sweep and removed only when the update completes.

## Review Run-State Commands

The `review run-*` commands require an explicit review flow:

1. `spec_flow_review`
2. `spec_flow_design_review`

Review run-state commands use the `source_repo` layout:
- framework inputs from `framework/`
- templates from `templates/`
- tooling from `tooling/`

They maintain only mechanical fields in:

```text
meta/governance_review/spec_flow_review.md
meta/governance_review/spec_flow_design_review.md
```

Rules:

1. timestamps are written from Go runtime UTC time using `YYYY-MM-DDTHH:MM:SSZ`
2. run-state files record `review_layout` as `source_repo`
3. input fingerprints are computed from repository-relative input files
4. `run-refresh` may change `passed` slices to `stale` when inputs change or disappear
5. tooling must not change `pending`, `blocked`, or `skipped_not_in_scope` into a passing judgment
6. tooling may create and validate the `spec_flow_design_review` score-state skeleton
7. tooling must not write findings, severities, non-blocking optimizations, question scores, score basis, hard-blocker judgments, or final conclusions owned by the active review policy
   - `spec_flow_review` final conclusions are `pass | blocked`
   - `spec_flow_design_review` final conclusions are `pass | pass-with-optimization | blocked`
8. each review flow uses one fixed run-state file
9. when the fixed run-state file is missing, tooling creates the file for a new full-scope review
10. when a new full-scope review starts after a closed or invalid run-state file, tooling deletes the old fixed file before writing the new run state
11. `run-validate` checks structural validity only; a closed run-state file can validate successfully while still remaining unavailable for reuse
12. when the fixed run-state file is valid and open, `run-init` applies the owning review policy's age rule:
   - no more than two hours old: reuse automatically
   - for `spec_flow_review`, more than two hours and no more than 24 hours old: stop for a manual reuse-or-delete decision
   - for `spec_flow_review`, more than 24 hours and no more than seven days old: stop for a manual reuse-or-delete decision and recommend deleting the old run state and starting a new run
   - for `spec_flow_design_review`, more than two hours and no more than seven days old: stop for a manual reuse-or-delete decision
   - more than seven days old: delete as expired and create a new run state
13. after reusing an open run-state file, callers must run `review run-refresh` before continuing review work so changed inputs become stale slices instead of hidden drift
14. `review run-refresh` is the authoritative command for updating `input_fingerprint`; callers must not write manual hash output into run-state files
15. `spec_flow_review` baseline run state includes `supporting_layer_convergence` to force explicit review of promote paths for stable and candidate supporting truth
16. review run-state slice fields follow the generic protocol only through the adoption rules in the active review policy

### Review Findings Check

`review findings-check --file PATH [--repo-root PATH]` is a read-only validation command for a review output file's `## Findings` section (`meta/governance_review/spec_flow_review.md`, `meta/governance_review/spec_flow_design_review.md`, or `meta/governance_review/scoped_review_report.md`; a relative `--file` resolves against `--repo-root`, default `.`).

The command parses only the fixed report finding blocks from `framework/severity_policy.md` §5.1:

1. `none` means no findings.
2. Otherwise each finding block starts with `## F-<id> (P0|P1|P2|P3, blocking: yes|no) — <title>` and contains exactly one `- blocking:`, one non-empty `- evidence:`, and one non-empty `- recommended fix:` field; IDs are unique within the section.
3. The heading and field `blocking` values must agree and must equal the severity-derived value (`P0`/`P1` -> `yes`; `P2`/`P3` -> `no`). A mismatch is rejected with a diagnostic naming the finding and required value.
4. The Findings section runs from `## Findings` to `## Resume` (run-state files), `## Conclusion` (the scoped review report), or end of file. Any other level-2 heading in that range is a malformed finding heading and is rejected, so a mistyped finding heading cannot hide its finding.

On success it prints each finding's severity-derived value, `blocking_findings` IDs or `none`, and `any_blocking: yes|no`. On failure it prints the diagnostics and exits non-zero. It never writes files, judges severity, evidence sufficiency, or finding truth, or decides the final review conclusion.
The scoped review report file `meta/governance_review/scoped_review_report.md` is an output report overwritten by each scoped review, not a run-state file; it has no resume or slice state.


## Tooling Input Set

The default `spec_flow_review` tooling review input set is:

1. the framework tooling policy and this README
2. the current tooling source input set listed below
3. the tooling helper script input set listed below
The current tooling source input set is:

1. `<tooling-root>/cmd/**/*.go`
2. `<tooling-root>/internal/**/*.go`
3. `<tooling-root>/go.mod`
4. `<tooling-root>/manifest.tsv`
5. `<tooling-root>/go.sum` when it exists

The tooling helper script input set is every regular file under:

```text
<tooling-root>/scripts/**
```

This includes install, pull-with-release, push-with-release, build-release, update-tooling-binaries, and version-check scripts.

The manifest is included because it controls which framework-managed and project-managed files `init` and `doctor` inspect or write.
Tooling helper scripts are review inputs because they rebuild or select binaries for the installed tooling source.
They are not binary freshness inputs unless they change compiled binary behavior.

## Tooling Fingerprint Distribution

The tooling source fingerprint has a single authoritative implementation: `toolingfreshness.LiveFingerprint` (used by `build-release` to embed the fingerprint into release binaries). Release scripts do not recompute hashes themselves.

- `specflowctl tooling-fingerprint [--short] [--repo-root PATH]` prints the live fingerprint of the current working tree.
- `push_with_release.sh`/`.ps1` compute the fingerprint via `go run ./cmd/specflowctl tooling-fingerprint` (requires a Go toolchain on the machine running the push) and record it into `tooling/fingerprint.txt` as a release-metadata commit before tagging.
- `tooling/fingerprint.txt` is tracked by git and ships with every checkout. It is not part of the tooling source input set above, so recording it never changes the fingerprint it records.
- Consumer projects run `update_tooling_binaries.sh`/`.ps1`, which read `tooling/fingerprint.txt` and download the matching release binary from the `specflow-tooling-<short-fingerprint>` tag. No local hash computation is needed.
- For all-platform or configured-platform updates, cache reuse requires fetching `SHA256SUMS` from that requested release and verifying every selected binary against it. A local checksum table alone does not establish release identity. Matching cached binaries are retained and the local checksum table is refreshed; unavailable release evidence fails the update. Current-only reuse checks the runnable binary's embedded fingerprint and local checksum.

## Usage Examples

Run ordinary governance commands from the repository root through the stable launcher `<tooling-root>/bin/specflowctl` (`specflowctl.cmd` on Windows).
The launcher detects the current platform and dispatches to the matching `specflowctl-<os>-<arch>` binary in the same directory, so commands never need a platform suffix.
For normal use, install the binaries with `update_tooling_binaries`, which also writes the launchers.
For local tooling development, rebuild them with `build-release`, which also writes the launchers.

When developing the tooling itself, do not assume that ordinary commands may run through `go run`.
The freshness gate requires an embedded build fingerprint for ordinary governance actions.
The commands that may still run through `go run` are exactly the recovery and inspection surface listed under [Freshness Rule](#freshness-rule) — the two surfaces are the same bypass set, so there is only one list to keep current.

Examples:

```bash
./specflow/tooling/bin/specflowctl doctor
./specflow/tooling/bin/specflowctl review collect-default-scope --flow spec_flow_review
./specflow/tooling/bin/specflowctl review collect-default-scope --flow spec_flow_design_review
./specflow/tooling/bin/specflowctl review run-init --flow spec_flow_review
./specflow/tooling/bin/specflowctl review run-init --flow spec_flow_design_review
./specflow/tooling/bin/specflowctl review run-validate --flow spec_flow_review
./specflow/tooling/bin/specflowctl review run-refresh --flow spec_flow_design_review
./specflow/tooling/bin/specflowctl review run-touch --flow spec_flow_design_review
./specflow/tooling/bin/specflowctl review findings-check --file meta/governance_review/spec_flow_review.md
./specflow/tooling/bin/specflowctl review findings-check --file meta/governance_review/spec_flow_design_review.md
./specflow/tooling/bin/specflowctl review findings-check --file meta/governance_review/scoped_review_report.md
./specflow/tooling/bin/specflowctl next --unit ai
./specflow/tooling/bin/specflowctl promote --unit ai
```

## Freshness Rule

Compiled binaries under `<tooling-root>/bin/` are local cache files.
They must fail closed when the embedded tooling fingerprint no longer matches current source.
The fingerprint hashes tooling-root-relative keys such as `cmd/...`, `internal/...`, `go.mod`, and `manifest.tsv`, so identical tooling content has one fingerprint in both layouts.
The launchers beside them are generated content without an embedded fingerprint; a missing launcher is reported by `doctor`.

The local development recovery path is:

```bash
cd specflow/tooling
go run ./cmd/specflowctl build-release --repo-root ../..
```

The normal user recovery path is to download the matching release binaries again for the installed tooling fingerprint.

The minimal stale-binary recovery and inspection surface remains:

1. `build-release`
2. `tooling-fingerprint`
3. `doctor`
4. `help`
5. the internal build-fingerprint query command
6. `next`, `deps` — these are read-only render actions that do not modify project files or advance governance state


Shared implementation files may be associated with multiple units. Unit verify reuses immutable public code judgments while keeping each unit's design and architecture decisions separate. Related stable acceptance requirements must remain ALIGNED before promote. See `framework/shared_judgments.md` for records, delta invalidation and protocol binding.
