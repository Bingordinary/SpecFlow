# Validate Checklist

## Overview

When an agent executes `validate@{unit}`, it uses the 10 checks defined here. The trigger route in `framework/concepts.md` loads this file at validate time, not proactively.

**Machine-readable structure.** `framework/unit_validate_checks.yaml` declares each check id, its allowed verdict tokens, its coverage group, the objects it judges, and the read set of each object. The tooling consumes that contract through a generic engine; the prose below remains the judgment standard. Adding or changing a check’s structural declaration or verdict tokens is a YAML edit, not a Go edit. After editing the YAML, refresh the embedded runtime copy with `cd tooling && go generate ./internal/validatekeys`; `go test ./internal/validatekeys` fails if the two copies or the Body format verdict tokens drift.

**Delta guarantee.** A delta run is complete relative to the recorded object catalog and read sets, not semantically complete: a semantic dependency no declared link captures is a residual risk. A full run re-asks every judgment against the current content and is the recalibration path.

## Target-layer applicability

Use the planned `Target layer` (`candidate` or `stable`) shown in the gate mission when applying this checklist. All 10 checks apply to both layers. The Prerequisite reads the main spec and the evidence record from that layer, and the Check 1 mechanical pre-pass is candidate-only: a stable-only target runs no mechanical pre-pass and its Check 1 is the agent-judged structural residue alone. A stable confirmation checks accepted content; it does not require a candidate file.

## Prerequisite — Read all unit files

The unit's complete spec is the union of the main spec and its evidence record. All checks that follow operate on this union.

### Read Procedure

Before executing any check, the agent must read the complete unit content. `{layer}` is the resolved target layer (`candidate` or `stable`) per §Target-layer applicability:

1. Read the main spec: `docs/specs/units/{layer}/unit_{unit}.md`
2. Read the evidence record when present: `docs/specs/units/{layer}/evidence/unit_{unit}.md`
3. Read its frontmatter and confirm evidence-record ownership by its `unit` field.
4. Read the content of the record.

### Promise-model checks

The unit-spec shape and promise contract are defined in
`framework/core/promise_model.md`. Unit validate enforces the mechanical
checks; `specflowctl validate promise-model --unit <name>` runs them
standalone. The promise standards are:

1. **Shape** — exactly one `## Design Narrative`, one `## Promises`, and one
   `## Acceptance Items` section, in that order; no other `##` section, and no
   `###` subheadings inside `## Promises` or `## Acceptance Items`.
2. **Promise schema** — stable unit-owned ID (`<unit>.<name>`), summary,
   and a non-empty normative `contract` built from the five contract blocks
   (`operations`, `data`, `occurrences`, `state_machine`, `invariants`); no
   code paths, verification methods, evidence, `verified_by`, or consumer
   lists; `depends_on` entries reference another unit's promise, resolve, and
   form no cycle — neither a promise cycle nor a unit dependency cycle.
3. **Coverage** — every promise is covered by at least one acceptance item;
   every contract-verifying item references a promise owned by the same unit;
   every non-contract item declares `non_promise: true` with a reason.

Standards 1–3 are mechanical: `specflowctl validate candidate` enforces them in
its promise-model check (check 9; `validate promise-model` runs the same checks
standalone).
Cross-unit promise consistency is judged by Check 7; item-promise consistency
by Check 5b.

## Mode Selection

**Mechanical pre-pass:** for a candidate target, every full and delta `validate@{unit}` run starts with `specflowctl validate candidate --unit {name}` (see Check 1). A mechanical FAIL stops the run. Correct the candidate and repeat the pre-pass. For candidate validation, `gate-plan` enforces the same checks before creating or replacing a run. Unit publication repeats them before any write. Warnings alone allow the run to proceed. It also includes the evidence key check: every evidence-record `##` section declares a resolving `Keys:` block with exactly one `item:` key, and the removed `affects.appendices` item field is rejected. A stable-only confirmation has no mechanical pre-pass — the tool checks the candidate layer only — so the Check 1 residual judgments stay agent-verified (see §Target-layer applicability).

| Trigger | Mode | What to execute |
|---------|------|-----------------|
| `validate@{unit}` | full | All 10 checks, grouped into 4 coverage keys: `document` (checks 1, 10), `design` (2, 3, 4), `acceptance` (5), `external` (6, 7, 8, 9). Only `external` reads dependency and rule refs. A delta run re-judges the object batch whose dependencies changed; the tool records the object catalog, and the check status comes from the check verdicts and retained findings. When relationships are assigned, blocking P0/P1 findings exist, or the recorded synthesis standard moved, the final session runs before finalize (a run whose only findings are P2/P3 advisories and whose synthesis standard has not moved finalizes without one). |
| `validate@{unit}:check-{n}` | targeted | Single check `{n}` only. User explicitly chooses focus. Use the focused unit workflow. |
| `validate@{unit}:{keyword}` | targeted | Match keyword to check name (e.g., "design" → Check 2, "scope" → Check 3). User explicitly chooses focus. Use the focused unit workflow. |

**Keyword domain:** validate keywords resolve to check names — `structure` (Check 1), `design` (Check 2), `scope` (Check 3), `evidence` (Check 4), `acceptance`/`coverage` (Check 5), `affects` (Check 6), `cross-unit` (Check 7), `constraint` (Check 8), `ownership`/`surface` (Check 9), `consistency` (Check 10). A keyword matching no check name is a no-match — ask the user for clarification.

**Output** — Follow `framework/verification_scope.md` §Targeted Runs. Save accepted unit results at a checkpoint or finalize when complete.

**Subagent permissions:** validate executes one report-kind-pure session batch per independent repository-content read-only sub-agent session — the sub-agent may inspect file content, search text by pattern, locate files by name pattern, query read-only repository history, and run the read-only framework inspection subcommands its checks instruct it to run (`specflowctl deps`, `specflowctl surfaces`, `specflowctl validate candidate`, `specflowctl validate promise-model --layer <candidate|stable>`). It may write its own report at the mission's `Report path` and run the one `gate-submit` command the mission prints; it must NOT modify repository files, run other state-changing commands, or delegate to other agents. The main agent sends `specflowctl gate-mission --run {run_id} --keys {keys} --format prompt` output verbatim; its check keys are the session scope (see `framework/verification_scope.md` §Coverage Model), and the reviewer submits its own report. Focused checks use the same sessions.

### Stable-only mode

When no candidate spec exists (validate against stable), run the same 10 checks against the **stable** content using §Target-layer applicability:

1. Read the stable main spec: `docs/specs/units/stable/unit_{unit}.md`
2. Read the stable evidence record when present: `docs/specs/units/stable/evidence/unit_{unit}.md`
3. Run all 10 checks against the stable content — the Check 1 mechanical pre-pass does not run for a stable-only target (see §Target-layer applicability), and Checks 6/7/8/9 are the live part: referenced files, dependency-unit contracts (Check 7 resolves provider promises in the published stable layer), rules, and declared surfaces may have changed since promote, so the stable content may no longer hold (e.g. a new rule now prohibits something the stable design does, or another unit now declares a file this surface also declares)
4. **PASS** → `gate-finalize` writes the validate cache with `target: stable` (confirmation state consumed by `fresh@stable`; `mode: full`, whole-file hash and recorded region identities; same coverage sequence as Step 9)
5. **FAIL** → `gate-finalize` writes a failure record (`result: fail` + `blocking: true`, `mode: full`, `basis: full`, and the per-check `status` map — `pass`/`fail` for every executed check; full runs re-execute local checks and may carry unchanged relationship judgments — the confirmation state stays visible as BLOCKED and is the failure-recovery baseline); its result file carries the findings (the final synthesis dispositions any retained FAIL findings; a standalone run presents them, while an `@all` round follows `framework/operations/batch_gates.md` §Stable-Only Failures without reprinting the finding blocks), and the run recommends forking the unit (`specflowctl fork --unit <name>`) to reconcile the stable content with the changed dependency or rule. Do not edit stable directly; normal candidate-to-stable writes use promote (the `spec_flow_update` update exception and whole-object deletion own the stable-write exceptions)

The stable confirmation cache is read-only state: it grants no promote eligibility (stable has no gate). Delta re-runs (`revalidate`) apply to stable-only targets with a usable pass baseline (`result: pass`, STALE recovery); a unit validate failure record derives a repair (`basis: repair`; the full-scope confirmation plan when the repair cannot be derived), and a MISSING stable cache needs the full confirmation run — see `framework/verification_scope.md` §Stable-only Targets and §Delta Runs → Layer applicability.

