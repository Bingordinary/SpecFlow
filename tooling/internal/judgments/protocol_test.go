package judgments

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestProtocolJudgingTextRejectsUnclassifiedHeading(t *testing.T) {
	root := sourceRepoRoot(t)
	data, err := os.ReadFile(filepath.Join(root, "framework", "unit_verify_checklist.md"))
	if err != nil {
		t.Fatal(err)
	}
	raw := string(data) + "\n## Unclassified new section\n\nA new rule.\n"
	if _, err := protocolJudgingText(raw, "unit_verify_checklist.md"); err == nil {
		t.Fatal("an unclassified heading was accepted")
	}
}

func TestProtocolJudgingTextIgnoresFencedHeadings(t *testing.T) {
	root := sourceRepoRoot(t)
	data, err := os.ReadFile(filepath.Join(root, "framework", "core", "promise_model.md"))
	if err != nil {
		t.Fatal(err)
	}
	criteria, err := protocolJudgingText(string(data), "core/promise_model.md")
	if err != nil {
		t.Fatal(err)
	}
	// A fenced heading is content, never a section boundary; the Promise Model
	// skeleton inside the fence must survive in the judging text.
	if !strings.Contains(criteria, "# Auth") || !strings.Contains(criteria, "## Promises") {
		t.Fatal("fenced headings were dropped from judging text")
	}
}

func TestProtocolSectionManifestClassifiesEveryHeading(t *testing.T) {
	root := sourceRepoRoot(t)
	documents := map[string]bool{}
	for _, key := range sortedStandardKeys() {
		for _, document := range protocolStandards[key] {
			documents[document] = true
		}
	}
	for document := range documents {
		data, err := os.ReadFile(filepath.Join(root, "framework", filepath.FromSlash(document)))
		if err != nil {
			t.Fatal(err)
		}
		classes, ok := declarationClassMap(document)
		if !ok {
			t.Fatalf("%s has no section manifest", document)
		}
		sections := documentSections(strings.Split(string(data), "\n"))
		seen := map[string]bool{}
		for _, section := range sections {
			if section.level < 2 {
				continue
			}
			if _, declared := classes[section.text]; !declared {
				t.Errorf("%s: heading %q (line %d) is not classified", document, section.text, section.line+1)
				continue
			}
			seen[section.text] = true
		}
		for _, decl := range protocolSectionDeclarations[document] {
			if !seen[decl.Heading] {
				t.Errorf("%s: declared section %q does not resolve", document, decl.Heading)
			}
		}
	}
}

func TestProtocolJudgingSectionsDoNotNestUnderNonJudging(t *testing.T) {
	root := sourceRepoRoot(t)
	documents := map[string]bool{}
	for _, key := range sortedStandardKeys() {
		for _, document := range protocolStandards[key] {
			documents[document] = true
		}
	}
	for document := range documents {
		data, err := os.ReadFile(filepath.Join(root, "framework", filepath.FromSlash(document)))
		if err != nil {
			t.Fatal(err)
		}
		classes, _ := declarationClassMap(document)
		sections := documentSections(strings.Split(string(data), "\n"))
		for i, section := range sections {
			if section.level < 2 || classes[section.text] != sectionJudging {
				continue
			}
			for j := i - 1; j >= 0; j-- {
				if sections[j].level < section.level && classes[sections[j].text] == sectionNonJudging {
					t.Errorf("%s: judging heading %q is nested under non-judging %q", document, section.text, sections[j].text)
					break
				}
				if sections[j].level < section.level && classes[sections[j].text] == sectionJudging {
					break
				}
			}
		}
	}
}

// sourceRepoRoot is the repository this package is developed in. Protocol
// resolves every declared section classification there, so a renamed heading
// fails here instead of silently widening the fingerprint.
func sourceRepoRoot(t *testing.T) string {
	t.Helper()
	return filepath.Join("..", "..", "..")
}

