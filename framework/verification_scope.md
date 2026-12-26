# Verification Scope

## Problem

`validate` and `verify` certify a spec unit against its code and declared dependencies. Certification must cover every judgment the gate requires: a run that checks only a subset cannot satisfy promote. Scope therefore cannot come from git working-directory changes — a diff reflects recent edits, not the evidence a judgment depends on, and an unchanged file can still need re-judgment when the spec item it proves changes. The cost of a complete run is context saturation on large codebases; the coverage model solves that by decomposing the run into computed, independently completable reviewer sessions instead of shrinking the checked surface.

## Solution

There are two complete-coverage run modes: **full** (`validate@{target}`, `verify@{unit}`) and **delta** (`revalidate@{unit}`, `reverify@{unit}`). Unit validate and verify additionally have a **repair** mode for failure records (verify also repairs a salvaged pass cache; unit validate treats a salvaged pass cache as a pass-baseline delta whose pending invalidations re-run). A full run checks everything in scope. A delta run re-checks only the derived re-run scope and carries the rest over — the result is complete relative to the recorded per-object catalog and read sets (plus Check 8's recorded rule-clause pins and unit-spec basis pins for unit validate), not semantically complete; a semantic dependency the catalog does not declare is a known residual risk (see §Delta Runs). For verify the re-run scope is derived from its conclusion records; for validate it is derived from the recorded per-object catalog, read sets, and Check 8 clause records.

Unit targets support durable focused checks only on explicit user request. See §Targeted Runs.

**Cache invariant** — complete coverage and successful finalization are required for a new gate result. Pending results alone never authorize promotion.

**Layer roles:** the verification loop — caches, promote eligibility, and delta re-runs — belongs to the candidate layer. The stable layer has no gate; applicable full commands run against a stable-only target as **confirmation checks** (unit: validate/verify; rule: validate). They write `target: stable` caches consumed by `fresh@stable` and never edit truth. Normal design changes first fork stable to candidate (`framework/concepts.md`). Delta re-runs restore a unit's stale confirmation cache when a usable pass baseline exists; a rule's stale confirmation cache is restored by the full confirmation run (see §Delta Runs → Layer applicability). Batch `@all` triggers operate on each logical target's current layer — candidate when a candidate file exists, stable-only otherwise — and never change stable content (see §Batch runs).

## Principles

**No fixed item definition** — the framework does not define what an "item" is. The agent reads the spec structure dynamically.

### Command Mode Principles

1. **Full by default, complete always** — every command without a `:` suffix runs the complete check; delta runs (`re*`) also produce a complete check by re-running the derived scope and carrying the rest over. No git-awareness, no subset selection.
2. **Targeted only on explicit user choice** — `:check-{n}` (validate) and `:{keyword}` (both commands) scope the run to a user-declared focus.
3. **Focused results** — persist accepted unit reviews and finalize only at complete coverage. Record unresolved contradictions as described in §Targeted Runs.
4. **Delta only on explicit user choice** — `revalidate@{unit}` / `reverify@{unit}` re-run the derived scope and write a cache with `basis: delta` or, when a failure record derives a repair, `basis: repair`; a validate full-scope plan records `basis: full`. The re-run scope is reported to the user explicitly (see §Delta Runs).
5. **Delta restores both layers** — the incremental re-run restores promote eligibility for candidates and a stale confirmation state for stable-only targets (whose confirmation cache exists with `result: pass`); a failure record (BLOCKED cache) is restored by the next plan — a unit validate derives a repair (`basis: repair`; the full scope when the repair cannot be derived), a rule validate covers the full confirmation scope (`basis: full`), and verify derives its repair. A delta run against a stable-only target without a usable baseline reports "No usable confirmation baseline. Run the full `{command}@{target}` (confirmation check) first, or `specflowctl fork {--unit|--rule} {name}` to start a new round." (see §Delta Runs → Layer applicability).
6. **Keyword means "what the user wants to look at"** — each command resolves the keyword inside its own target domain (see Keyword Resolution).

## Syntax

### Validate

| User says | What agent does |
|-----------|-----------------|
| `validate@{target}` | Full: all 10 checks. Candidate target: writes the validate cache (`mode: full`, promote gate); on FAIL writes a failure record with the per-check `status` map — the failure-recovery baseline (a unit recovers with `revalidate@{unit}`, whose plan derives a repair; a rule recovers with the full `validate@{rule}`) (see §Failure handling by gate role in `framework/validation_cache.md`). Stable-only target (no candidate file): the same 10 checks against the stable content and its published stable dependencies (promise providers) and rules — writes the cache with `target: stable` (confirmation state consumed by `fresh@stable`); on FAIL writes a failure record and recommends forking (see §Stable-only Targets). Writes via the coverage-run sequence (`specflowctl gate-plan` before the executor reads any input, `gate-mission --keys ...` per session with its output sent verbatim as that reviewer's mission, the reviewer submits each report with one `specflowctl gate-submit`, and — when relationships are assigned, blocking P0/P1 findings exist, or the recorded synthesis standard moved — one `gate-mission --final` final synthesis; a run whose only findings are P2/P3 advisories and whose synthesis standard has not moved finalizes without one, and rule targets never synthesize (a rule with blocking findings writes the failure record directly) — then `specflowctl gate-finalize` after every coverage key is covered — `specflow/tooling/bin/specflowctl`) — see §Coverage model and `framework/validation_cache.md` §Write Rules (Tooled writes). Main agent MUST plan the gate run before the executor reads any input and finalize it only after every coverage key is covered; otherwise `fresh` stays `MISSING` (or `BLOCKED` for a failure record) and `promote` is rejected — see `framework/unit_validate_checklist.md` §Completion — Persist Gate Cache. |
| `validate@{target}:check-{n}` | Focus on check `{n}` using its ordinary reviewer group. |
| `validate@{target}:{keyword}` | Resolve the named checks and follow §Targeted Runs. |

### Verify

| User says | What agent does |
|-----------|-----------------|
| `verify@{unit}` | Full: verify all spec content and the declared code surface — one gate with two lenses: `alignment` (item sessions run Steps 2, 3, 4, and 6 per acceptance item, with Step 7 for their mismatches; one unit-level scan session runs Steps 1 and 5 over the whole unit, with Step 7 for its own mismatches) and `quality` (public code and unit design per file, plus one unit architecture task). Candidate target: writes the verify cache (`mode: full`, promote gate) carrying the merged `alignment` + `quality` sections; on FAIL (P0/P1) writes a failure record with the per-key `status` map — the `reverify@{unit}` failure-recovery baseline (see §Failure handling by gate role in `framework/validation_cache.md`). Stable-only target (no candidate file): verify the stable spec against the code (drift confirmation) — writes the cache with `target: stable` (VERIFIED state consumed by `fresh@stable`); on FAIL (retained P0/P1 findings from either lens) writes a failure record, reports the drift, and recommends forking; a P2/P3-only mismatch is a passing confirmation with advisories and requires no fork (see §Stable-only Targets). Writes via the coverage-run sequence (`specflowctl gate-plan` before the executor reads any input, `gate-mission --keys ...` per session (the coordinator joins the tooling's reviewer units of one lens and kind) with its output sent verbatim as that reviewer's mission, the reviewer submits each report with one `specflowctl gate-submit`, and — when relationships are assigned, blocking P0/P1 findings exist, or the final-synthesis standard moved — one `gate-mission --final` final synthesis, then `specflowctl gate-finalize` after every coverage key is covered — `specflow/tooling/bin/specflowctl`) — see §Coverage model and `framework/validation_cache.md` §Write Rules (Tooled writes). Main agent MUST plan the gate run before the executor reads any input and finalize it only after every coverage key is covered; otherwise `fresh` stays `MISSING` (or `BLOCKED` for a failure record) and `promote` is rejected — see `framework/unit_verify_checklist.md` §Completion — Persist Gate Cache. |
| `verify@{unit}:{keyword}` | Match the requested content to report keys and follow §Targeted Runs. |

### Rule (validate only)

| User says | What agent does |
|-----------|-----------------|
| `validate@{rule}` | Full: every current check in `framework/rule_validate_checklist.md`. Writes the validate cache (`mode: full`, promote gate) via the coverage-run sequence (`specflowctl gate-plan` before execution, `gate-mission --keys ...` for the session with its output sent verbatim as the reviewer's mission, the reviewer submits the single session report with one `specflowctl gate-submit`, `specflowctl gate-finalize` after every coverage key is covered; `specflow/tooling/bin/specflowctl`) — see §Coverage model and `framework/validation_cache.md` §Write Rules. Main agent MUST plan the gate run before the executor reads any input and finalize it only after every coverage key is covered; otherwise `fresh` stays `MISSING` (or `BLOCKED` for a failure record) and `promote` is rejected — see `framework/rule_validate_checklist.md` §Completion — Persist Gate Cache. |
| `validate@{rule}:check-{n}` | Targeted: single check `{n}` only. User explicitly chooses focus. Does not write a cache. Targeted runs intentionally do NOT write a cache; completion is the report alone (see `framework/rule_validate_checklist.md` §Completion — Persist Gate Cache). |
| `validate@{rule}:{keyword}` | Targeted: matches keyword to a check name. Does not write a cache. Targeted runs intentionally do NOT write a cache; completion is the report alone (see `framework/rule_validate_checklist.md` §Completion — Persist Gate Cache). |

> Rule targets have no verify. If the user says `verify@{rule}`, report: "Rule targets have no verify. Run `validate@{rule}` instead." See `framework/concepts.md` for context.

### Delta re-runs (re* instruction family)

| User says | What agent does |
|-----------|-----------------|
| `revalidate@{unit}` | Unit targets only — a rule target has no partial run. Delta: the tooling derives the re-run scope from the recorded per-object catalog, read sets, and per-group judging standards. An object re-runs when it is not in the baseline catalog, its read set changed, or a read ref's region changed; a coverage group is selected when any of its objects re-runs, but its session receives only the re-run objects and every other object carries. Check 8 clause decisions are a per-clause freshness unit: a clause whose rule pins and recorded unit-spec basis pins still hold carries, a clause whose pins changed or basis region no longer holds re-runs, a clause-only change selects the external coverage group even with no object re-runs, and a missing or malformed basis record fails closed to its rule's clauses. If every object re-runs, or the baseline is unusable or carries an unrecorded/unattributable input, the run covers the full scope and is recorded as a full run (`basis: full`); a salvaged pass baseline with pending `invalidated_checks` re-runs those checks in the delta plan. A moved check-section standard re-runs its own group, a shared-document edit re-runs every group that reads it; a moved final-synthesis standard re-runs the final synthesis over the carried local results. A unit validate failure record derives a repair: failed objects re-run (all objects of an unattributed failed check), persisted invalidations are forced, each baseline P0/P1 finding forces its bound objects (all objects of its check when unattributed), and unchanged pass-check objects carry by their read sets; the run records `basis: repair`, and upgrades to full when the repair is not cheaper or its status map/catalog is unusable; a catalog addition or removal follows the object comparison instead of widening the repair. Every evidence-record section declares a Keys block with exactly one item:<id>; a section change re-runs its bound objects. Writes a cache with `mode: full`, `basis: delta`, `basis: repair`, or `basis: full`, and a complete files list; a FAIL writes a failure record. Writes via the coverage-run sequence (`specflowctl gate-plan --mode delta` before the re-run, `gate-mission --keys ...` per re-run batch with its output sent verbatim as the reviewer's mission, the reviewer submits each report with one `specflowctl gate-submit`, and — when relationships are assigned, blocking P0/P1 findings exist, or the recorded synthesis standard moved (a P2/P3-only run whose synthesis standard has not moved never synthesizes) — one `gate-mission --final`, then `specflowctl gate-finalize` — `specflow/tooling/bin/specflowctl`) — see §Coverage model and `framework/validation_cache.md` §Write Rules (Tooled writes). Candidate targets, plus stable-only targets with a usable baseline (see §Delta Runs → Layer applicability). Preconditions and scope rules in §Delta Runs. Main agent MUST plan the re-run before it starts and finalize it only after every coverage key is covered; otherwise `fresh` stays `MISSING`/`BLOCKED` and `promote` is rejected — see the target-appropriate checklist §Completion — Persist Gate Cache. |
| `reverify@{unit}` | Delta: re-run only the conclusions whose own judgment-record pins no longer hold (changed file or region, moved protocol, invalidation, missing record), carry the rest over; a failure-record baseline — or a salvaged pass cache with pending `invalidated_checks` — re-runs the failed and invalidated judgments unconditionally. No review is involved. Writes a cache with `mode: full`, `basis: delta` (`repair` from a failure record or a salvaged pass cache), and a complete files list; delta FAIL writes a failure record. Writes via the coverage-run sequence (`specflowctl gate-plan --mode delta` before the re-run — the planner derives delta or repair from the baseline state, so the agent never picks a mode (a failure record or a salvaged pass cache yields the repair, recorded as `basis: repair`) —, `gate-mission --keys ...` per re-run session (one lens; a verify quality session may pair a file's code and design keys), the reviewer submits each report with one `specflowctl gate-submit`, and — when relationships are assigned, blocking P0/P1 findings exist, or the final-synthesis standard moved — one `gate-mission --final`, then `specflowctl gate-finalize` — `specflow/tooling/bin/specflowctl`) — see §Coverage model and `framework/validation_cache.md` §Write Rules (Tooled writes). Candidate targets, plus stable-only targets with a usable baseline (rule targets have no verify). Main agent MUST plan the re-run before it starts and finalize it only after every coverage key is covered; otherwise `fresh` stays `MISSING`/`BLOCKED` and `promote` is rejected — see `framework/unit_verify_checklist.md` §Completion — Persist Gate Cache. |

No `:keyword` / `:check-{n}` variant — a delta run is a complete-coverage run, not a targeted one.

### Batch runs (`@all`)

The `@all` triggers are batch entries, not target names. Each logical unit or rule resolves to its current layer: candidate when a candidate file exists, otherwise stable-only confirmation. A candidate file hides the stable layer for the whole round. Statuses are read from `specflowctl fresh --scope all`; selection uses the gate's own current-layer status and does not depend on the other gate.

| User says | Selected current-layer targets | Execution |
|-----------|-------------------------------|-----------|
| `validate@all` | validate `MISSING` or `INVALID` on candidate or stable-only units and rules | Full `validate` on the target layer |
| `revalidate@all` | validate `STALE` or `BLOCKED` on candidate or stable-only units and rules | Units run `revalidate` (planner derives delta/repair/full); rules run full `validate@{rule}` |
| `verify@all` | verify `MISSING` or `INVALID` on candidate or stable-only units; rules excluded | Full `verify` on the target layer |
| `reverify@all` | verify `STALE` or `BLOCKED` on candidate or stable-only units; rules excluded | Units run `reverify` (planner derives delta/repair); a planner direction to the full command runs full `verify` in the same round |

`framework/operations/batch_gates.md` owns the complete batch protocol: a `@all` trigger runs exactly one review-only round — concurrent evaluation of the round's targets against one frozen state with no truth edits during the round; a count-only round summary (units/rules pass-fail-blocker, findings P0–P3, actionable vs needs_decision; decision details stay in the target result files) plus any round blocker (a target whose plan/preflight rejects before a run, or whose run is rejected without a cache under the snapshot rules); the round then ends without applying fixes, forking, or re-checking. No finding is fixed in the round; fixes require a separate user instruction, and the next round requires a new user trigger selected from fresh status, which the user may start in a new conversation or after compacting history. No batch state is persisted; gate caches and run state are the progress record. The batch flow never promotes automatically, and a standalone command keeps its separate user-triggered re-check rule.

### Freshness check (read-only)

| User says | What agent does |
|-----------|-----------------|
| `fresh@{target}` | Read-only report of the target's cache freshness and promise readiness. Runs `specflowctl fresh --unit <name>` (unit) or `--rule <id>` (rule) and reports each applicable gate (unit: validate / verify / evidence; rule: validate only), the promise closure and `done` state for a unit, plus a `READY FOR PROMOTE` conclusion. A stable-only target (no candidate file) reports its confirmation states and drift state instead. |
| `fresh@candidate` | Read-only report of every active candidate's cache freshness and promise readiness. Runs `specflowctl fresh --scope candidate` and reports each unit and rule with a candidate file, with unit rows ordered by the structural dependency order reported by `deps --scope candidate` (dependencies first), units and rules in separate sections, the per-unit `done:` column, and the overall `READY FOR PROMOTE: N of M` count. |
| `fresh@stable` | Read-only report of every stable unit and rule. Runs `specflowctl fresh --scope stable` and reports each target's two confirmation states — `validate` (dependencies/rules) and `verify` (code alignment + quality) — plus the per-unit `done:` state and the global `DONE` count (the stable-unit done view), and the baseline drift state (`OK` / `CHANGED` / `MISSING`, see Stable Drift Baseline in `framework/validation_cache.md`). Confirmation states use the gate vocabulary (`FRESH` / `STALE` / `INVALID` / `MISSING` / `BLOCKED`). |
| `fresh@all` | Read-only report of both active candidates and stable targets. Runs `specflowctl fresh --scope all`; `READY FOR PROMOTE` covers the candidate section only. |

`fresh` has no `full`/`targeted` distinction and no `:keyword` variant — it does not execute any check, it only inspects cache files, baseline files, promise state records, and recomputes the gate's freshness rule (the own-file listing plus provider promise pins for validate, each conclusion's own recorded pins for verify) — the same rule promote uses. It never writes, deletes, or touches caches, promise state, or baselines, and it never runs validate/verify. A `fresh@` query is always safe to run and never invalidates a gate.

### Dependency Analysis (read-only)

| User says | What agent does |
|-----------|-----------------|
| `deps@all` | Runs `specflowctl deps` (scope `all` — every current-layer unit, candidate preferred, stable fallback). Reports the structural dependency order (dependencies first — computed over every in-scope promise `depends_on` edge). Mutually dependent units (through different promises — validate fails every unit on the cycle) form one group marked `(unit dependency cycle — invalid)` inline in that order. The default report prints only that order, plus `WARNING:` lines above it when the promise graph has issues; per-unit promise provider refs, publication blockers, publication-cycle state, bound rules, and consumers come from `deps@{unit}`, and rule consumers from `deps@{rule}`. Promise contract cycles are reported by `validate` Check 15, not by `deps`. Pure mechanical computation — no inference, no judgment, no file writes. |
| `deps@{unit}` | Runs `specflowctl deps --unit <name>` and reports that unit's dependency view: its promise provider refs (depends on), publication blockers, whether it sits on a unit dependency cycle (a violation — validate fails the units on it), its `rule_refs` (bound rules), the units that reference it, and its publication cycle state. Promise-graph issues are printed as `WARNING:` lines above the report. |
| `deps@{rule}` | Runs `specflowctl deps --rule <id>` and reports the units bound to the rule. For a bound rule (`b_rule_*`): the units that list it in their `rule_refs`; empty output means no consumers. For a global rule (`g_rule_*`): every current-layer unit — global rules apply to all units by default and are not repeated in `rule_refs`. A global rule with no rule file (removed, mistyped) is reported as not found. |

`deps` has no `full`/`targeted` distinction and no `:keyword` variant — it is a read-only structural report. It only reads spec files; it never writes, deletes, or touches caches or baselines, and it never runs validate/verify. It complements `next` (single-unit discovery) and `fresh` (gate freshness) without overlap: when `validate` FAILs a unit on a promise contract cycle or a unit dependency cycle, `validate promise-model` is the diagnosis step — the cycle members come from the promise graph. A unit dependency cycle is shown by `deps` as one invalid group in the order: the units are mutually dependent through different promises and validate fails them; `deps --unit <name>` reports the unit's publication-order cycle state (every member waits for another member's unpublished provider contract).

Gate status vocabulary: `FRESH` (cache exists and satisfies the gate), `STALE` (cache exists but files changed, coverage is incomplete, or the recorded basis no longer matches — for a unit, a partial run fixes it, provided the cache carries the structured judgment state at its gate's current schema and the recorded chunk evidence (`framework/validation_cache.md` §Format); a rule's stale cache is restored by the full confirmation run; a cache missing either, or a merged verify cache missing its per-check entries, is still `STALE` — the full command replaces it), `INVALID` (a unit cache lacks the promise-pin format marker — its `pin_format` is missing or different, or a passing validate cache has no `promise_pins` block — so a partial run cannot carry its judgments: a validate plan covers the full scope, while a verify plan refuses the baseline and directs the full command), `MISSING` (no cache file — never run), `BLOCKED` (a failure record: validate/verify cache declares P0/P1 findings), `OK` (evidence gate: the evidence record is covered by the validate cache).

Deletion has no gate requirement: it is an ordinary file edit, a dangling structured reference is reported by the affected unit's next `validate`, and the retired target's durable records are reclaimed by the next sweep (`framework/validation_cache.md` §Run lifecycle).

## Keyword Resolution

### Parsing order

When the user specifies a keyword after `:`, the agent resolves it in order:

1. `check-{n}` (validate only) → run that specific check, stop
2. Match the keyword inside the command's target domain (see the domain table below) → locate the relevant content and run the full procedure on it
3. Pure number (e.g., `:3`) → the Nth natural section in the spec
4. No match → ask the user for clarification. Do not guess.

### Target domains

Each command resolves keywords inside its own domain. The form is the same everywhere (`:{keyword}`), but what the keyword addresses differs because the commands check different kinds of objects:

| Command | Keyword resolves to | Example |
|---------|--------------------|---------|
| `validate@{target}:{keyword}` | A check name from the command's checklist | `:design` → Check 2 (design soundness), `:scope` → Check 3 (scope integrity) |
| `verify@{unit}:{keyword}` | Spec content: section title, feature name, API path, evidence section | `:login` → the login section, `:AUTH-AC-003` → that acceptance item |

**Validate keyword dictionary:** validate's targeted checks are the checks of `framework/unit_validate_checklist.md` (unit) or `framework/rule_validate_checklist.md` (rule). The common keywords: `structure` (Check 1), `design` (Check 2), `scope` (Check 3), `evidence` (Check 4), `acceptance`/`coverage` (Check 5), `affects` (Check 6), `cross-unit` (Check 7), `constraint` (Check 8), `sharing`/`surface` (Check 9, unit), `clarity` (Check 10, unit). A keyword that does not match any check name is a no-match — ask the user.

A keyword for verify may also match a file name; the agent maps it to the spec content that references that file.

## Shared Judgment Protocol

Public observations cannot be suppressed by a private rationale.

### Public Reuse and Allocation

`framework/shared_judgments.md` defines public reuse, unit design judgments and schema 5 verify records. Accepted public tasks are reused or awaited rather than independently allocated to several runs.

## Coverage Model

A file that cannot be located must be reported as an incomplete verification, not treated as absent evidence for a PASS.

Public facts preserve potential observations; design actively checks spec requirements and disposes observations; architecture assesses the six Dimension 8 fields once.

Every validate FAIL key must have its own P0/P1 finding, and a PASS or WARNING key must not have one.

### Coverage Run Mechanics

A gate run fixes an immutable input snapshot and computes a **coverage set**: the judgment keys that must each receive exactly one verdict. The coverage key is the unit of judgment and of mechanical coverage checking. The planner fixes the set; the tooling derives the run's reviewer **units** from the uncovered keys at execution time; the coordinator joins the units of one lens and kind into a session and missions it, and the planner still assigns no keys to a fixed plan.

1. **Deterministic coverage.** `gate-plan` fixes the run's input snapshot and computes the coverage set from the gate, target, layer, and mode — the same inputs always produce the same coverage set (see §Coverage keys). Every coverage key is non-empty and unique within the run.
2. **Computed batching, lens purity.** The batches are computed, not chosen: the tooling partitions the uncovered coverage set into the run's reviewer **units** — one per report kind and lens, and, for the verify quality lens, one per reviewed file, pairing that file's `code:<file>` key with its unit's `design:<unit>:<file>` key. A unit is the smallest batch the tool guarantees to run; it is a unit of joining, not a mandate. The coordinator **joins units of one lens and kind into a session** before missioning them — a verify quality session holds the code and design keys of as many files as it judges useful, because the two quality kinds pair by design. Joining is the cheaper direction and never widens the read surface: a declared file reached by several keys is read once when those keys share a session, so joining only removes per-session overhead, while every split makes another session read what the batch already holds. The coordinator therefore **splits a session's key set only when a session declares it exceeds that session's capacity** (§Session capacity): capacity is the only reason that justifies a split, and a session that cannot carry its assigned batch declares it, after which the coordinator splits that session's key set into smaller sessions of the same lens. A session's keys must come from one lens (`alignment` or `quality`), and the verify `alignment` and `quality` keys never mix; the code+design pairing above is the one kind exception, the reviewer collects the public facts and judges the unit design in one pass, and the report carries the public block plus the design block (see `framework/shared_judgments.md`). The framework fixes no session size; how much a session can carry is discovered from the run, never declared in advance. Any independent executor that is read-only on repository content — with its own report write and the mission's single `gate-submit` command as the only exceptions — can complete a session: one agent, several parallel workers, a human, or CI, provided it is an independent context that does not hold the spec's writing context (see §Guarantee Boundary).
3. **Mechanical tracking.** Session state lives in the run state under `meta/gate_runs/<run_id>/sessions/` (see `framework/validation_cache.md` §Write Rules → Tooled writes) and is removed with the run when the run concludes (see `framework/validation_cache.md` §Run lifecycle). `specflowctl gate-submit` validates each report mechanically, parses it once into an immutable session result, and records the report text, parsed verdicts/findings/scopes, and digest together. A report-rejected session can be re-submitted; an input-rejected session is replanned; every attempt is kept. An accepted session is terminal. Every mutating gate command enters the same repository-local operating-system lock before it loads mutable run state and holds that lock until the whole transition is committed, so plan replacement, terminal session acceptance, and finalize publication are linearizable across independent processes while session execution itself stays parallel.
4. **Coverage closure.** `gate-finalize` refuses a run whose coverage set is not covered by exactly one accepted session per key (plus carried baseline judgments for partial runs). This mechanical closure provides the anti-skip guarantee: a required key cannot be silently dropped.
5. **Resume from disk.** Run progress and parsed results are readable from run state alone: `specflowctl gate-status` reports coverage progress, session states, attempts, and the next action, so an interrupted run resumes without conversation context. Run identity is path-bound: the requested run id, containing directory, and embedded `run_id` must match the tooling-generated id form exactly, and every state path must remain under `meta/gate_runs/`; malformed identity fails before any write or cleanup.
6. **Mechanical completion.** `gate-finalize --run <id>` accepts no judgment flags. It derives the gate result, blocking state, severity counts, and per-check statuses from the accepted final synthesis (or the accepted sessions of a clean run), then writes the cache only when the input snapshot is unchanged and the assembled evidence covers the run's coverage set.

**Verify evidence discovery before planning.** Locate the layer and declared paths with `specflowctl next --unit <name>`. For full runs discover evidence for all items. For delta and repair, first use `gate-plan --mode delta --preview` with the same target and overrides. This read-only scope lists coverage, carried keys, assigned objects, scan rows and clause keys. Discover related tests, callers, callees and context dependencies for the work to execute. Check changed paths for new evidence that could affect carried items and add each such key with `--rerun`. Supplying a file alone never forces a judgment. Give the actual plan the repo-relative paths via `--inputs-file`, one path per line. If the preview covers the full scope, discover all items. Check the actual plan again before assigning work and use `gate-extend` for missing read refs. Discovery supplies paths only. The independent reviewers judge the snapshotted evidence.

If a reviewer discovers that a required file was missed, it returns `Verification could not complete — missing read ref: <repo-relative path>` without a verdict and does not write or submit a report. The coordinator locates the missing file and extends the open run in place: `specflowctl gate-extend --run <id> --paths <path>` adds the file to the run snapshot and to the sessions' available read refs under the repository lock. Coverage keys and accepted sessions stay fixed — the supplement broadens what sessions may read, not what their plan required them to read — so every accepted verdict remains valid and only the uncovered key re-missions with the extended refs. Supplemental rules are readable reference material, including when a clause-judging session is already accepted. Only stable global rules and the unit’s declared bound `rule_refs` define required clauses. To add a formal bound obligation, change `rule_refs` and replan. The same distinction applies to the initial input manifest. Replacing the run (`gate-plan`) remains the path for changes to the required surface (spec edits, new items, discovery-surface changes); a replacement carries the open run's accepted judgments whose evidence still holds through the pending store (§Durable acceptance and replanning), and discards missioned but unaccepted sessions — or accepted sessions without pending records when `--replace-open` is explicit; accepted sessions with pending records are imported.

### Session capacity

A reviewer session that cannot carry its assigned batch does not submit a partial report and does not guess a smaller one. It returns the declared line

```
Session over capacity: <what it could not carry>
```

instead of a report. `gate-submit` records the session as `over_capacity` — terminal for that assignment, leaving its keys uncovered — rather than rejecting the text as a defective report; `gate-status` then reports those keys as needing a split. The coordinator splits them into smaller sessions of the same lens, one mission each; when a multi-file quality session is split, each piece keeps each file's `code:<file>` and `design:<unit>:<file>` pairing, and accepted sessions are untouched. A refused batch that is itself one file's code+design pair has no smaller pair-preserving piece: it splits into those two keys, missioning the `code:<file>` key first because the design session consumes its accepted public record. Capacity is never declared in advance: it is whatever a session turns out to carry, so a run's sessions converge on the largest key sets its reviewers accept, without any configured session size.

The declaration applies only to a batch with more than one key. A single-key batch — the unit-level scan, a lone item, or the final cross synthesis — is already atomic and has no smaller batch to split into, so the mission does not offer the declaration and the session must carry its report; the over-capacity text submitted for such a batch is a defective report, not a terminal capacity signal.

### Durable acceptance and replanning

The reviewer writes its report to the mission's `Report path` and runs the mission's `gate-submit` command itself. A reviewer that cannot complete returns the incomplete-completion line to the coordinator without writing or submitting a report; the coordinator resolves the blocker and re-missions the session. The coordinator does not copy the report into its own context; it verifies the accepted state with `gate-status`. A rejected submission is corrected and resubmitted by the same reviewer session when its rejection kind is `report`; an `input` rejection is not corrected or re-missioned, and the coordinator replans the run.

`gate-submit` precomputes and validates every derived public and pending record against the run snapshot before writing anything. A validation failure leaves no public record, pending record, shared-task binding, or run-state change behind and records the attempt as rejected: rejection kind `report` means the reviewer can fix the report and resubmit, while rejection kind `input` means input drift or run state prevents acceptance and the coordinator must replan the run (the reviewer cannot fix it from the report). An accepted submission commits its public records, pending records, run state, and session state together, rolling back every file it wrote if one write fails; a session that is not accepted publishes no canonical public judgment record.

`gate-submit` writes the accepted judgment to `meta/pending_judgments/` in addition to the run state. A pending judgment is **not** a gate result: `fresh`, `promote`, and the cache never read it. It is the durable capture of a conclusion whose run has not finalized yet.

When `gate-plan` replaces a run, it imports each pending key whose gate, target, layer, coverage key, judging standard, file/region pins, and promise pins still hold — and whose recorded read set still covers the evidence the key currently requires — into the new run as an accepted single-key session. A provider main-spec read ref is checked by its promise pins, not its whole-file bytes, so an unrelated provider edit does not block import while a consumed contract change does. A unit validate check-group key is a whole-group judgment: its pending record is imported only when it carries a verdict for every group check the new plan does not carry and covers every object the new plan requires (a full plan requires the group's whole object catalog), and each `file:` object's recorded presence still matches the filesystem; a partial delta record whose missing checks or objects the new plan requires re-runs its group instead of closing the group key without those judgments. The imported verdict and finding set is narrowed to the checks the new plan requires: a check that carries from the baseline, and a finding that affects only carried checks, stay behind rather than overriding the carried status. A public code judgment is imported only while its canonical record still verifies: an explicitly invalidated public record is never imported. A key whose evidence changed is not imported and re-runs normally. An explicit `--rerun` override is stronger than a matching pin: the named key (or, for unit validate, the whole group containing the named check) is not imported even when its pins hold; `--rerun` applies to full and delta plans, and a delta plan also adds the key to its derived re-run set. A unit-scan judgment is imported only when the rows its session actually judged equal the row set the new plan assigns — `run.ScanRows` for a row-scoped plan, the full catalog otherwise; a different row set re-runs the scan instead of letting coverage close on a result finalize would reject. A design key is imported only when its public code key is imported from the same accepted evidence. Imported judgments keep their original finding ids and record their source in the session state; the new run's cache treats them as executed judgments, not as carried baseline results. A full-scope plan's `basis: full` records the coverage scope, not that every judgment executed in this process: an imported judgment is bound to its source run's pins and is recorded as executed with its `imported_from` provenance. The final synthesis is a derived conclusion over the local judgments, not a coverage key: it has no pending record, is not imported, and a replacement plan re-derives it when one is required. Over a failure-record or invalidated baseline, a pending judgment is imported only when it is not part of the mandatory execution set: the baseline's failed local judgments, its mapped persisted invalidations, and the check or relationship each baseline P0/P1 finding binds. Any coverage key intersecting that set is not imported, except an accepted focused judgment whose recorded reviewed baseline matches the current blocking baseline digest and whose pins and coverage still hold; a unit validate check-group record whose required checks intersect it re-runs its whole group unless that focused exception applies. Other required coverage keys/groups are imported when their pins and coverage requirements still hold. The mandatory set is fail-closed: if the baseline's structured state is unusable or a mandatory key does not map to the current surface, no pending judgment is imported.

`gate-plan` refuses to replace an open run that has missioned but unaccepted sessions, or accepted reviewer sessions without pending records; `--replace-open` explicitly discards those sessions. A real accepted session can be replaced safely because its judgment is already in the pending store. A canonical judgment the run reuses is already durable in the judgment store and never blocks replacement.

A blocking P0/P1 finding whose resolution label is `needs_decision` requires a user decision: the main agent presents the decision and its options to the user and waits for the answer before editing the candidate. The tooling does not persist an answer state or refuse a plan on such a finding. A full run re-judges the current content from scratch, and a derived repair re-judges the failed and affected conclusions — a unit validate repair injects the failure record's local P0/P1 findings into their owning check sessions for disposition (`fixed` / `not fixed` / `superseded`, with evidence). A decision that still applies is re-reported as a finding. A P2/P3 `needs_decision` finding is a non-blocking advisory: record it with the other findings (inside an `@all` round it stays report-only in the result file; `framework/operations/batch_gates.md` §Round Protocol), and do not stop the gate.

### Session record

| Field | Meaning |
|-------|---------|
| `session_id` | Stable identifier derived from the assigned key batch (a single-token key is the key itself; a multi-key batch or a key containing whitespace uses a deterministic `batch-<hash>`); unique within the run |
| `keys` | The assigned coverage keys (all from one lens for verify; one report kind for validate) |
| `kind` | The report shape the keys map to: `checks` (validate group, including the clarity check), `item` (verify alignment per acceptance item), `unit` (the verify unit-level scan), `file` (verify quality) |
| `check_keys` | The report check keys the session's verdict lines must cover, spelled as the mission prints them in its `Checks:` line (validate: the check number, e.g. `2`; verify: the full coverage key — `item:<unit>:<item>`, `unit:<unit>`, `code:<file>`, `design:<unit>:<file>`, or `architecture:<unit>`) |
| `read_refs` | The exact snapshot entries this session may declare. `gate-submit` validates against this session-local set, not the run-wide snapshot |
| `status` | `pending` → `accepted`, `rejected`, `over_capacity`, or `not_required` |
| `missioned_at` | Set when the mission is materialized; a missioned but unaccepted session protects the run from replacement |
| `imported_from` | For an accepted judgment imported from a replaced run's pending store, its source run/session; empty for an executed session |
| `attempts` | One entry per submission: attempt number, timestamp, `result_digest`, status, rejection reason, and rejection kind (`report` = the reviewer can fix the report; `input` = input drift or run state changed, the coordinator must replan) |
| `report` | The accepted report, stored verbatim for presentation/audit |
| `result` | The immutable parsed verdicts, findings, and report digest used by the final synthesis and finalization |
| `consumed_result_digests` | For result-consuming sessions, the exact dependency result digests bound at acceptance |

### Coverage keys

| Gate | Lens | Coverage keys |
|------|------|---------------|
| `validate@unit` | — | the validate check groups: `document` (checks 1, 10, graph), `design` (2, 3, 4), `acceptance` (5), `external` (6, 7, 8, 9). Each group's session carries an assigned **per-object catalog batch** (the `validate_objects` catalog derived from the spec's existing item/promise/source/affects fields plus the run's derived rule references); the group is the execution unit, the object is the delta unit, and a delta session receives only the re-run objects; Check 8 clause decisions are a second delta unit (a partial run re-runs only clauses whose rule pins or recorded unit-spec basis changed, and clause-only work selects the external group with no assigned objects). The reviewer's report carries the check verdicts and findings only; there is no per-object verdict table. Only `external` reads dependency and rule refs |
| `validate@rule` | — | the current check keys from `framework/rule_validate_checklist.md`, fixed by the plan |
| `verify@unit` | `alignment` | `item:<unit>:<item>`, plus one `unit:<unit>` (the unit-level scan: Step 1 structures and Step 5 implementation integrity and surplus over the whole unit) |
| `verify@unit` | `quality` | `code:<file>`, `design:<unit>:<file>` and one `architecture:<unit>` |

The run's coverage set is the union of the applicable keys, each tagged with its lens. The planner computes it mechanically from the spec and declared surface; it does not assign keys to sessions.

A coverage key names the unit of judgment and of coverage checking; it is not always the spelling a reviewer types. A reviewer names a **conclusion key**: for `validate@unit` the check number (`8`), not its coverage-group id; for verify the full coverage key itself (`item:<unit>:<item>`, `unit:<unit>`, `code:<file>`, `design:<unit>:<file>`, or `architecture:<unit>`). The mission prints a session's conclusion keys in its `Checks:` line. `gate-submit` maps a named `validate@unit` conclusion key to its coverage group. The coverage-group id itself (`external`) is not a conclusion key, and a reviewer never types it.

Partial-run coverage: for verify, exactly the conclusions whose own record no longer holds, plus the current keys the baseline never declared and explicit `--rerun` overrides; the rest are carried. The unit-level scan's re-run scope is row-level: the checklist rows whose own pins no longer hold, plus current catalog rows the baseline never judged, plus every surplus row when the declaration-row set changed — a failed record-level pin (the class standard) re-runs the whole conclusion — and the scan session receives exactly those rows while every other row carries (`framework/validation_cache.md` §Unit-scan row bookkeeping). An acceptance-item set change produces a new coverage row for the Step 5 Part 2 runnable-set assessment; a declared code surface that gained a file re-runs its declaration rows and the new file's surplus row before row scoping, because a new implementation file can change a Step 1 declaration verdict. For validate, the tooling compares each current per-object key's read set against the baseline catalog and the recorded change set: objects with a changed read set re-run, their groups re-run, and groups whose objects are all unchanged carry; Check 8 clause decisions are compared per clause by rule pins and recorded unit-spec basis pins, so unchanged clauses carry, clauses whose pins or basis regions changed re-run, a clause-only change selects the external group even with no object re-runs, and a missing or malformed basis record fails closed to its rule's clauses; a unit validate failure record derives a repair (failed objects re-run, all objects of an unattributed failed check, each finding's bound objects re-run, unchanged pass checks carry), while an unusable baseline, unrecorded current input, unattributable input, or a repair that cannot be derived covers the full four-group scope; a pass with pending invalidations re-runs those checks in the delta plan; a moved check-section standard re-runs its own group, a shared-document edit re-runs every group that reads it, and a moved final-synthesis standard re-runs the synthesis. Explicit `--rerun` overrides are added in both cases. A key the baseline never declared — a new acceptance item, a code file added since the baseline — has no evidence to carry, so it always runs.

Stable-only targets use the same rules with `target: stable`. Rule targets have no verify.

**Promise-model validity is a plan precondition.** A verify run's alignment work set is the acceptance items plus the always-present unit-level scan, so an item-less spec has no verifiable object. The promise model already forces this: coverage requires every promise to be covered by at least one acceptance item, and a unit without a real `promises:` list fails the shape check. `gate-plan` therefore runs the promise-model checks first for both the `validate` and `verify` gates and rejects any promise-invalid spec before any run state is written, with `specflowctl validate promise-model --unit <name> --layer <candidate|stable>` (the run's target layer) as the diagnosis entry — a pass cache with no spec-to-code evidence is never producible. The mechanical `specflowctl validate` promise-model check (Check 15) reports the same spec.

**One unit-level scan per run.** Step 1 (structural alignment) and Step 5 (implementation integrity and surplus detection) compare the whole unit, so the planner puts them in a single `unit:<unit>` coverage key: one scan session per run instead of repeating the unit-wide work in every item session. Step 5 is the whole step — its surplus analysis and its non-runnable assessment both belong to this session. The key is always part of a verify run's coverage set, tagged `alignment`. Its session is never batched with item or quality keys.

The scan is a fixed cost of roughly one item session (it reads the spec and the declared code surface once). A unit whose alignment work would fit in one or two item sessions is therefore slightly more expensive than a per-item-only approach — accepted deliberately in exchange for one rule that applies to every unit size, and paid back many times over on units with many acceptance items. The scan replaces the item sessions' own unit-wide pass, and its report must carry one `declarations.<class>:` line per structural declaration class, one `surplus:` line for Step 5's surplus analysis and one `non_runnable:` line for its non-runnable assessment (`framework/unit_verify_checklist.md` §Lens Body Skeletons) — so a declaration class or a whole half of Step 5 that the scan never examined is a rejected report, not a silent gap.

**Unit-scan rows.** The scan's checklist work is recorded as a row catalog so its delta scope is row-level rather than unit-wide (`framework/validation_cache.md` §Unit-scan row bookkeeping): one `decl:rules` row when rules are present, one declaration row per promise entry and per evidence-record section, one surplus row per declared code file, one non-runnable row per `runnable: no` item, and one coverage row for the Step 5 Part 2 runnable-set assessment. The coverage row's id is derived from the complete acceptance-item set, so any item addition, removal or content change produces a new row and re-judges that assessment. Provider contracts pin their consuming promise rows. A changed clause reopens the rule row. The catalog is derived mechanically and fixed at plan time. A full-report row set is the complete catalog; a delta/repair run re-runs the rows whose own pins no longer hold plus the catalog rows the baseline never judged — a declaration-row-set change reopens the surplus rows, a declared code surface that gained a file re-runs its declaration rows and the new file's surplus row because a new implementation file can change a Step 1 declaration verdict, and a failed record-level pin (the class standard) re-runs the whole conclusion — and the scan session's mission lists exactly the assigned rows. Submission rejects a report whose row set differs from that assignment, so a missing or foreign row is a submission error rather than a finalize-time dead run; an explicit `--rerun unit:<unit>` re-judges the whole catalog and is never narrowed to the derived row set. Row-level scope is derived only from a passing baseline conclusion: a baseline whose logical status is not `pass`, or whose aggregate verdict is `MISMATCH`, re-runs the whole conclusion, because a failed conclusion must be re-judged rather than carried. Its report carries one `row <row-id>: <verdict> — files: <files>` line per assigned row; the aggregate summary lines and the overall verdict line appear only in a full report. The aggregate verdict is recomposed from the rows, so the recorded verdict can never disagree with its own checklist bookkeeping.

### Input roles

- spec-derived `affects.evidence_files` entries are read-only verification evidence for the citing item: a file owned solely by another unit, or a spec document referenced by path (`framework/spec_writing_guide.md` §12). They join the run snapshot and the item session's read refs, but they never expand into `quality` coverage keys or operation write scope; the item judgment verifies only that the cited code or test file carries the behavior the item claims (see `framework/unit_verify_checklist.md` Step 2 → Evidence-carry check). A unit-owned test file is not evidence: it belongs on the code surface (`affects.files` or a directory `implementation_surface`), where it produces quality keys; a test file left off the declared surface is outside the graded surface and produces no quality key;

### Input Surface Mechanics

The derived target surface and the input manifest have different roles:

- spec-derived `implementation_surface` / `affects.files` entries define the verify `alignment` evidence and, expanded to their files, the verify `quality` coverage keys; a unit-owned test file declared on this surface is a quality subject, while a file another unit owns solely, or a spec document referenced by path (`framework/spec_writing_guide.md` §12), is cited through `affects.evidence_files` and produces no key;
- the input manifest (`--inputs-file`) adds evidence entries that every session may read and declare, but it never creates a coverage key;
- file, directory, and logical-reference forms of a manifest entry have the same semantics; directories expand into their repository-content evidence files only, and a file spelling that names a spec object — a unit main spec, a unit evidence record, or a rule file — is carried as its logical reference (`unit:<name>`, `unit:<name>:evidence`, `rule:<id>`), so a later layer move does not dangle the evidence a run recorded for it. A logical reference is resolved when it enters the snapshot: an entry that resolves to no file — for example an evidence reference spelled with its `.md` suffix — rejects the plan or extend with the offending ref, the resolution scope, and the expected spelling, instead of surfacing only at finalize's evidence assembly after the run has executed. Every physical path, including spec-derived paths, must resolve inside the project root; absolute external paths, lexical `..` escapes, and in-project symlinks that resolve outside the project are rejected before run state is written.

The manifest is scratch input, not evidence. It is a plain text file with one file, directory, or logical-reference entry per line; blank lines are skipped, and entries are used verbatim. Keep it under the project root's ignored local-state directory `meta/plan_inputs/` (the same tree as `meta/gate_runs/`; one file per plan, e.g. `verify-{unit}-candidate.txt`) or outside the repository: a manifest that is a repository-content file is rejected before the plan is fixed, so a scratch file can never enter the snapshot or a delta comparison. The manifest is consumed once by `gate-plan` — its entries become part of the run's immutable snapshot — and the orphan sweep clears the directory after every plan and after a successful `promote`, so a consumed manifest never accumulates; `specflowctl clean` clears it on demand and previews the same removal. No plan ever reads a manifest implicitly.

**Verify planning rejects an unusable code surface.** Before a verify run's input snapshot is fixed, `gate-plan` validates every acceptance item's `implementation_surface`: the exact `<pending>` placeholder is skipped (design-first), and every other value must be a single repository-relative code path — a file or directory that resolves to at least one real file (a directory expands to its repository-content files — the files Git tracks plus untracked files that are not ignored; ignored dependencies and build output are not part of the surface) and that is not a spec document. A semicolon list, wildcard pattern, nonexistent path, a directory with no repository-content files, or a value inside the spec tree — a spec document is a reference object, not a code surface — rejects the plan with the item id, the value, and the reason — the declared surface can never silently expand to zero files. The mechanical `specflowctl validate` Check 3 applies the same rule. `affects.files` declares unit-owned code too, so a spec-document value there rejects the plan on the same field-role rule with the item id, the value, and the reason; that field keeps its divergence tolerance, so a path that does not exist yet is still accepted (its existence rule stays validate Check 3's). The same fail-closed rule applies to `affects.evidence_files`: a cited evidence path that does not resolve — missing, empty, the `<pending>` placeholder, or a directory — rejects the plan before run state is written, and mechanical Check 3 applies the same rule. A plan also needs a verifiable object: when every acceptance item is the exact `<pending>` placeholder and no `affects.files` entry expands to a repository-content file, every item verdict is the Step 6 MISMATCH and the quality lens has no file, so `gate-plan` rejects the plan before run state is written with the pending item count and the backfill requirement (`framework/spec_writing_guide.md` §7). A partially backfilled spec still plans; its remaining `<pending>` items stay with Step 6.

This separation is part of the interface. Reports carry no path declarations: a session's evidence is the run's recorded input surface, and `read_refs` bound what the session may read.

**Partial-run scope is derived.** For verify, `gate-plan --mode delta` compares each conclusion's own record pins against current content: a conclusion whose file, region, protocol or invalidation state no longer holds re-runs, the current keys the baseline never declared run, and `--rerun` overrides are added; the rest carry. For validate, `gate-plan --mode delta` compares each current per-object key's read set against the baseline catalog and the recorded change set: an object not in the baseline catalog, a changed read set, or a changed read-ref region re-runs; a coverage group is selected when any of its objects re-runs, but its session receives only the re-run objects and every other object carries; Check 8 clause decisions are compared per clause by rule pins and recorded unit-spec basis pins, so unchanged clauses carry, clauses whose pins or basis regions changed re-run, a clause-only change selects the external group even with no object re-runs, and a missing or malformed basis record fails closed to its rule's clauses; every object changed (or an unrecorded/unattributable input) covers the full four-group scope; every evidence-record section is bound by its Keys block; `--rerun` overrides are added. The executor does not select the scope; it executes the planned coverage set.

### Session report contract

- every assigned check key appears exactly once with a verdict token from that check's allowed set: validate check tokens are defined by the owning checklist's Body format (`framework/unit_validate_checklist.md` §Body format (validate) or `framework/rule_validate_checklist.md` §Body format (rule validate)) and printed per check by the mission report contract; verify `alignment`: `ALIGNED | MISMATCH | CANNOT_DETERMINE`; verify `quality`: public `FACTS`, a design conclusion with `spec_requirements`, or an architecture conclusion with six assessments; every validate/verify verdict carries a non-empty reason, and a `quality` `unacceptable` conclusion carries a non-empty reason — the non-blocking design conclusions take their basis from `spec_requirements`; architecture conclusions take it from the six Dimension 8 assessments;

#### Report Field and Parse Contract

Each session report is the key-batch-scoped fragment of the gate's report. `gate-submit` parses it once into the session result:

- gate-specific session structure is complete: unit validate Check 5 reports its fixed sub-check lines (`5a`, `5b`, `5e`, `5h`), and the other validate groups (Check 10 is part of the `document` group) report their checks in the standard checks format; a verify `alignment` item session reports, per item, an `evidence` line, a `deterministic` line, `Part A`, and — for a MISMATCH — one inline finding block per retained mismatch, while the unit-level scan session reports one alignment verdict, one `declarations.<class>: checked=<n> — <result>` line per structural declaration class of Step 1, one `surplus: found=<n> — <result>` line for Step 5 Part A, one `non_runnable: count=<n> — <result>` line for Step 5 Part 2, one `row <row-id>: <verdict> — files: <files>` line per checklist row of the catalog (or only the assigned rows of a row-scoped re-run), and — for a MISMATCH — one inline finding block per retained mismatch; quality sessions follow `framework/shared_judgments.md`: one public or design block per file, or one architecture block per unit. Design and architecture conclusions, `gate_findings` and their P0/P1 findings must agree;
- findings receive stable run-scoped ids `{run_id}/{session_id}/F{n}` in report order (the run id is printed in the mission's `Run:` line);
- each finding is bound only to its actual report keys: alignment findings belong to their report key (the acceptance item, or `unit:<unit>` for the unit-level scan), quality findings to their `File:` block, and a validate session judging multiple report keys declares `Finding affects: {finding_id} = {check_key}[, {check_key}...]` for each finding, where `{check_key}` is a conclusion key written as the mission prints it in the session's `Checks:` line (for `validate@unit`, the check number). A single-check validate finding belongs to that check. Sharing a session never adds other failed keys to a finding;
- findings authored in a session report carry the shared finding block from the unified report skeleton (`problem:` / `evidence:` / `impact:` / `fix:` or `decision:` — with gate-specific extra lines; `quality` P3 findings use their `fact_anchor:` line as the evidence form). The block's detail lines are contiguous indented lines directly under the finding's entry line; `gate-submit` stores them verbatim and `gate-finalize` re-renders them when a finding is carried into a partial run;
- a unit validate check session whose run recovers a failure record also disposes every baseline finding the mission's `Baseline findings` section lists for it, one fixed line each: `Baseline finding: {baseline_finding_id} = fixed | not fixed | superseded — {evidence}`. `fixed` means the current content no longer has the defect; `superseded` means the specific claim no longer applies; `not fixed` means the defect is present — the finding keeps its baseline grade and the owning check reports FAIL. A `not fixed` finding bypasses the final synthesis: `gate-finalize` retains it verbatim with its baseline grade, and the failure record carries it under its original id so the next recovery plan re-injects it (see §Delta Runs → Failure recovery);
- a verify `alignment` MISMATCH finding identifies its report key (its acceptance item, or `unit:<unit>` for the unit-level scan) and carries its own finding block (`Problem:`, `Evidence:` with at least one spec-side and one code-side sub-line (each present side quoted verbatim; when a side is absent, its sub-line states the absence and the searched scope), `Impact:`, and exactly one of `Fix:` / `Decision:` matching the suggested direction, with at least one `Options:` entry for `Decision:`), plus root cause, suggested direction, severity, and confidence. One MISMATCH verdict carries one such block per retained mismatch, in report order.

The main agent presents the unified report generated from the accepted artifacts. `gate-finalize` derives the run-level header (`Result`, `Blocking promote`, `Key counts`, `Resolution counts`) and cache body; the main agent does not supply or recompute those values.

**Verify alignment report fields:** one set per retained mismatch finding block — `Problem: ...`, `Evidence:` followed by at least one spec-side and one code-side sub-line, `Impact: ...`, exactly one of `Fix: ...` (spec_gap / code_gap) or `Decision: ...` (needs_design / blocked) with at least one `Options:` entry, `Root cause: ...`, `Suggested direction: ...`, `Severity: P0|P1|P2|P3`, and `Confidence: high|medium|low`. Root cause and direction values are the Step 7 vocabulary in `framework/unit_verify_checklist.md`. `gate-submit` renders the finding block into the finding's detail lines: the entry line plus `problem:` / `evidence:` / `impact:` / `fix:` or `decision:` / `options:` / `root_cause:` / `direction:` / `confidence:`.

### Final synthesis

This is a semantic judgment, not a count of changed files or local findings. For a new target or an unusable baseline, assess the relationships present in the complete current design; do not declare `none` simply because no local defect is known. A declaration selects checks; it supplies no verdict.

**Execution scope.** Check only the assigned relationships between the current source parts and the accepted or carried judgments. Cite the relevant sides in the reason/evidence. Do not repeat local alignment, quality, or validate checks. When the relationship list is empty, the final session only disposes existing findings. A new relationship finding must link to a failed assigned relationship and affect its `relationship:<name>` key, plus any local keys actually implicated. A new canonical merge finding may consolidate existing findings without introducing a new local audit.

The final synthesis does not repeat every local check. It checks relationships between the sessions' conclusions and the shared source material.

For verify, also publish exactly one final quality conclusion for every `design:<unit>:<file>` and `architecture:<unit>` key, including carried keys. This assessment consumes the accepted reports and the final finding dispositions; it does not repeat the local review. `unacceptable` is required exactly when a gate-driving canonical P0/P1 finding affects that key. Otherwise the reviewer chooses `acceptable` or `needs_attention` with a reason. P2/P3 findings and a logical `fail` do not imply `unacceptable`, and a logical `pass` does not erase `needs_attention`.

A carried judgment's recorded decision is never rewritten by the synthesis; the reviewer judges whether changed evidence warrants a re-run.

A failed assigned relationship without a new retained finding also rejects it; validate findings must be P0/P1, while verify may retain non-blocking P2/P3 relationship findings.

Bracketed findings in the final synthesis are new synthesis findings; each carries one finding block on the indented lines directly under its entry line and must name at least one affected non-cross logical key (for `validate@unit` the check number; for verify the full coverage key — `item:<unit>:<item>`, `unit:<unit>`, `code:<file>`, `design:<unit>:<file>`, or `architecture:<unit>`; or a `relationship:<name>` key). A `merged` disposition identifies a duplicate, not a removal: following its target repeatedly must reach a finding that is retained in the final result. A failed relationship finding that restates a root cause already stated by an input finding is the same defect: the synthesis must dispose the input finding as `merged -> {new relationship finding}` with evidence that both state the same root cause. Retaining the relationship finding alongside the input finding it restates is a synthesis defect, not a second finding.

The final synthesis must:

1. dispose every input finding as retained, suppressed, merged, or regraded, with evidence for every suppression, merge, or regrade; every merge chain must terminate at one retained, regraded, or new finding, which is counted once with the merged findings' logical keys;
2. publish any new synthesis finding with severity, evidence, and affected check keys, and — for validate/verify — link every failed assigned relationship to a new retained finding;
3. cover the complete logical result set, including carried judgments in partial runs.

Each retained finding's severity is the severity assigned by the session that raised it. On retain or merge the final synthesis may raise a finding's canonical severity conservatively when the read evidence proves a larger impact, and it may lower a retained finding's grade through the §9.4 evidence-backed regrade — a `regraded` disposition naming a target grade strictly below the assigned one, never on a P0 (see `framework/severity_policy.md` §9). A suppressed or non-terminal merged finding has no canonical severity.

A gate-driving finding is one owned by this run's unit or unassigned; a deferred finding (owned by another unit) is retained for audit and routed, but does not mark its keys and does not block this run.

A run without final synthesis preserves each accepted quality conclusion verbatim.

#### Final Synthesis Mechanics

The final mission carries judgments, not transcripts: for every consumed session it supplies the session's verdicts or effective statuses, its findings with their stored details, its analysis, and its digest. It does not inline the accepted report or the per-file public observations. Public observations are the design sessions' input — a quality session states its file's facts, the design session disposes them, and a retained observation enters the result as a finding carrying its unit design reason. The synthesis disposes findings and relationships, so its mission grows with that work, not with the public-fact transcript.

A unit validate run executes one final session when it has assigned relationships to check, blocking P0/P1 findings to dispose, or a moved recorded synthesis standard to re-run; a verify unit run does so when it has assigned relationships, blocking P0/P1 findings, or a moved final-synthesis standard. Local PASS results do not remove assigned relationship work. A run with none of these conditions finalizes directly; rules have no final synthesis. The injected baseline findings of a validate recovery are not synthesis input — their owning check sessions dispose them (§Delta Runs → Failure recovery) and their baseline grades are canonical. Generate it with `specflowctl gate-mission --run <id> --final --format prompt` and submit it with `specflowctl gate-submit --run <id> --session cross --keys cross --report PATH`.

**Relationship scope at planning.** Before every unit full plan — and every delta plan where the coordinator wants to scope relationships — the coordinator compares the current change with the last applicable reviewed state and declares the relationships it touches through `--relationships name[,name...]`, or `--relationships none`. The flag is required for full unit runs and optional for delta runs. Select the names from the relationship tables below. The tooling fixes the selection in run state and rejects names outside the gate's relationship vocabulary. The tooling also assigns relationships mechanically: an external validate delta assigns the relationships that consume the changed refs, a unit validate repair assigns the failed baseline relationships (and the standing set when a local design or acceptance group re-runs), a full-scope plan assigns the baseline's standing relationships, and a verify repair assigns the failed baseline relationships.

**Incremental relationship work.** Each relationship reports its Cross item result; the tooling derives `Effective status: relationship:<name>` from the retained findings. Cache judgment schema 5 records the checked names and statuses. A full run carries unchanged passing relationship judgments from a usable baseline mechanically only when nothing changed; otherwise the standing conclusions re-run. A moved final-synthesis judging standard is such a change: the synthesis has no judgment record, so its standard is the cache's `standards.cross` entry, and a moved or missing entry re-runs the synthesis over the carried local results and re-checks every standing relationship. A verify delta re-checks only the standing relationships whose **consumed keys** re-ran: the final synthesis may record the exact local keys each relationship compared as optional `Cross item keys:` lines, and an older baseline without that record falls back to the relationship's coverage-key classes — `contract_consistency` consumes the declaration scan and code/design judgments; `data_definition_drift`, `state_machine_coherence` and `error_code_conflict` consume the declaration scan and code judgments; `cross_reference_integrity` additionally consumes acceptance-item judgments — and a relationship whose consumed keys all carried keeps its recorded verdict, while a changed pinned synthesis evidence input, a moved final-synthesis standard, or a relationship that failed re-checks. A validate delta or repair that re-runs the design or acceptance group re-checks the baseline's standing relationships the same way; a unit validate repair additionally re-checks every failed baseline relationship; an external-only delta re-checks only the consuming relationship, a relationship-only delta re-checks only the coordinator's selection, and a full-scope plan assigns the baseline's standing relationships. A run may have no local coverage keys and still require a relationship-only final session, or a synthesis-only final session when the recorded synthesis standard moved. New or changed relationships absent from the baseline must be selected by the coordinator.

The final synthesis result binds the digest of every consumed current result and carried judgment. The tooling derives the effective status of every logical check/item/file/relationship plus `cross` from the terminal retained set: for every non-cross logical key, `fail` if and only if at least one gate-driving retained P0, P1, P2, or P3 finding affects the key, and `pass` otherwise; the derived `cross` status exactly mirrors the synthesis verdict. `gate-submit` computes this map from the accepted synthesis's terminal retained set (the report carries no status lines to transcribe), stores it with the accepted session result, and binds the dependency digests automatically from run state. `gate-finalize` reapplies the accepted ownership records and canonical severities to the resolved terminal finding set and derives counts, blocking, result, and the carried judgment baseline only from the gate-driving canonical findings.

**Decision evidence is part of the recorded input surface.** The evidence a final synthesis reads (finding dispositions, ownership citations, relationship comparisons) is ordinary input-surface content: its files are cache entries like any other, so a change to it stales the cache and appears in the change report the validate delta plan consumes. For verify the accepted synthesis pins the supplied evidence files it actually cited (`synthesis_evidence` in the `GATE_JUDGMENTS` block), so a change to one of them re-runs the synthesis; a partial rewrite that carries a synthesis conclusion without re-running the synthesis preserves those pins. `cross` remains a summary status with no independent cache check entry.

An omitted input result or finding rejects the final synthesis. The coordinator cannot replace or override an accepted final synthesis.

**Final synthesis report contract.** In addition to its verdict, the final synthesis report carries:

```text
Finding disposition: {input_finding_id} = retained
Finding disposition: {input_finding_id} = suppressed — {evidence-backed reason}
Finding disposition: {input_finding_id} = merged -> {retained_finding_id} — {reason}
# Regrade (§9.4): lower one input finding's grade with evidence — the target
# grade must be strictly below the assigned one, never on a P0, and a finding
# in a blocking family (severity_policy §11.1) is never lowered:
Finding disposition: {input_finding_id} = regraded -> {P1|P2|P3} — {evidence-backed reason}
# The effective status of every logical key and `cross` is tool-derived from
# the terminal retained set — the report carries no status lines.
# Verify only, exactly once for every design and architecture key:
Quality conclusion: {quality_key} = acceptable | needs_attention | unacceptable — {basis}
[P0|P1|P2|P3] {location} — {new synthesis finding} (actionable|needs_decision)
Finding affects: {synthesis_finding_id} = {logical_key}[, {logical_key}...]
# Validate/verify only, one Cross item result per assigned relationship:
Cross item: {relationship_name} = PASS | FAIL — {reason}
# Verify only, optional: record the exact local coverage keys this relationship compared;
# a later verify delta re-checks the relationship only when one of these keys re-runs.
Cross item keys: {relationship_name} = {local_key}[, {local_key}...]
# The summary is the blocking verdict, not an item count: its token is FAIL
# exactly when a linked new cross finding is P0/P1. For verify, a failed item
# carrying only P2/P3 findings therefore keeps the summary as {passed}/{N} PASS.
Cross-check: {passed}/{N} PASS | FAIL — {reason}
# Validate/verify only, exactly once for every failed assigned relationship;
# a verify finding may be any severity, a validate finding must be P0/P1; the
# name is the bare relationship name the Cross item line prints, not its
# `relationship:<name>` logical key:
Cross item finding: {relationship_name} = {new_retained_synthesis_finding_id}
# Verify findings may be deferred to another unit by recorded ownership:
Finding ownership: {retained_finding_id} = owned_by {unit} — evidence: {read_ref}; reason: {one line}
```

There is exactly one disposition per input finding; the tooling derives exactly one effective status per logical check/item/file/relationship plus `cross` from the terminal retained set. Retained local findings are referenced by disposition instead of copied. A target that is suppressed, missing, self-referential, or part of a merge cycle rejects the synthesis. The terminal retained finding is counted once, and its final affected-key set is the union of its own keys and the source keys of every finding merged into it.

Finding ids are already visible in dependency results; a finding created by the report being authored uses the deterministic run-scoped id `{run_id}/{session_id}/F{n}` from its finding order (for example `20260916-101112-abc123/cross/F1`). Run-scoped ids are unique by construction across runs.

In `Finding affects:` lists, encode the value as one CSV record: quote any field containing a comma or double quote in double quotes and double each embedded double quote (for example the key `code:src/a,b.go` is written `"code:src/a,b.go"`).

### Deferred findings

A `quality` finding can therefore describe behavior whose **recorded ownership** belongs to another unit — the reviewed unit's own spec records a dependency-direction or boundary declaration (e.g. "child-run semantics are defined by the agent unit"), or another unit's spec records the behavior (reachable as ownership evidence when the coordinator listed it in the `gate-plan` input manifest). Such a finding must not block a unit that cannot legitimately repair it, and it must not be dropped.

A deferrable finding is a `quality` finding — every logical key it affects belongs to the quality lens, including carried judgments and merged source keys. Nothing else is deferrable: an item finding, a merge containing one, or a finding mixing quality and non-quality keys stays unassigned and drives this unit's gate. The tool validates the record's mechanics; whether the cited document really records that ownership is the executor's judgment. A finding without a record is unassigned and drives this unit's gate — deferral without recorded evidence is not available, so a real problem cannot be routed away by assumption.

The owner's final synthesis must dispose every pending deferral exactly like an input finding — `retained` makes it the owner's own finding (and it blocks the owner if P0/P1), `suppressed` with a reason drops it, `merged` folds it into a retained finding, and a new ownership record re-routes a quality deferral to a third unit. A pending deferral whose key is not a logical key of the owner's run — a file outside the owner's verify surface, or an item absent from the owner's current spec — cannot be retained or re-routed: the synthesis must suppress it with an evidence-backed reason, and the state signals a spec-surface inconsistency — the owner's spec should declare the behavior and its current implementation location.

Deferral never overrides spec-first: code with no recorded design remains a finding, and without recorded ownership evidence it stays unassigned and blocks. The dimension changes only the route — a unit's own debt stays with the unit; another unit's recorded debt goes to that unit's round.

#### Deferral Routing Mechanics

A unit's verify `quality` surface is the code its spec declares, and one physical file can carry the behavior of several units. The ownership dimension resolves this routing:

- **Ownership records are evidence-backed.** The final synthesis writes one `Finding ownership: {finding_id} = owned_by {unit}` record per deferred finding. The record names a terminal retained finding, cites a read ref inside the final synthesis's `read_refs`, and states its basis in its reason: the recorded ownership for a quality finding.
- **Deferral routes, it does not delete.** A deferred finding stays in the report (`framework/unit_verify_checklist.md` §Output Format → Report skeleton and field definitions, `Deferred to {unit}:`) and in the cache's `GATE_JUDGMENTS` block as `deferred_findings`, but is excluded from the severity counts, from the blocking decision, and from the per-key effective-status closure. The reviewed unit's cache can pass while the finding is pending elsewhere.
- **The deferral is handed to the owner's next verify.** `gate-finalize` writes each deferred finding to the repository's deferred-findings ledger (`framework/validation_cache.md` §Format → Deferred-findings ledger), keyed by owner unit. The owner's next verify plan (`gate-plan --gate verify --unit {owner}`) loads the owner's pending entries into the run, rebinding source-unit `design:<unit>:<file>` and `architecture:<unit>` keys to the owner, while preserving the finding id, source unit and source run. Public code and relationship keys keep their existing identities. Pending findings appear in the plan output and in the `gate-mission` context (the final synthesis always, the matching `quality` sessions as well). The entry is consumed when the owner's run finalizes.
- **Deferred findings are not carried.** A unit's judgment baseline carries only its gate-driving findings; deferred findings live in the ledger, not in the carry chain. A later partial run of the reviewed unit neither re-disposes nor re-defers them. When a later verify of the reviewed unit re-reviews the deferred file, its fresh judgment supersedes its own older deferrals for that file, and re-deferral writes a new ledger entry.

Promote does not read the ledger: a pending deferral is verify-routing state, not a gate condition. It becomes a gate condition for the owner when the owner's next verify loads and disposes it; until then it stays visible in the plan output, the `gate-mission` context, and `fresh`.

### Execution topology

Coverage keys define what must be judged and how coverage is tracked. The declared execution policy is **one independent reviewer session per agent-joined batch; the reviewer is read-only on repository content** (its only writes are its own report at the mission's Report path and the mission's single `gate-submit` command): the tooling derives the run's reviewer units by report kind and lens, and the coordinator joins the units of one lens and kind into a session and missions it — splitting a session's key set only when a session declares it exceeds that session's capacity (§Session capacity) — but a session never mixes lenses, and the judge of every key is a fresh subagent, never the main agent. A session's mission may carry the accepted results of the sessions it consumes — that is the designed input for the final synthesis — but the sessions themselves remain separate. This keeps reviewer independence an execution property: the executor must not hold the context in which the spec was written. The policy is declared, not mechanically verified: no run or session field records worker or platform identity, and the tooling verifies content and state, never execution shape (see §Guarantee Boundary).

## Guarantee Boundary

The gate chain combines two property classes. Only the first is mechanically checkable by the runtime-neutral tooling:

**Core-mechanical guarantees** — verified from artifacts at gate-plan, gate-submit, gate-finalize, `fresh`, and `promote` time:

1. **Input snapshot consistency** — every accepted judgment's evidence basis is byte-exact within each input's declared identity: the run's input snapshot (fixed at `gate-plan`, before execution) verifies at `gate-finalize` — own spec, evidence record, rules, extra inputs, and code files resolve to recorded whole-file CIDs, compared byte-for-byte. A provider unit main-spec read ref is bound by the fingerprints of the consumed promise contracts in the target promise scope, not by its whole-file bytes: a provider narrative, acceptance-item, or unconsumed-promise edit, and a layer move with unchanged contracts, is not drift; a recorded consumed contract fingerprint change is content drift, while a consumed promise appearing or disappearing on the provider ref or an unresolved consumed contract is a structural divergence; a read-only published provider comparison copy on a candidate validate carries no snapshot identity. Mid-run content drift on a full run salvages the run instead of discarding it: the result is persisted with the affected report keys recorded as `invalidated_checks` — for whole-file drift the coverage keys whose plan-time read set intersects the drift, for provider contract drift the checks/objects whose declared read set names `provider:<promise-id>` (validate check-group objects and verify promise-consuming item/unit-scan keys) rather than the whole coverage group (a verdict can only be influenced by material its session read, and the read set is enforced at `gate-submit`), the drifted whole-file evidence keeps its plan-time hash, a drifted provider promise pin records the salvage marker, and the invalidated keys are never carried. A salvaged pass cache is `STALE` until its recovery plan re-runs the invalidated keys (validate: `revalidate` including the pending keys; verify: `reverify`, whose plan derives the repair); a salvaged failure record keeps its blocking findings (`BLOCKED`, or `STALE` with the findings named when its evidence also changed), and the next plan re-runs the failed and invalidated judgments together (a unit validate repair, or the full scope when the repair cannot be derived). A structural divergence (the input surface itself changed, including a provider whose consumed promise can no longer resolve or a consumed promise appearing/disappearing on an existing provider ref) and any drift on a partial run discard the run
2. **Coverage** — every coverage key is covered by exactly one accepted session (plus carried baseline judgments for partial runs); the assembled cache covers every key's report keys (validate additionally requires the evidence record when present). The code surface cannot be empty by accident: verify planning rejects any non-`<pending>` `implementation_surface` that yields no file — a missing path, or a directory with no repository-content files (§Coverage Model → Input roles) — and rejects an all-`<pending>` spec that resolves no code file at all, because it has no verifiable object; a partially backfilled spec still plans, and its remaining `<pending>` items are judged by Step 6 as MISMATCH
3. **Output structure** — the report and cache carry the required fields per the gate's own checklist
4. **Result closure** — when the run requires one (unit validate: assigned relationships, blocking P0/P1 findings, or a moved recorded synthesis standard; verify: assigned relationships, blocking P0/P1 findings, or a moved recorded synthesis standard), the final synthesis is bound to the accepted session-result digests; `gate-finalize` derives result, blocking, counts, and statuses without coordinator-supplied judgment; a deferred finding's ownership record cites evidence inside the final synthesis's read refs and a unit that exists, so a deferral can never route a finding to nowhere
5. **Cache closure** — the derived result is persisted and checked through the fresh → promote chain

**Runtime-dependent properties** — the required execution shape, not observable from repository artifacts:

1. the run executes in an independent context — the executor does not hold the context in which the spec was written
2. a real separate worker executes it — not the main agent itself
3. the executor is read-only on repository content — it writes only its own report at the mission's Report path and runs the mission's single `gate-submit` command; it makes no repository-content modification, runs no other state-changing command, and launches no further sub-agent

Session, worker, and permission are runtime-internal concepts; runtime-neutral tooling cannot observe them. A marker written by the run itself (`session_id`, `worker_id`, a read-only claim) is a self-report, and the writer is the party whose independence is in question — self-reported execution shape is not evidence and must not enter any cache or report. The independence requirement remains in force as an execution policy: it is what keeps a verdict from being self-approval, but it is a premise of judgment quality, not a mechanically proven premise of the gate. No report may claim "independence verified".

**Declared vs attested:** independent execution is **declared** — required by the framework rules and held by executor discipline; this is its status today. It would be **attested** only if a signature from a provider the core trusts covered the execution facts. No attestation provider exists today, and none is required for the gates to run. If stronger assurance is ever needed, the only admissible mechanism is a runtime-neutral, property-based interface — input snapshot, executor isolation, write capability, output digest, provider, signature — implemented by runtime or CI adapters; core verifies trusted provider signatures only. A platform-specific session field or unsigned metadata is never `attested`.

## Sub-agent Prompt Assembly

### Mission assembly and submission

Pass each `--keys` list as one CSV record in one argument. Keep JSON `reviewer_batches` as arrays until encoding. Quote any CSV field containing a comma or double quote in double quotes, and double each embedded double quote. Use the same field encoding for `--paths`, `files:` and `Finding affects:` lists. For example, the two keys for `src/a,b.go` form `"code:src/a,b.go","design:auth:src/a,b.go"`. The printed commands also quote shell arguments so spaces stay inside the argument. Run the generated command verbatim. A single `File:` header and a scan row ID keep the literal key.

For every coverage run (full, delta, or repair), `specflowctl` generates the session mission. The main agent does not assemble a prompt from this document or from `framework/validation_cache.md`. It plans the run with `gate-plan --format json`, reads the `reviewer_batches` and `split_required_keys` fields of `gate-status --run {run_id} --format json` — the batches are computed, not chosen, and the coordinator joins the units of one lens and kind into a session before missioning it, splitting a session's key set only when a session declares it exceeds that session's capacity (§Session capacity) — and for each batch runs `gate-mission --run {run_id} --keys {k1,k2,...} --format prompt` and passes that output verbatim to one independent reviewer that is read-only on repository content. **Sessions whose batches are ready launch concurrently**: the coordinator does not serialize independent sessions into waves and does not wait for one batch's results before launching a batch that does not consume them — a capacity probe's result unblocks only the batches whose split it decided, and every other session launches with them. The mission is delivered in one of two ways: short missions may be passed verbatim; the default is to write the mission unchanged to a scratch file that is not a repository-content file — inside the run's own state directory `meta/gate_runs/{run_id}/`, removed with the run when it concludes or is swept, or outside the repository — and give the reviewer the path, the reviewer reads that file in full; the file is the mission, not evidence. The coordinator **does not read the mission body into its own context** — `gate-status --run {run_id} --format json` exposes the batch keys the coordinator needs, and `gate-mission --out PATH` writes the mission to a file and prints only a confirmation; `gate-mission --format json` is the complete mission (including `protocol_inline` and the report contract), so reading it back into the coordinator's context only to paste it into the reviewer is forbidden waste. Do not place missions directly under `meta/` or under `meta/plan_inputs/`: undeclared entries directly under `meta/` are removed as strays and `meta/plan_inputs/` is cleared at every sweep point. A report-kind rejected session's regenerated mission includes the latest `gate-submit` rejection reason so the independent reviewer can correct the complete report, and the correction goes back to the **same reviewer session**: the coordinator sends the rejection reason and the regenerated mission to the session that produced the report for a corrected resubmission; a new reviewer session is launched only when that session cannot continue. An input-kind rejected session is not re-missioned: `gate-mission` refuses it and the coordinator replans the run instead (`gate-status` reports next action `replan`). The reviewer writes the report to the mission's `Report path` and submits it with the mission's `gate-submit` command; the coordinator verifies the accepted state and never submits the report text on the reviewer's behalf. The coordinator repeats mission/execution over the remaining uncovered keys, and — when the run requires a final synthesis (unit validate: relationships are assigned, blocking P0/P1 findings exist, or the recorded synthesis standard moved — a P2/P3-only run whose synthesis standard has not moved does not synthesize; verify: relationships are assigned, blocking P0/P1 findings exist, or the final-synthesis standard moved) — runs `gate-mission --run {run_id} --final --format prompt` (the synthesis reviewer submits it with `gate-submit --session cross --keys cross`), and runs `gate-finalize` only when `gate-status` reports next action `finalize` (full coverage and, when a final synthesis is required, an accepted final synthesis). The coordinator never supplies gate verdicts or cache fields.

`gate-plan` and `gate-status` JSON expose the run identity, coverage progress, next action, and — while the next action is `execute` — the tooling's computed reviewer units (`reviewer_batches`, one per report kind and lens, or per reviewed file for verify quality; the coordinator joins the units of one lens and kind) together with the keys whose assigned batch a session declared over capacity (`split_required_keys`). JSON and text use the same next-action decision: `replan` when an open run has a session rejected for an input/run-state failure (the coordinator replans the run; no reviewer units are offered), `execute` while coverage is incomplete, `synthesize` when a unit run requires a final synthesis (unit validate: assigned relationships, blocking P0/P1 findings, or a moved recorded synthesis standard — a P2/P3-only run whose synthesis standard has not moved never synthesizes; verify: assigned relationships, blocking P0/P1 findings, or a moved final-synthesis standard) and none is accepted, `finalize` when ready to publish, and `none` after completion or invalidation. Rule runs never synthesize; both mission generation and submission reject `cross` for a rule target. `gate-mission --format json` exposes the mission as structured data: run and target, the session's `check_keys`, `read_refs`, the unit scan's assigned row catalog (`scan_rows`), dependency judgment records and carried judgment records (session id, kind, status, digest, verdicts, findings, analysis, effective status; design missions additionally carry the public observations they must dispose, no other consumer receives them — carried records publish their effective status in place of verdicts), pending deferred findings, semantic checklist location, the inlined session-specific protocol sections (`protocol_inline`), the shared judging documents the reviewer may read (`shared_standard`), read-only constraints, mission context, report contract, and submission command. A report-kind rejected session additionally has `last_rejection` with the latest rejection reason and `last_rejection_kind` `report`; a first-attempt session omits both, an input-kind rejected session is refused by `gate-mission` (it requires replanning), and `gate-status` exposes both fields — including `input` — on its session view. A multi-key session that declared itself over capacity is recorded as `over_capacity` (terminal, its keys left uncovered), and `gate-status` reports those keys as needing a split; a single-key batch is atomic and cannot declare it. A mission carries exactly one session batch and corresponds to one independent reviewer session (see §Execution topology). `--format prompt` renders the same mission as text ready for the reviewer. The default mission format is `prompt`.

**The mission carries its session-specific standard inline and names the shared standard.** A mission inlines the protocol sections that belong to the session (`protocol_inline`) and names the deployed protocol documents that make up the rest of its judging standard (`shared_standard`). The reviewer reads a shared document when an inlined rule refers to text the mission does not reproduce; protocol text, inlined or read, is instruction and never evidence. Only judging text enters the fingerprint. The mission still shows the complete instructions, including nested report and execution sections excluded from the fingerprint. Unit validate binds each coverage group to the shared judging baseline plus its own judging text from the check sections; verify binds each session class to the shared verify baseline plus the judging text from its inlined sections, so a change to a Step criterion re-runs the sessions applying it and a shared criterion change re-runs every verify class; the final synthesis has no judgment record, so the cache binds its class under `standards.cross`; rule validate binds the whole protocol-document standard. The section-to-session mapping is fixed in the tooling per session kind (unit validate checks: the assigned `Check` sections plus the prerequisite, execution rules, `Severity handling`, and `spec_writing_guide.md` §15.2; rule validate checks: the assigned `Check` sections plus the execution rules, target-layer applicability, `Severity handling`, and §15.2; verify item sessions: Steps 2, 3, 4, 6, and 7 plus the read prerequisite; verify unit-scan sessions: Steps 1, 5, and 7 plus the read prerequisite; verify quality, design, and architecture sessions: the Quality Lens Standard including Dimension 8; the final synthesis: `verification_scope.md` §Final synthesis and §Relationship vocabulary plus the severity levels, blocking relationship, and severity consistency sections of `framework/severity_policy.md`, and for validate additionally `unit_validate_checklist.md` §Extraction re-verification and `spec_writing_guide.md` §15.2). Extraction is fail-closed: a section the deployed documents no longer provide aborts mission generation instead of degrading the mission back to a document pointer.

### Check / session scope

The session's `check_keys` are the only current judgments to execute. Delta and repair missions never ask a reviewer to repeat a carried judgment. `read_refs` are the session's evidence inputs; the semantic checklist path is a protocol reference, not evidence. Reports carry no dependency declarations: `gate-finalize` records the run's whole input surface (whole-file hash + chunk sequence per file, one marker per executed judgment key).

The reviewer reads the named checklist for semantic judgment: unit/rule validate checks, verify `alignment` (an item session: Steps 2, 3, 4, and 6; the unit-level scan session: Steps 1 and 5; either session completes Step 7 for the mismatch it raises), or verify `quality`. The final synthesis additionally reads `framework/severity_policy.md` §9. The mission supplies execution instructions and the text report contract, including the required fields and conditional lines. Report-contract data and `gate-submit` share the same fixed-field definitions; dynamic synthesis consistency remains mechanically checked at submission. A generated template is a filling aid, not evidence or a second semantic protocol.

The main agent launches the reviewer in a genuinely separate session that is read-only on repository content, sends the generated prompt verbatim, and verifies the accepted result. The reviewer may read files, search by pattern, run read-only git queries, and run the read-only framework inspection subcommands its checks instruct it to run (`specflowctl deps`, `specflowctl surfaces`, `specflowctl validate candidate`, `specflowctl lint`); it writes only its own report at the mission's `Report path` and runs the one `gate-submit` command the mission prints. It must not modify repository files, run other state-changing commands, or launch sub-agents. Tooling checks the submitted artifact and its bound inputs, but cannot observe who executed the session (see §Guarantee Boundary). Reviewers never write cache files, judgment records, or run state directly; the only state transition they trigger is their own report's submission.

Focused unit checks use the same missions. Targeted rule checks run directly in the main agent session.

### Relationship vocabulary

The final synthesis checks relationships between the sessions' conclusions and the shared source material. Each assigned relationship is stated exactly once; each failed result links to a new retained finding. The tables below define the available names, not a mandatory full checklist.

#### Plan-Selected Names and Disposal

The final session checks only the names selected by the plan, then disposes existing findings.

#### Verify synthesis items

Checks for consistency between the affected source parts (spec sections, producer/consumer code, or their shared definitions):

| Check | What it looks for |
|-------|------------------|
| Contract consistency | Do affected producers and consumers use the same behavior and endpoint contract? |
| Data definition drift | Do affected source parts agree on field names, types, units, and enum values? |
| State machine coherence | Do affected transition rules agree across the participating source parts? |
| Error code conflict | Do affected source parts agree on error codes and the conditions they represent? |
| Cross-reference integrity | Do affected references resolve to the claimed definitions or behaviors? |

**Output:** the assigned per-relationship results, a finding link for each failed result, finding dispositions, and any new synthesis findings (the effective logical statuses are tool-derived from them). A failed relationship always reports its Cross item as `FAIL` and links one new retained finding through `Cross item finding:`, at any severity. The `Cross-check:` summary is the blocking verdict, not a copy of the item results: it is `FAIL` only when a linked new cross finding is P0/P1, so a failed relationship carrying only P2/P3 findings renders the summary as `<passed>/N PASS` while its item shows `FAIL`.

##### Verify Synthesis Report Keys

Fixed report keys, in table order: `contract_consistency`, `data_definition_drift`, `state_machine_coherence`, `error_code_conflict`, `cross_reference_integrity`.

#### Validate synthesis items

After the local validate sessions resolve:

| Check | What it looks for |
|-------|------------------|
| Design × Constraints | Does the design (Check 2) respect the global constraints and bound rules (Check 8)? |
| Coverage × Scope | Does the acceptance coverage (Check 5) actually prove the declared scope (Check 3)? |
| Cross-unit cohesion | Do individual unit decisions (Check 7) align with the combined design intent? |

**Output:** the assigned per-relationship results, a finding link for each failed result, plus the same complete disposition and relationship-result contract (the effective-status map is tool-derived). A local failure may be suppressed only when the final synthesis demonstrates that it is a false positive against the complete source set; the suppression remains visible in the audit body but is excluded from retained finding counts.

##### Validate Synthesis Report Keys

Fixed report keys, in table order: `design_constraints`, `coverage_scope`, `cross_unit_cohesion`.

## Delta Runs

A delta run (`revalidate@{unit}`) restores a stale or failed unit validate cache. Its re-run scope is **derived by the tooling from recorded content hashes and recorded judging-standard fingerprints**; there is no reviewer and no coordinator scope decision.

- **validate** derives its re-run scope from the recorded per-object catalog and the per-group standard comparison. Each object key (`item:*`, `promise:*`, `section:*`, `contradiction:*`, `rule:*`, `file:*`, `global:*`) records the exact spec or external refs its judgment depends on; the catalog covers the spec's declared fields, the unit's evidence record for whole-unit judgments, plus every formal rule reference — a stable global rule applies by default and is never declared in `rule_refs`, so the catalog adds an object per derived rule ref (supplemental rule files do not add formal objects). Rule alignment is one object per rule × `##` section plus one `rule:<id>:evidence` object and one `global:rule-interactions` object for a cross-section violation; cross-unit consistency is one object per consumer promise × provider promise; Check 3 keeps `global:scope` because goals and non-goals are free narrative. Clause judgments in `rule_clauses` are Check 8’s freshness and carry unit: each records its rule pins and the unit-spec basis it relied on, so a partial run carries clauses whose pins still hold and re-runs only clauses whose rule pins or recorded basis changed, with a missing or malformed basis record failing closed to the affected rule’s clauses. Rule × section objects remain execution and attribution batch hints for Check 8 and are not forced open merely because a clause re-runs; clause-only work still selects the external coverage group and re-judges Check 8 with no assigned catalog objects. Every evidence-record section declares a `Keys:` block with exactly one `item:<id>` (and the design section that sources the item reads it). A `file:` read compares the recorded `file_presence`, so an added or removed declared `affects.files` or cited `affects.evidence_files` file re-runs Check 6/9. `gate-plan --mode delta` re-runs an object when it is not in the baseline catalog, its read set changed, or a read ref's region changed (a baseline read ref that no longer resolves in the current document counts as changed, fail closed); a removed object leaves the catalog; a coverage group is selected when any of its objects re-runs, but its session receives only the re-run objects and every other object in the group carries. When any object of a check carrying recorded P2/P3 advisories re-runs, that check also re-runs each advisory's bound objects for that check (`AffectedObjects` filtered by object check), falling back to every object of the check when the advisory has no bound object for that check, so the session re-judges the advisories instead of dropping them (see `framework/validation_cache.md` §Advisory carry). If every object re-runs, the plan covers the full scope and records `basis: full`. A unit validate failure record derives a repair: failed objects re-run (all objects of an unattributed failed check), persisted invalidations are forced, each baseline P0/P1 finding forces its bound objects (all objects of its check when unattributed), unchanged pass-check objects carry by the ordinary read-set comparison, and the plan records `basis: repair`. A catalog object added or removed after the failure record follows the same object comparison: a new object re-runs (a carried check containing it is re-judged over that batch rather than failing the plan), a removed object leaves the catalog, and readers of a removed ref re-run. A salvaged pass cache with pending invalidations re-runs those checks in the delta plan; an unusable baseline, a current input the baseline never recorded, an input the plan cannot attribute to the unit's own spec union, or a repair that is not cheaper than the full plan also covers the full scope. A moved check-section standard re-runs every object of its group and carries the other groups; a shared-document edit moves every group, so every object re-runs and the plan reaches the full scope through the all-objects rule; a moved final-synthesis standard re-runs the final synthesis over the carried local results. Rule, provider, and evidence-record changes are matched to the run's actual references, never to path substrings. The planner compares the estimated cost of the selected sessions plus the re-run object batch and planning/merge overhead against the full plan's cost and upgrades to full when the delta is not cheaper. The plan prints the forced checks or bound objects with their object counts, the re-run/carried object counts, the cost inputs, and on a full upgrade the checks/objects it would have carried. There is no fixed percentage threshold.
- **verify** re-runs exactly the conclusions whose own judgment-record pins no longer hold — a changed file or structural region, a moved review protocol, an explicit invalidation, or a missing record — and carries every other standing conclusion. The records are the scope decision.

Either outcome is a complete-coverage run. A subset plan re-runs the changed objects (a group session may judge only its re-run objects) and carries every untouched object over from the previous run; the full-scope outcome re-runs every object and carries nothing. The cache records which run wrote it, not how many objects carried. For a **validate** delta, a subset plan records `basis: delta` and the full-scope outcome records `basis: full` (the plan upgraded to a full run); a unit validate repair records `basis: repair`, or `basis: full` when the repair upgrades to the full scope. For a **verify** delta, `basis: delta` is recorded from a pass baseline even when every conclusion re-runs and none carries; a verify repair records `basis: repair`; `basis: full` on a verify cache means the full `verify@{unit}` command, never `reverify@{unit}`. Promote trusts a delta cache exactly like a full one — a carried validate judgment because every read ref recorded for that object is unchanged at finalize; a carried verify judgment by its own unchanged record pins (see §Trust statement).

**The catalog is a declared approximation.** The validate object catalog is derived from the spec's structured fields and the run's derived references. It is an over-approximation of each judgment's inputs as declared by the framework, not a semantic proof: a dependency that no declared link captures is not detected by the delta. The delta is therefore complete relative to the catalog, not semantically complete. A full run re-asks every judgment against the current content and is the only recalibration. The validate planner does not currently report a change that only a whole-spec judgment reads; that is the residual risk, not a mechanical failure.

### Change detection

`gate-plan` compares the baseline cache's recorded input surface against current content:

- Each recorded file carries its whole-file hash and its ordered content-defined chunk sequence (`chunks`); a file whose hash still matches is unchanged.
- A changed file is diffed against its recorded chunk sequence — ordered and bidirectional (LCS alignment): edits, insertions, deletions, moves, and reordered blocks all appear in the change set, with current-file line positions. A new file is entirely "added"; a vanished file is "removed".
- For **validate**, the report feeds the per-object comparison: each object key records the spec or external refs its judgment depends on, and an object re-runs when it is not in the baseline catalog, its read set changed, or a read ref's region changed. Check 8 clause decisions are compared by their recorded rule pins and unit-spec basis pins: a clause re-runs when its rule pins changed or its recorded basis region no longer resolves to the same content, a clause-only change selects the external coverage group, and a missing or malformed basis record fails closed to its rule's clauses. An evidence-record section's region is compared through its `Keys:` ref. A holistic object's read set carries `unit:<unit>` and, when the unit carries an evidence record, its evidence ref, so any own-spec change re-runs it; a declared file's presence is compared against the recorded `file_presence`. Current inputs the baseline never recorded join the report as added entries and have no judgment to carry: a new own evidence record or declared extra input covers the full scope, while a newly published stable global rule re-runs the derived rule object (the `external` group). An input the plan cannot attribute to the unit's own spec union also covers the full scope.
- For **verify**, the change set is audit material only. Scope comes from comparing each conclusion's own pinned evidence against current content, so a file the run merely read — including a newly supplied evidence input — never re-runs a conclusion, and a changed dependency of no conclusion changes nothing. A file the key now requires — a new file in a declared surface — is not "merely read": it re-runs every conclusion whose key requires it (see §Verify scope and the mechanical floor).

A cache without the required chunk evidence is missing required recorded evidence: a validate plan covers the full scope, and a verify plan directs a full run. A run with no work to do is fresh: verify reports "cache is fresh — no conclusion's evidence changed", validate reports "cache is fresh — no changes".

### The validate delta boundary

`gate-plan --mode delta` for a unit validate decides the scope in this order:

1. No cache → the full command is required.
2. The cache exists but is unusable, has neither a pass nor a usable failure record, or records no per-group judging standard → full scope. A cache that records the per-group standards proceeds to the standard comparison in step 3.
3. The planner compares each group's recorded standard with the deployed one: a moved check-section standard selects every object of its group, a moved shared-document standard selects every group, and a moved final-synthesis standard marks the final synthesis for re-run over the carried local results. A group whose standard still matches proceeds to the object comparison, and a synthesis conclusion whose standard still matches carries.
4. A current own input the baseline never recorded (a new evidence record or declared extra input), or an input the plan cannot attribute to the unit's own spec union → full scope.
5. Otherwise the per-object comparison selects the re-run objects and the coverage sessions that carry them, and Check 8 clause work selects the external coverage group for clauses whose rule pins or recorded basis pins changed: every object selected → full scope; no object selected, no clause re-run, no `--rerun` key given, no relationship assigned, and no synthesis re-run → `cache is fresh — no changes`.
6. The planner compares the estimated delta cost (selected sessions + the re-run object batch + planning/merge overhead) against the full plan and upgrades to full when the delta is not cheaper.

The decision is a content comparison, so the same input always yields the same scope. `gate-plan` prints the planned scope before execution. A rule target has no delta: the rule file is its own content, and its only external input is the global rule set, so rule recovery is always the full confirmation run.

**Relationship assignment.** A delta that re-runs the design or acceptance group re-checks every standing relationship: those groups feed each relationship's local side (Checks 2, 3, 5), so a changed local result invalidates every relationship conclusion. An external-only delta keeps the precise mapping: a rule change re-checks `design_constraints` (design × Check 8), a provider change re-checks `cross_unit_cohesion` (Check 7 × design intent), and the other relationships' local content is unchanged, so they carry. A relationship-only delta (no local group selected) re-checks only the relationships the coordinator assigns, and the standing ones carry. A unit validate repair follows the same mapping and additionally re-checks every failed baseline relationship. A full-scope plan assigns the baseline's standing relationships, and the coordinator's `--relationships` selection may add more.

### Verify scope and the mechanical floor

**Verify scope.** Every conclusion re-runs exactly when its own judgment record no longer holds. Two things decide that, and the delta planner and the gate's merged freshness check use the same rule: the record's pins — its files, structural regions, review protocol and referenced records — still hold, **and** the evidence the key currently requires is still inside the evidence the record read. The second half catches a declared surface that gained a file: a new code file under an item's or the architecture record's declared surface makes that conclusion re-run, and under the unit scan's declared surface it makes the declaration rows and the new file's surplus row re-run, because those conclusions never judged the new file. The record pins its object: a public code record covers the reviewed file (rule compliance is owned by the unit's clause/`decl:rules` judgment); an acceptance-item record covers its item region, the Design Narrative blocks the item declares as `source`, and its code dependency: when the item report declares `Code basis` anchors (`path#symbol`), the record pins those symbol regions and their transitive same-package declaration closure — called functions/methods, referenced types and methods on those types, and package vars/consts — (with the declared code surface as fallback when the declaration is missing, non-Go, or unresolvable), otherwise the whole declared code surface (its `implementation_surface` plus its `affects.files`), so a change to a declared code symbol — or to a source block it projects — re-runs the item even when the item text is unchanged, while an unrelated function-body edit carries; a design record covers the reviewed file and **exactly the spec anchors its report declares** — one `Spec basis` line per anchor, each naming the anchor's exact text: a promise entry id (`region:promise:<id>`, the promise's `- id:` line through the line before the next promise's, located by id), or the heading text of a `##` section (`region:section:<heading>`) or of a `###` or deeper narrative block (`region:subsection:<heading>`), where heading text is the heading line without its leading `#` markers and surrounding space (the heading `### 3. Data Structures` is named `3. Data Structures`) — so an acceptance-item or narrative edit the design judgment never declared re-runs nothing, while an edit to a declared anchor re-runs it, and an anchor that no longer resolves (a renamed or removed heading, a renumbered or deleted promise) re-runs it too; an architecture record covers the declared code surface's structural surface (package, imports, and top-level declaration kinds, signatures, type shapes, and constant/variable values; whole-file fallback for languages without a structural parser) and **exactly the spec anchors its report declares** (the same `Spec basis` mechanism), so a structural code change reopens the assessment while an edit inside a function body or an undeclared spec edit does not; the unit-level alignment scan records its checklist work as rows (§Unit-scan row bookkeeping) — a promise or evidence declaration row pins its spec region and the structural surface of the code files it was verified in (a promise declaration row also pins its consuming promise's provider contracts), the `decl:rules` row pins the unit's own spec and the declared implementation surface whole-file because rule compliance reads implementation behavior, a surplus row pins its code file and the complete declaration catalog, a non-runnable row pins its item region, and the coverage row pins the complete acceptance-item set for the Step 5 Part 2 assessment — so a change re-runs exactly the rows that read it; a declared code surface that gained a file re-runs the declaration rows and the new file's surplus row because a new implementation file can change a Step 1 declaration verdict, while unaffected Step 5 rows carry. A changed file that no conclusion pins — a file the run merely read, or a newly supplied evidence input — re-runs nothing. A re-run public record pulls its private design judgment with it. Current keys the baseline never declared — a new acceptance item or a new code file — have no evidence to carry and always run. `--rerun` adds explicit overrides. Conclusion-bound reuse has one blind spot — a semantic dependency the record never declared — and the tooling reports it rather than hiding it: `fresh` and `gate-plan` list the recorded files that changed while no conclusion depends on them and suggest the full command. A design report declares the spec content its judgment actually relied on; an omission is a report defect, not a silent widen, because an undeclared anchor is an undeclared dependency. The final synthesis is a conclusion over the local results: the assigned relationships re-check, and each standing relationship re-checks exactly when its consumed keys re-ran, a pinned supplied-evidence file it cited changed, its recorded status failed, or the final-synthesis standard moved — the synthesis has no judgment record, so its standard is the cache's `standards.cross` entry; a relationship whose consumed keys all carried, whose recorded status passed, and whose synthesis standard is unchanged keeps its recorded verdict (with no relationship scope to re-run, the plan covers the full scope, fail closed).

**Mechanical floor (validate).** A validate plan re-runs the full scope regardless of the change report when the recorded evidence itself no longer holds: a moved group standard for the affected groups (a conclusion is reusable only under the standard it was judged by, `framework/spec_flow_review.md` §2.17; a shared-document edit moves every group and reaches the full scope), a failure record whose per-check status map or per-object catalog is unusable or inconsistent, or a baseline whose judgment state or recorded chunk evidence is unusable. A clean unit validate failure record is a repair baseline, not a full-scope trigger. A verify plan re-runs every key whose judgment record carries a non-current protocol (`framework/validation_cache.md` §Format → Standard binding).

**Verify repair.** `reverify@{unit}` over a failure record or a salvaged pass cache derives the repair: failed judgments, persisted invalidations, and invalidated records re-run unconditionally; the remaining pass/carried judgments keep their recorded evidence, and every conclusion whose own record still holds carries. A verify repair is safe for the same reason a verify delta is: each carry is decided by the conclusion's own recorded pins.

### Execution

- Execute only the planned coverage keys. Carried conclusions are not re-executed: `gate-plan` copies their structured judgments, renderable finding details, and evidence snapshot from the baseline into the immutable run. A baseline without the current judgment schema requires a full run.
- Any gate-driving retained P0/P1 finding writes a **failure record**: `result: fail`, `blocking: true`, tool-derived severity counts, a findings body, `basis: delta` (a validate delta that re-ran a subset of objects, or a verify delta from a pass baseline), `basis: repair` (a unit validate failure-record repair, or a verify repair from a failure record or salvaged pass cache), or `basis: full` (a full run, or a validate delta plan that upgraded to the full scope), and the synthesis-derived per-check `status` map (`fail`/`pass` for the re-run checks, `carried` for unchanged carried-over checks). A validate recovery's injected baseline findings join the findings body under their original ids, with the run's `baseline_dispositions` recorded in `GATE_JUDGMENTS`. Promote must not proceed.
- On PASS, `gate-finalize` writes the cache with `mode: full`, `basis: delta` (a validate delta or a verify delta from a pass baseline), `basis: repair` (a unit validate or verify repair), or `basis: full` (a full run, or a validate delta plan that upgraded to the full scope), a fresh `timestamp`, and a complete `files` list (fresh evidence for re-run paths, the plan-time snapshot's evidence for carried ones). There is no review record: a carried validate judgment is justified by the unchanged content the change report proves.

### Failure recovery

A unit validate failure record is a **repair baseline**, not a full-scope-only baseline. Its next `revalidate@{unit}` plan derives the repair: failed objects re-run, including all objects of an unattributed failed check, every failed relationship re-checks, persisted `invalidated_checks` are forced, each baseline P0/P1 finding forces the objects or relationship it is bound to (all objects of its check when the finding has no object binding), and the remaining pass checks carry by the ordinary per-object read-set comparison while Check 8 clauses carry by their rule pins and recorded basis pins (a baseline FAIL or a missing or malformed basis record fails closed to its rule's clauses) (`basis: repair`). The record's **local P0/P1 findings travel with the plan**: each finding is routed to the check session its keys belong to, which must dispose it (`fixed` / `not fixed` / `superseded`, with evidence). A `not fixed` disposition is the check's own blocking material — the owning check reports FAIL — and `gate-finalize` retains the finding verbatim under its baseline grade, so the gate outcome counts it and the recovered failure record carries it under its original id for the next recovery plan to re-inject. The dispositions are written into the cache's `GATE_JUDGMENTS` (`baseline_dispositions`) for audit. Relationship-only findings (cross findings) are not injected: the repair re-checks the failed and standing relationships, so the re-run relationship conclusions re-derive their defects. The repair upgrades to the full scope (`basis: full`) when it is not cheaper than the full plan, when the per-check status map or per-object catalog is absent, invalid, or inconsistent, when a group standard moved (the affected groups re-run; a shared-document edit moves every group and takes the repair to the full scope), or when an input is unrecorded or unattributable. An object added or removed after the record does not by itself upgrade the repair: the ordinary object comparison re-runs the new object (and the carried check containing it), drops the removed object, and re-runs a reader whose baseline ref no longer resolves. Provider inputs are attributed through the record's `promise_pins`: a moved fingerprint is a `promise` change entry that selects the objects whose read set names that `provider:` promise, and the provider spec itself is excluded from the whole-file change set. A failure record that carries no pin block cannot attribute a changed provider input, so that input upgrades the repair to the full scope. A repair that still fails writes a failure record with `mode: full`, `basis: repair`, and the per-check status map (`fail`/`pass` for re-run checks, `carried` for carried pass checks); a repair that passes writes the pass cache with `basis: repair`. A pass with pending invalidations requires those keys to execute again. A rule validate failure record still recovers with the full `validate@{rule}` confirmation run. For verify, `reverify@{unit}` recovers a failure record or a salvaged pass cache — the planner derives the repair — as described in §Verify repair. A MISSING record is not a baseline: the user must run the full command.

A failure record whose blocking P0/P1 findings include a `needs_decision` resolution does not mechanically block recovery. The main agent presents every blocking decision with its options and waits for the user before editing the candidate spec or choosing an option on the user's behalf; no user-answer state is stored. Once the candidate is updated, a full run re-judges the current content from scratch, and `revalidate@{unit}`/`reverify@{unit}` derives a repair that re-judges the failed and affected conclusions. A unit validate repair injects the record's local P0/P1 findings into their owning check sessions, which dispose each as `fixed`, `not fixed`, or `superseded` with evidence: a `fixed` or `superseded` disposition clears it, while `not fixed` (or a recheck that finds the defect still present) re-reports the decision under its original id. A P2/P3 `needs_decision` finding is an advisory decision item: it is recorded with the findings (inside an `@all` round it stays report-only in the result file; `framework/operations/batch_gates.md` §Round Protocol) but does not block the gate or trigger a repair.

### Trust statement

A delta cache carries no lower evidence standard than a full cache. Every re-run judgment is backed by new content evidence. A carried validate object is safe **relative to its recorded read set**: every read ref recorded for that object is unchanged at finalize; the catalog is recorded by the tool, and the check status comes from the check verdict and retained findings, not from a separate per-object verdict. A carried validate clause is safe relative to its recorded rule pins and unit-spec basis pins: the clause pins still match and every recorded basis region resolves to the same content at finalize. The read set is the framework's declared dependency boundary, not a proof that no undeclared semantic dependency exists — that residual risk is why a full run remains the recalibration path. An object whose read set includes `unit:<unit>` covers the whole unit spec and re-runs on any own-spec change; when the unit carries an evidence record, the object also records its evidence ref. Evidence-record sections are bound by their `Keys:` declaration; an item-keyed section change reruns its bound objects. A carried verify judgment is safe when its own recorded pins still hold. An unfixed baseline finding is carried as a **finding**, not a judgment: its grade was canonical when its raising run's synthesis accepted it, the recovering run verified it is still present (the owning check re-ran and reported FAIL), and no later run re-grades it — so its carry adds no judgment the record never made. `basis: delta`, `basis: full`, and `basis: repair` are audit metadata (see `framework/validation_cache.md` §Format); the promote gate does not distinguish them.

### Layer applicability

Delta re-runs apply to **candidate targets** and to **stable-only targets with a usable baseline**. For a candidate target, a delta run restores promote eligibility, which exists only for the candidate layer. For a stable-only target, a delta run restores the stale confirmation state — it is a recovery, not a complete re-confirmation: it re-runs the derived scope and carries the rest over from the pass baseline. The precondition is the same as for candidates — the gate's confirmation cache must exist with `mode: full` and `result: pass`. A MISSING cache (never confirmed) has no usable baseline — `gate-plan` reports: "No usable confirmation baseline. Run the full `{command}@{target}` (confirmation check) first, or `specflowctl fork {--unit|--rule} {name}` to start a new round." A blocked/failed confirmation cache is a failure record: for a unit validate the next plan derives a repair (`basis: repair`; the full scope when the repair cannot be derived), a rule validate recovers with the full confirmation run, and for verify `reverify@{unit}` recovers it with a derived repair (`basis: repair`); when the stable content itself can no longer hold against the changed dependency or rule, the record stays and forking reconciles it (see §Stable-only Targets → On FAIL).

The layer boundary is decided by file existence: a target with a candidate file is a candidate target; a target with only stable files is a stable-only target. A delta run that would apply against the candidate file is valid even when the target's stable counterpart exists — `fresh@` separates the two cache sets with layer-specific checks: the stable validate/verify variants require the stable main spec in the cache's files list (their caches must prove the main file was read).

## Stable-only Targets

When no candidate exists, applicable full commands run as **confirmation checks** of stable truth: validate and verify for a unit, validate for a rule. They write confirmation caches (`target: stable`) but never edit content. Normal design changes first fork stable to candidate (`framework/concepts.md`). Confirmation caches grant no promote eligibility and are consumed only by `fresh@stable`.

Stable confirmation caches come from a **confirmation run** or a successful promote, with identical cache semantics:

1. **A confirmation run** — a user-triggered `validate@{target}` / `verify@{unit}` against a stable-only target, or a batch `@all` trigger (`validate@all` / `verify@all`) whose current layer resolves to that stable-only target, writing a fresh `target: stable` cache from that run's judgment.
2. **A successful promote** — `specflowctl promote` rewrites the candidate gate caches into `target: stable` confirmation caches (inverse of the fork rewrite): `target: candidate` → `target: stable`, and every physical path under `docs/specs/.../candidate/` → the `stable/` equivalent (see `framework/validation_cache.md` §Cache lifecycle). The promoted content is byte-identical to the candidate, so the caches' evidence is still valid for the promoted files. This gives every promoted unit an immediate stable confirmation baseline and makes its stable-layer delta recovery (`re*`) usable without a full confirmation run first. A promoted rule has no delta: its stable confirmation cache is restored by the full `validate@{rule}` confirmation run.

| Command | Relationship confirmed | Cache on PASS | On FAIL |
|---------|----------------------|---------------|---------|
| `validate@{unit}` / `validate@{rule}` | Stable content vs its dependencies and rules (Check 6/7/8, and Check 9 for units: the mechanical file-association audit of referenced files, cross-unit contracts, and declared file associations) | `target: stable` validate cache | Write a failure record (`result: fail` + `blocking: true`); recommend forking the unit/rule to reconcile the stable content with the changed dependency or rule. The record keeps the confirmation state visible as BLOCKED and is the failure-recovery baseline |
| `verify@{unit}` | Code vs the stable spec (drift confirmation) | `target: stable` verify cache (VERIFIED state) | Write a failure record; report the drift and recommend forking (do not enter divergence resolution — see `framework/unit_verify_checklist.md` §Stable-only mode) |

Rule targets have no verify, so the rule confirmation is `validate@` alone.

The confirmation caches go stale when their recorded content changes: the validate cache when a dependency unit's contract, a rule, or a referenced file changes; the verify cache when a conclusion's pinned evidence changes. Recovery from STALE: a unit recovers with its delta run (`revalidate@{unit}` / `reverify@{unit}`), which re-runs the derived scope and rewrites the cache with `basis: delta` — the default recovery path when a pass baseline exists (see §Delta Runs → Layer applicability); a rule has no partial run, so its stale confirmation cache is restored by the full `validate@{rule}` confirmation run. Recovery from MISSING (never confirmed): the full confirmation run of the same command. Recovery from INVALID (a unit cache lacks the promise-pin format marker): a validate delta plan covers the full confirmation scope; a verify run directs the full confirmation command. A blocked/failed confirmation cache is a failure record: for a unit validate recover it with the derived repair (`basis: repair`; the full-scope confirmation plan when the repair cannot be derived); for a rule validate recover it with the full `validate@{rule}` confirmation run; for verify recover it with `reverify@{unit}` (the derived repair records `basis: repair`); or fork when the stable content itself no longer holds. The stale signal doubles as impact detection: after a rule change, every stable unit bound to the rule shows `validate: STALE` in `fresh@stable`, naming the impact surface. Batch `@all` triggers select these same confirmation and recovery commands for stable-only targets in the current layer (see §Batch runs).

## Targeted Runs

Targeted runs are available only through explicit user choice:

- `validate@{target}:check-{n}` — run a single specific check
- `validate@{target}:{keyword}` — run checks matching a keyword
- `verify@{unit}:{keyword}` — verify the spec content matching a keyword

For a unit, resolve the requested check number or match the keyword against the checklist or the unit’s declarations. Map it to exact report keys, for example `8`, `item:auth:auth.core`, `unit:auth`, or `design:auth:contracts.js`. If the request is ambiguous, clarify the scope before running. Never infer the requested focus from a diff.

1. Follow the normal plan procedure with `--format json` and one `--focus KEY` per selected report key. Use delta with a usable baseline, otherwise full with the ordinary relationship declarations. The focus forces execution even for a fresh key. Preview and collect verify evidence as above. A focus selects reviewer work within the complete coverage plan. Include the owning check group and required public facts.
2. Use `reviewer_batches`, the ordinary independent mission and `gate-submit`. Read `gate-status --format json` after each submission. Accepted results are durable. A blocking submission in a focused run immediately marks the affected prior gate keys stale, even before final synthesis. At `next_action: checkpoint`, report the reviewed keys and `uncovered_keys`, then stop. Do not claim a complete pass. A later plan can reuse a checkpoint only after checking its assignments, protocol, evidence and any blocking baseline again.
3. If all required work is covered, perform any required final synthesis and `gate-finalize`. Only this step replaces the gate result. For a blocking finding left at a checkpoint, record `gate-invalidate` for the affected report keys before returning. This retires contradicted judgments and closes the open run while preserving unrelated pending results.
4. For a targeted **rule** check, read the complete rule in the main session, report the selected checks directly and use `gate-invalidate` for P0/P1. A rule has no delta or focused write path.

## Output Format

Results are presented using the unified report skeleton defined in each gate's checklist (§Output Format in `framework/unit_validate_checklist.md`, `framework/unit_verify_checklist.md`, `framework/rule_validate_checklist.md`). The examples below show the skeleton in use.

### Full result (verify)

```
────────────────────────────────────────────
verify@user_auth · full · candidate
Result: PASS
Blocking promote: no
Key counts: Findings: 0 (P0: 0 | P1: 0 | P2: 0 | P3: 0)
Resolution counts: Actionable: 0 | Needs decision: 0
────────────────────────────────────────────
Findings: none
────────────────────────────────────────────
Items:
  - AUTH-AC-001: ALIGNED — src/auth/login.go:42
  ...
Coverage:
  - items_with_deterministic_evidence: 10/10
  - items_reading_only: 0
Cross-check: 5/5 PASS
────────────────────────────────────────────
Next step: if the design is finalized, run `promote@user_auth`
────────────────────────────────────────────
```

### Targeted result (verify)

```
────────────────────────────────────────────
verify@user_auth · targeted (user requested: login) · candidate
Result: PASS
Blocking promote: no
Key counts: Findings: 0 (P0: 0 | P1: 0 | P2: 0 | P3: 0)
Resolution counts: Actionable: 0 | Needs decision: 0
────────────────────────────────────────────
Findings: none
────────────────────────────────────────────
Content checked:
  - POST /login — login.go, token.go
Files checked:
  - docs/specs/units/candidate/unit_user_auth.md (sha256:abc...)
  - src/api/login.go (sha256:def...)
Reviewed keys:
  - item:user_auth:auth.login
────────────────────────────────────────────
Next step: report the reviewed keys and uncovered_keys; continue only on user request
────────────────────────────────────────────
Targeted result: the requested content is aligned.
Checkpoint: reviewed keys are saved with remaining keys uncovered.
A checkpoint is not a complete gate result; only complete coverage finalized with `gate-finalize` replaces the gate result.
```

### Validate full

```
────────────────────────────────────────────
validate@user_auth · full · candidate
Result: PASS
Blocking promote: no
Key counts: Findings: 0 (P0: 0 | P1: 0 | P2: 0 | P3: 0)
Resolution counts: Actionable: 0 | Needs decision: 0
────────────────────────────────────────────
Findings: none
────────────────────────────────────────────
1. Structural integrity: PASS
2. Design soundness: PASS
...
Cross-check: 3/3 PASS
Failed checks: 0 | Advisory findings: 0
────────────────────────────────────────────
Next step: None
────────────────────────────────────────────
Full validation passed.
```

### Full result with a finding (validate)

```
────────────────────────────────────────────
validate@user_auth · full · candidate
Result: FAIL
Blocking promote: yes
Key counts: Findings: 1 (P0: 0 | P1: 1 | P2: 0 | P3: 0)
Resolution counts: Actionable: 0 | Needs decision: 1
────────────────────────────────────────────
Findings:
  Individual group (1 item) — presented one at a time:
    1. [P1] AUTH-AC-003 — SessionErrorCode enumeration disagrees between the spec body and the acceptance item (needs_decision)
      problem: the body declares six SessionErrorCode values (including session_not_ready) while the item's pass_condition claims exactly five (without session_not_ready).
      evidence:
        - body: `type SessionErrorCode = "session_not_found" | ... | "session_not_ready";` — unit_user_auth.md, item AUTH-AC-003
        - item: `pass_condition: "SessionErrorCode is exactly session_not_found / ... / session_capacity (five values)"` — unit_user_auth.md, item AUTH-AC-003
      impact: the acceptance surface cannot cover session_not_ready; the implementation and the body semantics cannot both hold.
      decision: should the item be extended to six values, or should the recovery path stop returning session_not_ready?
      options:
        - extend the item's description and pass_condition to six values
        - remove session_not_ready from the recovery path
      ref: unit_user_auth.md, item AUTH-AC-003
────────────────────────────────────────────
1. Structural integrity: PASS
...
5b. Content alignment: FAIL — body/acceptance item conflict (finding AUTH-AC-003)
Failed checks: 1 | Advisory findings: 0
────────────────────────────────────────────
Next step: Resolve the findings, then re-run `validate@user_auth:check-5` to confirm
────────────────────────────────────────────
```

### Validate targeted

```
────────────────────────────────────────────
validate@user_auth · targeted (user requested: check-3 — scope integrity) · candidate
Result: PASS
Blocking promote: no
Key counts: Findings: 0 (P0: 0 | P1: 0 | P2: 0 | P3: 0)
Resolution counts: Actionable: 0 | Needs decision: 0
────────────────────────────────────────────
Findings: none
────────────────────────────────────────────
Reviewed keys:
  - design (checks 2, 3, 4)
Failed checks: 0 | Advisory findings: 0
Files checked:
  - docs/specs/units/candidate/unit_user_auth.md (sha256:abc...)
────────────────────────────────────────────
Next step: report the reviewed keys and uncovered_keys; continue only on user request
────────────────────────────────────────────
Targeted result: the reviewed checks PASS.
Checkpoint: reviewed keys are saved with remaining keys uncovered.
A checkpoint is not a complete gate result; only complete coverage finalized with `gate-finalize` replaces the gate result.
```

### Delta result (validate)

```
────────────────────────────────────────────
revalidate@user_auth · delta · candidate
Result: PASS
Blocking promote: no
Key counts: Findings: 0 (P0: 0 | P1: 0 | P2: 0 | P3: 0)
Resolution counts: Actionable: 0 | Needs decision: 0
────────────────────────────────────────────
Findings: none
────────────────────────────────────────────
Scope: 4 object(s) re-run; 517 carried
  - Re-run groups: external (changed read refs: rule:b_rule_http)
  - Carried groups: document, design, acceptance
  - Relationships re-checked: design_constraints
Cross-check: 3/3 PASS
────────────────────────────────────────────
Next step: if the design is finalized, run `promote@user_auth`
────────────────────────────────────────────
Delta passed. Cache written with basis: delta.
```

## Check Communication to Users

When the agent needs to suggest checks to the user (edge cases, option proposals, clarifying dialogues):

1. **Use names + purpose, not just numbers** — e.g., "check-1 (structural integrity) — verifies file format and reference existence"
2. **Explain relevance** — why this check matters in the current situation
3. **List options clearly** — each option on its own line with number, name, and purpose
4. **No agent-internal jargon** — avoid terms like "git-aware mapping", "cross-check prerequisite", or "3-way cross-reference"; use plain language

---

## Present Findings

When validate or verify produces findings, the agent presents
the findings to the user. P0/P1 findings (FAIL) stop the agent — it must not
proceed to promote and waits for a decision per HARD RULE 3a. verify P2/P3
findings (PASS with pending items) are non-blocking — the agent reports them and may continue (promote is
not stopped). No structured resolution menu is used.

File-specific format and details:

- `framework/unit_verify_checklist.md` §Step 7 — verify summary format and direction table
- `framework/unit_validate_checklist.md` §Present Findings — validate summary format

## Cache Interaction

### Write rules

| Event | Cache action |
|-------|-------------|
| `validate@{target}` full PASS | Write `validate_result.md` with `mode: full`, and `hash` + chunk evidence for the recorded input surface (entries are assembled at `gate-finalize`; see `framework/validation_cache.md` §Write Rules → Tooled writes) |
| `validate@{target}` full FAIL (candidate) | Write a failure record (`result: fail` + `blocking: true`, per-check `status` map — derived mechanically by `gate-finalize` from the accepted session verdicts) — the failure-recovery baseline. A unit recovers with `revalidate@{unit}`, whose plan derives a repair (`basis: repair`); a rule recovers with the full `validate@{rule}`. Promote must not proceed (see §Failure handling by gate role in `framework/validation_cache.md`) |
| `validate@{target}` full FAIL (stable-only) | Write a failure record (`result: fail` + `blocking: true`) and recommend forking (see §Stable-only Targets) |
| `verify@{unit}` full PASS (all aligned and every declared code file passing) | Write `verify_result.md` with `result: pass`, `mode: full`, `blocking: false`, `hash` + chunk evidence, and the merged `alignment` + `quality` sections |
| `verify@{unit}` full PASS (P2/P3 non-blocking findings) | Write `verify_result.md` with `result: pass`, `mode: full`, `blocking: false`, severity counts (`p0_count`...`p3_count`) and resolution counts (`actionable_count`, `needs_decision_count`), `hash` + chunk evidence, and the merged `alignment` + `quality` sections. Promote may proceed |
| `verify` full FAIL (any P0/P1 findings, candidate) | Write a failure record (`result: fail` + `blocking: true`, per-key `status` map — derived mechanically by `gate-finalize` from the accepted session verdicts) — the `reverify@{unit}` failure-recovery baseline. Agent must stop, not proceed to promote. (Anchored to the validated spec, so `pass` keys with unchanged evidence may be carried over — see §Failure handling by gate role) |
| `verify` full FAIL (stable-only) | Write a failure record; report the drift and recommend forking |
| `revalidate@{unit}` delta/repair PASS | Rewrite the gate's cache with `mode: full`, `basis: delta` (a subset of objects re-ran from a pass baseline), `basis: repair` (a failure-record repair), or `basis: full` (full-scope plan), a complete files list, and `hash` + chunk evidence for the recorded input surface (see §Delta Runs) |
| `reverify@{unit}` delta PASS | Rewrite the gate's cache with `mode: full`, `basis: delta`, a complete files list, and `hash` + chunk evidence for the recorded input surface; there is no review record (see §Delta Runs) |
| Delta or unit validate repair FAIL (P0/P1 findings) | Write a failure record — rewrite the gate's cache with `result: fail`, `blocking: true`, severity counts, findings body, `basis: delta` or `basis: repair` (unit validate repair), and the per-check `status` map (`fail`/`pass` for re-run checks, `carried` for carried pass checks). Promote must not proceed (see §Delta Runs → Failure recovery) |
| Targeted check | Persist unit judgments and finalize only at complete coverage. See §Targeted Runs for blocking findings and rule checks. |

### Cache semantics

- A cache exists only when a complete-coverage run (full, delta, or repair) completed. `mode: full` is the only value ever written; `basis` records whether the cache came from a full run (`full` or absent), an incremental one from a pass baseline (`delta`), or an incremental recovery from a failure record (`repair`: unit validate or verify).
- A checkpoint never establishes a complete confirmation. `gate-invalidate` preserves the baseline and names the keys to revisit.
- Any FAIL at full granularity writes a failure record for validate and verify (validate/verify records declare `pass`/`fail` for every judgment). Any FAIL at delta granularity writes a failure record for both gates. P0/P1 at any granularity means promote must not proceed.

## Relationship with Promote

- `specflowctl promote --unit <name>` requires fresh caches for validate, verify, and evidence coverage. The merged verify cache must cover **both lenses**: its `alignment` section and its `quality` section must each record a check for every expected coverage key. Every complete-result cache has `mode: full` by construction (checkpoints have no complete result. Partial runs keep `mode: full` and record `basis: delta`, `full`, or `repair` — the promote gate checks the same evidence for all of them).
- The validate cache must have `result: pass`; the verify cache must have `result: pass` (P2/P3 pending items are carried by the severity counts — non-blocking findings pass the promote gate).
- A failure record (`result: fail` + `blocking: true`) in any gate is rejected as BLOCKED — the findings must be resolved first. A `result: fail` cache without consistent blocking declarations is an invalid write and fails closed.
- No cache at all → promote rejected.

## State Transition Disclosure

| Cache state | Disclosure |
|-------------|-----------|
| validate cache fresh | "Validate passed all checks" |
| verify cache fresh (both lenses present) | "Verify passed all content and code quality" |
| verify cache fresh (result: pass, blocking: false, p2_count/p3_count > 0) | "Verify passed with P2/P3 pending findings — promote may proceed" |
| Failure record (blocking) | "Gate found P0/P1 findings — resolve them, then the delta re-run recovers incrementally" |
| No cache / stale | "Cache does not exist or is expired, needs re-checking" |

After a checkpoint, report remaining keys and the applicable full or delta trigger. Wait for the user to request further checks.