## Execution Rules

- Each check reports the verdict tokens its Body format line allows (`PASS | FAIL`, `PASS | WARNING`, or `PASS | WARNING | FAIL`) with a reason.
- On FAIL, the agent must identify **which information sources contradict each other** (e.g., "spec body describes auto-retry logic but no acceptance item covers it") in the FAIL reason, and record the fix in the FAIL reason. When the finding is written out, its `evidence:` block quotes the contradicting sources verbatim and its `fix:` (or `decision:`) field states the repair — the entry line's location reference is a pointer, not the evidence.
- Resolution types:
  - **actionable** — A concrete repair can be made inside the current candidate spec without user judgment.
  - **needs_decision** — Requires user input (unclear intent, missing decision, or external dependency). A blocking P0/P1 such finding stops the flow until the user answers; a P2/P3 such finding is a non-blocking advisory.

==ATOM_BEGIN:finding_severity_ownership==
## Finding severity ownership

Each finding's `[{severity}]` is assigned by the session that raises the finding. When the final synthesis (`framework/verification_scope.md` §Final synthesis) retains or merges findings, it may raise a retained finding's canonical severity conservatively, and it may lower a retained finding's grade only through the evidence-backed regrade of `framework/severity_policy.md` §9.4; counts and blocking derive from the canonical severities (see `framework/severity_policy.md`).
==ATOM_END:finding_severity_ownership==

## Output Format

==ATOM_BEGIN:report_skeleton==
## Unified Report Skeleton

### Report skeleton and field definitions

All gate reports (validate and verify) share the same report skeleton below. The header lines (`Result`, `Blocking promote`, `Key counts`, `Resolution counts`), the Findings block fields, and the `Next step` line are identical across gates; only the body content and the gate-specific extra lines inside each finding block are gate-specific and defined in each checklist file. The Findings section follows the header because on FAIL it is the decision surface — the body is its audit and evidence.

```
────────────────────────────────────────────
{gate}@{target} · {mode} · {layer}
Result: PASS | FAIL
Blocking promote: yes | no
Key counts: Findings: N (P0: a | P1: b | P2: c | P3: d)
Resolution counts: Actionable: x | Needs decision: y
────────────────────────────────────────────
Findings: none
# or, one entry per finding:
Findings:
  [{severity}] {location} — {issue} (actionable | needs_decision)
    problem: {one-sentence statement of what is wrong, naming the concrete subject}
    evidence:
      - {verbatim quoted source content} — {source label}
    impact: {what goes wrong or stays undecidable if this is not resolved}
    fix: {concrete repair action}                  # actionable
    # or
    decision: {the question the user must answer}  # needs_decision
    options:
      - {candidate option}
    {gate-specific detail lines}
    ref: {anchor or line reference}                # optional, tracking only
────────────────────────────────────────────
{body}
────────────────────────────────────────────
Next step: {concrete next command with reason, or "None"}
────────────────────────────────────────────
```

**Field definitions:**

- `{gate}@{target}` — the gate and target that produced this report, e.g. `validate@user_auth`, `verify@user_auth`. Gates: `validate`, `verify`. Targets: unit or rule name. `verify` is the spec-vs-code behavioral alignment check: item sessions (`item:<unit>:<item>`) judge each acceptance item and author its divergence analysis, and one unit-level scan session per run (`unit:<unit>`) checks structural alignment and external-contract surplus.
- `{mode}` — `full` for full runs; `targeted (user requested: {keyword})` for targeted runs; `delta` for a delta re-run (`revalidate@{unit}` / `reverify@{unit}`), `repair` for a derived failure-record recovery (`revalidate@{unit}` for a unit validate; `reverify@{unit}` for verify). A validate delta/repair plan that covers the full scope (every object re-runs, the baseline is not usable, or the delta/repair is not cheaper) is recorded as a full run (`basis: full`); a unit validate failure record derives a repair (`basis: repair`), while a rule validate target has no delta and no repair.
- `{layer}` — the spec layer checked: `candidate` | `stable`.
- `Result` — `PASS | FAIL` for both gates. For coverage runs this value is generated by `gate-finalize` from the accepted sessions (or from the single rule-validate session); the coordinator never supplies it. The gate is decided by severity: FAIL means retained P0/P1 findings exist. Unit validate grades P0-P3, where P2/P3 are non-blocking advisories (recorded in the cache, never blocking), so a validate FAIL is always driven by P0/P1 findings; rule validate grades findings P0/P1 only; verify FAIL means retained P0/P1 mismatches/findings exist.
- `Blocking promote: yes | no` — `yes` when the run FAILs (retained P0/P1 findings exist); `no` otherwise. Valid for both gates.
- `Key counts: Findings: N (P0: a | P1: b | P2: c | P3: d)` — N is the retained finding count (a + b + c + d) and a/b/c/d are generated by `gate-finalize`; the coordinator never supplies them. Unit validate's P0/P1 counts are blocking and its P2/P3 counts are recorded non-blocking advisories (`framework/validation_cache.md` §Advisory carry) — both are counted in N; rule validate grades findings P0/P1 only, so its P2/P3 counts are always 0; verify's blocking mismatches equal the P0/P1 counts and non-blocking mismatches equal the P2/P3 counts. Gate-specific summary numbers (validate's failed checks and advisory findings, verify's coverage) appear in the body.
- `Resolution counts: Actionable: x | Needs decision: y` — x counts the retained findings labeled `(actionable)` and y counts those labeled `(needs_decision)`; x + y = N. The counts cover the same finding set as `Key counts` and are generated by `gate-finalize`, which records them in the cache frontmatter as `actionable_count` and `needs_decision_count`; the coordinator never supplies them. Focused checkpoints publish no complete cache; there the counts cover the reported findings of the executed checks.
- `{body}` — gate-specific content defined in this file's body format section (validate: one line per check; verify: per-item alignment and divergence analysis plus the unit-level scan).
- `Findings:` — `Findings: none` when no finding is retained; otherwise one entry per finding: a unified entry line `[{severity}] {location} — {issue} (actionable | needs_decision)` followed by the finding block's required detail lines. `actionable` — a concrete repair can be made without user judgment (verify: direction `spec_gap`/`code_gap`); `needs_decision` — requires user input or a design decision before the fix can be made (verify: direction `needs_design`/`blocked`). The block is written for a reader who has not opened the spec or the code: delete every `ref:` line and every `§`, line-number, or other anchor reference from the field text, and the reader must still learn what is wrong, what the conflicting sides say, what is at risk, and what to fix or decide. Anchors appear only in the optional trailing `ref:` line, which carries tracking information and no meaning.
  - `problem:` — one sentence naming the concrete subject (acceptance item id, field or parameter name, behavior) and what is wrong with it; never an anchor, region name, or pointer.
  - `evidence:` — the quoted content that proves the claim, as one or more indented `- {verbatim quoted source content} — {source label}` sub-lines. Contradiction findings quote both conflicting sides verbatim; undefined or missing behavior lists the defined part and the missing part; spec-vs-code findings quote the declared behavior and the implemented behavior. A validate P3 finding uses its `fact_anchor:` line as this evidence form.
  - `impact:` — what goes wrong, or stays undecidable, if the finding is not resolved.
  - `fix:` — actionable findings: the concrete repair action. `decision:` — needs_decision findings: the question the user must answer, with `options:` sub-lines listing the candidate choices.
  - The block's detail lines are contiguous indented lines directly under the entry line — no blank lines inside the block (the block is stored and re-rendered verbatim when a finding is carried into a partial run).
  - `{gate-specific detail lines}` — gate-specific extras follow the shared fields: alignment `root_cause:`, `direction:`, and `confidence:`; unit validate its mechanically required `fact_anchor:` for P3 findings. Rule validate adds none.
  - Findings are grouped into the **batch group** and **individual group** defined in this file's batch classification section when this file defines one; when this file defines no batch classification or grouping is inactive, present them flat with no group heading. These group names are presentation grouping only and are not the same thing as a finding's `(actionable)` / `(needs_decision)` resolution label: `needs_decision` findings always go to the individual group, while an actionable finding may sit in either group. Batch-group entries carry the same fields; terse one-line values are fine.