// sortedStandardKeys returns every declared gate standard in a deterministic
// order so a failure names one gate/target pair instead of a random one.
func sortedStandardKeys() []standardKey {
	keys := make([]standardKey, 0, len(protocolStandards))
	for key := range protocolStandards {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].gate != keys[j].gate {
			return keys[i].gate < keys[j].gate
		}
		return keys[i].targetKind < keys[j].targetKind
	})
	return keys
}

func TestProtocolResolvesDeclaredMechanismSections(t *testing.T) {
	root := sourceRepoRoot(t)
	for _, key := range sortedStandardKeys() {
		if _, err := Protocol(root, key.gate, key.targetKind); err != nil {
			t.Fatalf("%s/%s: %v", key.gate, key.targetKind, err)
		}
	}
}

func TestProtocolRejectsMissingJudgingDocument(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "tooling"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "tooling", "manifest.tsv"), []byte("fixture"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Protocol(root, "validate", "unit"); err == nil {
		t.Fatal("a resolved layout with a missing judging document must fail closed")
	}
}

func TestProtocolRejectsUnknownGateStandard(t *testing.T) {
	if _, err := Protocol(sourceRepoRoot(t), "verify", "rule"); err == nil {
		t.Fatal("a gate/target pair with no declared standard was accepted")
	}
}

