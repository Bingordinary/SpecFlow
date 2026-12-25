package judgments

import (
	"fmt"
	"strings"
)

// sectionClass classifies one protocol document heading for the judging-standard
// fingerprint. Every heading is declared explicitly: judging headings carry the
// standard a conclusion was made under; non-judging headings describe run
// planning, storage, presentation, or other mechanism and never move a
// fingerprint. An unclassified heading fails closed.
type sectionClass string

const (
	sectionJudging    sectionClass = "judging"
	sectionNonJudging sectionClass = "non-judging"
)

type sectionDeclaration struct {
	Level   int
	Heading string
	Class   sectionClass
}

// protocolSectionDeclarations is the explicit judging/non-judging section manifest.
// The fingerprint includes only judging headings; a new or misclassified heading
// must be declared here or the protocol checks fail.
var protocolSectionDeclarations = map[string][]sectionDeclaration{
	"unit_verify_checklist.md": {
		{2, "Overview", sectionJudging},
		{3, "Promise-model units", sectionJudging},
		{3, "Run Orientation and Session Plumbing", sectionNonJudging},
		{2, "Lenses and boundary ownership", sectionJudging},
		{3, "Coverage Keys and Session Partitioning", sectionNonJudging},
		{2, "The quality lens", sectionNonJudging},
		{2, "Quality Lens Standard", sectionJudging},
		{3, "1. Core Principle", sectionJudging},
		{3, "Session composition and batch inputs", sectionNonJudging},
		{3, "2. Pre-review Setup", sectionJudging},
		{3, "3. Review Process", sectionJudging},
		{3, "Session inputs and record reuse", sectionNonJudging},
		{3, "4. Review Dimensions", sectionJudging},
		{4, "Dimension 1: Structure & Boundaries", sectionJudging},
		{4, "Dimension 2: Naming & Abstraction", sectionJudging},
		{4, "Dimension 3: Duplication", sectionJudging},
		{4, "Dimension 4: Coupling & Cohesion", sectionJudging},
		{4, "Dimension 5: Error & Safety", sectionJudging},
		{4, "Dimension 6: Hygiene", sectionJudging},
		{4, "Dimension 7: Unplanned Debt", sectionJudging},
		{4, "Dimension 8: Architectural Design Quality", sectionJudging},
		{3, "5. Test Quality (owned by this lens)", sectionJudging},
		{3, "6. Severity Levels", sectionJudging},
		{4, "Promote gate and cache requirement", sectionNonJudging},
		{4, "P3 Reportability Gate", sectionJudging},
		{3, "7. Finding Output Format", sectionNonJudging},
		{2, "The alignment lens", sectionJudging},
		{2, "Target-layer applicability", sectionJudging},
		{2, "Prerequisite — Read all unit files", sectionJudging},
		{3, "Read Procedure", sectionJudging},
		{2, "Mode Selection", sectionNonJudging},
		{2, "Core Principle", sectionJudging},
		{2, "Target Selection", sectionNonJudging},
		{2, "Execution Rules", sectionJudging},
		{3, "Subagent Launch and Permissions", sectionNonJudging},
		{2, "Finding severity ownership", sectionJudging},
		{2, "Output Format", sectionNonJudging},
		{2, "Unified Report Skeleton", sectionNonJudging},
		{3, "Report skeleton and field definitions", sectionNonJudging},
		{3, "Completion — Persist Gate Cache", sectionNonJudging},
		{3, "Body format (verify)", sectionNonJudging},
		{4, "Lens Body Skeletons", sectionNonJudging},
		{2, "Step 1 — Structural alignment", sectionJudging},
		{2, "Step 2 — Acceptance alignment", sectionJudging},
		{3, "Per-Item Report Format and Test Discovery", sectionNonJudging},
		{3, "Part A — Coverage completeness", sectionJudging},
		{3, "Reporting", sectionJudging},
		{4, "Annotation Output Format", sectionNonJudging},
		{2, "Step 3 — Scope accuracy", sectionJudging},
		{3, "Gate-Extend and Input Manifest", sectionNonJudging},
		{2, "Step 4 — Retirement verification", sectionJudging},
		{2, "Step 5 — Implementation integrity & surplus detection", sectionJudging},
		{3, "Part A — Code surface surplus analysis", sectionJudging},
		{4, "1. Discover the code design surface", sectionJudging},
		{4, "2. Match against the spec surface (main spec + evidence record)", sectionJudging},
		{4, "3. Filter: is it a real design decision or an implementation detail?", sectionJudging},
		{4, "4. Report", sectionJudging},
		{2, "Step 6 — Stub & Placeholder Scan", sectionJudging},
		{3, "Plan-Time Scan and Report Format", sectionNonJudging},
		{2, "Step 7 — First-principles divergence analysis", sectionJudging},
		{3, "How it works", sectionJudging},
		{4, "Full and Delta Coverage Sets", sectionNonJudging},
		{3, "Item reviewer protocol", sectionJudging},
		{4, "Mission Submission and Report Contract", sectionNonJudging},
		{3, "Batch classification (main agent)", sectionNonJudging},
		{3, "Final synthesis (only when relationships are assigned, blocking P0/P1 findings exist, or the final-synthesis standard moved)", sectionJudging},
		{4, "Final Synthesis Mission and Tool Contract", sectionNonJudging},
		{3, "Summary format", sectionNonJudging},
		{3, "Direction table", sectionJudging},
		{3, "Fix execution rules", sectionNonJudging},
		{3, "Re-check after fixes", sectionNonJudging},
		{3, "Stable-only mode", sectionNonJudging},
		{2, "Step 8 — Write verify cache (tooling finalize)", sectionNonJudging},
		{3, "Delta re-run (reverify@{unit})", sectionNonJudging},
	},
	"shared_judgments.md": {
		{2, "Audience", sectionNonJudging},
		{2, "File associations", sectionJudging},
		{3, "Evidence-file roles and association display", sectionJudging},
		{3, "Association display", sectionNonJudging},
		{2, "Required tasks", sectionJudging},
		{3, "Report and record shape", sectionNonJudging},
		{3, "Task batching and record inputs", sectionNonJudging},
		{2, "Immutable storage and task allocation", sectionNonJudging},
		{2, "Judgment and conclusion rules", sectionJudging},
		{2, "Cache, delta and release", sectionNonJudging},
	},
	"verification_scope.md": {
		{2, "Problem", sectionNonJudging},
		{2, "Solution", sectionNonJudging},
		{2, "Principles", sectionJudging},
		{3, "Command Mode Principles", sectionNonJudging},
		{2, "Syntax", sectionNonJudging},
		{3, "Validate", sectionNonJudging},
		{3, "Verify", sectionNonJudging},
		{3, "Rule (validate only)", sectionNonJudging},
		{3, "Delta re-runs (re* instruction family)", sectionNonJudging},
		{3, "Batch runs (`@all`)", sectionNonJudging},
		{3, "Freshness check (read-only)", sectionNonJudging},
		{3, "Dependency Analysis (read-only)", sectionNonJudging},
		{2, "Keyword Resolution", sectionNonJudging},
		{3, "Parsing order", sectionNonJudging},
		{3, "Target domains", sectionNonJudging},
		{2, "Shared Judgment Protocol", sectionJudging},
		{3, "Public Reuse and Allocation", sectionNonJudging},
		{2, "Coverage Model", sectionJudging},
		{3, "Coverage Run Mechanics", sectionNonJudging},
		{3, "Session capacity", sectionNonJudging},
		{3, "Durable acceptance and replanning", sectionNonJudging},
		{3, "Session record", sectionNonJudging},
		{3, "Coverage keys", sectionNonJudging},
		{3, "Input roles", sectionJudging},
		{3, "Input Surface Mechanics", sectionNonJudging},
		{3, "Session report contract", sectionNonJudging},
		{4, "Report Field and Parse Contract", sectionNonJudging},
		{3, "Final synthesis", sectionJudging},
		{4, "Final Synthesis Mechanics", sectionNonJudging},
		{3, "Deferred findings", sectionJudging},
		{4, "Deferral Routing Mechanics", sectionNonJudging},
		{3, "Execution topology", sectionNonJudging},
		{2, "Guarantee Boundary", sectionNonJudging},
		{2, "Sub-agent Prompt Assembly", sectionJudging},
		{3, "Mission assembly and submission", sectionNonJudging},
		{3, "Check / session scope", sectionNonJudging},
		{3, "Relationship vocabulary", sectionJudging},
		{4, "Plan-Selected Names and Disposal", sectionNonJudging},
		{4, "Verify synthesis items", sectionJudging},
		{5, "Verify Synthesis Report Keys", sectionNonJudging},
		{4, "Validate synthesis items", sectionJudging},
		{5, "Validate Synthesis Report Keys", sectionNonJudging},
		{2, "Delta Runs", sectionNonJudging},
		{3, "Change detection", sectionNonJudging},
		{3, "The validate delta boundary", sectionNonJudging},
		{3, "Verify scope and the mechanical floor", sectionNonJudging},
		{3, "Execution", sectionNonJudging},
		{3, "Failure recovery", sectionNonJudging},
		{3, "Trust statement", sectionNonJudging},
		{3, "Layer applicability", sectionNonJudging},
		{2, "Stable-only Targets", sectionNonJudging},
		{2, "Targeted Runs", sectionNonJudging},
		{2, "Output Format", sectionNonJudging},
		{3, "Full result (verify)", sectionNonJudging},
		{3, "Targeted result (verify)", sectionNonJudging},
		{3, "Validate full", sectionNonJudging},
		{3, "Full result with a finding (validate)", sectionNonJudging},
		{3, "Validate targeted", sectionNonJudging},
		{3, "Delta result (validate)", sectionNonJudging},
		{2, "Check Communication to Users", sectionNonJudging},
		{2, "Present Findings", sectionNonJudging},
		{2, "Cache Interaction", sectionNonJudging},
		{3, "Write rules", sectionNonJudging},
		{3, "Cache semantics", sectionNonJudging},
		{2, "Relationship with Promote", sectionNonJudging},
		{2, "State Transition Disclosure", sectionNonJudging},
	},
	"severity_policy.md": {
		{2, "1. Purpose", sectionNonJudging},
		{2, "2. Scope", sectionNonJudging},
		{2, "3. Core Principle", sectionJudging},
		{2, "4. Severity Levels", sectionJudging},
		{3, "4.1 `P0`", sectionJudging},
		{3, "4.2 `P1`", sectionJudging},
		{3, "4.3 `P2`", sectionJudging},
		{3, "4.4 `P3`", sectionJudging},
		{2, "5. Blocking Relationship", sectionJudging},
		{3, "5.1 Report Finding Block", sectionNonJudging},
		{2, "6. Required Explanation Fields", sectionJudging},
		{2, "Finding Block Delivery", sectionNonJudging},
		{2, "7. Relationship To Other Files", sectionNonJudging},
		{2, "Priority Rules", sectionJudging},
		{2, "8. Non-Goals", sectionNonJudging},
		{2, "9. Severity Consistency Check", sectionJudging},
		{3, "9.1 Purpose", sectionJudging},
		{3, "9.2 Scope", sectionJudging},
		{4, "Current Execution Positions", sectionNonJudging},
		{3, "9.3 Severity Boundaries", sectionJudging},
		{3, "9.4 Evidence Rules", sectionJudging},
		{3, "9.5 Execution Rules", sectionJudging},
		{4, "Execution position and ordering", sectionNonJudging},
		{2, "10. Code Review Severity Extension (Quality Lens)", sectionNonJudging},
		{2, "Quality Lens Standard", sectionJudging},
		{3, "1. Core Principle", sectionJudging},
		{3, "Session composition and batch inputs", sectionNonJudging},
		{3, "2. Pre-review Setup", sectionJudging},
		{3, "3. Review Process", sectionJudging},
		{3, "Session inputs and record reuse", sectionNonJudging},
		{3, "4. Review Dimensions", sectionJudging},
		{4, "Dimension 1: Structure & Boundaries", sectionJudging},
		{4, "Dimension 2: Naming & Abstraction", sectionJudging},
		{4, "Dimension 3: Duplication", sectionJudging},
		{4, "Dimension 4: Coupling & Cohesion", sectionJudging},
		{4, "Dimension 5: Error & Safety", sectionJudging},
		{4, "Dimension 6: Hygiene", sectionJudging},
		{4, "Dimension 7: Unplanned Debt", sectionJudging},
		{4, "Dimension 8: Architectural Design Quality", sectionJudging},
		{3, "5. Test Quality (owned by this lens)", sectionJudging},
		{3, "6. Severity Levels", sectionJudging},
		{4, "Promote gate and cache requirement", sectionNonJudging},
		{4, "P3 Reportability Gate", sectionJudging},
		{3, "7. Finding Output Format", sectionNonJudging},
		{2, "11. Unit-Validate Instantiation", sectionJudging},
		{3, "11.1 Blocking findings (P0/P1) — contradiction or undecidability", sectionJudging},
		{3, "11.2 P2 — non-blocking debt (mechanism erosion)", sectionJudging},
		{3, "11.3 P3 — non-blocking polish (anchored only)", sectionJudging},
		{3, "11.4 Blocking consequences", sectionJudging},
		{3, "11.5 Deterministic structural grading", sectionJudging},
	},
	"spec_writing_guide.md": {
		{2, "Guide Scope", sectionNonJudging},
		{2, "Promise Model (deployed format)", sectionJudging},
		{2, "Design Review Before Writeback", sectionNonJudging},
		{3, "Review Checks", sectionNonJudging},
		{3, "Output Shape", sectionNonJudging},
		{3, "Boundaries", sectionNonJudging},
		{2, "Writeback from Approved Discussion", sectionNonJudging},
		{3, "Process", sectionNonJudging},
		{2, "1. Formal Spec Paths", sectionJudging},
		{2, "2. Unit Division and Project Structure", sectionJudging},
		{2, "3. Unit Frontmatter", sectionJudging},
		{2, "4. Unit Dependencies", sectionJudging},
		{2, "5. Rule References", sectionJudging},
		{2, "6. Rule Frontmatter", sectionJudging},
		{3, "6.1 Rule Creation", sectionNonJudging},
		{3, "6.2 Rule Extraction (Unit → Rule)", sectionNonJudging},
		{3, "6.3 Consumer Discovery Constraint", sectionJudging},
		{3, "6.4 Spec Deletion", sectionNonJudging},
		{2, "7. Acceptance Criteria", sectionJudging},
		{3, "Acceptance Item Fields", sectionJudging},
		{3, "Gherkin-style Description Convention", sectionJudging},
		{4, "Syntax", sectionJudging},
		{4, "Example", sectionNonJudging},
		{4, "Relationship to Test Decomposition Standard", sectionJudging},
		{3, "Acceptance Item Granularity", sectionJudging},
		{4, "Three-layer structure", sectionJudging},
		{4, "Behavior domain judgment", sectionJudging},
		{4, "Relationship to validate", sectionJudging},
		{3, "Contract Substance Baseline", sectionJudging},
		{2, "8. Evidence Record", sectionJudging},
		{3, "Spec Deletion", sectionNonJudging},
		{3, "Evidence sections and Keys", sectionJudging},
		{3, "Evidence Lifecycle", sectionJudging},
		{3, "Evidence Record Operations", sectionNonJudging},
		{2, "9. Authoring Baseline", sectionJudging},
		{3, "Reader Contract", sectionJudging},
		{3, "Spec-First Planning and Execution Lifecycle", sectionNonJudging},
		{3, "Cleanup obligation (behavior retirement)", sectionJudging},
		{2, "10. Rule Scope Resolution", sectionJudging},
		{2, "11. Dependency Order", sectionJudging},
		{2, "12. Prose Content Rules", sectionJudging},
		{2, "13. Section Regions", sectionJudging},
		{2, "14. Abstraction Boundaries and Anti-Hardcoding Guidelines (The Truth Ownership Framework)", sectionJudging},
		{3, "14.1 The Core Principle: Truth Ownership Laws", sectionJudging},
		{3, "14.2 Five Hardcoding Anti-Patterns", sectionJudging},
		{3, "14.3 Contract Anchors vs. Unacceptable Hardcoding: Comparison Table", sectionJudging},
		{3, "14.4 File Associations and Shared Agreements", sectionJudging},
		{3, "14.5 Association display", sectionNonJudging},
		{2, "15. Spec Content Boundary", sectionJudging},
		{3, "15.1 Current truth only", sectionJudging},
		{3, "15.2 Externally observable only", sectionJudging},
		{3, "15.3 Not stated elsewhere", sectionJudging},
		{3, "15.4 Section order", sectionJudging},
	},
	"unit_validate_checklist.md": {
		{2, "Overview", sectionNonJudging},
		{2, "Target-layer applicability", sectionJudging},
		{2, "Prerequisite — Read all unit files", sectionJudging},
		{3, "Read Procedure", sectionNonJudging},
		{3, "Promise-model checks", sectionJudging},
		{2, "Mode Selection", sectionNonJudging},
		{3, "Stable-only mode", sectionNonJudging},
		{2, "Execution Rules", sectionJudging},
		{2, "Finding severity ownership", sectionJudging},
		{2, "Output Format", sectionNonJudging},
		{2, "Unified Report Skeleton", sectionNonJudging},
		{3, "Report skeleton and field definitions", sectionNonJudging},
		{3, "Completion — Persist Gate Cache", sectionNonJudging},
		{2, "Body format (validate)", sectionNonJudging},
		{2, "Check result grading (validate)", sectionJudging},
		{2, "Check 1 — Structural integrity", sectionJudging},
		{2, "Check 2 — Design soundness", sectionJudging},
		{2, "Check 3 — Scope integrity", sectionJudging},
		{2, "Check 4 — Evidence-driven vs design-driven consistency", sectionJudging},
		{2, "Check 5 — Acceptance coverage & correctness", sectionJudging},
		{3, "Sub-check 5a — Coverage & item-set correspondence", sectionJudging},
		{3, "Sub-check 5b — Semantic consistency", sectionJudging},
		{3, "Sub-check 5d — Description format (mechanized)", sectionJudging},
		{3, "Sub-check 5e — Item substance", sectionJudging},
		{3, "Sub-check 5h — Promise block semantics", sectionJudging},
		{2, "Check 6 — Affects-source validity", sectionJudging},
		{2, "Check 7 — Cross-unit consistency", sectionJudging},
		{2, "Check 8 — Constraint alignment", sectionJudging},
		{2, "Check 9 — File associations (mechanical)", sectionJudging},
		{2, "Check 10 — Clarity", sectionJudging},
		{3, "Scope and lifecycle", sectionNonJudging},
		{2, "Step 9 — Write validate cache (tooling finalize)", sectionNonJudging},
		{2, "Extraction re-verification (Check 2 Step 1, Check 5)", sectionJudging},
		{2, "Per-object catalog (unit validate)", sectionNonJudging},
		{2, "Delta/repair re-run (revalidate@{unit})", sectionNonJudging},
		{2, "Judgment severity", sectionJudging},
		{3, "Severity handling", sectionJudging},
		{2, "Present Findings", sectionNonJudging},
		{3, "Batch classification (validate)", sectionNonJudging},
		{3, "Fix execution rules", sectionNonJudging},
		{3, "Summary format", sectionNonJudging},
		{3, "Validate-specific notes", sectionNonJudging},
	},
	"core/promise_model.md": {
		{2, "Deployed Format", sectionJudging},
		{2, "Why promises exist", sectionJudging},
		{3, "Why there is no second format", sectionJudging},
		{2, "Unit spec shape", sectionJudging},
		{2, "Promise block", sectionJudging},
		{3, "Fields", sectionJudging},
		{3, "Source", sectionJudging},
		{3, "Contract blocks", sectionJudging},
		{4, "`operations`", sectionJudging},
		{4, "`data`", sectionJudging},
		{4, "`occurrences`", sectionJudging},
		{4, "`state_machine`", sectionJudging},
		{4, "`invariants`", sectionJudging},
		{4, "Block choice", sectionJudging},
		{2, "Granularity", sectionJudging},
		{2, "Acceptance items", sectionJudging},
		{2, "Fingerprint and freshness", sectionJudging},
		{2, "Done", sectionJudging},
		{2, "Layer resolution", sectionJudging},
		{2, "Promise state record", sectionNonJudging},
		{2, "Validation command", sectionNonJudging},
		{2, "Change impact matrix", sectionJudging},
		{2, "Evidence-record role", sectionJudging},
	},
	"rule_validate_checklist.md": {
		{2, "Overview", sectionNonJudging},
		{2, "Mode Selection", sectionNonJudging},
		{2, "Execution Rules", sectionJudging},
		{2, "Finding severity ownership", sectionJudging},
		{2, "Output Format", sectionNonJudging},
		{2, "Unified Report Skeleton", sectionNonJudging},
		{3, "Report skeleton and field definitions", sectionNonJudging},
		{3, "Completion — Persist Gate Cache", sectionNonJudging},
		{2, "Body format (rule validate)", sectionNonJudging},
		{2, "Check result grading (rule validate)", sectionJudging},
		{2, "Severity handling", sectionJudging},
		{2, "Target-layer applicability", sectionJudging},
		{2, "Checklist", sectionJudging},
		{3, "Check 1 — Frontmatter Completeness", sectionJudging},
		{3, "Check 2 — ID/Scope Consistency", sectionJudging},
		{3, "Check 3 — File Path Consistency", sectionJudging},
		{3, "Check 4 — `promotion_owner_unit` (optional documentation field)", sectionJudging},
		{3, "Check 5 — Prohibited Fields", sectionJudging},
		{3, "Check 6 — Rule Body Quality", sectionJudging},
		{3, "Write cache (tooling finalize)", sectionNonJudging},
		{3, "Stable-only mode", sectionNonJudging},
		{3, "No partial run for rules", sectionNonJudging},
	},
}

