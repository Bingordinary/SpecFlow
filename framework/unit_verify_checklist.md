# Verify Checklist

## Overview

`verify` is the spec-vs-code behavioral alignment check. The spec is **authority**: a divergence is always a finding and is never suppressed. Verify does not review code quality, architecture, naming, test quality, or other general engineering quality; those belong to code agents and external tools.

The reviewer checks each acceptance item (Steps 2 and 7) and one unit-level scan checks structural contract alignment and external-contract surplus (Steps 1, 5, and 7). `framework/verification_scope.md` §Coverage Model owns the key model and session split.

### Promise-model units

Every unit has `## Promises`. An invalid promise model — a unit without `## Promises` included — is rejected before any run. Item sessions verify the item's behavior and evidence; they do not re-verify provider code.

Item sessions read the item's declared `source` blocks first: they are the narrative behavior the item proves. Source completeness is a validate Check 5a judgment, not a verify judgment obligation.

### Run Orientation and Session Plumbing

The gate runs in two session kinds: **item sessions** (`item:<unit>:<item>`) execute **Step 2** for their assigned acceptance items and **Step 7** for the mismatches they raise; **one unit-level scan session per run** (`unit:<unit>`) executes **Step 1 (structural contract alignment)** and **Step 5 (external-contract surplus)** over the whole unit and **Step 7** for its own mismatches. The unit-wide work is not repeated per item: one scan covers the unit, and the item sessions judge their own items.

`gate-plan` runs the promise shape, schema, coverage, dependency, and graph checks before any run state is written. A passing verify finalize records `promise_state_<layer>.yaml`, which `fresh` uses for the `done:` column and the global `DONE` count (see `framework/core/promise_model.md`).

The trigger route in `framework/concepts.md` loads this file at verify time, not proactively. The judge of every key is an independent repository-content read-only subagent; the tooling derives the run's reviewer units from the uncovered coverage set — one per report kind — and the main agent joins the units of one kind into a session, splitting a session's key set only when a session declares it exceeds its capacity, generating each session's mission with `gate-mission`; the reviewer submits each report with `gate-submit` (see `framework/verification_scope.md` §Coverage model → §Session capacity).

## Alignment and boundary ownership

**Boundary ownership** — which part of verify owns which judgment:

| Judgment | Owner | Rule |
|---|---|---|
| Promise contract and acceptance-item behavior vs code | `alignment` | Compare declared behavior with implementation. Tests are evidence of behavior, never a quality grade. |
| Step 1 structural contract alignment and Step 5 external-contract surplus over the whole unit | `alignment` — **unit-level scan session** | One scan per run covers the unit and pins its conclusions as the single `unit:<unit>` judgment; item sessions do not re-derive them. Its checklist work is recorded as a row catalog, so a delta re-judges only the rows that read the changed content, plus the catalog rows it never judged, and reopens the surplus rows when the declaration-row set changes (`framework/validation_cache.md` §Unit-scan row bookkeeping); a failed conclusion re-runs the whole scan, because only a passing baseline is row-scoped. The scan reports one line per declaration class and one `row` line per catalog row. |
| Step 2 acceptance alignment | `alignment` — **item session** | Judged per assigned acceptance item. If an acceptance item declares deletion of old code or absence of references, that condition is verified as an ordinary acceptance condition here; no separate retirement step exists. |
| Step 7 divergence analysis | `alignment` — **the session that raises the MISMATCH** (item or unit-level scan) | The reviewer completes the analysis in the same session; see §Step 7 |

### Coverage Keys and Session Partitioning

Coverage keys are `item:<unit>:<item>` (one per acceptance item) plus one `unit:<unit>` per run (the unit-level scan). A session never mixes report kinds; no code-quality review or coverage key exists in verify.

## Retained verification standard

The remainder of this file defines the retained steps (Steps 1, 2, 5, and 7) and the analysis collection. The spec is authority; a divergence is never suppressed.

The steps are split by session: **Step 1**, **Step 5**, and their **Step 7** analyses run in the unit-level scan session (`unit:<unit>`); **Step 2** and its **Step 7** analyses run in the item sessions (`item:<unit>:<item>`). Each step below states its session.

## Target-layer applicability

Use the planned `Target layer` (`candidate` or `stable`) shown in the gate mission when applying this checklist. The Read Procedure resolves the main spec and the evidence record from that layer, and every step reads that layer's content. A stable-only target is a drift confirmation: run Steps 1, 2, and 5 against the stable content, do not enter divergence resolution (Step 7), and do not propose spec or code repairs — report a retained P0/P1 MISMATCH as drift and recommend forking the unit; a P2/P3 mismatch is a non-blocking advisory on a passing confirmation and requires no fork (see §Stable-only mode).

## Prerequisite — Read all unit files

The unit's complete spec is the union of the main spec and its evidence record. All verify steps that follow operate on this union. The `## Promises` block is the formal contract; evidence-record content is observed behavior that supports acceptance items — not a second contract. Evidence claims are verified as they support a promise, and normative contract content that appears only in the evidence record is a validate finding (Check 5a), not a verify contract.

### Read Procedure

Before executing any verify step, the agent must read the complete unit spec. `{layer}` is the resolved target layer (`candidate` or `stable`) per §Target-layer applicability:

1. Read the main spec: `docs/specs/units/{layer}/unit_{unit}.md`
2. Read the evidence record when present: `docs/specs/units/{layer}/evidence/unit_{unit}.md`
3. Read its frontmatter and confirm ownership by the record's `unit` field.
4. Read the content of the record.

## Mode Selection

| Trigger | Mode | What to execute |
|---------|------|-----------------|
| `verify@{unit}` | full | Verify the spec against the declared code surface: item sessions run Step 2 per acceptance item with Step 7 for mismatches; one unit-level scan session runs Steps 1 and 5 over the whole unit with Step 7 for its own mismatches. |
| `verify@{unit}:{keyword}` | targeted | Match keyword to spec content by title, feature name, API path, or structure → verify that content. Use the focused unit workflow. |

**Keyword domain:** verify keywords resolve to spec content — section titles, feature names, API paths, acceptance item ids, evidence sections. A keyword matching no spec content is a no-match — ask the user for clarification.

**Output** — Follow `framework/verification_scope.md` §Targeted Runs. Save accepted unit results at a checkpoint or finalize when complete.

**Cache:** see `framework/validation_cache.md` for format.

## Core Principle

Verify is a **static structural alignment check** — it compares what the spec describes against what the code implements, using static file inspection (reading file content, searching text by pattern, locating files by name pattern) and read-only repository history queries. It cannot run code, call APIs, or capture runtime output. The "evidence" in verify is **code references**: file paths, line numbers, and code snippets proving structural existence and consistency.

**Adversarial stance:** verification starts from the assumption that the spec is NOT aligned with the code. Every ALIGNED claim must cite a deterministic check (grep, file existence, line count) — "I read the code and it looks correct" is not sufficient evidence for ALIGNED. Claims without deterministic evidence must be reported as CANNOT_DETERMINE.

**Verdict folding:** an item's verdict is decided claim by claim:

| Evidence state | Verdict |
|---|---|
| Every normative claim has deterministic evidence, no counterexample | ALIGNED |
| At least one claim has a confirmed counterexample | MISMATCH (affected claims listed) |
| No counterexample, but ≥1 claim cannot be proven statically | CANNOT_DETERMINE (gap listed) |
| Test absence (coverage completeness) | No verdict change — recorded as an annotation |

Fold order: MISMATCH > CANNOT_DETERMINE > ALIGNED. A claim supported only by the existence of a test is not deterministic evidence — tests are annotations, not proof of implementation behavior.

After completing all analysis steps, the agent must report coverage confidence (see §Output Format Coverage).

## Target Selection

- If a candidate spec exists → verify code against **candidate** (the current working proposal). Mismatches trigger first-principles divergence analysis (Step 7).
- If no candidate exists but a stable spec does → verify code against **stable** (check if current implementation still conforms to recorded truth). Do not enter divergence resolution — report a retained P0/P1 MISMATCH as drift and recommend forking the unit (`specflowctl fork --unit <name>`); a P2/P3 mismatch is a non-blocking advisory on a passing confirmation and requires no fork.

## Execution Rules