func TestProtocolExcludesMechanismUpdates(t *testing.T) {
	root := sourceRepoRoot(t)
	framework := filepath.Join(root, "framework")
	cases := []struct {
		document  string
		mechanism []string
		judging   []string
	}{
		{
			// #84: a pure-mechanism framework update must not invalidate every
			// recorded conclusion. #129 completes the mechanism boundary for the
			// report skeleton; the verify report body format is mechanism-only.
			document: "unit_verify_checklist.md",
			mechanism: []string{
				"{gate}@{target} · {mode} · {layer}",
				"## Unified Report Skeleton",
				"### Body format (verify)",
				"### Run Orientation and Session Plumbing",
				"The `alignment` lens runs in two session kinds",
				"`gate-plan` runs the promise shape, schema",
			},
			judging: []string{
				"### Promise-model units",
				"Every unit has `## Promises`",
				"## Step 1 — Structural alignment",
				"## Step 2 — Acceptance alignment",
				"## Core Principle",
				"## Target-layer applicability",
				"**Verdict folding:**",
				"### 6. Severity Levels",
				"#### P3 Reportability Gate",
				"### Direction table",
				"## Step 5 — Implementation integrity & surplus detection",
				"## Finding severity ownership",
				"The `[P0|P1|P2|P3]` on MISMATCH lines is the severity assigned by the session that raises the finding",
				"The independent final-synthesis executor may regrade each retained finding's canonical severity",
				"A failed relationship finding that restates a root cause already stated by an input finding",
			},
		},
		{
			// #84: a pure-mechanism framework update must not invalidate every
			// recorded conclusion. #129 excludes the contract/report process
			// headings while keeping moved judging rules in the standard.
			document: "verification_scope.md",
			mechanism: []string{
				"**Delta and repair scope is derived.**",
				"### Durable acceptance and replanning",
				"A pending judgment is **not** a gate result",
				"### Session report contract",
				"- every assigned check key appears exactly once with a verdict token",
				"## Delta Runs",
				"A delta run (`revalidate@{unit}`) restores a stale or failed unit validate cache.",
				"The final mission carries judgments, not transcripts",
				"**Final synthesis report contract.**",
				"Finding disposition: {input_finding_id} = retained",
			},
			judging: []string{
				"**Execution scope.** Check only the assigned relationships",
				"For verify, also publish exactly one final quality conclusion",
				"dispose every input finding as retained, suppressed, merged, or regraded",
				"## Coverage Model",
				"### Input roles",
				"### Relationship vocabulary",
				"#### Verify synthesis items",
				"### Deferred findings",
				"## Principles",
				"Public facts preserve potential observations",
				"Every validate FAIL key must have its own P0/P1 finding",
			},
		},
		{
			document: "severity_policy.md",
			mechanism: []string{
				"### 5.1 Report Finding Block",
				"`specflowctl review findings-check --file PATH`",
			},
			judging: []string{
				"## 3. Core Principle",
				"### 4.1 `P0`",
				"## 5. Blocking Relationship",
				"### 9.3 Severity Boundaries",
				"## Priority Rules",
				"### 1. Core Principle",
				"#### P3 Reportability Gate",
			},
		},
		{
			document: "shared_judgments.md",
			mechanism: []string{
				"### Report and record shape",
				"A public report contains `File: <key>`",
				"Design missions consume only the immutable `code:<file>` records",
			},
			judging: []string{
				"## File associations",
				"### Evidence-file roles and association display",
				"## Required tasks",
				"a public observation is never re-authored as a design finding",
				"## Judgment and conclusion rules",
			},
		},
		{
			// The validate checks, the extraction re-verification criteria, and
			// Check result grading judge; the report skeleton, Body format, and
			// cache-writing mechanics do not.
			document: "unit_validate_checklist.md",
			mechanism: []string{
				"{gate}@{target} · {mode} · {layer}",
				"`gate-finalize` creates `docs/specs/meta/validation/unit/{name}/` as needed",
				"## Unified Report Skeleton",
				"## Per-object catalog (unit validate)",
				"The tool derives and records a **per-object catalog**",
				"## Body format (validate)",
				"One line per check, numbered as in this file:",
				"**Multi-finding enumeration:**",
				"**Object attribution lines:**",
				"**Subagent permissions:**",
			},
			judging: []string{
				"## Finding severity ownership",
				"Each finding's `[{severity}]` is assigned by the session that raises the finding.",
				"## Check result grading (validate)",
				"`WARNING` on a check line means the check raised only non-blocking material",
				"The merged entry's severity is the highest among its violated rules",
				"A PASS with no reference means the check did not run",
				"## Check 1 — Structural integrity",
				"## Check 5 — Acceptance coverage & correctness",
				"## Target-layer applicability",
				"### Sub-check 5h — Promise block semantics",
				"## Check 10 — Clarity",
				"### Severity handling",
				"never count toward `Result` or `Blocking promote`",
				"never reject the synthesis at `gate-finalize`",
				"## Extraction re-verification (Check 2 Step 1, Check 5)",
				"a quote that does not establish the claimed relationship",
			},
		},
		{
			// Check result grading (rule validate) carries the rule
			// grading/counting rules and stays in the fingerprint; Body format
			// and the report skeleton do not.
			document: "rule_validate_checklist.md",
			mechanism: []string{
				"{gate}@{target} · {mode} · {layer}",
				"the coverage run writes `docs/specs/meta/validation/rule/{id}/validate_result.md`",
				"## Unified Report Skeleton",
				"## Body format (rule validate)",
				"1. Frontmatter completeness: PASS | FAIL — reason",
				"Rule validate findings are always listed flat",
				"**Subagent permissions:**",
			},
			judging: []string{
				"## Finding severity ownership",
				"Each finding's `[{severity}]` is assigned by the session that raises the finding.",
				"## Check result grading (rule validate)",
				"rule validate grades findings P0/P1 only",
				"WARNING findings (Check 4 / Check 6 step 3)",
				"### Check 1 — Frontmatter Completeness",
				"### Check 6 — Rule Body Quality",
				"## Severity handling",
				"## Target-layer applicability",
			},
		},
		{
			// Unit validate's promise standard. Check 5h applies its
			// granularity and contract-block rules; the promise-state and
			// validation-command mechanics are non-judging.
			document: "core/promise_model.md",
			mechanism: []string{
				"## Promise state record",
				"promise_state_<layer>.yaml",
				"## Validation command",
				"specflowctl validate promise-model",
			},
			judging: []string{
				"## Deployed Format",
				"A unit without `## Promises` is rejected",
				"## Contract blocks",
				"## Granularity",
				"## Done",
				"### Fields",
				"Too coarse: a promise bundling several endpoints",
			},
		},
		{
			// The spec-format contract the validate and verify checks apply.
			// Workflow, lifecycle, example, and display sections are non-judging;
			// every judging rule stays in the fingerprint.
			document: "spec_writing_guide.md",
			mechanism: []string{
				"## Guide Scope",
				"## Design Review Before Writeback",
				"continue_discussion",
				"### Spec-First Planning and Execution Lifecycle",
				"Spec Impact Assessment",
				"### Evidence Record Operations",
				"Always use `specflowctl fork`",
				"### 14.5 Association display",
				"### 6.1 Rule Creation",
			},
			judging: []string{
				"## Promise Model (deployed format)",
				"A unit without `## Promises` is rejected",
				"## 4. Unit Dependencies",
				"## 9. Authoring Baseline",
				"### Reader Contract",
				"### Acceptance Item Granularity",
				"## 13. Section Regions",
				"## 14. Abstraction Boundaries and Anti-Hardcoding Guidelines (The Truth Ownership Framework)",
				"validate Check 1 fails the spec on it",
				"### Cleanup obligation (behavior retirement)",
				"an item left behind is the orphan state",
			},
		},
	}
	for _, c := range cases {
		data, err := os.ReadFile(filepath.Join(framework, c.document))
		if err != nil {
			t.Fatal(err)
		}
		criteria, err := protocolJudgingText(string(data), c.document)
		if err != nil {
			t.Fatal(err)
		}
		for _, text := range c.mechanism {
			if strings.Contains(criteria, text) {
				t.Errorf("%s: mechanism text %q is inside the fingerprint", c.document, text)
			}
		}
		for _, text := range c.judging {
			if !strings.Contains(criteria, text) {
				t.Errorf("%s: judging text %q left the fingerprint", c.document, text)
			}
		}
	}
}

