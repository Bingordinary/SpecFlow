# Severity Policy

## 1. Purpose

This file defines the centralized severity levels used by Spec Flow findings and deviation reports.

It answers four questions:

1. what each severity level means
2. which review or verification flows use the same scale
3. how severity relates to blocking status
4. what a report must explain when it assigns a severity

---

## 2. Scope

This policy applies when a Spec Flow review or verification output needs to grade a real problem.

By default it governs:

1. `spec_flow_review`
2. `spec_flow_design_review`
3. the `quality` lens of `verify` — uses the P0-P3 code review severity definitions below

It may also be reused by other governance flows if those flows explicitly say so.

It does not define:

1. `fallback_reason_code`
2. governance progression
3. whether a command may continue after binding validation

---

## 3. Core Principle

This is a rule governance contract.
Executors must not invent a different severity meaning per command.

Severity answers only one question:

1. how harmful the confirmed problem is to flow correctness, behavior stability, or safe downstream work

Severity does not answer:

1. which fallback step is required
2. whether the issue came from truth drift, implementation drift, or evidence incompleteness
3. whether a user should prefer one product choice over another

Blocking status must still be stated explicitly from the severity mapping in Section 5.
Do not assume that severity alone fully determines the next action.

---

## 4. Severity Levels

### 4.1 `P0`

Use `P0` for:

1. main-chain break
2. truth conflict
3. key gate distortion
4. governance ambiguity that can make executors run the wrong flow or skip a required gate

Plain meaning:

1. the flow is not safely controllable until this is repaired

### 4.2 `P1`

Use `P1` for:

1. behavior or implementation meaning that is unstable enough to block safe downstream planning, implementation, verification, or promotion
2. verification deviations that already threaten the current round's externally meaningful result

Plain meaning:

1. the flow structure still exists
2. but the current round must not continue past the affected gate

### 4.3 `P2`

Use `P2` for:

1. issues that do not block the current next gate by themselves
2. but materially harm review stability, readability, maintainability, or future closure

Plain meaning:

1. downstream work may still continue if no higher-severity blocker exists
2. but the repository is accumulating governance or verification debt

### 4.4 `P3`

Use `P3` for:

1. minor elaboration or clarity issues
2. low-impact reporting gaps

Plain meaning:

1. the issue is real
2. but it does not materially change current flow control or review safety

---

## 5. Blocking Relationship

Blocking is a fixed mechanical function of severity, not an independent judgment.

Rules:

1. `P0` and `P1` findings are blocking (`blocking: yes`).
2. `P2` and `P3` findings are non-blocking (`blocking: no`).
3. reports must state blocking explicitly from the finding's severity instead of making the reader infer it.
4. A finding does not declare a blocking value independent of its severity; a problem that must stop the current scope is graded `P1` or `P0` under the severity boundaries above.

### 5.1 Report Finding Block

This block format applies to governance review output files, not to gate cache `## Findings` bodies.
Every governance review finding recorded in a review output file's `## Findings` section uses this fixed machine-checkable block:

```text
## F-<id> (P0|P1|P2|P3, blocking: yes|no) — {one short problem label}
{flow-required narrative and fields}
- blocking: yes|no
- evidence: {file refs, block boundary, or tool/runtime result}
- recommended fix: {concrete repair direction}
```

Rules:

1. A governance review output file's `## Findings` section contains either exactly `none` when no real finding exists, or one or more finding blocks; free-form finding text is not a finding block. The section ends at the fixed following section (`## Resume` in a run-state file, `## Conclusion` in the scoped review report) or at end of file; any other level-2 heading inside the section is a malformed finding heading, never a section boundary.
2. A finding heading uses `F-<id>` where `<id>` is non-empty and unique within the `## Findings` section, and uses the exact `(P0|P1|P2|P3, blocking: yes|no)` header with a non-empty title after the em dash.
3. Each finding block contains exactly one `- blocking: yes|no` field, exactly one non-empty `- evidence:` field, and exactly one non-empty `- recommended fix:` field. The heading and field `blocking` values must agree; flow-required fields may be added by the owning review contract.
4. The declared `blocking` value must equal the severity-derived value from Section 5. A mismatch, duplicate finding ID, malformed heading, missing or duplicate required field, or empty required field makes the findings section invalid; the review is not complete until it is corrected.
5. `specflowctl review findings-check --file PATH` reads only the `## Findings` section of the named governance review output file, performs this mechanical validation, and reports each finding's severity-derived blocking value, `blocking_findings`, and `any_blocking`. On a mismatch it names the finding and the required value. It never modifies the file, judges severity, evidence sufficiency, or finding truth, or decides the flow's final conclusion.

---

## 6. Required Explanation Fields

When a governed flow assigns a severity to a real problem, the report should explain:

1. background
2. what happened
3. impact
4. recommended fix
5. why that fix is the minimal correct fix
6. whether the issue is blocking

Commands or flows may add more required fields, but must not weaken this baseline.

## Finding Block Delivery

Gate findings (`validate` / `verify`) carry this baseline through the unified finding block (atom source `framework/_atoms/misc/report_skeleton.md`, delivered into each command checklist): `problem:` states what happened, `evidence:` carries the background and the proof, `impact:` states the impact, `fix:` or `decision:` states the recommended fix or the decision the user must make, and the report header states blocking explicitly. Minimality is governed by the flow's own fix execution rules (e.g. `framework/unit_verify_checklist.md` §Fix execution rules).

---

## 7. Relationship To Other Files

This policy works together with:

1. `framework/spec_flow_review.md`
2. `framework/spec_flow_design_review.md`

## Priority Rules

1. the active review or command file decides whether grading is required
2. this file defines the shared meaning of `P0 / P1 / P2 / P3`
3. command-local or flow-local text may add required report fields, but must not redefine the shared severity meaning

---

## 8. Non-Goals

This file does not:

1. define behavior truth
2. define verification evidence formats
3. replace `fallback_reason_code`

---

## 9. Severity Consistency Check

### 9.1 Purpose

Severity is assigned by the session that raises a finding. This check verifies the assigned grade's implied impact claim against the global context before it takes effect (before cache write or final output), so a grading that only looks right inside the local review surface cannot silently pass. When the final synthesis retains or merges findings, it may raise a retained finding's canonical severity conservatively, and it may lower a retained finding's grade only through an evidence-backed regrade (§9.4) — never on disagreement alone; the value the synthesis fixes is canonical, and a P0 grade is never created or removed by a regrade.

This check answers one question per finding:

1. does the severity's implied impact claim hold against the full context the flow operates on?

It is distinct from existence validation (cross-check). Existence validation decides whether the finding is real; this check decides whether the grading of a real finding is accurate.

### 9.2 Scope

This check applies to every flow whose severity grading is part of a finding contract, where the grading takes effect on a gate outcome, cache content, or the flow's final output. Each such flow defines where the check executes inside its own procedure file and references this section; that definition is the only adoption mechanism. Report-priority grading outside a finding contract (e.g. the `spec_flow_issues` / `issue@{n|selector}` triage severity) is not in scope.

Coverage is decided by the first paragraph: a flow is in scope when its severity grading is part of a finding contract, and its execution position is wherever its own procedure file places this check. This section defines the shared meaning, boundaries, and evidence rules.

Deterministic severity mappings (e.g. the `verify` Step 1 declaration table, run by the unit-level scan session) are contract-decided and are not re-graded by this check. Judgment-based severities in flows covered by the first paragraph (subagent or reviewer grading) are always in scope.

#### Current Execution Positions

Flows that currently define an execution position:

1. `spec_flow_review` — full-scope procedure step 10 (`framework/spec_flow_review.md`)
2. `spec_flow_design_review` — procedure step 13 (`framework/spec_flow_design_review.md`)
3. the `quality` lens of `verify` — the final synthesis (`framework/unit_verify_checklist.md` §Final synthesis, `framework/verification_scope.md` §Final synthesis)
4. the `alignment` lens of `verify` — Step 7 analysis / final synthesis (`framework/unit_verify_checklist.md`)
5. `validate` (unit) — P0 adjudications (P1 is the raising session's default for blocking findings; under §9.4's evidence rules the synthesis never lowers a finding that is genuinely in a §11.1 blocking family — a false positive is suppressed instead — and may regrade it only when the blocking-family premise fails on re-read, i.e. the issue is actually a §11.5 structural or §11.2 erosion class per §9.3's too-high boundary), the deterministic §11.5 structural mappings (contract-decided, not re-graded), the P2 corrosion-naming boundary and the P3 anchor boundary of §11, and advisory findings (Check 1 hygiene) (`framework/unit_validate_checklist.md`)
6. `validate` (rule) — P0 adjudications (P1 is the contract-decided default and is not re-graded) (`framework/rule_validate_checklist.md`)
7. scoped review — conclusion stage (`framework/governance/review_scope.md`)

The list is a record of current wiring, not the coverage definition.

### 9.3 Severity Boundaries

Each severity implies an impact claim. The check verifies the claim against read evidence:

| Severity | Implied impact claim | What to verify from the global context | The grade is too low when | The grade is too high when |
|---|---|---|---|---|
| P0 | The impact is determinable from code structure alone; no runtime data or inference is needed | The impact does not depend on runtime conditions; no protective path in the read target invalidates it | — (P0 is the ceiling) | — (P0 is never created or removed by a regrade) |
| P1 | The impact inevitably surfaces over time and threatens downstream work beyond the reviewed surface | The impact reaches real consumers or dependent units; the affected gate outcome is at risk | Impact reaches outside the reviewed surface and breaks an externally meaningful result → raise to P0 | The impact claim does not hold: the contract stays decidable and the issue is one of the §11.5 structural or §11.2 erosion classes, or no consumer beyond the reviewed surface is affected → regrade to P2 |
| P2 | The impact is real but does not touch correctness | The issue truly does not affect correctness | Issue affects correctness → raise to P1 | The issue is an anchored, local, low-impact discrepancy that does not materially erode maintainability → regrade to P3 |
| P3 | The issue does not materially harm maintainability | The issue truly does not affect maintainability | Issue materially harms maintainability → raise to P2 | — (P3 is the floor) |

For unit validate, §11 defines the impact vocabulary these boundaries operate on: correctness means spec decidability (no contradiction, no undefined reference, no unfalsifiable assertion, no open decision, intact traceability pins), and maintainability means the mechanism that keeps the spec decidable (single authoritative statements, promise/narrative boundaries, recorded rationale).

### 9.4 Evidence Rules

1. **Raising requires positive evidence** — the checker must read concrete code or document content proving the impact is larger than the graded severity. "Possible" or "might" reasoning never raises.
2. **Lowering (regrade) requires positive evidence of the same standard** — the checker must read the concrete content proving the assigned grade's impact claim does not hold (for unit validate: the finding's contract impact stays fully decidable per §11). "Possible" or "might" reasoning never lowers. A finding in a §11.1 blocking family — the families §11.1 enumerates: contradiction, undefined referenced behavior, unfalsifiable assertion, open decision, a traceability pin pointing at a block that does not carry the behavior, or implementation transcription — is never lowered: a reviewer who believes such a finding is a false positive suppresses it instead. A P0 finding is never regraded.
3. **No evidence → keep the severity assigned by the raising session.** The check does not re-guess the grade.

### 9.5 Execution Rules

1. For each finding, the checker must read at least one target file beyond the surface the finding was graded on (caller, callee, consumer, dependent unit, or governing document). For document-judged findings (e.g. validate advisory findings), the beyond-surface read is the section or evidence record the finding's impact claim depends on. Re-reasoning from already-read context does not count as a check.
2. Severity is a semantic judgment; the tooling participates only in the regrade's mechanical envelope — it accepts a regrade disposition only when the target grade is a valid P0-P3 value strictly below the assigned grade and the finding is not P0 (see `framework/verification_scope.md` §Session report contract) — and never in the judgment whether the evidence supports the grade (see `tooling_execution_policy.md`).