- The `[P0|P1|P2|P3]` on MISMATCH lines is the severity assigned by the session that raises the finding and carried in the MISMATCH block's own `Severity:` line. Deterministic Step 1 table rows keep their contract-decided grade; the final synthesis may raise a retained finding's canonical severity conservatively, and may lower a retained finding's grade only through the §9.4 evidence-backed regrade of `framework/severity_policy.md` §9.
- Each verifiable claim in the spec reports **ALIGNED** / **MISMATCH** / **CANNOT_DETERMINE** with code references.
- Evidence is always code-level (file:line, struct/function signatures, grep results) — never runtime output.
- A symbol name, comment, test function name, or interface existence alone is not evidence of behavior — read the code that implements the behavior (e.g. an enum value is confirmed by its definition and JSON tag, not by its identifier).
- For CANNOT_DETERMINE claims (e.g., pass_condition requires runtime verification): record the gap and continue.

### Subagent Launch and Permissions

- **Subagent permissions:** may inspect file content, search text by pattern, locate files by name pattern, query read-only repository history (e.g., `git log` for file timestamps), and run the read-only framework inspection subcommands its checks instruct it to run (`specflowctl deps`, `specflowctl surfaces`, `specflowctl validate candidate`, `specflowctl lint`). It may write its own report at the mission's `Report path` and run the one `gate-submit` command the mission prints; it must NOT modify repository files, run other state-changing commands, or delegate to other agents. The main agent launches one repository-content read-only sub-agent per session (each session covers a computed, report-kind-pure batch of coverage keys) — each sub-agent follows the same permissions (read-only on repository content, no delegation chain) and submits its own report.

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
- `Evidence recording:` — reports carry no dependency declarations. `gate-finalize` records the run's whole input surface: one cache entry per input-surface file with its whole-file `hash` and ordered chunk sequence, plus a per-check marker (`check` + lens, and the failure status on failure records) for every executed judgment. Spec objects resolved by name are recorded as logical references so a layer move does not stale the cache (see `framework/validation_cache.md` §Format → Entries). Partial runs record the re-run keys' markers alongside the carried keys' snapshotted markers; focused checkpoints persist only reviewer results.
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

### Body format (verify)

#### Body Skeletons