// TestProtocolBindsEachGateToItsOwnStandard pins the binding: each gate's
// standard covers the documents its own reviewer reads, and no other gate's, so
// changing one checklist invalidates only the conclusions judged by it.
func TestProtocolBindsEachGateToItsOwnStandard(t *testing.T) {
	root := sourceRepoRoot(t)

	want := map[standardKey][]string{
		{gate: "verify", targetKind: "unit"}:   {"unit_verify_checklist.md", "shared_judgments.md", "verification_scope.md", "severity_policy.md", "spec_writing_guide.md"},
		{gate: "validate", targetKind: "unit"}: {"unit_validate_checklist.md", "verification_scope.md", "severity_policy.md", "spec_writing_guide.md", "core/promise_model.md"},
		{gate: "validate", targetKind: "rule"}: {"rule_validate_checklist.md", "verification_scope.md", "severity_policy.md", "spec_writing_guide.md"},
	}
	if len(protocolStandards) != len(want) {
		t.Fatalf("declared standards = %d, want %d", len(protocolStandards), len(want))
	}
	for key, documents := range want {
		got := protocolStandards[key]
		if strings.Join(got, ",") != strings.Join(documents, ",") {
			t.Errorf("%s/%s documents = %v, want %v", key.gate, key.targetKind, got, documents)
		}
		for _, document := range got {
			if _, declared := protocolSectionDeclarations[document]; !declared {
				t.Errorf("%s/%s lists %s with no declared section classification", key.gate, key.targetKind, document)
			}
		}
	}

	verify := MustProtocol(root, "verify", "unit")
	unitValidate := MustProtocol(root, "validate", "unit")
	ruleValidate := MustProtocol(root, "validate", "rule")
	if verify == unitValidate || verify == ruleValidate || unitValidate == ruleValidate {
		t.Fatal("two gate standards share one fingerprint")
	}
}

