# Promote Workflow

## Overview

When an agent executes `promote@{unit}`, it follows the 4 steps defined here. The trigger route in `framework/concepts.md` loads this file at promote time, not proactively.

## Execution Rules

- **Subagent permissions before promote:** may inspect file content. Must NOT modify files before `specflowctl promote` runs.
- **Subagent permissions after promote:** must NOT modify files.
- Steps 1-3 report **PASS** or **FAIL** with a reason; Step 4 reports the consumer-impact and freshness-review result defined in its output line and procedure.
- Resolution types:
  - **actionable** — A concrete repair can be made.
  - **needs_decision** — Requires user input (unclear intent, external dependency). Stop and ask.

## Output Format

```
Promote result: PASS | FAIL
1. Rule publication and agent pre-check: PASS | FAIL — reason
2. Body path check: PASS | FAIL — reason
3. specflowctl promote: PASS | FAIL — reason
4. Consumer impact after PASS: affected units and layers, gate statuses and cleanup decisions, or none
Summary: ...
```

---

## Step 1 — Rule publication and agent pre-check

**Purpose:** Check direct rule publication and report the applicable gate state before invoking promote.

==ATOM_BEGIN:unit_rule_publication==
### Rule Publication Prerequisites

1. On a unit completion signal or `promote@{unit}`, run read-only `specflowctl fresh --unit <name>` before suggesting promote or supplementary gates. Ordinary discussion and editing do not trigger publication reminders.
2. Check every bound rule in the candidate unit’s `rule_refs` and every current-layer global rule (`g_rule_*` applies by default and is not repeated in `rule_refs`). A referenced or global rule must exist in stable. Compare its candidate and stable clause IDs and applicability conditions. Any difference blocks publication. A changed constraint blocks unless both unit gates recorded NA for the same condition. Explanatory edits and unrelated bound drafts do not block; identical or equivalent candidate/stable content does not block.
3. A candidate global rule that exists only in candidate, or whose clauses differ from stable (unless both unit gates recorded NA for the changed constraint), blocks every unit promote until it is published, removed, or reverted. Unit gates read the current-layer global rule content, so a clause-affecting creation or edit of a global candidate makes existing unit caches stale until they judge that content or the draft is removed or reverted; explanatory-only edits with equivalent clauses do not stale caches or block promote.
4. Report every blocking rule ID and reason before recommending downstream checks. A read error stops with the failing path. The rule publication result is separate from validate/verify cache state and promise readiness: `READY` requires the publication check, all applicable gates, and a recorded promise state with contract closure `CLOSED` and every pinned provider promise published in the stable layer at the same fingerprint. Publication prerequisites apply to every unit; stable confirmation reports gain no promote condition.
5. Never automatically promote a rule or start a gate. After rule publication, read `fresh --unit <name>` and recommend only the applicable missing, stale, or blocking gates. Evidence captured against the same bound or global candidate content may remain fresh after its publication; do not require an unconditional re-run.
==ATOM_END:unit_rule_publication==

**Execution steps:**

1. Run `specflowctl fresh --unit <name>` and apply the publication prerequisites above. Stop on publication blockers or read errors; report applicable gate gaps without starting gates automatically. A missing or stale `promise_state_candidate.yaml` is a promote blocker: tell the user that `verify@{unit}` must run to record it; do not start the gate.
2. **Unit-reference check:** read the candidate spec's promise `depends_on` providers. A provider promise that is missing from the stable layer, or whose stable fingerprint differs from the candidate pin, is refused as an unpublished contract change; the provider unit must be promoted first. Report such refs before running promote.
3. **Optional non-runnable review:**
   - Read the candidate spec at `docs/specs/units/candidate/unit_{name}.md`
   - Scan acceptance items for `runnable: no`
   - For each item found, assess:
     - Is `not_runnable_reason` present and substantive?
     - Is there a credible path or timeline for flipping to `yes`?
     - If the same item was already non-runnable in the stable predecessor (check git history for the previous stable spec), flag it as a concern — it has persisted across promote cycles
   - Report findings to the user

**PASS:** Rule publication prerequisites pass; applicable gate state is reported. The optional reviews may be skipped.
**FAIL:** Rule publication is blocked or a prerequisite input cannot be read. Report the rule IDs/reasons or failing path and stop before Step 3. No Spec or cache repair occurs in this workflow.

**Concern:** One or more non-runnable items persist from the previous stable spec; user attention recommended before promote

---

## Step 2 — Body path pre-check

**Purpose:** Find candidate-layer paths that would become invalid or point to the wrong design after publication.

**Execution steps:**

1. Read the candidate spec at `docs/specs/units/candidate/unit_{name}.md`
2. Parse the YAML frontmatter (`---...---`) to identify frontmatter boundaries
3. Search the full file content for all occurrences of:
   - `docs/specs/units/candidate/` (absolute form)
   - `candidate/` relative form with spec naming (e.g. `candidate/evidence/unit_{name}.md`, `candidate/unit_{name}.md`)