- `Evidence recording:` — reports carry no dependency declarations. `gate-finalize` records the run's whole input surface: one cache entry per input-surface file with its whole-file `hash`, plus a per-check marker (`check` + lens, and the failure status on failure records) for every executed judgment. Spec objects resolved by name are recorded as logical references so a layer move does not stale the cache (see `framework/validation_cache.md` §Format → Entries). Partial runs record the re-run keys' markers alongside the carried keys' snapshotted markers; focused checkpoints persist only reviewer results.
- `Next step:` — the concrete command to run next with its reason; `None` when nothing further is needed. A finding's fix lifecycle has three states with fixed wording: `finding_open` → "Resolve the findings, then re-run the target-appropriate re-check command (`validate@{target}:check-{n}`; unit targets also `verify@{target}:{keyword}`) to confirm"; `fixed_pending_recheck` → "Fixes applied; re-run the target-appropriate re-check command to confirm." — only after the approved fix was actually written; `verified` → "Re-check passed." — only after a re-check confirmed the fix. A gate report is always produced before any fix is applied (fixes wait for their governing approval rule), so an actionable finding's report-time `Next step` is always the `finding_open` wording. Other guidance: both gates green → "if the design is finalized, run `promote@{target}`"; needs_decision → "awaiting your decision on {item}"; nothing further → `None`.

**Presenting the report to the user:** When the main agent shows a completed gate report in a Markdown-rendered surface (chat, PR comment, issue), wrap the entire report — from the first separator line through the last report line (including any trailing summary line or targeted note) — in a fenced code block (a text-tagged triple-backtick fence, extended when the report itself contains backtick runs), and keep the report text unchanged inside the fence. Ordinary Markdown paragraphs collapse single newlines into spaces, which merges the Findings block into one paragraph; the fence preserves the skeleton's line breaks and indentation. Put any explanation outside the fence. This rule applies only to the user-facing presentation: the reviewer's session report at the mission's Report path is plain text for `gate-submit` and is never fenced.

**Targeted runs:** name the requested keys and report whether the result was checkpointed with remaining keys or finalized with complete coverage. A targeted rule check is feedback only.

### Completion — Persist Gate Cache

A gate run is complete only when its result is persisted and visible to `fresh`/`promote`. A report alone does not satisfy the gate.

- **Full (`validate@{target}` / `verify@{unit}`, `mode: full`, `basis: full`)** — complete only when the coverage run finished and its cache was written: (1) `specflowctl gate-plan --gate {validate|verify} (--unit {name} | --rule {id}) --target {candidate|stable} [--relationships NAMES|none] [--inputs-file PATH]` fixed the immutable input snapshot, local coverage set, and relationship scope (`--relationships` is required for full unit runs and optional for delta/repair; select names or `none`) **before any executor read input** (before mission assembly / sub-agent launch) — the input manifest adds evidence that every session may read but never creates a coverage key, and it must not be a repository-content file (keep it under the ignored `meta/plan_inputs/` or outside the repository); (2) the tooling's computed reviewer units for the uncovered coverage were joined by the coordinator into sessions — one per report kind, and a session's key set is split only when a session declares it exceeds that session's capacity — and, for each session, generated a mission with `specflowctl gate-mission --run <run_id> --keys <k1,k2,...> --format prompt`, sent it verbatim to one independent reviewer; the reviewer wrote the report at the mission's Report path and submitted it with the mission's `specflowctl gate-submit --run <run_id> --session <session_id> --keys <keys> --report <path>` command until `gate-status` reports full coverage; (3) when the run requires a final synthesis — unit validate: assigned relationships, blocking P0/P1 findings, or a moved recorded synthesis standard (its P2/P3 advisories need no session); verify: assigned relationships, blocking P0/P1 findings, or a moved recorded synthesis standard — one independent final synthesis was generated with `specflowctl gate-mission --run <run_id> --final --format prompt`; the synthesis reviewer wrote and submitted it with the mission's `specflowctl gate-submit --session cross --keys cross` command; rule targets never synthesize (a rule with blocking findings writes the failure record directly) and always skip this step; a run with no assigned relationships, no triggering findings, and no moved recorded synthesis standard skips this step; (4) the coordinator ran `specflowctl gate-finalize --run <run_id>` and the cache `docs/specs/meta/validation/{unit|rule}/{name}/validate_result.md` | `verify_result.md` was written; (5) `fresh@{target}` (`fresh --unit {name}` / `fresh --rule {id}`) shows the expected gate state (`FRESH` for `result: pass` / `blocking: false`, `BLOCKED` for `result: fail` / `blocking: true`). A candidate **full-run** FAIL writes a failure record (`result: fail` / `blocking: true`; validate/verify records declare `pass`/`fail` for every executed judgment) — the failure-recovery baseline; a unit validate failure record derives a repair (`basis: repair`), while a rule validate failure record recovers with the full `validate@{rule}` confirmation run. A finalize that finds mid-run content drift on a full run salvages the run: the result is persisted with the drift's affected report keys recorded in `invalidated_checks` — a salvaged pass cache is a recovery baseline that `fresh` reports `STALE` until its recovery plan re-runs the invalidated keys (unit validate: delta, rule: full scope, verify: repair); a salvaged failure record keeps its blocking findings (`BLOCKED`, or `STALE` with the findings named when its evidence also changed), and the next plan re-runs the invalidated keys with the failed judgments (unit validate and verify: the derived repair; rule validate: the full scope). A structural divergence (the input surface itself changed) and any drift on a partial run are rejected and write no cache. See `framework/validation_cache.md` §Write Rules and §Failure handling by gate role.
- **Delta/repair (`revalidate@{unit}` / `reverify@{unit}`, `mode: full`, `basis: delta`, `basis: repair`, or — for a validate full-scope plan — `basis: full`)** — the same coverage-run sequence. A **validate** delta is planned mechanically from the per-object catalog: an object re-runs when it is not in the baseline catalog, its read set changed, or a read ref's region changed; a coverage group is selected when any of its objects re-runs, but its session receives only the re-run objects and every other object carries. For unit validate, Check 8 clause decisions are also a freshness unit: a clause re-runs when its rule pins or recorded unit-spec basis changed, a clause-only change selects the external coverage group and re-judges Check 8 even when no object re-runs, and a missing or malformed basis record fails closed to its rule's clauses. Every evidence-record section is bound by its `Keys:` block with exactly one `item:` key. If every object re-runs, the run is recorded as a full run (`basis: full`); an unusable baseline, unrecorded current input, or unattributable input covers the full scope; a moved check-section standard re-runs its own group, a shared-document edit re-runs every group that reads it, and a moved final-synthesis standard re-runs the synthesis over the carried local results. A unit validate failure record derives a repair: failed objects re-run (all objects of an unattributed failed check), persisted invalidations are forced, each baseline P0/P1 finding forces its bound objects (all objects of its check when the finding is unattributed), unchanged pass checks carry, and the run records `basis: repair`; the repair upgrades to full when it is not cheaper or its status map/catalog is unusable; a catalog addition or removal follows the object comparison (new objects re-run, a carried check containing a new object is re-judged over that batch, removed objects leave the catalog, and a missing baseline read ref counts as changed) instead of widening the repair; the plan prints the forced checks or bound objects with their counts, the re-run/carried object counts, the cost inputs, and on a full upgrade the checks/objects it would have carried. There is no review session. A recovery over a **failure record** injects the record's local P0/P1 findings into the re-run sessions: each finding is disposed by the check session its keys belong to (`fixed` / `not fixed` / `superseded`, with evidence), an unfixed finding keeps its baseline grade and stays blocking, and the recovered failure record carries the unresolved findings under their original ids so the next recovery plan re-injects them (see `framework/verification_scope.md` §Delta Runs → Failure recovery). For unit validate, the final synthesis runs when relationships are assigned (the baseline's standing relationships whenever the design or acceptance group re-runs, or the coordinator's selection on a relationship-only delta), blocking P0/P1 findings exist, or the recorded synthesis standard moved; a P2/P3-only run whose synthesis standard has not moved presents its findings directly. A **verify** delta derives the re-run set from each conclusion's own record pins and from the evidence its key currently requires (a new file in a declared surface), adds current keys the baseline never declared and explicit `--rerun` overrides (repair also forces failed judgments, persisted invalidations, and failed relationships), and carries the rest; the whole derived set executes under the standard checklist, and `gate-finalize` merges the re-run evidence with the carried baseline evidence. Rule targets have no delta.
- **Targeted (`:check-{n}` / `:{keyword}`)** — follow `framework/verification_scope.md` §Targeted Runs. Unit reviewers submit the selected work. Report a checkpoint with outstanding keys or complete the ordinary synthesis and finalize. A rule check reports directly and records blocking contradictions through `gate-invalidate`.

