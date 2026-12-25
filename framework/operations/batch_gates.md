# Batch Gate Runs (`@all`)

`validate@all`, `revalidate@all`, `verify@all`, and `reverify@all` drive the normal quality gates over every applicable current-layer target without a per-target trigger. They add no gate semantics: each target still executes its existing full, delta, or repair protocol and writes its own cache. A target whose plan or checklist preflight rejects before a run starts, or whose run is rejected without a cache under the existing snapshot rules, writes no cache and enters the round's blocker path below. This file owns selection, the review-only single-round protocol, the user-interaction boundary, and the round's re-check boundary.

A `@all` trigger executes exactly one review-only round over every selected current-layer target: concurrent evaluation against one frozen state, then the count-only round summary and round blockers. No truth file is edited during the round. No finding is fixed, forked, or re-checked in the round. The trigger ends after that round. A later round never starts automatically; it requires a new user-triggered command selected from fresh status, and the user may start it in a new conversation or after compacting the conversation history.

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

A round is a read-only evaluation and reporting phase. **No truth file is edited during the round.** This read-only boundary is what makes concurrent runs safe: each target judges the same repository state, and no target's report can be invalidated by another target's action in the same round. A `@all` trigger runs one such round and then ends.

### 1. Freeze and evaluate concurrently

Build the round's work set and execute every target's gate run using its existing checklist protocol: `gate-plan` before any executor reads input, reviewer missions and `gate-submit` until coverage is complete, any required final synthesis, then `gate-finalize`. The targets are independent runs:

- Each launched target has its own gate run and its own cache; planning, submission, and finalization use the tooling's repository lock for their short state transitions.
- Reviewer sessions execute concurrently; the coordinator runs the round's targets concurrently and launches independent sessions as soon as their inputs are ready.
- Concurrent verify runs over a shared public file coordinate through the existing shared-judgment task rules: a run reuses an accepted public task or waits for the assigned run.
- Do not edit specs, rules, evidence records, or code during the round. Wait until every launched gate run in the round has finalized to a pass cache or a failure record and every round blocker is recorded before the next phase.

A target that cannot produce a pass cache or a failure record in this round is recorded as a **round blocker** with the tool's rejection output or snapshot status, instead of waiting for a cache that will not be written:

- A target whose `gate-plan` or checklist preflight rejects before a run exists — for example a candidate unit/rule mechanical pre-pass failure, a promise-model-invalid spec, an unusable declared surface, or a planner refusal that directs a full command which also rejects — has no cache and no report; its rejection output is its round blocker.
- A target whose open run is rejected or discarded without writing a cache under the existing snapshot rules follows that rule and is recorded as a round blocker with the rejection status.

Existing snapshot rules still apply to edits made outside the round while a gate run is open; the batch protocol adds no new drift rule and does not mask drift.

### 2. Present the round summary

After the evaluation phase is complete, output the count-only round summary below and the round blockers. Do not print finding blocks or per-target reports in the conversation: each finalized target still writes its standard report to its result file (`docs/specs/meta/validation/unit/{name}/validate_result.md` / `verify_result.md` or `docs/specs/meta/validation/rule/{id}/validate_result.md`). Do not change the report contract or its `Next step` text; batch output stays outside the result files.

**Round summary format.** The summary contains counts only. Its numbers come from the finalized target result headers (`Key counts`, `Resolution counts`), never re-derived.

```text
ROUND SUMMARY — revalidate@all (2026-12-24)
Units: selected 3 · pass 1 · fail 1 · blocker 1
Rules: selected 1 · pass 0 · fail 1 · blocker 0
Findings: 42 (P0: 0 | P1: 3 | P2: 25 | P3: 14)
Resolution: Actionable: 30 | Needs decision: 12
Result files: docs/specs/meta/validation/

Round blockers:
  - external_api — <rejection status / reason>; required action: <...>
```

**Round summary rules:**

- `Units` and `Rules` partition the selected targets by object type: `selected = pass + fail + blocker`. A target whose only findings are P2/P3 advisories is `pass`; a target whose result is fail is `fail`; a target that writes no cache or result file in the round is `blocker` and appears under `Round blockers:`. Stable-only confirmation targets count as their underlying unit or rule.
- `Findings` sums the retained non-deferred finding counts across finalized targets, with the P0–P3 counts summed per severity (they equal the total). Round blockers have no result file and are excluded; deferred findings are excluded and stay in the result files.
- `Resolution` sums the finalized targets' resolution counts: `Actionable + Needs decision = Findings`; these totals include the report-only P2/P3 advisory resolutions. All findings are report-only in this review-only round; no fix is applied.
- Round blockers are listed one line each with target, rejection status or reason, and concrete required action; omit the section when there are none. Do not reprint the full tool output.
- The summary lists no target rows, finding blocks, or per-target report bodies. Read details from the target result files instead.
- **Review-only boundary:** the round applies no fixes, forks no target, and collects no decision answers. After the round ends, the user may issue a separate fix instruction; the target result files carry the finding details.
- **Round blockers:** a preflight blocker is reported in its one-line entry with the rejection status or reason and concrete required action; the round does not edit truth to clear it. For a snapshot rejection, follow the existing snapshot rule and report the unresolved blocker in the final summary; do not edit truth during evaluation. A blocker is never treated as a failure record.

