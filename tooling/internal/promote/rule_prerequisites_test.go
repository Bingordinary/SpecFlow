package promote

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specpaths"
)

func writePrerequisiteFile(t *testing.T, root, ref, content string) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(ref))
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestUnitRulePrerequisitesPublication(t *testing.T) {
	stable := "---\nrule_id: b_rule_http\nrule_scope: bound\n---\n## Clauses\nclauses:\n  - id: behavior\n    applies_when: All operations\n    constraint: Use HTTPS.\n"
	for _, tc := range []struct {
		name      string
		stable    string
		candidate string
		block     bool
	}{
		{"missing", "", "", true},
		{"candidate only", "", stable, true},
		{"stable only", stable, "", false},
		{"identical", stable, stable, false},
		{"normalized identical", stable, strings.ReplaceAll(strings.TrimSuffix(stable, "\n"), "\n", "\r\n"), false},
		{"constraint changed", stable, strings.ReplaceAll(stable, "HTTPS", "HTTP"), true},
		{"wording only", stable, strings.ReplaceAll(stable, "Use HTTPS.", "Always use HTTPS."), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writePromotableUnit(t, root, "consumer", "b_rule_http")
			writeVerifyCache(t, root, "consumer")
			if tc.stable != "" {
				writePrerequisiteFile(t, root, specpaths.RuleStableFileRef("b_rule_http"), tc.stable)
			}
			if tc.candidate != "" {
				writePrerequisiteFile(t, root, specpaths.RuleCandidateFileRef("b_rule_http"), tc.candidate)
			}
			report, err := CheckUnitRulePrerequisites(root, "consumer")
			if err != nil {
				t.Fatal(err)
			}
			if (len(report.Blockers) > 0) != tc.block {
				t.Fatalf("unexpected publication result: %+v", report)
			}
			if tc.block {
				before := prerequisiteFiles(t, root)
				result := Promote(root, "consumer", false)
				if result.Passed || !strings.Contains(strings.Join(result.Issues, " "), "b_rule_http") {
					t.Fatalf("direct promote must reject unpublished rules: %+v", result)
				}
				if after := prerequisiteFiles(t, root); !reflect.DeepEqual(before, after) {
					t.Fatal("rejected promote changed files")
				}
			} else if result := Promote(root, "consumer", false); !result.Passed {
				t.Fatalf("published rule should allow promote: %+v", result)
			}
		})
	}
}

func globalRuleText(id, constraint string) string {
	return "---\nrule_id: " + id + "\nrule_scope: global\n---\n## Clauses\nclauses:\n  - id: behavior\n    applies_when: All operations\n    constraint: " + constraint + "\n"
}

func TestUnitRulePrerequisitesGlobalsAndDirectBindings(t *testing.T) {
	root := t.TempDir()
	writePromotableUnit(t, root, "consumer", "[b_rule_z, b_rule_a, b_rule_z]")
	writePromotableUnit(t, root, "dependency", "b_rule_indirect")
	writePrerequisiteFile(t, root, specpaths.StableUnitSpecFileRef("consumer"), "---\nid: consumer\nrule_refs: b_rule_dropped\n---\n")
	for _, id := range []string{"b_rule_z", "b_rule_a", "b_rule_indirect", "b_rule_dropped"} {
		writePrerequisiteFile(t, root, specpaths.RuleCandidateFileRef(id), "new constraint\n")
	}
	// An unreadable unrelated bound candidate is not a discovery input.
	if err := os.MkdirAll(filepath.Join(root, specpaths.RuleCandidateFileRef("b_rule_unrelated")), 0755); err != nil {
		t.Fatal(err)
	}
	writePrerequisiteFile(t, root, specpaths.RuleCandidateFileRef("g_rule_new"), globalRuleText("g_rule_new", "New global."))
	writePrerequisiteFile(t, root, specpaths.RuleCandidateFileRef("g_rule_changed"), globalRuleText("g_rule_changed", "New global."))
	writePrerequisiteFile(t, root, specpaths.RuleStableFileRef("g_rule_changed"), globalRuleText("g_rule_changed", "Old global."))
	writePrerequisiteFile(t, root, specpaths.RuleCandidateFileRef("g_rule_identical"), strings.ReplaceAll(globalRuleText("g_rule_identical", "Same global."), "\n", "\r\n"))
	writePrerequisiteFile(t, root, specpaths.RuleStableFileRef("g_rule_identical"), globalRuleText("g_rule_identical", "Same global."))
	report, err := CheckUnitRulePrerequisites(root, "consumer")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"b_rule_a", "b_rule_z", "g_rule_changed", "g_rule_new"}
	if len(report.Blockers) != len(want) {
		t.Fatalf("expected direct bindings and unpublished/changed globals, got %+v", report)
	}
	for i, id := range want {
		if report.Blockers[i].RuleID != id {
			t.Fatalf("blockers = %+v, want order %v", report.Blockers, want)
		}
	}
}