// copyProtocolDocsRoot materializes a temporary deployed layout containing the
// real protocol documents, so tests can edit sections and compare fingerprints
// without touching the source repository's working tree.
func copyProtocolDocsRoot(t *testing.T) string {
	t.Helper()
	source := sourceRepoRoot(t)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "tooling"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "tooling", "manifest.tsv"), []byte("fixture"), 0644); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, key := range sortedStandardKeys() {
		for _, document := range protocolStandards[key] {
			if seen[document] {
				continue
			}
			seen[document] = true
			data, err := os.ReadFile(filepath.Join(source, "framework", filepath.FromSlash(document)))
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(root, "framework", filepath.FromSlash(document))
			if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, data, 0644); err != nil {
				t.Fatal(err)
			}
		}
	}
	return root
}

// protocolFingerprintSnapshot captures every standard fingerprint a deployed
// project computes for the protocol documents.
func protocolFingerprintSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	groups := []struct {
		name   string
		checks []string
	}{
		{"unit-validate-group:document", []string{"1", "10"}},
		{"unit-validate-group:design", []string{"2", "3", "4"}},
		{"unit-validate-group:acceptance", []string{"5"}},
		{"unit-validate-group:external", []string{"6", "7", "8", "9"}},
	}
	for _, group := range groups {
		fingerprint, err := UnitValidateGroupFingerprint(root, group.checks)
		if err != nil {
			t.Fatalf("%s: %v", group.name, err)
		}
		out[group.name] = fingerprint
	}
	for _, pair := range []struct{ gate, target string }{
		{"validate", "unit"},
		{"validate", "rule"},
		{"verify", "unit"},
	} {
		fingerprint, err := Protocol(root, pair.gate, pair.target)
		if err != nil {
			t.Fatalf("protocol %s/%s: %v", pair.gate, pair.target, err)
		}
		out["protocol:"+pair.gate+"/"+pair.target] = fingerprint
	}
	for _, kind := range VerifySessionKinds {
		fingerprint, err := VerifySessionFingerprint(root, kind)
		if err != nil {
			t.Fatalf("verify session %s: %v", kind, err)
		}
		out["verify:"+kind] = fingerprint
	}
	return out
}

// insertAfterSectionHeading inserts one line directly below the exact heading
// line and returns a restore function.
func insertAfterSectionHeading(t *testing.T, path, heading, text string) func() {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(data), "\n")
	match := -1
	for i, line := range lines {
		if line != heading {
			continue
		}
		if match >= 0 {
			t.Fatalf("%s: heading %q matches more than once", path, heading)
		}
		match = i
	}
	if match < 0 {
		t.Fatalf("%s: heading %q not found", path, heading)
	}
	edited := make([]string, 0, len(lines)+2)
	edited = append(edited, lines[:match+1]...)
	edited = append(edited, "", text)
	edited = append(edited, lines[match+1:]...)
	if err := os.WriteFile(path, []byte(strings.Join(edited, "\n")), 0644); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := os.WriteFile(path, data, 0644); err != nil {
			t.Fatal(err)
		}
	}
}

func assertFingerprintsEqual(t *testing.T, before, after map[string]string) {
	t.Helper()
	for key, want := range before {
		if got := after[key]; got != want {
			t.Errorf("%s fingerprint moved after a mechanism-only edit: %s -> %s", key, want, got)
		}
	}
}

