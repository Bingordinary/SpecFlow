# Validation Cache Lifecycle

## Purpose

Cache files record the result and content evidence (whole-file hash + ordered chunk sequence) of the last `validate` or `verify` run. They are not a state machine — they do not determine what happens next. They only answer: "were these files checked and were they passing at that time?" — not "who executed the check" (see §Trust boundary). A failure record (a delta run's, a unit validate or verify repair's, or a candidate validate/verify full-run FAIL's fail cache) answers the negative variant: "were these files checked and which judgments failed?" — the per-check status map is the failure-recovery baseline (see §Write Rules and `framework/verification_scope.md` §Delta Runs → Failure recovery).

This file is the cache-lifecycle command package named by the trigger routing table in `framework/concepts.md`.

## File Locations

### Unit

- `docs/specs/meta/validation/unit/{name}/validate_result.md`
- `docs/specs/meta/validation/unit/{name}/verify_result.md` (one merged file carrying the `alignment` and `quality` lens sections)

### Rule

- `docs/specs/meta/validation/rule/{id}/validate_result.md`
- (Rule targets have no verify cache — rule does not need verify)

## Format

YAML frontmatter + markdown body:

```yaml
---
command: validate            # validate | verify
unit: user_auth
mode: full                   # only complete coverage may be finalized
basis: full                  # audit metadata: full | delta | repair (full = the plan covered the full scope — a full run, or a validate delta/repair plan that upgraded; delta = a validate delta that re-ran a subset of objects or a verify delta from a pass baseline; repair = unit validate's recovery from a failure record, or verify's recovery from a failure record or a salvaged pass cache — see §Format → Targeted invalidation contract)
result: pass                 # pass | fail (fail = a failure record: a delta or repair run (unit validate or verify) found P0/P1 and recorded them instead of deleting the cache; a candidate validate/verify full-run FAIL also writes one — see §Failure handling by gate role)
target: candidate            # the layer the run checked: candidate | stable (both gates record it; stable-only runs — @stable or batch @all confirmation checks — write target: stable; see framework/verification_scope.md §Stable-only Targets)
blocking: false              # required on every failure record (result: fail): must be true; optional on a pass cache (absent = not blocking), and if present must be false
p0_count: 0                  # (both gates) severity counts; P2/P3 pending items when > 0
p1_count: 0
p2_count: 1
p3_count: 0
actionable_count: 1          # retained non-deferred findings labeled (actionable)
needs_decision_count: 0      # retained non-deferred findings labeled (needs_decision)
timestamp: "2026-06-30T10:00:00Z"
gate_run: 20260916-120000-3f9a1c   # audit: the gate run whose input snapshot this cache was finalized against (see §Write Rules → Tooled writes); never gated
standard: 9f1c...     # rule validate caches only: the judging standard this conclusion was made under (see §Standard binding)
standards:            # per-conclusion standard binding for conclusions with no judgment record
  # unit validate: one judging standard per coverage group, plus cross when the cache carries a final-synthesis conclusion
  # verify: only cross, the final synthesis's standard
  acceptance: 4d2e...
  cross: 7a10...      # only when the cache records a final synthesis conclusion
  design: 81c3...
  document: 2b7f...
  external: 5e19...
pin_format: promise-v1  # unit caches only: the promise-pin format marker (required; a cache without it is INVALID — see §Promise-pin format)
promise_pins:              # unit validate caches only: required on a pass cache, optional on a failure record (repair attribution; empty list when the unit has no depends_on)
  - id: auth.login_api
    fingerprint: sha256:...
invalidated_checks:                # failure records, salvaged pass caches, or pass caches with pending targeted invalidations; machine-owned pending re-run set, omitted when empty
  - item:user_auth:auth.login
files:
  - path: docs/specs/units/candidate/unit_user_auth.md
    hash: sha256:abc123...
    chunker: buzhash-v1
    chunks:
      - cid: sha256:abc123...
        start: 1
        end: 23
      - cid: sha256:cdef01...
        start: 24
        end: 57
  - path: src/auth/login.go
    hash: sha256:def456...
    chunker: buzhash-v1
    chunks:
      - cid: sha256:7890ab...
        start: 1
        end: 40
---
<!-- GATE_JUDGMENTS_BEGIN
{"schema_version":5,"logical_status":{"1":"pass","cross":"pass"},"findings":[],"validate_objects":[{"id":"item:auth.core:substance","reads":["item:auth.core"]},{"id":"rule:g_rule_auth","reads":["rule:g_rule_auth","unit:auth"]}],"file_presence":{"src/auth.go":true},"synthesis_digest":"sha256:...","deferred_findings":[],"relationships":[]}
GATE_JUDGMENTS_END -->
Generated human-readable summary of the result.
```

`actionable_count` and `needs_decision_count` partition the cache's retained non-deferred findings by their report resolution label (`actionable` / `needs_decision`); deferred findings are excluded from both fields, as they are from `p0_count`–`p3_count` and `GATE_JUDGMENTS.findings`. Together they equal the sum of the severity counts.

### Promise-pin format

A unit cache must carry `pin_format: promise-v1`. `promise_pins` records the
provider promise contracts a unit validate run read: freshness compares these
fingerprints instead of the provider spec's whole-file hash, so the provider's
narrative, acceptance items, tests, and the evidence record are not part of the
consumer's cache. A passing validate cache whose `promise_pins` set does not
match the spec's own `depends_on` edges is stale; a pin whose provider promise
is missing or whose fingerprint moved is stale and the change report names the
promise.

`promise_pins` is required on a pass cache. A failure record may carry the same
block as **repair attribution metadata**: the next `revalidate@{unit}` uses the
recorded contract fingerprints to distinguish a provider narrative edit from a
provider contract change, exclude the provider spec from the whole-file change
set, and re-run the objects that read the changed `provider:` promise. A
failure record is still **BLOCKED**; its pins never participate in pin-set
freshness, which is evaluated only for a passing validate cache. A failure
record without a pin block remains a repair baseline, but any provider input it
cannot attribute upgrades the repair to the full scope. A passing validate
cache without its `promise_pins` block is `INVALID`: it cannot prove its
provider contracts, so no partial run may carry its judgments. A validate plan
covers the full scope instead; a verify plan refuses the baseline and directs
the full command.

There is no migration path. A unit cache without `pin_format` lacks the
promise-pin format marker: `fresh` reports it `INVALID`, `promote` rejects it,
and a partial-run plan cannot carry it as a baseline. A validate plan covers
the full scope instead; a verify plan refuses it and directs the full command.
`judgments.RecordVersion` 5 is the current record format;
a record in another version is rejected when loaded.

The `GATE_JUDGMENTS` block is the machine-readable baseline for partial-run synthesis. The current judgment schema is 5 (unit validate and unit verify); a cache in another version is rejected and requires a full run. It records the complete effective logical-status map, canonical retained findings, their complete source/affected-key sets and (unit validate) finding-level `affected_objects` attribution, each finding's canonical renderable detail, the checked relationship names and `relationship:<name>` statuses, the final synthesis's recorded consumed local keys per relationship (`relationship_consumed`, unit verify; an absent entry falls back to the relationship's coarse consumed-key class), the accepted synthesis digest, the synthesis's supplied-evidence pins (`synthesis_evidence`, unit verify), and (merged verify caches) the run's deferred findings. A unit validate recovery additionally records the run's `baseline_dispositions` — how each injected baseline finding was disposed (`fixed` / `not fixed` / `superseded`, with evidence); the unresolved findings themselves are retained in `findings` under their original ids, so the next recovery plan re-injects exactly them. A unit validate cache additionally records the run's per-object catalog `validate_objects` (the catalog derived from the spec's item/promise/source/affects fields, the unit's evidence record, plus the run's derived rule references — the stable global rules that apply by default and are never declared in `rule_refs`, with supplemental rule files excluded from formal coverage — each key with its complete read set; a holistic judgment that reads the whole unit design records `unit:<unit>` and, when the unit carries an evidence record, its evidence ref; every evidence-record section records its `Keys:` ref (item)); `file_presence` records whether every declared `affects.files` path and every cited `affects.evidence_files` path existed when the baseline was judged. The check verdict is the judgment and covers every object the check declares; no per-object verdict table is stored. Freshness requires every current catalog key to be recorded with the same check assignment and read set, and every recorded file-presence entry to match the current filesystem; a missing object, a changed check assignment, a moved dependency surface, or a changed file presence is STALE. `gate-finalize` records the catalog; agents never edit it. The `findings` array carries only gate-driving findings — those owned by the unit or unassigned; findings deferred to another unit (quality ownership) are recorded in the optional `deferred_findings` array for audit and are never carried into a later run of this unit (routing lives in the deferred-findings ledger, see below). For rule validate runs, `gate-finalize` records the single accepted checks session's complete logical-status map; rule targets have no partial run. For unit gates, a merge group contributes its terminal retained finding once with the union of the group's logical keys. `gate-plan` copies carried judgments from this block into the new run so the final synthesis sees the complete logical result set, including the original finding detail needed for evidence-backed retention, suppression, or merge. `gate-finalize` renders every terminal retained finding that no accepted session report already contains — a carried judgment, a deferral routed in from another unit, or an unfixed baseline finding — into the new human-readable body exactly once. A pending import projects one accepted session report onto several coverage keys; the cache body renders that report once, and the synthesis digest is computed from the canonical merged finding set, never from the import decomposition. A cache without the current judgment schema cannot supply carried semantic results or a complete findings body and therefore cannot be used for a partial run; the planner requires a full run instead of guessing from prose.

For unit gates, `rule_clauses` maps `rule_id/clause_id` to the separate fingerprints `scope` and `constraint`, the `result` (`PASS`, `NA`, `FAIL`), the reviewer’s `evidence`, and — for unit validate — `basis`, the resolved unit-spec region pins the judgment relied on (`region:acceptance_item:<id>:<cid>`, `region:promise:<id>:<cid>`, `region:section:<heading>:<cid>`, `region:subsection:<heading>:<cid>`, or an explicit `region:unit:<cid>` for a whole-spec judgment or exclusion proof). Each full validate (Check 8) or verify (unit scan) independently assesses every clause in every resolved rule. On unit validate, Check 8’s freshness and carry unit is the clause key: a partial run carries a recorded `PASS`/`NA` clause only when its rule pins still match and every recorded basis pin still holds; a changed rule pin, a changed or unlocated basis region, or a baseline `FAIL` re-runs only that clause, while a missing or malformed basis record fails closed to every clause of the affected rule (an unattributable own-input change outside the main spec fails closed to all clauses). Clause work selects the external coverage group and re-judges Check 8 even when no catalog object re-runs. An `NA` clause is carried only while the unit-spec scope that proved non-applicability is unchanged; it is never carried merely because the rule file is unchanged. A partial run compares IDs and conditions in both directions and revisits changed constraints only for applicable clauses. A missing, new, removed or re-scoped clause requires assessment of the change. A changed unit declaration or declared implementation can make a previous exclusion invalid. Never infer NA from an absent judgment. Whole-file rule entries retain discovery and audit information. Supplemental rule entries do not add clause judgments or stale the unit when the reference changes. Only the unit’s bound references and stable global rules define clause coverage. The rule’s own validate cache still pins its whole file. Unit verify retains whole-surface clause reopening: any changed own spec or implementation surface reopens every clause. Rule × section objects remain execution and attribution batch hints for Check 8, never the clause freshness unit.

`object_status` associates validate object IDs with their outcomes. A failing check without complete attribution fails all its assigned objects. A precise repair revisits failed objects, each finding's bound objects (all objects of an unattributed failed check), persisted invalidations, plus all changed evidence, new objects, and affected relationships.

**Deferred-findings ledger:** `docs/specs/meta/validation/deferred_findings.json` is the durable handoff of pending verify deferrals — findings whose recorded ownership routes them to another unit (`framework/verification_scope.md` §Coverage Model → Deferred findings). It lives beside the validation caches and shares their lifecycle (durable project state, version controlled). Schema version 1:

```json
{
  "schema_version": 1,
  "entries": [
    {
      "finding_id": "20260924-101112-abc123/src/shared.go/F1",
      "owner_unit": "agent",
      "source_unit": "tool",
      "source_run": "20260924-101112-abc123",
      "severity": "P1",
      "resolution": "actionable",
      "text": "…",
      "detail": "…",
      "affected_keys": ["src/shared.go"],
      "evidence_path": "docs/specs/units/candidate/unit_tool.md",
      "reason": "unit_tool.md records the behavior as agent-owned"
    }
  ]
}
```

- **Written by `gate-finalize`** of a verify run: it consumes the pending entries the run disposed, supersedes the unit's own older deferrals for the files the run re-reviewed, and upserts the run's new deferrals (keyed by finding id). `resolution` preserves the finding's `actionable` / `needs_decision` label across routing, so the owner unit's failure record retains the user-decision classification for its recovery recheck. The write is idempotent and the file is published atomically; an empty ledger removes the file.
- **Read by `gate-plan`** of the owner's verify run (either layer): the owner's pending entries become the run's immutable deferred-finding inputs, the plan output and `gate-mission` context display them, and the final synthesis must dispose each one. `fresh` reports the pending count.
- **Fail closed:** a malformed, duplicated, or unsupported-schema ledger rejects the plan; a corrupted routing state never silently drops a pending finding.

**Failure record:** a run that finds P0/P1 writes a **failure record** instead of deleting the cache — a unit delta run (`revalidate@{unit}` / `reverify@{unit}`), a unit validate repair (`revalidate@{unit}`, whose plan derives the repair), a verify repair (`reverify@{unit}`, whose plan derives the repair), the candidate validate/verify full FAIL, and the confirmation-cache FAIL for stable-only targets (see §Write Rules and §Failure handling by gate role). It carries `result: fail`, `blocking: true`, the severity counts, a findings body, and the same `files`/`checks` evidence as a pass cache plus a `status` per check. It is a valid cache file: fresh and promote report it as `BLOCKED` (or as `STALE` when its recorded evidence itself no longer holds — the same stale-over-blocking precedence; the reason still names the unresolved findings) and promote rejects it — but unlike a deleted cache it remains the **failure-recovery baseline**. A later targeted P0/P1 does not rewrite that historical status map: `specflowctl gate-invalidate` records the contradicted key in the machine-owned `invalidated_checks` list; that list never replaces the failure-record state — it is named in the reason and the next plan re-runs it with the failed judgments. For verify it also invalidates the corresponding immutable evidence under the same lock; consuming caches become stale and must recheck, while historical records and status maps remain intact. Acceptance-item ids are stored as `item:<unit>:<item>` keys and the unit-level scan as `unit:<unit>`. After the findings are resolved, a unit validate repair re-runs the failed objects (all objects of an unattributed failed check), the bound objects of each baseline P0/P1 finding (all objects of its check when unattributed), persisted invalidated checks, newly affected checks, and current keys the baseline never declared, and carries the remaining unchanged pass checks over; a rule validate plan covers the full scope; a verify repair re-runs those judgments and carries the remaining unaffected checks over (see `framework/verification_scope.md` §Delta Runs → Failure recovery). A failure record written by a full run (candidate validate/verify full FAIL, stable-only confirmation FAIL) records `pass`/`fail` for every executed local judgment and `carried` for an unchanged relationship judgment the full run carries; an imported pending judgment counts as executed, and `--rerun` forces a fresh execution. Over a failure-record or invalidated baseline, the failed local judgments, mapped persisted invalidations, and finding-bound checks form the mandatory execution set: a coverage key/group intersecting it is not imported from the pending store, except an accepted focused judgment whose recorded reviewed baseline matches the current blocking baseline digest and whose pins and coverage still hold, while unaffected required keys/groups still import when their pins hold.

A failure record's blocking P0/P1 findings carry their report resolution label. A P0/P1 finding labeled `needs_decision` requires a user decision, not an automatic repair: the main agent presents the decision and its options to the user and waits for the answer before editing the candidate. The tooling stores no user-answer state and does not refuse a plan on that finding: a full run re-judges the current content from scratch, and a unit validate repair injects the record's local P0/P1 findings into the re-run check sessions for disposition (`fixed` / `not fixed` / `superseded`). A decision that remains unresolved is re-reported as a finding. A P2/P3 `needs_decision` finding is a non-blocking advisory and never changes the gate result.

**Gate run binding:** `gate_run` is the audit id of the gate run whose input snapshot this cache was finalized against (see §Write Rules → Tooled writes). It identifies the run's fixed inputs — it is not executor identity and proves nothing about the execution shape (see `framework/verification_scope.md` §Guarantee Boundary). `fresh` and `promote` never read it, and caches written before the field existed remain valid (absent = no run recorded).

**Delta cache (validate):** a validate delta cache carries no review record. The tooling derives its scope from the recorded per-object catalog, read sets, per-group judging standards, and Check 8 clause records: an object not in the baseline catalog, or whose read set changed, or whose read ref no longer resolves, re-runs; its group is selected, and the group's session receives only the re-run objects; every other object carries. Check 8 clause decisions are a separate freshness unit: a clause whose rule pins still match and whose recorded unit-spec basis pins still hold carries; a clause whose rule pins changed, basis region no longer resolves, or recorded result is FAIL re-runs; a clause-only change selects the external group even when no catalog object re-runs; and a missing or malformed basis record fails closed to every clause of its rule (an unattributable own-input change outside the main spec fails closed to all clauses). A moved check-section standard re-runs its whole group, a shared-document edit re-runs every group that reads it, and a moved final-synthesis standard re-runs the synthesis over the carried local results. Rule alignment is one object per rule × `##` section plus one `rule:<id>:evidence` object and one `global:rule-interactions` object for a cross-section violation; cross-unit consistency is one object per consumer promise × provider promise. Every evidence-record section is bound by its `Keys:` block with exactly one item key. If every object re-runs (or an unrecorded/unattributable input fails the plan), the run covers the full scope and is recorded as a full run. A unit validate repair uses the same object comparison but forces failed objects or an entire unattributed failed check, every failed relationship, persisted invalidations, and each baseline finding's bound objects (every object of its check when unattributed); unchanged pass-check objects carry, a catalog object added or removed follows the same object comparison instead of widening the repair to full, and the cache records `basis: repair`. A `file:` read compares the recorded `file_presence`, so an added or removed declared `affects.files` or cited `affects.evidence_files` file re-runs Check 6/9. Rule, provider, and evidence-record changes are matched to the run's actual references, never to path substrings. A carried judgment's recorded content is unchanged at finalize, so the cache's evidence is its own audit trail. A verify delta also carries no review record: its re-run scope is derived from each conclusion's own judgment-record pins and, for the final synthesis, the cache's `standards.cross` entry (§Conclusion-bound verify freshness, §Standard binding).

Each `files` entry records content evidence:

- **`path`** — the entry's file. Entries are tool-generated: `gate-finalize`
  records one entry per file of the run's **input surface** — the union of
  every coverage key's read refs and the cross-synthesis surface, deduplicated
  by resolved file. Reports carry no dependency declarations; reviewers
  declare nothing. Spec objects resolved by name are recorded as logical
  references (see §Logical References); the run's own target files and code
  files keep physical paths.
- **`hash`** — the whole-file content hash at run time. Validate freshness is
  whole-file over the recorded `files` entries (validate has no per-record
  binding, so its cache's recorded surface is its freshness contract). Verify
  freshness is **conclusion-bound**: each conclusion's judgment record pins the
  whole files and structural regions it read, and the cache is stale when one of
  those pins no longer holds or when the key now requires evidence the record
  never read (see §Conclusion-bound verify
  freshness). A verify `files` entry is audit evidence — a file the run merely
  read never stales a conclusion.
- **`chunker` / `chunks`** — the ordered content-defined chunk sequence with line positions, and the baseline side of the change diff (`gate-plan --mode delta`, including a derived unit validate or verify repair): ordered, bidirectional alignment detects edits, insertions, deletions, moves, and reordered blocks, and localizes the change for the mechanical validate delta boundary. It never decides skip scope. The recorded block is a **required** part of every entry; the list itself may be empty, because the chunker produces no chunk for content that normalizes to nothing (an empty or newline-only file, e.g. a tracked `.gitkeep`).
- **`checks`** — the per-check markers attached to the entry: one marker per
  judgment key that ran (its lens tag on merged verify caches) and, on failure
  records, its outcome `status` (see §Check markers).

`hash` and `chunks` are computed by the tooling at `gate-finalize` from the entry's current content and bound to the plan-time snapshot; on a validate cache, a `files` entry whose `hash` is absent or does not match current content is stale, while on a verify cache verification is conclusion-bound (the recorded `hash` is audit evidence). One exception is a **salvaged drift entry**: content that changed mid-run keeps its plan-time `hash` and records an empty `chunks` list, because the run judged those bytes and the current chunking cannot localize the change (see §Write Rules → Snapshot check). The current chunk evidence (`chunker` + `chunks`) is a required part of every `files` entry — the requirement is the recorded evidence block, not a non-empty list: content that normalizes to nothing (an empty or newline-only file) records `chunker` with an empty `chunks` list. A cache missing the block — a partial write or corruption — is missing required recorded evidence. `fresh` and `promote` fail it closed as `STALE`, and every reader treats it as no usable cache (no baseline, no judgments) and falls back to the full command. Fields the current format does not define are ignored, not treated as the end of the `files` block.

`files` paths are resolved against the repository root. Dependency matching
(staleness checks and baseline recording) uses the canonical repo-relative
path, so `./` prefixes, absolute paths, and platform separators in the
recorded path are equivalent.

### Conclusion-bound verify freshness

A verify cache is reusable exactly while every conclusion it binds is still
**live**. Liveness is decided by the conclusion's own judgment record, never by
the run's recorded input surface:

- the record's pinned whole-file hashes (`Dependency.Hash`) still match the
  current content of the files it read;
- a consumer's alignment conclusion pins the provider promise fingerprints
  (`Dependency.Promise` + `Fingerprint` + `Scope`) named by its promises'
  `depends_on`, so a provider contract change makes that conclusion non-live
  and forces the consumer's re-verification; a provider narrative,
  acceptance-item, test, or evidence-record edit does not. `Scope` records the scope
  the pin was read in for audit; liveness resolves the pin in the cache
  binding's layer scope, so a candidate cache rewritten to a stable
  confirmation resolves published stable providers
  (`framework/core/promise_model.md` §Layer resolution);
- the evidence the key currently requires is still inside the evidence the
  record read: a declared surface that gained a file re-runs the conclusions
  that now require it — a new implementation file under an item's or the
  architecture record's declared surface re-runs that conclusion, and under the
  unit scan's declared surface it re-runs the declaration rows and the new
  file's surplus row — because those conclusions never judged the new file.
  Unaffected unit-scan rows carry. This is the same rule the delta planner
  applies, so the planner can never carry a conclusion this check then rejects;
- its structural region dependencies (`region:acceptance_item:<id>:<cid>`,
  `region:promise:<id>:<cid>`, `region:section:<heading>:<cid>`,
  `region:subsection:<heading>:<cid>`) still resolve to the same content identity;
- the record's review protocol is the deployed one;
- the record is not explicitly invalidated;
- the records it references are themselves live;
- the final synthesis, when the cache carries one, has a `standards.cross`
  entry matching the deployed final-synthesis standard (§Standard binding);
- the final synthesis's own evidence pins (`synthesis_evidence` in the
  GATE_JUDGMENTS block) are unchanged. Those pins are the supplied evidence
  inputs the synthesis read but that no individual conclusion owns; a change to
  any of them re-runs the synthesis, and with it the unit's relationship
  conclusions. Cited synthesis evidence is part of the synthesis's own object,
  so the blind-spot report below never lists it as evidence no conclusion
  depends on.

A verify cache is stale when any bound conclusion is no longer live. Coverage
stays mechanical: every expected key must be bound by a live record, and a key
that left the current coverage surface retires. The `files` list is the run's
recorded input surface — audit evidence for the report, never a freshness
contract.

Conclusion-bound reuse has one blind spot: a semantic dependency no conclusion
declared. The tooling reports that blind spot instead of hiding it.
`fresh` and `gate-plan` list the recorded input-surface files that changed
while neither a judgment record nor the final synthesis depends on them and
suggest a full run. The list is a report, not a gate — it never stales the
cache, and it is the only signal that a conclusion may be resting on an
undeclared dependency.

### Verify delta and repair scope

A verify delta/repair run re-runs exactly the conclusions whose own pins no
longer hold (see §Conclusion-bound verify freshness) and carries every other
standing conclusion. The scope is derived, not reviewed: there is no `review`
session for verify. `gate-plan --mode delta` — the planner derives delta or repair — computes the dead set, the
new keys (current coverage keys absent from the baseline), the forced keys
(`--rerun`; for repair additionally the failed judgments, persisted
invalidations, and failed relationships), and carries the rest. A file the run
merely read never re-runs a conclusion, so a newly supplied evidence input
creates no coverage key and forces nothing; a file the key now requires does
re-run it. A verify delta re-checks a standing relationship exactly when its
consumed keys re-ran, a pinned synthesis evidence input changed, or the
relationship itself failed; every other standing relationship carries its
recorded verdict. When the final-synthesis judging standard moves, the
synthesis re-runs over the carried local results and every standing
relationship re-checks: the synthesis has no judgment record, so its standard
is the cache's `standards.cross` entry. The local classes' standards do not
include the synthesis-only sections, so they carry while the synthesis
re-runs. A run whose scope is empty and whose synthesis evidence and
final-synthesis standard are unchanged is fresh:
"cache is fresh — no conclusion's evidence changed". Conclusion-bound reuse has
one blind spot — a semantic dependency no conclusion declared — and the
plan reports it: recorded input-surface files that changed while neither a
judgment record nor the final synthesis depends on them are listed with a
suggestion to run the full command. The list
is a report, not a gate. Validate's scope decision is mechanical: the per-object read sets and Check 8 clause rule-pin/basis records decide which objects and clauses re-run (a clause-only change selects the external group), and the per-group judging standards decide which groups must re-run regardless of their read sets (see `framework/verification_scope.md` §Delta Runs → The validate delta boundary).

### Standard binding

A recorded conclusion is reusable only while the judging standard it was made
under is unchanged: the explicitly declared judging sections of the framework
documents the gate's reviewer reads (`framework/spec_flow_review.md` §2.17).
Every heading of a protocol document is explicitly classified as judging or
non-judging by the tooling manifest; only judging sections enter the
fingerprint, and an unclassified heading fails closed. Missions reproduce the
full instructions. Changing only non-judging report, workflow, or mechanism text
leaves the judging fingerprint unchanged. Each gate binds that standard where
its own reuse happens:

- **verify** binds it per session class. Every judgment record stores the
  fingerprint of its own class's standard: a **shared verify baseline** — the
  explicitly declared judging text of every verify protocol document minus the
  sections that belong to one class — plus the judging text that
  class's mission inlines (the alignment Steps for the item and unit sessions, the
  Quality Lens Standard for the quality sessions, and the final synthesis's
  `verification_scope.md` §Final synthesis and §Relationship vocabulary
  sections; the severity policy's synthesis sections stay in the shared
  baseline because every verifier grades findings under them). The final
  synthesis has no judgment record, so the cache records that class's standard
  under the `standards.cross` entry; a synthesis-only section edit changes
  that entry and re-runs the synthesis over the carried local results. A
  shared criterion edit re-runs every class. A Step criterion edit re-runs the sessions
  that line it in; a Quality Lens Standard edit re-runs the quality sessions; a
  final-synthesis section edit re-runs the synthesis. A record whose
  fingerprint is not the deployed fingerprint of its class is unusable — for
  its cache and for every other consumer of the shared record (see §Shared
  verify records). A verify cache that records a synthesis conclusion but no
  `cross` standard, or a recorded `cross` that is not the deployed one, is
  stale and re-runs the synthesis.