**Self-check:** `ls docs/specs/meta/validation/{unit|rule}/{name}/` and `fresh@{target}` (unit: `fresh --unit {name}`, rule: `fresh --rule {id}`).
==ATOM_END:report_skeleton==

## Body format (validate)

One line per check, numbered as in this file:

```
1. Structural integrity: PASS | WARNING | FAIL — reason
2. Design executability: PASS | WARNING | FAIL — reason
3. Scope consistency: PASS | WARNING | FAIL — reason
4. Evidence-record consistency: PASS | FAIL — reason
5. Acceptance coverage & verifiability: PASS | FAIL — reason
  5a. Coverage & correspondence: PASS | FAIL — reason
  5b. Semantic consistency: PASS | FAIL — reason
  5e. Item verifiability: PASS | FAIL — reason
6. Affects-source validity: PASS | FAIL — reason
7. Cross-unit consistency: PASS | WARNING | FAIL — reason
8. Constraint alignment: PASS | FAIL — reason
9. File associations (mechanical): PASS | FAIL — reason
10. Internal consistency: PASS | WARNING | FAIL — reason
```

When a final session ran, report its summary: `Cross-check: N/M PASS|FAIL — reason` for M assigned relationships, or `Cross-check: PASS|FAIL — reason` for finding disposition only. Do not print results for unassigned relationships. Then report the counts:

```
Failed checks: N | Advisory findings: K
```

**Multi-finding enumeration:** When a FAIL reason contains multiple distinct findings, list each finding under the check line as its own entry in the unified finding format `[{severity}] {location} — {finding} (actionable | needs_decision)`, followed by the shared finding block (§Output Format). The entry line must begin with the bracketed severity after optional indentation — the parser accepts indentation or a single leading `-`, but not a numbered prefix, so the session report keeps entries as standalone lines; the presented summary may re-number them (`5a-1`, `5a-2`, ...) as presentation only. Each entry carries a location reference (the contradicting information sources, per Execution Rules), the finding statement, its resolution type, and the block fields:

```
5a. Coverage & item-set correspondence: FAIL — 2 findings
  [P1] {location} — {finding} (actionable)
    Problem: ...
    Evidence:
      - ...
    Impact: ...
    Fix: ...
  [P1] {location} — {finding} (needs_decision)
    Problem: ...
    Evidence:
      - ...
    Impact: ...
    Decision: ...
    Options:
      - ...
```

A check with a single finding keeps the existing one-line reason format plus the finding entry and block.

**Object attribution lines:** when all failures of a check can be attributed to individual assigned objects, append one `Failed object: <id>` line for each failed object; omit these lines for that check if attribution is incomplete (the repair then covers the check). For each finding confined to specific assigned objects, append `Finding objects: <finding_id> = <object_id>[,<object_id>...]`; later repair re-runs only those objects instead of every object of the check. Omit the finding-objects line only when the failure is genuinely check-wide.

## Check result grading (validate)

`WARNING` on a check line means the check raised only non-blocking material — hygiene advisories or P2/P3 findings (`framework/severity_policy.md` §10) — and no blocking finding; it is not a failed check and never blocks the gate.

**Counting rules:**
- `Findings: N (P0: a | P1: b | P2: c | P3: d)` — N is the number of retained findings (a + b + c + d) across all executed checks; a/b/c/d the count per severity. validate grades blocking findings P0/P1 and non-blocking advisories P2/P3 (`framework/severity_policy.md` §10) — P1 is the raising session's default for blocking findings, the §10.1 blocking families are contract-decided per class, and a P0 grade requires the §9 boundary check (see Severity handling below). P2/P3 advisories are listed in the Findings section with full blocks, recorded in the cache, and carried; they are included in N and the resolution counts, but never count toward `Result` or `Blocking promote`. `Resolution counts` partitions the same N findings by their `(actionable)` / `(needs_decision)` label. In targeted runs, only executed checks are counted.
- `Failed checks` is the number of FAIL checks among executed checks, shown in the body's check lines. WARNING is not a failed check.
- `Advisory findings` (Check 1 warnings) are presented on the check line's reason and counted separately as `Advisory findings: K` in the body. They are never counted in `Findings` and never affect `Failed checks`.
- The same counts are reused in the Present Findings summary (`Findings` N = batch group items + individual group items).

**Per-item merge rule:** Findings from sub-check 5e that reference the same acceptance item (same location) and whose fix is a rewrite of that item are merged into **one finding**: the merged entry's issue line summarizes the item defect, and its `evidence:` block quotes each violated rule and the offending text. The merged entry's severity is the highest among its violated rules (P0 > P1); a P0 grade still requires the §9 boundary check per the Severity handling section. Findings from 5a (spec body regions) and 5b (each contradiction is an independent fix edit) are not merged — their locations and fixes differ.

On a standalone run, when findings mix resolution types (within one check or across checks), the report presents each finding with its own resolution — a blocking P0/P1 `needs_decision` finding stops the flow until the user answers, while a P2/P3 `needs_decision` finding is a non-blocking advisory presented with the findings. Inside an `@all` round, all findings are report-only in the result file and no decision is collected.

**Evidence discipline:** every check line's reason must reference the spec content the verdict covers (section title, item id, evidence section). A PASS with no reference means the check did not run — report FAIL with "no evidence basis". The check-line reference is the verdict trace; a finding separately carries the quoted content in its `evidence:` block.

---

## Check 1 — Structural integrity

**Purpose:** Verify the file is parseable, has the required fields and sections, and every declared reference resolves.

**Mechanical pre-pass (candidate targets only, before gate-plan):** for a candidate target, `specflowctl validate candidate --unit {name}` enforces frontmatter, acceptance-item schema, path existence and resolution, rule/evidence references, section and region locatability, unique item ids, promise-model shape/schema/coverage/graph, and evidence-record key format. A mechanical FAIL stops the run. Warnings are advisory. A stable-only target runs no mechanical pre-pass; its session judges the stable content directly.

**Agent-judged residue:** confirm the section and acceptance-item regions cover the real items and that headings and item boundaries are unambiguous. Do not judge prose style, path wording in narrative, environment placeholders, changelog wording, or process traces.

**PASS:** mechanical pre-pass passes and regions are unambiguous.
**FAIL:** a mechanical failure or an ambiguous region boundary (actionable).


## Check 2 — Design executability

**Purpose:** Check whether the current declared scope leaves a decision that an executor would have to guess. This is not a judgment that the design is optimal, complete for the future, or free of alternative approaches.

**Scope:** read the unit's Design Narrative, promises, acceptance items, and evidence record for the current declared scope only.

**Execution steps:**

1. For each declared behavior or promise, check whether the executor can determine from the spec alone:
   - what happens on error, failure, timeout, or dependency failure when that path is part of the current scope;
   - who owns, stores, and cleans up state when state is part of the current scope;
   - input limits, boundary conditions, and state transitions needed by the declared behavior;
   - whether a behavior conflicts with a stated goal, non-goal, or boundary.
2. If a decision is missing and needed for the current scope → FAIL finding (actionable when the spec can be corrected directly; needs_decision when the user must choose). Every finding names the concrete missing decision and where it is needed.
3. A decision may be explicitly deferred: when the spec states the boundary (for example "this round does not handle X" or "the host decides Y"), it is not a finding.
4. Do not flag possible over-engineering, missing rationale, alternative designs, or speculative future risks. Those belong in design discussion, not the gate.

**PASS:** every decision needed to implement the current declared scope is defined or explicitly bounded.
**FAIL:** a required current-scope decision is missing or conflicts with a declared goal/non-goal/boundary.


## Check 3 — Scope consistency

**Purpose:** Verify that the declared scope, goals, non-goals, and boundaries do not contradict each other or the described behaviors.

**Execution steps:**

1. Read the unit's goal, responsibility scope, non-goals, boundaries, dependencies, and ownership declarations.
2. Check for direct contradictions: a behavior that contradicts a stated non-goal or boundary; a goal that the declared behaviors cannot satisfy; an ownership or dependency statement inconsistent with the declared scope.
3. Do not judge whether the unit should be split or whether the scope is too large.

**PASS:** scope declarations and behaviors are consistent.
**FAIL:** a direct scope contradiction is found (actionable or needs_decision).


