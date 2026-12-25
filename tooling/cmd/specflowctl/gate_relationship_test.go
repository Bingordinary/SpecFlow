package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/gaterun"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validationcache"
)

// Relationship reports deliberately omit cross evidence: their dependency
// declarations belong to each relationship, not to a repeated local audit.
func relationshipReport(t *testing.T, root, runID string, evidence map[string]string, failed string) string {
	t.Helper()
	run := mustLoadRun(t, root, runID)
	var b strings.Builder
	passed := len(run.Relationships)
	verdict := "PASS"
	if failed != "" {
		passed--
		verdict = "FAIL"
	}
	for _, name := range run.Relationships {
		status := "PASS"
		if name == failed {
			status = "FAIL"
		}
		fmt.Fprintf(&b, "Cross item: %s = %s — compared both sides of the relationship\n", name, status)
		if name == failed {
			fmt.Fprintf(&b, "Cross item finding: %s = %s/cross/F1\n", name, runID)
		}
		fmt.Fprintf(&b, "%s: %s: all\n", gaterun.RelationshipKey(name), evidence[name])
		fmt.Fprintf(&b, "Effective status: %s = %s\n", gaterun.RelationshipKey(name), strings.ToLower(status))
	}
	fmt.Fprintf(&b, "Cross-check: %d/%d %s — relationship check complete\n", passed, len(run.Relationships), verdict)
	if failed != "" {
		fmt.Fprintf(&b, "[P1] relationship — two otherwise valid parts disagree (actionable)\n  problem: definitions disagree\n  evidence: both definitions read\n  impact: combined behavior is wrong\n  fix: reconcile the definitions\nFinding affects: %s/cross/F1 = %s\n", runID, gaterun.RelationshipKey(failed))
	}
	fmt.Fprintf(&b, "Effective status: cross = %s\n", strings.ToLower(verdict))
	return grCompleteCrossReport(t, root, run, b.String())
}

func TestGateRelationshipRunsWithoutLocalFindings(t *testing.T) {
	root := createCLITestRepo(t)
	grEnableMissionLayout(t, root)
	main := grWriteSpec(t, root, "auth")
	grWriteFile(t, root, "src/auth.go", "package auth\n")
	runID := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--relationships", "contract_consistency")
	grSubmitOK(t, root, runID, "auth.core", grVerifyItemReport("auth.core", main, "src/auth.go"))
	grAutoSubmitRemaining(t, root, runID)
	run := mustLoadRun(t, root, runID)
	view, err := gateRunSnapshot(root, run)
	if err != nil || view.NextAction != "synthesize" {
		t.Fatalf("clean local pass must check the assigned relationship: %+v %v", view, err)
	}
	if _, err := grFinalize(t, root, runID); err == nil {
		t.Fatal("finalize skipped an assigned relationship")
	}
	mission := missionJSON(t, root, runID, "cross")
	template := mission.Sessions[0].ReportContract.Template
	if !strings.Contains(template, "Cross item: contract_consistency") || strings.Contains(template, "Cross item: data_definition_drift") {
		t.Fatalf("mission does not restrict the relationship scope: %s", template)
	}
	if !strings.Contains(mission.Sessions[0].Mission, "Do not repeat local checks") {
		t.Fatal("mission must exclude local rechecks")
	}
	report := relationshipReport(t, root, runID, map[string]string{"contract_consistency": main}, "contract_consistency")
	if _, err := grSubmitRaw(t, root, runID, "cross", report); err != nil {
		t.Fatal(err)
	}
	grFinalizeOK(t, root, runID)
	check, err := checkUnitVerifyMerged(freshDerivation(t, root), root, "auth", "candidate")
	if err != nil || check.Category != validationcache.CategoryBlocked {
		t.Fatalf("relationship failure must block fresh/promote: %+v %v", check, err)
	}
}

