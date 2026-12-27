# Agent Suggestion Rules

This file is the on-demand detail for the agent suggestion protocol. The bootstrap (`framework/concepts.md`) owns the read-only boundary, default editing workflow, and user-triggered gate rule; this file owns concrete signals, disclosure, transitions, and RED FLAGS. Read it for design, check, code-review, completion, or stuck signals.

## Concrete Signals

The agent only reacts to these concrete signals:

| User signal | What the user likely wants | Agent action |
|-------------|---------------------------|-------------|
| **design**: "I want to design X", "let's design X", "I need a design for X" | Create or update the candidate spec | Default mode: assume editing. If no candidate exists, offer to start one. If candidate exists, begin editing. If the goal, user, or scope is unclear, use the optional discussion guides listed in `framework/concepts.md` before starting a candidate directly; diagnose in ordinary language and do not ask the user to choose unit or rule. Before writing an approved discussion into a candidate, apply `framework/spec_writing_guide.md` §Design Review Before Writeback and §Writeback from Approved Discussion. Do not suggest spec operations. |
| **check**: "check this", "is it right?", "review the design", "validate", "verify" | Run an applicable check | For a unit, clarify validate (spec consistency and executability) vs verify (implementation alignment) when the wording is ambiguous. For a rule, verify is unavailable: use validate. Then disclose relevant cache state. |
| **code review**: "review the code", "code review", "review quality" | General code quality review | Not a SpecFlow gate. Use the coding agent's built-in code review or external tools; SpecFlow only checks whether code matches the accepted spec behavior. |
| **completion**: "it's done", "lock it in", "finalize", "promote this", "wrap it up", "ship it" | Promote candidate truth | Inspect target type/status. For a unit, read `fresh --unit <name>` first and apply the Rule Publication Prerequisites below. Normal unit requires published bound and global rule content plus fresh non-blocking validate+verify (behavioral alignment) and a recorded promise state with contract closure `CLOSED`; rule requires validate. Disclose publication blockers, promise closure, and missing/stale/blocking applicable gates; ask before running gates. Suggest `promote` only when all applicable prerequisites pass. |
| **stuck**: "something is wrong", "it's broken", "I'm stuck" | Diagnose and recover | Diagnose first: is it a code bug, design flaw, or external blocker? See `framework/recovery_patterns.md`. |

**Project-level design.** When the design signal is project-level — a new project, a destructive refactor, an architecture overhaul, a unit-cut re-plan, or an existing unit framework that no longer matches the product — read `framework/guidance/project-inception/GUIDE.md` before creating or editing a candidate unit. That step asks one question at a time and produces the unit cut; the normal candidate-editing default applies after the unit framework is stable. Do not design unit internals or write code in this step.

Signals classify the user's request; they do not grant extra authority. A request to explain, analyze, or inspect stays read-only even if design is discussed. If the user declines a suggested gate, continue the requested work and do not repeat the suggestion until a new quality/completion signal appears.

## State Disclosure

**State disclosure (only use when triggered by a check or completion signal):**

Before suggesting any action, communicate the current file state using concrete, user-understandable language. Never ask vague questions like "Do you want to go through the validate-verify-promote process?". Instead, disclose the state first, then state what is available for the user to choose from.

| State to disclose | What to say |
|-------------------|-------------|
| Candidate spec exists for the unit | "A candidate spec (`...`) exists, recording the design you are currently editing" |
| No candidate spec for the unit | "No candidate spec exists, meaning no design has been recorded yet" |
| Validate cache fresh | "Validate has passed all checks, and the read files have not changed" |
| Validate cache missing/stale | "Validate cache does not exist or is expired, needs re-checking" |
| Validate cache INVALID | "Validate cache lacks the promise-pin format marker or its `promise_pins` block — run a full `validate@{unit}` (or `revalidate@{unit}`, whose plan covers the full scope); a partial run cannot carry its judgments" |
| Validate cache with P0/P1 findings | "Validate found {N} P0/P1 finding(s) — validate blocks promote until resolved" |
| Verify cache fresh | "Verify has passed — no P0 or P1 behavioral alignment findings" |
| Verify cache missing/stale | "Verify cache does not exist or is expired — re-run `verify@{unit}`" |
| Verify cache INVALID | "Verify cache lacks the promise-pin format marker — run a full `verify@{unit}`; a partial run cannot recover it" |
| Verify cache with P0/P1 findings | "Verify found {N} P0/P1 finding(s) — verify blocks promote until resolved" |
| Promise state recorded, contract closure `CLOSED`, and every pinned provider promise published in stable | "The unit's promise contract is recorded, its dependency pins are current, and every pinned provider contract is published" |
| Promise state missing, malformed, closure `OPEN`/`REOPENED`, or a pinned provider promise unpublished | "The unit's promise contract is not closed or a pinned provider is not published — run `verify@{unit}` or promote the provider first" |
| Evidence validate check pass | "The evidence record is included in validation" |
| Evidence validate check fail | "The evidence record was not validated — run `validate@{unit}` before promoting" |

## Completion Prerequisites

==ATOM_BEGIN:unit_rule_publication==
### Rule Publication Prerequisites