#### Execution position and ordering

1. **Execution position.** In a coverage gate run (`validate`, `verify`) the check is the independent final synthesis, which runs for assigned relationships, blocking P0/P1 findings, or a moved recorded synthesis standard (its P2/P3 advisories are non-blocking and never require a synthesis of their own). This applies to unit validate and verify runs (full, delta, and repair) alike. Severity verification applies to retained, merged, or newly discovered relationship findings; a run with no relationships, no triggering findings, and no moved synthesis standard skips the final session. Rule validate has no final synthesis: its single checks session assigns each finding's severity directly and no later step re-grades it. In `spec_flow_review`, `spec_flow_design_review`, and scoped review it is the reviewer or main agent that holds the flow's global context, as those flows' procedure files define. Advisory findings that never enter the final synthesis — validate's Check 1 hygiene WARNING — are graded by the session executor that produced the check line (see `framework/unit_validate_checklist.md` §Present Findings).
2. The check runs after existence validation (the final synthesis, when it runs) and before the cache write or final output, so a raised severity determines blocking status and cache content.

---

## 10. Code Review Severity Extension (Quality Lens)

The `quality` lens of `verify` uses the same P0-P3 scale with code-review-specific definitions.

==ATOM_BEGIN:spec_review_standard==
## Quality Lens Standard

The `quality` lens separates reusable public code facts from unit-specific design judgments and the unit's overall architecture assessment.

### 1. Core Principle

`code:<file>` records facts and potential problems without a unit-private rationale. `design:<unit>:<file>` treats that unit's spec as rationale: actively check its requirements and retain or exclude every public observation from its assigned file's immutable record with evidence. A unit-specific exclusion never removes a public observation. The alignment lens treats the spec as authority.

### Session composition and batch inputs

Public execution batches do not enlarge the design session's inputs. A co-batched session holds a file's `code:<file>` key and its unit's `design:<unit>:<file>` key together: the same reviewer collects the facts and then judges the unit design against them in one pass — the facts stay rationale-free and publish as the file's public record, so other units can still reuse them. `architecture:<unit>` assesses Dimension 8 once for the entire unit.

### 2. Pre-review Setup

Public checks read the file evidence surface fixed by the mission: the reviewed file, its cited `affects.evidence_files`, the declared dependency spec objects, plus the related files the coordinator supplied through the input manifest. Related evidence is never auto-linked by filename or stem. Do not read unfinished peer designs. A missing evidence path is reported (`Verification could not complete — missing read ref: <repo-relative path>`), not judged around.

Design and architecture checks read their selected unit spec, applicable rules and code. Extract accepted trade-offs, architectural decisions, design constraints, known debt and non-goals from that unit's published design context.

### 3. Review Process

1. Actively check the unit's spec requirements, including violations not present in the public record. Report new findings independently.
2. Assess the six Dimension 8 fields in the unit's architecture task once.
3. Public potential problems are observations rather than gate-driving findings. Unit design findings drive this unit's gate. The standard severity and finding format below applies to their presentation.

### Session inputs and record reuse

1. Reuse accepted public observations only when coverage, code content and protocol are valid; otherwise execute the public check.
2. Consume the public records for the design session's assigned files only, whether executed, imported, reused or carried. For each observation in those records, the design reviewer reports `Observation disposition: <id> = retained|suppressed — <unit-specific evidence and reason>`. In a co-batched session the design reviewer disposes the observations collected in the same report's code blocks instead of consuming a published record: write the code blocks first, then reference each observation by its tool-assigned id — finding ids are `<run>/<session>/F<k>` in report order across the whole report, not restarted per file. A public observation's finding block belongs to the block or record that published it: the design block disposes the observation once through its `Observation disposition` and never re-authors that finding block, and the design block's own finding blocks carry only findings the design reviewer raises itself — the tooling rejects a design finding that restates a public observation.

