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
3. `validate` and the `verify` behavioral alignment check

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
3. `verify` — Step 7 analysis / final synthesis (`framework/unit_verify_checklist.md`, `framework/verification_scope.md` §Final synthesis)
4. `validate` (unit) — P0 adjudications (P1 is the raising session's default for blocking findings; under §9.4's evidence rules the synthesis never lowers a finding that is genuinely in a §10.1 blocking family — a false positive is suppressed instead), the P2/P3 advisory handling of §10.2, and advisory findings (Check 1 warnings) (`framework/unit_validate_checklist.md`)
5. `validate` (rule) — P0 adjudications (P1 is the contract-decided default and is not re-graded) (`framework/rule_validate_checklist.md`)
6. scoped review — conclusion stage (`framework/governance/review_scope.md`)

The list is a record of current wiring, not the coverage definition.

### 9.3 Severity Boundaries

Each severity implies an impact claim. The check verifies the claim against read evidence:

| Severity | Implied impact claim | What to verify from the global context | The grade is too low when | The grade is too high when |
|---|---|---|---|---|
| P0 | The impact is determinable from code structure alone; no runtime data or inference is needed | The impact does not depend on runtime conditions; no protective path in the read target invalidates it | — (P0 is the ceiling) | — (P0 is never created or removed by a regrade) |
| P1 | The impact inevitably surfaces over time and threatens downstream work beyond the reviewed surface | The impact reaches real consumers or dependent units; the affected gate outcome is at risk | Impact reaches outside the reviewed surface and breaks an externally meaningful result → raise to P0 | The impact claim does not hold: the contract stays decidable and no consumer beyond the reviewed surface is affected → regrade to P2 |
| P2 | The impact is real but does not touch correctness | The issue truly does not affect correctness | Issue affects correctness → raise to P1 | The issue is an anchored, local, low-impact discrepancy that does not materially erode maintainability → regrade to P3 |
| P3 | The issue does not materially harm maintainability | The issue truly does not affect maintainability | Issue materially harms maintainability → raise to P2 | — (P3 is the floor) |

For unit validate, §10 defines the impact vocabulary these boundaries operate on: correctness means spec decidability (no contradiction, no undefined reference, no unfalsifiable assertion, no missing current-scope decision, intact traceability pins), and maintainability means the mechanism that keeps the spec decidable.

### 9.4 Evidence Rules

1. **Raising requires positive evidence** — the checker must read concrete code or document content proving the impact is larger than the graded severity. "Possible" or "might" reasoning never raises.
2. **Lowering (regrade) requires positive evidence of the same standard** — the checker must read the concrete content proving the assigned grade's impact claim does not hold (for unit validate: the finding's contract impact stays fully decidable per §10). "Possible" or "might" reasoning never lowers. A finding in a §10.1 blocking family — the families §10.1 enumerates: contradiction, undefined referenced behavior, unfalsifiable assertion, open decision, a traceability pin pointing at a block that does not carry the behavior — is never lowered: a reviewer who believes such a finding is a false positive suppresses it instead. A P0 finding is never regraded.
3. **No evidence → keep the severity assigned by the raising session.** The check does not re-guess the grade.

### 9.5 Execution Rules

1. For each finding, the checker must read at least one target file beyond the surface the finding was graded on (caller, callee, consumer, dependent unit, or governing document). For document-judged findings (e.g. validate advisory findings), the beyond-surface read is the section or evidence record the finding's impact claim depends on. Re-reasoning from already-read context does not count as a check.
2. Severity is a semantic judgment; the tooling participates only in the regrade's mechanical envelope — it accepts a regrade disposition only when the target grade is a valid P0-P3 value strictly below the assigned grade and the finding is not P0 (see `framework/verification_scope.md` §Session report contract) — and never in the judgment whether the evidence supports the grade (see `tooling_execution_policy.md`).

#### Execution position and ordering

1. **Execution position.** In a coverage gate run (`validate`, `verify`) the check is the independent final synthesis, which runs for assigned relationships, blocking P0/P1 findings, or a moved recorded synthesis standard (its P2/P3 advisories are non-blocking and never require a synthesis of their own). This applies to unit validate and verify runs (full, delta, and repair) alike. Severity verification applies to retained, merged, or newly discovered relationship findings; a run with no relationships, no triggering findings, and no moved synthesis standard skips the final session. Rule validate has no final synthesis: its single checks session assigns each finding's severity directly and no later step re-grades it. In `spec_flow_review`, `spec_flow_design_review`, and scoped review it is the reviewer or main agent that holds the flow's global context, as those flows' procedure files define. Check-line WARNINGs that never enter the final synthesis are graded by the session executor that produced the check line (see `framework/unit_validate_checklist.md` §Present Findings).
2. The check runs after existence validation (the final synthesis, when it runs) and before the cache write or final output, so a raised severity determines blocking status and cache content.

---

## 10. Unit-Validate Instantiation

Unit validate grades findings on the same P0-P3 scale. The scale meanings of §4 are fixed; this section instantiates them for spec documents. The harm a validate finding measures is one question: with the defect left in place, can the spec still be read with one meaning, executed deterministically, and invalidated reliably when its basis changes?

### 10.1 Blocking findings (P0/P1) — contradiction, undecidability, or missing current-scope decision

A finding is blocking when the spec cannot be trusted as the current shared truth:

1. Two authoritative statements conflict (narrative × promise, promise × item, item × item, evidence record × promise).
2. An acceptance item or promise references behavior, fields, error codes, or error semantics no section or promise defines.
3. An assertion is unfalsifiable — no pass_condition can reveal a broken implementation.
4. A decision needed for the current declared scope is missing without a stated boundary (design executability).
5. A traceability pin points at a block that does not carry the behavior — an item's `source` or a promise's `source` the judgment relies on.

P1 is the raising session's default for blocking findings; a P0 grade requires the §9 boundary check.

### 10.2 P2/P3 — non-blocking advisories

P2/P3 findings are non-blocking. They are listed in the Findings section with full blocks, recorded in the validate cache with the check key they were raised under, carried with that check's judgment across delta and repair runs (`framework/validation_cache.md` §Advisory carry), and re-judged only when their owning check re-runs. `gate-invalidate` never targets a P2/P3 finding.

A validate P3 states an objective, local, low-impact discrepancy reproducible from repository content; if no such fact can be stated, the item is a non-blocking advisory without a `fact_anchor` or is not reported.
