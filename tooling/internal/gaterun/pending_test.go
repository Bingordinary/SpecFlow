package gaterun

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

// TestPendingMustExecuteKeysFailsClosedOnRetiredMandatoryKey pins the
// mandatory-set fail-closed rule: a failed baseline judgment that no longer
// maps to the current surface rejects pending import instead of being accepted
// because its key still appears in the baseline's LogicalStatus.
func TestPendingMustExecuteKeysFailsClosedOnRetiredMandatoryKey(t *testing.T) {
	repoRoot := newRepo(t)
	writeUnitItemsSpec(t, repoRoot, "auth.core")
	writeFile(t, repoRoot, "src/extra.go", "package main\n\nfunc Extra() {}\n")
	writeGateBaseline(t, repoRoot, GateVerify, "fail", "full", true, nil, map[string]string{"src/extra.go": "fail"})
	if err := os.Remove(filepath.Join(repoRoot, "src/extra.go")); err != nil {
		t.Fatal(err)
	}
	run, err := Plan(repoRoot, GateVerify, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	mandatory, reason, ok := pendingMustExecuteKeys(repoRoot, run)
	if ok {
		t.Fatalf("a retired mandatory key must fail closed, got mandatory %v", mandatory)
	}
	if len(mandatory) != 0 {
		t.Fatalf("a rejected mandatory set must be empty, got %v", mandatory)
	}
	if !strings.Contains(reason, "does not map to the current surface") {
		t.Fatalf("unexpected rejection reason: %q", reason)
	}
}
