package gaterun

import (
	"testing"
)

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
	if !explicitRerunKey(validateRun, CoverageKey{Key: "acceptance", Kind: SessionKindChecks}) {
		t.Fatal("a --rerun check must force its whole coverage group")
	}
	if explicitRerunKey(validateRun, CoverageKey{Key: "design", Kind: SessionKindChecks}) {
		t.Fatal("a --rerun check must not force another group")
	}

	verifyRun := &Run{
		Gate:       GateVerify,
		TargetKind: TargetKindUnit,
		TargetName: "auth",
		Coverage:   []CoverageKey{{Key: "item:auth:auth.core", Kind: SessionKindItem}},
		RerunKeys:  []string{"auth.core"},
	}
	if !explicitRerunKey(verifyRun, CoverageKey{Key: "item:auth:auth.core", Kind: SessionKindItem}) {
		t.Fatal("a short --rerun spelling must resolve to its coverage key")
	}
}
