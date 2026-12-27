# Spec Flow Review

## 1. Purpose

`spec_flow_review` reviews the governance mechanism itself.
This file owns explicit `deep_audit` review for mechanism correctness.
Ordinary or plain exact `spec_flow_review` entry routes through `framework/governance/review.md` first and stays `scoped_review`.
The only full-scope mechanism review entry is exact `spec_flow_review:full`.

It answers five questions:

1. whether the framework documents are self-consistent and complete
2. whether the four commands (next, validate, verify, promote) cover the governance needs without gaps or overlap
3. whether the tooling boundary is correct — specflowctl does deterministic work, LLM does semantic judgment
4. whether an executor can operate the framework without prior specFlow knowledge
5. whether all framework files, templates, and governance files agree with each other

Deep audit must use exact `spec_flow_review:full`. Plain exact entry must not automatically start full-scope run-state review.

This flow does not review business truth by default.
It reviews the mechanism that governs business truth.
It does not prove that the current governance design is sensible, humane, or worth using as designed.
That judgment belongs to `spec_flow_design_review`.

### Terminology Note

"Review" in this file means the meta-governance command `spec_flow_review`, which reviews the framework mechanism itself (Sections 1, 2, 6-9, and the file as a whole). This is a developer command, not part of the user workflow. See `framework/governance/review.md` for routing.

SpecFlow's product boundary is defined in Section 2.18: it owns the shared current agreement and behavioral alignment, not general design judgment or code-quality review. The user workflow commands are next, validate, verify, and promote.

## 2. Review Standard

`spec_flow_review` judges whether the in-scope governance rules are correct, closed, coherent, executable, and handoff-safe.

It does not pass a review only because the required files were read or the required slices were visited.
Each in-scope rule, file, slice, and cross-convergence path must satisfy the standards in this section.

The fixed standards are `content validity`, `logical closure`, `process closure`, `command completeness`, `governance closure and ownership`, `contract drift`, `cross-convergence`, `supporting layer closure`, `agent operability`, `tooling boundary`, `project-instance format update closure`, `self-containment`, `tool-enforcement boundary`, `review scope completeness`, `atom system integrity`, `consumer-aware path validation`, `sub-agent prompt assembly validity`, `protocol fingerprint integrity`, and `product boundary`.

### 2.1 Content Validity

Governance content must be valid rule information.
It must not use wrong statements, unsupported claims, empty explanation, or text with no execution effect to create only apparent closure.

Content is valid only when:

1. each rule claim is supported by its owner file, template contract, tooling source, or another current in-scope governance rule
2. names, terms, states, command forms, field names, paths, inputs, and outputs really exist where the document says they exist
3. producer and consumer files accept the same names, states, field shapes, inputs, outputs, and result meanings
4. examples and explanatory text do not direct an executor toward an action that conflicts with the formal rule
5. each local rule changes at least one allowed action, forbidden action, stop condition, output, dependency order, writeback target, or resume path
6. each rule can execute against the current repository structure or explicitly stops when the required repository object is absent

**Current truth only.** Governance content states current truth. It must not carry change history: changelog or revision sections, removed-behavior narration ("X was removed", "there is no longer a Y", "previously Z"), design chronology ("the older design", "practice showed"), or migration/replacement guides. Change history belongs to version control. A rejected alternative may be recorded only as a current design constraint — the reason the current rule is shaped this way, written in the present tense — never as a narrative of what an earlier design did. A statement that a capability is absent is current truth when it changes today's response (for example, a command that must redirect the user); state the current surface, not the removal event. The test is functional: remove the time markers; a sentence that still changes a current action or explains a current constraint is rationale and stays; a sentence that does not is history and is removed. Migration and legacy guidance is governed separately by the No Migration Artifacts Rule: the framework states the current expected format, never a transformation recipe.

If a statement is logically closed only because it rests on a wrong premise, wrong interface, wrong owner, wrong path, missing consumer, or impossible action, the affected slice must not be marked `passed`.

This review may judge whether governance content is wrong, unsupported, unowned, unconsumed, inconsistent with an actual interface, or not executable.
It must not judge whether the whole governance design is too heavy, humane enough, or worth maintaining as designed.
Those design-value judgments belong to `spec_flow_design_review`.

If a discovered concern is a design-value concern rather than a governance-correctness concern, report that boundary and point to `spec_flow_design_review`.
Do not use a design-value concern by itself as a `spec_flow_review` finding.

### 2.2 Logical Closure

Each in-scope governance file must be internally closed.

A file is internally closed only when a capable executor can determine from that file and its explicit links:

1. the entry condition for the rule or flow
2. the governing owner
3. what action is allowed
4. what action is forbidden
5. what must be read before action
6. where durable writeback or process-state writeback may happen
7. when execution must stop
8. what output or stop report is required
9. how execution resumes after a stop, repair, or downstream handoff

If one of those items is intentionally owned elsewhere, the file must link or name the owner clearly enough that the executor does not guess.

### 2.3 Process Closure

The commands (next, validate, verify, promote) form a coherent process. The review must verify:

1. each command has a defined purpose and does not overlap with the others
2. `next` outputs enough information for the agent to start work
3. `validate` produces a structured output (per-checklist PASS/FAIL) that the agent can act on
4. `verify` (normal-unit behavioral-alignment gate) produces structured per-acceptance-item alignment results with divergence analysis that leaves reconciliation direction to the user; its cache must cover the expected alignment checks, be full mode, and be non-blocking to satisfy a normal-unit promote
5. `promote` applies the target's path: a normal unit runs validate and verify before the archive step, then checks consumer impact after publication; a rule runs validate before the candidate→stable copy and consumer impact assessment
6. promote's archive step deterministically copies candidate files to stable directories
7. the applicable gate runs (a normal unit's validate and verify; a rule's validate) are required to run as independent sessions (subagent), not self-approval; independence is an execution policy — the runtime-neutral tooling verifies artifacts, not session boundaries (see `framework/verification_scope.md` §Guarantee Boundary)
8. if promote fails (an applicable gate finds issues, or a required cache is missing, stale, or blocking), the outcome is clearly communicated and stable truth is unchanged

If a command is missing a required output, has undefined behavior for failure cases, or requires the executor to infer its purpose, the related slice must not be marked `passed`.

### 2.4 Command Completeness

Each command must have clearly defined boundaries. The review must verify:

1. **next**: given a unit name, outputs the unit's candidate and stable spec files, evidence records, rule references, and the promise model (each promise and its `depends_on`). Does NOT output process directives or "next step" instructions.

2. **validate** (spec consistency and executability gate): given a unit or rule name, reviews whether the candidate spec is internally consistent, executable for its current scope, and conforms to the rule structure. Outputs a structured result per the current unit or rule validate checklist (`framework/unit_validate_checklist.md` / `framework/rule_validate_checklist.md`). It does not stop editing by itself, but applicable promotion requires PASS.

3. **verify** (normal-unit behavioral-alignment gate): given a unit name, checks whether the implementation matches the applicable candidate or stable spec using `framework/unit_verify_checklist.md`. Item sessions run Step 2 per acceptance item with Step 7 for their mismatches; one unit-level scan session per run (`unit:<unit>`) runs Steps 1 and 5 with Step 7 for its own mismatches. Outputs structured per-acceptance-item alignment results and, for mismatches, divergence analysis whose reconciliation direction is decided by the user. P0/P1 block normal-unit promote; P2/P3 are advisory. Rules use validate; deletion is an ordinary file edit with no gate.

4. **promote**: given a unit name or rule id, resolves target type, requires user confirmation, and applies only that target's path:
   a. Normal unit: validate and verify are independent prerequisites, not phases inside promote. The agent performs the unit body-path pre-check; the CLI repeats the complete candidate unit mechanical pre-pass and independently checks all applicable caches before candidate→stable archive; after publication the workflow checks consumer impact and completes the Freshness Review through `framework/governance/impact_sync.md`.
   b. Rule: validate is the sole prerequisite. Rule verify must not be requested. The rule workflow owns the candidate→stable copy and consumer impact assessment.
   c. Any missing, stale, or blocking applicable gate causes promote to fail without changing stable truth. Non-applicable gates must not block the target.

   The unit body-path pre-check scans the candidate spec's content — prose and structured field values — for candidate-layer paths that would break after archive. A structured field path (a candidate-layer path inside a structured field value — a declaration field, frontmatter or item) is deterministic `actionable`; a narrative reference requires user judgment and remains `needs_decision` until resolved. `framework/spec_writing_guide.md` §12 owns which field may reference a spec document by path: `affects.evidence_files` may (use the stable layer path), while every other structured field takes implementation code paths or bare names, so a spec-document path on one of them is malformed and validate rejects it. See `framework/spec_writing_guide.md` §3, §5, §7, §12 for the field roles.

