package specvalidation

import (
	"strings"
	"testing"
)

func TestCheckFrontmatterRegionPurity(t *testing.T) {
	compliant := "---\nid: auth\n---\n\n# auth\n\n## Description\n\nProse.\n"
	if got := CheckFrontmatterRegionPurity(compliant); got.Status != Pass {
		t.Fatalf("compliant = %v, want PASS", got)
	}
	stray := "---\nid: auth\n---\n\nThis paragraph sits between the frontmatter and the first heading.\n\n# auth\n\n## Description\n\nProse.\n"
	got := CheckFrontmatterRegionPurity(stray)
	if got.Status != Fail {
		t.Fatalf("stray prose = %v, want FAIL", got)
	}
	if !strings.Contains(got.Details, "stray content") {
		t.Fatalf("details must name the defect, got: %s", got.Details)
	}
}