## Check 4 — Evidence-record consistency

**Purpose:** The evidence record is optional. When present, it must not contradict the main spec or contain unresolved references.

**Execution steps:**

1. If no evidence record exists, PASS.
2. If it exists, check:
   - an evidence-record statement directly contradicts a promise, acceptance item, or narrative declaration → FAIL (actionable);
   - an evidence-record file path or rule reference does not resolve → FAIL (actionable);
   - other stale, unfilled, or unused sections are non-blocking advisories only.
3. Do not require zombie/orphan/residual lifecycle cleanup as a blocking finding.

**PASS:** no evidence record, or no direct contradiction or broken reference.
**FAIL:** direct contradiction or broken reference.


## Check 5 — Acceptance coverage & verifiability

**Purpose:** Every promise has an acceptance item, every item maps to a promise or design declaration, all statements are mutually consistent, and each item has an observable pass condition.

### Sub-check 5a — Coverage & correspondence

- Every promise is covered by at least one acceptance item.
- Every contract-verifying item names a promise owned by this unit and declares its `source` narrative block when one exists; the source block must be the one that carries the behavior the item proves.
- An uncovered promise or an explicit contradiction between an evidence-record declaration and a promise/item is a FAIL.
- Orphan or duplicate traceability clues that do not create a contradiction are non-blocking advisories.

### Sub-check 5b — Semantic consistency

- Compare the Design Narrative, promise contracts, acceptance items (against promises and against each other), and any evidence record for direct contradictions in values, scope, behavior, or direction.
- A contradiction must quote both sides and explain why both cannot hold → FAIL (actionable).

### Sub-check 5e — Item verifiability

- Every acceptance item must have an observable, falsifiable pass condition: if the implementation were broken, the condition could reveal it.
- Do not require a fixed number of scenarios, a happy-path-plus-failure-path rule, exact contract-element density (S1–S5), information increment, or wording templates.
- An item with no observable condition → FAIL (actionable).

**PASS:** coverage, consistency, and verifiability hold.
**FAIL:** uncovered promise/contract contradiction/orphaned contract carrier or unverifiable item.


## Check 6 — Affects-source validity

**Purpose:** Declared `affects` paths and references are valid and mechanically resolvable.

**Execution steps:**

1. For each acceptance item, verify each declared `affects.rules` entry is a global rule or listed in `rule_refs`, and each `affects.files` / `affects.evidence_files` path exists and resolves inside the repository.
2. If an evidence record exists, verify its file path references resolve.
3. Do not judge ownership categories or whether a file "should" be evidence beyond the mechanical field rules.

**PASS:** all declared references resolve.
**FAIL:** missing or invalid reference (actionable).


## Check 7 — Cross-unit consistency

**Purpose:** The unit's promises must not directly conflict with the promises of a dependency unit.

**Execution steps:**

1. Resolve the provider units named by promise `depends_on` edges in the target layer's promise scope.
2. Compare this unit's promises with each provider's promises for direct conflicts in shared protocols, data formats, fields, error codes, or behavior.
3. A contract change that affects a dependency unit must be explicitly declared; undeclared impact → FAIL (needs_decision).
4. Do not check private implementation details of another unit, transitive internal fields, or single-source style preferences.

**PASS:** no direct conflict and no undeclared contract impact.
**FAIL:** direct conflict (actionable) or undeclared cross-unit impact (needs_decision).


## Check 8 — Constraint alignment

Read every current-layer global rule and referenced bound rule on a full run. Assess every assigned clause against this unit’s design. A partial mission lists only the clauses to judge. Append exactly one line per assigned key after the ordinary report, for example `Clause: g_rule_data/deletion NA No deletion path in the declared design`. For each assigned clause also append at least one `Clause basis: <rule/id> = <anchor>` line naming the unit-spec region the judgment relied on: `item:<acceptance item id>`, a promise id (or `promise:<id>`), a `##` section heading or `###`/deeper narrative-block heading text, or `whole-unit` when the judgment (including an absence proof) covered the whole spec. Every anchor must resolve. Use `PASS` for an applicable obligation met, `NA` for an excluded case, and `FAIL` for a violation with a blocking finding. Cite concrete evidence for every outcome, including absence. Never infer NA from a missing input. Request the missing evidence. Never copy another gate’s conclusion. On a partial run the clause key is the freshness and carry unit: a clause whose rule pins and recorded basis still hold carries, while a clause whose condition changed, whose applicable constraint changed, whose basis region changed or no longer resolves, or whose baseline result is FAIL re-runs; a missing or unusable basis record fails closed to the affected rule’s clauses.

**Purpose:** The candidate design must not violate global constraints or bound rules.

**Execution steps:**

1. Read the current-layer global rule set (`docs/specs/rules/candidate/g_rule_*.md` when present, otherwise `docs/specs/rules/stable/g_rule_*.md`) and each bound rule listed in `rule_refs`. Current-layer global rules apply to every current-layer unit by default and are not repeated in `rule_refs` (see `framework/spec_writing_guide.md` §5). Execute the two framework dependency prohibitions:
   - **Circular dependency prohibition** — run the mechanical promise-contract check first (`specflowctl validate promise-model --unit <name> --layer <candidate|stable>`): a promise contract cycle fails every unit that owns a promise on it, and a **unit dependency cycle** — two units each having a promise that depends on a promise of the other — also fails every unit on it. The promise graph is built from promise `depends_on` edges and is the authoritative contract cycle relation; unit edges aggregate every promise of one unit onto another, so two units can be mutually dependent through different promises while the promise graph stays acyclic. `deps` orders the units structurally over every promise dependency edge and marks a unit dependency cycle as one invalid group in that order; `deps --unit <name>` reports the unit's publication blockers and publication-cycle state over provider promises that are not yet published stable — unpublished provider edges are the only publication-order blockers; a unit dependency cycle separately fails validate and stops promotion. The session still verifies its own unit's declared edges: read this unit's promise `depends_on` (required for the cross-unit work below anyway) and confirm each edge matches the graph the tool reports — a mismatch is a tool-input problem to report, not a judgment call. A contract cycle or a unit dependency cycle is a validate violation; analyze and present cycle-resolution guidance only when the mechanical promise-model check reports one. `deps@all` reproduces the structural dependency order and cycle members (see `framework/verification_scope.md` §Dependency Analysis); `deps@{rule}` reports rule consumers. Graph build failures are fail-closed: an unreadable unit spec (permission, corruption) blocks the whole graph, so the mechanical promise-model check fails every unit with the failing file named in the Details — repair the file and re-run validate. A unit's missing or malformed `## Promises` section fails that unit and its consumers, not unrelated units.
   - **Layer-order prohibition** — for each applicable rule that records a repository layer order, resolve the order from that rule's recording and each unit's declared architecture layer from its spec truth (architecture section or design decision records); a promise `depends_on` edge from a lower-layer unit to a higher-layer unit is a violation. Units whose spec records no architecture layer are not judged by this prohibition.
2. Check the candidate design against the assigned clauses:
```
   - Is every "must not" prohibition respected?
   - Is every "must" requirement satisfied?
```
3. **Cycle resolution guidance:** distinguish the two violations and the promotion diagnostic. A **promise contract cycle** (reported by the mechanical promise-model check) is a spec violation: extract the shared contract into a rule (making the dependencies star-shaped), or re-draw unit boundaries so the coupled contract lives in one unit. A **unit dependency cycle** (reported by the mechanical promise-model check and `deps`) is also a spec violation: two units are mutually dependent through different promises (for example `a.p1 → b.q1` and `b.q2 → a.p2`), which leaves the promise graph acyclic but makes the units unorderable and their implementations mutually referencing; extract the shared contract into a rule or redraw unit boundaries. A **publication-order cycle** (`deps --unit <name>`) is the promotion diagnostic of a unit dependency cycle whose edges are all unpublished: every member waits for another member's unpublished contract, so none can be promoted first; fixing the unit cycle is the fix. Present the analysis to the user; the user decides the resolution, and the fix is applied only after explicit approval.
4. **Rule exception re-evaluation:** Read the candidate spec's frontmatter `rule_exceptions` field (see `framework/spec_writing_guide.md` §3). For every recorded exception, first verify its reference validity, then re-evaluate whether the exception still holds against the current implementation and the current rule content:
   - Referenced rule is neither a current-layer global rule nor a bound rule listed in this unit's `rule_refs`, or the reason is missing → FAIL (actionable: correct or remove the invalid exception entry)
   - Exception no longer justified (architecture was rewritten, rule changed, or the reason expired) → FAIL (actionable: report the exception for removal; the removal is applied only after user approval)
   - Exception still justified → keep it and state the re-examination verdict in this check's reason