**item session** body (`item:<unit>:<item>`, Step 2, with Step 7 for the session's mismatches):

```
Items:
  - {item.id}: ALIGNED | MISMATCH (type) [P0|P1|P2|P3] | CANNOT_DETERMINE — code references
Scope: PASS | FAIL — findings
Coverage:
  - items_with_deterministic_evidence: N/M
  - items_reading_only: N
First-principles divergence analysis: (only if any MISMATCH)
  - {item.id}: {suggested direction} [P0|P1|P2|P3] — {rationale}
    User verdict: ...
    Next step: ...
```

**unit-level scan** body (`unit:<unit>`, Steps 1 and 5, with Step 7 for the scan's mismatches). The verdict line is the scan's overall conclusion; the declaration lines and the checklist `row` lines are mandatory and are mechanically validated, so a class or a catalog row the scan never examined is a rejected report rather than a silent gap. Each retained mismatch carries its own finding block in the same session, in report order — one block per Step 1 declaration-class or Step 5 surplus mismatch, so the scan is not limited to a single finding — with a MISMATCH type restricted to `structural | surplus` (an item session reports an `acceptance` mismatch; surplus stays with this scan):

```
unit:{unit}: ALIGNED | MISMATCH (structural|surplus) | CANNOT_DETERMINE — reason
  # on a MISMATCH, indented directly under the verdict line: one finding block per
  # retained mismatch (Problem: ... Confidence:), in report order
declarations.api_endpoints: checked=<n> — result
declarations.function_signatures: checked=<n> — result
declarations.data_structures: checked=<n> — result
declarations.enums_constants: checked=<n> — result
declarations.error_types: checked=<n> — result
declarations.error_messages: checked=<n> — result
declarations.state_machines: checked=<n> — result
declarations.configuration_keys: checked=<n> — result
surplus: found=<n> — result
non_runnable: count=<n> — result
# checklist rows: exactly one `row` line per assigned catalog row (the mission
# lists them) — one declaration row for the unit's rules (`decl:rules` when
# rules are present), one declaration row per promise entry and per
# evidence-record section, one surplus row per declared code file, one
# non-runnable row per `runnable: no` item, and one coverage row for the Step 5
# Part 2 runnable-set assessment
row decl:rules: match | undetermined | mismatch — files: <comma-separated code files>
row decl:promise:<promise-id>: match | undetermined | mismatch — files: <comma-separated code files>
row decl:evidence:<item-id>: match | undetermined | mismatch — files: <comma-separated code files>
row surplus:<file>: clean | surplus — result
row non_runnable:<item-id>: ok | defect — result
row coverage:<item-set-id>: ok | defect — result
```

`checked=<n>` is how many declarations of that class were located and compared, so `checked=0` states a class that carries nothing (or that the session did not examine — say which, with the reason). `surplus: found=<n>` is the number of surplus candidates that survived Step 5's external-contract filter (Part A). `non_runnable: count=<n>` is the number of acceptance items marked `runnable: no`, and its result states whether each carries a substantive `not_runnable_reason` with external evidence and whether the remaining runnable set gives meaningful coverage (Step 5 Part 2); the line is mandatory, so neither the declaration scan nor either half of Step 5 can be silently skipped. The `row` lines are the scan's delta unit (`framework/validation_cache.md` §Unit-scan row bookkeeping): a declaration row cites the code files its declarations were verified in, a surplus row judges one declared code file's undeclared-behavior question, a non-runnable row assesses one `runnable: no` item, and the coverage row assesses the Step 5 Part 2 runnable-set coverage over the complete acceptance-item set. The mission carries the assigned catalog rows: a full report reports the complete catalog, a row-scoped report reports only its assigned subset, and submission rejects a report whose row set differs. An explicit `--rerun unit:<unit>` re-judges the whole catalog. The aggregate verdict must agree with the rows. On a MISMATCH, follow the verdict line with one finding block (`Problem:` onward, the format in §Step 7 and §Output Format) per retained mismatch, in report order — a scan that retains several step-classes' or surplus mismatches writes several blocks.

A **row-scoped re-run** (a delta/repair run whose re-run rows are a proper subset of the catalog) reports exactly its assigned `row` lines and nothing else: no aggregate summary lines and no overall verdict line. A mismatched or surplus row in a row-scoped report carries its own finding block under the `row` line; the aggregate verdict is recomposed from the re-run and carried rows.

For an item session, an optional `Code basis: {path}#{symbol}[,{path}#{symbol}...]` line narrows the record's code pins to the named declaration regions and their transitive same-package declaration closure. The tool resolves each Go anchor to its top-level declaration and transitively pins the same-package declarations it references — called functions and methods, referenced types, package variables and constants, and the methods declared on a referenced type — so a changed helper is part of the item's dependency even when it is not named in the report. When the line is absent, malformed, names a non-Go or unparseable file, or names a symbol the tool cannot resolve, the item keeps its whole declared code surface as its code pin, so a report can never silently under-pin.

A final synthesis may record the exact local keys each relationship conclusion compared with `Cross item keys: {relationship} = {key}[,{key}...]`; a later verify delta re-checks that relationship only when one of those recorded keys re-runs (or the relationship failed or the synthesis standard moved). A synthesis that omits the line falls back to the relationship's coarse consumed-key class.

---

## Step 1 — Structural alignment

The `decl:rules` declaration row owns implementation compliance. Read the entire stable global and referenced bound rules on a full run. Assess every assigned clause against this unit’s implementation. A partial mission lists only the clauses to judge. Append exactly one line per assigned key after the ordinary report, for example `Clause: g_rule_data/deletion NA No deletion path in the declared implementation`. Use `PASS` for an applicable obligation met, `NA` for an excluded case, and `FAIL` for a violation with a blocking finding. Cite concrete evidence for every outcome, including absence. Never infer NA from a missing input. Request the missing evidence. Never copy another gate’s conclusion. Report the row using the ordinary declaration verdict and file evidence. A clause violation requires a mismatch.

**Session:** the unit-level scan session (`unit:<unit>`), together with Step 5. Item sessions do not re-derive it.

**Purpose:** Cross-reference every static structure declared in the spec body and the evidence record against the actual implementation code. This catches missing interfaces, wrong signatures, and inconsistent data definitions that acceptance items alone might miss.

**Why this exists:** Acceptance items describe "what to verify" but the spec's contract carriers (the promises' structured content) and evidence-record truth declare the structures the unit is built from. If a protocol definition or data structure declared there differs from what's implemented, verify must catch it — even if the acceptance items pass.

**Execution steps:**

1. Read the full spec body AND the evidence record (the design narrative, the `## Promises` contract block, and evidence-record examples/supporting detail)
2. Extract all statically verifiable structural declarations from both main spec and evidence-record content:

| Declaration type | What to extract | How to verify in code | Semantic role | Match semantics | Severity if missing |
|---|---|---|---|---|---|
| API endpoints / handlers | path, method, request/response types | Search for route registration, check handler function signature | Contractual | Exact match | P0 |
| Function signatures | name, parameters, return types | Search for function definition, verify signature | Contractual | Exact match | P0 |
| Data structures | struct/type definitions, field names, types, tags | Search for type definition, check spec-declared fields exist in code | Descriptive | Subset match (spec ⊆ code) | P1 |
| Enums / constants | allowed values, string representations | Search for const/enum block, verify values exist | Contractual | Exact match | P0 |
| Error type names | error type identifiers, sentinel variables | Search for error definition, check usage in error paths | Contractual | Exact match | P0 |
| Error messages | user-facing message strings | Search for message constants/format strings | Descriptive | Subset match (spec ⊆ code) | P2 |
| State machines | state values, transition triggers | Search for state type, switch/case blocks | Contractual | Exact match | P0 |
| Configuration keys | key names, default values | Search for config struct or usage | Descriptive | Subset match (spec ⊆ code) | P2 |

The **Semantic role** column categorizes each declaration by its purpose in the spec:

- **Contractual**: The declaration describes behavioral constraints the system must obey. Code must match exactly; any deviation affects functional correctness.
- **Descriptive**: The declaration describes the minimum contract of the implementation. Code may provide more information without violating the contract.
- **Annotative**: The declaration is auxiliary documentation (e.g., scope, rationale); inaccuracy does not affect functional correctness.

The **Match semantics** column defines the comparison protocol between spec and code:

- **Exact match**: Everything the spec declares must exist in code in exactly identical form. Any deviation (missing field, different signature) → MISMATCH, using the severity from the row.
- **Subset match (spec ⊆ code)**: The spec describes the minimum contract for the declaration. Code must contain all spec-declared fields/values; extra code fields/values do not constitute a MISMATCH — record as a note. Match rule: spec ⊆ code.

**Decision-record anchors.** The Design Narrative is a decision record (`framework/spec_writing_guide.md` §9): its blocks are matched on the behavior and decisions they state, never on identifier spelling. An internal identifier rename with unchanged behavior and decisions is not a MISMATCH — the narrative does not pin internal identifiers. If a narrative passage does transcribe an identifier or an internal structure, that transcription is design-time authoring guidance under §15.2, not an alignment target and not a validate gate finding: judge the behavior and decisions the passage states. Structurally verifiable declarations are extracted from the contract carriers (the promises' structured content) and evidence-record truth per the table above.

3. For each declaration found in the spec, locate the corresponding implementation. Use the **Match semantics** from the extraction table above to determine the correct outcome:

```
IF declaration exists in spec AND matching implementation found:
  - Read the declaration's row in the extraction table:

    Exact match → Verify all spec-declared fields/signatures/values exist in code
                  AND are identical.
                  All match → ALIGNED.
                  Any mismatch → MISMATCH (severity from table row).

    Subset match → Verify all spec-declared fields/values exist in code.
                   All exist → ALIGNED.
                     (extra code fields do not constitute a MISMATCH —
                      record as a note)
                   Spec-declared fields missing from code → MISMATCH
                     (severity from table row).

IF declaration exists in spec BUT no matching implementation found:
  → MISMATCH (severity from table row)
    — spec describes something code doesn't have.

IF a complete declaration exists in code BUT has no correspondence
   in any spec declaration:
  → Do NOT report here. Defer to Step 5 (surplus detection).
  → Exception: Subset match declarations whose spec-declared fields are all
    present in code are ALIGNED (extra code fields are not surplus).
```

4. **Reverse direction:** code→spec surplus discovery is owned by Step 5 Part A (the external-contract surplus scan). Do not run a second reverse scan here — Step 5 Part A reads the complete associated files, attributes externally observable contract behavior to this unit's responsibility (the attribution rules there cover shared files), and defers candidates to Step 7. The subset-match exception from step 3 stands on its own: subset-match declarations whose spec-declared fields are all present in code are ALIGNED (extra code fields are not surplus).

**PASS (ALIGNED):** All spec body declarations have structurally consistent implementations

**FAIL (MISMATCH):** Structural differences found between spec and code — defer classification to Step 7

**Check method:** Spec body × implementation code — structural cross-reference in the spec→code direction (the code→spec direction is Step 5 Part A)

---

## Step 2 — Acceptance alignment

**Session:** item sessions (`item:<unit>:<item>`).

**Purpose:** For each acceptance item, verify that the code structurally satisfies the pass_condition using static analysis. This is not about running tests — it is about confirming the code contains the structures, functions, and patterns needed to satisfy the condition. The `## Promises` block is the complete formal contract surface; Step 1 verifies its declarations against code. Evidence-record content is support truth for a promise, not a second contract: an explicit contradiction between an evidence-record declaration and a promise or acceptance item is a validate Check 5a/5b finding.

**Why this is achievable:** A pass_condition like "Returns HTTP 201 with id and created_at" can be verified by checking the handler code returns 201 status and includes those fields in the response struct. The subagent cannot verify the code *works correctly*, but it can verify the code *is structured correctly*.

**Execution steps:**

For each acceptance item in the target spec (evidence-record content is read as the item's context, not as an independent scan object — an explicit contradiction between an evidence-record declaration and a promise or item is a validate Check 5a/5b finding, and the promise block is the formal contract surface, so evidence claims are verified through the promise and the items that prove it):

1. Read `implementation_surface`, `verification_surface`, and `affects.files` to locate the implementation
2. Parse the `pass_condition` and extract specific verifiable assertions:

| pass_condition type | What to check in code | Verifiable? |
|---|---|---|
| "Returns HTTP {status}" | Handler returns that status code | Yes — search for status code in handler |
| "Returns {field} in response" | Response struct has that field | Yes — check response type definition |
| "Calls {function} when {condition}" | Function call exists in correct branch | Yes — read conditional block |
| "Returns error when {condition}" | Error return in conditional path | Yes — read error handling path |
| "Rate limit is {n} req/min" | Rate limiter configured with that value | Yes — read rate limiter config |
| "{algorithm} produces correct result" | Function exists with algorithm | Partial — structure exists, correctness not verifiable |
| "System handles {n} concurrent users" | N/A without load testing | No — CANNOT_DETERMINE |

3. For each verifiable assertion, locate the corresponding code and compare:
   - Does the handler exist at the expected path?
   - Does it have the right status code?
   - Does the response type include the expected fields?
   - Are the error types defined and used in error paths?

4. For each verifiable assertion, report the grep command or file
   check used as evidence. Every ALIGNED claim must include a specific
   deterministic check:

   ALIGNED (with deterministic evidence):
     grep -n "return 201" user.go
     → line 42: w.WriteHeader(http.StatusCreated)
     → handler returns 201 (confirmed by grep command)

   Insufficient — no grep command cited, reading only:
     MUST be reported as CANNOT_DETERMINE

5. If an assertion cannot be verified with a deterministic command
   (e.g., "error message is user-friendly"), report as CANNOT_DETERMINE.

   {item.id}: CANNOT_DETERMINE
     - pass_condition: "error message is user-friendly"
     - Reason: requires human judgment, no deterministic grep available

**PASS (ALIGNED):** All items have structurally consistent implementations

**FAIL (MISMATCH):** One or more items have structural inconsistencies — defer classification to Step 7

**CANNOT_DETERMINE:** Items that require runtime verification — note them for human review

**Check method:** Acceptance item pass_condition × implementation code — assertion-level structural cross-reference

**Test design sub-check (for verification_type: testable items only):**

Ownership note: verify records whether tests exist for an item (coverage completeness, as annotation evidence) and verifies the evidence-carry check for cited `affects.evidence_files`. Tests are behavioral evidence only; their quality is not graded by SpecFlow.

This sub-check identifies significantly implied but missing test scenarios; the alignment reviewer reports them per acceptance item.

**Language-agnostic approach:** The agent reads test files and self-identifies the testing framework (mock libraries, assertion libraries, test runner conventions) rather than relying on a hardcoded language list. When a test framework or assertion style is unfamiliar, the agent reports CANNOT_DETERMINE rather than guessing.

### Per-Item Report Format and Test Discovery

Per-item report format:

```
{item.id}: ALIGNED
  - evidence: grep -n "201" src/api/user.go → line 42
  - deterministic: true

{item.id}: MISMATCH
  - Spec pass_condition: "returns 201"
  - Implementation: handler at src/api/user.go:42 returns 200

{item.id}: CANNOT_DETERMINE
  - pass_condition: "handles 1000 concurrent requests"
  - Reason: requires load testing, not statically verifiable
```

For a coverage run, the coordinator locates relevant test and code-context file paths before `gate-plan`, without assessing their behavior, and lists every discovered file in the input manifest (`--inputs-file`). Include files already in the declared implementation surface so the delta plan (including a derived repair) can detect evidence missing from the baseline. This discovery covers every acceptance item in full, delta, and repair modes. The independent alignment reviewer reads and declares the relevant tests from its session `read_refs`; a required test or context file missing from those refs is an incomplete session, not evidence that no test exists. The coordinator recovers it by extending the open run with `specflowctl gate-extend` — accepted keys keep their verdicts — not by replanning.

---

### Part A — Coverage completeness

Identify significantly implied but missing test scenarios:

1. **Happy path:** Does a test exist that exercises the primary success scenario? If the pass_condition describes a success outcome and no test covers it → CONCERN (possible untested core behavior)
2. **Input variants, business rules, dependency failure:** Does the description or pass_condition strongly imply a scenario (e.g. "register" implies "email already exists", "create order" implies "invalid product ID") that has no corresponding test? If a reasonable developer would expect a test for that scenario and none exists → CONCERN

Reference: `framework/test_decomposition_standard.md` provides decomposition methodology for deeper scenario discovery but is not required reading for this sub-check.

Part A is **not** an exhaustive coverage audit. It flags obvious omissions. A single acceptance item may produce zero, one, or several test scenarios depending on its content. If the implementation is in a language or framework where tests are not written in the expected location, report CANNOT_DETERMINE.

---

### Reporting

The coverage-completeness concern is recorded under the item in the verify output as an annotation. It does not change the item-level verdict (ALIGNED / MISMATCH / CANNOT_DETERMINE).

**Edge case:** If acceptance item has no tests at all, the sub-check flags the missing scenarios.

**Evidence-carry check (items citing `affects.evidence_files`):**

An item may cite read-only evidence in `affects.evidence_files`: a file owned solely by another unit — typically tests or code — or a spec document referenced by path (`framework/spec_writing_guide.md` §12). For each cited code or test file, the item judgment verifies that the file actually carries the behavior or assertion the item claims: locate the referenced behavior in the cited file and confirm it matches the item's `description` or `pass_condition` at the claimed location. A citation that does not resolve to the claimed behavior is a MISMATCH of this item (root cause and direction per Step 7). The cited file's own quality is never judged here — it is another unit's code surface, reviewed by its owner's gates — and an evidence file never enters this unit's coverage keys. A cited spec document is read as the referenced document's own content. The unit's own test files are not evidence: they belong on this unit's code surface (`affects.files` or a directory `implementation_surface`).

#### Annotation Output Format

```
{item.id}: ALIGNED
  - evidence: grep -n "201" src/api/user.go → line 42
  - deterministic: true
  Part A: No concerns
```

---

## Step 5 — Implementation integrity & surplus detection

**Session:** the unit-level scan session (`unit:<unit>`), together with Step 1.

**Purpose:** Discover externally visible contract behavior implemented by this unit that is not declared in its spec (contract surplus) and assess non-runnable items. Internal implementation detail, code structure, naming, duplication, dead code, and TODO markers are not findings. Do not classify surplus findings yet — defer to Step 7.

**Execution steps:**

### Part A — External-contract surplus analysis

This analysis operates on the **externally observable contract behavior** the code implements: callable surfaces, inputs and results, error behavior, state transitions, events, configuration keys, and standing invariants that a declared consumer can observe or rely on. It does not judge internal structure, naming, abstraction quality, duplication, dead code, test quality, or TODO markers.

#### 1. Discover the externally visible contract surface

Read the complete declared code surface and identify behavior the unit exposes or constrains:

```
a. Read the implementation_surface and affects.files paths in full.
b. Identify the externally visible contract surface:
   - public entry points and callable surfaces (exported APIs, routes, handlers,
     events, CLI commands, configuration keys)
   - inputs, outputs, exchanged data formats, and error behavior at those boundaries
   - state transitions, lifecycle behavior, limits, ordering, and invariants that
     a declared consumer can observe or rely on
   - cross-cutting externally visible behavior such as retry, rate limiting,
     caching semantics, scheduling, or feature flags
c. Trace public boundary behavior to implementation, callers, and data flow;
   names and file organization alone do not prove responsibility ownership.
```

#### 2. Match against the spec contract surface (main spec + evidence record)

```
For each externally visible behavior discovered in step 1:
- Establish whether it belongs to this unit's responsibility.
- Record evidence and exclude independent responsibilities outside that scope.
  Another unit sharing the file is not, by itself, proof of exclusion.
- If evidence is missing, return the missing read ref line to the coordinator; the coordinator extends the open run with `specflowctl gate-extend` before the surplus judgment.

For each remaining in-scope behavior:
- Does a promise contract, the Design Narrative, an acceptance item's description
  or pass_condition, or the evidence record describe it?
- Is it already covered by a declared behavioral requirement or an explicit
  boundary/non-goal?

If the behavior has no correspondence in the main spec or the evidence record → record as a surplus candidate.
```

#### 3. Filter: externally visible contract behavior or internal implementation detail?

```
For each surplus candidate, determine:

Externally visible contract behavior (must report):
- A declared consumer can observe it, call it, rely on it, or be bounded by it
- It crosses a public API, protocol, event, configuration, or persistence boundary
- It adds or changes externally meaningful behavior not described in the spec

Internal implementation detail (ignore):
- Merely a utility/helper function or internal structure
- No externally observable behavior
- Naming, organization, duplication, algorithmic choice, dead code, or test style
- **Behavior is already covered by a declared promise or acceptance condition**
  (for example an internal sender realizing a state machine the spec describes)
```

#### 4. Report

```
Zero surplus → "Unit external contract behavior fully covered by spec — no surplus within its responsibility"

Surplus found → report each as MISMATCH (type: surplus) with:
- Behavior description (what externally visible behavior exists)
- Code location (file and line)
- Evidence (why a declared consumer can observe or rely on it)

Do not classify the resolution direction — defer to Step 7.
```

2. **Non-runnable assessment:**
```
- Count acceptance items with runnable: no
- If all items are runnable: no → report: "All acceptance items marked runnable: no — verify cannot confirm alignment"
- If some items are runnable: no:
    - List them
    - For each item, verify not_runnable_reason is present
    - If missing → flag as concern: "Item {id} has runnable: no but no not_runnable_reason"
    - If reason is present, does it reference external evidence?
      (e.g. issue/PR link, dependent system documentation, pending integration entry point)
    - If not → flag as concern: "Item {id} reason is self-attested — no external evidence"
    - Does the remaining runnable set provide meaningful coverage?
    - If not → flag as concern
```

The assessment's result is reported on the session's mandatory `non_runnable: count=<n> — result` line (§Body Skeletons — unit-level scan body): the count is the runnable: no items, and the result condenses the reasoning concerns above (missing or self-attested `not_runnable_reason`, insufficient runnable coverage). The line is required even when `count=0`, so Step 5 Part 2 always has a visible session result.

**PASS:** No surplus contract behavior found; non-runnable items have documented reasons

**FAIL (MISMATCH):** Surplus contract behavior found — defer classification to Step 7

**Concern:** All or most items are non-runnable; runnable coverage is insufficient

**Concern (reasoning):** One or more non-runnable items are missing not_runnable_reason or lack external evidence

**Check method:** Externally observable implementation contract behavior × spec body — reverse cross-reference (code-to-spec contract direction)

---

## Step 7 — First-principles divergence analysis

**Session:** the session that raises the MISMATCH — an item session for its Step 2 mismatches, and the unit-level scan session for its Steps 1 and 5 mismatches. The reviewer completes Step 7 in the same session.

**Purpose:** When Steps 1, 2, or 5 detect mismatches, determine the root cause and correct direction using first-principles reasoning — not presence-based heuristics. The independent reviewer completes this analysis before submitting its alignment report.

### How it works

For each MISMATCH detected in Steps 1, 2, and 5, the assigned **repository-content read-only reviewer** completes Step 7 in the same session. Analyze each mismatch independently, including when several items share a batch. The initial report includes the verdict, root cause, suggested direction, severity, confidence, evidence and affected keys; acceptance completes both alignment and divergence analysis.

#### Full and Delta Coverage Sets

> **Full mode note:** In full mode the coverage set contains `item:<unit>:<item>` and `unit:<unit>` (the unit-level scan). The tooling computes the run's reviewer units for the uncovered tasks — one per report kind — and the coordinator joins the units of one kind into a session before missioning them; a session's key set is split only when a session declares it exceeds that session's capacity (see `framework/verification_scope.md` §Coverage model → §Session capacity). A session that covers item(s) reports the alignment verdicts; each `MISMATCH` also names its affected keys and includes the completed Step 7 analysis.

> **Delta mode note:** A delta/repair run fixes the re-run coverage set (the stale keys plus the current keys the baseline never declared). Carried items bring their prior structured judgment into the run. The final synthesis consumes the new resolved judgments and the carried judgments together.

### Item reviewer protocol

For surplus mismatches, the first-principles analysis additionally evaluates:
- Is this externally visible contract behavior that belongs in the spec? → **spec_gap**
- Does this conflict with the spec's declared boundaries or explicit non-goals? → **needs_design**
- Does this duplicate or replace something the spec already describes differently? → **code_gap**

**Context scope — the sub-agent MUST read:**

| Context | What to read |
|---------|-------------|
| Spec context | The section/group containing the item, sibling items, shared definitions (error codes, types, enums, data models), rationale in section headers, and relevant evidence sections |
| Code context | The implementation function body where the mismatch occurs, surrounding logic, related helpers, and callers |
| Tests | If test files exist for the relevant code module, read their assertions for the mismatched behavior |
| Evidence context | If the mismatch involves an evidence claim, read the full evidence record to understand the claim's context and relationship to the main spec |

**Analysis instruction (first-principles framework):**

The sub-agent follows this reasoning chain. Each step must be answered explicitly before moving to the next:

```
1. What is the system supposed to do at this point?
   - Read spec context (section, sibling items, shared definitions, rationale)
   - Extract the design intent — what problem is this declaration trying to solve?

2. What does the code actually do?
   - Read code context (function body, surrounding logic, callers, related helpers)
   - Extract the code's intent — why does it behave this way?

3. Compare intents:
   - Do spec and code agree on the goal but differ on implementation?
   - Do they disagree on the goal itself?
   - Is one side clearly wrong (typo, dead code, outdated reference)?
   - Does one side handle edge cases the other misses?
   - File association check: does the declared implementation carry this item's behavior? Shared files are permitted; behavior still has one authoritative source in the spec.

4. Root cause analysis (choose the best fit):
   - incomplete — spec intent is clear, code hasn't caught up
   - stale — code has evolved, spec wasn't updated
   - divergence — both sides made different valid trade-offs
   - accident — bug, typo, copy-paste error
   - blocked — the mismatch depends on something outside this unit

5. Recommend direction:
   - spec_gap: code's behavior is correct, spec needs updating
   - code_gap: spec's intent is correct, code needs updating
   - needs_design: neither side is clearly right — the design itself needs rethinking
   - blocked: the mismatch depends on an external input or unresolved decision

6. Confidence:
   - high: clear evidence supports one direction
   - medium: evidence leans one way but not definitive
   - low: conflicting signals, cannot determine with confidence
```

```
Severity: {P0 | P1 | P2 | P3}
  - Derive from the declaration's table row in Step 1 (severity if missing).
  - For surplus findings: determine by the externally visible behavior's role —
    public contract behavior = P0/P1, minor externally visible behavior = P2/P3.
  - For acceptance findings (Step 2): map the pass_condition's semantic role
    to the Step 1 severity table — contractual assertions (status codes,
    response fields, error codes) take the table row's severity for the
    declaration type they express; descriptive assertions default to P2.
```

#### Mission Submission and Report Contract

Before reviewing uncovered keys in verify, the main agent generates `specflowctl gate-mission --run {run_id} --keys {keys} --format prompt` and sends its output verbatim to the assigned independent repository-content read-only reviewer. The mission supplies the session's steps (Step 2 plus Step 7 for an item session; Steps 1 and 5 plus Step 7 for the unit-level scan), exact session input paths, the report contract and submission command. The reviewer performs alignment and any required divergence analysis before one `gate-submit`. Accepted keys are terminal: do not generate a second analysis mission for them. The final synthesis consumes their accepted reports; the coordinator does not assemble another analysis prompt or copy a mismatch table.

The item reviewer locates and analyzes the mismatch while executing Step 2 and completes Step 7 in the same session. It reads the mismatch point's enclosing function or structure, direct callers and callees, relevant tests, the item's spec section, sibling items, and shared definitions (error codes, types, enums, data models, rationale) within its session read refs. It reads whatever context it needs from its session read refs; reports carry no declarations. If a required file is not in `read_refs`, it returns `Verification could not complete — missing read ref: <repo-relative path>` without a verdict and does not write or submit a report. The coordinator adds the path to the open run with `specflowctl gate-extend --run {run_id} --paths <path>` — every accepted session keeps its verdict, and the uncovered key re-missions with the extended read refs. The reviewer includes the root cause and repair direction in the initial item report. It may write its own report at the mission's `Report path` and run the mission's single `gate-submit` command; it must not modify repository files, run other state-changing commands, or launch sub-agents.

**Output format:**

```
Item: {id}
────────────────────────────────────
Spec intent: {what the spec is trying to achieve, with context}
Code intent: {what the code does and why}
Problem: {one-sentence mismatch statement naming the item and the concrete declaration or behavior — no anchors}
Evidence:
  - spec: {verbatim spec text} — {source: item id, section, or evidence section}
  - code: {verbatim code} — {file:line}
Impact: {what goes wrong or stays undecidable if this mismatch is not resolved}
Fix: {the concrete repair action, naming the files it touches}
# or
Decision: {the question the user must answer}
Options:
  - {candidate option}
Root cause: {incomplete | stale | divergence | accident | blocked}
Suggested direction: {spec_gap | code_gap | needs_design | blocked}
Files involved: {spec and/or code file paths the suggested fix would touch}
  - List every file the fix would modify; the main agent uses this for batch classification scope evaluation
Confidence: {high | medium | low}
Rationale: {2-3 sentence first-principles reasoning chain}
```

The `Problem:` / `Evidence:` / `Impact:` / `Fix:` (or `Decision:`) fields are the finding block: the tool renders them as the finding's detail lines in the unified report skeleton (§Output Format), followed by the `root_cause:` / `direction:` / `confidence:` extra lines. A MISMATCH verdict carries one finding block per retained mismatch, in report order: an item session may retain several independent mismatches, and the unit-level scan one per Step 1 declaration-class or Step 5 surplus mismatch. `Problem:` answers the comparison step; `Evidence:` quotes each present side verbatim, and when one side is absent — a surplus construct has no spec declaration, a missing implementation has no code — its sub-line states the absence and the searched scope; exactly one of `Fix:` and `Decision:` is required and must match the suggested direction (spec_gap / code_gap → `Fix:`; needs_design / blocked → `Decision:` with at least one `Options:` entry).

**Failure path:** an item reviewer that cannot complete Step 2 (or Step 7 for its mismatches) returns
"Verification could not complete — {reason}" to the coordinator without a verdict and without writing or submitting a report; the coordinator resolves the missing input (extend the open run with
`specflowctl gate-extend`, or re-plan when the required surface itself
changed).

**Constraints:**

- Read-only on repository content: a coverage-session reviewer may write only its own report at the mission's Report path and run the mission's single `gate-submit` command.
- Independent: each mismatch is analyzed separately, without reference to other mismatches
- If version control history is available, MAY query `git log` for the relevant files. If not available, skip timestamp evidence — confidence capped at medium.

### Batch classification (main agent)

The presentation and per-finding decision rules in this section are the standalone-run protocol. Inside an `@all` round, the round is review-only: presentation and summary follow `framework/operations/batch_gates.md` §Round Protocol; per-target findings are written to the result file and not reprinted, and no fix is applied in the round.

When MISMATCH items exist, the main agent classifies each finding into a **batch group** or an **individual group** before presenting. These group names are presentation grouping only and are not the same thing as each finding's resolution label (`actionable` / `needs_decision`): `needs_decision` items always go to the individual group, while an actionable finding may sit in either group (`Needs decision: 0` can coexist with actionable findings presented in the individual group). Classification aggregates fields the item reviewers already returned with their Step 7 analyses (root cause, suggested direction, confidence, severity, files involved) — it adds no new analysis; for batch group candidates it only runs lightweight assertion re-verification (see Assertion re-verification below).

**Activation threshold:** Batch grouping is enabled only when the total MISMATCH count ≥ 10 AND the batch group would contain ≥ 3 items. Below the threshold, present findings flat (§Summary format without grouping).

**Batch group eligibility (ALL must hold):**

A. **Direction is unambiguous:**
   - Root cause is `accident` or `incomplete` (exclude `divergence`, `blocked`, `stale`)
   - Suggested direction is a single value `code_gap` or `spec_gap` (exclude `needs_design` and any item whose direction is an "either/or" verdict)
   - Confidence is `high`
   - The correct behavior has an undisputed source: the spec states it explicitly (e.g., an error code table) or an existing correct pattern in the codebase (e.g., the same construct written correctly elsewhere). If confirming "what is correct" requires interpretation → exclude.

B. **Small change scope:**
   - Involves ≤ 3 files, all within the same change domain (all code, or all spec documents) — no cross-domain spec↔code linkage
   - Change type ∈ {fix dead branch / wrong parameter, wire an existing but unconnected call, spec wording correction, add missing test}
   - Exclude: new mechanisms, API / data-structure contract changes, items requiring core changes or exposing a core gap

C. **No user decision needed:**
   - The fix does not change currently-working behavior (it repairs a dead branch or a missing piece that never took effect)
   - No boundary verdict, no "shrink spec vs change code" either/or

Any item failing any criterion → individual group. **P0/P1 items always go to the individual group** — the batch group only contains P2/P3.

==ATOM_BEGIN:batch_findings_mechanism==
**Assertion re-verification:** After eligibility passes, the main agent re-verifies each batch group candidate's core assertion with 1-2 deterministic checks:
- Sub-agent claims "X is missing" → confirm X is really absent from the cited location (read the file, check existence, or grep as appropriate)
- Sub-agent claims "the cited source states X explicitly" → read the cited line, confirm X is really written there, without vague wording ("or", "suggested", alternatives)
- Sub-agent claims "the correct pattern exists elsewhere" → confirm that reference really exists

Re-verification failure → item moves to the individual group. This runs before execution because a post-execution check re-run cannot detect a wrong-direction fix — once the documents are made consistent, the re-run passes and the error is cemented.

**Execution boundary:** Classification is presentation only — it is not an authorization to act. On a standalone run, nothing is implemented until the user explicitly agrees to the whole batch group. The user may approve the batch, release it without changes, or move individual items out to the individual group. Before confirming, the user may ask to expand any batch item (full analysis plus on-the-spot re-check); expanded items move to the individual group and are decided individually. Inside an `@all` round, presentation and reporting follow `framework/operations/batch_gates.md`; the round is review-only and applies no fixes, and this classification does not alter that protocol.

**Batch group presentation note:** When batch grouping is active, add: "This grouping is a classification suggestion only — nothing is applied until you confirm. Each item shows its judgment basis; ask to expand any item if in doubt — expanded items move to the individual group."
==ATOM_END:batch_findings_mechanism==

### Final synthesis (only when relationships are assigned, blocking P0/P1 findings exist, or the final-synthesis standard moved)

The independent final-synthesis executor may regrade each retained finding's canonical severity per `framework/severity_policy.md` §9 before its synthesis result is accepted:
- Each finding's severity is assigned by the session that raised it; on retain or merge the final synthesis may raise it conservatively, and may lower it only through the §9.4 evidence-backed regrade
- Raising: read at least one target file beyond the surface it was graded on that its impact claim depends on (a caller in a dependency unit, the callee implementation, or the evidence section governing the affected behavior), and verify the §9.3 boundary holds against the read evidence
- Lowering (regrade): read the concrete content proving the assigned grade's impact claim does not hold; the disposition names the target grade strictly below the assigned one (never on a P0), with the evidence as its reason. A finding in a blocking family (contradiction, undefined referenced behavior, unfalsifiable assertion, open decision, broken traceability pin, implementation transcription) is never lowered — suppress it instead when it is a false positive
- Evidence rules (§9.4): both directions require positive evidence read from the target; no evidence → keep the session-assigned severity
- Deterministic severity mappings (e.g. Step 1 declaration table rows) keep their contract-decided grade
- The canonical severities drive the derived counts and blocking; they are not restated as a report section

A failed relationship finding that restates a root cause already stated by an input finding must merge the input finding into it (`merged -> {new_id}`); the group is counted once. A failed relationship always reports item `FAIL` with a new retained finding, at any severity, while the `Cross-check:` summary is `FAIL` only when that new finding is P0/P1 — a failed item carrying only P2/P3 findings keeps the summary `<passed>/N PASS`.

#### Final Synthesis Mission and Tool Contract

When the plan assigns relationships, blocking P0/P1 findings exist, or the final-synthesis standard moved, one independent repository-content read-only final session runs last (generated with `specflowctl gate-mission --run {run_id} --final --format prompt`; the reviewer writes and submits it with `specflowctl gate-submit --run {run_id} --session cross --keys cross --report PATH`; a run with no assigned relationships, no blocking P0/P1 findings, and no moved final-synthesis standard finalizes directly). The final session checks only the assigned relationships and disposes existing findings; it does not repeat local checks. Its selected names and per-relationship dependency declarations are defined in `framework/verification_scope.md` §Final synthesis. Local PASS results do not remove this work. It consumes the primary sessions' structured findings and the complete source context:

1. Collect all accepted alignment results and every carried judgment.
2. `gate-submit` verifies that the final synthesis disposes every input finding exactly once, supplies the relationship results and binds every consumed result digest. The tooling derives the effective status map from the terminal retained set — the report carries no status lines.
3. On a standalone run, the main agent classifies the retained findings per §Batch classification (skip when the activation threshold is not met); this presentation classification cannot change severity, retention, or the gate result
4. On a standalone run, present the tool-derived consolidated findings summary (§Summary format); inside an `@all` round, the round is review-only and presentation follows `framework/operations/batch_gates.md` §Round Protocol (result file only, not reprinted)
5. On a standalone run, wait for the user's decision per HARD RULE 3a:
   - **Batch group:** one decision on the whole group per §Batch classification.
   - **Individual group:** present each finding with its suggested direction and wait for the user's decision. Do not offer a structured resolution menu.

### Summary format

Present the findings using the unified report skeleton (§Output Format). The header, `Blocking promote`, key counts, resolution counts, and `Next step` follow the skeleton; the Findings section is command-specific and defined here.

```
────────────────────────────────────────────
verify@{unit} · full · candidate | stable   # targeted runs: verify@{unit} · targeted (user requested: {keyword}) · candidate | stable
Result: PASS | FAIL   # P0/P1 → FAIL; all aligned or P2/P3 only → PASS (pending items in counts)
Blocking promote: yes | no   # yes only when P0/P1 findings exist (FAIL)
Key counts: Findings: N (P0: a | P1: b | P2: c | P3: d)   # blocking mismatches = P0/P1 counts; non-blocking mismatches = P2/P3 counts
Resolution counts: Actionable: x | Needs decision: y   # partitions the same N findings by resolution label
────────────────────────────────────────────
Findings: none
# or, one entry per finding (the block is rendered from the item's accepted analysis result):
Findings:
  Batch group (N items) — direction resolved, suggested for batch handling:
    - [{severity}] {location} — {issue} (actionable, based on: spec@file:line | code@file:line)
      problem: ...
      evidence:
        - spec: ...
        - code: ...
      impact: ...
      fix: ...
      root_cause: ...
      direction: {spec_gap | code_gap} (confidence: {level})
    - ...
  Individual group (M items) — presented one at a time:
    - [{severity}] {location} — {issue} (actionable | needs_decision)
      problem: ...
      evidence:
        - spec: ...
        - code: ...
      impact: ...
      fix: ...   # actionable
      # or
      decision: ...   # needs_decision
      options:
        - ...
      root_cause: ...
      direction: {spec_gap | code_gap | needs_design | blocked} (confidence: {level})
    - ...
────────────────────────────────────────────
{body — Items / Scope / Coverage / divergence analysis}
────────────────────────────────────────────
Next step: {per direction table — spec_gap → "update the candidate spec, then re-run `verify@{unit}:{keyword}`"; code_gap → "implement the code change, then re-run `verify@{unit}:{keyword}`"; needs_design → "redesign the candidate, then re-run validate and verify"; blocked → "awaiting your decision on {item}"}
────────────────────────────────────────────
```

The resolution label maps from the suggested direction: `spec_gap` / `code_gap` → `actionable`; `needs_design` / `blocked` → `needs_decision`. Group membership and resolution label are not the same thing: `needs_decision` findings always go to the individual group, and an actionable finding can sit in either group.

When batch grouping is inactive (threshold not met), the Findings section uses the flat format with no group headings:

```
Findings:
  [{severity}] {location} — {issue} (actionable | needs_decision)
    problem: ...
    evidence:
      - spec: ...
      - code: ...
    impact: ...
    fix: ...   # or decision: ... with options: sub-lines
    root_cause: ...
    direction: {direction} (confidence: {level})
  ...
```

**Batch group presentation note:** The note text is defined in §Batch classification.

### Direction table

| Direction | Meaning | Next step | Promote gate |
|-----------|---------|-----------|:---:|
| **spec_gap** | Code's behavior is correct, spec needs updating | Update candidate spec → suggest re-running validate (affected checks) and verify (affected content); user triggers | P0/P1 → BLOCK; P2/P3 → Allow |
| **code_gap** | Spec's intent is correct, code needs updating | Implement code → suggest re-running verify (affected content); user triggers | P0/P1 → BLOCK; P2/P3 → Allow |
| **needs_design** | Neither side matches a coherent design — needs rethinking | Redesign candidate → suggest validate then verify; user triggers | P0/P1 → BLOCK; P2/P3 → Allow |
| **blocked** | Mismatch depends on external input or unresolved decision | User unblocks → suggest re-running verify; user triggers | P0/P1 → BLOCK; P2/P3 → Allow |

### Fix execution rules

On a standalone run, a **blocking P0/P1 `needs_decision` finding** has not entered the fix phase: present the decision and its options and wait for the user. An `@all` round is review-only and applies no fixes (`framework/operations/batch_gates.md` §Round Protocol); its result file carries the finding. A **P2/P3 `needs_decision` finding** is a non-blocking advisory and does not stop the gate.

The direction table determines WHO decides (the user, per HARD RULE 3a; an `@all` round is review-only and applies no fixes, `framework/operations/batch_gates.md` §Round Protocol) and WHAT the next step is, but not HOW to execute the fix. This section governs the fix execution phase — between the user's direction verdict and the re-check. Its purpose is to keep the fix faithful to design intent: the spec is a design document (the system's intended behavior), not an implementation record. These constraints take effect at fix execution time; a re-check can only verify spec-code consistency, never fidelity, so the constraints cannot be deferred to re-check.

**code_gap fixes (change code):**

- The fix baseline is the behavior the spec declares — the code must implement the spec's stated semantics, using the acceptance items / behavior declarations as the reference.
- Do not silently shrink spec semantics to simplify implementation (lowering thresholds, deleting branches, swallowing errors). If a smaller semantic seems warranted by implementation cost, that is a spec change — stop, return to the user for a new verdict (the spec_gap determination path), and do not modify the spec as a bypass.
- The fix addresses only the finding the user ruled on. Do not introduce behavior changes the spec does not declare.

**spec_gap fixes (change spec):**

- Only the candidate layer may be modified (stable cannot be modified directly — reconciliation goes through forking the unit (`specflowctl fork --unit <name>`), see Stable-only mode below).
- Before deleting, rewriting, or weakening a behavior declaration, determine what the declaration is:
  - **Design intent** (the system's intended behavior / external semantics): deletion or rewriting requires a design-intent change basis — an internal spec contradiction, a conflict with a more authoritative source (stable consensus, a bound/global rule, an external protocol), or git history proving the intent was abandoned. "The code happens to behave this way" is not, by itself, a basis.
  - **Mechanism description** (how the behavior is implemented): may evolve with the implementation — but a design intent must not be demoted to a mechanism description to bypass the constraint above.
- The spec keeps its design-document nature: behavior declarations are written as intended behavior (what the system should do), not rewritten as an implementation record (e.g. "truncated at buffer write, no longer truncated at display" style implementation accounting).

**General constraints:**

- Do not claim the fix is verified before it is applied — the existing "fixed, pending re-confirmation" (`fixed_pending_recheck`) rule below applies.
- Fidelity does not depend on re-check: a re-run verifies consistency only, so the constraints above bind at fix execution time.

### Re-check after fixes

Executing gate commands is user-triggered only (see HARD RULE 2 in `framework/concepts.md`). After a fix is applied, the agent must NOT re-run verify automatically. The agent guides the user to a targeted re-check with the concrete command and waits for the user to trigger it. The same boundary applies inside a `verify@all` / `reverify@all` round: the round is review-only and applies no fixes; any fix after the round requires a separate user instruction, and re-checking requires a new user trigger (`reverify@all` / `verify@all` according to fresh status, see `framework/operations/batch_gates.md` §Round Re-check Boundary):

- **Spec-only fixes** (spec prose, acceptance items, affects fields): map the edits to the affected content — edited body sections → those chapters and their corresponding acceptance items; edited item fields → those items; edited evidence sections → the chapters whose items they support. Propose `verify@{unit}:{keyword}` for a targeted re-check, or `verify@{unit}` if the user wants complete verification.
- **Code fixes**: propose `verify@{unit}:{keyword}` (keyword = the fixed feature/area) or `verify@{unit}` for complete verification.
- Until a re-check is triggered, do NOT claim the fix is verified — report "fixed, pending re-confirmation" (`fixed_pending_recheck`). A finding confirmed resolved by the re-check is reported as `verified` ("Re-check passed.") — this confirms the fix, not cache freshness. Check `fresh` after complete finalization. A checkpoint alone leaves the gate unconfirmed.

On a standalone run, after presenting the summary:
- If batch grouping is active: stop and wait for the user's decision on the batch group (approve / release / move items out) and on each individual-group finding. Nothing is implemented without explicit user agreement.
- If batch grouping is inactive: present each finding with its suggested direction and stop. The user decides the next step per HARD RULE 3a. Do not offer a structured resolution menu.

### Stable-only mode

When no candidate spec exists, apply §Target-layer applicability to the stable spec. For a coverage run, complete the assigned behavioral alignment checks and any required final synthesis. Use the Step 8 result from `gate-finalize` for `target: stable`:

1. **PASS** (`result: pass`, `blocking: false`) — the result file carries the confirmation and any retained P2/P3 advisories, including item mismatches; a standalone run reports them, while an `@all` round follows `framework/operations/batch_gates.md` §Round Protocol without reprinting finding blocks. An advisory alone requires no fork.
2. **FAIL** (`result: fail`, `blocking: true`) — the result file carries the retained P0/P1 findings from the gate and the blocked confirmation; a standalone run reports them, while an `@all` round follows `framework/operations/batch_gates.md` §Stable-Only Failures without reprinting the finding blocks. Recommend `specflowctl fork --unit <name>` to reconcile the discrepancy in a candidate round. Leave stable files unchanged.

Follow `framework/verification_scope.md` §Targeted Runs. Save accepted unit results at a checkpoint or finalize when complete.

The stable verify cache is read-only state: it grants no promote eligibility (stable has no gate). Delta re-runs (`reverify`) apply to stable-only targets with a usable baseline — a pass cache (`result: pass`, STALE recovery) or a failure record (failure-record recovery); a MISSING stable cache needs the full confirmation run — see `framework/verification_scope.md` §Stable-only Targets and §Delta Runs → Layer applicability.

---

## Step 8 — Write verify cache (tooling finalize)

After the run's sessions complete, use the highest severity of the retained findings. The suggested direction (spec_gap / code_gap / needs_design / blocked) does not change the gate — blocking is determined by severity only. The cache `result` field uses the gate vocabulary: `pass` means no P0/P1 blocking findings; `fail` is the failure-record state, written by a delta re-run's FAIL and by a full-run FAIL on either layer (`mode: full`, `basis: full` — see below and §Delta re-run).

==ATOM_BEGIN:cache_evidence_path_forms==
**Recording cache evidence — tool-generated:** gate cache entries are never agent-declared. `gate-finalize` records one entry per file of the run's input surface (the union of every coverage key's read refs and the cross-synthesis surface), each carrying the whole-file `hash` and the ordered content-defined chunk sequence of the current bytes, plus a per-check marker (check key + lens; failure status on failure records). Reports carry no `Dependency scope` lines; there is nothing for a reviewer to declare and nothing to validate against `read_refs`.

Spec objects that are resolved by name (a dependency unit's main spec or evidence record, a rule file) are recorded as **logical references** instead of physical paths — `unit:{name}` for a unit main spec, `unit:{name}:evidence` for a unit evidence record, `rule:{id}` for a rule file. The run's own target files (the unit's own main spec and evidence record; for a rule target, the candidate rule file and its stable sibling) and code files keep physical paths. A logical reference resolves at freshness time to the current-layer file (candidate first, stable fallback), so promoting the referenced unit or rule does not stale a cache whose recorded content is unchanged (see `framework/validation_cache.md` §Logical References).
==ATOM_END:cache_evidence_path_forms==

- **If no retained finding remains:** the coverage run writes the verify cache per `framework/validation_cache.md` format:
  - `gate-finalize` creates `docs/specs/meta/validation/unit/{name}/` as needed
  - `gate-finalize` assembles the cache from the accepted reports and the run input surface: one entry per input-surface file (whole-file hash + ordered chunk sequence) and one marker per executed judgment key, tagged with lens `alignment` (see §Step 8 above)
  - `gate-finalize` writes `verify_result.md` with `result: pass`, severity counts at 0, `target: candidate` (candidate round) or `target: stable` (stable-only mode), `mode: full`, `blocking: false`, whole-file hashes and chunk sequences, and the alignment markers

- **If any retained P0/P1 finding exists (verify FAIL, full run, candidate target):** the finalize writes a failure record (`result: fail` + `blocking: true`, `mode: full`, `basis: full`; the per-key `status` map — `pass`/`fail` for every coverage key (each acceptance item and the unit-level scan); full runs re-execute local checks and may carry unchanged relationship judgments — and the file evidence are assembled by `gate-finalize` from the accepted reports) — the failure-recovery baseline. After the findings are resolved, `reverify@{unit}` re-checks the failed keys, persisted `invalidated_checks`, newly affected keys, current keys the baseline never declared, and explicit `--rerun` overrides, then carries the remaining `pass` keys over (see §Delta re-run and `framework/verification_scope.md` §Delta Runs → Failure recovery). This is safe because verify is anchored to the validated spec — carried keys' evidence is unchanged and not contradicted by a targeted P0/P1. Report blocking findings. Agent must stop and not proceed to promote. (A stable-only full FAIL writes the same failure record shape with the per-item status map — see §Stable-only mode.)

- **If all retained findings are P2/P3 (non-blocking, verify PASS):**
  - `gate-finalize` writes `verify_result.md` with `result: pass`, `blocking: false`, severity counts (`p0_count`...`p3_count`) and resolution counts (`actionable_count`, `needs_decision_count`), `target: candidate` (candidate round) or `target: stable` (stable-only mode), `mode: full`, whole-file hashes and chunk sequences
  - Report findings as non-blocking — agent may continue (P2/P3 findings do not block promote).

- **Targeted runs** — Follow `framework/verification_scope.md` §Targeted Runs. Save accepted unit results at a checkpoint or finalize when complete.

### Delta re-run (reverify@{unit})

Candidate targets, plus stable-only targets with a usable baseline — a delta re-run against a stable-only target whose confirmation cache is MISSING reports the missing-baseline message — "No usable confirmation baseline. Run the full `{command}@{target}` (confirmation check) first, or `specflowctl fork {--unit|--rule} {name}` to start a new round." — and stops (see `framework/verification_scope.md` §Delta Runs → Layer applicability). Triggered by the user when the cache is STALE or BLOCKED (a failure record, or a salvaged pass cache whose `invalidated_checks` are pending). Follow §Delta Runs in `framework/verification_scope.md`:

1. **Preconditions** — the existing cache must have `mode: full` and one of the two baselines: `result: pass` (stale-cache recovery) or `result: fail` + `blocking: true` (failure-record recovery, §Failure recovery). A MISSING cache has no baseline — tell the user `verify@{unit}` must run instead; do not start it. A failure-record recovery of a full-run FAIL's record is anchored to the validated spec — the recovery's `pass`/`carried` items are trusted only because the unit's validate gate has passed (promote enforces this; see §Failure handling by gate role in `framework/validation_cache.md`).
2. **Plan (derived scope)** — run `specflowctl gate-plan --gate verify --unit {name} --target {candidate|stable} --mode delta` — the planner derives delta or repair from the baseline state (a failure record or a salvaged pass cache with pending `invalidated_checks`). The planner derives the re-run set from each conclusion's own judgment record: a conclusion re-runs when its pinned file, structural region, review protocol or invalidation state no longer holds, when the evidence its key currently requires is not inside the evidence the record read (a new file in the unit's declared surface), or when it has no baseline record; current keys the baseline never declared always run; explicit `--rerun` overrides are added (an explicit unit-scan override re-judges the whole row catalog); a derived repair additionally forces the failed judgments, the persisted `invalidated_checks`, and the failed relationships; a moved final-synthesis standard re-runs the synthesis over the carried local results. No review session is scheduled. It reports the derived re-run set, the carried keys, and any degradation or full-scope statement. A checkpoint P0/P1 is persisted immediately by `gate-invalidate`, so repair re-runs it without any remembered `--rerun` argument. A cache without the required chunk evidence is missing required recorded evidence and is treated as no baseline — the planner refuses the delta/repair and directs a full run. A failure record whose per-check status map is absent, invalid, or inconsistent with its judgment baseline covers the full local scope and re-runs the standing relationship conclusions. The derived set is the whole scope; no later step widens or narrows it.
3. **Execute** — execute the planned coverage keys (protocol: `framework/verification_scope.md` §Coverage model), generating each session's mission with `gate-mission`; the reviewer submits each report with `gate-submit --run <run_id> --session <session_id> --keys <keys> --report PATH`; and (when relationships are assigned, blocking P0/P1 findings exist, or the final-synthesis standard moved) generate the final synthesis with `gate-mission --run <run_id> --final`. Step 7 applies unchanged: a MISMATCH drives the divergence analysis, with the same input table and Context scope fill rule. Any retained P0/P1 finding from the gate → the finalize writes a **failure record** (`result: fail`, `blocking: true`, severity counts, findings body, `mode: full`, `basis: delta`, per-key `status` map — `fail`/`pass` for the re-run keys, `carried` for the carried-over ones, derived by `gate-finalize` from the accepted reports). Stop and report the failure record; a standalone run presents the findings, while an `@all` round follows `framework/operations/batch_gates.md` §Round Protocol (result file only, not reprinted).
4. **On PASS** — `gate-finalize` rewrites `verify_result.md` with `result: pass`, `mode: full`, `basis: delta` (or `basis: repair`), `target: candidate` (stable-only target: `target: stable`), `blocking: false`, severity counts, a fresh `timestamp`, and a **complete** `files` list: fresh `hash` + `chunks` evidence for the re-run paths and the plan-time snapshot's evidence for the carried-over ones, merged by the tooling. A verify delta records no review record: the tooling derives its scope from each conclusion's own judgment-record pins. Logical references (`unit:{name}` / `unit:{name}:evidence` / `rule:{id}`) are carried over the same way. P2/P3 findings are carried by the severity counts exactly like a full run. A verify delta whose plan re-ran every conclusion still records `basis: delta`; the carry facts live in the plan's `carried_keys` and each judgment's `source`, not in `basis`.