4. For each occurrence, classify it **by location** — the location decides whether human judgment is needed at all, and `framework/spec_writing_guide.md` §12 owns which field may reference a spec document by path:
   - **Structured field path** — the occurrence sits inside a structured field value (a declaration field, frontmatter or item), as opposed to the narrative reference below — prose, an acceptance item `description`, or another free-text field. A declaration can never carry the ordinary-language meaning a narrative reference might, so its reparation is deterministic → `actionable`. `affects.evidence_files` may reference a spec document, so a candidate-layer spec path there must become the stable layer path (§12); every other structured field takes implementation code paths or bare names (§3, §5, §7), so a spec-document path there is malformed in any layer, and `specflowctl validate` already rejects it (Check 3 for the two code-surface fields, Check 4 for the frontmatter reference fields, the mechanical Body layer-path check for a candidate-layer path anywhere).
   - **Narrative reference** — Appears in prose, acceptance item `description`, or other free-text fields. May be semantically meaningful (e.g. "in the candidate phase...") — needs human judgment. Note: `validate` rejects such references at validate time (the mechanical Body layer-path check); if one reaches this step, the spec likely predates the rule or bypassed validate.
5. Report findings:
   - List each matched line with line number and surrounding context
   - Tag each match as `[structured]` or `[narrative]`
   - For structured matches, suggest the field's legal value — the stable layer path for `affects.evidence_files`, or the field's non-path form for the rest

**PASS:** No candidate-layer path references found in the file content.

**FAIL (actionable):** One or more structured field paths found. Report exact line numbers and matched paths. Inform the user and recommend editing the candidate spec to the field's legal value — replace `candidate/` with `stable/` for `affects.evidence_files`, or use the field's non-path form for the rest — before re-running promote. The agent must NOT modify files during the promote workflow.

**FAIL (needs_decision):** Narrative references found. These require user judgment — report each occurrence and ask the user whether each should be updated. Do not proceed to Step 3 until resolved.

---

## Step 3 — Run specflowctl promote

**Purpose:** The CLI performs candidate-to-stable publication as a **mirror**: for the target unit, the stable file set becomes the candidate file set. Deleting a candidate file is how the round retires an evidence record; retiring a whole unit or rule is deleting its files. Because the mirror infers deletion from the candidate's file set, promote deletes a stable evidence record only when the caller declares it with `--drop-evidence`; an undeclared missing record fails closed. There is no separate removal command or workflow.

**Execution steps:**