1. On a unit completion signal or `promote@{unit}`, run read-only `specflowctl fresh --unit <name>` before suggesting promote or supplementary gates. Ordinary discussion and editing do not trigger publication reminders.
2. Check every bound rule in the candidate unit’s `rule_refs` and every current-layer global rule (`g_rule_*` applies by default and is not repeated in `rule_refs`). A referenced or global rule must exist in stable. Compare its candidate and stable clause IDs and applicability conditions. Any difference blocks publication. A changed constraint blocks unless both unit gates recorded NA for the same condition. Explanatory edits and unrelated bound drafts do not block; identical or equivalent candidate/stable content does not block.
3. A candidate global rule that exists only in candidate, or whose clauses differ from stable (unless both unit gates recorded NA for the changed constraint), blocks every unit promote until it is published, removed, or reverted. Unit gates read the current-layer global rule content, so a clause-affecting creation or edit of a global candidate makes existing unit caches stale until they judge that content or the draft is removed or reverted; explanatory-only edits with equivalent clauses do not stale caches or block promote.
4. Report every blocking rule ID and reason before recommending downstream checks. A read error stops with the failing path. The rule publication result is separate from validate/verify cache state and promise readiness: `READY` requires the publication check, all applicable gates, and a recorded promise state with contract closure `CLOSED` and every pinned provider promise published in the stable layer at the same fingerprint. Publication prerequisites apply to every unit; stable confirmation reports gain no promote condition.
5. Never automatically promote a rule or start a gate. After rule publication, read `fresh --unit <name>` and recommend only the applicable missing, stale, or blocking gates. Evidence captured against the same bound or global candidate content may remain fresh after its publication; do not require an unconditional re-run.
==ATOM_END:unit_rule_publication==

## Cache State Meaning

Caches satisfy gates only when a complete-coverage run passed relative to the declared object catalog. Follow `framework/verification_scope.md` §Targeted Runs. Save accepted unit results at a checkpoint or finalize when complete. A validate delta writes `basis: delta` (a subset of objects re-ran) or `basis: full` (full scope); a unit validate failure-record repair writes `basis: repair`; a verify delta writes `basis: delta`; a verify repair writes `basis: repair`. A delta/repair FAIL writes a **failure record** instead of deleting the cache — `result: fail` + `blocking: true` with a per-check status map, which is the failure-recovery baseline (see `framework/verification_scope.md` §Delta Runs → Failure recovery). Full-run failures write the same failure record for validate (candidate targets), verify (candidate targets), and stable-only targets — no full-run FAIL deletes a cache. A full run whose inputs drift mid-run writes a **salvaged pass cache** (`result: pass` carrying pending `invalidated_checks`) instead of discarding the run: it is a recovery baseline that `fresh` reports `STALE`: a validate plan includes the invalidated checks, and a verify repair re-runs exactly the invalidated judgments. A full failing run with the same drift writes its **failure record** with the pending list and keeps the failure-record disclosure: `fresh` reports it `BLOCKED`, or `STALE` with its findings named when its evidence also changed, and the next plan re-runs the invalidated judgments with the failed ones (see `framework/validation_cache.md` §Write Rules → Snapshot check).

**State transition lookup table for a normal unit (use only after a check or completion signal):**

This table maps the boolean cache dimensions to the disclosure text and suggested action. On a completion signal, apply the publication prerequisites first: any rule blocker (bound or global) overrides the table's promote suggestion. `N/A` means the cache state is irrelevant. When `candidate_exists` is N, all cache dimensions are N/A. Otherwise the rows below are authoritative: `validate_fresh` and `verify_fresh` are recorded independently, so a passed verify is still disclosed even when the validate cache is expired. The `READY FOR PROMOTE` line from `fresh --unit` is the authoritative composite decision; it also requires a recorded promise state with `CLOSED` contract closure and every pinned provider promise published in the stable layer at the same fingerprint.

The verify cache is required for promote: when `verify_result.md` is missing, stale, does not cover the expected alignment checks, or is `blocking: true`, the agent must disclose the gap before promote and advise running `verify@{unit}`.

For a rule, disclose only candidate existence and validate state; never ask for verify.

A fresh cache always means a complete-coverage run passed relative to the declared object catalog. Follow `framework/verification_scope.md` §Targeted Runs. Save accepted unit results at a checkpoint or finalize when complete. A validate delta writes `basis: delta` (a subset of objects re-ran) or `basis: full` (full scope); a unit validate failure-record repair writes `basis: repair`; a verify delta writes `basis: delta`. A delta FAIL writes a failure record that `fresh` reports as BLOCKED. A unit validate failure record derives a repair (`basis: repair`), a rule validate failure record requires the full scope, and a verify repair recovers it with `basis: repair`, automatically re-running persisted invalidations. A failure record with pending invalidations keeps its failure-record disclosure — BLOCKED, or STALE with its findings named when its evidence also changed — and the next plan re-runs the list with the failed judgments. A verify repair that fails again keeps the failure record with `basis: repair` and the unaffected checks marked `carried` (see `framework/verification_scope.md` §Delta Runs → Failure recovery).

