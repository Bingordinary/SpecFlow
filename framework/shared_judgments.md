# Shared Verify Records

## Audience

This protocol runs in an installed consumer project. Framework development in the source repository does not require consumer unit declarations.

## File associations

`implementation_surface` and `affects.files` name the unit-owned code files in a unit's verification scope — implementation files and the unit's own test files. A file, including a file expanded from a directory, may be associated with several units. File sharing alone creates neither a dependency nor a new unit. Units describe independent responsibilities; behavior, data meaning, and shared agreements still have one authoritative source. Shared constraints are published in rules rather than restated in several specs. An unfinished candidate does not replace that unit's stable requirements.

Verify checks declared behavior against declared code. Internal implementation structure and code-quality observations are outside SpecFlow's standard; code agents and external tools own those judgments.

### Evidence-file roles and association display

`affects.evidence_files` names read-only verification evidence for the citing item: a file owned solely by another unit, or a spec document referenced by path (`framework/spec_writing_guide.md` §12). It joins the run snapshot and the item session's read refs, but it never becomes implementation participation or operation write scope. A unit-owned test file is not evidence: it belongs on the code surface (`affects.files` or a directory `implementation_surface`).

### Association display

`specflowctl surfaces` derives current and stable associations from spec declarations. The association view is not manually maintained review state.

## Required tasks

| Key | Responsibility |
| --- | --- |
| `item:<unit>:<item>` | Verify the current unit's acceptance requirement (Step 2, with Step 7 for mismatch analysis) |
| `unit:<unit>` | Scan the whole unit once: Step 1 structural contract alignment and Step 5 external-contract surplus, plus Step 7 for the scan's mismatches; one session per run |

A session's evidence surface is what the run declares and supplies: the unit spec and evidence record, the declared code surface, cited `affects.evidence_files`, the declared dependency spec objects, plus the related files the coordinator supplied through the input manifest. There is no repository-wide name- or stem-based discovery.

### Report and record shape

Accepted verify conclusions are recorded as immutable judgment records keyed by the coverage key. A record's slot is derived from its identity fields, and its judgment core — coverage, read inputs, content dependencies, rows, consumed references, protocol, verdict, and result/findings — determines the core digest. Report text, report digest, and source-run provenance stay outside the core hash; the source run salts the immutable record identity so a later recheck creates a new record while presentation-only changes do not invalidate an existing conclusion.

A unit judgment publishes after accepted synthesis and complete snapshot checks. Reports carry no dependency declarations; the tooling records the run's whole input surface.

### Task batching and record inputs

Batches are computed, not chosen: the tooling partitions the uncovered coverage set into the run's reviewer units — one per report kind. The units are joined, not obeyed: the coordinator joins units of one kind into a session before missioning them, and splits a session's key set only when a session declares it exceeds its capacity. Joining never widens the read surface.

The coordinator finds related evidence (callers, callees, dependencies, tests) by repository search and supplies it explicitly. If a reviewer finds a missing evidence path, it returns the `Verification could not complete — missing read ref` line to the coordinator without writing or submitting a report; the coordinator adds the path to the open run with `specflowctl gate-extend` — accepted sessions keep their verdicts because the supplement broadens available read refs, not the required surface.

## Immutable storage and task allocation

Accepted records live under `docs/specs/meta/validation/judgments/<protocol>/<kind>/<unit>/<subject>/<spec context>/<id>.json`. Accepted records cannot be replaced; rechecking creates a new record. Each unit, acceptance item and spec-context combination has an atomic current-record reference, `current`, advanced under the repository mutation lock. A missing, damaged, invalidated or stale current decision requires rechecking rather than selecting an older record. The record store is part of the local derived gate state under `docs/specs/meta/` (git-ignored by the default install); a project that shares verify conclusions across clones tracks that directory in version control explicitly (see `framework/validation_cache.md` §File Locations).

The tool separates a record's judgment core from its run metadata (report text, report digest, source run). The protocol fingerprint covers each gate's explicitly declared judging sections; every heading of a protocol document is classified as judging or non-judging by the tooling's section manifest, and only judging sections enter the fingerprint. A framework update that only touches non-judging or mechanism text therefore carries recorded conclusions instead of invalidating them.

`gate-plan` fixes necessary keys and input snapshots, recording executed, imported, or carried sources. The repository mutation lock serializes assignment, acceptance and publication.

## Judgment and conclusion rules

A nonblocking CANNOT_DETERMINE remains CANNOT_DETERMINE: a gate pass is not proof of alignment. Unit judgments publish after accepted synthesis and complete snapshot checks.

## Cache, delta and release

A unit's `verify_result.md` remains the complete gate entry, with structured judgments, necessary check keys, immutable record ids/digests and source labels, plus the full human-readable report.

A full verify plans this unit's item and unit-scan judgments; a replacement plan may also import an accepted pending judgment whose evidence pins still hold, and `--rerun` forces a key to execute fresh. Delta re-executes changed dependencies and newly required coverage; verify repair additionally re-executes failures and explicit invalidations. Region dependencies still determine execution scope: an unchanged carried acceptance decision is published into the current spec context without repeating its review.

`gate-invalidate --judgment <id> --reason <evidence>` invalidates that immutable judgment and its consumers without deleting history. Acceptance-item ids are normalized to `item:<unit>:<item>` and select the current decision for the requested spec context even when the unit cache is absent.

Fresh and promote derive required keys again from current declarations, then check coverage, evidence, record digests, dependency closure, protocol and blocking findings. Missing or indeterminate state blocks release with the specific gap. Promote never starts reviews. Validate, rule publication and evidence requirements remain in force.

Fork and promote change only this unit's cache layer bindings and verify unchanged content. Removing a unit clears its current caches while preserving records used by other units. History cleanup is automatic and conservative.