Each command must have:
1. a defined input (what parameters it accepts)
2. defined output (what it returns or writes)
3. defined failure behavior (what happens on error)
4. no side effects outside its defined scope

Missing definitions or undefined behavior for any command is a finding.

### 2.5 Governance Closure And Ownership

Each in-scope owner area must close from a legal entry to one legal next action, final result, or required stop.

The review must find a real finding when an in-scope rule can cause:

1. ambiguous entry selection
2. missing truth, tooling, or process ownership
3. bypass of a required governance gate or impact-reconciliation gate
4. a side effect with no downstream owner
5. a branch that never rejoins a legal action or stop path
6. chat agreement, repository history, directory shape, or ordinary term meaning substituted for durable governance truth

### 2.6 Contract Drift

Governance contracts must not drift across rule documents, templates, run-state files, tooling contracts, and tooling source.

Contract drift exists when two in-scope surfaces define or consume the same governance object differently, including:

1. different command names or entry forms
2. different state values or result values
3. different required fields or writeback containers
4. different path ownership rules
5. different advancement or fallback meanings
6. different tooling responsibilities
7. different freshness, fingerprint, cleanup, sync, or validation rules

Any contract drift that can change execution, stop behavior, review judgment, or downstream ownership is a finding.

Delivery-specific path references in hook-injected content are not contract drift. Files such as `framework/concepts.md` are delivered to the agent session through platform hook injection at startup. Their path references use `installed_project`-format paths (e.g., `specflow/tooling/bin/`) because that is the delivery context expected by the hook system — the hook files are installed into a `specflow/`-prefixed directory tree. Reviewers must not flag delivery-context-specific paths in hook-injected content as drift. Governance files read directly from the filesystem must use `source_repo` paths.

### 2.7 Cross-Convergence

Locally correct rules must still compose into one coherent governance baseline.

The review must test cross-convergence wherever one rule area depends on another rule area.
At minimum, cross-convergence covers commands, project-instance format updates, truth writeback, rule governance, impact reconciliation, hooks, concepts.md, and tooling when those areas are in scope.

If a narrowed review crosses a boundary whose owner slice is not included, the narrowed review must stop or explicitly remain non-baseline.
It must not claim default governance-baseline `pass`.

### 2.7.1 Supporting Layer Closure

Durable supporting truth must remain layer-correct across the promote path.

For this review, supporting truth includes:

1. stable and candidate main Spec files
2. stable and candidate evidence records
3. Rule refs and Rule files consumed by current-layer Specs

Layer closure requires:

1. promote must copy all candidate main Spec files and evidence records to the stable layer
2. stable layer must not depend on candidate layer files
3. candidate layer may reference stable layer files (baseline for comparison)

If promote can leave a candidate file unpromoted while its stable counterpart is overwritten, or can create a stable file that depends on candidate-layer content that no longer exists, the review must report a finding.

### 2.8 Agent Operability

Governance files must be operable by a capable executor without prior `specFlow` knowledge.

A narrowed review must include commands, project-instance format updates, rule governance, hooks, concepts.md, and tooling contracts when the narrowed scope covers those areas.

Agent-operability review must cover execution clarity, content economy, formal rule voice, and self-containment under Section 2.11 — whether Agent-facing instruction files deliver essential phase instructions inline rather than through chain-linked reading.

A pass claim for an in-scope governance file must not ignore an applicable agent-operability failure.

### 2.8.1 Agent Bootstrap Injection Path Review

The agent receives SpecFlow governance content through platform-specific bootstrap injection at session startup, not through entry file reading. The injection chain and verification checklist are defined in `framework/hooks.md`.

The injected content is the session bootstrap (`framework/concepts.md`). Phase execution procedures are **command packages** read from disk when a trigger fires. An acceptable bootstrap therefore delivers **routing closure**: every supported trigger names its command package files, and reading the routing row plus those files carries every instruction the current step needs. The bootstrap must also stay within the payload budget declared in the Bootstrap Contract (`framework/hooks.md`) — the budget keeps the injected payload under the tightest supported platform hook-output cap, and the tooling closure test enforces it mechanically.

A review that does not trace the injection path from the hooks to the agent's runtime context cannot claim that agent operability has been verified.

The reviewer must report, for every in-scope governance surface, which injection paths were checked, whether each check passed or produced a finding, and whether any platform is missing its required hook or plugin configuration. A pass claim for agent operability must not ignore an unreviewed or unresolved injection path.

### 2.8.2 Procedural Surface Minimization

> **Scope:** This section applies to `spec_flow_review:full` (deep audit) only.

LLM executors are associative approximators, not symbolic procedure executors. They match patterns in context rather than executing encoded procedures. Every independent procedural decision delegated to an LLM is an associative approximation and carries a probability of incorrect association.

The primary consequence for governance mechanism design is **surface minimization**: a procedural decision that can be resolved by deterministic rules (command completeness lookup, fixed mapping, closed-form check) must be resolved before reaching the executor. The first question for any governance instruction is not "is this instruction clear?" — it is "should this instruction reach the executor at all?"

This principle does not reduce executor autonomy for judgment decisions (design choice, correctness assessment, engineering trade-offs) — it applies only to procedural decisions (routing, permission boundaries, completion mechanics) that can be handled deterministically.

The reviewer must audit every governance step in scope for avoidable procedural decisions. For each governance step, the reviewer must enumerate every procedural decision that reaches the executor and classify it as one of:

1. **required_judgment** — the decision requires executor understanding, evaluation, or creativity and cannot be resolved deterministically.
2. **avoidable** — the decision can be resolved by state lookup, fixed mapping, or closed-form check, and must be moved to tooling.

The following conditions always violate this standard:

1. Routing decisions that affect the current step are embedded in prose conditional statements that the executor must match against natural language input, rather than being resolved by tooling from current state.
2. Write permissions for the current step are defined in a separate reference document that the executor must read and interpret, rather than being stated as part of the step's directive.
3. Completion syntax or valid outcomes must be inferred by the executor from general knowledge or from a framework document read separately, rather than being stated as part of the step's directive.
4. The executor must read two or more linked documents in sequence to assemble the procedural content (action, boundaries, completion) for a single step.

If any governance step has an `avoidable` procedural decision, the mechanism fails this standard. A failing review must report each avoidable decision as a finding and name the smallest correct repair — either moving the decision to tooling or stating it as part of a step-level directive that reaches the executor.

### 2.9 Tooling Boundary

Governance tooling may execute only mechanical work already decided by governance rules, prior human judgment, or explicit caller parameters.
Tooling must not become a second semantic source of truth.

Default full-scope `spec_flow_review` must read and consume `<framework-root>/tooling_execution_policy.md`.
A narrowed review must read and consume that policy whenever the narrowed scope includes governance tooling, tooling contracts, run-state tooling, tooling source, or document/source agreement for tooling.

The tooling review must verify tooling necessity, allowed mechanical action surface, forbidden semantic judgment, freshness rules, and agreement between tooling source and tooling-governing documents.

### 2.10 Project-Instance Format Update Closure

Default full-scope `spec_flow_review` must review `spec_flow_update` as the owner of project-instance format updates after framework rule updates.

The update closure check verifies only whether the update flow can detect a project-instance format change, state the current expected format, and apply it to the project's spec files under the update authorization.
The framework supplies the current format documents and validators; the consumer's agent performs the spec-file update.
It does not review business truth correctness and does not require a migration flow.

The update closure check must judge:

1. entry routing for `spec_flow_update`
2. rejection of update write authority for requests that do not explicitly invoke `spec_flow_update` or use the documented out-of-band `UPDATE.md` entry
3. update read surface and target surface — the framework diff and the current format documents; no old-format mapping
4. mechanical writeback boundaries — the flow states the current expected state, applies it under the update authorization, and runs current validators; it supplies no format-specific conversion steps
5. forbidden compatibility aliases, fallback logic, and business-truth rewriting
6. current-format validation of project spec files, including path, filename, and layer placement
7. blocked-stop and output contracts for a non-current project state
8. agreement with tooling boundaries when existing tooling is used

If the update flow transforms project files without a current rule-derived target, supplies a step-by-step migration guide, chooses business meaning, or leaves an invalidated downstream state without a legal next action, it is a `spec_flow_review` finding.

### 2.11 Self-Containment

When a governance file is an Agent-facing instruction file (operation policy that an executor reads directly to decide the next governed action), the file must be self-contained for its essential instructions.