The coordinator adds a missing evidence path to the open run with `specflowctl gate-extend`.

### 4. Review Dimensions

#### Dimension 1: Structure & Boundaries

Module boundaries, responsibility separation, file structure.

- **What to flag**: Divergent Change (one file edited for unrelated reasons), Shotgun Surgery (one change scattered across files), Middle Man (excessive delegation)
- **Spec interaction**: Spec defines this as adapter/facade/aggregator → suppress structural findings
- **Not considered**: —

#### Dimension 2: Naming & Abstraction

Whether names reveal intent, whether abstraction layers are appropriate.

- **What to flag**: Mysterious Name (name does not reveal purpose), Speculative Generality (abstraction for no current need)
- **Spec interaction**: None
- **Not considered**: —

#### Dimension 3: Duplication

Repeated logic patterns.

- **What to flag**: Duplicated Code (same logic shape appears multiple times)
- **Spec interaction**: `known_debt` contains it → suppress
- **Not considered**: —

#### Dimension 4: Coupling & Cohesion

Module coupling, module cohesion.

- **What to flag**: Feature Envy (method depends more on external object), Message Chains (long call chains), Refused Bequest (inherits unrelated behavior), Data Clumps (fields travelling together)
- **Spec interaction**: Spec designs this as tight coupling (e.g., adapter) → suppress
- **Not considered**: —

#### Dimension 5: Error & Safety

Error handling consistency and safety.

- **What to flag**: Silently swallowed exceptions, broken error propagation paths, obvious null pointer risk, resource leaks, deadlocks
- **Spec interaction**: Spec defines delegated error handling → suppress
- **Not considered**: Alignment-level requirement alignment (owned by the `alignment` lens)

#### Dimension 6: Hygiene

Dead code and unhealthy signals.

- **What to flag**: Uncalled functions, unused variables, commented-out code blocks, unreachable branches, outdated patterns inconsistent with the rest of the project
- **Spec interaction**: **None**. Dead code has no "intentional design" — flag on sight.
- **Not considered**: mechanical formatting and whitespace defects (Go formatting, trailing whitespace, trailing blank lines, missing final newline) — `specflowctl lint --paths <paths>` reports them as read-only diagnostics, never reviewer findings

#### Dimension 7: Unplanned Debt

Work traces not tracked by the spec.

- **What to flag**: TODO, FIXME, HACK, XXX markers
- **Spec interaction**: Contained in `known_debt` → suppress; not contained → flag
- **Not considered**: Spec-planned items are normal progress, not findings

#### Dimension 8: Architectural Design Quality

Whether the implemented code structure forms an acceptable architecture for the unit's declared responsibility. This dimension evaluates the design surface of the code — module boundaries, responsibility organization, abstraction levels, dependency clarity, and extension landing points — as an overall architecture assessment, not as a smell checklist.

- **Assessment object**: The code under `implementation_surface` and `affects.files` — package structure, module boundaries, how responsibilities are organized, how components depend on each other, and how the structure matches the repository's established engineering patterns (layering, naming, error-handling conventions)
- **P0/P1 findings (gate-level, judged from code structure and spec declarations alone)**:
  - Spec-recorded architectural intent (e.g., declared layering, module boundaries) is implemented in a structure that has drifted beyond recognition → P0/P1
  - The unit reaches past the promise `depends_on` boundary and reaches into a dependency unit's internal implementation → P1
  - Internal implementation organization is severely disconnected from the unit's declared responsibility (e.g., a "config loading" unit's surface contains business logic) → P1
