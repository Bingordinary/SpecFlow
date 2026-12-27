# Recovery Patterns

Common situations where a normal unit's validate → verify → promote path diverges. Rules use only validate before promote. This file is the recovery package named by `framework/concepts.md`.

## 1. Code changed without updating candidate

Continue without a spec edit only when the implementation change remains authorized and preserves the recorded behavior, ownership, rules, and acceptance conditions. This includes internal changes and repairs that restore the authorized recorded behavior. Do not start a gate automatically; when the user triggers `verify`, follow its divergence-resolution procedure for any mismatch it finds.

If execution reveals possible impact on those conditions or implementation permission, pause affected implementation mutations. Read-only diagnosis may continue: read the affected units/rules and reassess the original request, authorization, and no-impact basis. Shared files alone do not establish impact, and reading or creating a candidate does not expand authorization. Resume through the existing route only when the recorded basis and authorization are clear; ask for missing decisions and apply `framework/concepts.md` HARD RULE 3a to divergence. A later verify does not replace this pre-mutation reassessment.

## 2. Candidate changed without implementing

If the user changes the spec mid-implementation and then wants to check:
1. Run `validate` first (to confirm the new design is sound)
2. Then run `verify`

## 3. Stable and code have drifted (no candidate exists)

The implementation no longer matches recorded stable truth:
1. Run `verify` in stable-only mode to see the gap
2. If a retained P0/P1 mismatch exists, suggest creating a candidate fork to reconcile; a P2/P3-only mismatch is a passing confirmation with advisories and requires no fork

## 4. Validate fails repeatedly

1. Check whether the issue is `actionable` (concrete repair possible in the candidate) or `needs_decision` (requires user input)
2. On a standalone run, if a blocking P0/P1 needs_decision: present the question and its options to the user and wait for the answer before editing the candidate. The recovery or full re-check re-judges whether it is fixed (a unit validate repair disposes injected baseline findings); a still-present decision is reported again, and no user-answer state is stored. A P2/P3 needs_decision is a non-blocking advisory presented with the findings on a standalone run (inside an `@all` round it stays report-only in the result file; `framework/operations/batch_gates.md` §Round Protocol).

## 5. User disagrees with divergence suggestion

When the user disagrees with the agent's suggested direction (code_gap / spec_gap / needs_design / blocked) during divergence resolution:

1. Record the user's stated direction as the verdict.
2. Do not argue or re-suggest — the user has more context.
3. Proceed with the agreed next step per the direction table in `unit_verify_checklist.md` Step 7.

## 6. Rule Operation Unsafe or Blocked

When a rule operation cannot proceed safely (ambiguous, combines multiple actions, or a previous step returned `needs_decision`):

1. **Route to exactly one action** — reduce the request to the smallest distinct rule action:
   - Creating new rule truth → write candidate rule (see `spec_writing_guide.md` §6.1)
   - Extracting unit-local truth → extract to rule (see `spec_writing_guide.md` §6.2)
   - Binding/unbinding a unit → edit unit `rule_refs` and body explanation (normal spec editing)
   - Splitting/merging/renaming rules → manual multi-step change: create/update rule files (see `spec_writing_guide.md` §6.1), update and publish consumers, then delete the replaced rule files
   - Deleting a unit, rule, or evidence record → deletion is an ordinary file edit: delete the candidate file (and the stable file to retire a whole unit or rule). Publish surviving referrers that drop the reference first. No removal command, no previews, no automatic rule cleanup.
2. **Raise a clarification checkpoint** when the requested meaning is unclear — ask the user for specifics before proceeding
3. **Raise a decision checkpoint** when the user must choose between two valid approaches
4. **Raise a prerequisite checkpoint** when a legal upstream action must happen before the rule change (e.g., a consuming unit must be forked to candidate before its binding can change)

## 7. File-not-found false negative

Pattern-based search (directory-wide or wildcard search) results are
agent-dependent — an empty result does not guarantee the file is absent.

1. When the workflow provides an exact path, always use **direct path access**
   to read or check the file, rather than searching with a pattern
2. If pattern-based search returns empty but a file is expected at a known
   path, fall back to direct path access for the specific file to confirm
3. Only proceed with the normal "file missing" procedure after direct path
   access confirms the file does not exist

## 8. Dependency change stales a consumer's caches

A dependency unit's contract (or a rule file, or a dependency unit's evidence record) changed, and the caches of every unit that reads it are now STALE — even though the consumer's own spec and code did not change. This is the normal parallel-iteration pattern; STALE is correct behavior, not an error.