// ProtocolSectionDecl is one explicitly classified protocol document heading
// exposed to fixture builders and structural checks.
type ProtocolSectionDecl struct {
	Level   int
	Heading string
	Judging bool
}

func declarationClassMap(document string) (map[string]sectionClass, bool) {
	decls, ok := protocolSectionDeclarations[document]
	if !ok {
		return nil, false
	}
	out := make(map[string]sectionClass, len(decls))
	for _, d := range decls {
		out[d.Heading] = d.Class
	}
	return out, true
}

// DeclaredProtocolSections returns the explicitly classified headings of one
// protocol document in document order.
func DeclaredProtocolSections(document string) []ProtocolSectionDecl {
	decls := protocolSectionDeclarations[document]
	out := make([]ProtocolSectionDecl, 0, len(decls))
	for _, d := range decls {
		out = append(out, ProtocolSectionDecl{Level: d.Level, Heading: d.Heading, Judging: d.Class == sectionJudging})
	}
	return out
}

// NonJudgingSectionNames returns the explicitly non-judging headings of one
// protocol document. Fixture builders use it to materialize the complete
// document shape without guessing which sections are mechanism-only.
func NonJudgingSectionNames(document string) []string {
	var out []string
	for _, d := range protocolSectionDeclarations[document] {
		if d.Class == sectionNonJudging {
			out = append(out, d.Heading)
		}
	}
	return out
}

