# Batch Gate Runs (`@all`)

`validate@all`, `revalidate@all`, `verify@all`, and `reverify@all` drive the normal quality gates over every applicable current-layer target without a per-target trigger. They add no gate semantics: each target still executes its existing full, delta, or repair protocol and writes its own cache. A target whose plan or checklist preflight rejects before a run starts, or whose run is rejected without a cache under the existing snapshot rules, writes no cache and enters the round's blocker path below. This file owns selection, round scheduling, the user-interaction boundary, and the batch-level re-check authorization.

Command packages: validate triggers use `framework/unit_validate_checklist.md` for units and `framework/rule_validate_checklist.md` for rules; verify triggers use `framework/unit_verify_checklist.md` and `framework/shared_judgments.md`; all triggers follow `framework/verification_scope.md` for target scope, coverage, and freshness.

## Target Selection

A target is one logical unit or rule resolved to its **current layer**: when a candidate file exists, the target is that candidate; when only a stable file exists, the target is that stable-only target. A candidate file hides the stable layer for the whole batch run — a target with a candidate file never runs its stable confirmation in an `@all` trigger. Rules have validate only; verify triggers ignore rules.

Read the gate's own status from `specflowctl fresh --scope all` and use the current-layer row. Selection depends only on that gate's status:

| Trigger | Selected current-layer targets | Execution |
|---|---|---|
| `validate@all` | validate status `MISSING` or `INVALID` on candidate units and rules, or on stable-only units and rules | Full `validate@{unit}` / `validate@{rule}` on the target layer (`target: stable` for a stable-only target) |
| `revalidate@all` | validate status `STALE` or `BLOCKED` on candidate units and rules, or on stable-only units and rules | Units run `revalidate@{unit}` (the planner derives delta, repair, or a full-scope plan); rules run full `validate@{rule}` (rules have no delta) |
| `verify@all` | verify status `MISSING` or `INVALID` on candidate units, or on stable-only units; rules excluded | Full `verify@{unit}` on the target layer |
| `reverify@all` | verify status `STALE` or `BLOCKED` on candidate units, or on stable-only units; rules excluded | Units run `reverify@{unit}` (the planner derives delta or repair); when the planner refuses the baseline and directs the full command, run full `verify@{unit}` within the same batch |

A `@all` trigger performs no target resolution and never selects a stable confirmation while the target has a candidate file. A target whose other gate is not fresh is still selected when its own gate matches the table. When no current-layer target matches, report that there is nothing to run and stop.

## Round Protocol

A batch run is a sequence of rounds. Every round has a read-only evaluation phase followed by a decision-and-fix phase. **No truth file is edited while any gate run is in flight.** This barrier is what makes concurrent runs safe: each target judges the same repository state, and a later target's report cannot be invalidated by an earlier fix from the same round.

### 1. Freeze and evaluate concurrently

Build the round's work set and execute every target's gate run using its existing checklist protocol: `gate-plan` before any executor reads input, reviewer missions and `gate-submit` until coverage is complete, any required final synthesis, then `gate-finalize`. The targets are independent runs:

- Each launched target has its own gate run and its own cache; planning, submission, and finalization use the tooling's repository lock for their short state transitions.
- Reviewer sessions execute concurrently; the coordinator runs the round's targets concurrently and launches independent sessions as soon as their inputs are ready.
- Concurrent verify runs over a shared public file coordinate through the existing shared-judgment task rules: a run reuses an accepted public task or waits for the assigned run.
- Do not edit specs, rules, evidence records, or code during this phase. Wait until every launched gate run in the round has finalized to a pass cache or a failure record and every round blocker is recorded before the next phase.

A target that cannot produce a pass cache or a failure record in this round is recorded as a **round blocker** with the tool's rejection output or snapshot status, instead of waiting for a cache that will not be written:

- A target whose `gate-plan` or checklist preflight rejects before a run exists — for example a candidate unit/rule mechanical pre-pass failure, a promise-model-invalid spec, an unusable declared surface, or a planner refusal that directs a full command which also rejects — has no cache and no report; its rejection output is its round blocker.
- A target whose open run is rejected or discarded without writing a cache under the existing snapshot rules follows that rule and is recorded as a round blocker with the rejection status.

Existing snapshot rules still apply to edits made outside the batch run while a run is open; the batch protocol adds no new drift rule and does not mask drift.

### 2. Present reports and collect decisions

After the evaluation phase is complete, present each target's report in the standard report format and each round blocker with the tool output or snapshot status that prevented its cache. Do not change the report contract or its `Next step` text; batch progress belongs outside the fenced report.

- **Round blockers:** present each blocker with its affected target, reason, and concrete required action. For a preflight rejection, collect the user's decision or fix approval one question at a time under the same rules as findings; the blocker is the target's decision item until resolved. For a snapshot rejection, follow the existing snapshot rule and carry the unresolved blocker to the next round's work set (see §4 item 3) without editing truth during evaluation. A blocker is never treated as a failure record.
- **Batch group** (where the target checklist defines one): ask once for the whole group, exactly as the standalone command does. Classification is presentation only, never authorization.
- **Decision group:** present one question at a time and wait for the user's answer; a blocking P0/P1 `needs_decision` finding stops the round's decision phase until answered. Rule validate findings stay flat (rules have no batch classification) and each needs the user's decision.
- **P2/P3 advisories:** present them with the findings, but they neither block nor trigger the fix loop. A target whose only findings are P2/P3 advisories completes the same way as a pass.
- **No early edits:** collect every confirmation and answer for the whole round before any fix is applied. Editing after the first answer would change the evidence behind another target's report while the user is still deciding on it.
- **User deferral:** the user may defer or stop a target. Make no change to it, leave any existing cache or failure record unchanged, exclude it from later rounds of this batch run, and report it in the final summary.

### 3. Apply approved fixes serially

