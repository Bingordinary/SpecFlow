package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/gaterun"
)

const grToolMain = "docs/specs/units/candidate/unit_tool.md"

func grWriteSharedUnits(t *testing.T, repoRoot string) {
	t.Helper()
	grWriteSpec(t, repoRoot, "tool")
	grWriteSpec(t, repoRoot, "agent")
	grWriteFile(t, repoRoot, "src/shared.go", "package src\n")
	grWriteFile(t, repoRoot, "src/tool_only.go", "package src\n")
}

func TestGateAlignmentBatchSuppressionKeepsOtherItemPassing(t *testing.T) {
	root := createCLITestRepo(t)
	grWriteSpecItems(t, root, "auth", "none", "none", []string{"auth.a", "auth.b"})
	grWriteFile(t, root, "src/auth.go", "package src\n")
	main := "docs/specs/units/candidate/unit_auth.md"
	runID := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	keys := []string{"auth.a", "auth.b"}
	grSubmitKeys(t, root, runID, keys, grVerifyMismatchReport(keys[0], main, "src/auth.go", "P1")+grVerifyMismatchReport(keys[1], main, "src/auth.go", "P1"))
	sessionID := gaterun.SessionID(keys)
	f1, f2 := grRunFindingID(runID, sessionID, 1), grRunFindingID(runID, sessionID, 2)
	cross := "Cross-check: 5/5 PASS — checked\n" +
		"Finding disposition: " + f1 + " = retained\n" +
		"Finding disposition: " + f2 + " = suppressed — implementation satisfies auth.b\n" +
		"Effective status: auth.a = fail\nEffective status: auth.b = pass\nEffective status: src/auth.go = pass\nEffective status: cross = pass\n" +
		"cross: " + main + ": Description\n"
	grSubmitOK(t, root, runID, "cross", cross)
	grFinalizeOK(t, root, runID)
	baseline := grReadJudgmentBaseline(t, root, "unit", "auth", "verify")
	if baseline.LogicalStatus["item:auth:auth.b"] != "pass" {
		t.Fatalf("suppressed mismatch still fails auth.b: %v", baseline.LogicalStatus)
	}
	repair := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta")
	if got := mustLoadRun(t, root, repair).Coverage; len(got) != 1 || got[0].Key != "item:auth:auth.a" {
		t.Fatalf("repair must recheck only auth.a, got %+v", got)
	}
	grSubmitOK(t, root, repair, "auth.a", grVerifyItemReport("auth.a", main, "src/auth.go"))
	grFinalizeOK(t, root, repair)
	check, err := checkUnitVerifyCoverage(freshDerivation(t, root), root, "auth", "candidate")
	if err != nil || !check.Fresh {
		t.Fatalf("repair must keep the suppressed item passing: %+v err=%v", check, err)
	}
}