5. **Evidence-record constraint check:** Include evidence-record behavior descriptions, API contracts, and behavior definitions in the constraint and bound rule checking. If the record describes behavior that violates a global constraint or bound rule → FAIL (actionable: align the record with constraints)

**PASS:** Candidate (main spec + evidence record) is compatible with all constraints and bound rules; all recorded rule exceptions are still justified

**FAIL:** Constraint or rule violation found in the main spec or the evidence record (actionable)

**Check method:** Candidate × current-layer global rule set × bound rules three-way cross-reference

---

## Check 9 — File associations (mechanical)

**Purpose:** Report the mechanical surface-association audit for the unit's declared files.

**Execution steps:**

1. Run `specflowctl surfaces` and confirm every declared file path resolves and the association audit passes.
2. Report PASS when the audit passes; report FAIL with the invalid path or inconsistency named. Do not judge whether a file semantically participates in an item here; semantic behavior mismatches belong to verify Step 2.

**PASS:** mechanical association audit passes.
**FAIL:** an unresolvable or inconsistent file declaration.


## Check 10 — Internal consistency

**Purpose:** Check the unit spec as a whole for internal contradictions that span sections.

**Execution steps:**

1. Read the complete spec union (main spec and optional evidence record).
2. Report a FAIL only when two authoritative statements directly contradict each other and a reader cannot determine which one holds (P0/P1; actionable or needs_decision).
3. Localized wording or presentation suggestions are non-blocking advisories; do not require a particular prose style or require the reader to reconstruct decisions beyond what the spec states.

**PASS:** no cross-section contradiction.
**WARNING:** only localized wording suggestions.
**FAIL:** a direct cross-section contradiction remains.


## Step 9 — Write validate cache (tooling finalize)

When relationships are assigned, blocking P0/P1 findings exist, or the recorded synthesis standard moved (a run whose only findings are P2/P3 advisories and whose synthesis standard has not moved finalizes without a synthesis), after all local check sessions complete the independent final session checks only the assigned validate relationships and disposes existing findings without repeating local checks, and supplies the dispositions and relationship results the tooling's status closure consumes (the effective check-status map is tool-derived — the report carries no status lines). `gate-finalize` then decides the cache mechanically from that accepted synthesis:

==ATOM_BEGIN:cache_evidence_path_forms==
**Recording cache evidence — tool-generated:** gate cache entries are never agent-declared. `gate-finalize` records one entry per file of the run's input surface (the union of every coverage key's read refs and the cross-synthesis surface), each carrying the whole-file `hash` of the current bytes, plus a per-check marker (check key + lens; failure status on failure records). Reports carry no `Dependency scope` lines; there is nothing for a reviewer to declare and nothing to validate against `read_refs`.

