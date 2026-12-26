# SpecFlow Bootstrap

SpecFlow records accepted design, behavior, boundaries, and shared rules. Specs are the consensus protocol between the user and the agent: users confirm intent; agents carry it across sessions. Identify the trigger, resolve mode/target, then read its route. If unclear, ask.

Normal user-triggered paths:

- unit: **fork/create → edit → validate → verify → promote**
- rule: **fork/create → edit → validate → promote**

## State Model

**File existence is state.** Neither file: create the candidate. Stable only: fork before editing. Both: edit candidate; leave stable unchanged. Candidate only: keep editing it. Deletion is an ordinary file edit: delete the candidate file, or both files to retire the unit/rule. No separate removal command or approval protocol.

Units (one independently governed engineering responsibility) live under `docs/specs/units/{stable,candidate}/`; rules (reusable shared constraints) under `docs/specs/rules/{stable,candidate}/`. **Stable** is accepted truth. **Candidate** is proposed truth and the normal editable layer. Stable changes use promote — a **mirror publication**: for the promoted unit the stable file set becomes the candidate file set — except the documented `spec_flow_update` update exception. Caches: `docs/specs/meta/validation/`.

Code is observed behavior, candidate is proposed intent, stable is prior agreement. None wins automatically. During `verify`, present divergence and let the user decide.

Outside `verify`: stable only = recorded truth; both = name the layer, never just "the spec"; candidate only = unverified draft; neither = use code read-only.

## Default Editing Workflow

Read-only requests remain read-only. Without a gate trigger, continue the requested discussion/editing without suggesting spec operations or exposing cache state. "Assume editing" selects a workflow, not write permission (`framework/agent_suggestion_rules.md`).

For a unit, run `specflowctl next --unit <name>`. For a rule, inspect stable and candidate paths.

Before editing:

- Candidate exists: edit it.
- Stable only: run `specflowctl fork --unit <name>` or `specflowctl fork --rule <id>`. Never use `cp`. Unit fork copies the evidence record and usable caches (`framework/validation_cache.md`).
- Neither exists: create the candidate using `framework/spec_writing_guide.md`; new rules follow its §6.

Plans declare the candidate spec and evidence before code; stable-only requires fork first. A pure internal refactor/perf fix changing no contract, state, rule, or acceptance criterion needs a one-sentence Spec Impact Assessment. Update candidate before code/tests.

Do not gate before editing. Read, then write. For "only change X" / "do not touch Y", open an operation before editing and complete its check before reporting done (`framework/operations/operation_scope.md`).

## Trigger Routing

Resolve mode, then read the target row and packages.

| Trigger | First action and required packages |
|---|---|
| `validate@{target}` | `specflowctl resolve --target {target}`; full run. Read `framework/verification_scope.md` and `framework/unit_validate_checklist.md` or `framework/rule_validate_checklist.md`. |
| `validate@{target}:check-{n}` / `validate@{target}:{keyword}` | `specflowctl resolve --target {target}`; follow §Targeted Runs; read `framework/verification_scope.md` and `framework/unit_validate_checklist.md` or `framework/rule_validate_checklist.md`. |
| `verify@{unit}` | Resolve candidate/stable; discover evidence paths into the input manifest (`--inputs-file`, kept outside the evidence surface), then full run. Read `framework/verification_scope.md`, `framework/unit_verify_checklist.md` and `framework/shared_judgments.md`. |
| `verify@{unit}:{keyword}` | Follow §Targeted Runs; read `framework/verification_scope.md`, `framework/unit_verify_checklist.md` and `framework/shared_judgments.md`. |
| `verify@{rule}` | no verify; report `validate@{rule}`. Read `framework/verification_scope.md`. |
| `revalidate@{unit}` | `specflowctl resolve --target {target}`; unit delta/repair (per-object and Check 8 clause scope; full scope otherwise). Read `framework/verification_scope.md` and `framework/unit_validate_checklist.md`. |
| `reverify@{unit}` | Preview delta scope, discover affected evidence, plan with `--inputs-file`. Read `framework/verification_scope.md`, `framework/unit_verify_checklist.md` and `framework/shared_judgments.md`. |
| `validate@all` / `revalidate@all` / `verify@all` / `reverify@all` | Batch current-layer gates (candidate first, stable fallback) by `fresh --scope all` status. Read `framework/operations/batch_gates.md` and the target checklist. |
| `promote@{target}` | `specflowctl resolve --target {target}`; confirm intent; read `framework/unit_promote_workflow.md` or `framework/rule_promote_workflow.md`; check applicable gates only. |
| `fresh@{target}` / `fresh@candidate` / `fresh@stable` / `fresh@all` | For `{target}`, resolve via `framework/commands.md`; run read-only `specflowctl fresh`; use `framework/validation_cache.md`. |
| `deps@all` / `deps@{unit}` / `deps@{rule}` | Run read-only `specflowctl deps`; use `framework/verification_scope.md`. |
| `spec_flow_update` | Follow `framework/operations/update.md`; only its update procedure may edit stable structure. |
| `spec_flow_version` | Follow `framework/operations/version.md`. |
| `issue@{n}` / `issue@{selector}` | Follow `framework/operations/issues.md`. |
| Adoption intent ("把这几个模块登记一下" / "继续建档") | Follow `framework/operations/adopt.md`. |
| Bounded-task wording | Follow `framework/operations/operation_scope.md` before editing. |