A file fails self-containment when:

1. the file contains an instruction that the Agent must follow to complete the current phase, but the instruction body is only available by reading a linked file
2. the file requires the Agent to read N sequential linked files to obtain the set of essential phase instructions for the current decision point (chain reading)
3. the file uses a link as the primary delivery mechanism for a required action, allowed write, forbidden write, close condition, or gate requirement

#### Chain Reading vs Progressive Disclosure

A governance file does not fail self-containment when it delivers complete **phase-routing logic** inline while delegating phase-specific execution procedures to linked files. Phase-routing logic means the executor can determine what action to take next from the file alone, without reading a linked file. A link to a phase procedure is progressive disclosure — not chain reading — when the executor has already determined that this phase is the current action based on the entry file's routing logic.

Chain reading exists only when the executor must follow a link to understand what the current instruction requires. If the executor can answer "what should I do now?" from the entry file, no chain reading has occurred. The sequence "read entry → determine next phase → read phase procedure" is progressive disclosure, not chain reading.

Cross-file links are acceptable only for:

1. non-essential background context or design rationale
2. optional guides that the Agent may choose to load
3. data references (file paths to specs, truth, evidence) that the Agent needs to read as input — these are not instructions about what to do

A review must find a self-containment finding when a governance file requires the Agent to follow a chain of two or more links to obtain essential phase instructions for the current decision point that should have been stated directly.

#### Guide Routing

A guide is an interaction document that tells the executor how to interact with the user or specFlow in a situation. A required interaction guide is read when a named signal occurs; an optional discussion guide is read when the user or executor chooses design exploration. Workflow procedures are not guides.

The always-on bootstrap must list every interaction guide's path, purpose, and when to read it. A workflow procedure must be referenced by the workflow step that uses it, not by a general guide catalog. A guide catalog entry must name the guide's path, purpose, and trigger; a separate link-only selector is not an acceptable substitute for the always-on catalog.

#### Avoidable Link Hops

A link hop is justified only when the linked file adds essential routing, judgment, or data. A file whose only content is a list of links is an avoidable indirect reference and a finding. Progressive disclosure for phase procedures remains allowed; a command package reached from its trigger is one hop, not chain reading.

### 2.12 Tool-Enforcement Boundary

When a governance rule describes a hard constraint — an allowed write, forbidden write, required gate, or permission requirement that the executor must not violate — the review must judge whether the rule could be enforced by deterministic tooling (`specflowctl`).

Review rules:

1. if a hard constraint can be validated by a deterministic check (pattern match, state comparison, file existence, fingerprint comparison, phase check), the governance file must not rely on Agent self-enforcement alone; the rule must be implemented in tooling or a documented finding must explain why tooling enforcement is not feasible
2. if a hard constraint requires semantic judgment that cannot be mechanically validated, the governance file may state it as an Agent-facing rule, but the review must note this limitation
3. a governance file that lists multiple hard constraints without tooling enforcement for any of them is a finding — the design is relying entirely on Agent self-discipline

This standard does not require every rule to have tooling enforcement. It requires the review to distinguish between rules that could be enforced (and should be) and rules that inherently require judgment (and must rely on Agent capability).

### 2.13 Review Scope Completeness

The review must verify that its own scope definition is complete.

The review scope must be defined in terms of actual framework files, not abstract categories.
For each file listed in scope, the review must verify:

1. the file exists and is readable
2. the file's content is internally consistent
3. the file's content does not contradict other files in scope

If the scope definition can be interpreted in multiple ways, or if it includes abstract categories without concrete file lists, the review must report an ambiguity finding.

### 2.14 Atom System Integrity

When the governance framework uses an atom system (see `framework/_atoms/README.md`) to manage content that appears identically across multiple files, the review must verify atom integrity.

An atom system manages shared governance content through atom source files, a manifest, a deterministic generation script, and target files with `==ATOM_BEGIN:id==` / `==ATOM_END:id==` markers. The atom source file is the single canonical source for shared content; target files between markers are overwritten by generation.

Atom integrity requires all of the following:

1. **Manifest validity** — every row in `framework/_atoms/manifest.txt` must name an existing atom source file and a non-empty list of existing target files. Unreachable targets and dangling references are findings.

2. **Marker presence** — every target file listed in the manifest must contain the matching `==ATOM_BEGIN:id==` and `==ATOM_END:id==` markers. A target file missing its required markers is a finding.

3. **Content agreement** — the content between markers in every target file must match the atom source content (after deterministic normalization). Any divergence is a finding under Section 2.6 (Contract Drift). Running `./framework/_atoms/verify.sh` from the repo root is the authoritative check.

4. **Generation determinism** — running `./framework/_atoms/generate.sh` must produce output identical to the current target files (modulo atom-managed content). If generation changes any atom-managed content, that content is stale and the review must report it as a finding.

5. **Marker isolation** — atom marker lines (`==ATOM_BEGIN:*==` / `==ATOM_END:*==`) must appear on their own lines with no leading or trailing whitespace. Content outside atom markers must not be overwritten or altered by the generation script.

6. **No duplicate markers** — each atom_id may appear in a target file exactly once (one begin/end pair per atom per file). Duplicate markers for the same atom_id in the same target file are a finding.

7. **Committed atom consistency** — if the repository is a git repo, the atom source file and all its target files must be committed together when atom content changes. A commit that changes the atom source without updating target files (or vice versa) that would cause `verify.sh` to fail is a finding.

The review must check atom integrity whenever the in-scope governance surface includes files that participate in the atom system. A narrowed review must perform this check to the extent that the narrowed scope includes atom-managed files.

A pass claim for any slice that covers atom-managed content must not ignore an applicable atom integrity failure.

Atom system integrity failures are always contract drift findings (Section 2.6) because they represent divergence between the canonical source and its distributed targets.

### 2.15 Consumer-Aware Path Validation

When a deployable file (hook script, platform plugin, template bootstrap script) contains hardcoded paths that are resolved at runtime by a consumer, the reviewer must validate those paths from the consumer's execution context — not from the source layout in which the file was authored.

Platform hooks and plugins are installed into a `specflow/`-prefixed directory tree under the parent project (the `installed_project` layout), but authored under the `source_repo` layout where content lives at the repository root. The reviewer must verify that every hardcoded path in a deployable file resolves correctly in its deployment context.

Consumer-aware path validation requires all of the following:

1. **Identify the deployment context** — determine where the file is installed relative to the parent project root. Files deployed by `specflowctl` hooks installation (see `tooling/internal/install/install.go` `InstallHooks`) are placed into `specflow/hooks/` or the project-level `.opencode/plugins/` directory; their consumer sees the `installed_project` layout.

2. **Identify the root-resolution strategy** — determine how the file's runtime determines its base directory: self-relative navigation (`dirname $0` / `SCRIPT_DIR`), externally-provided runtime parameter (`PluginInput.directory`), environment variable (`CLAUDE_PLUGIN_ROOT`), or implicit working-directory convention. Each strategy produces a different base directory and requires different path validation.

3. **Validate every hardcoded path** — for each hardcoded file path in the deployable file, resolve it against the consumer's base directory (not the source layout) and verify the target file exists in the deployment layout. A path that does not exist at the consumer's runtime is a finding even if it exists in the source layout.

4. **Cover every platform variant** — when multiple platform plugins or hook scripts serve the same purpose (reading `framework/concepts.md` for context injection), each platform variant must be validated independently. A finding in one variant is not resolved by a correct path in another.

5. **Path-vs-content separation** — this standard applies to hardcoded paths in executable code (hook scripts, plugin JS files). It does not apply to path references in injected content text (the body of `framework/concepts.md`), which are governed by the delivery-specific exemption in Section 2.6. It does not apply to Go tooling that uses `specflowlayout.Resolve()` for layout-aware path construction.

A pass claim for agent-operability review must not ignore unresolved consumer-path findings in deployable files. Each unresolved path that would fail at runtime is a real finding under this standard.

Consumer-aware path validation under this section applies only when the deployable files under review are explicitly included in the review scope. In default source_repo layout review (Section 3), deployable hook and plugin artifacts are outside the default scope, and this section does not apply by default. When those files are included in a narrowed or installed-project review, each variant must be validated independently.

### 2.16 Sub-Agent Prompt Assembly Validity

A sub-agent is a zero-context, one-shot worker: it has no conversation history and no framework knowledge beyond its mission and the files it is told to read. Every gate mission generated by `specflowctl gate-mission --format prompt` must answer five questions without inference: who am I, what am I doing, why now, what counts as done, and who consumes my output. Other sub-agent scenarios retain their own prompt rules. In the checkpoints below, *mission* means the prompt text delivered to the sub-agent — generated for gate sessions, assembled per the scenario's own rule otherwise.