// protocolJudgingText extracts only the judging headings and their content from
// one protocol document. Every heading must resolve to a declared judging or
// non-judging section; an undeclared heading fails closed rather than silently
// entering or leaving the fingerprint. Preamble before the first heading is not
// part of the judging standard.
func protocolJudgingText(raw, document string) (string, error) {
	decls, ok := protocolSectionDeclarations[document]
	if !ok {
		return "", fmt.Errorf("protocol document %s has no section classification", document)
	}
	classes, _ := declarationClassMap(document)
	resolve := func(title string) (sectionClass, bool) {
		if c, ok := classes[title]; ok {
			return c, true
		}
		// Synthetic fixtures and description-only heading edits match on the
		// stable section slug; an ambiguous slug with mixed classes fails closed.
		slug := sectionSlug(title)
		found := false
		var cls sectionClass
		for _, d := range decls {
			if sectionSlug(d.Heading) != slug {
				continue
			}
			if !found {
				found, cls = true, d.Class
			} else if cls != d.Class {
				return "", false
			}
		}
		return cls, found
	}
	lines := strings.Split(raw, "\n")
	sections := documentSections(lines)
	headingClass := map[int]sectionClass{}
	for i := range sections {
		// Level 1 is the document title, not a protocol section.
		if sections[i].level < 2 {
			continue
		}
		cls, ok := resolve(sections[i].text)
		if !ok {
			return "", fmt.Errorf("framework/%s: unclassified heading %q at line %d", document, sections[i].text, sections[i].line+1)
		}
		headingClass[sections[i].line] = cls
	}
	var kept []string
	current := sectionClass("")
	fenced := false
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fenced = !fenced
		}
		if !fenced {
			if cls, isHeading := headingClass[i]; isHeading {
				current = cls
				if current == sectionJudging {
					kept = append(kept, line)
				}
				continue
			}
		}
		if current == sectionJudging {
			kept = append(kept, line)
		}
	}
	out := strings.Join(kept, "\n")
	if strings.TrimSpace(out) == "" {
		return "", fmt.Errorf("framework/%s: every section is non-judging", document)
	}
	return out, nil
}