func TestGateConsecutiveRelationshipDeltasAfterEvidenceChange(t *testing.T) {
	root := createValidateRepo(t)
	main := grWriteSpec(t, root, "auth")
	a, b := "evidence/design.md", "evidence/coverage.md"
	grWriteFile(t, root, a, "first relationship\n")
	grWriteFile(t, root, b, "second relationship\n")
	evidence := map[string]string{"design_constraints": a, "coverage_scope": b}
	runID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--relationships", "design_constraints,coverage_scope", "--inputs-file", grInputsManifest(t, a, b))
	grSubmitPlannedValidateSessions(t, root, runID, main)
	if _, err := grSubmitRaw(t, root, runID, "cross", relationshipReport(t, root, runID, evidence, "")); err != nil {
		t.Fatal(err)
	}
	grFinalizeOK(t, root, runID)
	for _, change := range []struct{ name, path string }{{"design_constraints", a}, {"coverage_scope", b}} {
		grWriteFile(t, root, change.path, "changed relationship: "+change.name+"\n")
		deltaID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--mode", "delta", "--relationships", "none", "--inputs-file", grInputsManifest(t, a, b))
		run := mustLoadRun(t, root, deltaID)
		// An extra evidence input is part of the unit's own input surface, so
		// the mechanical plan covers the full scope.
		if run.Mode != gaterun.ModeFull || len(run.Coverage) != 4 {
			t.Fatalf("an extra-input change must cover the full scope, got mode %q / %v", run.Mode, coverageKeysOf(run))
		}
		if !stringInList(run.Relationships, change.name) {
			t.Fatalf("the standing relationship conclusions must re-check, got %+v", run.Relationships)
		}
		grSubmitPlannedValidateSessions(t, root, deltaID, main)
		if _, err := grSubmitRaw(t, root, deltaID, "cross", relationshipReport(t, root, deltaID, evidence, "")); err != nil {
			t.Fatal(err)
		}
		grFinalizeOK(t, root, deltaID)
		state := grReadJudgmentBaseline(t, root, "unit", "auth", "validate")
		if len(state.Relationships) != 2 {
			t.Fatalf("recovery dropped a carried relationship: %+v", state)
		}
		check, err := validationcache.CheckWriteResult(root, "unit", "auth", "validate", "candidate")
		if err != nil || !check.Fresh {
			t.Fatalf("relationship recovery did not publish a fresh complete cache: %+v %v", check, err)
		}
	}
}

func TestGateRelationshipFailureRecoversWithRepair(t *testing.T) {
	root := createValidateRepo(t)
	main := grWriteSpec(t, root, "auth")
	path := "evidence/contract.md"
	grWriteFile(t, root, path, "inconsistent relationship\n")
	evidence := map[string]string{"coverage_scope": path}
	runID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--relationships", "coverage_scope", "--inputs-file", grInputsManifest(t, path))
	grSubmitPlannedValidateSessions(t, root, runID, main)
	if _, err := grSubmitRaw(t, root, runID, "cross", relationshipReport(t, root, runID, evidence, "coverage_scope")); err != nil {
		t.Fatal(err)
	}
	grFinalizeOK(t, root, runID)
	// The relationship failure alone derives the repair; the recorded extra
	// input is unchanged, so it does not force the full scope.
	recoveryID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--mode", "delta", "--relationships", "none", "--inputs-file", grInputsManifest(t, path))
	run := mustLoadRun(t, root, recoveryID)
	if run.Mode != gaterun.ModeRepair || len(run.Coverage) != 0 {
		t.Fatalf("a relationship-only failure recovers with a repair, got mode %q / %v", run.Mode, coverageKeysOf(run))
	}
	if strings.Join(run.Relationships, ",") != "coverage_scope" {
		t.Fatalf("recovery lost the failed relationship: %+v", run.Relationships)
	}
	grSubmitPlannedValidateSessions(t, root, recoveryID, main)
	if _, err := grSubmitRaw(t, root, recoveryID, "cross", relationshipReport(t, root, recoveryID, evidence, "")); err != nil {
		t.Fatal(err)
	}
	grFinalizeOK(t, root, recoveryID)
	state := grReadJudgmentBaseline(t, root, "unit", "auth", "validate")
	if len(state.Findings) != 0 || state.LogicalStatus[gaterun.RelationshipKey("coverage_scope")] != "pass" {
		t.Fatalf("recovered relationship kept stale failure state: %+v", state)
	}
}

func TestGateRelationshipScopeDeclaration(t *testing.T) {
	root := createCLITestRepo(t)
	grWriteSpec(t, root, "auth")
	for _, names := range []string{"", ",", "unknown", "none,coverage_scope"} {
		args := []string{"--repo-root", root, "--gate", "validate", "--unit", "auth", "--target", "candidate"}
		if names != "" {
			args = append(args, "--relationships", names)
		}
		var out, errOut bytes.Buffer
		if err := runGatePlan(args, &out, &errOut); err == nil {
			t.Fatalf("invalid or missing relationship scope %q accepted", names)
		}
	}
}

