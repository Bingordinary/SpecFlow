# Batch Gate Runs (`@all`)

`validate@all`, `revalidate@all`, `verify@all`, and `reverify@all` drive the normal quality gates over every applicable current-layer target without a per-target trigger. They add no gate semantics: each target still executes its existing full, delta, or repair protocol and writes its own cache. A target whose plan or checklist preflight rejects before a run starts, or whose run is rejected without a cache under the existing snapshot rules, writes no cache and enters the round's blocker path below. This file owns selection, the single-round protocol, the user-interaction boundary, and the round's re-check boundary.

A `@all` trigger executes exactly one round over every selected current-layer target: concurrent evaluation against one frozen state, presentation of the round's reports and collection of the user's decisions, then serial application of approved fixes. The trigger ends after that round. A later round never starts automatically; it requires a new user-triggered command selected from fresh status, and the user may start it in a new conversation or after compacting the conversation history.

Command packages: validate triggers use `framework/unit_validate_checklist.md` for units and `framework/rule_validate_checklist.md` for rules; verify triggers use `framework/unit_verify_checklist.md` and `framework/shared_judgments.md`; all triggers follow `framework/verification_scope.md` for target scope, coverage, and freshness.

## Target Selection

A target is one logical unit or rule resolved to its **current layer**: when a candidate file exists, the target is that candidate; when only a stable file exists, the target is that stable-only target. A candidate file hides the stable layer for the whole round — a target with a candidate file never runs its stable confirmation in an `@all` trigger. Rules have validate only; verify triggers ignore rules.

Read the gate's own status from `specflowctl fresh --scope all` and use the current-layer row. Selection depends only on that gate's status:

| Trigger | Selected current-layer targets | Execution |
|---|---|---|
| `validate@all` | validate status `MISSING` or `INVALID` on candidate units and rules, or on stable-only units and rules | Full `validate@{unit}` / `validate@{rule}` on the target layer (`target: stable` for a stable-only target) |
| `revalidate@all` | validate status `STALE` or `BLOCKED` on candidate units and rules, or on stable-only units and rules | Units run `revalidate@{unit}` (the planner derives delta, repair, or a full-scope plan); rules run full `validate@{rule}` (rules have no delta) |
| `verify@all` | verify status `MISSING` or `INVALID` on candidate units, or on stable-only units; rules excluded | Full `verify@{unit}` on the target layer |
| `reverify@all` | verify status `STALE` or `BLOCKED` on candidate units, or on stable-only units; rules excluded | Units run `reverify@{unit}` (the planner derives delta or repair); when the planner refuses the baseline and directs the full command, run full `verify@{unit}` within the same round |

A `@all` trigger performs no target resolution and never selects a stable confirmation while the target has a candidate file. A target whose other gate is not fresh is still selected when its own gate matches the table. When no current-layer target matches, report that there is nothing to run and stop.

## Round Protocol

A round has a read-only evaluation phase followed by a decision-and-fix phase. **No truth file is edited while any gate run is in flight.** This barrier is what makes concurrent runs safe: each target judges the same repository state, and a later target's report cannot be invalidated by an earlier fix from the same round. A `@all` trigger runs one such round and then ends.

### 1. Freeze and evaluate concurrently

Build the round's work set and execute every target's gate run using its existing checklist protocol: `gate-plan` before any executor reads input, reviewer missions and `gate-submit` until coverage is complete, any required final synthesis, then `gate-finalize`. The targets are independent runs:

- Each launched target has its own gate run and its own cache; planning, submission, and finalization use the tooling's repository lock for their short state transitions.
- Reviewer sessions execute concurrently; the coordinator runs the round's targets concurrently and launches independent sessions as soon as their inputs are ready.
- Concurrent verify runs over a shared public file coordinate through the existing shared-judgment task rules: a run reuses an accepted public task or waits for the assigned run.
- Do not edit specs, rules, evidence records, or code during this phase. Wait until every launched gate run in the round has finalized to a pass cache or a failure record and every round blocker is recorded before the next phase.

A target that cannot produce a pass cache or a failure record in this round is recorded as a **round blocker** with the tool's rejection output or snapshot status, instead of waiting for a cache that will not be written:

- A target whose `gate-plan` or checklist preflight rejects before a run exists — for example a candidate unit/rule mechanical pre-pass failure, a promise-model-invalid spec, an unusable declared surface, or a planner refusal that directs a full command which also rejects — has no cache and no report; its rejection output is its round blocker.
- A target whose open run is rejected or discarded without writing a cache under the existing snapshot rules follows that rule and is recorded as a round blocker with the rejection status.

Existing snapshot rules still apply to edits made outside the round while a gate run is open; the batch protocol adds no new drift rule and does not mask drift.

### 2. Present reports and collect decisions

After the evaluation phase is complete, present the round-level summary first, then each target's report in the standard report format and each round blocker with the tool output or snapshot status that prevented its cache. Do not change the report contract or its `Next step` text; batch progress belongs outside the fenced report.