- **P2 findings (advisory design-quality judgments)**: boundaries cut less naturally than the behavior domains suggest, abstraction levels slightly off, extension landing points less explicit than they could be
- **P3 findings**: only objective, local, low-impact inconsistencies or hygiene defects that pass the P3 reportability gate below; architectural, abstraction, and extension-shape preferences are not P3 findings
- **Spec interaction**: Spec-recorded architectural decisions with a conforming implementation are NOT re-questioned here — the recorded decision is authoritative (validated by `validate`). Assessment focuses on implementation drift from recorded intent and on code structure the spec does not cover
- **Not considered**: Design quality of spec-recorded decisions themselves (owned by `validate` Check 2); behavioral alignment (owned by the `alignment` lens)

### 5. Test Quality (owned by this lens)

Test code is judged by the `quality` lens. The `alignment` lens considers tests only as behavioral evidence for an acceptance item; it does not grade their quality. This lens grades test quality along the established dimensions: are the tests behavioral or implementation-coupled, do they assert meaningful outcomes, are failure modes covered, is test setup proportionate, and does the suite avoid brittle duplication. A test-quality finding is suppressible when the spec records the testing decision that produced it.

### 6. Severity Levels

| Level | Definition | Characteristic | Example | Promote Gate |
|-------|-----------|----------------|---------|-------------|
| **P0** | Definitively causes production misbehavior | Determined from code structure alone, no runtime data needed | Null pointer dereference, deadlock, resource leak, race condition, incorrect lock usage, use-after-close | Block |
| **P1** | Inevitably causes maintenance pain or high-probability bugs | Latent but will surface over time | Silently swallowed exceptions, broken error propagation paths, large-scale logic duplication | Block |
| **P2** | Real but not severe | Affects readability and maintainability, not correctness | Mysterious Name, Feature Envy, localized Primitive Obsession, small Data Clumps | Don't block |
| **P3** | Objective, local clarity or hygiene discrepancy | Reproducible from repository facts; does not affect correctness or materially harm maintainability | Stale comment with a direct code mismatch, dead helper with no caller, convention deviation against an explicit repository rule | Don't block |

P0/P1 findings block promote.

#### Promote gate and cache requirement

Promotion requires a fresh, complete result from `gate-finalize`. A focused checkpoint alone cannot close a gate. The `quality` lens and the `alignment` lens share the same P0–P3 scale; their graded findings are merged into the one `verify_result.md` cache.

#### P3 Reportability Gate

A finding may be reported as P3 only when all of the following are true:

1. It states a present discrepancy or absence, not a preference or a possible improvement.
2. It includes a `fact_anchor` that a second reviewer can reproduce from repository content. The anchor must identify the governing or comparison reference, the violating location, and the relationship between them. A location reference by itself is not a fact anchor.
3. The fact anchor uses one of these proof shapes:
   - **Absence**: a declaration has no caller, reader, or reference within a defined repository scope.
   - **Contradiction**: a specification, comment, or interface promise conflicts with the implementation.
   - **Convention deviation**: an explicit repository rule or a repeated same-family pattern is violated at the reported location.
4. The impact is local and low: it does not affect correctness and does not materially harm maintainability. A material maintainability impact is P2 or higher under `framework/severity_policy.md` §9.3; an impact that cannot be established is not a reportable P3.
5. The recommendation is either one concrete repair or a clearly identified decision item. A recommendation containing "consider", "or", or "maybe" is not eligible for the batch group; those words do not by themselves invalidate a real P3 decision item.

Dead code, comment/code contradiction, established-convention deviation, and an unreachable comment or interface promise are common examples of these proof shapes, not an exhaustive issue whitelist. If the anchor is missing or fails to establish a present discrepancy, remove the finding rather than demoting it to P2.

Mechanical formatting and whitespace defects are outside the P3 reviewer standard: `specflowctl lint --paths <paths>` reports them as read-only tool diagnostics and reviewers never raise them as findings.

### 7. Finding Output Format

