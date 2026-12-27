package specpaths

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidateTargetName(t *testing.T) {
	valid := []string{"auth", "user_auth", "unit-2", "A1"}
	for _, name := range valid {
		if err := ValidateTargetName("unit", name); err != nil {
			t.Fatalf("expected unit name %q to be valid, got %v", name, err)
		}
		if err := ValidateTargetName("rule", name); err != nil {
			t.Fatalf("expected rule id %q to be valid, got %v", name, err)
		}
	}

	invalid := []string{"", "..", "a/b", `a\b`, "../auth", "auth/../x", "with space", " lead", "-lead", ".dot", "a:b"}
	for _, name := range invalid {
		if err := ValidateTargetName("unit", name); err == nil {
			t.Fatalf("expected unit name %q to be rejected", name)
		}
		if err := ValidateTargetName("rule", name); err == nil {
			t.Fatalf("expected rule id %q to be rejected", name)
		}
	}

	if err := ValidateTargetName("other", "auth"); err == nil {
		t.Fatal("expected an unknown target kind to be rejected")
	}
}

func TestResolveRuleFileUsesCurrentLayer(t *testing.T) {
	repoRoot := t.TempDir()
	writeRule := func(t *testing.T, ref, content string) string {
		t.Helper()
		path := filepath.Join(repoRoot, filepath.FromSlash(ref))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return filepath.ToSlash(path)
	}

	writeRule(t, RuleStableFileRef("g_rule_http"), "stable global\n")
	globalCandidate := writeRule(t, RuleCandidateFileRef("g_rule_http"), "candidate global\n")
	if got := ResolveRuleFile(repoRoot, "g_rule_http"); got != globalCandidate {
		t.Fatalf("global rule resolved to %q, want candidate %q", got, globalCandidate)
	}

	globalDraft := writeRule(t, RuleCandidateFileRef("g_rule_draft"), "candidate-only global\n")
	if got := ResolveRuleFile(repoRoot, "g_rule_draft"); got != globalDraft {
		t.Fatalf("candidate-only global rule resolved to %q, want %q", got, globalDraft)
	}

	writeRule(t, RuleStableFileRef("b_rule_http"), "stable bound\n")
	boundCandidate := writeRule(t, RuleCandidateFileRef("b_rule_http"), "candidate bound\n")
	if got := ResolveRuleFile(repoRoot, "b_rule_http"); got != boundCandidate {
		t.Fatalf("bound rule resolved to %q, want candidate %q", got, boundCandidate)
	}
}

// LogicalUnitRefForPath is the inverse of the unit/evidence resolvers: a
// physical spec path must map to the one logical spelling the run's evidence
// carries, so a layer move cannot dangle it.
func TestLogicalUnitRefForPath(t *testing.T) {
	repoRoot := t.TempDir()
	write := func(t *testing.T, ref, content string) {
		t.Helper()
		path := filepath.Join(repoRoot, filepath.FromSlash(ref))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(t, "docs/specs/units/candidate/unit_dep.md", "---\nid: dep\nrule_refs: none\n---\n")
	write(t, "docs/specs/units/stable/unit_dep.md", "---\nid: dep\nrule_refs: none\n---\n")
	write(t, "docs/specs/units/candidate/evidence/unit_dep.md", "---\nunit: dep\n---\n\nProse.\n")

	ok := []struct{ path, want string }{
		{"docs/specs/units/candidate/unit_dep.md", "unit:dep"},
		{"docs/specs/units/stable/unit_dep.md", "unit:dep"},
		{"docs/specs/units/candidate/evidence/unit_dep.md", "unit:dep:evidence"},
		{"docs/specs/units/stable/evidence/unit_dep.md", "unit:dep:evidence"},
	}
	for _, tc := range ok {
		got, mapped := LogicalUnitRefForPath(repoRoot, tc.path)
		if !mapped || got != tc.want {
			t.Fatalf("LogicalUnitRefForPath(%q) = %q, %v; want %q, true", tc.path, got, mapped, tc.want)
		}
	}

	notMapped := []string{
		"",
		"src/dep.go",
		"docs/specs/units/other/unit_dep.md",
		"docs/specs/units/candidate/unit_.md",
		"docs/specs/units/candidate/unit_dep.txt",
		"docs/specs/units/candidate/evidence/unit_.md",
		"docs/specs/units/candidate/evidence/missing.md",
		"docs/specs/units/candidate/evidence/nested/unit_dep.md",
		"docs/specs/rules/candidate/b_rule_x.md",
	}
	for _, p := range notMapped {
		if got, mapped := LogicalUnitRefForPath(repoRoot, p); mapped {
			t.Fatalf("LogicalUnitRefForPath(%q) = %q, want no mapping", p, got)
		}
	}
}

func TestIsSpecDocumentPath(t *testing.T) {
	specPaths := []string{
		SpecRootDir,
		"docs/specs/units/stable/unit_agent.md",
		"docs/specs/units/candidate/evidence/unit_agent.md",
		"docs/specs/rules/stable/g_rule_scope.md",
		"docs/specs/meta/validation/unit/agent/verify_result.md",
	}
	for _, p := range specPaths {
		if !IsSpecDocumentPath(p) {
			t.Fatalf("expected %q to be a spec document path", p)
		}
	}

	codePaths := []string{
		"",
		"internal/demo/a.go",
		"docs/design.md",
		"docs/specs_extra/x.md",
		"framework/spec_writing_guide.md",
	}
	for _, p := range codePaths {
		if IsSpecDocumentPath(p) {
			t.Fatalf("expected %q not to be a spec document path", p)
		}
	}
}

func TestGlobalRuleIDs(t *testing.T) {
	repoRoot := t.TempDir()
	write := func(rel string) {
		t.Helper()
		path := filepath.Join(repoRoot, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("rule\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(RuleStableFileRef("g_rule_b"))
	write(RuleStableFileRef("g_rule_a"))
	write(RuleCandidateFileRef("g_rule_b"))
	write(RuleCandidateFileRef("g_rule_draft"))
	write(RuleStableFileRef("b_rule_bound"))
	write(RuleCandidateFileRef("b_rule_bound_draft"))
	write(RuleStableDir + "/notes.txt")

	ids, err := GlobalRuleIDs(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 3 || ids[0] != "g_rule_a" || ids[1] != "g_rule_b" || ids[2] != "g_rule_draft" {
		t.Fatalf("GlobalRuleIDs = %v, want [g_rule_a g_rule_b g_rule_draft]", ids)
	}

	empty, err := GlobalRuleIDs(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(empty) != 0 {
		t.Fatalf("missing rule directories must yield no ids, got %v", empty)
	}
}