**Scope (scenario inventory):** the current framework's sub-agent scenarios are —

1. validate (full and delta), verify alignment and final-synthesis sessions — generated missions in `framework/verification_scope.md` §Sub-agent Prompt Assembly
2. verify Step 7 mismatch-analysis semantics — protocol in `framework/unit_verify_checklist.md` Step 7 (Sub-agent protocol)
3. `spec_flow_issues` / `issue@{n|selector}` triage sub-agents — protocol in `framework/operations/issues.md` Step 3

The reviewer must verify the scenario inventory is complete with a deterministic search (e.g. grep `sub-agent` / `subagent` / `launch a read-only` across `framework/`). A sub-agent scenario that exists in the framework but is not covered by this standard is a finding — the standard and the mechanism are out of sync, handled under Section 2.6 (Contract Drift) — and the affected slice must not be marked `passed`.

**Checkpoints (executed per scenario):**

1. **Role and mission** — the mission directly answers "who am I, what am I doing"; the task boundary requires no inference.
2. **Context and motivation** — the mission answers "why now, where am I in the flow" (owning command, execution shape, output consumer). Session missions must declare that the assigned key batch is deterministic and the result is independent of execution order (sequential or parallel); validate session missions additionally declare the required execution shape — the sub-agent does not hold the writing context and the main agent does not re-litigate its verdicts. The declaration is an instruction to the executor, not a claim that independence was verified (see `framework/verification_scope.md` §Guarantee Boundary).
3. **Terminology entry** — every framework term that appears in the mission has a definition or a source reference in the mission (fine-grained: one-line definition plus source). An undefined term is a finding.
4. **Protocol location** — the generated mission points to the gate checklist and, for the final synthesis, the fixed synthesis items and severity policy; it does not replace semantic rules with a summary.
5. **Permission boundary** — the mission states the repository-content read-only permission, the single write exception (its own report at the mission's Report path and the mission's one `gate-submit` command), and the prohibitions (no repository-content modification, no other state-changing commands, no further sub-agent launch).
6. **Output contract** — the mission states its output format, its failure path, and the failure path's return channel: the reviewer returns the incomplete-completion line to the coordinator and never writes or submits it as a report. The stated output format agrees with the unified report skeleton (drift against `report_skeleton` is handled under Section 2.6).
7. **Zero-guessing** — the mission text contains no point whose correct execution requires executor inference. Any "the executor must guess" point is a finding.

**Review method:**