Public and design sessions contain exactly one `File: {assigned check key}` block per assigned file. Public blocks contain `conclusion: FACTS`, `facts` and potential observations. Design blocks contain a quality conclusion, `spec_requirements`, one or more `Spec basis` anchors, `gate_findings`, an evidence-backed disposition for each public observation, and new findings (`gate_findings` is `none` or one or more `[P0|P1] {finding}` entries separated by `;`; a retained P2/P3 observation enters the result through its `Observation disposition` alone — never in `gate_findings`, and never as a second finding block: its finding block stays in the `code:<file>` block or public record that published it, and the design block's finding blocks carry only new design findings). A design block's `Spec basis` lines name, one anchor per line, the spec content the judgment relied on — a promise entry id, or the heading text of a `##` section or of a `###` or deeper narrative block, where heading text is the heading line without its leading `#` markers and surrounding space (the heading `### 3. Data Structures` is named `3. Data Structures`) — and the tooling rejects a report whose anchor does not resolve; the record's spec pins are derived from exactly those anchors, so an edit to a declared anchor re-runs the judgment while an edit to narrative it never declared does not (`framework/verification_scope.md` §Verify scope). Each finding block is written inside the `File:`/`Unit:` block of the file or unit it judges — after that block's content line (`facts:` for a public block, `gate_findings:` for a design or architecture block) and before the next `File:`/`Unit:` line — because a finding binds to the block it appears in; a finding whose `location` names a file this session also judges must be placed in that file's block, and the tooling rejects a report that binds it elsewhere (listing finding blocks after the last file block binds them to the last file's key). Architecture uses one `Unit: architecture:{unit}` block, the six Dimension 8 assessments, conclusion, `Spec basis` anchors (at least one) naming the spec design content the assessment relied on, `gate_findings`, and `Suppressed by spec (N)`. Reports carry no dependency-scope lines: the tooling records the run's whole input surface. Batching never shares one subject's verdict or findings with another.

```
[{severity}] {location} — {issue} (actionable | needs_decision)
  problem: {one-sentence statement naming the concrete subject}
  evidence:
    - {verbatim quoted code} — {file:line}
  impact: {consequence if unaddressed}
  fix: {concrete repair action}   # actionable
  # or
  decision: {the question the user must answer}   # needs_decision
  options:
    - {candidate option}
  spec_context: {relevant design context from spec, if any}
  ref: {optional tracking anchor}
```

Each finding contains:
- `severity`: P0-P3
- `location`: file path + line number
- `issue`: description of the problem
- `problem`: one sentence naming the concrete subject and what is wrong with it
- `evidence`: the quoted code that proves the claim; a P3 finding uses its `fact_anchor` line as the evidence form instead
- `impact`: what goes wrong, or stays undecidable, if the finding is not resolved
- `fix` (actionable) / `decision` with `options` (needs_decision): the concrete repair action or the decision the user must make
- `spec_context`: (optional) relevant design context from the spec, helps the user understand the code-design relationship
- `fact_anchor`: (required for P3) the reproducible repository fact, comparison or governing reference, violating location, and relationship that proves the P3 discrepancy
- `ref`: (optional) anchor or line reference for tracking only — it carries no meaning the rest of the finding does not already state
==ATOM_END:spec_review_standard==

---

## 11. Unit-Validate Instantiation

Unit validate grades findings on the shared P0-P3 scale. The scale meanings of §4 are fixed; this section instantiates them for spec documents. The harm a validate finding measures is one question: with the defect left in place, can the spec still be read with one meaning, executed deterministically, and invalidated reliably when its basis changes?

### 11.1 Blocking findings (P0/P1) — contradiction or undecidability

A finding is blocking when the spec stops being decidable or trustworthy:

