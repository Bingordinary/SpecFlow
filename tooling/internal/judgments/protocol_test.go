package judgments

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestProtocolExcludesDeclaredSectionSubtree(t *testing.T) {
	document := strings.Join([]string{
		"# Title",
		"",
		"## Judging",
		"",
		"A judgment stands.",
		"",
		"### Mechanism",
		"",
		"Runs are planned here.",
		"",
		"#### Nested",
		"",
		"Still mechanism.",
		"",
		"## Other judging",
		"",
		"Another judgment stands.",
		"",
	}, "\n")
	got, err := withoutMechanismSections(document, []string{"Mechanism"})
	if err != nil {
		t.Fatal(err)
	}
	for _, dropped := range []string{"Runs are planned here.", "Still mechanism.", "### Mechanism"} {
		if strings.Contains(got, dropped) {
			t.Fatalf("mechanism content %q survived", dropped)
		}
	}
	for _, kept := range []string{"A judgment stands.", "Another judgment stands.", "## Judging", "## Other judging"} {
		if !strings.Contains(got, kept) {
			t.Fatalf("judging content %q was dropped", kept)
		}
	}
}

func TestProtocolRejectsUnresolvableMechanismSections(t *testing.T) {
	document := "# Title\n\n## Judging\n\nA judgment stands.\n\n## Mechanism\n\nRuns are planned here.\n"
	if _, err := withoutMechanismSections(document, []string{"Absent"}); err == nil {
		t.Fatal("a mechanism section that does not exist was accepted")
	}
	if _, err := withoutMechanismSections(document, []string{"Mechanism", "Mechanism"}); err == nil {
		t.Fatal("a duplicated mechanism section was accepted")
	}
	if _, err := withoutMechanismSections(document, []string{"Title"}); err == nil {
		t.Fatal("excluding the whole document was accepted")
	}
}