**Round summary format.** The summary is outside the per-target fenced reports. Its numbers are copied from the finalized report headers (`Key counts`, `Resolution counts`), never re-derived. The table carries counts and next-action status only; full finding blocks follow below the table, each explicitly labeled `(actionable)` or `(needs_decision)`, and the per-target standard fenced reports follow as audit.

```text
ROUND SUMMARY — revalidate@all (2026-12-24)
Selected: 4 · pass: 1 · fail: 2 · round blockers: 1 · deferred: 0

| Target | Layer / Mode | Result | Findings | Actionable | Needs decision | Next action |
|---|---|---|---|---|---|---|
| knowledge_retrieval | candidate / delta | PASS | 0 | 0 | 0 | — |
| researcher | candidate / delta | FAIL | 1 | 1 | 0 | approval needed |
| deployment_config | candidate / repair | FAIL | 1 | 1 | 0 | approval needed |
| external_api | candidate / delta | BLOCKED | — | — | — | blocker |

Round blockers:
  B1. <target> — <tool rejection / snapshot status>; required action: <...>

Findings:
  A1. [P1] researcher · <finding id> · Check 7 (actionable)
      problem: ...
      evidence:
        - ...
      impact: ...
      fix: ...
  D1. [P1] <target> · <finding id> · Check N (needs_decision)
      problem: ...
      evidence:
        - ...
      impact: ...
      decision: ...
      options:
        - ...
```

**Round summary rules:**

- One row per selected target, PASS targets included. `Findings`, `Actionable`, and `Needs decision` are counts copied from that target's finalized report header; a round-blocker target has no report, so its `Result` cell is `BLOCKED`, its count cells are `—`, and its `Next action` is `blocker`. `Next action` is status only: `—` for a pass (including advisories only), `approval needed` when the target failed with actionable findings awaiting approval, `decision needed` when a blocking needs_decision finding awaits an answer, `blocker` when a round blocker applies, `deferred` after the user defers.
- Round blockers are listed under `Round blockers:` as `B{n}`; omit the section when there are none.
- `Findings:` lists the full finding blocks numbered to match the counts above: `A{n}` for actionable findings and `D{n}` for needs_decision findings, each carrying the report's own resolution label and its full block fields. A report's `Needs decision: 0` never hides an actionable fix: actionable findings are concrete fixes awaiting approval, distinct from needs_decision findings that require a design decision.
- Decision questions are asked one at a time in listed order (the batch group is asked once per target). Per-target standard fenced reports follow the summary and finding blocks as audit.

- **Round blockers:** present each blocker with its affected target, reason, and concrete required action. For a preflight rejection, collect the user's decision or fix approval one question at a time under the same rules as findings; the blocker is the target's decision item until resolved. For a snapshot rejection, follow the existing snapshot rule and report the unresolved blocker in the final summary with its rejection status and concrete next action; do not edit truth during evaluation. A blocker is never treated as a failure record.
- **Batch group** (where the target checklist defines one): ask once for the whole group, exactly as the standalone command does. Classification is presentation only, never authorization.
- **Individual group** (where the target checklist defines one): present one question at a time and wait for the user's answer; a blocking P0/P1 `needs_decision` finding stops the round's decision phase until answered.
- **Flat findings:** when the target checklist defines no batch classification (rule validate) or grouping is inactive or no finding qualifies for the batch group, findings are presented flat with no group heading; present each finding's confirmation one at a time and wait for the user's answer. A blocking P0/P1 `needs_decision` finding stops the round's decision phase until answered.
- **P2/P3 advisories:** present them with the findings, but they neither block nor trigger the fix loop. A target whose only findings are P2/P3 advisories completes the same way as a pass.
- **No early edits:** collect every confirmation and answer for the whole round before any fix is applied. Editing after the first answer would change the evidence behind another target's report while the user is still deciding on it.
- **User deferral:** the user may defer or stop a target. Make no change to it, leave any existing cache or failure record unchanged, and report it in the final summary. Deferral applies only to the current round; no batch state is stored, so a later user-triggered round selects targets from fresh status.

### 3. Apply approved fixes serially