Spec objects that are resolved by name (a dependency unit's main spec or evidence record, a rule file) are recorded as **logical references** instead of physical paths — `unit:{name}` for a unit main spec, `unit:{name}:evidence` for a unit evidence record, `rule:{id}` for a rule file. The run's own target files (the unit's own main spec and evidence record; for a rule target, the candidate rule file and its stable sibling) and code files keep physical paths. A logical reference resolves at freshness time to the current-layer file (candidate first, stable fallback), so promoting the referenced unit or rule does not stale a cache whose recorded content is unchanged (see `framework/validation_cache.md` §Logical References).
==ATOM_END:cache_evidence_path_forms==

- **If all checks PASS:** the coverage run writes the validate cache per `framework/validation_cache.md` format:
  - `gate-finalize` creates `docs/specs/meta/validation/unit/{name}/` as needed
  - Collect dependency evidence for every file read during validation, including:
    - Main spec file
    - The evidence record (when present)
    - All referenced files (rule_refs are already included)
  - `gate-finalize` assembles the cache from the accepted reports and the run input surface: one entry per input-surface file (whole-file hash) and one marker per executed check (check key = the agent check number; see `framework/validation_cache.md` §Format); for a unit validate cache it also records `read_digests` for the named structural reads the catalog uses.
  - The `gate-finalize` write produces `validate_result.md` with `result: pass`, `target: candidate`, `mode: full`, and the complete input-surface evidence (whole-file hash per file) and the recorded `read_digests` region identities for the catalog's named reads.
  - Follow `framework/verification_scope.md` §Targeted Runs. Save accepted unit results at a checkpoint or finalize when complete.

- **If any FAIL remains (full run, candidate target):** `gate-finalize` writes a failure record (`result: fail` + `blocking: true`, `mode: full`, `basis: full`, severity counts, findings body, and the per-check `status` map — `pass`/`fail` for every executed check; full runs re-execute local checks and may carry unchanged relationship judgments) — the failure-recovery baseline for `revalidate@{unit}`. Promote must not proceed. Proceed to Present Findings. (A stable-only full FAIL writes the same record shape — see §Stable-only mode.) After the findings are resolved, `revalidate@{unit}` derives a repair: the failed objects (all objects of an unattributed failed check), each baseline finding's bound objects or relationship (all objects of its check when unattributed), persisted invalidated checks, newly affected checks, current keys the baseline never declared, and explicit `--rerun` overrides all re-run; unchanged pass-check objects carry, and the cache records `basis: repair`. The record's local P0/P1 findings are injected into the re-running check sessions for disposition. Each carried `pass` was executed as a complete independent judgment, and its recorded content is unchanged (see §Delta re-run and §Failure handling by gate role in `framework/validation_cache.md`). During the fix iteration, targeted unit re-checks (`validate@{unit}:check-{n}` / `:keyword`) follow `framework/verification_scope.md` §Targeted Runs; their accepted results persist at a checkpoint, and complete coverage finalized with `gate-finalize` restores the cache.

## Per-object catalog (unit validate)

The tool derives and records a **per-object catalog** for every unit validate run. Each object is one judgment unit with a read set: the spec or external refs its judgment depends on. The catalog covers the spec's existing item/promise/source/affects fields plus the run's derived rule references (a current-layer global rule applies by default and is never declared in `rule_refs`; supplemental rule files never add formal rule objects); no new spec field is required. Rule alignment is one object per rule × `##` section plus one `rule:<id>:evidence` object and one `global:rule-interactions` object; cross-unit consistency is one object per consumer promise × provider promise; Check 3 keeps `global:scope`, Check 5 keeps `global:acceptance-coverage`, and Check 9 keeps `global:surface-associations`. Check 4's item-evidence object reads the item's `source` design sections as well as the item and its evidence section, so a redesigned behavior domain re-runs the residual judgment. The evidence record has its own structure/consistency objects and a Check 6 reference object; every evidence section is bound by its `Keys:` block with exactly one `item:` key. Check 5b contradictions are registered as one cluster object per connected group of related items (sharing promise, source, verification surface, or affects file): the cluster reads every member item, the Design Narrative source blocks those items declare, and the unit's promise contracts (for narrative and referenced or matching-subject promise comparisons), and judges all pairwise contradictions inside it, so object count grows with groups rather than item pairs. A connected group larger than 24 items is split into deterministic covering clusters of at most 24 member items; every original item pair still appears together in at least one cluster, so no required comparison is dropped while no cluster carries an oversized member set. Check 1's structural fingerprint includes the document's region layout (headings, field keys, list entries, fences, and the placement of prose lines), so a prose-only edit that changes region semantics — such as a paragraph added after the acceptance item set — reopens `global:graph`, while a wording edit inside an existing prose line does not; `item:affects` reads the affects declaration, the item's `implementation_surface`, the cited `affects.evidence_files` paths, and the formal rule-declaration surface (`rule_refs` plus global rules, so a rule-membership edit reopens Check 6) rather than item prose; and evidence structure/consistency objects read the evidence record plus the structural fingerprint. Check 8 clause decisions are recorded in `rule_clauses` with their unit-spec basis pins: on a partial run a clause key is its own freshness and carry unit, and a clause-only change selects the external group even with no object re-runs.

The reviewer's report carries the **check verdicts and findings only**. There is no per-object verdict table: the check verdict covers every object the check declares, and a finding names the check keys it affects. `gate-finalize` records the catalog in `validate_objects` and Check 8 clause decisions in `rule_clauses`; a delta or repair run compares each current object's read set against that catalog and carries the objects whose read sets are unchanged, and compares each Check 8 clause's rule pins and recorded basis pins and carries the clauses whose pins still hold (a clause-only change selects the external coverage group even when no objects re-run; a missing or malformed basis record fails closed to its rule's clauses).

Rules:

- A cluster of objects belongs to one coverage group (document / design / acceptance / external). A delta or repair run selects a group when any object in it re-runs, but the session receives only the re-run objects; every other object in the group is carried from the baseline catalog. Check 8 clause work selects the external group and re-judges Check 8 even when no catalog object re-runs; the partial session then has only its re-run clauses (and any re-run objects) assigned, and unchanged clauses carry by their rule pins and unit-spec basis pins.
- In a delta or repair, a session judges only the objects assigned to it: the object id names the check and judgment family, and its read set bounds the judgment. A check that declares an **Object scope** maps its execution steps to objects there; a check without that paragraph keeps its object ids and read sets as the mapping.
- A check with recorded P2/P3 advisories re-runs the advisory's bound objects belonging to that check (from `AffectedObjects` filtered by object check); an advisory with no bound object for that check falls back to re-running every object of that check (`framework/validation_cache.md` §Advisory carry).
- A changed read set re-runs the object even when no current line overlaps its own region.
- An object whose read set includes `unit:<unit>` covers the whole unit spec and re-runs on any own-spec change.
- The check status comes from the check verdict and the retained findings; the catalog fixes which objects the judgment was assigned. A carried check carries its baseline check verdict.

---

## Delta/repair re-run (revalidate@{unit})

Candidate targets, plus stable-only targets with a usable baseline — a delta re-run against a stable-only target whose confirmation cache is MISSING reports the missing-baseline message — "No usable confirmation baseline. Run the full `{command}@{target}` (confirmation check) first, or `specflowctl fork {--unit|--rule} {name}` to start a new round." — and stops (see `framework/verification_scope.md` §Delta Runs → Layer applicability). Triggered by the user when the cache is STALE or BLOCKED. Follow §Delta Runs in `framework/verification_scope.md`:

1. **Preconditions** — a usable delta baseline is a clean pass cache (`mode: full`, `result: pass`). A failure record is a repair baseline: the plan derives the repair from its failed objects (all objects of an unattributed failed check), Check 8 clauses whose baseline result is FAIL, and the per-object/rule-clause records, and upgrades to the full scope when the repair cannot be derived. A salvaged pass cache with pending `invalidated_checks` is a delta baseline whose pending checks re-run (with any other selected objects); an unusable baseline or a cache without the per-group standard binding covers the full scope instead. A baseline that records the per-group standards is a delta baseline; a moved check-section standard re-runs that group and carries the others, while a shared-document edit moves every group. A MISSING cache has no baseline — tell the user the full command must run; do not start it.
2. **Plan** — run `specflowctl gate-plan --gate validate --unit {name} --target {candidate|stable} --mode delta`. The planner derives the current per-object catalog and compares each object's read set and the recorded region content identities (`read_digests`) against the current catalog and regions. An object re-runs when it is not in the baseline catalog, its read set changed, or a named read ref's region content identity differs (a missing identity or a baseline read ref that no longer resolves in the current document counts as changed); a removed object leaves the catalog. A coverage group is selected when any of its objects re-runs, but its session receives only the re-run objects; every other object is carried. Check 8 clauses are compared per clause: a clause whose rule pins and recorded unit-spec basis pins still hold carries, a clause whose rule pins changed or basis region no longer resolves re-runs, a clause-only change selects the external group even when no object re-runs, and a missing or malformed basis record fails closed to its rule's clauses. If every object re-runs, the plan is recorded as a full run (`basis: full`). A unit validate failure record derives a repair: failed objects re-run (all objects of an unattributed failed check), persisted invalidations are forced, each baseline finding forces its bound objects (all objects of its check when unattributed), unchanged pass checks carry, and the run records `basis: repair`; the repair upgrades to full when it is not cheaper. A salvaged pass cache with pending invalidations re-runs those checks in the delta plan; an unusable baseline, an unrecorded current input, an input the plan cannot attribute to the unit's own spec union, or a repair whose status map/catalog is unusable covers the full scope; a catalog addition or removal follows the object comparison instead (new objects re-run, a carried check containing a new object is re-judged over that batch, removed objects leave the catalog, and a missing baseline read ref counts as changed); a moved check-section standard re-runs its own group, a shared-document edit re-runs every group that reads it, and a moved final-synthesis standard re-runs the synthesis over the carried local results. Every evidence-record section is bound by its `Keys:` block; a changed section re-runs its keyed objects. The planner compares the estimated delta/repair cost (sessions + the re-run object batch + planning/merge overhead) against the full plan and upgrades when it is not cheaper, printing the cost inputs, the forced checks or bound objects with their object counts, the re-run/carried object counts, and on a full upgrade the checks/objects it would have carried. The planner reports the planned scope before execution; the executor does not re-derive it.
3. **Execute** — execute exactly the planned coverage keys (protocol: `framework/verification_scope.md` §Coverage Model); the reviewer submits each report with `specflowctl gate-submit --run <run_id> --session <session_id> --keys <keys> --report PATH`. Any P0/P1 finding during the re-run writes a **failure record** (`result: fail`, `blocking: true`, severity counts, findings body, `mode: full`, `basis: delta`, `basis: repair`, or `basis: full`, and the per-check `status` map derived by `gate-finalize`; carried checks record `carried`). Stop and report the failure record; a standalone run presents the findings, while an `@all` round follows `framework/operations/batch_gates.md` §Round Protocol (result file only, not reprinted).
4. **On PASS** — `gate-finalize` rewrites `validate_result.md` with `mode: full`, `basis: delta` (a subset of objects re-ran), `basis: repair` (a failure-record repair), or `basis: full` (full scope), `target: candidate` (stable-only target: `target: stable`), a fresh `timestamp`, a complete `files` list, and the current `validate_objects` catalog. The check status map comes from the check verdicts and retained findings. Logical references (`unit:{name}` / `unit:{name}:evidence` / `rule:{id}`) are carried over the same way. There is no review record.

---

## Judgment severity

### Severity handling

validate grades findings on the shared P0–P3 scale, instantiated for spec documents in `framework/severity_policy.md` §10. **Blocking findings (P0/P1)** — contradiction or undecidability: conflicting authoritative statements, undefined referenced behavior, unfalsifiable assertions, missing current-scope decisions, and traceability pins pointing at blocks that do not carry the behavior. P1 is the raising session's default for blocking findings; a P0 grade is a judgment-based assignment: the session that raises it must read the impact surface the grade depends on (the downstream consumer, dependent unit, or the section/evidence record the claim relies on) and establish the boundary in `framework/severity_policy.md` §9. **Non-blocking advisories (P2/P3)** — non-blocking advisories under §10.2: a P3 must carry a reproducible `fact_anchor`, and P2 covers real non-blocking findings that do not meet the P3 floor. Each finding's severity is assigned by the session that raises it; the final synthesis (when the run has one) may raise the canonical severity of a retained or merged finding conservatively, and may lower a retained finding's grade only through the §9.4 evidence-backed regrade, and counts and blocking derive from those canonical severities. A baseline finding recovered from a failure record keeps its baseline grade — the synthesis never sees it and no later run re-grades it. Targeted runs apply the same grading discipline but do not create run state.

Check-line WARNINGs are presented for awareness only — they enter neither the batch group nor the individual group, need no decision, and do not block the flow. They are presented on their check line's reason even when all checks PASS, and are never emitted as bracketed findings. P2/P3 findings (`framework/severity_policy.md` §10) ARE bracketed findings with full blocks, listed in the Findings section after the blocking ones; like WARNINGs they never count toward `Result` or `Blocking promote`, never trigger `gate-invalidate`, never reject the synthesis at `gate-finalize`, and never require a final synthesis of their own. Each P2/P3 finding is recorded in the validate cache with the check key it was raised under and carried with that check's judgment across delta runs (`framework/validation_cache.md` §Advisory carry), so a finding the user chose not to fix now does not re-fire on every later pass — it is re-judged only when its owning check re-runs.

---

## Present Findings

The presentation and per-finding decision rules in this section are the standalone-run protocol. Inside an `@all` round, the round is review-only: the count-only summary and reporting follow `framework/operations/batch_gates.md`; per-target findings are written to the result file and not reprinted, and no fix is applied in the round.

### Batch classification (validate)

When FAIL items exist, the main agent classifies each finding into a **batch group** or an **individual group** before presenting. These group names are presentation grouping only and are not the same thing as each finding's resolution type (`actionable` / `needs_decision`): `needs_decision` items always go to the individual group, while an actionable finding may sit in either group (`Needs decision: 0` can coexist with actionable findings presented in the individual group). Classification uses each FAIL's resolution type (actionable / needs_decision) and the check definition — it adds no new analysis; for batch group candidates it only runs lightweight assertion re-verification (see Assertion re-verification below).

**Batch group eligibility:** A finding enters the batch group only if its fix is fully determined by an objective standard — no interpretation of design intent is required. The batch group is limited to these fix types:
- Check 1: missing required frontmatter fields (standard: the required fields list)
- Check 1: rule_refs / evidence references to non-existent files (standard: file existence)
- Check 1: the evidence record's path, name, or declared owner not following the convention (standard: the deterministic path and ownership rule)

All other FAIL findings — including 5e item-verifiability findings, Checks 2/3/4/6/7/8, and every needs_decision item — go to the individual group. **needs_decision items always go to the individual group.**

No activation threshold: findings are aggregated at check level rather than presented flat per item, so splitting out the batch group adds constant cost and always reduces the decisions the user must make — there is no over-splitting scenario. The batch group is inherently limited by the fix-type list above.

==ATOM_BEGIN:batch_findings_mechanism==
**Assertion re-verification:** After eligibility passes, the main agent re-verifies each batch group candidate's core assertion with 1-2 deterministic checks:
- Sub-agent claims "X is missing" → confirm X is really absent from the cited location (read the file, check existence, or grep as appropriate)
- Sub-agent claims "the cited source states X explicitly" → read the cited line, confirm X is really written there, without vague wording ("or", "suggested", alternatives)
- Sub-agent claims "the correct pattern exists elsewhere" → confirm that reference really exists

Re-verification failure → item moves to the individual group. This runs before execution because a post-execution check re-run cannot detect a wrong-direction fix — once the documents are made consistent, the re-run passes and the error is cemented.

**Execution boundary:** Classification is presentation only — it is not an authorization to act. On a standalone run, nothing is implemented until the user explicitly agrees to the whole batch group. The user may approve the batch, release it without changes, or move individual items out to the individual group. Before confirming, the user may ask to expand any batch item (full analysis plus on-the-spot re-check); expanded items move to the individual group and are decided individually. Inside an `@all` round, presentation and reporting follow `framework/operations/batch_gates.md`; the round is review-only and applies no fixes, and this classification does not alter that protocol.

**Batch group presentation note:** When batch grouping is active, add: "This grouping is a classification suggestion only — nothing is applied until you confirm. Each item shows its judgment basis; ask to expand any item if in doubt — expanded items move to the individual group."
==ATOM_END:batch_findings_mechanism==

On a standalone run, after classification, present the findings (§Summary format) and wait for the user's decision per HARD RULE 3a:
- **Batch group:** one decision on the whole group per §Batch classification.
- **Individual group:** present each finding with its resolution type (actionable / needs_decision) and wait for the user's decision per HARD RULE 3a. Do not offer a structured resolution menu.

### Fix execution rules

On a standalone run, nothing is implemented before the user approves the findings (HARD RULE 3a); an `@all` round is review-only and applies no fixes (`framework/operations/batch_gates.md` §Round Protocol), so any fix after it requires a separate user instruction under the same approval rule. Every approved fix must resolve the finding at its **ground truth**: before editing, determine which side of the reported contradiction is authoritative — the implementation code for contract shape, or the governing section the spec's own declarations point to — then reconcile **every** manifestation of the same root cause in one pass (the example, the promise entry, the acceptance item, the narrative). A fix that edits only the manifestation the report named while its contradicting statements remain is incomplete: the finding stays `finding_open`, and the next re-run reports the same root cause again from another angle. `fixed_pending_recheck` is recorded only after the whole root cause is reconciled. When the ground truth itself is unclear — neither side can be established from code or declarations — the finding is `needs_decision`: a **blocking P0/P1** decision stops the flow until the user answers, while a **P2/P3** decision is a non-blocking advisory recorded with the findings. The user owns the truth call, not the fixer.

### Summary format

Present the findings using the unified report skeleton (§Output Format). The header, `Blocking promote`, key counts, resolution counts, and `Next step` follow the skeleton; the Findings section is command-specific and defined here.

```
────────────────────────────────────────────
validate@{unit} · full · candidate   # targeted runs: validate@{unit} · targeted (user requested: {keyword}) · candidate
Result: FAIL
Blocking promote: yes
Key counts: Findings: N (P0: a | P1: b | P2: c | P3: d)
Resolution counts: Actionable: x | Needs decision: y
────────────────────────────────────────────
Findings:
  Batch group (N items) — fix fully determined by an objective standard:
    - [{severity}] {location} — {issue} (actionable, based on: {standard reference})
      problem: {one-sentence statement naming the concrete subject}
      evidence:
        - {verbatim quoted source content} — {source}
      impact: {what goes wrong if unresolved}
      fix: {concrete repair action}
    ...
  Individual group (M items) — presented one at a time:
    1. [{severity}] {location} — {issue} (actionable | needs_decision)
      problem: ...
      evidence:
        - ...
      impact: ...
      fix: {repair action}   # actionable
      # or
      decision: {the question the user must answer}   # needs_decision
      options:
        - ...
    ...
────────────────────────────────────────────
{body — the executed check lines, one per check; Failed checks: N and Advisory findings: K shown in the body}
────────────────────────────────────────────
Next step: {actionable (finding_open) → "Resolve the findings, then re-run `validate@{unit}:check-{n}` to confirm"; needs_decision → "awaiting your decision on {item}"}
────────────────────────────────────────────
```

`Findings` (N) equals the sum of batch group items and individual group items, and the resolution counts partition those same findings (x + y = N). Group membership and resolution label are not the same thing: `needs_decision` findings always go to the individual group, and an actionable finding can sit in either group.

Suppressed findings are dispositioned in the cross report's audit artifact and do not appear in the report or its counts.

When no finding qualifies for the batch group, present flat with no group headings:

```
Findings:
  [{severity}] {location} — {issue} (actionable | needs_decision)
    problem: ...
    evidence:
      - ...
    impact: ...
    fix: ...
  ...
```

### Validate-specific notes

- **Re-validation rule:** After any fix is applied, the agent must NOT re-run validate automatically. Executing gate commands is user-triggered only (see HARD RULE 2 in `framework/concepts.md`). The agent guides the user to a targeted re-check with the concrete command and waits for the user to trigger it. The same boundary applies inside a `validate@all` / `revalidate@all` round: the round is review-only and applies no fixes; any fix after the round requires a separate user instruction, and re-checking requires a new user trigger (`revalidate@all` / `validate@all` according to fresh status, see `framework/operations/batch_gates.md` §Round Re-check Boundary). Affected-check mapping: acceptance item edits (any field) affect the Check 5 family — suggest `validate@{unit}:check-5`, since every sub-check reads item fields; `affects.*` edits additionally affect Check 6 — suggest `validate@{unit}:check-5` plus `validate@{unit}:check-6`; edits to spec body prose or the evidence record affect 5a/5b — suggest `validate@{unit}:check-5`. Example suggestion (`fixed_pending_recheck` — only after the fix was actually written): "Fixes applied; re-run `validate@{unit}:check-{n}` to confirm. Shall I run it?" (Gate recovery requires complete coverage and finalization.) Until a re-run is triggered, do NOT write a pass cache and do NOT claim the fix is verified — report "fixed, pending re-confirmation" (`fixed_pending_recheck`). When a re-run is triggered by the user, the final validate result is based on the re-run, not on the pre-fix snapshot. Findings from the pre-fix snapshot that are no longer reproducible on the re-run are dropped, not carried forward as still-open. A finding confirmed resolved by the re-check is reported as `verified` ("Re-check passed.") — this confirms the fix, not cache freshness (check `fresh` after finalization). When a re-run changes an earlier finding, inform the user: "Re-validated affected checks after the fix. [finding] no longer holds. Remaining findings: ..."
- **needs_decision items** (resolution_type: needs_decision) — a blocking P0/P1 item stops and waits for user input; a P2/P3 item is a non-blocking advisory. Skip to the next finding without suggesting a fix.