func TestProtocolIgnoresFencedHeadings(t *testing.T) {
	document := "# Title\n\n## Mechanism\n\n```\n# not a heading\n```\n\n## Judging\n\nA judgment stands.\n"
	got, err := withoutMechanismSections(document, []string{"Mechanism"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "A judgment stands.") {
		t.Fatal("judging content was dropped with the fenced block")
	}
}

// sourceRepoRoot is the repository this package is developed in. Protocol
// resolves every declared mechanism section there, so a renamed heading fails
// here instead of silently widening the fingerprint.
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

// A named section is excluded with its whole subtree. A heading nested inside
// an excluded section but not itself declared would be pulled out of the
// fingerprint without ever being classified — the one failure direction that
// silently lets a changed judging standard reuse recorded conclusions.
func TestProtocolExcludedSectionsNestOnlyExcludedSections(t *testing.T) {
	root := sourceRepoRoot(t)
	documents := []string{}
	seen := map[string]bool{}
	for _, key := range sortedStandardKeys() {
		for _, document := range protocolStandards[key] {
			if seen[document] {
				continue
			}
			seen[document] = true
			documents = append(documents, document)
		}
	}
	sort.Strings(documents)
	for _, document := range documents {
		data, err := os.ReadFile(filepath.Join(root, "framework", document))
		if err != nil {
			t.Fatal(err)
		}
		sections := documentSections(strings.Split(string(data), "\n"))
		declared := map[string]bool{}
		for _, name := range mechanismSections[document] {
			declared[name] = true
		}
		for _, section := range sections {
			if !declared[section.text] {
				continue
			}
			for _, nested := range sections {
				if nested.line <= section.line || nested.line >= section.end {
					continue
				}
				if !declared[nested.text] {
					t.Errorf("%s: excluded section %q nests %q, which is neither declared nor judged", document, section.text, nested.text)
				}
			}
		}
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
			},
			judging: []string{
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
			},
			judging: []string{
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
			judging: []string{
				"## File associations",
				"### Evidence-file roles and association display",
				"## Required tasks",
				"## Judgment and conclusion rules",
			},
		},
		{
			// The validate checks and the extraction re-verification criteria
			// judge; the report skeleton and the cache-writing mechanics do not.
			// Body format (validate) mixes report format with grading rules, so
			// it stays in the fingerprint (§2.17 item 4).
			document: "unit_validate_checklist.md",
			mechanism: []string{
				"{gate}@{target} · {mode} · {layer}",
				"`gate-finalize` creates `docs/specs/meta/validation/unit/{name}/` as needed",
				"## Unified Report Skeleton",
				"## Per-object catalog (unit validate)",
				"The tool derives and records a **per-object catalog**",
			},
			judging: []string{
				"## Finding severity ownership",
				"Each finding's `[{severity}]` is assigned by the session that raises the finding.",
				"## Body format (validate)",
				"One line per check, numbered as in this file:",
				"`WARNING` on a check line means the check raised only non-blocking material",
				"The merged entry's severity is the highest among its violated rules",
				"A PASS with no reference means the check did not run",
				"## Check 1 — Structural integrity",
				"## Check 5 — Acceptance coverage & correctness",
				"## Target-layer applicability",
				"### Sub-check 5h — Promise block semantics",
				"## Check 10 — Clarity",
				"### Severity handling",
				"## Extraction re-verification (Check 2 Step 1, Check 5)",
				"a quote that does not establish the claimed relationship",
			},
		},
		{
			// Body format (rule validate) carries the rule grading/counting rules,
			// so it stays in the fingerprint (§2.17 item 4).
			document: "rule_validate_checklist.md",
			mechanism: []string{
				"{gate}@{target} · {mode} · {layer}",
				"the coverage run writes `docs/specs/meta/validation/rule/{id}/validate_result.md`",
				"## Unified Report Skeleton",
			},
			judging: []string{
				"## Finding severity ownership",
				"Each finding's `[{severity}]` is assigned by the session that raises the finding.",
				"## Body format (rule validate)",
				"1. Frontmatter completeness: PASS | FAIL — reason",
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
			// granularity and contract-block rules, so the whole document is
			// judging input; no section is declared as mechanism-only.
			document: "core/promise_model.md",
			judging: []string{
				"## Contract blocks",
				"## Granularity",
				"## Done",
				"### Fields",
				"Too coarse: a promise bundling several endpoints",
			},
		},
		{
			// The spec-format contract the validate and verify checks apply.
			// No section of it only describes how a run is planned, recorded,
			// parsed or terminated, so nothing is excluded and every judging
			// passage must survive (§2.17 items 1 and 4).
			document: "spec_writing_guide.md",
			judging: []string{
				"## 4. Unit Dependencies",
				"## 9. Authoring Baseline",
				"### Reader Contract",
				"### Acceptance Item Granularity",
				"## 13. Section Regions",
				"## 14. Abstraction Boundaries and Anti-Hardcoding Guidelines (The Truth Ownership Framework)",
				"validate Check 1 fails the spec on it",
			},
		},
	}
	for _, c := range cases {
		data, err := os.ReadFile(filepath.Join(framework, c.document))
		if err != nil {
			t.Fatal(err)
		}
		criteria, err := withoutMechanismSections(string(data), mechanismSections[c.document])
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
			if _, declared := mechanismSections[document]; !declared {
				t.Errorf("%s/%s lists %s with no declared mechanism sections", key.gate, key.targetKind, document)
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
		{"rule_validate_checklist.md", "## Unified Report Skeleton"},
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
	t.Run("unit validate body format grading stays judged", func(t *testing.T) {
		root := copyProtocolDocsRoot(t)
		before := protocolFingerprintSnapshot(t, root)
		path := filepath.Join(root, "framework", "unit_validate_checklist.md")
		restore := insertAfterSectionHeading(t, path, "## Body format (validate)", "Edited body format grading text.")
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
	t.Run("rule validate body format grading stays judged", func(t *testing.T) {
		root := copyProtocolDocsRoot(t)
		before := protocolFingerprintSnapshot(t, root)
		path := filepath.Join(root, "framework", "rule_validate_checklist.md")
		restore := insertAfterSectionHeading(t, path, "## Body format (rule validate)", "Edited body format grading text.")
		defer restore()
		after := protocolFingerprintSnapshot(t, root)
		for key, want := range before {
			if (after[key] != want) != (key == "protocol:validate/rule") {
				t.Errorf("%s: changed = %v, want %v", key, after[key] != want, key == "protocol:validate/rule")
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
		criteria, err := withoutMechanismSections(string(data), mechanismSections[document])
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
