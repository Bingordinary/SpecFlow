# Project Inception

## Purpose

Use this interaction guide when the project itself needs a unit cut: a new project, a destructive refactor, an architecture overhaul, or an existing unit framework that no longer matches the product.

`framework/guidance/project-framing/GUIDE.md` clarifies the product. This guide continues one level down: how the project is divided into independently governed units, which units depend on which, and which units come first. It stops before unit-level design; `framework/guidance/solution-design/GUIDE.md` owns how one unit is built.

## Process

1. Read the existing specs and code before proposing a cut; do not edit them during discovery. For a new project, read only what the repository already contains; do not invent a project map.
2. If the goal, user, or scope is still unclear, use `framework/guidance/project-framing/GUIDE.md` first.
3. Ask one question at a time. Clarify the project boundary, external systems, capabilities, data ownership, and failure modes before proposing a cut.
4. Build the unit cut:
   - one responsibility per unit;
   - covered directories/files and the directory mapping for each unit (see `framework/spec_writing_guide.md` §2);
   - inter-unit dependencies;
   - shared constraints that should become rules.
5. Present the cut and the create/revise/retire list to the user. The user decides merge, split, rename, retirement, and batch order.
6. Write or revise the candidate unit documents through the normal specFlow writeback path. Stop when the unit framework is stable; leave unit internals to `solution-design`.

## Output Shape

1. `unit_cut` — unit name, responsibility, covered directories/files, dependencies, shared-rule candidates
2. `new_units`
3. `revised_units`
4. `retired_units`
5. `first_batch`
6. `open_questions`
7. `candidate_writeback_items`

## Destructive Refactor

For a destructive refactor or an architecture overhaul, the output must include the new unit cut plus the units to create, revise, and retire. Actual deletion and migration run through the normal specFlow flow after the user accepts the cut; this guide does not execute them.

## Relationship to Other Guides

- `framework/guidance/project-framing/GUIDE.md`: product-level — what to build, for whom, why.
- `framework/guidance/project-inception/GUIDE.md`: project-level — how to cut units, who depends on whom, what comes first.
- `framework/guidance/solution-design/GUIDE.md`: unit-level — how one unit is built.

## Boundaries

1. Do not write code.
2. Do not add tools, a project map, a gate, or a new formal object.
3. Do not design unit internals; one unit's approach belongs to `solution-design`.
4. Do not create candidate unit documents before the user confirms the cut and the first batch.
5. Do not perform deletion or migration as part of this guide.
6. Do not ask the user to choose unit or rule before the responsibility boundary is clear.
7. Adoption of an existing implemented project follows `framework/operations/adopt.md`; this guide is for cutting or re-cutting the project's unit framework, not for initial adoption.
8. Do not use this guide for a single unit's feature, a small change, or routine unit refinement; those use the normal unit path.