// TestProtocolMechanismEditsKeepFingerprints covers issue #129: edits confined
// to report, contract, or process sections (including the headings changed by
// 2d42027 and 922e099) must leave every judging standard fingerprint unchanged.
func TestProtocolMechanismEditsKeepFingerprints(t *testing.T) {
	root := copyProtocolDocsRoot(t)
	before := protocolFingerprintSnapshot(t, root)
	cases := []struct{ doc, heading string }{
		{"verification_scope.md", "### Durable acceptance and replanning"},
		{"verification_scope.md", "### Session report contract"},
		{"verification_scope.md", "## Delta Runs"},
		{"verification_scope.md", "## Output Format"},
		{"unit_validate_checklist.md", "## Unified Report Skeleton"},
		{"unit_validate_checklist.md", "## Per-object catalog (unit validate)"},
		{"unit_verify_checklist.md", "## Unified Report Skeleton"},
		{"unit_verify_checklist.md", "### Body format (verify)"},
		{"unit_verify_checklist.md", "### Run Orientation and Session Plumbing"},
		{"rule_validate_checklist.md", "## Unified Report Skeleton"},
		{"rule_validate_checklist.md", "## Mode Selection"},
		{"unit_validate_checklist.md", "## Body format (validate)"},
		{"rule_validate_checklist.md", "## Body format (rule validate)"},
		{"spec_writing_guide.md", "## Guide Scope"},
		{"spec_writing_guide.md", "## Design Review Before Writeback"},
		{"spec_writing_guide.md", "### Spec-First Planning and Execution Lifecycle"},
		{"spec_writing_guide.md", "### Evidence Record Operations"},
		{"spec_writing_guide.md", "### 14.5 Association display"},
		{"spec_writing_guide.md", "#### Example"},
		{"core/promise_model.md", "## Promise state record"},
		{"core/promise_model.md", "## Validation command"},
		{"shared_judgments.md", "### Association display"},
		{"shared_judgments.md", "### Report and record shape"},
		{"severity_policy.md", "### 5.1 Report Finding Block"},
	}
	for _, tc := range cases {
		t.Run(tc.doc+"/"+tc.heading, func(t *testing.T) {
			path := filepath.Join(root, "framework", filepath.FromSlash(tc.doc))
			restore := insertAfterSectionHeading(t, path, tc.heading, "Edited report or mechanism text.")
			defer restore()
			after := protocolFingerprintSnapshot(t, root)
			assertFingerprintsEqual(t, before, after)
		})
	}
}