func TestGateFullRunPreservesUnchangedRelationship(t *testing.T) {
	root := createValidateRepo(t)
	main := grWriteSpec(t, root, "auth")
	evidence := map[string]string{"coverage_scope": main}
	runID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--relationships", "coverage_scope")
	grSubmitPlannedValidateSessions(t, root, runID, main)
	if _, err := grSubmitRaw(t, root, runID, "cross", relationshipReport(t, root, runID, evidence, "")); err != nil {
		t.Fatal(err)
	}
	grFinalizeOK(t, root, runID)
	fullID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--relationships", "none")
	run := mustLoadRun(t, root, fullID)
	if len(run.Relationships) != 0 || !stringInList(run.CarriedKeys, gaterun.RelationshipKey("coverage_scope")) {
		t.Fatalf("full local review should preserve unchanged relationship evidence: %+v", run)
	}
	grSubmitPlannedValidateSessions(t, root, fullID, main)
	grFinalizeOK(t, root, fullID)
	state := grReadJudgmentBaseline(t, root, "unit", "auth", "validate")
	if strings.Join(state.Relationships, ",") != "coverage_scope" {
		t.Fatalf("full review erased the relationship baseline: %+v", state)
	}
}

func TestGateDeltaIntroducesRelationshipWithoutLocalChanges(t *testing.T) {
	root := createValidateRepo(t)
	main := grWriteSpec(t, root, "auth")
	runID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--relationships", "none")
	grSubmitPlannedValidateSessions(t, root, runID, main)
	grFinalizeOK(t, root, runID)
	deltaID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--mode", "delta", "--relationships", "coverage_scope")
	run := mustLoadRun(t, root, deltaID)
	if got := strings.Join(coverageKeysOf(run), ","); got != "" {
		t.Fatalf("a relationship-only delta has no local coverage, got %s", got)
	}
	if strings.Join(run.Relationships, ",") != "coverage_scope" {
		t.Fatalf("new relationship scope lost: %+v", run)
	}
	if _, err := grSubmitRaw(t, root, deltaID, "cross", relationshipReport(t, root, deltaID, map[string]string{"coverage_scope": main}, "")); err != nil {
		t.Fatal(err)
	}
	grFinalizeOK(t, root, deltaID)
}

func TestGateRelationshipReportRejectsUnassignedOrUnboundWork(t *testing.T) {
	root := createValidateRepo(t)
	main := grWriteSpec(t, root, "auth")
	runID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--relationships", "coverage_scope")
	grSubmitPlannedValidateSessions(t, root, runID, main)
	pass := relationshipReport(t, root, runID, map[string]string{"coverage_scope": main}, "")
	fail := relationshipReport(t, root, runID, map[string]string{"coverage_scope": main}, "coverage_scope")
	for _, tc := range []struct{ report, want string }{
		{pass + "Cross item: design_constraints = PASS — unassigned\n", "unknown Cross item"},
		{strings.ReplaceAll(fail, "Finding affects: "+runID+"/cross/F1 = relationship:coverage_scope", "Finding affects: "+runID+"/cross/F1 = 2"), "finding must affect"},
		{pass + "[P2] local — repeats a local audit (actionable)\n  problem: the local audit is repeated\n  evidence: the local result already covers it\n  impact: the synthesis adds no new judgment\n  fix: rely on the accepted local result\nFinding affects: " + runID + "/cross/F1 = 2\n", "must explain a failed assigned relationship"},
		// A cross finding that names a report-label spelling (`check-9`) instead
		// of the bare logical key is rejected with the accepted spellings named,
		// so the reviewer can correct it without reading tooling source.
		{strings.ReplaceAll(fail, "Finding affects: "+runID+"/cross/F1 = relationship:coverage_scope", "Finding affects: "+runID+"/cross/F1 = relationship:coverage_scope, check-9"), "name one of the run's logical keys"},
	} {
		if _, err := grSubmitRaw(t, root, runID, "cross", tc.report); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("expected %q rejection, got %v", tc.want, err)
		}
	}
}