Once the round's decisions are complete, apply all approved fixes one at a time, with no gate run executing concurrently. Follow each checklist's fix execution rules (resolve the finding's ground truth and reconcile every manifestation of the root cause).

- **Stable truth is never edited.** A stable-only target's own spec or rule content is reconciled only in a candidate round: after user confirmation run `specflowctl fork --unit <name>` or `specflowctl fork --rule <id>`. Never write the stable spec or rule directly, and do not apply a repair to the stable confirmation target itself — a stable-only FAIL reports drift and recommends forking, and the candidate gate run handles the repair under normal candidate rules.
- A target whose current-layer file set changes from stable-only to candidate through a fork remains an active target of the same batch run. Its next gate execution uses its candidate layer even when the new candidate's status is `MISSING`, which is outside the trigger's initial status class.
- Apply only fixes the user approved or chose through a decision answer. Never convert a declined or unanswered finding into an edit.
- A preflight-blocked target's approved fix is applied here like any other approved fix once every round decision is collected; never edit truth during the evaluation phase to clear a blocker.
- Record which targets had at least one approved change written; those targets need a re-check. A target with no applied change is not re-run automatically, except a target carrying an unresolved snapshot rejection from this round (§4 item 3).

### 4. Start the next round

After all approved fixes for the round are written, re-read `specflowctl fresh --scope all`. The next work set contains:

1. **Active targets needing a re-check** — targets with an approved change written in this round, including a target forked to candidate or a preflight-blocked target whose approved fix was written. They run the state-appropriate gate command (MISSING/INVALID full scope; STALE delta; failure record repair; the existing command rules decide, not the trigger name).
2. **Newly eligible targets** — current-layer targets that now match this trigger's selection row because an applied change updated their cache state, and that were not deferred or already covered by item 1. In particular, `revalidate@all` and `reverify@all` pick up targets whose caches became `STALE` because another target's fix changed a shared rule, provider promise, evidence record, or code file. For `validate@all` and `verify@all`, new `STALE` targets are not in the selection row.
3. **Unresolved snapshot-rejected targets** — targets carrying an unresolved snapshot rejection from the previous round and not deferred by the user. They re-run their state-appropriate gate command against the refreshed state (MISSING/INVALID full scope; STALE delta; failure record repair; the existing command rules decide, not the trigger name), so the existing snapshot rule's new `gate-plan` is applied without editing truth.

A target that passed an earlier round but becomes eligible again through another target's fix is included again. A target the user deferred stays excluded for the rest of this batch run. A target whose approved fix does not clear its preflight rejection is recorded as a round blocker again in the next round. There is no dependency ordering inside a round: the frozen-snapshot barrier plus next-round freshness re-selection provides correctness; dependency or rule changes can only add repair rounds.

Run the next round with the same four steps. Terminate the batch run when the next work set is empty.

## Automatic Re-check Authorization

A standalone `validate`, `revalidate`, `verify`, or `reverify` run leaves re-checking after a fix to a new user-triggered command. Inside an active `@all` batch run the rules are narrower and explicit:

- The user's `@all` trigger authorizes the round sequence.
- The user's approval of a fix (or answer to a decision finding that leads to an approved fix) authorizes the next round's automatic re-check of the targets whose changes were written.
- No fix is automatic and no unapproved change is written. Apart from re-planning a target under §4 item 3 after a snapshot rejection, no target with no applied change is re-checked merely because the round ran.
- When the batch run ends, the exception ends too. The next standalone fix-recheck cycle again waits for the user's trigger.

Batch reports keep the standalone `Next step` wording. Add a short batch progress line outside the report: the round number, the current target, and the remaining target counts. Decision progress follows the existing "finding n of N remaining" rule.

## Stable-Only Failures

Stable-only targets run confirmation checks and write only `target: stable` caches. They are never allowed to change stable content.

- A pass writes the confirmation cache and completes the target.
- On FAIL, present the retained P0/P1 findings and the blocked confirmation, report any drift, and recommend forking to reconcile in a candidate round (`specflowctl fork --unit <name>` / `--rule <id>`). Do not propose or apply a code or spec repair to the stable confirmation target. After user confirmation, fork the target to candidate; its candidate gate run executes in the next round under the normal candidate rules. A fork is never automatic.
- A stable-only rule validate FAIL follows the same rule: report the findings and recommend forking the rule (or reconciling the consumer binding); never edit the stable rule directly. After user confirmation, fork it, and its candidate round recovers with a full `validate@{rule}`.

## Final Report and Recovery

When the batch run ends, report:

- Every target selected during the run with its outcome (`pass`, `deferred`, still `BLOCKED` with the reason, or `preflight-blocked` / snapshot-rejected with the blocker's reason and concrete next action).
- Any current-layer target with an applicable gate still not `FRESH` after the final round — including a target whose gate became `STALE` outside this trigger's selection class — with a concrete next trigger suggestion. A `validate@all` or `verify@all` run does not absorb newly `STALE` targets from the other status class; report them instead. The batch flow never promotes automatically.

No batch state is stored. Gate caches and run state are the progress record:

- A failed target is already a failure record (`BLOCKED`); a changed target is `STALE`; a completed target is `FRESH`.
- A round blocker writes no cache; the target's prior freshness state remains unchanged, and the next matching `@all` trigger re-selects it and re-presents the blocker or rejection.
- After an interruption, run the `@all` trigger matching current statuses: never-run or `INVALID` targets are selected by `validate@all` / `verify@all`, while failure records and stale caches are selected by `revalidate@all` / `reverify@all`.
- An open gate run left by an interruption follows the existing `gate-status` and `gate-plan` recovery rules before starting its replacement. Unapplied answers are not persisted; the next run re-presents whatever is still unresolved.