func TestGateRuleFindingRoutesDirectlyToFinalize(t *testing.T) {
	root := createCLITestRepo(t)
	grEnableMissionLayout(t, root)
	rule := "docs/specs/rules/candidate/b_rule_http.md"
	grWriteFile(t, root, rule, "---\nrule_id: b_rule_http\nrule_scope: bound\n---\n\n# Rule\n\n## Clauses\nclauses:\n  - id: behavior\n    applies_when: All operations\n    constraint: Use TLS.\n")
	runID := grPlan(t, root, "--gate", "validate", "--rule", "b_rule_http", "--target", "candidate")
	var report strings.Builder
	for i := 1; i <= 6; i++ {
		verdict := "PASS"
		if i == 6 {
			verdict = "FAIL"
		}
		fmt.Fprintf(&report, "%d. Check: %s — checked\ncheck-%d: %s: Constraint\n", i, verdict, i, rule)
	}
	report.WriteString("[P1] rule — contradictory constraint (actionable)\n  problem: rule body contradicts itself\n  evidence: Use TLS\n  impact: consumers cannot follow both requirements\n  fix: reconcile the constraint\n")
	fmt.Fprintf(&report, "Finding affects: %s = 6\n", grRunFindingID(runID, gaterun.SessionID([]string{"1", "2", "3", "4", "5", "6"}), 1))
	output := grSubmitOK(t, root, runID, "checks", report.String())
	if strings.Contains(output, "--final") || !strings.Contains(output, "gate-finalize") {
		t.Errorf("rule submission recommends an invalid next step:\n%s", output)
	}
	run := mustLoadRun(t, root, runID)
	view, err := gateRunSnapshot(root, run)
	if err != nil || view.NextAction != "finalize" {
		t.Errorf("rule JSON next action = %q, err=%v", view.NextAction, err)
	}
	var out, errOut bytes.Buffer
	if err := runGateMission([]string{"--repo-root", root, "--run", runID, "--final"}, &out, &errOut); err == nil {
		t.Error("a rule run must reject a final-synthesis mission")
	}
	if _, err := grSubmitRaw(t, root, runID, "cross", "Cross-check: PASS — checked\n"); err == nil || !strings.Contains(err.Error(), "rule") {
		t.Errorf("a rule run must reject final-synthesis submission before recording it: %v", err)
	}
	grFinalizeOK(t, root, runID)
}

func TestGateJSONWaitsForFindingSynthesis(t *testing.T) {
	root := createCLITestRepo(t)
	grWriteSpec(t, root, "auth")
	grWriteFile(t, root, "src/auth.go", "package src\n")
	main := "docs/specs/units/candidate/unit_auth.md"
	runID := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, root, runID, "auth.core", grVerifyMismatchReport("auth.core", main, "src/auth.go", "P1"))
	grAutoSubmitRemaining(t, root, runID)
	view, err := gateRunSnapshot(root, mustLoadRun(t, root, runID))
	if err != nil || view.NextAction != "synthesize" {
		t.Fatalf("findings without synthesis must not recommend finalize: action=%q err=%v", view.NextAction, err)
	}
	grSubmitOK(t, root, runID, "cross", grCrossReport(main, "Description"))
	view, err = gateRunSnapshot(root, mustLoadRun(t, root, runID))
	if err != nil || view.NextAction != "finalize" {
		t.Fatalf("accepted synthesis must permit finalize: action=%q err=%v", view.NextAction, err)
	}
}

func TestGateValidateBatchRequiresExactFindingKeys(t *testing.T) {
	root := createValidateRepo(t)
	grWriteSpec(t, root, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"
	runID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	report := "2. Design: FAIL — contradiction\n3. Scope: PASS — checked\n4. Consistency: PASS — checked\n" +
		"[P1] design — contradiction (actionable)\n  problem: inconsistent design\n  evidence: conflicting declarations\n  impact: ambiguous implementation\n  fix: reconcile them\n" +
		"check-2: " + main + ": Description\ncheck-3: " + main + ": Description\ncheck-4: " + main + ": Description\n"
	id := grRunFindingID(runID, "design", 1)
	for _, suffix := range []string{"", "Finding affects: " + id + " = 4\n", "Finding affects: " + id + " = 2,4\n", "Finding affects: " + id + " = 1\n"} {
		if _, err := grSubmitRaw(t, root, runID, "design", report+suffix); err == nil {
			t.Fatalf("ambiguous or contradictory finding keys accepted: %q", suffix)
		}
	}
	grSubmitOK(t, root, runID, "design", report+"Finding affects: "+id+" = 2\n")
	state, err := grLoadSessionState(root, mustLoadRun(t, root, runID), "design")
	if err != nil || len(state.Result.Findings) != 1 || state.Result.Findings[0].SourceKey != "2" || len(state.Result.Findings[0].AffectedKeys) != 0 {
		t.Fatalf("validate finding must belong only to check 2: state=%+v err=%v", state, err)
	}
}