func TestGateVerifyRelationshipOnlyRepairPreservesBothLenses(t *testing.T) {
	root := createCLITestRepo(t)
	main := grWriteSpec(t, root, "auth")
	grWriteFile(t, root, "src/auth.go", "package auth\n")
	evidence := map[string]string{"data_definition_drift": main}
	runID := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--relationships", "data_definition_drift")
	grSubmitOK(t, root, runID, "auth.core", grVerifyItemReport("auth.core", main, "src/auth.go"))
	grAutoSubmitRemaining(t, root, runID)
	if _, err := grSubmitRaw(t, root, runID, "cross", relationshipReport(t, root, runID, evidence, "data_definition_drift")); err != nil {
		t.Fatal(err)
	}
	grFinalizeOK(t, root, runID)
	repairID := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta", "--relationships", "none")
	run := mustLoadRun(t, root, repairID)
	if len(run.Coverage) != 0 || strings.Join(run.Relationships, ",") != "data_definition_drift" {
		t.Fatalf("verify repair repeated local work or skipped failed relationship: %+v", run)
	}
	if _, err := grSubmitRaw(t, root, repairID, "cross", relationshipReport(t, root, repairID, evidence, "")); err != nil {
		t.Fatal(err)
	}
	grFinalizeOK(t, root, repairID)
	check, err := checkUnitVerifyMerged(freshDerivation(t, root), root, "auth", "candidate")
	if err != nil || !check.Fresh {
		t.Fatalf("relationship-only verify repair lost complete alignment/quality coverage: %+v %v", check, err)
	}
}

func TestGateFullFailureWithCarriedRelationshipKeepsRepairSmall(t *testing.T) {
	root := createCLITestRepo(t)
	main := grWriteSpec(t, root, "auth")
	code := "src/auth.go"
	grWriteFile(t, root, code, "package auth\n")
	first := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--relationships", "contract_consistency")
	grSubmitOK(t, root, first, "auth.core", grVerifyItemReport("auth.core", main, code))
	grAutoSubmitRemaining(t, root, first)
	if _, err := grSubmitRaw(t, root, first, "cross", relationshipReport(t, root, first, map[string]string{"contract_consistency": main}, "")); err != nil {
		t.Fatal(err)
	}
	grFinalizeOK(t, root, first)
	second := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--relationships", "none")
	grSubmitOK(t, root, second, "auth.core", grVerifyItemReport("auth.core", main, code))
	bad := strings.Replace(grQualityReport(code, main), "conclusion: acceptable", "conclusion: unacceptable — local defect", 1)
	bad = strings.Replace(bad, "gate_findings: none", "gate_findings: [P1] local defect", 1)
	bad += "[P1] src/auth.go — local defect (actionable)\n  problem: local defect\n  evidence: package auth\n  impact: caller fails\n  fix: correct the implementation\n"
	grSubmitOK(t, root, second, code, bad)
	grSubmitOK(t, root, second, "cross", "Cross-check: PASS — finding disposition only\ncross: "+code+": all\n")
	grFinalizeOK(t, root, second)
	repair := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta", "--relationships", "none")
	run := mustLoadRun(t, root, repair)
	// Only the failed design key re-runs locally; the synthesis must run again
	// over the new local result, so the baseline relationship is re-checked
	// rather than carried as a verdict over superseded input.
	if len(run.Coverage) != 1 || run.Coverage[0].Key != "design:auth:"+code || !grContainsString(run.Relationships, "contract_consistency") {
		t.Fatalf("carried relationship in a full failure widened repair scope: %+v", run)
	}
	grSubmitOK(t, root, repair, code, grQualityReport(code, main))
	grSubmitOK(t, root, repair, "cross", relationshipReport(t, root, repair, map[string]string{"contract_consistency": code}, ""))
	grFinalizeOK(t, root, repair)
	check, err := checkUnitVerifyMerged(freshDerivation(t, root), root, "auth", "candidate")
	if err != nil || !check.Fresh {
		t.Fatalf("local-only repair lost the carried relationship or lens evidence: %+v %v", check, err)
	}
}