func TestUnitRulePrerequisitesGlobalNeedsStable(t *testing.T) {
	root := t.TempDir()
	writePromotableUnit(t, root, "consumer", "none")
	writePrerequisiteFile(t, root, specpaths.RuleCandidateFileRef("g_rule_new"), globalRuleText("g_rule_new", "New global."))
	report, err := CheckUnitRulePrerequisites(root, "consumer")
	if err != nil || len(report.Blockers) != 1 || report.Blockers[0].RuleID != "g_rule_new" {
		t.Fatalf("candidate-only global needs stable: %+v, %v", report, err)
	}
	writePrerequisiteFile(t, root, specpaths.RuleStableFileRef("g_rule_new"), globalRuleText("g_rule_new", "New global."))
	report, err = CheckUnitRulePrerequisites(root, "consumer")
	if err != nil || len(report.Blockers) != 0 {
		t.Fatalf("published identical global must allow promote: %+v, %v", report, err)
	}
	writePrerequisiteFile(t, root, specpaths.RuleCandidateFileRef("g_rule_new"), globalRuleText("g_rule_new", "Changed global."))
	report, err = CheckUnitRulePrerequisites(root, "consumer")
	if err != nil || len(report.Blockers) != 1 || !strings.Contains(report.Blockers[0].Reason, "candidate content differs from stable") {
		t.Fatalf("changed global must block like a bound rule: %+v, %v", report, err)
	}
}

func TestUnitRulePrerequisitesReadErrors(t *testing.T) {
	for _, ref := range []string{
		specpaths.RuleCandidateFileRef("b_rule_http"),
		specpaths.RuleStableFileRef("b_rule_http"),
		specpaths.RuleCandidateFileRef("g_rule_draft"),
		specpaths.RuleStableFileRef("g_rule_draft"),
		specpaths.RuleCandidateDir,
	} {
		t.Run(ref, func(t *testing.T) {
			root := t.TempDir()
			writePromotableUnit(t, root, "consumer", "b_rule_http")
			if ref != specpaths.RuleCandidateDir {
				writePrerequisiteFile(t, root, specpaths.RuleStableFileRef("b_rule_http"), "published bound\n")
				writePrerequisiteFile(t, root, specpaths.RuleCandidateFileRef("g_rule_draft"), "global draft\n")
			}
			path := filepath.Join(root, filepath.FromSlash(ref))
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if ref == specpaths.RuleCandidateDir {
				writePrerequisiteFile(t, root, ref, "not a directory")
			} else if err := os.MkdirAll(path, 0755); err != nil {
				t.Fatal(err)
			}
			before := prerequisiteFiles(t, root)
			_, err := CheckUnitRulePrerequisites(root, "consumer")
			if err == nil || !strings.Contains(err.Error(), path) {
				t.Fatalf("expected error naming %s, got %v", path, err)
			}
			if result := Promote(root, "consumer", false); result.Passed {
				t.Fatal("direct promote must stop on read errors")
			}
			if after := prerequisiteFiles(t, root); !reflect.DeepEqual(before, after) {
				t.Fatal("read error changed files")
			}
		})
	}
}

func TestRulePublicationBlockerReturnsBeforeEvidenceStaging(t *testing.T) {
	root := t.TempDir()
	writeCandidateUnit(t, root, "consumer")
	writePromotableUnit(t, root, "consumer", "b_rule_unpublished")
	writeVerifyCache(t, root, "consumer")
	writePrerequisiteFile(t, root, specpaths.RuleCandidateFileRef("b_rule_unpublished"), "unpublished constraint\n")
	before := prerequisiteFiles(t, root)
	if result := Promote(root, "consumer", false); result.Passed {
		t.Fatal("unpublished rule did not block direct promote")
	}
	if after := prerequisiteFiles(t, root); !reflect.DeepEqual(before, after) {
		t.Fatal("blocked direct promote staged evidence files")
	}
	if _, err := os.Stat(filepath.Join(root, specpaths.StableDir)); !os.IsNotExist(err) {
		t.Fatalf("blocked direct promote created the stable directory: %v", err)
	}
}

func prerequisiteFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	if err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			files[path] = string(data)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return files
}

func writePromotableUnit(t *testing.T, repoRoot, unit, ruleRefs string) {
	t.Helper()
	candDir := filepath.Join(repoRoot, "docs/specs/units/candidate")
	if err := os.MkdirAll(candDir, 0755); err != nil {
		t.Fatal(err)
	}
	spec := "---\nid: " + unit + "\nrule_refs: " + ruleRefs + "\n---\n\n# " + unit + "\n\n" +
		"## Design Narrative\n### Narrative\n\nProse.\n\n" +
		"## Promises\n\npromises:\n  - id: " + unit + ".core\n    summary: Core contract.\n    source: [Narrative]\n    contract: {invariants: [core]}\n\n" +
		"## Acceptance Items\n\nacceptance_item_set:\n" +
		"  - id: " + unit + ".core\n" +
		"    promise: " + unit + ".core\n" +
		"    source: [Narrative]\n" +
		"    description: Given a caller, When the behavior runs, Then it is accepted.\n" +
		"    verification_type: testable\n" +
		"    verification_surface: internal/demo\n" +
		"    implementation_surface: internal/demo\n" +
		"    verification_method: Go test\n" +
		"    pass_condition: passes.\n" +
		"    runnable: yes\n"
	if err := os.WriteFile(filepath.Join(candDir, "unit_"+unit+".md"), []byte(spec), 0644); err != nil {
		t.Fatal(err)
	}
}