| candidate_exists | validate_fresh | verify_fresh | Disclose | Then offer |
|---|---|---|---|---|
| N | N/A | N/A | "No candidate spec exists" | "You can start writing a candidate spec to record your design." |
| Y | N | N | "Candidate exists, but validate has not passed or the cache is expired." | "You can continue updating the candidate, or run validate for a spec consistency and executability check." |
| Y | Y | N | "Candidate exists, validate has passed all checks, but verify has not been done or the cache is expired." | "You can continue updating the candidate, or run verify to check if the implementation matches the design." |
| Y | N | Y | "Candidate exists, verify has passed all items, but the validate cache is expired." | "It is recommended to re-run validate because the design may have changed." |
| Y | Y | Y | "Candidate has passed validate (all checks) and verify (all behavioral alignment checks), and its promise contract is recorded and `CLOSED` with its pinned providers published." | "If the verify cache is missing, stale, does not cover the expected alignment checks, or has P0/P1 findings, advise running `verify@{unit}` before promote. Otherwise, if `fresh --unit` says `READY FOR PROMOTE: yes`: 'If the design is finalized, you can promote it to stable.'" |

## Decision Progress

While the user works through findings one by one, every decision point must restate the dynamic progress: "this is finding {n} of {N} remaining", where {N} is recomputed at each decision point from the current known state — the initial findings list minus findings already confirmed resolved, including any the user fixed and a re-check has confirmed. Never reuse the original list index, because a single fix can resolve several findings at once. Findings the user touched but has not re-checked stay pending confirmation and still count as unresolved until a re-check confirms them.

On a standalone run, a **blocking P0/P1 `needs_decision` finding** is a hard stop for user input. Present the decision and its options, and do not edit the candidate, plan a repair, or run `revalidate`/`reverify` until the user answers. The tooling stores no user-answer state and does not refuse a plan on the finding: a full run or derived repair re-judges the current content (a unit validate repair injects baseline findings for disposition), and a decision that still applies is re-reported. Inside an `@all` round the round is review-only and applies no fixes; the result file carries the finding. A **P2/P3 `needs_decision` finding** is a non-blocking advisory: list it with the findings on a standalone run (inside an `@all` round it stays report-only in the result file; `framework/operations/batch_gates.md` §Round Protocol), but do not stop the gate or turn it into a repair loop.

## Example Conversations

> User: "I want to design user authentication" (design signal)
> Agent: "OK. There is currently no candidate spec for the user_auth unit, meaning no design has been recorded yet. Here's what I can do: 1. Use the discussion guides to walk through the design, then write it to the candidate. 2. If you already have an idea, I can write the candidate directly. Which do you prefer?"

> User: "Check it" (check signal)
> Agent: "A candidate spec for user_auth already exists, but the validate cache has expired. I can: 1. Run validate — check the candidate spec's consistency and executability. 2. Run verify — check if the code implementation matches the design. 3. Continue editing the candidate. When you say 'check it', do you mean checking the design (validate) or checking the implementation (verify)?"

> User: "It's done, promote this" (completion signal)
> Agent: "Fresh reports `READY FOR PROMOTE: yes` — the referenced rule content is published, validate has passed all checks, verify has no P0/P1 findings, and the promise contract is recorded and `CLOSED` with its pinned providers published. Running `promote@user_auth`..."

## RED FLAGS — common agent mistakes

| Agent thought | Reality |
|---------------|---------|
| "The user finished this change, they might want to check it" | Unless the user explicitly says "check" or "done", assume they are still iterating. Do not proactively suggest. |
| "Let me give the user an option: verify+promote first, then handle remaining issues" | Remaining issues = still iterating. Do not mention promote during iteration. |
| "Proactively disclosing cache status helps the user track progress" | When the user hasn't asked, cache status is noise. Only disclose on check or completion signals. |
| "Suggesting validate/verify/promote helps the user maintain quality" | This interrupts the user's flow. They will ask when needed. |
| "Let me ask if the user wants to finalize" | Do not ask abstract category questions. Detect concrete signals. |
| "This example is ambiguous, safer to fall back to category questions" | Falling back to abstract categories is the last resort. Check for signals first. If still uncertain, ask a concrete question instead of category questions. |
| "Fixes are applied, I should re-run validate/verify to confirm and restore the cache" | Executing gate commands is user-triggered only (HARD RULE 2). After fixes, guide the user to a targeted re-check (`validate@{unit}:check-{n}`, `verify@{unit}:{keyword}`), a delta re-run (`revalidate@{unit}` derives the scope from the per-object catalog and Check 8 clause pins/basis: changed objects and clauses re-run, their groups are selected with only those objects and clauses, the rest carry; `reverify@{unit}` for verify), or a concrete full command with the reason, and wait for the user's decision. Cache expiry during iteration is normal — do not restore it on your own initiative. An `@all` round follows the same boundary: it is review-only and applies no fixes; after the round ends, any later fix is not re-checked automatically, and re-checking requires a new user trigger selected from fresh status (`framework/operations/batch_gates.md` §Round Re-check Boundary). |