// TestGateVerifyDeltaNewRelationshipKeepsStandingCarried pins the verify delta
// carry rule: when the coordinator selects a relationship the baseline never
// checked while no local conclusion re-runs, the baseline's standing
// relationship conclusions stay carried instead of disappearing from the
// published cache (framework/verification_scope.md §Incremental relationship
// work).
func TestGateVerifyDeltaNewRelationshipKeepsStandingCarried(t *testing.T) {
	root := createCLITestRepo(t)
	main := grWriteSpec(t, root, "auth")
	grWriteFile(t, root, "src/auth.go", "package auth\n")

	full := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--relationships", "contract_consistency")
	grSubmitOK(t, root, full, "auth.core", grVerifyItemReport("auth.core", main, "src/auth.go"))
	grAutoSubmitRemaining(t, root, full)
	grSubmitOK(t, root, full, "cross", relationshipReport(t, root, full, map[string]string{"contract_consistency": main}, ""))
	grFinalizeOK(t, root, full)

	delta := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta", "--relationships", "state_machine_coherence")
	run := mustLoadRun(t, root, delta)
	if !grContainsString(run.Relationships, "state_machine_coherence") {
		t.Fatalf("the newly selected relationship must be checked: %v", run.Relationships)
	}
	if !grContainsString(run.CarriedKeys, "relationship:contract_consistency") {
		t.Fatalf("an unselected standing relationship must carry, got %v", run.CarriedKeys)
	}
	if !grContainsString(run.AllRelationships(), "contract_consistency") {
		t.Fatalf("the carried relationship must stay in the relationship scope: %v", run.AllRelationships())
	}

	grSubmitOK(t, root, delta, "cross", relationshipReport(t, root, delta, map[string]string{"state_machine_coherence": main}, ""))
	grFinalizeOK(t, root, delta)
	state := grReadJudgmentBaseline(t, root, "unit", "auth", "verify")
	if got := strings.Join(state.Relationships, ","); got != "contract_consistency,state_machine_coherence" {
		t.Fatalf("the delta dropped a standing relationship: %s", got)
	}
}

// TestGateVerifyDeltaPreservesCarriedRelationshipConsumedKeys pins the
// consumed-key carry rule: a delta that carries a standing relationship keeps
// its recorded Cross item keys in the rewritten baseline so a later delta can
// still narrow that relationship's re-check to the recorded local keys.
func TestGateVerifyDeltaPreservesCarriedRelationshipConsumedKeys(t *testing.T) {
	root := createCLITestRepo(t)
	main := grWriteSpec(t, root, "auth")
	grWriteFile(t, root, "src/auth.go", "package auth\n")

	full := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--relationships", "contract_consistency")
	grSubmitOK(t, root, full, "auth.core", grVerifyItemReport("auth.core", main, "src/auth.go"))
	grAutoSubmitRemaining(t, root, full)
	report := relationshipReport(t, root, full, map[string]string{"contract_consistency": main}, "")
	report += "Cross item keys: contract_consistency = item:auth:auth.core\n"
	grSubmitOK(t, root, full, "cross", report)
	grFinalizeOK(t, root, full)

	before := grReadJudgmentBaseline(t, root, "unit", "auth", "verify")
	if got := strings.Join(before.RelationshipConsumed["contract_consistency"], ","); got != "item:auth:auth.core" {
		t.Fatalf("full run consumed keys = %q, want item:auth:auth.core", got)
	}

	delta := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta", "--relationships", "state_machine_coherence")
	run := mustLoadRun(t, root, delta)
	if !grContainsString(run.CarriedKeys, "relationship:contract_consistency") {
		t.Fatalf("standing relationship did not carry: %v", run.CarriedKeys)
	}
	grSubmitOK(t, root, delta, "cross", relationshipReport(t, root, delta, map[string]string{"state_machine_coherence": main}, ""))
	grFinalizeOK(t, root, delta)

	after := grReadJudgmentBaseline(t, root, "unit", "auth", "verify")
	if got := strings.Join(after.RelationshipConsumed["contract_consistency"], ","); got != "item:auth:auth.core" {
		t.Fatalf("carried relationship consumed keys = %q, want item:auth:auth.core", got)
	}
}

// TestGateVerifyDeltaRechecksRelationshipWithRetiredConsumedKey pins the
// fail-closed consumed-key rule: when a local key recorded in `Cross item
// keys` disappears from the current coverage surface, the standing
// relationship must re-check instead of carrying over a comparison whose input
// no longer exists.
func TestGateVerifyDeltaRechecksRelationshipWithRetiredConsumedKey(t *testing.T) {
	root := createCLITestRepo(t)
	main := grWriteSpec(t, root, "auth")
	grWriteFile(t, root, "src/auth.go", "package auth\n")

	full := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--relationships", "contract_consistency")
	grSubmitOK(t, root, full, "auth.core", grVerifyItemReport("auth.core", main, "src/auth.go"))
	grAutoSubmitRemaining(t, root, full)
	report := relationshipReport(t, root, full, map[string]string{"contract_consistency": main}, "")
	report += "Cross item keys: contract_consistency = item:auth:auth.core\n"
	grSubmitOK(t, root, full, "cross", report)
	grFinalizeOK(t, root, full)

	data, err := os.ReadFile(main)
	if err != nil {
		t.Fatal(err)
	}
	updated := strings.Replace(string(data), "acceptance_item_set:\n  - id: auth.core", "acceptance_item_set:\n  - id: auth.renamed", 1)
	if updated == string(data) {
		t.Fatal("fixture item id edit did not apply")
	}
	if err := os.WriteFile(main, []byte(updated), 0644); err != nil {
		t.Fatal(err)
	}

	delta := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta", "--relationships", "none")
	run := mustLoadRun(t, root, delta)
	if !grContainsString(run.Relationships, "contract_consistency") {
		t.Fatalf("a standing relationship whose recorded consumed key retired must re-check, got relationships %v", run.Relationships)
	}
	if grContainsString(run.CarriedKeys, "relationship:contract_consistency") {
		t.Fatalf("a relationship with a retired consumed key must not carry, got %v", run.CarriedKeys)
	}
}