Once the round's decisions are complete, apply all approved fixes one at a time, with no gate run executing concurrently. Follow each checklist's fix execution rules (resolve the finding's ground truth and reconcile every manifestation of the root cause).

- **Stable truth is never edited.** A stable-only target's own spec or rule content is reconciled only in a candidate round: after user confirmation run `specflowctl fork --unit <name>` or `specflowctl fork --rule <id>`. Never write the stable spec or rule directly, and do not apply a repair to the stable confirmation target itself — a stable-only FAIL reports drift and recommends forking, and the candidate gate run handles the repair under normal candidate rules.
- A stable-only target that is forked to candidate during this phase is not re-checked in this round. Its candidate layer is eligible for the next user-triggered round according to its `fresh --scope all` status and runs under normal candidate rules.
- Apply only fixes the user approved or chose through a decision answer. Never convert a declined or unanswered finding into an edit.
- A preflight-blocked target's approved fix is applied here like any other approved fix once every round decision is collected; never edit truth during the evaluation phase to clear a blocker.
- Record which targets had at least one approved change written so the final summary can name them as needing a re-check and give the concrete next trigger. Recording a changed target does not start a re-check.

### 4. End the round

After all approved fixes for the round are written, the round ends. Do not begin another evaluation round, do not re-run any changed target, and do not present a new round's reports automatically.

Read `specflowctl fresh --scope all` for the final report and next-trigger suggestions. Targets needing a re-check are selected only by the user's next matching trigger:

- validate `MISSING` or `INVALID`, or verify `MISSING` or `INVALID` — `validate@all` / `verify@all`;
- validate `STALE` or `BLOCKED`, or verify `STALE` or `BLOCKED` — `revalidate@all` / `reverify@all`;
- preflight- or snapshot-rejected targets — the concrete next action from their rejection output, selected by the matching trigger from fresh status.

A `validate@all` or `verify@all` round does not absorb targets whose gate became `STALE` from another status class; report them with the matching `revalidate@all` / `reverify@all` suggestion instead. There is no dependency ordering inside a round: the frozen-snapshot barrier prevents same-round invalidation, and the next user-triggered round re-selects from fresh status, so dependency or rule changes appear as re-check work for that next round.

## Round Re-check Boundary

A standalone `validate`, `revalidate`, `verify`, or `reverify` run leaves re-checking after a fix to a new user-triggered command. A `@all` trigger follows the same re-check boundary:

- The user's `@all` trigger authorizes only the current round: evaluation of the selected current-layer targets, collection of decisions, and application of approved fixes.
- Approval of a fix (or answer to a decision finding that leads to an approved fix) authorizes writing that approved change only. It never authorizes a re-check or a next round, including for a target whose change was written or for another target whose gate became `STALE` because of it.
- No fix is automatic and no unapproved change is written.
- After the round ends, the next round starts only from a new user trigger selected from fresh status. The user may start it in a new conversation or after compacting the conversation history; the framework stores no batch or round state.
- When the round ends, nothing runs in the background and no target is re-checked merely because a round ran.

## Stable-Only Failures

Stable-only targets run confirmation checks and write only `target: stable` caches. They are never allowed to change stable content.

- A pass writes the confirmation cache and completes the target.
- On FAIL, present the retained P0/P1 findings and the blocked confirmation, report any drift, and recommend forking to reconcile in a candidate round (`specflowctl fork --unit <name>` / `--rule <id>`). Do not propose or apply a code or spec repair to the stable confirmation target. After user confirmation, fork the target to candidate; the candidate gate run is not started in this round and never starts automatically — the next user trigger selects the candidate layer and runs its state-appropriate gate command under normal candidate rules. A fork is never automatic.
- A stable-only rule validate FAIL follows the same rule: report the findings and recommend forking the rule (or reconciling the consumer binding); never edit the stable rule directly. After user confirmation, fork it; its candidate gate run recovers with a full `validate@{rule}` under the next user trigger, not automatically in this round.

## Final Report and Recovery

When the round ends, report using the fixed round-end result format:

```text
ROUND RESULT — revalidate@all (2026-12-24)
Selected: 4

| Target | Outcome |
|---|---|
| knowledge_retrieval | pass |
| researcher | fixes applied (pending re-check) |
| deployment_config | deferred |
| external_api | preflight-blocked |

Remaining non-FRESH targets:
  - researcher — validate STALE: revalidate@all
  - deployment_config — validate BLOCKED: revalidate@all
```

- `Selected` is the number of targets selected during the round, with one table row per selected target.
- `Outcome` is one of `pass`, `fixes applied (pending re-check)`, `deferred`, `forked to candidate — pending next round`, `still BLOCKED — <reason>`, `preflight-blocked`, or `snapshot-rejected`; a blocker outcome carries the blocker's reason and concrete next action.
- `Remaining non-FRESH targets` lists every current-layer target with an applicable gate still not `FRESH` after the round — including a target whose approved fix was written, a target forked to candidate, a target whose gate became `STALE` through another target's change, and a target outside this trigger's status class — with a concrete next trigger suggestion, or `none` when empty. A `validate@all` or `verify@all` round does not absorb newly `STALE` targets from the other status class; report them with the matching `revalidate@all` / `reverify@all` trigger instead. The batch flow never promotes automatically.

No batch state is stored. Gate caches and run state are the progress record:

- A failed target is already a failure record (`BLOCKED`); a changed target is `STALE`; a completed target is `FRESH`. A changed target stays `STALE` or `BLOCKED` until a new user-triggered run re-checks it — this is expected, not an error.
- A round blocker writes no cache; the target's prior freshness state remains unchanged, and the next matching `@all` trigger re-selects it and re-presents the blocker or rejection.
- After an interruption, run the `@all` trigger matching current statuses: never-run or `INVALID` targets are selected by `validate@all` / `verify@all`, while failure records and stale caches are selected by `revalidate@all` / `reverify@all`.
- An open gate run left by an interruption follows the existing `gate-status` and `gate-plan` recovery rules before starting its replacement. Unapplied answers are not persisted; the next run re-presents whatever is still unresolved.