1. **Static rule check** — read the mission generator, report contract, and non-gate prompt rules; verify that the seven checkpoints are enforced without a gap for the main agent to improvise.
2. **Complete mission exercise (mandatory, at least one per scenario)** — generate a real mission for each gate session kind and assemble non-gate prompts under their own rules. Check every checkpoint against the produced text with text-level evidence:
   - Exercise A: a verify alignment mission from `gate-mission --keys ... --format prompt`
   - Exercise B: a verify unit-level scan mission from the same command
   - Exercise C: a verify alignment MISMATCH mission (the item's divergence analysis)
   - Exercise D: assemble both triage prompt variants per `framework/operations/issues.md` Step 3 — the `source_repo` variant (`framework/operations/issues.md` as the protocol path) and the `installed_project` variant (`specflow/framework/operations/issues.md` as the protocol path, with the installed evidence roots) — and check each against the seven checkpoints, with full issue content as input
   - Exercise E: a validate session mission (unit or rule target) and a final-synthesis mission after accepted dependencies
   - Each exercise uses a distinct fixture so a static example cannot confirm itself.
3. **Escalation (optional)** — when a checkpoint is in doubt on a produced mission or prompt, hand the product to an independent executor for a trial run (analogous to `entry_robustness_probe`); record the probe method and whether the executor could start work without guessing.

**Boundary:** the exercise proves the tool can generate a usable mission; it does not prove the main agent actually launches an independent repository-content read-only session. Common defects found in the exercises must be fixed in the generator or the non-gate prompt rules.

### 2.17 Protocol Fingerprint Integrity

A recorded conclusion — a verify judgment record or a validate cache — is reusable only while the standard it was judged under is unchanged. That standard is the **protocol fingerprint**: a digest of the explicitly declared judging sections of the protocol documents. Every heading of a protocol document is explicitly classified as judging or non-judging by the tooling manifest; only judging sections enter the fingerprint, and an unclassified heading fails closed. The two failure directions are not equally bad. Excluding too little only costs a re-run, which a user sees. Excluding too much silently reuses a conclusion that the current standard would not support, and the gate reports green while nobody is told. The review must verify that the fingerprint covers what the reviewer judges by, and nothing else.

Protocol fingerprint integrity requires all of the following:

1. **Document set** — each gate's standard is the framework documents whose judging text that gate's reviewer reads, and the sets are distinct. verify (unit) reads `framework/unit_verify_checklist.md`, `framework/shared_judgments.md`, `framework/verification_scope.md`, `framework/severity_policy.md`, and `framework/spec_writing_guide.md`; unit `validate` reads `framework/unit_validate_checklist.md`, `framework/verification_scope.md`, `framework/severity_policy.md`, `framework/spec_writing_guide.md`, and `framework/core/promise_model.md` (Check 5b and Check 5a apply its contract shapes and acceptance-item rules, so it is a judging document, not background); rule `validate` reads `framework/rule_validate_checklist.md`, `framework/verification_scope.md`, `framework/severity_policy.md`, and `framework/spec_writing_guide.md`. `framework/spec_writing_guide.md` belongs to every set because every gate that judges a spec judges it by that guide — the promise model, acceptance-item structure, and cross-unit contract rules come from it, and verify Step 2 and Step 7 apply its §4 and §14. A document appears only in the standards whose reviewer reads it, so changing one checklist invalidates only the conclusions judged by it. `framework/validation_cache.md` is deliberately outside every set: `framework/verification_scope.md` §Sub-agent Prompt Assembly states that the mission never assembles a prompt from it. When a document that carries judging text sits outside the set, the review must confirm the omission is deliberate, and must confirm it from the tooling rather than assume it. A record-producing gate whose own checklist is outside the set is such a case and must be reported, not assumed correct.

2. **Every heading is classified** — every heading of every protocol document must appear in the explicit judging-or-non-judging manifest (or its section slug must resolve unambiguously), and every declared heading must exist in its source document. A new, renamed, or unclassified heading must fail the authoritative test instead of silently entering or leaving the fingerprint. The tooling must fail loudly when a heading does not resolve.

3. **Section purity** — a non-judging section describes only how a run is planned, recorded, parsed, presented, or terminated; a judging section carries only what must be checked, what counts as a finding, ownership, scope, deferral, suppression, or severity. A section that mixes both must have its text split so each section has one nature. A judging heading must not sit inside a non-judging subtree; nested overrides are explicit entries in the manifest.

4. **No judging text inside a non-judging section** — the reviewer must read every non-judging section and confirm its content only describes run mechanics, presentation, or tool operation. **When in doubt, keep the section judging.**

5. **Authoritative mechanical check** — running `go test ./internal/judgments/ -run Protocol` from `tooling/` is the authoritative check for items 2 and 3 (every heading classified, section resolution, subtree purity, and the retained judging markers). Go matches the unanchored expression `Protocol` anywhere in the test name. Use the `TestProtocol...` prefix for every test of this standard so the family is easy to identify and the command includes it. Other deterministic scripts used during the review are not a substitute for it.

6. **Binding coverage** — each gate binds the standard where its own reuse happens: a verify conclusion binds its class's standard per judgment record, and the final synthesis — the one verify conclusion with no record — binds its class in the cache's `standards.cross` entry; a unit validate conclusion binds it per session group in the cache's `standards` block, with a separate `cross` binding when the cache carries a final synthesis conclusion; a rule validate conclusion binds it in the cache's `standard` field (`framework/validation_cache.md` §Format → Standard binding). A unit validate group's standard is the shared judging baseline plus that group's own check sections, so the fingerprint covers every judging section the group applies, not only the sections its mission happens to inline. The review must verify both directions fail closed: `fresh` and `promote` must reject a conclusion that records no standard, or one the deployed documents no longer reproduce, and a partial run must carry nothing for a group whose standard moved. The binding granularity must match the unit of reuse: a group that did not read the changed text keeps its conclusion, and a group that did read it must re-run. A gate whose conclusions record no standard is such a case and must be reported.

The review must check protocol fingerprint integrity whenever the in-scope governance surface includes the protocol documents, `tooling/internal/judgments/protocol.go`, or `tooling/internal/judgments/protocol_inline.go`. A narrowed review must perform this check to the extent that its scope includes them; when the scope includes none of them, the fingerprint is outside that review's surface, and the review must say so instead of implying the standard was checked. Item 5 is not scope-dependent: `go test` runs from the repository's test suite, so the structural half of this standard is enforced even when a review's scope omits these files. A pass claim for any slice covering any of these surfaces must not ignore an applicable fingerprint failure.

Protocol fingerprint failures are contract drift findings (Section 2.6): a document that no longer carries the declared judging sections, an unclassified heading, or a fingerprint that no longer covers the deployed judging text is a divergence between the deployed standard and the value recorded with every conclusion.

### 2.18 Product Boundary

SpecFlow owns exactly one guarantee: **the current accepted agreement is trustworthy and executable, and the code implements it.** The review must verify that this boundary is preserved across the framework, templates, tooling, and commands:

1. **Owned by SpecFlow:** the shared unit/rule/promise/acceptance-item model, candidate/stable layers, user-confirmed promotion, internal consistency, current-scope design executability, explicit rule constraints, behavioral alignment between spec and code, and mismatch root-cause/direction analysis that turns a divergence into an actionable fix or a user decision.
2. **Not owned by SpecFlow:** whether a design is optimal or over-engineered, alternative-approach comparisons, speculative future risks, prose style, promise granularity as a matter of taste, code quality, architecture, naming, duplication, test quality, dead-code/TODO cleanup, and general engineering review. These belong to the user's design discussion, the coding agent's own review capabilities, linters, and other tools.
3. **Advisory findings remain visible:** a gate still reports non-blocking findings produced by its own retained checks and carries them in its cache. Non-blocking advisories never block promote.
4. **Boundary drift is a finding:** a standard, command, prompt, checklist, tool message, or template that makes a general design-quality or code-quality judgment a SpecFlow gate obligation violates this boundary. If the behavior is wanted, it may exist as an explicitly separate, user-triggered activity outside SpecFlow's gates.

This is a governance correctness rule, not a design-value preference: mixed ownership makes SpecFlow's accepted-truth guarantee unreliable and expands its gates beyond their purpose.

---

## 3. Default Scope

This section applies only to explicit `deep_audit`.

Default scope uses the fixed `source_repo` layout.

- framework root: `framework/`
- template root: `templates/`
- tooling root: `tooling/`

The default scope includes:

1. framework governance rules
   - `<framework-root>/*.md`
   - `<framework-root>/core/*.md`
   - `<framework-root>/governance/**/*.md` (recursive, includes subdirectories such as `rules/`)
   - `<framework-root>/operations/*.md`
   - `<framework-root>/unit_validate_checks.yaml` (machine-readable validate check structure)
2. atom system files (content governance infrastructure)
   - `<framework-root>/_atoms/README.md`
   - `<framework-root>/_atoms/manifest.txt`
   - `<framework-root>/_atoms/generate.sh`
   - `<framework-root>/_atoms/verify.sh`
   - `<framework-root>/_atoms/**/*.md` (recursive, all atom source files)
3. framework concept and command rules
   - `<framework-root>/concepts.md`
   - `<framework-root>/guidance/*/GUIDE.md`
4. tooling contract and tooling source
   - `<framework-root>/tooling_execution_policy.md`
   - `<tooling-root>/README.md`
   - `<tooling-root>/cmd/**/*.go`
   - `<tooling-root>/internal/**/*.go`
    - `<tooling-root>/go.mod`
    - `<tooling-root>/manifest.tsv`
    - `<tooling-root>/go.sum` when it exists
    - `<tooling-root>/scripts/**`

Default scope excludes project-instance truth files under `docs/specs/` from business-truth review.

Files excluded from business-truth review include:

1. `docs/specs/units/**`
2. `docs/specs/rules/**`
3. `meta/governance_review/**`

Those files may be reviewed for business-truth correctness only when the user explicitly narrows `spec_flow_review` to project-instance state, or when a command or rule-governance flow consumes them under its own policy.

The active full-scope run-state file is never a slice input and is excluded from every slice fingerprint, because including that file in its own slice fingerprint would create self-referential stale state; its lifecycle is governed by the run-state procedure in Section 6.

### Scope Boundary for Deployable Artifacts

The default scope covers governance documents and tooling source. Deployable artifacts that are installed into the parent project tree during setup (such as hook scripts, hook configuration files, and platform plugin registration files) are outside the default scope. These artifacts are installed-project concerns resolved at install time; their source paths differ from their deployment paths. The governance documents that describe them (such as `framework/hooks.md`) are inside the default scope, but the artifacts themselves are not.

Default scope must explicitly cover:

1. the concept and command rule set — at minimum `concepts.md`, `commands.md`, `spec_writing_guide.md`, and `core/promise_model.md`
2. the rule-governance rule set — at minimum `rule_validate_checklist.md` and `rule_promote_workflow.md`
3. the tooling execution contract set — at minimum `tooling_execution_policy.md`, `<tooling-root>/README.md`, and in-scope tooling source files
4. the agent-operability standard — at minimum `concepts.md` (hook-injected bootstrap), the command packages it routes to (`commands.md`, `agent_suggestion_rules.md`, `operations/operation_scope.md`), rule-governance files, and review policy files
5. the project-instance format-update flow — at minimum `operations/update.md`

If any one of those five coverage sets is missing from a default-scope review, that review is not complete and must not issue `pass`.

## 4. Baseline Slice Catalog

For the default governance-baseline review, the executor must use the baseline slice catalog below.

Baseline slices are the minimum review outline.
They do not limit what the review may discover.
If the review discovers a material risk that is not fully covered by a baseline slice, the executor must add a dynamic slice under Section 5.

The baseline slice catalog organizes review execution.
It does not replace the Review Standard in Section 2.

### 4.1 Local Baseline Slices

Local slices review one owner area for internal closure, side effects, contract drift, missing ownership, and local agent operability.

1. `scope_inventory`
   - verifies default-scope collection, excluded project-instance truth, and unassigned file handling
   - includes the deterministic scope produced by `review collect-default-scope --flow spec_flow_review`
2. `review_entry_policy`
   - reviews `spec_flow_review.md`, `spec_flow_design_review.md`, `governance/review.md`, `governance/review_scope.md`, and `severity_policy.md`
   - verifies review entry meaning, output contracts, finding contracts, and stop behavior
3. `concept_and_command_policy`
   - reviews `concepts.md`, `commands.md`, `agent_suggestion_rules.md`, `recovery_patterns.md`, `operations/operation_scope.md`, `operations/update.md`, `validation_cache.md`, and `guidance/*/GUIDE.md`
   - verifies the four commands (next, validate, verify, promote) have defined input, output, and failure behavior per Section 2.4, and verifies that their cache lifecycle is defined by `validation_cache.md`
   - verifies project-instance format-update routing and guide catalog behavior: every interaction guide is listed with its purpose and trigger, workflow procedures are owned by their workflows, and no link-only selector hides the catalog
4. `truth_and_implementation_gates`
   - reviews `spec_writing_guide.md`, `core/promise_model.md`, and `concepts.md`
   - verifies truth ownership, the deployed three-section promise format, promise/acceptance-item separation, and candidate entry rules
   - verifies the promise block is the formal behavior carrier across the guide and both checklists, and that promise `depends_on` participates in dependency cycles/order, promote provider-stability checks, and the validate-time structured-reference checks
   - verifies units without `## Promises` are rejected by validate, gate-plan, and promote, and that the candidate-round entry (`fork` plus `validate promise-model`) remains operable
5. `shared_governance`
   - reviews `rule_validate_checklist.md`, `rule_promote_workflow.md`
   - verifies that rule validate/promote checks cover rule constraints and post-promote cleanup
6. `process_and_impact_state`
   - reviews `governance/impact_sync.md`
   - verifies impact handling and governance-review run-state boundaries
 7. `hook_check`
    - reviews `framework/hooks.md` for internal consistency of the hook system description
    - verifies `framework/concepts.md` complies with the Bootstrap Contract in `framework/hooks.md`: it contains the required content categories (identity, state model, default editing mode, HARD RULES, trigger and guide routing, infrastructure) and no phase execution procedures
    - verifies routing closure: every trigger in the routing table names command package files that exist and are non-empty, and the package files carry that phase's instructions
    - verifies guide catalog closure: every interaction guide path exists and is non-empty, and every workflow procedure is referenced by its workflow step
    - verifies the payload budget declared in the Bootstrap Contract matches the tooling closure test constants and that `framework/concepts.md` currently satisfies the enforced payload bound
    - when the review range includes a bootstrap edit, verifies content conservation and the Editing the Bootstrap rules: every removed block and every clause that lost a carried element is present in, or was relocated in the same change to, a command package named by the routing table or a guide named by the guide catalog, the destination is the owner the decision point reads, and the change records a clause map (no silent semantic loss)
    - verifies the injected-content summary in `framework/hooks.md` agrees with actual `framework/concepts.md` content (no contract drift per Section 2.6)
    - reference: `framework/hooks.md` for the full verification checklist
    - Deployable hook and plugin artifacts are outside the default scope per Section 3 (Scope Boundary for Deployable Artifacts). Consumer-aware path validation (Section 2.15) applies only when the review explicitly targets the installed-project layout.
 8. `tooling_execution`
   - reviews `tooling_execution_policy.md`, `<tooling-root>/README.md`, and in-scope tooling source files
   - verifies tooling necessity, allowed mechanical action surface, forbidden semantic judgment, freshness, and document/source agreement
 9. `agent_operability_local`
    - reviews `concepts.md`, `commands.md`, `agent_suggestion_rules.md`, `recovery_patterns.md`, `operations/operation_scope.md`, rule-governance files, review policy files, and Spec writing policy files in the current review scope
    - verifies that `concepts.md` (the hook-injected bootstrap) contains self-contained routing-level instructions: triggers, HARD RULES, state model, the trigger routing table, and the guide catalog
    - verifies that each command package named by the routing table is self-contained for its phase per Section 2.11 (progressive disclosure: entry routing inline, phase procedure in the package)
    - verifies that every interaction guide is reachable from the bootstrap without a link-only hop, and every workflow procedure is referenced by its workflow step
    - verifies that local slice conclusions did not rely on prior conversation, ordinary term meanings, hidden layout assumptions, or avoidable repeated reading
10. `sub_agent_prompt_assembly`
    - reviews the sub-agent mission standards: `verification_scope.md` (§Sub-agent Prompt Assembly — generated gate missions and the session report contract), the mission generator and report contract (`tooling/cmd/specflowctl/gate_mission.go`, `tooling/cmd/specflowctl/gate_report_contract.go`), `unit_validate_checklist.md` (10-check protocol), `rule_validate_checklist.md` (rule protocol), `unit_verify_checklist.md` (behavioral alignment protocol), `operations/issues.md` (Step 3, both layouts), and their referenced checklists
    - verifies per Section 2.16: all seven checkpoints via static rule check plus a complete mission exercise (a generated mission per gate session kind and an assembled triage prompt, with text-level evidence per checkpoint)
    - verifies the scenario inventory itself is complete via deterministic search; any uncovered sub-agent scenario is a finding
    - verifies mission and assembled-prompt output contracts agree with the unified report skeleton (Section 2.6 drift)

### 4.2 Cross-Convergence Baseline Slices

Cross-convergence slices review whether locally correct rules still compose into one coherent governance baseline.

1. `command_to_process_convergence`
   - verifies the four commands (next, validate, verify, promote) converge with process closure rules from Section 2.3
2. `truth_to_implementation_convergence`
   - verifies truth writeback, implementation gates, and candidate entry rules converge
3. `shared_to_impact_convergence`
   - verifies rule-governance changes correctly converge with impact reconciliation
4. `hook_to_review_convergence`
   - verifies hook configuration and bootstrap injection cannot bypass the framework baseline, narrow default scope silently, or change review meaning without owner rules
5. `tooling_to_rule_convergence`
   - verifies tooling executes only rule-decided mechanical work and does not become a second semantic source of truth
6. `supporting_layer_convergence`
   - depends on `concept_and_command_policy`, `truth_and_implementation_gates`, `process_and_impact_state`, and `tooling_execution`
   - verifies promote path correctly migrates candidate supporting files to stable layer per Section 2.7.1
 7. `agent_operability_path_walk`
    - walks representative execution paths starting from the hook-injected bootstrap (`framework/concepts.md`), through trigger routing and command packages, to triggers (`validate`, `verify`, `promote`), commands, and tooling rules
    - verifies a new executor can proceed from the injected content to the correct first command without hidden context or prior `specFlow` knowledge
    - injection-to-command alignment under Section 2.8.1 must be explicitly reported for every walked path
    - verifies the injection chain for each supported platform per `framework/hooks.md`

The final result must not issue `pass` until every required local baseline slice, every required cross-convergence baseline slice, and every dynamic slice is closed as `passed` or `skipped_not_in_scope`.

## 5. Dynamic Slices

Dynamic slices extend the baseline catalog during execution.
They are required when a discovered risk is not fully covered by an existing baseline slice.

Rules:

1. a dynamic slice may be local or cross-convergence
2. a cross-area risk must become a cross-convergence dynamic slice instead of being hidden inside one local slice
3. a dynamic slice may only increase review coverage; it must not weaken or replace a baseline slice
4. a dynamic slice must be added before final conclusion when the executor discovers:
   - a new dependency boundary
   - a new owner conflict
   - a new process-state or tooling interaction
   - a new agent-operability risk
   - a finding that needs a separate repairability check
5. every dynamic slice must record:
   - `slice_id`
   - `parent_slice_id`
   - `slice_type`
   - `review_question`
   - `why_added`
   - `input_files`
   - `depends_on`
   - `exit_condition`
   - `status`

## 6. Full-Scope Review Run State

Default full-scope `spec_flow_review` uses a run-state process file.

The process file is not a Spec, not durable behavior truth, and not a substitute for the review output.
It records review progress, slice inputs, stale status, findings, and resume position for one full-scope review run.

The run-state path is:

```text
meta/governance_review/spec_flow_review.md
```

`review_run_id` is a field inside the run-state file.
It must use this shape:

```text
YYYYMMDD-HHMMSS-{scope_label}
```

The ID identifies the review round for recovery and audit. It is not executor
identity and proves nothing about execution shape — it must never be used as
independence evidence.

There must be at most one `spec_flow_review` run-state file in the repository at any time.
Starting a new full-scope default review must delete the previous `spec_flow_review` run-state file before writing the new run state.
The file name must not contain the run ID, because the run ID identifies the review round inside the file rather than creating a history archive.

### 6.1 When To Use Run State

Rules:

1. exact `spec_flow_review:full` must use the run-state file procedure in this section
2. ordinary scoped `spec_flow_review` must use `framework/governance/review_scope.md` and must not use full-scope run state
3. project-instance truth under `docs/specs/` remains outside default governance-baseline review even though the run-state file itself is read for full-scope resume handling

### 6.1.1 Run-State Tooling Boundary

Run-state files contain both mechanical fields and review judgment fields.

Mechanical fields must be written by deterministic tooling when the tooling is available.
If the tooling is unavailable, the executor must obtain UTC time from the runtime environment before writing timestamp fields.
The executor must not invent timestamps, input fingerprints, or stale-refresh results from conversation context.

The mechanical fields are the fields allowed by this review's run-state contract:

1. `created_at`
2. `last_updated_at`
3. `review_layout`
4. baseline slice skeleton rows
5. `input_fingerprint`
6. stale status changes caused only by changed or missing `input_files`

The deterministic tooling entry is `specflowctl review run-* --flow spec_flow_review`.

Rules:

1. `review run-init --flow spec_flow_review` creates, reuses, deletes, or recreates the fixed full-scope run-state file
2. `review run-validate --flow spec_flow_review` checks the run-state file shape, all fixed status values including closed statuses, and the fixed finding block metadata; it is not a reuse decision
3. `review run-refresh --flow spec_flow_review` recomputes slice fingerprints and marks affected `passed` slices as `stale` only for an open run-state file
4. `review run-touch --flow spec_flow_review` updates only `last_updated_at` on a structurally valid run-state file
5. tooling must not decide whether a slice has passed review
6. tooling must not write finding content
7. tooling must not decide final `pass` or `blocked`
8. `review findings-check --file meta/governance_review/spec_flow_review.md` validates only the fixed finding block metadata and reports severity-derived blocking, `blocking_findings`, and `any_blocking`; it must not judge severity or finding truth or decide the final conclusion

### 6.2 Startup Procedure

At the start of a full-scope review:

1. inspect `meta/governance_review/spec_flow_review.md`
2. if no unclosed run-state file exists, create a new run-state file and start at `scope_inventory`
3. if one unclosed run-state file exists, run the basic validity check from Section 6.3
4. if the basic validity check fails, delete the old run-state file, report the deletion reason, create a new run-state file, and start at `scope_inventory`
5. if the basic validity check passes, apply the timestamp rules from Section 6.4
6. if the existing file is in `closed_pass` or `closed_blocked`, delete it, report the deletion reason, create a new run-state file, and start at `scope_inventory`
7. the startup procedure must not scan a per-flow subdirectory or preserve old closed run-state files as review history

### 6.3 Basic Validity Check

The basic validity check verifies only that the run-state file can be used as an open progress file.
It does not judge whether old review conclusions are still semantically correct.
It is different from `review run-validate`, which validates file shape and fixed status values without deciding reuse.

For startup reuse, the file is open-valid only when:

1. the file can be read
2. `review_flow` is `spec_flow_review`
3. `scope_label` is `default_governance_baseline`
4. `status` is one of:
   - `in_progress`
   - `blocked_on_finding`
   - `ready_for_final`
5. all required run fields from Section 8.1 exist
6. `created_at` and `last_updated_at` use the timestamp format from Section 6.4
7. the baseline and dynamic slice tables can be parsed
8. every slice status is one of the fixed slice status values from Section 6.6
9. every baseline slice has `parent_slice_id` set to `none`
10. every dynamic slice has `parent_slice_id` set to an existing baseline or dynamic slice in the same run-state file

Rules:

1. `closed_pass` and `closed_blocked` are closed states and must not be reused
2. `review run-validate` may still report a closed run-state file as structurally valid when all required fields, tables, timestamps, and fixed status values are valid
3. any other run status value is invalid and fails the basic validity check
4. if `last_updated_at` cannot be parsed, the file fails the basic validity check

The basic validity check must not decide:

1. whether the old review plan still covers every current risk
2. whether old slice conclusions remain semantically trustworthy after framework changes
3. whether current `specFlow` design is still worthwhile

### 6.4 Timestamp Reuse Rules

The run-state file must update `last_updated_at` whenever a slice status, active slice, finding list, blocked reason, or resume step changes.

Timestamp format rules:

1. `created_at` and `last_updated_at` must use UTC ISO 8601 in this exact shape:
   - `YYYY-MM-DDTHH:MM:SSZ`
2. examples:
   - `2026-04-26T10:30:00Z`
3. timezone offsets other than `Z` are invalid
4. timestamps with missing seconds are invalid
5. invalid timestamps fail the basic validity check
6. `last_updated_at` later than the current UTC time fails the basic validity check

Reuse rules:

1. compute run-state age as current UTC time minus `last_updated_at`
2. if the run-state age is within 2 hours, automatically reuse the run-state file
3. if the run-state age is older than 2 hours and no older than 24 hours, ask the user whether to reuse the run-state file or delete it and start a new run
4. if the run-state age is older than 24 hours and no older than 7 days, ask the user, but recommend deleting the old run-state file and starting a new run
5. if the run-state age is older than 7 days, delete the old run-state file and create a new run unless the user explicitly requests continuing that exact run

When a user chooses to reuse an old run-state file, that choice accepts the old progress record as the continuation basis.
The executor still must refresh file fingerprints and stale statuses under Section 6.5.

### 6.5 Stale Slice Handling

Every slice must record `input_files` and `input_fingerprint`.

On reuse:

1. recompute each slice input fingerprint from the current files
2. change any `passed` slice with changed input fingerprint to `stale`
3. change any cross-convergence slice that depends on a stale slice to `stale`
4. keep unaffected slices in their current status
5. add dynamic slices for newly discovered risks

The authoritative refresh entry is `specflowctl review run-refresh --flow spec_flow_review`.
If that tooling entry is available, executors must use it to update `input_fingerprint` and stale slice state before resuming review work.
Manual fingerprint calculations may be used only as diagnostics; they must not be written into the run-state file or used to decide that a slice remains fresh.

### 6.5.1 Slice Input Fingerprint Contract

For each file in `input_files`:

1. file paths must be repository-relative paths rendered with `/`
2. file paths must be sorted lexicographically before hashing
3. read the full file text
4. normalize the text per the canonical hash algorithm defined in `framework/validation_cache.md` §Chunking and Content Identifiers
5. compute `sha256` of the normalized UTF-8 bytes
6. render the file hash as lowercase hexadecimal

The slice fingerprint is computed from the ordered file records.

For each sorted file, append these exact lines to the fingerprint payload:

```text
file_ref: <path>
file_sha256: <hex>

```

Then compute `sha256` of the full payload encoded as UTF-8 and render it as lowercase hexadecimal.

Rules:

1. an empty `input_files` list is invalid unless the slice status is `skipped_not_in_scope`
2. if any input file is missing during fingerprint refresh, the slice becomes `stale`
3. if a missing file prevents the slice from being reviewed, the slice must become `blocked`
4. executors must not use filesystem timestamps, file size, git metadata, or conversation history as fingerprint input
5. dynamic slices use the same fingerprint contract as baseline slices
6. executors must not use shell checksum output, editor display, temporary scripts, or conversation-derived hashes as the authoritative `input_fingerprint`

### 6.6 Run And Slice Status Values

Run status values are fixed:

1. `in_progress`
2. `blocked_on_finding`
3. `ready_for_final`
4. `closed_pass`
5. `closed_blocked`

Slice status values are fixed:

1. `pending`
2. `passed`
3. `blocked`
4. `stale`
5. `skipped_not_in_scope`

Blocked rules:

1. a blocking finding changes the run status to `blocked_on_finding`
2. while blocked, the next review action must be the repair path or re-review of affected slices
3. a blocked run must not advance to final conclusion until all blocking findings are resolved and affected slices are re-reviewed

### 6.7 Impact Sync Boundary

impact_sync (see `framework/governance/impact_sync.md`) operates independently of this run-state.

Governance-review slices may call impact_sync during execution, but its outputs (affected units, freshness flags) are ephemeral agent output, not run-state fields. The two mechanisms serve different purposes: impact_sync maintains downstream truth freshness; this run-state tracks mechanism-review progress. They do not share state.

## 7. Procedure

For full-scope review:

1. collect the default in-scope governance files
2. execute the run-state startup procedure from Section 6.2
3. build or refresh the baseline slice table
4. review local baseline slices
5. add required dynamic slices when new risks are discovered
6. review cross-convergence baseline slices
7. review any cross-convergence dynamic slices
8. refresh stale statuses whenever an input file changes during the run
9. produce findings ordered by governance risk
   - every real finding must use the fixed finding contract from Section 8.2
   - do not collapse a real finding into a one-line conclusion with no repair guidance
10. validate each candidate finding before final conclusion:
    - for every candidate finding with severity P0-P2, the reviewer must
      read at least one governance file that governs the same mechanism
      as the finding (beyond the finding's source slice input_files) to
      verify the finding represents a real governance mechanism issue in
      the full governance context
    - a finding that only appears valid within a single slice's local
      context but dissolves under broader cross-file verification must be
      demoted to a note
    - severity P3 findings are exempt from this
      validation step and are reported as graded; a P3 finding always
      carries `blocking: no`, and a problem that must stop the current
      scope is graded P0 or P1 under `framework/severity_policy.md` §5.
      A demoted candidate is a note per Section 8.3 and carries no severity.
    - for every retained finding (P0-P2), validate the severity per
      `framework/severity_policy.md` §9 before final conclusion:
      the reviewer must read at least one impact-surface file beyond the
      finding's source slice that the severity claim depends on (the
      governance file governing the affected mechanism, or the consumer
      of the affected rule) and verify the §9.3 boundary holds. A grade
      found too low is raised; the resulting severity is the finding's
      canonical severity and no confirmation record is written
    - if a validated finding is demoted and was the sole basis
      for a slice's `blocked` status, that slice must be re-reviewed and
      updated to `passed` or remain `blocked` with an updated blocked_reason
    - validated findings that survive cross-file verification proceed to
      step 12 for final conclusion
11. write every retained real finding into the run-state file's `## Findings` section using the fixed report finding block format from `framework/severity_policy.md` §5.1, then run `specflowctl review findings-check --file meta/governance_review/spec_flow_review.md` before the final result
    - the run-state `## Findings` section contains `none` or the fixed finding blocks; free-form finding text is not accepted
    - a rejected check must be corrected before the final result; the command reports each finding's severity-derived blocking value, `blocking_findings`, and `any_blocking`
    - the tool does not choose finding severity, judge evidence or finding truth, or decide the final conclusion; `pass` requires `any_blocking: no`, and the remaining pass conditions stay owned by this procedure
12. issue the final result only after all required baseline and dynamic slices are closed

For ordinary scoped review, use `framework/governance/review_scope.md` instead of this full-scope slice procedure.
Ordinary scoped review must not use the full-scope run-state file, baseline slice table, dynamic slice table, or this final `pass | blocked` conclusion contract.

## 8. Output Contract

This output contract applies to explicit `deep_audit`.

The output must report at least:

1. the review scope
2. the review layout
3. the framework root, template root, and tooling root
4. whether full-scope run state was created, reused, deleted and recreated, or not used
5. the run-state file path when full-scope run state is used
6. the baseline slice table and slice statuses
7. the dynamic slice table and slice statuses, or explicit `none`
8. the stale slice result
9. the rule-governance coverage result
10. the guide coverage result: every interaction guide is cataloged with purpose and trigger, and every workflow procedure is owned by its workflow
11. the impact-reconciliation coverage result
12. the tooling coverage result
13. the project-instance format-update result
14. the agent-operability result, including local slice results and path-walk result
15. the supporting layer result:
   - promote paths reviewed for candidate-to-stable supporting file migration
   - stable-layer dependency on candidate-layer files found, or explicit `none`
   - candidate-layer dependency on stable-layer files confirmed as baseline reference only
16. the cross-convergence results
17. the command completeness result:
   - next command input, output, and failure behavior verified
   - validate command input, output, and failure behavior verified
   - verify command input, output, and failure behavior verified
   - promote command input, output, and failure behavior verified
   - undefined behavior or missing definitions found, or explicit `none`
18. the findings result:
   - explicit `none` when no real finding exists
   - otherwise every finding must satisfy Section 8.2
   - the run-state file's `## Findings` section must record `none` or every retained real finding in the fixed report finding block format from `framework/severity_policy.md` §5.1
   - run `specflowctl review findings-check --file meta/governance_review/spec_flow_review.md` before the final conclusion and report its `blocking_findings` and `any_blocking` values; a rejected check leaves the review incomplete
   - when real findings exist, the final or stop report shown to the user must include every required information item from Section 8.2 for each finding
   - a run-state file may store the same finding information, but pointing to that file does not satisfy the user-facing report requirement
   - do not summarize a real finding only as a problem statement, impact statement, or blocked reason
   - the notes result after the findings: explicit `none` when no note exists, otherwise every note recorded per Section 8.3
19. the final conclusion:
   - `pass`
   - `blocked`

If the output does not explicitly report Items 9 through 18, the review is not complete.

### 8.1 Run-State File Shape

The run-state file must contain these run fields:

1. `review_flow`
2. `review_layout`
3. `review_run_id`
4. `scope_label`
5. `status`
6. `created_at`
7. `last_updated_at`
8. `active_slice`
9. `baseline_slice_table`
10. `dynamic_slice_table`
11. `finding_refs`
12. `blocked_reason`
13. `resume_next_step`
14. `notes`
    - optional; present only when a candidate finding was demoted

The run-state file must contain a `## Findings` section.
Its content is `none` when no real finding exists, or the retained real findings in the fixed report finding block format from `framework/severity_policy.md` §5.1.
Free-form finding text is not valid in this section; demoted candidates remain in the `notes` field per Section 8.3.

Each slice entry must contain:

1. `slice_id`
2. `slice_origin`
   - `baseline` or `dynamic`
3. `slice_type`
   - `local` or `cross_convergence`
4. `status`
5. `review_question`
6. `why_added`
   - use `baseline_catalog` for baseline slices
7. `parent_slice_id`
   - use `none` for baseline slices
   - dynamic slices must reference an existing baseline or dynamic slice
8. `input_files`
9. `input_fingerprint`
10. `depends_on`
11. `finding_refs`
12. `result_summary`
13. `exit_condition`
14. `resume_next_step`

### 8.2 Narrative Finding Contract

When `spec_flow_review` reports a real finding, that finding must be written as one self-contained repairable story.
The first paragraph must help a new maintainer understand the execution path that breaks.

The first paragraph must use plain language and must be 4 to 6 sentences.
It must answer all of these questions before detailed evidence or trace data appears:

1. who is executing the flow
2. what the executor is trying to complete
3. what the governing rule should make clear
4. where the actual rule, handoff, or state path loses direction
5. how the executor can take the wrong next step
6. what the smallest correct repair point is

Do not present a raw field dump as the user-facing finding.
Lists such as `background`, `what happened`, `impact`, and `recommended fix` may be used only as private drafting aids or trace details; they do not satisfy the user-facing finding requirement by themselves.

The first use of an internal term must explain the term in place.
For example, if a finding mentions a `command file`, it must state that this is the framework governance file that tells the executor what to read, what it may write, and when it must stop.

Every real finding must still contain these information items:

1. a title
   - one short problem label
2. severity
   - required for every real finding and must be one of `P0`, `P1`, `P2`, or `P3`
   - must be validated per `framework/severity_policy.md` §9 before the final conclusion (Section 7 step 10)
   - P3 findings exempted per Section 7 step 10 are reported as graded; demoted candidates are notes per Section 8.3 and carry no severity
3. background
   - the minimum repository or rule context needed to understand why this finding matters
4. what happened
   - the concrete mismatch, drift, omission, or conflict that was observed
5. impact
   - what governance risk, flow break, or downstream instability this creates
6. recommended fix
   - the concrete repair direction that should be executed next
7. why this fix is the minimal correct fix
   - why the recommendation closes the problem without inventing a wider redesign
8. blocking
   - explicit `yes` or `no`
9. evidence
   - the file refs, block boundary, or tool/runtime result that directly supports the finding

Recommended user-facing shape: one self-contained narrative paragraph (4-6 sentences, answering the six questions above in plain language) followed by the information items below as labeled fields.
The fixed machine-checkable block and its required `blocking`, `evidence`, and `recommended fix` fields are owned by `framework/severity_policy.md` §5.1.

```text
## F-<id> (P0|P1|P2|P3, blocking: yes|no) — {one short problem label}
{narrative paragraph: who executes, what they try to complete, what the rule should make
clear, where the path loses direction, how the executor goes wrong, smallest repair point}
- background: {minimum repository or rule context}
- what happened: {the concrete mismatch, drift, omission, or conflict}
- impact: {governance risk, flow break, or downstream instability}
- recommended fix: {concrete repair direction}
- why this fix is the minimal correct fix: {why it closes the problem without a wider redesign}
- blocking: yes|no
- evidence: {file refs, block boundary, or tool/runtime result}
```

Additional rules:

1. `severity` must satisfy the shared explanation baseline from `<framework-root>/severity_policy.md`
2. severity describes harm level; blocking is derived mechanically from severity instead of being judged independently
3. `P0` and `P1` findings have `blocking: yes`; `P2` and `P3` findings have `blocking: no`; the finding heading and `- blocking:` field must agree and `specflowctl review findings-check --file meta/governance_review/spec_flow_review.md` must accept the report before the final conclusion
4. `recommended fix` must be specific enough that a later user instruction such as "go fix it" can clearly refer back to that proposed repair without requiring a second clarification round
5. do not replace `recommended fix` with a vague statement such as "should be aligned" or "needs cleanup"
6. if more than one plausible repair exists and the review cannot justify one minimal correct fix, the finding must say that the repair path is still unresolved and the review must not present a guessed fix as settled
7. when no real finding exists, the output must say so explicitly instead of omitting the finding section
8. a `recommended fix` that removes, weakens, or changes the behavior of an existing mechanism must satisfy the repair recommendation soundness rule in `framework/governance/review.md` — the premise that makes the change safe is verified per its class, and the verification result is part of `evidence`

### 8.3 Notes

A **note** is a governance artifact produced when a candidate finding is demoted (see Section 7 step 10). Notes are non-binding observations that carry no severity or blocking status. They are recorded for traceability but must not affect slice or run status.

Every note must record:
1. the original finding's file ref and slice context
2. a one-line reason for demotion
3. `artifact_type: note`

The note is stored in the run-state `notes` field and reported after the findings result in the final output. The run-state tooling carries the field forward across `review run-refresh` and `review run-touch`; a refresh or timestamp update must not drop a note. Notes require no background, impact, or recommended fix sections. A finding demoted to a note ceases to be a finding; it must not appear in the final findings list.

## 9. Non-Goals

This flow does not:

1. replace the rule-governance branch
2. replace `impact_sync`
3. review business truth by default
4. treat recently touched governance files as the whole scope unless the user explicitly narrows it that way
5. prove design adequacy, executor operability, or design worthiness
6. replace the default `scoped_review` front door in `framework/governance/review.md`
