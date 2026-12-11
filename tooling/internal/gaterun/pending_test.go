package gaterun

import (
	"encoding/json"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validationcache"
)

func TestBlockingDecisionFindingsOnlyBlocksP0P1(t *testing.T) {
	state := JudgmentBaseline{Findings: []Finding{
		{ID: "p1-decision", Severity: "P1", Resolution: "needs_decision"},
		{ID: "p0-decision", Severity: "P0", Resolution: "needs_decision"},
		{ID: "p2-decision", Severity: "P2", Resolution: "needs_decision"},
		{ID: "p1-actionable", Severity: "P1", Resolution: "actionable"},
	}}
	data, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	got, err := BlockingDecisionFindings(&validationcache.GateBaseline{Judgments: string(data)})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != "p0-decision" || got[1].ID != "p1-decision" {
		t.Fatalf("blocking decision findings = %+v, want exactly the P0/P1 needs_decision findings", got)
	}
}

func TestExplicitRerunKey(t *testing.T) {
	validateRun := &Run{
		Gate:       GateValidate,
		TargetKind: TargetKindUnit,
		Coverage: []CoverageKey{
			{Key: "design", Kind: SessionKindChecks},
			{Key: "acceptance", Kind: SessionKindChecks},
		},
		RerunKeys: []string{"4"},
	}
	if !explicitRerunKey(validateRun, CoverageKey{Key: "design", Kind: SessionKindChecks}) {
		t.Fatal("a --rerun check must force its whole coverage group")
	}
	if explicitRerunKey(validateRun, CoverageKey{Key: "acceptance", Kind: SessionKindChecks}) {
		t.Fatal("a --rerun check must not force another group")
	}

	verifyRun := &Run{
		Gate:       GateVerify,
		TargetKind: TargetKindUnit,
		TargetName: "auth",
		Coverage:   []CoverageKey{{Key: "code:src/auth.go", Kind: SessionKindCode}},
		RerunKeys:  []string{"src/auth.go"},
	}
	if !explicitRerunKey(verifyRun, CoverageKey{Key: "code:src/auth.go", Kind: SessionKindCode}) {
		t.Fatal("a short --rerun spelling must resolve to its coverage key")
	}
}