- **unit validate** binds it per session group. Every group's standard is a
  **shared judging baseline** plus that group's own check sections. The shared
  baseline is the explicitly declared judging text of the unit validate
  protocol documents with two kinds of section removed: the per-check sections
  (each belongs to exactly one group) and the synthesis-only sections
  no group applies — `verification_scope.md` §Final synthesis and §Relationship
  vocabulary, and `unit_validate_checklist.md` §Extraction re-verification
  (the `cross` binding owns those). The mission inlines the group's
  check sections and names the shared protocol documents the reviewer reads
  when an inlined rule refers to text it does not reproduce. The cache records
  one fingerprint per group in its frontmatter `standards` block, plus one
  under `cross` when the cache carries a final synthesis conclusion (a
  synthesis session ran, or standing relationships were carried). Editing a
  check section re-runs only its own group; editing shared judging text (the
  guide, the promise model, the severity policy, or a shared checklist section
  such as `Execution Rules`) re-runs every group, because every group applies
  it. The final synthesis binds its own section set
  (`verification_scope.md` §Final synthesis and §Relationship vocabulary,
  `severity_policy.md` §§4, 5 and 9, plus unit validate's `Extraction
  re-verification` and §15.2); a change there re-runs the synthesis over the
  carried local results, not the local groups.
- **rule validate** has no partial run, so its cache records one `standard`
  value in the frontmatter field. `gate-finalize` writes the standard the run
  was planned under; `fresh` and `promote` recompute it and fail the cache
  closed as stale when it differs.

The unit and rule validate standards are distinct: unit `validate` reads
`unit_validate_checklist.md` and `core/promise_model.md`, rule `validate` reads
`rule_validate_checklist.md`, and both read `verification_scope.md`,
`severity_policy.md`, and `spec_writing_guide.md`. Changing one
checklist or the promise model therefore invalidates only the caches judged by
it. A unit validate cache without the `standards` block was written before the
per-group binding existed: it cannot prove which standard judged each group, so
it is stale and the full command must run again. There is no compatibility
fallback to the old single value. A partial run carries a conclusion only when
that conclusion's own group standard still matches; a changed group standard
re-runs the group, and only a change covering every group (or the other
full-scope triggers in `framework/verification_scope.md` §Delta Runs) covers the
full scope.

#### Check markers (`checks`)

Every executed judgment key gets exactly one marker, attached to the file that
owns it:

- validate: the check numbers `"1"`–`"10"` (rule: `"1"`–`"6"`) on the target's own main file.
- verify `alignment`: `item:<unit>:<item>` and `unit:<unit>` (the unit-level scan) on the unit's own main spec.
- verify `quality`: `code:<file>` on the code file itself; `design:<unit>:<file>` and `architecture:<unit>` on the unit's own main spec.
- relationship conclusions: `relationship:<name>` on the unit's own main spec.
- `cross` is the summary verdict and creates no independent marker.

A marker records the key and, on merged verify caches, the check's `lens`
(`alignment` or `quality`; validate markers carry no lens). On a **failure
record** the marker additionally records `status` — the judgment outcome in a
**failure record**: `pass` (judgment ran and passed), `fail` (judgment ran and
retained at least one finding of any severity — P0–P3; the gate result itself
is still decided by P0/P1), or `carried` (not re-run — content unchanged from the pass baseline; local checks may be carried only by partial runs — delta, unit validate repair, and verify repair — while unchanged relationship checks may also be carried by full runs). The
status map is the failure-recovery input, derived mechanically by
`gate-finalize` from the accepted session verdicts. A unit validate failure
record derives a repair, so its failed objects (or all objects of an unattributed failed check), each baseline P0/P1 finding's bound objects (all objects of its check when unattributed), and persisted invalidations re-run and its unchanged pass checks carry; a rule validate failure record recovers with the full scope; a
verify repair re-runs the `fail` checks and persisted invalidations
unconditionally and carries the `pass`/`carried` checks over (see
`framework/verification_scope.md` §Delta Runs → Failure recovery).

**Status declaration contract:** `status` is **required on every fail/blocking
cache** (a failure record) — a fail cache without a per-check status map is an
invalid write, and its recovery degrades to a full re-run (see
`framework/verification_scope.md` §Delta Runs → Failure recovery). A status map
is usable only when it covers exactly the checks the record's `GATE_JUDGMENTS`
baseline holds, every value is `pass`/`fail`/`carried`, and `carried` appears
only for local checks in partial-run records, or for unchanged relationship
checks in any run. A key missing from either side, an unknown value, or a
carried local check in a full-run record is malformed state, and the recovery
degrades to the full coverage set instead of guessing. Pass caches may omit
`status` (absent = pass) — the absent-means-pass reading applies only to pass
caches, never to fail/blocking ones.

**Targeted invalidation contract** — `invalidated_checks` is an optional sorted, unique list of contradicted keys. `gate-invalidate` preserves a matching baseline and records these keys. Snapshot salvage can also supply this list. A pass with pending keys is STALE. A failure remains blocking. Unit delta planning includes the pending work, even if its evidence has not changed. An unmappable key requires full coverage. Only complete finalization can replace the baseline and clear pending work. A rule always needs a complete rule check.

- Check keys are command-specific: validate uses the **agent check number**
  `"1"`–`"10"` (the 10 agent checks of `validate@{unit}`; the mechanical
  `specflowctl validate` Check 7 — region locatability — is a support check and
  takes no marker, while mechanical Check 8 — surface associations — is the
  audit mechanism behind agent Check 9's mechanical association report); verify
  `alignment` uses `item:<unit>:<item>` and `unit:<unit>` (the unit-level scan);
  the `quality` lens uses `code:<file>`, `design:<unit>:<file>` and
  `architecture:<unit>`; rule validate uses
  `"1"`–`"6"`. Markers exist for the failure-record status map, for the merged
  verify lens coverage, and for the delta carry snapshot — they carry no
  dependency claim.
- **Merged verify coverage:** the merged verify gate requires a marker for
  every expected alignment and quality key of the current coverage set (see
  §Merged verify cache). A cache carrying no markers is rejected by both
  `fresh` and `promote` ("verify cache carries no per-check evidence").
- **No compatibility shim:** the current chunk evidence (`chunker` + `chunks`)
  is recorded in every `files` entry; an empty `chunks` list is valid for
  content that chunks to nothing (an empty or newline-only file). A cache
  without the recorded block (a partial write or corruption) is unusable as a
  baseline: a validate plan covers the full scope, while a verify plan refuses
  the delta/repair and directs a full run, `fresh` reports it as unusable, and
  readers treat it as no baseline.
  Unknown fields the format does not define are ignored.
- Carried keys are recorded with a marker snapshotted at plan time (their lens
  and, on failure records, the `carried` status), so the published cache
  carries the same lens coverage the merged verify gate requires.

### Logical References

Other cross-unit and rule dependencies — any dependency object resolved by name: a dependency unit main spec read by unit `validate` Check 7, a unit evidence record carried by the run surface, or a rule file read by unit `validate` Check 8 — are recorded as **logical references** instead of physical paths:

```yaml
files:
  - path: unit:auth            # logical reference — resolves to the current-layer unit main spec
    hash: sha256:def456...
    chunker: buzhash-v1
    chunks:
      - cid: sha256:7890ab...
        start: 1
        end: 20
  - path: unit:auth:evidence  # logical reference — resolves to the current-layer unit evidence record
    hash: sha256:def456...
  - path: rule:g_rule_http     # logical reference — global rules resolve only to the stable rule file
    hash: sha256:abc123...
```

A provider main spec's logical reference (`unit:{provider}`, or the stable physical path on a stable target) is readable as a logical reference but is pinned by the consumed promise fingerprints, not its whole-file hash: its recorded `files` entry is read-surface audit only, and the provider's narrative, acceptance items, and unconsumed promises are not part of the consumer's snapshot or cache dependency. A candidate validate's published stable provider comparison copy is the one physical exception: it is carried by its stable path, is read-only comparison evidence, is not a dependency pin, carries no snapshot identity, and is excluded from whole-file freshness and snapshot drift whenever the cache or run carries `promise_pins` (a pass cache, a failure record's repair snapshot, or the in-flight run snapshot). The current-layer `unit:{provider}` promise pin remains the contract dependency.

Logical references preserve the rule object's applicability semantics. `unit:{name}`, `unit:{name}:evidence`, and bound-rule references (`rule:b_rule_*`) resolve to the **current-layer** file (candidate first, stable fallback). Global-rule references (`rule:g_rule_*`) resolve only to the stable file: a candidate global rule is unpublished design truth and must not constrain units before promotion. The recorded `hash`/`chunks` come from the file the run actually read. Current-layer references therefore stay fresh across promotion when recorded content is unchanged, while stable-global references remain bound to the active stable constraint. The evidence form carries only the unit name; its path is deterministic. The tooling records logical references for spec objects resolved by name other than the run's own target files (`unit:`, `unit:{name}:evidence`, `rule:`); every other entry keeps its physical path (the unit's own main spec and evidence record — the promote evidence gate keys on those physical paths — and code files). An unresolved logical reference fails closed; for `rule:g_rule_*`, a candidate file does not satisfy the reference when no stable file exists.

### Structural Region Dependencies (judgment records)

Immutable judgment records separate the judgment core — kind/subject, coverage and read inputs, dependencies, row bookkeeping, consumed references, judging standard, verdict and structured result with run metadata removed — from run metadata (report text, report digest, source run). The core digest excludes run metadata; the immutable record identity adds the source run as a generation salt so rechecking after invalidation creates a new record while presentation or tooling changes never change the core digest or schema.

Cache entries do not carry region dependencies; cache freshness is
whole-file. Region dependencies survive in the **immutable judgment records**
(see §Shared verify records). An acceptance-item judgment pins its own item
region, `region:acceptance_item:<id>:<cid>`, so reordering items does not
invalidate a recorded conclusion while editing or renaming the item does, and
it pins the code surface the item declares (its `implementation_surface` plus
its `affects.files`, expanded to repository files) whole-file, so a change to
the implementation the item verifies re-runs the item instead of carrying the
alignment judgment silently. The
region is the item's `- id:` line (outside a code fence) through the line
before the next `- id:` line, or the end of the acceptance item set, with
trailing blank lines excluded. The id is the locator; a missing marker, a
missing id, or a duplicated id fails closed. A promise's or item's `source`
field is part of its region, so editing `source` re-runs the record that pins
the region. A promise's source blocks are recorded in the promise state's
`source_pins`; an item's source blocks are pinned in the item judgment. Both
use the existing `region:subsection` content identity, not a second anchor
type. Region content identities are computed over normalized text — line
endings normalized to LF and a trailing newline ensured, the same
normalization whole-file hashes use — so a CRLF checkout of unchanged content
does not change a region pin. Every other record input is
pinned by its own object: a public code judgment pins the reviewed file
whole-file (**not** the run’s supplied evidence inputs:
they stay readable but never define the record's dependencies, so neither an
unrelated evidence edit nor a newly supplied evidence input re-runs the
record); an acceptance-item judgment pins its item region, its declared source
blocks, and the code symbols its `Code basis` names plus their transitive
same-package declarations (called functions/methods, referenced types and
their methods, package vars/consts; falling back to its whole declared code
surface when the declaration is absent, non-Go, or unresolvable), so an
unrelated function-body edit carries while a change to a declared symbol or a
called helper re-runs it; a
design judgment pins the reviewed file whole-file and **exactly the spec
anchors its report declared** (`Spec basis` lines): a `###` or deeper
narrative block (`region:subsection:<heading>:<cid>`, the block running from
its heading through the line before the next heading of the same or a
shallower level), a promise entry (`region:promise:<id>:<cid>`, the promise's
`- id:` line through the line before the next promise's, located by id), or a
`##` section heading (`region:section:<heading>:<cid>`) — so an
acceptance-item edit, or a narrative or promise edit the judgment never
declared, re-runs nothing while an edit to a declared anchor re-runs the
judgment, and an anchor that no longer resolves fails closed and re-runs it;
an architecture judgment is a whole-unit code-structure verdict, so the
declared code surface's structural surface (package, imports, and top-level
declaration kinds, signatures, type shapes, and constant/variable values;
whole-file fallback for languages without a structural
parser) is pinned — a structural code change reopens it while a function-body
edit does not — and its spec side is pinned at exactly the `Spec basis` anchors
the report declared, so an edit elsewhere in the spec does not re-run it. The unit-level alignment scan (`unit:<unit>`)
keeps one aggregate verdict and records its checklist work as rows instead
(§Unit-scan row bookkeeping). An unknown region type fails closed.

### Unit-scan row bookkeeping

The unit-level alignment scan (`unit:<unit>`) is one conclusion with one
aggregate verdict, but its evaluation is recorded as a row catalog so a change
invalidates exactly the rows that read it instead of the whole unit-wide
judgment (`framework/verification_scope.md` §Coverage Model → Unit-scan rows):

- **Row kinds.** One declaration row per structural-declaration source — the
  rule set (`decl:rules`, present when the unit has rules), a promise entry
  (`decl:promise:<promise-id>`), or an evidence-record section
  (`decl:evidence:<item-id>`) — one surplus row per declared code file
  (`surplus:<file>`), one non-runnable row per `runnable: no` acceptance item
  (`non_runnable:<item-id>`), and one coverage row for the Step 5 Part 2
  runnable-set assessment (`coverage:<item-set-id>`). The coverage row's id is
  derived from the complete acceptance-item set (each item id and region
  content), so any item addition, removal or content change produces a new row
  identity. The other row ids are stable identities; the coverage row's id is
  the item-set content identity. The catalog is derived mechanically from the
  unit spec's structured content and fixed at plan time, so a row the catalog
  declares cannot be silently skipped.
- **Row pins.** Each row records its own dependency pins: a declaration row
  pins its spec region (`region:promise:<id>:<cid>` or
  `region:section:<heading>:<cid>` on the evidence record) plus the structural
  surface of the code files the reviewer verified the declarations in; a
  surplus row pins its code file whole-file plus every promise and
  evidence-section region (its undeclared-behavior question is answered against
  the complete declaration catalog); a non-runnable row pins its item region;
  the coverage row pins every acceptance-item region (its runnable-set question
  is answered against the complete acceptance-item set). Each promise
  declaration pins its own provider contracts. The `decl:rules` row covers rule
  compliance and pins the unit's own spec whole-file plus the declared
  implementation surface whole-file so implementation-behavior edits reopen it.
  Clause decisions live in `rule_clauses` with their resolved unit-spec basis pins.
- **Row verdicts.** `match | undetermined | mismatch` (declaration),
  `clean | surplus` (surplus), `ok | defect` (non-runnable and coverage). The
  aggregate verdict is recomposed from the rows: any mismatch or surplus row is
  a `MISMATCH`, any undetermined or defective row is a `CANNOT_DETERMINE`, and
  only all-clean rows are `ALIGNED`. A mismatched or surplus row carries at
  least one finding bound to `unit:<unit>`. This is an existence rule over the
  post-synthesis terminal finding set, not a one-finding-per-row count: one
  merged finding may cover several rows. The one-block-per-retained-row rule
  belongs to the session report and is enforced at submission
  (`framework/verification_scope.md` §Report Field and Parse Contract).
- **Delta scope.** The scope is derived from the record itself, not only when
  the record fails to verify. Row-level scope is available only for a passing
  conclusion: a baseline whose logical status is not `pass`, or whose aggregate
  verdict is `MISMATCH`, re-runs whole, because a failed conclusion must be
  re-judged rather than carried. A changed session-class standard reopens
  the whole conclusion. Otherwise re-run rows whose own pins no longer
  hold, plus current catalog rows the baseline never judged; a change to the
  acceptance-item set produces a new coverage row, and a change to the
  declaration-row set (a promise entry or evidence-record section added or
  removed) reopens every surplus row too, because the surplus question is
  answered against the complete declaration catalog and a recorded row's pin
  list cannot see a declaration source that did not exist when it was judged.
  A declared code surface that gained a file re-runs its existing declaration
  rows and the new file's surplus row — a new implementation file can change a
  Step 1 declaration verdict — while unaffected Step 5 rows carry.
  The scan session receives only the re-run rows; every other row carries from
  the baseline record, and the finalized record merges both sides. The
  plan-time catalog is the mission's assigned row set: a full report judges the
  complete catalog, a row-scoped report judges the re-run subset, and
  submission rejects a report whose row set differs — a missing or foreign row
  is a submission error, not a finalize-time dead run. An explicit
  `--rerun unit:<unit>` re-judges the whole catalog and is never narrowed to
  the derived row set. When every row re-runs (or the record is unusable), the
  conclusion re-runs whole. The recorded report of a row-scoped run carries
  only the re-run rows' `row` lines; the aggregate summary lines and the
  overall verdict line belong to a full report.
- **Freshness.** `fresh` and `promote` require every row's pins to hold
  (the record is live when no row is dead); the delta planner uses the same
  row-level pins to derive the re-run set, so a carried row's judgment can
  never rest on changed content. A cache that records a synthesis conclusion
  also requires its `standards.cross` entry to match the deployed
  final-synthesis standard (§Standard binding); a missing or moved entry makes
  the synthesis conclusion stale.

`mode: full` means a complete run of all checks/steps — the judgment set is complete relative to the declared object catalog, not a subset. Only complete-coverage runs publish caches: full runs (`validate@{target}` / `verify@{unit}`), delta runs (`revalidate@{unit}` / `reverify@{unit}`), and repair runs (`revalidate@{unit}` over a unit validate failure record; `reverify@{unit}` over a failure record or salvaged baseline; see `framework/verification_scope.md` §Delta Runs). Focused unit results persist at submission. Only complete coverage can replace the cache. A focused blocking submission records affected keys in `invalidated_checks` in the same write transaction. The `basis` field distinguishes the three complete-result writers for audit: `basis: full` (or absent) means the plan covered the full scope — a full run, or a validate delta plan that upgraded to the full scope; `basis: delta` means the run re-executed the conclusions whose own evidence pins no longer held and carried the rest over from a pass baseline (a validate delta that re-ran a subset of objects or a verify delta from a pass baseline); `basis: repair` means a unit validate run recovered from a **failure record**, or a verify run recovered from a **failure record** or from a **salvaged pass cache** — it re-executed the failed judgments, the persisted invalidated checks (for verify, the invalidated judgment records), and explicit `--rerun` overrides, and carried the rest over (see §Format → Targeted invalidation contract and `framework/verification_scope.md` §Delta Runs). A **validate** cache carries no review record: the tooling derives its scope mechanically; `basis: delta` means the run re-ran a subset of objects, `basis: repair` means a unit validate run repaired a failure record, and `basis: full` means the plan covered the full scope. A verify delta cache derives its scope from the conclusion records. A replacement plan may also import an accepted pending judgment whose pins still hold (mandatory recovery keys require a focused review against that same blocking baseline); it counts as executed for the gate status and counts, an imported public code binding records `source: imported`, the run-state session records its source run/session in `imported_from`, and `--rerun` forces a fresh execution.

### Advisory carry (validate P2/P3)

Unit validate grades P2/P3 findings as non-blocking advisories (`framework/severity_policy.md` §11), and the cache records them so a finding the user chose not to fix does not re-fire on every later pass:

1. **Recording.** `gate-finalize` writes each P2/P3 finding into the cache's findings body with the check key it belongs to, and the `p2_count`/`p3_count` frontmatter fields carry the counts on both pass caches and failure records. The advisory's `ref:` anchor is tracking information; the binding region is the check judgment it was raised under (a validate cache's freshness is whole-file — `framework/validation_cache.md` §Structural Region Dependencies).
2. **Carry.** A partial run copies the recorded advisories forward with their check's carried judgment — no re-raise, no session, no final synthesis — as long as that check does not re-run. When any object of a check carrying recorded advisories re-runs, the check also re-runs the advisory's bound objects belonging to that check (its `AffectedObjects` filtered by each object's check); an advisory with no bound object for that check falls back to every object of that check, so the owning session re-judges the advisories instead of silently dropping them. Carried advisories never enter the gate-driving counts, `Result`, or `Blocking promote`.
3. **Re-raise.** When the check re-runs (any edit to the file its judgment covers makes the validate cache stale, and a partial run forces the failed and affected checks), the owning session re-judges its advisories on the fresh evidence too: each is re-reported, upgraded, or dropped.
4. **No invalidation path.** `gate-invalidate` never targets a P2/P3 finding, and a targeted P2/P3 result writes no invalidation: only P0/P1 disturb the cache.

### Verify result semantics

The verify cache uses the same `pass` / `fail` vocabulary as validate, at the gate level:

- `result: pass` — no P0/P1 blocking findings. May carry P2/P3 pending items via `p2_count`/`p3_count` (declare `blocking: false`, or omit the field — absent means not blocking).
- `result: fail` — a **failure record**: a delta or repair re-run (`revalidate@{unit}` / `reverify@{unit}`) found P0/P1 and recorded the failure instead of deleting the cache, or a candidate verify full-run FAIL wrote one (see §Failure handling by gate role). It must declare `blocking: true`; the gate rejects it as `BLOCKED` (promote must not proceed). A fail-result cache without the blocking declarations is an invalid write and fails closed.

The per-item ALIGNED / MISMATCH / CANNOT_DETERMINE verdicts of the `alignment` lens are finding-level vocabulary and are unrelated to the cache `result` field.

### Merged verify cache (alignment + quality)

The one `verify_result.md` carries both lenses. Its `files` entries tag every check marker with its lens (`alignment` for item, `unit:<unit>` and relationship keys, `quality` for public code, design and architecture keys), so the cache records an `alignment` section and a `quality` section:

```yaml
---
command: verify
unit: user_auth
mode: full                  # always full
result: pass                # pass | fail
p0_count: 0
p1_count: 0
p2_count: 1
p3_count: 0
actionable_count: 1
needs_decision_count: 0
blocking: false             # required on a failure record (true); optional on a pass cache (absent = not blocking)
target: candidate           # candidate | stable
timestamp: "2026-06-30T10:00:00Z"
standards:                  # the final synthesis has no judgment record; its standard is bound here
  cross: sha256:7a10...     # required because this cache records a synthesis conclusion
files:
  - path: src/auth/login.go
    hash: sha256:def456...
    chunker: buzhash-v1
    chunks:
      - cid: sha256:7890ab...
        start: 1
        end: 40
    checks:
      - check: "code:src/auth/login.go"
        lens: quality
  - path: docs/specs/units/candidate/unit_user_auth.md
    hash: sha256:abc123...
    chunker: buzhash-v1
    chunks:
      - cid: sha256:112233...
        start: 1
        end: 23
    checks:
      - check: "item:user_auth:AUTH-AC-001"
        lens: alignment
      - check: "unit:user_auth"
        lens: alignment
      - check: "design:user_auth:src/auth/login.go"
        lens: quality
      - check: "architecture:user_auth"
        lens: quality
      - check: "relationship:contract_consistency"
---
<!-- GATE_JUDGMENTS_BEGIN
{"schema_version":5,"logical_status":{"item:user_auth:AUTH-AC-001":"pass","unit:user_auth":"pass","code:src/auth/login.go":"pass","design:user_auth:src/auth/login.go":"pass","architecture:user_auth":"pass","cross":"pass"},"records":{"code:src/auth/login.go":{"id":"<digest>","digest":"<digest>","slot":"<protocol>/code/_/src/auth/login.go/_","layer":"candidate","source":"reused"},"design:user_auth:src/auth/login.go":{"id":"<digest>","digest":"<digest>","slot":"<protocol>/design/user_auth/src/auth/login.go/_","layer":"candidate","source":"executed"},"architecture:user_auth":{"id":"<digest>","digest":"<digest>","slot":"<protocol>/architecture/user_auth/_/_","layer":"candidate","source":"executed"},"item:user_auth:AUTH-AC-001":{"id":"<digest>","digest":"<digest>","slot":"<protocol>/item/user_auth/<subject digest>/<spec context>","layer":"candidate","source":"executed"},"unit:user_auth":{"id":"<digest>","digest":"<digest>","slot":"<protocol>/unit/user_auth/_/_","layer":"candidate","source":"executed"}},"findings":[],"synthesis_digest":"sha256:...","deferred_findings":[],"relationships":["contract_consistency"],"relationship_consumed":{"contract_consistency":["item:user_auth:AUTH-AC-001"]}}
GATE_JUDGMENTS_END -->
## Findings

### P2 - src/auth/login.go:42 — Missing input validation on email field
  problem: the email field is written to the response without input validation.
  evidence:
    - `email := r.FormValue("email")` — src/auth/login.go:42
    - `pass_condition: "invalid email input is rejected with HTTP 400"` — unit_user_auth.md item AUTH-AC-001
  impact: malformed input reaches the response path; the declared rejection behavior is not implemented.
  fix: validate the email field and reject invalid input with HTTP 400.
  # A quality finding suppressed by a recorded spec rationale is not retained:
  # (suppressed) src/auth/config.go:88 — hardcoded key — accepted_tradeoff (dev-only config)
```

A PASS cache follows the same shape with `result: pass`, `blocking: false` (or no `blocking` field — absent means not blocking), no P0/P1 findings, and `p2_count`/`p3_count` matching the findings body. `promote --unit` requires the merged cache to record a marker for **every** expected key of **both** lenses and to be fresh, `mode: full`, and non-blocking; a cache that covers only one lens is rejected.

## Chunking and Content Identifiers

Each file is split into content-defined chunks (CDC) before any freshness
comparison:

1. Read the file content as UTF-8 text
2. Normalize line endings: `\r\n` → `\n`, then standalone `\r` → `\n`;
   ensure a trailing `\n` (append if missing)
3. Split the normalized text into content-defined chunks using a rolling
   hash (Rabin-style, 64-byte window; the boundary mask grows with chunk
   size so boundaries are content-driven and average roughly 2–4 KB, larger
   for big files)
4. Compute the SHA-256 of each chunk's bytes; format as `sha256:<hex>` —
   this is the chunk's **content identifier (CID)**
5. The whole-file hash is the SHA-256 of the entire normalized text,
   formatted the same way

**A CID is content identity, not position.** A chunk's CID changes if and
only if its content changes — inserting or deleting content elsewhere in the
file does not move or renumber the depended-on chunks (boundaries re-align
only near the edit, then resynchronize). This is what makes dependency
evidence stable across unrelated edits to shared files.

**The ordered chunk sequence is the change detector.** Under the review
model, each cache entry records its ordered chunk sequence with line
positions (`chunks`). `gate-plan --mode delta` aligns that baseline
sequence against the current content — ordered and bidirectional (LCS
alignment): edits, insertions, deletions, moves, and reordered blocks all
appear in the change set, and any content change is detected because the
chunker is a deterministic function of content (identical ordered sequences
imply identical content). Comparing sets instead of sequences would miss
moves; checking only "baseline chunks still present" would miss pure
additions; neither shortcut is used.

The chunker is content-driven, so content that normalizes to nothing — an
empty file, or a file containing only the trailing newline — yields **no
chunk**. An entry for such a file records the `chunker` with an empty `chunks`
list: the recorded block is the evidence, and the empty list truthfully says
the content has no chunk. This is what lets a surface that contains a 0-byte
placeholder (a tracked `.gitkeep`) be verified and finalized like any other.

The normalization is the same one used by `specflowctl review` input
fingerprints. It guarantees cross-platform consistency regardless of git's
autocrlf settings or the agent's operating system.

## Trust boundary

A carried validate judgment is anchored to unchanged content: a validate delta produces `basis: delta` when a subset of the per-object catalog or Check 8 clauses re-runs, and every carried object is carried only when each read ref recorded for that object still resolves to the same content at finalize while every carried clause is carried only when its recorded rule pins still match and every recorded unit-spec basis region still resolves to the same content. There is no reviewer and no judgment-based carry to audit. A carried verify judgment is anchored to its own printed judgment-record pins. The remaining blind spot is a semantic dependency no object or conclusion declares. For verify, `fresh` and `gate-plan` report the recorded input-surface files that changed while no conclusion depends on them and suggest a full run (§Conclusion-bound verify freshness). For validate, the object catalog is derived from the spec's declared links; a semantic dependency no link declares is not detected by the delta. The validate delta is therefore complete relative to the recorded catalog, not semantically complete. A full run re-asks every judgment against current content and is the only recalibration. A cache without the required chunk evidence is unusable as a baseline and requires a full run.

## Failure handling by gate role

Every candidate full-run FAIL writes a **failure record** for both gates — `result: fail` + `blocking: true`, a findings body, and a per-check `status` map (`pass`/`fail` for every executed judgment; full runs re-execute local checks and may carry unchanged relationship judgments). The record replaces any prior cache: it blocks promote exactly like a missing cache, and it is the failure-recovery baseline. No full-run FAIL deletes a cache.

The uniform rule follows from what a carried-over judgment is anchored to. A partial run may carry a `pass` judgment only when the judgment was executed as a complete check by an independent reviewer, its recorded content is unchanged at finalize, and the relationships whose consumed keys re-ran are rechecked against the repaired content; promote still refuses anything but a complete-coverage pass. A validate delta produces `basis: delta` only when every carried object's recorded read refs are unchanged at finalize, so its recorded evidence is the current content. Those conditions hold identically whether the judgment passed inside a failed full run or inside a passed one. A unit validate failure record derives a repair: its failed judgments re-run and its unchanged pass checks carry under the same rule; a rule validate failure record recovers with the full scope; a verify repair re-runs every `fail` judgment, the persisted invalidations, invalidated verify records, the current keys the baseline never declared, and explicit `--rerun` overrides.

Stable-only confirmation FAILs use the same record shape with `target: stable` and `basis: full`.

The verify gate's carry-over rests on the same evidence rule on top of its own anchor: its trust anchor is the spec, and promote enforces the validate gate before the verify record matters — so a carried verify key whose declared evidence is unchanged is anchored to a spec that is itself confirmed sound. The quality lens's per-file assessments are self-contained per file, so an unchanged file's assessment carries on the same basis.

A unit delta re-run (`re*`) writes or updates the same record on FAIL for both gates. A delta FAIL's record is trusted on the same basis: it carries over only judgments whose recorded content is unchanged at finalize. A validate delta's carried objects are proven unchanged by their recorded read sets, so its carried content is unchanged; a verify delta's carries are covered by the conclusion's own recorded pins. A judgment whose content moved is never carried.

## Write Rules

### Tooled writes

The cache format is a byte-exact machine-consumed contract: `hash` and the ordered chunk sequence are recorded verbatim, and `fresh`/`promote` compare whole-file hashes byte-for-byte. Hand transcription of those values is the root of transcription errors (a 64-bit CID typo is silently treated as evidence). Since the values are mechanically derived from file content, they are **computed by the tooling, never supplied by the agent**.

A promote-consumable cache is written by a **coverage gate run**: the input snapshot and the coverage set are fixed before any judgment executes; each session report is validated and recorded as it is submitted; the coverage set is closed mechanically; and the cache is written only if every coverage key is covered (and the final synthesis is accepted when the run requires one — unit validate: assigned relationships, blocking P0/P1 findings, or a moved recorded synthesis standard; verify: assigned relationships, blocking P0/P1 findings, or a moved recorded synthesis standard; rule targets never synthesize) and the inputs still verify against the snapshot at the end — unchanged for a promotable write, or salvaged with the drift's affected keys recorded as invalidated (see the Snapshot check below). Verify runs first discover evidence file paths without making judgments, then include them in the plan-time snapshot.

```
gate-plan → immutable input snapshot + coverage set → computed reviewer units (one per kind and lens, or per reviewed file for verify quality), joined by the coordinator into sessions (a session's key set is split only on its own over-capacity declaration) → gate-mission (per session) + gate-submit (per session) → gate-mission --final (only when the run requires it: relationships are assigned; unit validate — blocking P0/P1 findings or a moved recorded synthesis standard; verify — blocking P0/P1 findings or a moved final-synthesis standard) → gate-finalize
```

For verify, follow `framework/verification_scope.md` §Verify evidence discovery before planning. Preview partial work before collecting paths. Supply the actual manifest with `--inputs-file` and force newly affected conclusions with `--rerun`.

**1. `specflowctl gate-plan` fixes the run's input snapshot and computes the coverage set:**

```
specflowctl gate-plan --gate validate|verify (--unit NAME | --rule ID) \
  --target candidate|stable [--relationships NAMES|none] [--mode full|delta] [--inputs-file PATH] [--rerun CHECK_KEY]... [--replace-open] [--repo-root PATH]
```

`--mode` accepts `full` and `delta`. A delta plan over a unit validate or verify failure record, or over a verify salvaged pass cache, derives `repair` and records it as `basis: repair`; `repair` is not a command-line mode.

- **Derived input surface:** the tooling resolves the gate's protocol inputs for the target and layer — the target's own files (unit main spec + evidence record; for a rule, the rule file and its stable sibling), the dependency spec objects (promise provider units' main specs, `rule_refs` rules, the stable global rule set), and, for verify, the declared code surface (`implementation_surface` directories expanded to their repository-content files — the files Git tracks plus untracked files that are not ignored — plus `affects.files`). Verify planning fails closed on that surface: every acceptance item's non-`<pending>` `implementation_surface` must be a single path resolving to at least one real file and must not name a spec document — a semicolon list, wildcard pattern, nonexistent path, a directory with no repository-content files, or a spec-document value rejects the plan with the item id and the reason before any run state is written; a spec-document `affects.files` value rejects the plan on the same field-role rule, while a path that does not exist yet stays tolerated as a divergence. An all-`<pending>` spec that resolves no code file has no verifiable object and is rejected before run state is written; a partially backfilled spec still plans, and its remaining `<pending>` items are judged by verify Step 6 as MISMATCH. Verify planning also requires a promise-model-valid spec: an item-less spec has no alignment object, and the promise model already requires every promise to be covered by an acceptance item, so `gate-plan` runs the promise-model checks first and rejects a promise-invalid spec before any run state is written (the mechanical `specflowctl validate promise-model --unit <name> --layer <candidate|stable>` reports the same spec). Logical unit and bound-rule references record their current-layer resolution; promise provider dependencies are the one exception — they resolve in the target layer's promise scope (current layer for a candidate, published stable layer for a stable confirmation) so a stable run reads only stable provider truth. Promise provider main-spec references are snapshot inputs for readability, but their snapshot identity is the consumed promise contract fingerprints in the target promise scope, not the provider file's whole-file content: a provider narrative, acceptance-item, or unconsumed-promise edit is not a snapshot change, and a layer move with unchanged contracts is not a divergence; only a recorded consumed promise contract fingerprint change is content drift, while a consumed promise appearing or disappearing on the provider ref or an unresolved consumed promise contract is a structural divergence. A candidate validate whose provider has a candidate also carries the provider's published stable main spec as read-only comparison evidence; that copy carries no snapshot identity at all — it is not a dependency pin, never participates in the snapshot comparison or pending dependency pins, and its whole-file freshness is not a gate input, so a provider narrative edit does not stale the consumer. Logical global-rule references record their stable-layer resolution. Candidate-only global rules are not unit-gate inputs. Every physical entry must resolve inside the project root and is recorded by its canonical repo-relative path, resolved file, and content hash; lexical escapes and symlinks that resolve outside the project are rejected before run state is written.
- **Extra inputs (input manifest, `--inputs-file`):** these are evidence inputs available to every session, not work targets. Files, directories (expanded to their repository-content files), and logical references have the same role. Physical inputs must resolve inside the project root; absolute external paths, lexical `..` escapes, and escaping symlinks are rejected. Valid inputs enter the immutable snapshot and session `read_refs`, but never create coverage keys. Only the spec-derived surface determines coverage keys. The manifest itself is scratch input and must not be a repository-content file — keep it under `meta/plan_inputs/` or outside the repository (see `framework/verification_scope.md` §Input roles).
- **New verify evidence in delta/repair:** a physical manifest entry absent from the baseline cache's recorded evidence is background material: it creates no coverage key and re-runs no conclusion, because a conclusion's reuse is decided by its own pins, never by the run's input surface. The plan notice names the new paths. (A file that a conclusion actually depends on is already pinned by that conclusion's record, so a real change still re-runs it.)
- **Relationship scope:** unit plans require `--relationships name[,name...]|none`. The coordinator selects relationships touched by the current change; failed or invalidated baseline relationships are forced (a derived unit validate or verify repair), and unchanged passing ones carry mechanically when nothing changed (validate otherwise routes them through the mechanical delta plan; verify re-runs a standing relationship only when one of its recorded consumed keys re-runs, a pinned synthesis evidence input changes, its recorded status failed, or the final-synthesis standard moved, falling back to the relationship's key classes when no consumed keys were recorded). Each checked relationship records its result under `relationship:<name>`. A relationship-only incremental run can have an empty local coverage set. Rules accept no relationship flag.
- **Coverage set:** `gate-plan` computes the deterministic coverage set for the gate/target/mode (see `framework/verification_scope.md` §Coverage Model → Coverage keys). `--mode delta` (both gates) derives the re-run set mechanically from the baseline cache (or failure record); for verify the planner derives the repair when the baseline is a failure record or a salvaged pass cache, and records the carried-over check keys.
- The tool prints the `run_id`, the snapshot summary, and the coverage set, and writes the run state to `meta/gate_runs/{run_id}/run.json`; each session gets one state file under `meta/gate_runs/{run_id}/sessions/` (a missioned session records its mission marker; acceptance fills in the parsed result) — local process state, not a spec, not committed. A provider unit main-spec read ref is verified in the in-flight snapshot, session submission pins, and pending import by its consumed promise contract fingerprints rather than its whole-file bytes; among read refs, only own spec, evidence record, rules, and extra inputs stay whole-file pins, while the verify code surface entries and physical `affects.files` / `affects.evidence_files` refs also stay whole-file pins. A session id is a logical identity; its state filename is a fixed-length hash-derived name and the state object retains the original id, which loading validates. There is no legacy filename lookup: an unfinished run created by a different state layout is replanned instead of partially interpreted. At most one open run exists per (gate, target, layer); a new `gate-plan` for the same tuple replaces the previous run. A replacement is refused when the open run has missioned but unaccepted sessions, or accepted reviewer sessions without pending records; `--replace-open` explicitly discards them. Mission generation assembles and renders the mission and validates the `--out` scratch path before it records the mission marker, so a mission command that cannot assemble or render its mission, or write its `--out` scratch file, leaves the run unmissioned. An accepted session's judgment is also written to `meta/pending_judgments/` per coverage key, so a replacement run imports every key whose standard and evidence pins still hold and whose recorded read set covers the key's current required evidence (a public code judgment additionally must still pass its canonical record check) — except a key the new plan explicitly forces with `--rerun` (a full or delta plan can force it) and, over a failure-record or invalidated baseline, a coverage key intersecting the mandatory execution set (failed local judgments, mapped invalidations, finding-bound checks; for unit validate the whole containing check group), which always re-execute; if the baseline's structured state is unusable or a mandatory key does not map, nothing is imported; a unit validate check-group record must also carry a verdict for every group check the new plan does not carry and cover every object the new plan requires (a full plan requires the group's whole object catalog), with each `file:` object's recorded presence still current, or its group re-runs; a unit-scan record must also have judged exactly the row set the new plan assigns — the full catalog for a full plan, the re-run rows for a row-scoped plan — or the scan re-runs; the imported checks and findings are narrowed to the checks the new plan requires. Finalize deletes the target's pending records once the cache or failure record is published. The final synthesis is a derived conclusion over the local judgments, not a coverage key: it has no pending record, and a replacement plan re-derives it when one is required. An open run can also gain supplementary evidence in place when a reviewer reports a missing file: `specflowctl gate-extend --run <id> (--paths PATH[,PATH...] | --inputs-file PATH)` adds the inputs under the same repository lock while keeping the run id, the coverage set, and every accepted session (see `framework/verification_scope.md` §Verify evidence discovery before planning). Gate-run state mutations are linearized by one repository-local operating-system lock: planning holds it across replacement and creation, submission holds it across terminal-state validation and the session-state transition, and finalization holds it from the fresh run load through cache publication and consumption. The lock is released by the operating system when the process exits, so a crash cannot leave a stale ownership marker. Session execution remains parallel — only the short local-state transitions are serialized.

**Targeted P0/P1 invalidation** — for a blocking unit checkpoint or a direct rule check,
the coordinator records it before returning control:

```
specflowctl gate-invalidate --gate validate|verify (--unit NAME | --rule ID) \
  --target candidate|stable --check CHECK_KEY [--check CHECK_KEY]... [--repo-root PATH]
```

The command runs under the same repository mutation lock as planning and
finalization. It preserves the pass or failure baseline and adds the keys
to `invalidated_checks`. In the same locked transition it
removes any matching open gate run, so a run planned before the targeted
finding cannot later overwrite the invalidation with a pass cache. The run
state is deleted; plan a new run. This command records recovery state only —
it never publishes a targeted result as a complete gate cache.

**2. Execution.** Read `specflowctl gate-status --run <run_id> --format json` and take its `reviewer_batches` (the run's computed reviewer units, one per report kind and lens, or per reviewed file for verify quality) and `split_required_keys` (the keys whose assigned batch a session already declared over capacity — split those into smaller sessions of the same lens; `framework/verification_scope.md` §Session capacity). Join the units of one lens and kind into a session before missioning them: joining never widens the read surface, and a verify quality session may hold the code and design keys of several files. Then for each session run `specflowctl gate-mission --run <run_id> --keys <k1,k2,...> --format prompt [--repo-root PATH]` and send its output verbatim as the mission to one independent reviewer that is read-only on repository content (it writes only its own report at the mission's Report path and runs the mission's single `gate-submit` command). The mission includes exact `read_refs`, the semantic checklist path, constraints, report contract, and submission command. `gate-mission --format json` exposes the same mission as structured data. Each session executes independently and declares evidence only from its session-local read refs. A report-kind rejected session's regenerated mission includes its latest rejection reason; an input-kind rejection is not re-missioned — the coordinator replans the run.

**3. The reviewer records its own session report with `specflowctl gate-submit`:**

```
specflowctl gate-submit --run <run_id> --session <session_id> --keys <k1,k2,...> --report <path> [--repo-root PATH]
```

- **Mechanical validation:** the report must be non-empty and structurally complete; declarations must resolve inside the submitting session's `read_refs`, not merely somewhere in the run snapshot. The accepted report and its parsed result are persisted together.
- **Key assignment:** the assigned keys must belong to the run's coverage set, must not already be covered by an accepted session, and must share one lens; the one kind exception is a verify quality session pairing a file's `code:<file>` key with its unit's `design:<unit>:<file>` key (see `framework/verification_scope.md` §Coverage Run Mechanics). The session id is derived from the key batch.
- **Result binding:** the final synthesis records the digests of the exact accepted results it consumed. It additionally must dispose every input finding and map each new synthesis finding to the logical keys it makes fail so repair scope remains derivable. Each retained finding's severity is the severity assigned by the session that raised it; the synthesis may raise it conservatively on retain or merge when the read evidence proves a larger impact, and lower it through the §9.4 evidence-backed regrade (`framework/severity_policy.md` §9). `gate-submit` derives each logical judgment's effective status from the resolved terminal retained set and stores it with the accepted result — the report carries no status lines; for each non-cross key the derived status is `fail` if and only if a retained finding of any severity affects that key, and the derived `cross` status mirrors the synthesis verdict.
- **Outcome:** a submission precomputes and validates every derived public and pending record against the run snapshot before writing; a valid report is `accepted` (terminal) and its public records, pending records, run state, and session state are committed together (a write failure rolls every file back, leaving no partial state), while an invalid report is `rejected` (a `report` rejection may be re-submitted; an `input` rejection requires replanning the run). A rejection records `rejection_kind` `report` when the reviewer can fix the report, or `input` when input drift or run state prevents acceptance and the coordinator must replan. Terminality is enforced inside the same locked transition that writes the session state: two concurrent submissions cannot both pass the pre-write status check, and the later transition observes the first terminal result instead of overwriting it. A session that is not accepted publishes no canonical public judgment record.

**4. `specflowctl gate-finalize` writes the cache:**

```
specflowctl gate-finalize --run <run_id> [--timestamp ...] [--repo-root PATH]
```

- **Coverage closure:** every coverage key must be covered by exactly one accepted session (plus the carried baseline judgments for partial runs). Unit targets require an accepted final synthesis when relationships are assigned, the primary pass produced blocking P0/P1 findings, or the recorded synthesis standard moved (validate or verify); a P2/P3-only unit run (validate or verify) with no moved synthesis standard finalizes directly. Rule validate derives from its single accepted checks session; its logical-status map must cover every current rule-checklist key exactly once before a cache can be written.
- **Snapshot check:** the tool re-resolves the input surface and compares every entry against the snapshot according to its declared identity: whole-file inputs (own spec, evidence record, rules, extra inputs, and code files) compare path set, layer resolution, and content hash; promise-governed provider main-spec refs compare the consumed promise contract fingerprints in the target promise scope (a layer move with unchanged contracts is not a divergence; a recorded consumed contract fingerprint change is content drift, while a consumed promise appearing or disappearing on the ref or an unresolved consumed contract is a structural divergence); a read-only comparison copy (the candidate validate published stable provider spec) carries no snapshot identity and is ignored. Evidence assembly is bound to the same snapshot: every freshly computed whole-file cache entry must have the whole-file hash recorded for that declaration at `gate-plan`, and the complete input surface is compared again after evidence assembly, before the candidate cache is rendered and published. Provider promise-governed entries are read-surface audit entries and are not compared by whole-file snapshot hash; their contract identity is checked through `promise_pins`. This is the time-of-check/time-of-use closure: recorded evidence can only describe content the judging sessions actually read, at the granularity the dependency model declares. A divergence is classified, and the class decides the outcome:
  - **Content drift** (a recorded whole-file input's bytes changed, a logical reference other than a promise provider moved to a different layer, a recorded file disappeared, or a recorded consumed provider promise contract fingerprint changed) on a **full run** does not discard the run. The affected keys are computed mechanically — for whole-file drift, the coverage keys whose plan-time read set intersects the drifted declarations; for provider contract drift, the checks/objects whose declared read set names `provider:<promise-id>` (validate check-group objects and verify promise-consuming item/unit-scan keys), not the whole coverage group; a verdict can only be influenced by material its session read, and the read set is fixed at plan time and enforced at `gate-submit`. The run is **salvaged**: the result is persisted as the verdicts dictate, the drifted whole-file evidence entries are re-bound to their plan-time hashes (the change cannot be localized — the chunk sequence is recorded empty), a drifted provider promise pin records the `salvaged:` marker so the cache stays STALE until recovery, the affected keys' report keys are written to `invalidated_checks`, and the verify run publishes no judgment record for an invalidated key (an unbound record forces the recovery plan to re-run it). A salvaged **pass** cache is a recovery baseline, never promotable: `fresh` reports it `STALE` until the gate's recovery plan re-runs the invalidated keys and rewrites the evidence (validate: `revalidate@{unit}` including the pending keys; verify: `reverify@{unit}`, whose derived repair re-runs exactly those keys). A salvaged **failure record** keeps its unresolved P0/P1 findings: `fresh` reports it `BLOCKED`, or `STALE` when its re-bound evidence no longer matches current content; either way the reason names its findings and the pending keys, and the next recovery plan re-runs the failed and invalidated judgments together (unit validate and verify: the derived repair; rule validate: the full scope).
  - **Structural divergence** — the surface shape itself changed (a ref or surface appeared or disappeared, a new file inside a declared surface, a moved review protocol, an unresolvable surface — including a provider main spec that can no longer resolve a consumed promise, or a consumed promise appearing or disappearing on an existing provider ref) or the drift hit a delta/repair run, whose carried keys have no session coverage to re-attribute — rejects the finalize: no cache is written, the run state is deleted, and a new `gate-plan` is required.
- **Judgment is closed by accepted artifacts:** the session executors assign their protocol-owned verdicts/severities, the final synthesis (when it runs) checks only the assigned relationships and disposes existing findings — raising each terminal retained finding's severity conservatively when the read evidence warrants it, lowering a retained finding's grade only through the §9.4 evidence-backed regrade — and routes deferred findings by recorded ownership, and `gate-finalize` mechanically derives `result`, `blocking`, severity counts, and the effective-status map from the canonical finding set (the map was derived from the same terminal set at synthesis acceptance). No logical key can be marked failed without a gate-driving retained finding, no gate-driving retained finding can leave an affected key marked passed, and no severity other than the canonical one can affect the cache. A finding deferred to another unit is retained for audit and routed, but marks no key and does not block. The canonical severity is written into `GATE_JUDGMENTS` and is the value carried into a later delta/repair run. The coordinator supplies none of these values and cannot override the final synthesis.
- **Evidence is computed by the tool from the run's input surface:** reports carry no dependency declarations. The tooling records one `files` entry per input-surface file with its whole-file hash and ordered chunk sequence (bound to the plan-time snapshot), attaches a marker for every executed judgment key to the file that owns it (tagged with the check's lens on merged verify caches), and snapshots the carried keys' markers from the plan. A transcribed CID cannot enter a cache file.
- **Failure-record status map:** for a derived FAIL cache the tooling copies the effective-status map it derived at synthesis acceptance (or, for a run without synthesis, the closure over its accepted local results) and marks baseline judgments not re-run `carried`.
- **Carried-over judgments (partial runs):** the tooling loads the structured judgments and the carried keys' check markers (lens and, on failure records, the `carried` status) into the run at plan time. The final synthesis consumes carried unit judgments; rule finalize uses its single checks session's complete judgment set.
- **Render, validate, then publish:** the tool renders the complete candidate cache in memory and runs the gate's own freshness chain (`CheckValidate`/`CheckVerify` and their stable/rule variants) against that candidate — including the merged verify live-lens check. A pass cache must come out `FRESH`; a failure record must come out `BLOCKED` (its designed state — it blocks promote and is the failure-recovery baseline), or `STALE` when its recorded evidence itself no longer holds (the same stale-over-blocking precedence, with its findings still named in the reason); a salvaged **pass** write must come out `STALE` (its designed state — plan-time hashes on the drifted evidence plus the declared pending invalidations make it a recovery baseline, not a promotable pass). A salvaged **failure record** must come out `BLOCKED` or `STALE` according to that same precedence. For a pass `validate@` candidate cache the evidence gate runs too: the candidate evidence record must be listed. Only after every check succeeds does the tool publish the candidate atomically to the canonical cache path. Any rejection returns non-zero without changing the prior canonical cache; when no prior cache exists, none is created.
- **Audit field:** the written cache records `gate_run: <run_id>` (see §Format → Gate run binding). It links the cache to the bracketed run for audit and nothing else — `fresh` and `promote` never read it, and it proves nothing about who executed the run: the run id correlates state, it is not executor identity.
- **Run lifecycle:** a successful finalize concludes the run — it writes the cache and removes the run's state, so the terminal command is also the run's last reader. A targeted P0/P1 removes a matching open run before it mutates the cache. Gate run ids use the tooling-generated `YYYYMMDD-HHMMSS-<6 lowercase hex>` form. Loading requires the requested id, the state file's embedded `run_id`, and the containing run directory name to agree exactly. Every run and session-state path must remain inside `meta/gate_runs/` after normalization. Invalid or mismatched identity fails closed before any state write or cleanup. A snapshot-divergence rejection deletes only the validated directory of that exact run; a coverage or validation rejection leaves it open for a report-rejected session to be corrected and re-submitted, while an input-rejected session requires replanning the run. A concluded run cannot be finalized again. Local run state is swept once it can no longer describe an existing target or resume: `gate-plan` removes run directories whose target spec is gone from the run's own layer, open runs whose state the strict loader rejects as unresumable (a retired protocol or an invalid shape — such a run is never listed and never replaced by a replan, so the sweep is its only reclaim path), open runs whose planned coverage can no longer resolve its bound evidence (a judgment or shared task record that is missing, unreadable, or no longer valid — the stale state the unscoped listing exposes and no submission can repair; reclaiming such a run is the on-demand equivalent of the replan it already requires), and shared task files that no surviving run references; the same sweep also clears the consumed scratch input manifests under `meta/plan_inputs/` (a manifest has no value once its plan read it; see `framework/verification_scope.md` §Input roles) and removes undeclared entries under `meta/` as strays (`meta/` is the framework-owned disposable tree: an entry outside the declared layout — the declared local-state directories, the lock files, and hidden carries — belongs to no governed local-state tree). The same sweep reclaims the durable per-target records of a retired target — the validation cache directory (validate/verify caches and promise state), the pending judgments under `meta/pending_judgments/`, and the publication baseline of a unit or rule whose spec file no longer exists in either layer — and drops the deferred findings that target owned from `docs/specs/meta/validation/deferred_findings.json`; shared judgment records are never touched by that reclamation. A terminal run that survives (a crash between conclusion and removal, or state written before terminal removal) is removed by the same sweep, and undecodable state, open runs, and repairably damaged session state (a missing session state means the session is still pending) are never deleted. `promote` sweeps after its transaction, and `specflowctl clean` runs the same sweep on demand (`--dry-run` previews) and additionally removes closed operation states under `meta/operations/` — a lifecycle that normally ends in the close command itself, so a surviving closed state is a leftover. The durable record is the committed cache and the judgment store — the sweep never touches shared judgment records, review run-state, or lock files, but it reclaims the per-target records of a target that no longer exists, and a removed task file is recreated on demand by the next plan.

Each row of the Write Rules table below is assembled with `gate-finalize` from the accepted session results, the final synthesis result, and the run snapshot. The coordinator supplies no judgment fields.

### Write matrix (event → cache result)

| Event | Action |
|-------|--------|
| `validate@{unit}` full PASS (candidate round) | Write `validate_result.md` with `mode: full`, `target: candidate`, and a whole-file `hash` + chunk sequence per input-surface file, with a marker per executed check (assembled at `gate-finalize`; see §Write Rules → Tooled writes) |
| `validate@{unit}` / `validate@{rule}` full PASS (stable-only target) | Write `validate_result.md` with `mode: full`, `target: stable` — the stable confirmation cache (content vs dependencies/rules), consumed by `fresh@stable` only (see `framework/verification_scope.md` §Stable-only Targets) |
| `validate` full FAIL / needs_decision (candidate target) | Write a failure record (`result: fail` + `blocking: true`, `mode: full`, `basis: full`, and the per-check `status` map — `pass`/`fail` for every executed check; full runs re-execute local checks and may carry unchanged relationship judgments) — the failure-recovery baseline. Promote must not proceed. After the findings are resolved, a unit's `revalidate@{unit}` derives a repair: failed objects (all objects of an unattributed failed check), each baseline P0/P1 finding's bound objects (all objects of its check when unattributed), and persisted invalidations re-run, the record's local P0/P1 findings are injected into the re-run sessions for disposition, and unchanged pass checks carry (`framework/verification_scope.md` §Delta Runs → Failure recovery). A rule target re-runs the full `validate@{rule}` confirmation. See §Failure handling by gate role and `framework/verification_scope.md` §Delta Runs → Failure recovery |
| `validate` full FAIL / needs_decision (stable-only target) | Write a failure record (`result: fail` + `blocking: true`, `mode: full`, `basis: full`, and the per-check `status` map — `pass`/`fail` for every executed check; full runs re-execute local checks and may carry unchanged relationship judgments); recommend forking the unit/rule to reconcile the stable content with the changed dependency or rule. The record keeps the confirmation state visible as BLOCKED and is the failure-recovery baseline (a unit validate derives a repair when the findings are resolved; a rule recovers with the full confirmation run) |
| `verify@{unit}` full PASS (all aligned and every declared code file passing) | Write `verify_result.md` with `result: pass`, severity counts at 0, `mode: full`, `target: candidate`, `blocking: false`, whole-file hash + chunk evidence per input-surface file, and the merged `alignment` + `quality` markers |
| `verify@{unit}` full PASS (P2/P3 non-blocking findings) | Write `verify_result.md` with `result: pass`, `blocking: false`, severity counts (`p0_count`...`p3_count`) and resolution counts (`actionable_count`, `needs_decision_count`), `mode: full`, `target: candidate`, whole-file hash + chunk evidence, and the merged `alignment` + `quality` markers. Promote may proceed |
| `verify@{unit}` full PASS (stable-only target) | Write `verify_result.md` with `target: stable` — the drift confirmation cache (VERIFIED state), consumed by `fresh@stable` only |
| `verify` full FAIL (any P0/P1 findings, candidate target) | Write a failure record (`result: fail` + `blocking: true`, `mode: full`, `basis: full`, and the per-key `status` map — `pass`/`fail` for every acceptance item and declared code file; full runs re-execute local checks and may carry unchanged relationship judgments) — the failure-recovery baseline. Agent must stop, not proceed to promote. After the findings are resolved, repair re-checks the failed keys, persisted invalidated keys, newly affected keys, current keys the baseline never declared, and explicit `--rerun` overrides, then carries the remaining `pass` keys over (see §Failure handling by gate role and `framework/verification_scope.md` §Delta Runs → Failure recovery) |
| `verify` full FAIL (any P0/P1 findings, stable-only target) | Write a failure record (`result: fail` + `blocking: true`, `mode: full`, `basis: full`, and the per-key `status` map — `pass`/`fail` for every acceptance item and declared code file; full runs re-execute local checks and may carry unchanged relationship judgments); report the drift and recommend forking (do not enter divergence resolution — see `framework/unit_verify_checklist.md` §Stable-only mode) |
| `revalidate@{unit}` delta/repair PASS | Rewrite the gate's cache with `mode: full`, `basis: delta` (a subset of objects re-ran), `basis: repair` (a failure-record repair), or `basis: full` (a full-scope plan): fresh whole-file hash + chunk evidence for the input surface, markers for the re-run keys, snapshotted markers for the carried keys, fresh `timestamp` (see `framework/verification_scope.md` §Delta Runs) |
| `reverify@{unit}` delta/repair PASS | Rewrite the gate's cache with `mode: full`, `basis: delta` (a verify delta from a pass baseline, even when every conclusion re-ran and none carried) or `basis: repair` (a failure record or salvaged pass cache): fresh whole-file hash + chunk evidence for the input surface, markers for the re-run keys, snapshotted markers for the carried keys, fresh `timestamp` (see `framework/verification_scope.md` §Delta Runs) |
| `revalidate@{unit}` / `reverify@{unit}` delta PASS (stable-only unit target) | Rewrite the gate's confirmation cache with `mode: full`, `target: stable`, `basis: delta` — same evidence rules as the candidate delta rewrite; the recovery applies only when the prior cache has `result: pass` — a MISSING stable cache needs the full confirmation run; a BLOCKED stable cache is a failure record recovered by the derived repair for a unit validate (`basis: repair`; the full-scope confirmation plan when the repair cannot be derived), by the full confirmation plan for a rule validate, and by `reverify` with a derived repair (`basis: repair`) for verify (see `framework/verification_scope.md` §Delta Runs → Layer applicability). A rule target has no delta: its stale or blocked confirmation cache recovers with the full `validate@{rule}` confirmation run |
| Delta run (or unit validate/verify repair) FAIL (P0/P1) | **Write a failure record** — rewrite the gate's cache with `result: fail`, `blocking: true`, severity counts, a findings body, `mode: full`, `basis: delta` for a delta run or `basis: repair` for a unit validate/verify repair, and the per-check `status` map (`fail` for the failed re-run checks, `pass` for the passed re-run checks, `carried` for the carried-over checks) plus the usual whole-file hash + chunk evidence. The record is the failure-recovery baseline. Promote must not proceed |
| `specflowctl fork --unit <name>` (with pass stable confirmation caches) | Inherits the confirmation caches into the candidate round: rewrites `target: stable` → `target: candidate` and every physical path under `docs/specs/units/stable/` → `docs/specs/units/candidate/` (the fork copies the stable content verbatim, so pass conclusions carry over and stay valid until the round's edits stale the affected declarations, which the delta re-runs cover). Gates without a usable baseline (missing, non-pass, failure records) are skipped and listed in the fork manifest — their full runs are required in the new round. The inherited cache stays valid until its evidence goes stale (see §Cache lifecycle). The rewrite **consumes** the stable confirmation state: the cache file holds one layer at a time, so after the fork `fresh@stable` reports the unit's gates as STALE (the stable confirmation is not separately retained; the unit is mid-round and the stable layer is replaced at promote — the STALE signal is the expected round-in-progress state) |
| Focused unit review | Persist accepted judgments. Only complete synthesis and finalization can replace the gate result. |
| Blocking checkpoint or targeted rule failure | Use `gate-invalidate` to persist contradicted keys and remove the open run. |

Every verify finalize additionally synchronizes the deferred-findings ledger (consume the pending deferrals the run disposed, supersede the unit's own older deferrals for re-reviewed files, record the run's new deferrals) — see §Format → Deferred-findings ledger. The severity counts and the blocking decision cover gate-driving findings only; a deferred finding is recorded in `GATE_JUDGMENTS.deferred_findings` and routed.


### Cache lifecycle

| Event | Action |
|-------|--------|
| `specflowctl promote` succeeds (unit) | Rewrite `validate_result.md` and `verify_result.md` into stable confirmation caches — `target: candidate` → `target: stable`, and every physical path under `docs/specs/units/candidate/` → the `stable/` equivalent. The rewritten caches become the stable-layer delta-recovery baseline (`fresh@stable` reports them FRESH/STALE; `re*` can restore a stale one; `fork` inherits them into the next round) |
| `specflowctl promote --rule <id>` succeeds | Project the rule validate cache into stable confirmation: move the published candidate's evidence to its stable path. The recorded rule-file evidence is preserved; evidence that no longer matches the published content goes stale through the normal dependency check; consumed by `fresh@stable` as the stable rule's consistency state. A stale rule confirmation cache is restored by the full `validate@{rule}` confirmation run — rules have no partial run |
| `specflowctl promote` with a merged verify cache | When the verify cache is missing, stale, does not cover both lenses, or `blocking: true`, promote is rejected with guidance. |
| Any recorded content changes | Cache becomes stale — detected at promote time (candidate caches) or at fresh time (stable confirmation caches). Validate localizes the change with its change report; verify re-checks each conclusion's own record pins. Recovery: a unit pass baseline uses a delta run (`revalidate@{unit}` / `reverify@{unit}`) or the full command; a rule always recovers with the full `validate@{rule}` confirmation run (no partial run); a unit validate failure record uses its derived repair, a verify failure record uses its repair run, or the full command. Delta recovery requires a usable pass baseline — for a unit's stable confirmation cache, the cache must exist with `result: pass`; a MISSING stable cache needs the full confirmation run, and a BLOCKED stable cache (failure record) is recovered by the derived repair for a unit validate (`basis: repair`; the full-scope confirmation plan when the repair cannot be derived), by the full `validate@{rule}` confirmation run for a rule, or by verify repair (see `framework/verification_scope.md` §Delta Runs → Layer applicability) |
| Focused review | See §Targeted-run rule. A checkpoint never grants promotion. |

Rule publication preserves the candidate round's recorded content: the published target keeps the candidate's original hashes and check markers, without recomputing evidence for unread content. A prior-stable dependency that no longer matches the published content goes stale through the normal dependency check and requires a user-triggered re-check. Unrelated paths, complete judgment statuses, and the historical report body remain unchanged.

### Targeted-run rule

Use `framework/verification_scope.md` §Targeted Runs. A unit focus forces selected keys within the ordinary coverage plan. At a checkpoint, `gate-submit` has saved provisional results. A later plan may import an accepted focused repair against the same blocking baseline if all dependency checks still hold. Explicit invalidation retires the contradicted pending keys. Only `gate-finalize` writes a complete result. A targeted rule review offers direct feedback only.

Delta runs (`re*`) are not targeted runs: they write a cache with `basis: delta` (validate delta that re-ran a subset of objects or verify delta from a pass baseline), `basis: full` (a validate plan that covered the full scope), or `basis: repair` (unit validate or verify, from a failure record; verify also from a salvaged pass cache). A delta run's judgment set is complete: stale/failed judgments re-executed, imported pending judgments bound by their pins (counted as executed; an imported public code binding records `source: imported` and the run-state session records `imported_from`), carried-over judgments backed by unchanged recorded content. This is what makes the cache valid for the promote gate.

## Rule Publication Before Promote

Rule publication is a separate prerequisite for unit promotion. A bound rule must exist in stable. Compare its current and stable clause IDs and applicability conditions. Any difference blocks publication. A changed constraint blocks unless both unit gates recorded NA for the same condition. Explanatory edits and unrelated bound drafts do not block.

Pending new or changed global drafts are advisory; unit checks continue to use stable global content. Every unit uses publication prerequisites; stable confirmation reports gain no promote gate. Input read errors stop with the failing path. The CLI and internal promote operation use the same publication check as `fresh`; rejection performs no writes. This check adds no cache fields or persistent state and does not stop validate/verify from reading bound candidate content.

A rule publication blocker does not stale or invalidate a passing cache. After publishing a bound rule whose clauses are equivalent to the candidate the gates judged (including explanatory-only changes or both-gates `NA` constraint changes), its logical dependency may remain fresh and can satisfy the existing gate without a re-run. Check the actual gate state instead of requiring revalidation merely because publication occurred.

## Staleness Detection

`specflowctl promote --unit <name>` first checks rule publication, then reads the validate and merged verify caches and checks evidence coverage:

1. **Mode check** — `mode` must be `full`. Fail closed: a missing or invalid mode value cannot prove a complete-coverage run. Only complete coverage is publishable, so any cache with a non-`full` mode is invalid. The `basis` field is audit metadata and never gates — full, delta, and repair caches pass the same mode and content checks. A delta cache carries no review record: the tooling derives its scope mechanically, and the recorded content evidence is its own audit trail.
2. **Content check** — validate freshness is whole-file for the unit's own spec and evidence record, and requires the current own evidence record and every stable global rule to be listed in the cache's file list (an input the baseline never recorded is STALE, not silently carried); a provider unit's main spec is governed by `promise_pins` instead (the same promise-contract identity used by the run snapshot, session submission pins, and pending import), and the provider's published stable comparison copy is excluded on the same footing, so a changed provider narrative or acceptance item does not stale the cache. Verify freshness is **conclusion-bound**: every conclusion's judgment-record pins (whole files, structural regions, provider promise fingerprints, and the review protocol) must still hold, and the evidence it currently requires must stay inside the evidence the record read; a change to a file the run merely read does not stale the cache (see §Conclusion-bound verify freshness). Either gate recovers with its delta re-run (or a full run). Invalidated keys re-enter the derived scope.
3. **Verify result check** — `verify_result.md` with `result: pass` passes (P2/P3 pending items are carried by the severity counts). A failure record (`result: fail`) is rejected as `BLOCKED` (see below). Any other result value is rejected.
4. **Merged verify lens check (required)** — `verify_result.md` must record a check for every expected coverage key of **both** lenses. The alignment expected keys are the unit's current acceptance item ids plus the always-present `unit:<unit>` unit-level scan; the quality expected keys are its declared code files, their unit design keys, and the unit architecture key. A cache that covers only one lens is rejected with guidance to re-run `verify@{unit}`.
5. **Evidence cache check** — reads the validate cache and verifies the candidate evidence record, when present, is listed in the validate cache's file list. If the record is on disk but missing from the cache's file list, it was not validated and promote is rejected with guidance to run `validate@{unit}`.
6. **Main file check** — the validate and verify cache file lists must include the main candidate spec file (`docs/specs/units/candidate/unit_{name}.md`), and the rule validate cache must include the candidate rule file (`docs/specs/rules/candidate/{rule_id}.md`). A cache whose file list omits the main file cannot prove that file was read during the run, so promote is rejected with guidance to re-run the corresponding check.

`specflowctl promote --rule <id>` enforces cache freshness — reads the validate cache, rejects if missing or stale. Rule targets have no verify cache.

### Merged verify cache promote check (required gate)

The merged verify cache at `docs/specs/meta/validation/unit/{name}/verify_result.md` is a hard prerequisite for promote. All conditions must pass:

1. **Existence check** — if the file does not exist, promote is rejected: "Verify not completed. Run `verify@{unit}` first."
2. **Mode check** — `mode` must be `full`. If not, promote is rejected: "verify cache mode is %q, expected 'full' — run `verify@{unit}` before promoting."
3. **Content check** — every conclusion's recorded evidence pins (whole files, structural regions, review protocol, referenced records, and the synthesis's supplied-evidence pins) must still hold and the evidence the key currently requires must stay inside the evidence the record read; a changed or missing file a conclusion depends on makes the cache stale and promote is rejected: "Verify cache is stale. Run `verify@{unit}` again." A file the run merely read does not stale the cache (§Conclusion-bound verify freshness). A verify delta cache carries no review record.
4. **Lens coverage check** — the cache must record a check for every expected key of both lenses (the acceptance item ids plus the always-present `unit:<unit>` unit-level scan, tagged `alignment`, and the declared code files, their unit design keys, and the unit architecture key, tagged `quality`). A cache covering only one lens is rejected: "verify cache does not cover both lenses — missing key(s): ... Run `verify@{unit}` again."
5. **Blocking check** — a failure record that declares `blocking: true` is rejected as `BLOCKED`: "Verify found {p0_count} P0 and {p1_count} P1 finding(s). Resolve before promoting." (A pass cache that declares `blocking: true` is a conflicting declaration; see check 8.)
6. **Blocking declaration check** — a failure record must declare `blocking: true`; a pass cache may omit the field (absent = not blocking). A failure record without it fails closed (the gate cannot determine blocking status): promote is rejected: "verify cache missing required field `blocking` — cannot determine blocking status".
7. **Result value check** — `result` must be `pass` or `fail`. Any other value is rejected.
8. **Consistency check** — `result: fail` must declare `blocking: true`; `result: pass` must not declare `blocking: true` (it may declare `blocking: false` or omit the field). A conflicting declaration is rejected: the cache was written incorrectly and its blocking status cannot be trusted.

### Validate failure-record promote check

The validate gate shares the same failure-record handling: a failure record (`result: fail` + `blocking: true`) is rejected as `BLOCKED` — the reason follows the merged verify gate's shape with the gate's command name ("Validate found {p0_count} P0 and {p1_count} P1 finding(s). Resolve before promoting.") — and a `result: fail` cache without the blocking declarations (missing `blocking` or a conflicting result/blocking pair) fails closed. A pass cache is never treated as `BLOCKED`; it is rejected only by the dependency-check gate or by a conflicting `blocking: true` declaration. The checks run in the same order as the merged verify gate — stale records are STALE, never BLOCKED — so a fresh report and a promote run never disagree.

## Freshness Check (read-only)

`specflowctl fresh` (agent triggers `fresh@{target}` / `fresh@candidate` / `fresh@stable` / `fresh@all`) reports freshness without executing any check:

- **`specflowctl fresh`** (alias of `--scope candidate`) — summary for every unit and rule with a candidate file. Unit rows follow the structural dependency order reported by `specflowctl deps --scope <layer>` (dependencies first; units on a unit dependency cycle stay in their group, name order). One row per target with per-gate status, the per-unit `done:` state, and the overall `READY FOR PROMOTE: N of M` count. Normal candidate units also show `rules: OK | BLOCKED`. Blocking rule ID/reason entries and global draft advisories are each listed once for the candidate section, not repeated under every affected unit: a bound rule blocks every unit that binds it, so the summary states the rule fact once while each affected unit keeps its own `rules: BLOCKED` verdict, and a rule that blocks any unit is reported as a blocker only, never also as an advisory (detail mode, `fresh --unit`, keeps the per-unit prerequisite view). Unit readiness includes the publication check and the promise readiness (state record + `CLOSED` contract closure + every pinned provider promise published in stable); advisories do not lower readiness.
- **`specflowctl fresh --scope stable`** — summary for every stable unit and rule. One row per target with its two confirmation states — `validate` (dependencies/rules) and `verify` (code alignment + quality) — plus the drift state (see Stable Drift Baseline below). Stable targets have no promote gate and are never counted in `READY FOR PROMOTE`.
- **`specflowctl fresh --scope all`** — candidate summary and stable summary in one report. `READY FOR PROMOTE` covers the candidate section only.
- **`specflowctl fresh --unit <name>`** / **`--rule <id>`** — detail for one target. A normal candidate unit detail includes `RULE PREREQUISITES: OK | BLOCKED`, blocking IDs/reasons, and pending global advisories independently of the cache statuses. A target that exists only in stable (no candidate file) reports the stable confirmation + drift detail instead of candidate gate statuses or publication prerequisites.

Unit summaries include a `done:` column, and the detail view reports promise
closure and `done`. A unit is `DONE` only when its promise state record is
present, its promise contract closure is `CLOSED`, and its applicable validate
+ verify caches are fresh; `fresh --scope stable` is the global stable-unit
done view. This is the single read-only completion report and the promise
diagnostic. See `framework/core/promise_model.md`.

Fresh reports gate status and publication prerequisites otherwise. Deletion is
an ordinary file edit with no command to preview.

The gate vocabulary is `FRESH` / `STALE` / `INVALID` / `MISSING` / `BLOCKED` (a failure record — validate and verify with P0/P1) / `OK` (evidence). A failure record whose recorded evidence also changed reports `STALE` (stale-over-blocking precedence), with its findings named in the reason; provider subject files covered by its `promise_pins` are not part of that whole-file comparison, so a changed provider contract is consumed by the repair plan rather than reclassifying the record. A salvaged pass cache is `STALE` until its recovery plan (unit validate: delta, rule: full scope, verify: repair). `STALE` also covers a cache that lacks required recorded evidence (the chunk block, a validate cache's judging standard, or a merged verify cache's per-check entries): a unit validate plan covers the full scope, while a verify plan cannot use such a baseline and only the full command replaces it; a rule's stale cache is restored by the full confirmation run. `INVALID` means a unit cache lacks the promise-pin format marker — its `pin_format` is missing or different, or a passing validate cache has no `promise_pins` block: a partial run cannot carry its judgments. A validate plan covers the full scope instead; a verify plan refuses it and directs the full command. Cache classification reuses the same checks as `specflowctl promote` (Staleness Detection above); rule publication uses its separate shared check. A fresh report and a promote run therefore agree on cache requirements and promise readiness: `READY FOR PROMOTE` also requires the promise state record, a `CLOSED` contract closure, and every pinned provider promise published in the stable layer at the same fingerprint, so a missing or stale promise state or an unpublished provider contract is visible before promote rejects it. Promote applies the same publication check. The detail view of a fresh cache shows its `basis` (`full`, `delta`, or `repair`) alongside mode; no review record exists.

Stable confirmation states use the same vocabulary: `FRESH` means the stable-layer cache exists and its recorded content is unchanged; `STALE` means a recorded file changed (a rule or dependency contract for validate, code for verify), or validate is missing a current required input from its file list (a new stable global rule), or the cache lacks required recorded evidence (the chunk block, a validate cache's judging standard, or a merged verify cache's per-check entries); `INVALID` means a unit cache lacks the promise-pin format marker or, for a passing validate cache, its `promise_pins` block, so a validate plan covers the full confirmation scope instead, while a verify plan refuses the baseline and directs the full confirmation command; `MISSING` means the stable confirmation was never run; `BLOCKED` means a failure record exists (a stable-only full-run FAIL or a stable delta-run FAIL — `result: fail` + `blocking: true`), recovered by the derived repair for a unit validate (`basis: repair`; the full-scope confirmation plan when the repair cannot be derived), by the full confirmation plan for a rule validate, or by `reverify` with a derived repair (`basis: repair`) for verify; a failure record whose evidence also changed reports `STALE`, with its findings named in the reason; when the stable content itself can no longer hold against the changed dependency or rule, the record stays and forking reconciles it (see `framework/verification_scope.md` §Stable-only Targets). The states are informational — they grant nothing and gate nothing.

`fresh` is strictly read-only: it never writes or deletes caches or baselines and never triggers validate/verify. Its purpose is operational visibility while iterating on multiple units that share files — a shared-code change invalidates every verify record depending on that file. A passing validate cache stales when a recorded own file's content changes, a pinned provider promise fingerprint moves, or a current required input is absent from its file list (a new own evidence record or a newly published stable global rule); provider spec text covered by `promise_pins` is not a freshness input. A failure record's pins are repair attribution metadata and do not reclassify its blocking state. A verify cache stales only when a conclusion's own pinned evidence changes; a recorded file that no conclusion depends on leaves the cache fresh, and `fresh` reports it separately (§Conclusion-bound verify freshness). For a stale gate, `fresh` prints the mechanically detected change set (the same recorded change report the validate delta plan consumes; the plan may add newly supplied evidence inputs); a provider contract change appears there as a `promise <id>` entry, not as a provider file diff. Cross-unit and bound-rule dependencies recorded as logical references (`unit:{name}` / `unit:{name}:evidence` / `rule:b_rule_*`) stay fresh across a promote of the referenced target when the recorded content is unchanged. Global-rule dependencies (`rule:g_rule_*`) remain bound to stable truth, so candidate-global edits do not stale unit caches and stable-global edits follow the clause comparison.

## Promise State Records

A unit layer with the promise model records its contract state at:

```text
docs/specs/meta/validation/unit/<unit>/promise_state_<layer>.yaml
```

The record contains the unit's own promise fingerprints, the provider promise
fingerprints its verification depended on, and the `source_pins` for each own
promise: the Design Narrative block content identities the promise projected
at verify time. Own and provider pins use the layer's resolved provider scope
(`framework/core/promise_model.md` §Layer resolution): a candidate record pins
the current-layer contracts it read, a stable record pins the published stable
contracts. A source block change reopens the provider's own promise state and
requires re-verification; it does not change the contract fingerprint or reopen
consumers. A record without source pins is stale for a spec that declares
sources and is rebuilt by a full verify — there is no migration path. A
passing unit `verify` finalize writes it automatically. `promote` validates that the record is
current and that every pinned provider promise is already published at the
same fingerprint, then stages the stable record in the same publication
transaction as the spec and baseline — a missing or stale record aborts the
promotion before any accepted truth changes. `fork` copies the stable record to
the candidate layer. It is a durable
record with the same lifecycle as the stable spec: the sweep reclaims it once the
unit no longer exists in either layer (see §Run lifecycle).

`specflowctl fresh --unit <name>` reads the record. A unit is `DONE` when the record
is present, its source pins are current, its promise contract closure is
`CLOSED`, and the layer's validate and verify caches are fresh. The record does not replace the gate caches: the
caches remain the code-evidence source, now bound to provider promise
fingerprints instead of provider whole-file content.
See `framework/core/promise_model.md`.

## Stable Drift Baseline

Promote records a **baseline**: a snapshot of the promoted target's code surface. Baselines live under `docs/specs/meta/baseline/` (`unit/{name}.yaml`, `rule/{id}.yaml`), are written by `specflowctl promote`, and are kept after promote rewrites the candidate caches into stable confirmation caches. The baseline is a data snapshot, not a state machine — "drift" is never persisted, it is recomputed on every read. Baselines are durable records with the same lifecycle as the stable spec — the sweep reclaims a baseline once its target no longer exists in either layer (see §Run lifecycle) — and must be kept under version control. The promoted confirmation caches under `docs/specs/meta/validation/` are durable delta baselines too — with `docs/specs/meta/validation/` no longer ignored, a fresh clone starts with every promoted target's gate state (FRESH or STALE after drift) instead of MISSING.

- **Unit baseline:** the files declared by `implementation_surface` (directories expanded to their repository-content files — the files Git tracks plus untracked files that are not ignored) and `affects.files`. For each surface file the baseline records the whole-file hash and the ordered chunk sequence at promote time (computed by promote itself). The drift comparison is complemented by the stable confirmation caches (`target: stable`, see `framework/verification_scope.md` §Stable-only Targets): a fresh stable verify cache adds the VERIFIED state ("code was recently confirmed to still conform"), covering both the alignment and quality lenses. The confirmation states and the drift column are independent dimensions — a fresh verify cache does not hide a mechanical CHANGED surface, it explains it.
- **Rule baseline:** the stable rule file itself (a rule declares no code surface) — it detects direct edits to a stable rule that bypass the fork flow. The rule baseline records the same whole-file hash + chunk evidence. A stable rule's validate confirmation cache (`target: stable`) covers the rule's own recorded content; derived consumer units are not recorded entries, so a consumer-side edit does not stale it by itself (a consumer unit the run added with `specflowctl gate-extend` is recorded and does stale it).

`fresh`'s stable scope compares the current code surface against the baseline:

| State | Meaning |
|---|---|
| `VERIFIED` | A fresh stable verify cache exists — the code was recently confirmed to still conform. In the summary this surfaces as `verify: FRESH`; the drift column keeps reporting the mechanical surface comparison independently. |
| `OK` | No verify cache; every surface file's whole-file hash matches the baseline. |
| `CHANGED` | The surface differs from the baseline: a file's content changed, or files are missing or added (the report names them). A content change is localized to its changed line spans with the same ordered bidirectional chunk diff the gates use. A baseline entry without chunk evidence is unusable as a baseline: it is reported as `CHANGED` with `no chunk evidence recorded`, and the full stability run rewrites the baseline. The spec may have drifted; confirmation requires `verify@{unit}` against stable. |
| `MISSING` | No baseline recorded (the target was promoted before baseline support). |

The report states what it mechanically knows: `CHANGED` means "code changed since promote" and names the changed line spans — it never claims the spec is violated. Semantic confirmation is a user-triggered `verify@{unit}` against the stable target (or `validate@{unit}` for the dependency/rule dimension), or the corresponding stable-only current-layer run selected by a batch `@all` trigger (`validate@all` / `verify@all` for full confirmation, `revalidate@all` / `reverify@all` for stale or blocked recovery); a `@all` trigger runs one review-only round only, and re-checking after any later fix requires a new user trigger (`framework/operations/batch_gates.md` §Round Re-check Boundary).

## Important

A cache is never refreshed mechanically or on a timer: only a new complete-coverage gate run, finalized by `gate-finalize` from its accepted session reports, changes it. Standalone or inside an `@all` round, that run is user-triggered; a `@all` trigger authorizes only its own review round and writes no truth edits, and any later fix never authorizes a re-check (`framework/operations/batch_gates.md` §Round Re-check Boundary). This is because validate and verify are semantic operations that require AI judgment — they cannot be reduced to a mechanical freshness comparison.

A cache answers "were these files checked and were they passing at that time?" A **failure record** extends that answer to the negative: "were these files checked and which judgments failed?" — the per-check `status` map is the failure-recovery baseline (which judgments are trusted, which must be re-run), consumed only by a recovery run — a user-triggered unit validate delta or repair run, rule confirmation run, or verify repair, including a run selected by a user-triggered `@all` round (`framework/operations/batch_gates.md` §Round Re-check Boundary). It never grants promote eligibility: a failure record is `BLOCKED` and promote rejects it exactly like a missing cache.

**Cache serves the promote gate only.** During iteration, an expired cache is the normal state — fixes applied after a validate/verify run make the cache stale, and the agent must NOT re-run quality-gate commands to restore freshness. Executing validate or verify (including re-runs after a fix) is user-triggered only (see HARD RULE 2 in `framework/concepts.md`); the agent guides the user to a targeted re-check (`:check-{n}` / `:{keyword}`), a delta re-run (`revalidate@{unit}` / `reverify@{unit}`; a rule has no partial run, so it recovers with the full `validate@{rule}` confirmation run), or a concrete full command and waits for the user. A `@all` round follows the same boundary: it is review-only and applies no fixes, the round then ends, and any later fix is followed by a new user-triggered re-check (which may run in a new conversation or after compacting history; `framework/operations/batch_gates.md` §Round Re-check Boundary). The only way a cache becomes fresh again is a complete-coverage run (full, delta, or repair) — user-triggered standalone or by a user-triggered `@all` round. A failure record is recovered the same way after its findings are resolved: a unit validate failure record recovers with the derived repair (`basis: repair`; the full-scope `revalidate` when the repair cannot be derived); a rule validate failure record recovers with the full `validate@{rule}` confirmation run; a verify failure record recovers with `reverify` (the derived repair records `basis: repair`) (see `framework/verification_scope.md` §Delta Runs → Failure recovery).

## Cache File Access Strategy

When you need to read a cache file, use this ordered strategy:

1. **Explicit path (preferred):** construct the full known path
   `docs/specs/meta/validation/{kind}/{name}/{file}` and read it directly.
   This is the most reliable method and works in any agent environment.

2. **Fallback search:** if the exact path is unknown, search for the file.
   Note that some search tools may not descend into directories starting
   with `_`. If the search returns no results despite knowing the file
   exists, scope the search explicitly to `docs/specs/meta/validation/`
   (rather than searching from a broader root).


## Shared verify records (schema 5)

Unit verify uses `framework/shared_judgments.md`. Its structured block contains `records`, mapping every necessary task key to `{id, digest, slot, layer, source}`. Sources are executed, imported, carried or reused; `imported` marks a public code binding adopted from a pending judgment of a replaced run (imported unit judgments are re-published at finalize as executed). `slot` is the store directory the record lives in, so reading a binding opens the record directly instead of searching for it. Public, design, architecture and acceptance records are immutable JSON files under `docs/specs/meta/validation/judgments/<protocol>/<kind>/<unit>/<subject>/<spec context>/`. Validate caches carry schema 5 as well, with the per-object catalog and `rule_clauses` decisions instead of `records`.

Code dependencies use an exact whole-file fingerprint on the conclusion's own object — the reviewed file; rule compliance is owned by the consuming unit's clause/`decl:rules` judgment — not the run's supplied evidence inputs, which stay readable but never define a record's dependencies, so neither an unrelated evidence edit nor a newly supplied evidence input re-runs the record. Spec dependencies retain their region declarations. Fresh and promote check the complete record-reference chain and current required coverage. A damaged, missing, invalidated, or non-current-protocol record is a concrete gate gap; a cache that does not carry the current protocol's records is not a usable baseline — the user must run full verify.

Fork and promote rewrite only the current unit's layer bindings and unchanged own-spec paths. When a unit or rule is retired — its spec files deleted from both layers — the sweep reclaims its per-target cache, promise state and baseline records and drops the deferred findings it owned; the sweep never deletes shared judgment records. History cleanup runs inside gate-finalize: stale-protocol records unreachable from every current cache binding, current decision of the deployed standard, and open run — through the record-reference chain — are collected and reported; same-protocol history is retained. A record's standard is the first component of its slot, so collection decides staleness from where a record is filed and never from its body; a retired standard's current-decision pointer dies with its record.

A schema 5 verify binding example (the ids, digests and slots below are illustrative):

```json
{
  "schema_version": 5,
  "logical_status": {"code:contracts.js": "pass", "design:auth:contracts.js": "pass", "architecture:auth": "pass", "item:auth:auth.login": "pass"},
  "records": {
    "code:contracts.js": {"id": "<digest>", "digest": "<digest>", "slot": "<protocol>/code/_/contracts.js/_", "layer": "candidate", "source": "reused"},
    "design:auth:contracts.js": {"id": "<digest>", "digest": "<digest>", "slot": "<protocol>/design/auth/contracts.js/_", "layer": "candidate", "source": "executed"},
    "architecture:auth": {"id": "<digest>", "digest": "<digest>", "slot": "<protocol>/architecture/auth/_/_", "layer": "candidate", "source": "executed"},
    "item:auth:auth.login": {"id": "<digest>", "digest": "<digest>", "slot": "<protocol>/item/auth/<subject digest>/<spec context>", "layer": "candidate", "source": "executed"}
  },
  "findings": [],
  "relationships": [],
  "synthesis_digest": "sha256:<digest>"
}
```