Project entry instructions, not this router, own meta-governance commands.

## Guides

| Guide | What it does; read it when |
|---|---|
| `framework/agent_suggestion_rules.md` | design/quality/code-review/completion response rules |
| `framework/recovery_patterns.md` | stuck diagnosis and recovery |
| `framework/guidance/project-framing/GUIDE.md` | clarify unclear goal/user/success |
| `framework/guidance/project-inception/GUIDE.md` | cut a project into units; new projects, destructive refactors, or a mismatched unit framework |
| `framework/guidance/scope-cutting/GUIDE.md` | narrow a too-broad request |
| `framework/guidance/solution-design/GUIDE.md` | choose an unlocked approach |

## HARD RULES

**1. Read specs before discussing/changing a unit or rule.** Read its stable and candidate files and name the quoted layer. If neither exists for a read-only request, say so and use code. If the spec does not cover the topic, say so before new work. Create or update the candidate spec only for requested design changes.

**2. Gates are user-triggered; promote checks applicable gates.** Never promote without confirmation. Unit: validate+verify (the verify gate carries the alignment and quality lenses). Rule: validate. P0/P1 blocks promote (`framework/agent_suggestion_rules.md`, `framework/validation_cache.md`).

**3. Gates do not edit truth.** `validate`/`verify` write cache only. Normal stable changes use promote, a mirror publication. `spec_flow_update` owns its documented update exception. `next`, `deps`, `doctor`, and `init` are not gates.

**3a. Never resolve divergence yourself.** Follow `framework/unit_verify_checklist.md` Step 7, present the analysis, and wait for the user's decision; `@all` rounds follow `framework/operations/batch_gates.md`.

**4. Stop and reassess.** Ask when target, mode, package, permission, or next step is unclear. If execution reveals possible impact on recorded behavior, ownership, rules, acceptance, or implementation permission, pause affected implementation mutations and follow `framework/recovery_patterns.md`; read-only diagnosis may continue. Never invent a substitute audit or reconciliation flow.

**5. Fork only through specflowctl.** Use `specflowctl fork --unit <name>` / `--rule <id>`; never manual `cp`.

## Infrastructure

==ATOM_BEGIN:specflowctl_location==
specflowctl is not on PATH. Run it as `<tooling-root>/bin/specflowctl` (for example `<tooling-root>/bin/specflowctl doctor`). `<tooling-root>` is `specflow/tooling`. The launcher resolves the platform binary for the current machine automatically; on Windows the shell resolves the name to `specflowctl.cmd` in the same directory.
==ATOM_END:specflowctl_location==

## Framework Path

==ATOM_BEGIN:framework_path==
Framework documentation files are referenced with the `framework/` prefix (e.g. `framework/operations/update.md`). These files are located at `specflow/framework/`.
==ATOM_END:framework_path==

Bootstrap identity (`framework/hooks.md`): installed framework commit plus `tooling/fingerprint.txt`; `spec_flow_version` compares remote.