// TestProtocolJudgingEditsChangeFingerprints proves the completed mechanism
// boundary did not exclude judging text: editing a check or a judging section
// still moves the affected standard.
func TestProtocolJudgingEditsChangeFingerprints(t *testing.T) {
	t.Run("unit validate check edit moves only its group", func(t *testing.T) {
		root := copyProtocolDocsRoot(t)
		before := protocolFingerprintSnapshot(t, root)
		path := filepath.Join(root, "framework", "unit_validate_checklist.md")
		restore := insertAfterSectionHeading(t, path, "## Check 1 — Structural integrity", "Edited judging text.")
		defer restore()
		after := protocolFingerprintSnapshot(t, root)
		changed := map[string]bool{
			"unit-validate-group:document": true,
			"protocol:validate/unit":       true,
		}
		for key, want := range before {
			if (after[key] != want) != changed[key] {
				t.Errorf("%s: changed = %v, want %v", key, after[key] != want, changed[key])
			}
		}
	})
	t.Run("shared judging text moves every gate that reads it", func(t *testing.T) {
		root := copyProtocolDocsRoot(t)
		before := protocolFingerprintSnapshot(t, root)
		path := filepath.Join(root, "framework", "verification_scope.md")
		restore := insertAfterSectionHeading(t, path, "## Coverage Model", "Edited judging text.")
		defer restore()
		after := protocolFingerprintSnapshot(t, root)
		for key, want := range before {
			if after[key] == want {
				t.Errorf("%s fingerprint did not move after a judging edit", key)
			}
		}
	})
	t.Run("finding severity ownership stays judged", func(t *testing.T) {
		root := copyProtocolDocsRoot(t)
		before := protocolFingerprintSnapshot(t, root)
		path := filepath.Join(root, "framework", "unit_validate_checklist.md")
		restore := insertAfterSectionHeading(t, path, "## Finding severity ownership", "Edited severity ownership rule.")
		defer restore()
		after := protocolFingerprintSnapshot(t, root)
		for _, key := range []string{
			"unit-validate-group:document",
			"unit-validate-group:design",
			"unit-validate-group:acceptance",
			"unit-validate-group:external",
			"protocol:validate/unit",
		} {
			if after[key] == before[key] {
				t.Errorf("%s fingerprint did not move after an ownership/severity edit", key)
			}
		}
		if after["protocol:validate/rule"] != before["protocol:validate/rule"] {
			t.Error("editing unit validate's severity ownership moved the rule validate standard")
		}
	})
	t.Run("unit validate check result grading stays judged", func(t *testing.T) {
		root := copyProtocolDocsRoot(t)
		before := protocolFingerprintSnapshot(t, root)
		path := filepath.Join(root, "framework", "unit_validate_checklist.md")
		restore := insertAfterSectionHeading(t, path, "## Check result grading (validate)", "Edited check result grading text.")
		defer restore()
		after := protocolFingerprintSnapshot(t, root)
		changed := map[string]bool{
			"unit-validate-group:document":   true,
			"unit-validate-group:design":     true,
			"unit-validate-group:acceptance": true,
			"unit-validate-group:external":   true,
			"protocol:validate/unit":         true,
		}
		for key, want := range before {
			if (after[key] != want) != changed[key] {
				t.Errorf("%s: changed = %v, want %v", key, after[key] != want, changed[key])
			}
		}
	})
	t.Run("rule validate check result grading stays judged", func(t *testing.T) {
		root := copyProtocolDocsRoot(t)
		before := protocolFingerprintSnapshot(t, root)
		path := filepath.Join(root, "framework", "rule_validate_checklist.md")
		restore := insertAfterSectionHeading(t, path, "## Check result grading (rule validate)", "Edited check result grading text.")
		defer restore()
		after := protocolFingerprintSnapshot(t, root)
		for key, want := range before {
			if (after[key] != want) != (key == "protocol:validate/rule") {
				t.Errorf("%s: changed = %v, want %v", key, after[key] != want, key == "protocol:validate/rule")
			}
		}
	})
	t.Run("shared spec guide edit moves every gate", func(t *testing.T) {
		root := copyProtocolDocsRoot(t)
		before := protocolFingerprintSnapshot(t, root)
		path := filepath.Join(root, "framework", "spec_writing_guide.md")
		restore := insertAfterSectionHeading(t, path, "### Reader Contract", "Edited shared guide judging text.")
		defer restore()
		after := protocolFingerprintSnapshot(t, root)
		for key, want := range before {
			if after[key] == want {
				t.Errorf("%s fingerprint did not move after a shared guide edit", key)
			}
		}
	})
	t.Run("cleanup obligation stays judged", func(t *testing.T) {
		root := copyProtocolDocsRoot(t)
		before := protocolFingerprintSnapshot(t, root)
		path := filepath.Join(root, "framework", "spec_writing_guide.md")
		restore := insertAfterSectionHeading(t, path, "### Cleanup obligation (behavior retirement)", "Edited cleanup obligation text.")
		defer restore()
		after := protocolFingerprintSnapshot(t, root)
		for key, want := range before {
			if after[key] == want {
				t.Errorf("%s fingerprint did not move after a cleanup-obligation edit", key)
			}
		}
	})
	t.Run("promise model edit moves only unit validate", func(t *testing.T) {
		root := copyProtocolDocsRoot(t)
		before := protocolFingerprintSnapshot(t, root)
		path := filepath.Join(root, "framework", "core", "promise_model.md")
		restore := insertAfterSectionHeading(t, path, "## Granularity", "Edited promise granularity rule.")
		defer restore()
		after := protocolFingerprintSnapshot(t, root)
		for key, want := range before {
			changed := strings.HasPrefix(key, "unit-validate-group:") || key == "protocol:validate/unit"
			if (after[key] != want) != changed {
				t.Errorf("%s: changed = %v, want %v", key, after[key] != want, changed)
			}
		}
	})
}

