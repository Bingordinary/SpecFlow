# Spec Adoption (Existing Code Baseline)

## Purpose

Spec adoption brings an existing, already-implemented project under specFlow governance. Instead of designing from scratch, the agent reads the existing implementation and writes candidate specs directly from it. Adoption produces the same artifacts as normal development — candidate specs in the deployed promise shape with acceptance items — and follows the normal unit path: validate → verify → promote. The only difference is the starting point: code, not design.

## Trigger

The adoption flow is triggered in two situations:

1. **Install-time (see `INSTALL.md`):** after installing specFlow into a project that contains existing source code, the agent scans the project, reports whether it is a greenfield or an existing project, and asks the user whether to build specs from the existing code. On confirmation, run this flow.
2. **Session-time (routed by `framework/concepts.md`):** when the user expresses adoption intent during any later session — e.g. "把这几个模块登记一下", "继续建档", "把现有实现记录一下" — run this flow for the requested scope.

Adoption progress is tracked in-session by the agent; there is no adoption state directory. The user drives the pacing: batches are validated, verified, and promoted at the user's own rhythm, possibly across many sessions. The flow can be resumed at any time by telling the agent to continue adoption.

## Flow

### Step 1 — Scan the project

Identify module boundaries and dependency relationships from the code structure (packages, services, entry points). Produce a proposed unit cut with candidate unit names, the files each unit covers, and inter-unit dependencies.

### Step 2 — Structure review and alignment decision

Review the project structure and align the unit cut with it before writing the cut list:

1. List the project's directory/package structure and map each responsibility to the directories that carry it.
2. Judge whether the structure is organized by responsibility and whether it is suitable to be organized by responsibility. Do not force responsibility-based cuts onto a structure that is technical layering (e.g. controller/service) or heavily cross-cutting.
3. When a responsibility spans multiple directories, present the user with options:
   - **Code reorganization** — split packages or move files so the structure matches the responsibility.
   - **Rule extraction** — for constraint-type content (protocols, component contracts), extract it as a shared rule instead of repeating it in every unit (see `framework/spec_writing_guide.md` §Rule Extraction).
   - **Accept a cross-directory unit** — keep the unit spanning directories and record the mapping explicitly in the cut list.
4. The plan is a recommendation only: consult the user and execute their decision. The framework does not force any specific organization.

### Step 3 — Unit cut list with suspicious-point and directory-mapping columns

Present the cut list to the user. Each row: unit name, covered files, directory mapping, dependencies. The **directory mapping** column records which directory (or directories) each unit governs, making the unit↔structure mapping explicit and visible. The list carries an additional column — **suspicious points** — where the agent marks (without judging) code locations that look suspect: TODO markers, panic/fallback swallowing, dead code, contradictory logic. Marking is non-judgmental: it only surfaces spots the user may want to look at; it does not classify them as defects. The user may ignore the column entirely.

### Step 4 — User confirmation and adjustment

The user confirms the cut, adjusts it (merge, split, or rename units), or defers units to a later batch. Units may be adopted in any order; the user decides the batch size and pacing.

### Step 5 — Batch candidate generation

For each unit in the confirmed batch, the agent reads the code and writes the candidate main spec (`docs/specs/units/candidate/unit_{unit}.md`) in the deployed three-section promise shape (`## Design Narrative` → `## Promises` → `## Acceptance Items`; see `framework/core/promise_model.md`):

1. **`## Design Narrative`:** write the adopted unit's responsibility and the design decision to retain the observed behavior as design blocks. State honestly when behavior is retained as-is from the existing implementation; do not invent rationale the code does not support. Every promise and contract-verifying acceptance item declares `source:` naming the Design Narrative block it projects.
2. **`## Promises`:** one promise per externally-observable contract the code as written offers, built from the five contract blocks — `operations` for a callable surface (an interface method set or an exported function), `data` for an exchanged format, `occurrences` for a provider-initiated event, `state_machine` for a lifecycle, and `invariants` for a standing property. Record what the code establishes; do not invent contract truth the code does not support. A promise that relies on another unit's contract declares the observed provider promise on `depends_on`.
3. **`## Acceptance Items`:** one acceptance item per behavior domain, named from the behavior the code implements. Each contract-verifying item names the promise it proves with `promise:` and declares its `source:` block; a cleanup, migration, or one-off inspection item declares `non_promise: true` and `non_promise_reason`.

**Coverage standard for adoption:** main flow + boundary behaviors. Cover entry/exit points, the normal path, key error paths, and boundary conditions. Keep the spec to governed behavior; internal implementation detail stays in the code and is not copied into the spec. Detail is added by later iterations as the unit evolves.

### Step 6 — Guided per-batch promotion

The agent guides the user through the normal pipeline for each batch, at the user's pace: `validate@{unit}` → `verify@{unit}` → `promote@{unit}`. The standard validate and verify standards apply unchanged. After a batch is promoted, the next batch may start.

## Rules

1. Record only directly readable behavior in the candidate main spec — not background, motivation, or patch notes.
2. One candidate main spec per unit in the standard three-section promise shape; there is no separate observed-behavior document.
3. Adoption does not create a new spec lifecycle — adopted units follow validate → verify → promote.
4. The agent tracks adoption progress in-session; no adoption state directory is created.


Shared implementation files may be associated with multiple units. Verify reuses immutable judgment records when their recorded dependencies still hold; related stable acceptance requirements must remain aligned before promote. See `framework/shared_judgments.md` for records, delta invalidation and protocol binding.