// TestGateRepairDegradedFullScopeKeepsRelationshipScope verifies that a repair
// plan that degrades to the full local scope (an unreadable per-check status
// map) still re-runs the baseline's standing relationship conclusions. A full
// local re-run recomputes the synthesis, so dropping the relationship scope
// would silently publish a pass cache without the unit's cross-check truth.
func TestGateRepairDegradedFullScopeKeepsRelationshipScope(t *testing.T) {
	root := createCLITestRepo(t)
	grWriteSpec(t, root, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"
	code := "src/auth.go"
	grWriteFile(t, root, code, "package auth\n")

	full := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--relationships", "contract_consistency")
	grSubmitOK(t, root, full, "auth.core", grVerifyMismatchReport("auth.core", main, code, "P0"))
	grAutoSubmitRemaining(t, root, full)
	if _, err := grSubmitRaw(t, root, full, "cross", relationshipReport(t, root, full, map[string]string{"contract_consistency": main}, "")); err != nil {
		t.Fatal(err)
	}
	grFinalizeOK(t, root, full)

	cachePath := filepath.Join(root, "docs/specs/meta/validation/unit/auth/verify_result.md")
	cache := grReadCache(t, root, "docs/specs/meta/validation/unit/auth/verify_result.md")
	entryIdx := strings.Index(cache, "- path: "+main)
	if entryIdx < 0 {
		t.Fatalf("cache has no main-spec entry:\n%s", cache)
	}
	checkIdx := strings.Index(cache[entryIdx:], `check: "item:auth:auth.core"`)
	if checkIdx < 0 {
		t.Fatalf("cache has no auth.core check in the main-spec entry:\n%s", cache)
	}
	statusRel := strings.Index(cache[entryIdx+checkIdx:], "status: fail")
	if statusRel < 0 {
		t.Fatalf("cache has no fail status for auth.core:\n%s", cache)
	}
	insertAt := entryIdx + checkIdx + statusRel + len("status: fail")
	dup := "\n      - check: \"item:auth:auth.core\"\n        status: pass"
	mutated := cache[:insertAt] + dup + cache[insertAt:]
	if err := os.WriteFile(cachePath, []byte(mutated), 0644); err != nil {
		t.Fatal(err)
	}

	repair := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta", "--relationships", "none")
	run := mustLoadRun(t, root, repair)
	if !grNoticeContains(run.Notices, "invalid per-check status map") {
		t.Fatalf("expected the status map to degrade the plan, got %v", run.Notices)
	}
	if !grContainsString(run.Relationships, "contract_consistency") {
		t.Fatalf("a degraded full-scope repair must re-run the baseline relationship scope, got %v", run.Relationships)
	}
	if grContainsString(run.CarriedKeys, "relationship:contract_consistency") {
		t.Fatalf("a re-run relationship must not be carried, got %v", run.CarriedKeys)
	}
}

// TestCrossSynthesisStatusesAreToolDerived pins the WS4 split: the final
// synthesis authors dispositions, findings and relationship results only; the
// tool derives the effective-status closure over the terminal retained
// findings. A report without any Effective status line is accepted.
func TestCrossSynthesisStatusesAreToolDerived(t *testing.T) {
	root := createCLITestRepo(t)
	grEnableMissionLayout(t, root)
	main := grWriteSpec(t, root, "auth")
	grWriteFile(t, root, "src/auth.go", "package auth\n")
	runID := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--relationships", "contract_consistency")
	grSubmitOK(t, root, runID, "auth.core", grVerifyItemReport("auth.core", main, "src/auth.go"))
	grAutoSubmitRemaining(t, root, runID)
	report := fmt.Sprintf(
		"Cross item: contract_consistency = FAIL — producer and consumer disagree\n"+
			"Cross item finding: contract_consistency = %s/cross/F1\n"+
			"relationship:contract_consistency: %s: all\n"+
			"Cross-check: 0/1 FAIL — relationship check complete\n"+
			"Quality conclusion: design:auth:src/auth.go = acceptable — fixture design reviewed\n"+
			"Quality conclusion: architecture:auth = acceptable — fixture architecture reviewed\n"+
			"[P1] relationship — two otherwise valid parts disagree (actionable)\n"+
			"  problem: definitions disagree\n"+
			"  evidence: both definitions read\n"+
			"  impact: combined behavior is wrong\n"+
			"  fix: reconcile the definitions\n"+
			"Finding affects: %s/cross/F1 = relationship:contract_consistency\n",
		runID, main, runID)
	if _, err := grSubmitRaw(t, root, runID, "cross", report); err != nil {
		t.Fatalf("cross report without Effective status lines was rejected: %v", err)
	}
	grFinalizeOK(t, root, runID)
	baseline := grReadJudgmentBaseline(t, root, "unit", "auth", "verify")
	status := baseline.LogicalStatus
	if status["relationship:contract_consistency"] != "fail" || status["cross"] != "fail" {
		t.Fatalf("tool-derived closure missed the relationship failure: %+v", status)
	}
	for _, key := range []string{"item:auth:auth.core", "code:src/auth.go", "architecture:auth"} {
		if status[key] != "pass" {
			t.Fatalf("tool-derived closure marks %s = %q, want pass: %+v", key, status[key], status)
		}
	}
}

// TestRelationshipRestatingLocalFindingMergesToCountOnce pins the WS4
// root-cause rule: when a failed relationship's finding restates a local
// finding's root cause, the synthesis merges them into one terminal finding —
// both keys fail and the defect is counted once.
func TestRelationshipRestatingLocalFindingMergesToCountOnce(t *testing.T) {
	root := createCLITestRepo(t)
	grEnableMissionLayout(t, root)
	main := grWriteSpec(t, root, "auth")
	grWriteFile(t, root, "src/auth.go", "package auth\n")
	runID := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--relationships", "contract_consistency")
	grSubmitOK(t, root, runID, "auth.core", grVerifyMismatchReport("auth.core", main, "src/auth.go", "P1"))
	grAutoSubmitRemaining(t, root, runID)
	localID := grRunFindingID(runID, "auth.core", 1)
	report := fmt.Sprintf(
		"Cross item: contract_consistency = FAIL — the local mismatch restates the producer/consumer disagreement\n"+
			"Cross item finding: contract_consistency = %s/cross/F1\n"+
			"relationship:contract_consistency: %s: all\n"+
			"Cross-check: 0/1 FAIL — relationship check complete\n"+
			"Quality conclusion: design:auth:src/auth.go = acceptable — fixture design reviewed\n"+
			"Quality conclusion: architecture:auth = acceptable — fixture architecture reviewed\n"+
			"Finding disposition: %s = merged -> %s/cross/F1 — same root cause as the relationship finding\n"+
			"[P1] relationship — producer/consumer payload boundary defect (actionable)\n"+
			"  problem: the local mismatch and the relationship finding describe one defect\n"+
			"  evidence: both sides read\n"+
			"  impact: combined behavior is wrong\n"+
			"  fix: reconcile the boundary\n"+
			"Finding affects: %s/cross/F1 = relationship:contract_consistency,item:auth:auth.core\n",
		runID, main, localID, runID, runID)
	if _, err := grSubmitRaw(t, root, runID, "cross", report); err != nil {
		t.Fatalf("merge disposition was rejected: %v", err)
	}
	grFinalizeOK(t, root, runID)
	baseline := grReadJudgmentBaseline(t, root, "unit", "auth", "verify")
	if len(baseline.Findings) != 1 {
		t.Fatalf("one root cause counted as %d findings: %+v", len(baseline.Findings), baseline.Findings)
	}
	if baseline.LogicalStatus["item:auth:auth.core"] != "fail" || baseline.LogicalStatus["relationship:contract_consistency"] != "fail" || baseline.LogicalStatus["cross"] != "fail" {
		t.Fatalf("merged finding must fail both keys and cross: %+v", baseline.LogicalStatus)
	}
}

// verifyDeltaFailedRelationshipBaseline builds a pass verify cache that
// records one failed standing relationship with a P2 finding. The cache result
// stays pass because the finding is advisory, which is exactly the state a
// later delta must not carry forward as a still-failing conclusion.
func verifyDeltaFailedRelationshipBaseline(t *testing.T) (root, main string) {
	t.Helper()
	root = createCLITestRepo(t)
	main = grWriteSpec(t, root, "auth")
	grWriteFile(t, root, "src/auth.go", "package auth\n")

	full := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--relationships", "contract_consistency")
	grSubmitOK(t, root, full, "auth.core", grVerifyItemReport("auth.core", main, "src/auth.go"))
	grAutoSubmitRemaining(t, root, full)
	cross := fmt.Sprintf(
		"Cross item: contract_consistency = FAIL — producer and consumer disagree\n"+
			"Cross item finding: contract_consistency = %s/cross/F1\n"+
			"relationship:contract_consistency: %s: all\n"+
			"Cross-check: 0/1 PASS — advisory relationship failure linked to a P2 finding\n"+
			"[P2] relationship — two otherwise valid parts disagree (actionable)\n"+
			"  problem: definitions disagree\n"+
			"  evidence: both definitions read\n"+
			"  impact: combined behavior drifts\n"+
			"  fix: reconcile the definitions\n"+
			"Finding affects: %s/cross/F1 = relationship:contract_consistency\n",
		full, main, full)
	if _, err := grSubmitRaw(t, root, full, "cross", grCompleteCrossReport(t, root, mustLoadRun(t, root, full), cross)); err != nil {
		t.Fatalf("cross report: %v", err)
	}
	grFinalizeOK(t, root, full)

	cache, err := validationcache.ReadGateBaseline(root, "unit", "auth", "verify")
	if err != nil {
		t.Fatal(err)
	}
	if cache.Result != "pass" {
		t.Fatalf("a P2-only relationship failure must leave a pass baseline, got %q", cache.Result)
	}
	baseline := grReadJudgmentBaseline(t, root, "unit", "auth", "verify")
	if baseline.LogicalStatus["relationship:contract_consistency"] != "fail" {
		t.Fatalf("baseline relationship status = %q, want fail: %v", baseline.LogicalStatus["relationship:contract_consistency"], baseline.LogicalStatus)
	}
	return root, main
}

// TestGateVerifyDeltaRechecksFailedStandingRelationship pins the failed-
// relationship half of the delta rule: a standing relationship whose recorded
// status is fail is re-checked even when none of its consumed key classes
// re-ran. An advisory P2 failure can leave the baseline result pass, so the
// delta must not carry that failed conclusion forward
// (framework/verification_scope.md §Incremental relationship work).
func TestGateVerifyDeltaRechecksFailedStandingRelationship(t *testing.T) {
	root, main := verifyDeltaFailedRelationshipBaseline(t)

	// An item-only edit re-runs the item; contract_consistency consumes the
	// declaration scan and code/design judgments, so without the failed-status
	// rule it would carry its failed advisory conclusion.
	data, err := os.ReadFile(main)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(main, []byte(strings.Replace(string(data), "Passes.", "Passes quickly.", 1)), 0644); err != nil {
		t.Fatal(err)
	}
	delta := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta")
	run := mustLoadRun(t, root, delta)
	if !grContainsString(run.Relationships, "contract_consistency") {
		t.Fatalf("a failed standing relationship must re-check, got %v", run.Relationships)
	}
	if grContainsString(run.CarriedKeys, "relationship:contract_consistency") {
		t.Fatalf("a failed standing relationship must not carry, got %v", run.CarriedKeys)
	}
}

// TestGateVerifyDeltaRechecksFailedRelationshipWithoutLocalChange pins the
// no-local-change half: a failed standing relationship is a retained
// conclusion, so a delta with nothing else to re-run still plans its re-check
// instead of reporting the cache fresh.
func TestGateVerifyDeltaRechecksFailedRelationshipWithoutLocalChange(t *testing.T) {
	root, _ := verifyDeltaFailedRelationshipBaseline(t)

	delta := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta")
	run := mustLoadRun(t, root, delta)
	if !grContainsString(run.Relationships, "contract_consistency") {
		t.Fatalf("a failed standing relationship must re-check without a local change, got %v", run.Relationships)
	}
	if grContainsString(run.CarriedKeys, "relationship:contract_consistency") {
		t.Fatalf("a failed standing relationship must not carry, got %v", run.CarriedKeys)
	}
}