// TestProtocolReportSkeletonAtomHeadingsAreMechanism keeps the shared report
// skeleton from silently adding report-only headings to the judging
// fingerprint: every heading the atom injects must be excluded in each of its
// target checklists.
func TestProtocolReportSkeletonAtomHeadingsAreMechanism(t *testing.T) {
	root := sourceRepoRoot(t)
	atom, err := os.ReadFile(filepath.Join(root, "framework", "_atoms", "misc", "report_skeleton.md"))
	if err != nil {
		t.Fatal(err)
	}
	atomHeadings := map[string]bool{}
	for _, section := range documentSections(strings.Split(string(atom), "\n")) {
		atomHeadings[section.text] = true
	}
	if len(atomHeadings) == 0 {
		t.Fatal("report skeleton atom declares no headings")
	}
	for _, document := range []string{
		"unit_validate_checklist.md",
		"unit_verify_checklist.md",
		"rule_validate_checklist.md",
	} {
		data, err := os.ReadFile(filepath.Join(root, "framework", document))
		if err != nil {
			t.Fatal(err)
		}
		criteria, err := protocolJudgingText(string(data), document)
		if err != nil {
			t.Fatal(err)
		}
		for _, section := range documentSections(strings.Split(criteria, "\n")) {
			if atomHeadings[section.text] {
				t.Errorf("%s: report skeleton heading %q is still inside the judging fingerprint", document, section.text)
			}
		}
	}
}

func TestProtocolPresentationSectionsDoNotMoveFingerprints(t *testing.T) {
	source := sourceRepoRoot(t)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "tooling"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "tooling/manifest.tsv"), []byte("fixture"), 0644); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, gate := range []string{"validate", "verify"} {
		for _, name := range ProtocolDocuments(gate, "unit") {
			if seen[name] {
				continue
			}
			seen[name] = true
			data, err := os.ReadFile(filepath.Join(source, "framework", filepath.FromSlash(name)))
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(root, "framework", filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, data, 0644); err != nil {
				t.Fatal(err)
			}
		}
	}
	appendUnderHeading := func(doc, heading, text string) {
		t.Helper()
		path := filepath.Join(root, "framework", doc)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		content := string(data)
		idx := strings.Index(content, heading)
		if idx < 0 {
			t.Fatalf("heading %q not found in %s", heading, doc)
		}
		at := idx + strings.IndexByte(content[idx:], '\n')
		edited := content[:at] + "\n\n" + text + content[at:]
		if err := os.WriteFile(path, []byte(edited), 0644); err != nil {
			t.Fatal(err)
		}
	}
	validateBefore, err := UnitValidateGroupFingerprint(root, []string{"1", "10"})
	if err != nil {
		t.Fatal(err)
	}
	appendUnderHeading("unit_validate_checklist.md", "## Present Findings", "Presentation wording changed: decision group becomes individual group.")
	validateAfter, err := UnitValidateGroupFingerprint(root, []string{"1", "10"})
	if err != nil {
		t.Fatal(err)
	}
	if validateBefore != validateAfter {
		t.Fatal("a Present Findings presentation edit must not move the validate standard fingerprint")
	}
	appendUnderHeading("unit_validate_checklist.md", "### Severity handling", "A new grading rule.")
	validateRuleChanged, err := UnitValidateGroupFingerprint(root, []string{"1", "10"})
	if err != nil {
		t.Fatal(err)
	}
	if validateAfter == validateRuleChanged {
		t.Fatal("a Severity handling edit must move the validate standard fingerprint")
	}
	verifyBefore, err := VerifySessionFingerprint(root, ProtocolSessionItem)
	if err != nil {
		t.Fatal(err)
	}
	appendUnderHeading("unit_verify_checklist.md", "### Summary format", "Presentation wording changed: decision group becomes individual group.")
	verifyPresentation, err := VerifySessionFingerprint(root, ProtocolSessionItem)
	if err != nil {
		t.Fatal(err)
	}
	if verifyBefore != verifyPresentation {
		t.Fatal("a Summary format presentation edit must not move the item session fingerprint")
	}
	appendUnderHeading("unit_verify_checklist.md", "### Final synthesis (only when relationships are assigned, blocking P0/P1 findings exist, or the final-synthesis standard moved)", "A new synthesis grading rule.")
	verifyJudging, err := VerifySessionFingerprint(root, ProtocolSessionItem)
	if err != nil {
		t.Fatal(err)
	}
	if verifyPresentation == verifyJudging {
		t.Fatal("a Final synthesis grading edit must move the item session fingerprint")
	}
}
