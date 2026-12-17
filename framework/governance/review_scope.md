# Governance Review Scope

Mechanism governance review has two modes: `scoped_review` and `deep_audit`.
`spec_flow_design_review` has one mode: default full-scope design-baseline review owned by `framework/spec_flow_design_review.md`.

`scoped_review` is the default for ordinary framework changes, explicit file or directory review, recently changed governance material, and plain `spec_flow_review`.
It is not a `spec_flow_design_review` mode.

`deep_audit` is explicit for mechanism review. Use it only for exact `spec_flow_review:full`.

Plain `spec_flow_design_review` must not be narrowed through this file.
It delegates to `framework/spec_flow_design_review.md` and uses the design review run-state, baseline slices, score state, and pass gate defined there.

## `scoped_review`

`scoped_review` checks the smallest governance surface that can answer the user's question.

Required inputs:

1. the user request or changed files.
2. direct owner files for those inputs.
3. boundary refs needed to verify handoff, authority, or tooling agreement.
4. minimal convergence refs when the changed surface crosses another owner.

When the user does not specify a review scope (no file paths, no changed files, no specific question), default to reviewing git working directory changes (`git diff` against HEAD). If no working directory changes exist, default to the most recent commit (`git log -1`). This default prevents unnecessary escalation to `deep_audit` and aligns with the expectation that a plain `spec_flow_review` entry checks current uncommitted work.

It must not use `meta/governance_review/` run-state by default.
It must not require baseline slice table, dynamic slice table, score-state table, or full-scope run-state startup.

The scoped review output file is `meta/governance_review/scoped_review_report.md`.
It is an output report, not a run-state file: it stores no slice progress, fingerprints, or resume position, and each scoped review overwrites it with its own output.
Its `## Findings` section is the only source for the scoped findings check below.
That section ends at `## Conclusion` or at end of file; any other level-2 heading inside it is a malformed finding heading, not another output section.

Output fields:

1. `scope mode: scoped_review`
2. `input refs`
3. `owner refs`
4. `boundary refs`
5. `checks performed`
6. `findings`
7. `conclusion`

If the output does not explicitly report all seven output fields, the review is not complete.

### Bootstrap Edit Checks

When the input refs include `framework/concepts.md`, `scoped_review` must also:

1. check the Bootstrap Contract in `framework/hooks.md`: the six content categories are present (identity, state model, default editing, HARD RULES, trigger and guide routing, infrastructure), no phase execution procedures are in the bootstrap, and the payload budget is satisfied;
2. check the clause map required by `framework/hooks.md` §Editing the Bootstrap: every clause that left the bootstrap or lost a carried element has a destination, and the destination carries that clause's normative content;
3. check routing and guide closure for the affected routes: every affected trigger names an existing non-empty command package, every affected guide catalog entry names an existing non-empty guide, and every workflow procedure touched by the change is referenced by its workflow step;
4. walk each affected route from the bootstrap alone: a fresh executor must reach the correct first command without reading a second governance file;
5. for each changed bootstrap statement that claims behavior, cite the owner `file:line` that defines it; a statement with no owner is a finding.

When the input refs include `framework/hooks.md` without `framework/concepts.md`, checks 1 and 2 apply to the contract and the clause map.

Report these checks in `checks performed`. A failed check is a finding; the review cannot conclude `scoped_pass` while one is open.

Every real finding in a scoped review must be recorded in the scoped review output file's `## Findings` section as a fixed report finding block (`framework/severity_policy.md` §5.1). The block heading is `## F-<id> (P0|P1|P2|P3, blocking: yes|no) — {one short problem label}`; the block contains exactly one `- blocking:` field, one `- evidence:` field, and one `- recommended fix:` field.

Every real finding in a scoped review must be written as a short repairable story before trace details.
The story must let a new maintainer understand the execution path, expected rule behavior, actual gap, possible wrong next step, and smallest correct repair.