1. Diagnose with `fresh@{unit}` — it names the stale gate(s) and the reason.
2. Recovery for a **candidate** target is user-triggered (HARD RULE 2). A `@all` round follows the same boundary: it is review-only and applies no fixes, the round then ends, and any later fix is not re-checked automatically. The next round starts only from a new user trigger selected from fresh status, which may run in a new conversation or after compacting history (`framework/operations/batch_gates.md` §Round Re-check Boundary):
   - **Delta re-run** (`revalidate@{unit}` / `reverify@{unit}`) — re-runs the derived scope, carries the rest over, and rewrites the cache with `basis: delta`. Validate derives it mechanically from the per-object catalog and Check 8 clause records: an object re-runs when it is not in the baseline catalog, its read set changed, or a read ref's region changed (a missing baseline ref counts as changed; a removed object leaves the catalog); rule alignment is one object per rule × section/evidence section plus one `global:rule-interactions` object, cross-unit consistency is one object per consumer × provider promise, a declared file's presence is compared against `file_presence`, and rule/provider/evidence-record changes match actual references rather than path substrings; a coverage group is selected when any of its objects re-runs, but its session receives only the re-run objects and every other object carries; Check 8 clauses re-run when their rule pins or recorded unit-spec basis pins changed, a clause-only change selects the external group even with no object re-runs, and a missing or malformed basis record fails closed to its rule's clauses. Every evidence-record section is bound by its `Keys:` block with exactly one `item:` key. A unit validate failure record derives a repair instead: failed objects re-run (all objects of an unattributed failed check), persisted invalidations are forced, each baseline P0/P1 finding forces its bound objects (all objects of its check when unattributed), unchanged pass checks carry, and the plan records `basis: repair`; it upgrades to full when it is not cheaper or the status map/catalog is unusable; a catalog addition or removal follows the object comparison instead of widening the repair. A full scope is used when every object re-runs or the baseline is unusable or carries an unrecorded/unattributable input; a salvaged pass cache with pending invalidations re-runs those checks in the delta plan; a moved check-section standard re-runs its own group, a shared-document edit re-runs every group that reads it, and a moved final-synthesis standard re-runs the synthesis. Verify derives it from each conclusion's own judgment-record pins (changed file or region, moved protocol, invalidation, missing record) plus failed judgments, persisted `invalidated_checks`, current keys the baseline never declared, and explicit `--rerun` overrides. `gate-plan` reports the planned scope explicitly before executing (see §Delta Runs in `framework/verification_scope.md`).
   - **Full re-run** (`validate@{unit}` etc.) — plans the full coverage set. It re-executes every key that is not imported from an accepted pending judgment; pass `--rerun` for the keys (unit validate: the check keys) that must execute fresh. Needed when the cache is MISSING or unusable, when the cache lacks a judging standard or (for verify) its per-check entries, or when the user prefers it. A validate baseline whose named reads carry no recorded region identity re-runs those objects (fail closed) and upgrades to the full scope when no object can be carried. A localized edit re-runs only the per-object judgments whose read set or named read region content identity changed (and the groups they belong to) and the Check 8 clauses whose rule pins or recorded basis pins changed; the planner upgrades to the full scope when the delta is not cheaper or the baseline is not usable for a delta.
   - **Targeted re-check** — Follow `framework/verification_scope.md` §Targeted Runs. Save accepted unit results at a checkpoint or finalize when complete.
3. For a **stable-only unit** target, the stale confirmation state (a rule or dependency contract changed → `validate: STALE` in `fresh@stable`) is impact detection: every stable unit bound to the changed rule shows up in one report. Recovery from STALE is the delta re-run (`revalidate@{unit}` / `reverify@{unit}`) when the confirmation cache exists with `result: pass` — it restores the confirmation state with `basis: delta`; a unit validate failure record derives a repair (`basis: repair`; the full-scope confirmation plan when the repair cannot be derived), and a MISSING stable cache needs the full confirmation run (`validate@{unit}` against stable). A stable-only **rule** target has no partial run: its stale or blocked confirmation cache recovers with the full `validate@{rule}` confirmation run. If the stable content no longer holds against the changed dependency or rule, fork the unit to reconcile (see §Stable-only Targets in `framework/verification_scope.md`).
4. After a blocking checkpoint or targeted rule failure, use `gate-invalidate`. It records the contradicted keys, retires matching pending results and invalidates affected verify evidence. Preserve the baseline for recovery. Resolve findings before recovery.

## 9. Delta re-run finds P0/P1 (failure record recovery)

A delta re-run (`revalidate@{unit}` / `reverify@{unit}`) that finds P0/P1 writes a **failure record** — it does not delete the cache (`result: fail` + `blocking: true`, findings body, per-check status map; `fresh` reports the gate BLOCKED). Full-run failures that write a record (candidate validate/verify full FAIL, stable-only confirmation FAIL) carry the same status map with `pass`/`fail` values only (`basis: full`). After the findings are resolved, a unit validate failure record derives a repair — failed objects re-run unconditionally (all objects of an unattributed failed check), unchanged pass checks carry, and the plan records `basis: repair`; its failed relationships re-check and, when a local design or acceptance group re-runs, its standing relationships re-check. A rule validate failure record recovers with the full scope. The recovery injects the record's local P0/P1 findings into the re-run sessions for disposition, so an unfixed finding keeps its baseline grade and stays blocking instead of being re-discovered from scratch (`framework/verification_scope.md` §Delta Runs → Failure recovery). A verify repair re-runs the failed judgments and persisted `invalidated_checks` unconditionally and carries every conclusion whose own record still holds (or, when nothing changed, carries the rest mechanically) — unless the deployed judging standard moved, in which case nothing carries across that boundary. A moved final-synthesis standard re-runs the synthesis over the carried local results. A verify run re-runs the keys whose judgment records were made under the previous standard; a unit validate run re-runs every group whose standard moved (a shared-document edit moves all groups; a check-section edit moves its own group), and a moved final-synthesis standard re-runs the synthesis. **A failure record whose per-check status map is absent, invalid, or does not match its judgment baseline carries nothing: recovery covers the full local scope and re-runs the standing relationship conclusions.** If the failure record itself cannot localize its recorded change, re-check conservatively.

A full run whose inputs drift mid-run writes a **salvaged pass cache** (`result: pass` carrying pending `invalidated_checks`) instead of discarding the run. `fresh` reports it `STALE`: a validate delta plan and a verify repair each re-run exactly the invalidated judgments and carry the rest. A failing full run with the same drift writes its **failure record** with the pending list; it keeps its failure-record disclosure (`BLOCKED`, or `STALE` with the findings named when its evidence also changed), and the next plan re-runs the invalidated judgments with the failed ones (unit validate and verify: the derived repair; rule validate: the full scope; see `framework/validation_cache.md` §Write Rules → Snapshot check).