1. Two authoritative statements conflict (narrative × promise, promise × item, item × item, evidence record × promise — the contradiction families of Checks 2, 5, 7, 10)
2. An acceptance item or promise references behavior, fields, error codes, or error semantics no section or promise defines
3. An assertion is unfalsifiable — no pass_condition can reveal a broken implementation (Check 5e)
4. A §9 decision is open without a declared boundary (Check 2 Step 4); an undeclared §15.2 boundary (`needs_decision`) blocks the same way until the user decides
5. A traceability pin points at a block that does not carry the behavior — an item's `source`, a promise's `source`, or any anchor the judgment relies on (the cache-invalidation and coverage chains go blind; the `fresh` suggestion line is a safety net, not a guarantee)
6. Implementation transcription carried by a narrative or the evidence record (§15.2 disposition 2, Check 2 Step 5) or by a promise carrier (§15.2 declaration-surface rule, Check 5h step 2) — evidence-record truth and promise content are verify's alignment targets (Step 7), so stale transcription there drives code restoration; stale narrative transcription makes the decision record lie, and every internal change re-taxes the narrative with a §15.1 sync obligation; internal content carried as contract makes consumers depend on internals

P1 is the raising session's default for blocking findings; a P0 grade requires the §9 boundary check. The structural defect classes of §11.5 are contract-decided per class and are not re-graded.

### 11.2 P2 — non-blocking debt (mechanism erosion)

The spec stays decidable today, but the mechanism that keeps it decidable is eroding. The validate instances:

1. The same statement carried more than once (§15.3 duplication) — a future edit must land in several places, and missing one reopens a contradiction-class finding
2. Change history or process traces kept in the unit's own content (§15.1 residue) — future readers and executors can mistake stale notes for current design
3. A closed decision whose rationale is not recorded (Check 2 Step 2) — the decision binds, but future edits cannot re-derive why it holds

**The corrosion must be named.** A P2 finding states which future judgment it corrodes — which future edit reopens which contradiction, or which review chain is blinded. A P2 that cannot name the corrosion is not parked: it is fixed now, or it is a P3.

### 11.3 P3 — non-blocking polish (anchored only)

A validate P3 states an objective, local, low-impact discrepancy and is reported only through the P3 reportability gate (§10 P3 Reportability Gate): a reproducible `fact_anchor` in one of the three proof shapes. An anchor that fails to establish a present discrepancy removes the finding rather than demoting it.

### 11.4 Blocking consequences

P0/P1 drive `Result: FAIL`, `Blocking promote: yes`, and `gate-invalidate`. P2/P3 never do: they are listed in the Findings section with full blocks, recorded in the validate cache with the check key they were raised under, carried with that check's judgment across delta runs and repair runs (unit validate and verify; `framework/validation_cache.md` §Advisory carry), and re-judged only when their owning check re-runs. `gate-invalidate` never targets a P2/P3 finding.

### 11.5 Deterministic structural grading

The structural defect classes below are contract-decided per class — the grade follows the class, and the final synthesis does not re-grade it (§9.2). A class entry assumes the defect's information stays completely readable where it sits; when the placement or free-text shape instead leaves a contract element undecidable, the finding falls into the §11.1 family it belongs to and grades from there:

| Defect class | Grade |
|---|---|
| A finding in a §11.1 blocking family — contradiction, undefined referenced behavior, unfalsifiable assertion, open decision, implementation transcription (§11.1 items 1, 2, 3, 4, and 6; item 5 is the traceability-pin row below) | P1 |
| An item's or promise's `source` — or any traceability pin the judgment relies on — pointing at a block that does not carry the behavior (§11.1 item 5: the cache-invalidation and coverage chains go blind) | P1 |
| A structural fact placed in the wrong promise block (e.g. an event stated in `invariants`) while the same information stays completely readable inside the promise — the fact escapes the comparable block vocabulary (the §11.2 erosion), but nothing is undecidable | P2 (the check reports PASS with the bracketed P2 advisory, not FAIL) |
| A type-alias inconsistency a reader can resolve from context | P2 |
| A type-alias inconsistency that leaves a contract field undecidable (the §11.1 item-2 family) | P1 |
| A missing dependency edge whose referenced symbol still resolves | P2 |
| A mispointed prose reference or evidence section reference (§11.3 — through the P3 reportability gate) | P3 |