Do not present a raw field dump as the user-facing finding.
Lists such as `background`, `what happened`, `impact`, and `recommended fix` may be used only as private drafting aids or trace details; they do not satisfy the user-facing finding requirement by themselves.

Every real finding in a scoped review must still include:

1. `severity: P0|P1|P2|P3`
2. `blocking: yes|no`
3. `evidence`
4. `recommended fix`

The block heading carries severity and blocking; the story follows; the required `- blocking:`, `- evidence:`, and `- recommended fix:` fields follow the story.
Evidence and trace details should appear after the reader can already understand the problem.

Severity uses `framework/severity_policy.md`.
The `severity` and `blocking` fields in every scoped finding together satisfy the Section 6 baseline from `framework/severity_policy.md` (background, what happened, impact, recommended fix, why minimal fix, blocking). The story format covers background, what happened, impact, and why minimal fix (via the "smallest correct repair" requirement); the explicit fields cover severity, blocking, evidence, and recommended fix.
Severity describes harm level; `blocking` is the mechanical consequence of severity, not an independent judgment.
`P0` and `P1` findings have `blocking: yes`.
`P2` and `P3` findings have `blocking: no`.
A finding does not declare a blocking value independent of its severity.

Every scoped finding's severity must be validated per `framework/severity_policy.md` §9 before the conclusion: read at least one boundary or owner ref beyond the finding's source inputs that the severity claim depends on (the owner file governing the affected mechanism, or the consumer of the affected rule) and verify the §9.3 boundary. A grade found too low is raised; no confirmation record is written.

Every scoped finding whose `recommended fix` removes, weakens, or changes the behavior of an existing mechanism must satisfy the repair recommendation soundness rule in `framework/governance/review.md` before the conclusion: the premise that makes the change safe is verified per its class, and the verification result is part of `evidence`.

Before the conclusion, write the scoped review output to `meta/governance_review/scoped_review_report.md` and run:

```text
specflowctl review findings-check --file meta/governance_review/scoped_review_report.md
```

The check must accept; a rejected check means the review is not complete and the report must be corrected before the conclusion. The conclusions use the check's `blocking_findings` and `any_blocking` output: `scoped_blocked` requires `any_blocking: yes`; `scoped_pass` requires `any_blocking: no`; `needs_deep_audit` follows the escalation rules. The tool does not choose the conclusion.

The conclusion may be:

```text
scoped_pass | scoped_blocked | needs_deep_audit
```

`scoped_pass` means only that the reviewed scope is coherent under the named inputs.
It must not claim full governance-baseline pass or full design-baseline pass.
`scoped_blocked` means at least one in-scope finding has `blocking: yes`.

## `deep_audit`

`deep_audit` preserves the full-scope review machinery.

Use `deep_audit` only when the user explicitly requests exact `spec_flow_review:full` for mechanism correctness.

For mechanism correctness, deep audit is owned by `framework/spec_flow_review.md`.
For design quality, plain `spec_flow_design_review` is already full-scope and is owned by `framework/spec_flow_design_review.md`.

Deep audit may use `meta/governance_review/` run-state and existing `specflowctl review run-*` and `review findings-check` tooling.
`spec_flow_design_review` uses that run-state tooling by default.

Deep-audit tooling for exact `spec_flow_review:full` uses the `source_repo` layout:

- framework root: `framework/`
- template root: `templates/`
- tooling root: `tooling/`

## Escalation

A scoped review must stop with `needs_deep_audit` when:

1. the requested conclusion is repository-wide or baseline-wide.
2. the affected owner set cannot be bounded from the user request and changed files.
3. the review discovers a cross-owner risk that cannot be answered by minimal convergence refs.
4. the user asks for resumability, slice state, score state, or run-state tooling.

Do not silently widen a scoped review into deep audit.
Do not silently narrow `spec_flow_design_review` into scoped review.
