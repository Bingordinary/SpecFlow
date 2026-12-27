package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/gaterun"
)

// TestCrossNewFindingCarriesResolutionLabel pins that a new cross finding is
// a normal blocking finding and carries the same (actionable|needs_decision)
// label. Without the label a user-decision finding would lose its classification
// before recovery can re-judge and re-report it.
func TestCrossNewFindingCarriesResolutionLabel(t *testing.T) {
	root := createValidateRepo(t)
	grEnableMissionLayout(t, root)
	main := grWriteSpec(t, root, "auth")
	desc := main + ": Description"
	accept := main + ": Acceptance Items"
	front := main + ": frontmatter"

	runID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--relationships", "cross_unit_cohesion")
	grSubmitOK(t, root, runID, "document", grValidateReport([]string{"1", gaterun.ConsistencyCheck}, map[string][]string{
		"1":                  {front, desc},
		gaterun.ConsistencyCheck: {main + ": all"},
	}))
	grSubmitOK(t, root, runID, "design", grValidateReport([]string{"2", "3", "4"}, map[string][]string{
		"2": {desc},
		"3": {accept},
		"4": {desc},
	}))
	grSubmitOK(t, root, runID, "acceptance", grValidateReport([]string{"5"}, map[string][]string{
		"5": {accept},
	}))
	grSubmitOK(t, root, runID, "external", grDependenciesReport(map[string][]string{
		"6": {accept},
		"7": {desc},
		"8": {desc},
	}))

	findingID := grRunFindingID(runID, "cross", 1)
	report := fmt.Sprintf(`Cross item: cross_unit_cohesion = FAIL — the rule and the design intent disagree
Cross-check: 0/1 FAIL — the assigned relationship failed

[P0] %s:1 — the contract and the design intent conflict (needs_decision)
  problem: the relationship cannot be reconciled without a design choice
  evidence: "the rule requires TLS 1.2; the design requires TLS 1.3" — %s:1
  impact: the unit cannot satisfy both recorded statements
  decision: which contract is authoritative?
  options:
    - align the rule to TLS 1.3
    - align the design intent to TLS 1.2
Finding affects: %s = relationship:cross_unit_cohesion
Cross item finding: cross_unit_cohesion = %s
`, main, main, findingID, findingID)

	withoutLabel := strings.Replace(report, " (needs_decision)\n", "\n", 1)
	if _, err := grSubmit(t, root, runID, "cross", withoutLabel); err == nil || !strings.Contains(err.Error(), "carries no resolution label") {
		t.Fatalf("a cross new finding without a resolution label must be rejected, got %v", err)
	}

	grSubmitOK(t, root, runID, "cross", report)
	state, err := grLoadSessionState(root, mustLoadRun(t, root, runID), "cross")
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Result.Findings) == 0 || state.Result.Findings[0].Resolution != "needs_decision" {
		t.Fatalf("the cross finding lost its needs_decision resolution: %+v", state.Result.Findings)
	}

	grFinalizeOK(t, root, runID)
	out, err := freshRun(t, root, "--unit", "auth")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "awaiting user decision") {
		t.Fatalf("a needs_decision failure record must not report a tooling wait state, got:\n%s", out)
	}
	if !strings.Contains(out, "revalidate@auth (repair recovery from the failure record)") {
		t.Fatalf("expected the normal repair advice for a failure record, got:\n%s", out)
	}
}