### 3. End the round

After the round summary and final report are presented, the round ends. Do not begin another evaluation round, do not re-run any target, and do not present a new round automatically.

Read `specflowctl fresh --scope all` for the final report and next-trigger suggestions. Targets needing a re-check are selected only by the user's next matching trigger:

- validate `MISSING` or `INVALID`, or verify `MISSING` or `INVALID` — `validate@all` / `verify@all`;
- validate `STALE` or `BLOCKED`, or verify `STALE` or `BLOCKED` — `revalidate@all` / `reverify@all`;
- preflight- or snapshot-rejected targets — the concrete next action from their rejection output, selected by the matching trigger from fresh status.

A `validate@all` or `verify@all` round does not absorb targets whose gate is `STALE` from another status class; report them with the matching `revalidate@all` / `reverify@all` suggestion instead. There is no dependency ordering inside a round: the frozen-snapshot barrier prevents same-round invalidation, and the next user-triggered round re-selects from fresh status, so dependency or rule changes appear as re-check work for that next round.

## Round Re-check Boundary

A standalone `validate`, `revalidate`, `verify`, or `reverify` run leaves re-checking after a fix to a new user-triggered command. A `@all` trigger follows the same re-check boundary:

- The user's `@all` trigger authorizes only the current review round: read-only evaluation of the selected current-layer targets and the round summary. It never authorizes a truth edit, fix, fork, or re-check.
- No truth file is edited during the round. Any fix after the round requires a separate user instruction and follows the target checklist's fix execution rules; that instruction authorizes only the approved change, never a re-check or a next round.
- After the round ends, the next round starts only from a new user trigger selected from fresh status. The user may start it in a new conversation or after compacting the conversation history; the framework stores no batch or round state.
- When the round ends, nothing runs in the background and no target is re-checked merely because a round ran.

## Stable-Only Failures

Stable-only targets run confirmation checks and write only `target: stable` caches. **Stable truth is never edited.** They are never allowed to change stable content.

- A pass writes the confirmation cache and completes the target.
- On FAIL, the result file carries the retained P0/P1 findings and blocked confirmation; report the drift and recommend forking to reconcile in a candidate round (`specflowctl fork --unit <name>` / `--rule <id>`) without reprinting the finding blocks. Do not propose or apply a code or spec repair to the stable confirmation target. No fork happens in this round; after the round, a separate user instruction may fork the target to candidate. The candidate gate run is not started in this round and never starts automatically — the next user trigger selects the candidate layer and runs its state-appropriate gate command under normal candidate rules. A fork is never automatic.
- A stable-only rule validate FAIL follows the same rule: the result file carries the findings, and the round recommends forking the rule (or reconciling the consumer binding); never edit the stable rule directly. No fork happens in this round; after the round, a separate user instruction may fork it; its candidate gate run recovers with a full `validate@{rule}` under the next user trigger, not automatically in this round.

## Final Report and Recovery

When the round ends, report using the fixed round-end result format:

```text
ROUND RESULT — revalidate@all (2026-12-24)
Selected: 4

| Target | Outcome |
|---|---|
| knowledge_retrieval | pass |
| researcher | fail |
| deployment_config | fail |
| external_api | preflight-blocked |

Remaining non-FRESH targets:
  - researcher — validate BLOCKED: revalidate@all
  - deployment_config — validate BLOCKED: revalidate@all
  - external_api — preflight blocker: <required action>, then revalidate@all
```

- `Selected` is the number of targets selected during the round, with one table row per selected target.
- `Outcome` is one of `pass`, `fail`, `preflight-blocked`, or `snapshot-rejected`; a blocker outcome carries the blocker's reason and concrete next action.
- `Remaining non-FRESH targets` lists every current-layer target with an applicable gate still not `FRESH` after the round — including a failed target and a round blocker, and a target outside this trigger's status class — with a concrete next trigger suggestion, or `none` when empty. A stable-only failed target carries its fork recommendation and fork command here. A `validate@all` or `verify@all` round does not absorb targets whose gate is `STALE` from another status class; report them with the matching `revalidate@all` / `reverify@all` trigger instead. The batch flow never promotes automatically.

No batch state is stored. Gate caches and run state are the progress record:

- A failed target is already a failure record (`BLOCKED`); a completed target is `FRESH`. A failed target stays `BLOCKED` until a new user-triggered run re-checks it after its findings are resolved — this is expected, not an error.
- A round blocker writes no cache; the target's prior freshness state remains unchanged, and the next matching `@all` trigger re-selects it and re-presents the blocker or rejection.
- After an interruption, run the `@all` trigger matching current statuses: never-run or `INVALID` targets are selected by `validate@all` / `verify@all`, while failure records and stale caches are selected by `revalidate@all` / `reverify@all`.
- An open gate run left by an interruption follows the existing `gate-status` and `gate-plan` recovery rules before starting its replacement. No user answers are collected or persisted in the round; the next run re-presents whatever is still unresolved.