1. Run `specflowctl promote --unit <name>` from the repository root
2. The CLI independently checks:
   0. Rule publication — before any cache check, inspect the candidate unit's direct `rule_refs` and every current-layer global rule using the same read-only check as `fresh`. Reject missing/unpublished rule files, candidate-only rules, and bound or global candidate/stable content differences. The internal promote operation repeats this check before any write, so direct callers cannot bypass it.
   a. Validate cache — reads `docs/specs/meta/validation/unit/{name}/validate_result.md`. If missing, stale (recorded content changed), or INVALID (missing the promise-pin format marker or, for a passing validate cache, its `promise_pins` block), rejects promote with guidance to re-run the full `validate`; an INVALID cache cannot be carried by a partial run, and its recovery is the full-scope validate plan (`validate@` or the full-scope `revalidate@`). The validate cache must have `result: pass` — a failure record (`result: fail` + `blocking: true`, written by a candidate full-run FAIL or by a delta-run's FAIL) is rejected as BLOCKED with guidance to resolve the findings.
   b. Verify cache — reads `docs/specs/meta/validation/unit/{name}/verify_result.md`. Must exist, mode must be `full`, must record a check for every expected alignment key, must not be `blocking: true`, and every conclusion's recorded evidence pins must still hold (verify freshness is conclusion-bound — see `framework/validation_cache.md` §Conclusion-bound verify freshness). If missing: "Verify not completed. Run `verify@{unit}` first." If mode is not `full`: "verify cache mode is %q, expected 'full' — run `verify@{unit}` before promoting." If the cache does not cover the expected alignment checks: "verify cache does not cover the expected alignment checks — missing key(s): ... Run `verify@{unit}` again." If invalid (missing the promise-pin format marker): "Verify cache lacks the promise-pin format marker — run the full `verify@{unit}`." If stale: "Verify cache is stale. Run `verify@{unit}` again." If blocking: "Verify found P0/P1 finding(s). Resolve before promoting." The `blocking` field follows `framework/validation_cache.md` §Format: a failure record must declare `blocking: true`; a pass cache may omit it (absent = not blocking) and must not declare `blocking: true`. A failure record missing `blocking`, an invalid `result` value, or a conflicting declaration fails closed and rejects promote. A pass cache with P2/P3 severity counts (non-blocking pending items) passes.
   c. Evidence cache — reads the validate cache and verifies the candidate evidence record, when present, is listed in the validate cache's file list. If the record is missing, rejects promote with guidance to re-run `validate@{unit}`.
   c2. Promise state — the unit must have a current `promise_state_candidate.yaml`; a missing, stale, or inconsistent record rejects promote with guidance to run `verify@{unit}`. Every pinned provider promise must already exist in the stable layer at the same fingerprint; a candidate-only or changed provider rejects with guidance to promote the provider first. Promote stages the stable record in the same publication transaction as the spec.
   d. All required cache checks pass → repeat the complete mechanical pre-pass from `specflowctl validate candidate --unit <name>` before any write (FAIL blocks publication, warnings are advisory) + reference publication check (bound `rule_refs` and every current-layer global rule are checked: candidate-only rules and clause-differing candidates are rejected with "promote it first" guidance, unchanged or explanatory-equivalent candidates pass, and a referenced rule at a nonexistent file is rejected with "does not exist in stable or candidate" guidance) + evidence-record destination ownership preflight + mirror the candidate file set into stable: copy the candidate main spec and evidence record and delete the stable-owned evidence record the candidate round dropped, then remove the candidate files. A dropped stable evidence record must be declared with `--drop-evidence`; an undeclared missing record, or a declaration that matches no missing record, fails closed before any write and lists the concrete file. Before any write, an existing evidence-record destination must declare this unit as its owner under the deterministic filename/frontmatter rule. A foreign owner or unreadable/missing/inconsistent ownership rejects the operation with the destination path; main specs, evidence records, candidates, caches and baselines remain unchanged.

**Check scope:** publication plus steps a–d are artifact-level checks (published rule content, cache presence, freshness, format, coverage). The CLI does not verify who executed the validate or verify runs — execution shape (session independence, read-only capability) is a runtime property declared by the workflow, not observable from the cache (see `framework/verification_scope.md` §Guarantee Boundary).

3. The CLI automatically:
   - Copies candidate content to stable verbatim (the layer is encoded by the file path — no frontmatter field is transformed, so promoted content is byte-identical and dependents that pinned the same contract retain that pin)
   - Deletes the stable-owned evidence record the candidate round no longer carries (declared with `--drop-evidence`), in the same transaction, so stable mirrors candidate; the deletion is reported as `Removed stale stable evidence record: ...`, and a commit failure rolls it back together with the copies
   - The evidence record keeps its deterministic name across layers
   - Rewrites the candidate-layer gate caches into stable confirmation caches (`target: candidate` → `target: stable`, physical paths rewritten from `docs/specs/units/candidate/` to `docs/specs/units/stable/`). The rewritten caches become the delta-recovery baseline: `fresh@stable` reports them, `re*` restores a stale one, and `fork` inherits them into the next round. See `framework/validation_cache.md` §Cache lifecycle.

**PASS:** `specflowctl promote --unit <name>` exits with code 0, stable mirrors candidate (copies committed and dropped stable evidence records removed) and candidate cleaned up
**FAIL:** CLI returns non-zero exit — report the concrete prerequisite, gate, or format failure. For an unpublished rule, report which rule must be promoted first; for a cache gap, recommend only the applicable check. Do not prescribe a gate re-run for a rule publication blocker alone.

## Step 4 — Check consumer impact after publication

1. Read the CLI's promise impact report. The tool compares the promoted promises with their prior stable fingerprints. For each changed or removed promise it checks candidate and stable independently: each layer's consumers are selected from that layer's `depends_on` declarations, and that layer's validate `promise_pins` and verify promise state are checked for the prior fingerprint. The same consumer unit can appear in both layers. A first publication or a narrative-only change replaces no contract. The separate stable confirmation summary cannot establish whether a candidate is affected.
2. For an affected consumer, run `framework/governance/impact_sync.md` under Trigger 1. If the CLI reports uncertain consumer impact, use Trigger 3. Check the declared edges with `specflowctl deps --unit <name>`. Report the affected candidate and stable sets and their reasons. If neither trigger applies and no unresolved boundary changed, report no consumer impact.
3. When `freshness_review_required` is true, complete the caller's read-only Freshness Review with `specflowctl fresh --scope all`. Match by unit and layer. Report the gate blocking each affected layer or its cleanup allowance. Leave the publication result intact. Do not launch gates, edit consumers or delete their state.

---

## Truth Semantics

Promote records reconciled design as accepted truth. After promote, candidate is removed and stable becomes the sole recorded reference; git history preserves the superseded stable content. Removing candidate files keeps file existence unambiguous. The candidate's local gate-run state is swept with it (see `framework/validation_cache.md` §Run lifecycle). A new editing round starts with the fork prerequisite in `framework/concepts.md` §Default Editing Workflow.


Shared implementation files may be associated with multiple units. Verify reuses immutable judgment records when their recorded dependencies still hold; related stable acceptance requirements must remain aligned before promote. See `framework/shared_judgments.md` for records, delta invalidation and protocol binding.
