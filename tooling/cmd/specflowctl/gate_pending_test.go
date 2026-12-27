package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/gaterun"
)

// TestValidateReplanImportsOnlyCompleteCheckGroups pins the whole-group import
// rule for unit validate: a delta group session may judge only the objects
// that re-ran, so its pending record can be a proper subset of the group's
// check keys. It is safe to import when the new plan carries the missing
// checks; it must re-run the group when the new plan requires them. Before the
// fix, a full replan imported the partial external record as the whole group,
// and the pass cache either lacked checks 6/9 or the cross closure defaulted
// them to pass.
func TestValidateReplanImportsOnlyCompleteCheckGroups(t *testing.T) {
	root := createValidateRepo(t)
	grEnableMissionLayout(t, root)
	rulePath := "docs/specs/rules/candidate/b_rule_auth.md"
	grWriteFile(t, root, rulePath, e2eRuleContent("Must use TLS."))
	grWriteSpecItems(t, root, "auth", "none", "b_rule_auth", []string{"auth.core"})
	main := "docs/specs/units/candidate/unit_auth.md"
	desc := main + ": Description"
	accept := main + ": Acceptance Items"

	fullID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitValidateSessions(t, root, fullID, main)
	grFinalizeOK(t, root, fullID)

	// External-only change: only checks 7/8 read the rule, so a delta session
	// judges exactly those checks and 6/9 carry from the baseline.
	grWriteFile(t, root, rulePath, e2eRuleContent("Must use mutual TLS."))
	deltaID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--mode", "delta")
	deltaRun := mustLoadRun(t, root, deltaID)
	if got := strings.Join(coverageKeysOf(deltaRun), ","); got != "external" {
		t.Fatalf("external-only coverage = %s, want external", got)
	}
	grSubmitOK(t, root, deltaID, "external", grDependenciesReport(map[string][]string{
		"6": {accept},
		"7": {desc},
		"8": {desc},
	}))
	partial, err := grLoadSessionState(root, deltaRun, "external")
	if err != nil {
		t.Fatal(err)
	}
	if len(partial.Result.Verdicts) != 2 || partial.Result.Verdicts["7"] == "" || partial.Result.Verdicts["8"] == "" {
		t.Fatalf("fixture did not produce the expected partial external judgment: %+v", partial.Result.Verdicts)
	}

	// A delta replan still carries 6/9, so the same partial record covers the
	// checks this plan requires and must remain importable.
	deltaReplan := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--mode", "delta", "--replace-open")
	imported, err := grLoadSessionState(root, mustLoadRun(t, root, deltaReplan), "external")
	if err != nil {
		t.Fatal(err)
	}
	if imported.Status != gaterun.SessionAccepted {
		t.Fatalf("the partial record must import when the new plan carries the missing checks: %+v", imported)
	}

	// A full replan requires all ten checks. The partial record cannot close
	// the external group, so the group must re-run.
	fullReplan := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--replace-open")
	fullRun := mustLoadRun(t, root, fullReplan)
	if len(fullRun.CarriedKeys) != 0 {
		t.Fatalf("a full plan must carry no checks, got %v", fullRun.CarriedKeys)
	}
	replanned, err := grLoadSessionState(root, fullRun, "external")
	if err != nil {
		t.Fatal(err)
	}
	if replanned.Status == gaterun.SessionAccepted {
		t.Fatalf("the partial record closed the external group in a full plan: %+v", replanned)
	}

	grSubmitValidateSessions(t, root, fullReplan, main)
	grFinalizeOK(t, root, fullReplan)
	cache := grReadCache(t, root, "docs/specs/meta/validation/unit/auth/validate_result.md")
	for _, check := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10"} {
		if !strings.Contains(cache, `"`+check+`":"`) {
			t.Fatalf("logical status map is missing check %q:\n%s", check, cache)
		}
	}
}

// TestFailureRecordReplanImportsUnaffectedPendingAndRerunsFailed pins the
// failure-baseline pending rule: a replacement plan over a failure record
// imports an accepted pending judgment for an unaffected required group, but
// never imports a pending judgment for a check the failure baseline requires
// the new plan to execute.
func TestFailureRecordReplanImportsUnaffectedPendingAndRerunsFailed(t *testing.T) {
	root := createValidateRepo(t)
	grEnableMissionLayout(t, root)
	specPath := grWriteSpec(t, root, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"
	desc := main + ": Description"
	accept := main + ": Acceptance Items"
	front := main + ": frontmatter"

	// A full validate run that fails Check 5 writes the failure record.
	failRun := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, root, failRun, "document", grValidateReport([]string{"1", gaterun.ConsistencyCheck}, map[string][]string{
		"1":                  {front, desc},
		gaterun.ConsistencyCheck: {main + ": all"},
	}))
	grSubmitOK(t, root, failRun, "design", grValidateReport([]string{"2", "3", "4"}, map[string][]string{
		"2": {desc},
		"3": {accept},
		"4": {desc},
	}))
	acceptFail := "5. Acceptance coverage & correctness: FAIL — missing acceptance behavior\n" +
		"  5a. Required acceptance sub-check: PASS — checked\n" +
		"  5b. Required acceptance sub-check: PASS — checked\n" +
		"  5e. Required acceptance sub-check: PASS — checked\n" +
		"  5h. Required acceptance sub-check: PASS — checked\n\n" +
		"[P1] acceptance — missing acceptance behavior (actionable)\n" +
		"Finding affects: " + grRunFindingID(failRun, "acceptance", 1) + " = 5\n\n" +
		"check-5: " + accept + "\n"
	grSubmitOK(t, root, failRun, "acceptance", acceptFail)
	grSubmitOK(t, root, failRun, "external", grDependenciesReport(map[string][]string{
		"6": {accept},
		"7": {desc},
		"8": {desc},
	}))
	grSubmitClarity(t, root, failRun, main)
	grSubmitOK(t, root, failRun, "cross", grCrossReport(main, "Description"))
	grFinalizeOK(t, root, failRun, "--result", "fail", "--p1-count", "1")

	// Edit the spec so the next plan requires the document group as well as
	// the failed acceptance group.
	data, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(specPath, []byte(strings.Replace(string(data), "Prose.", "Prose. Edited.", 1)), 0644); err != nil {
		t.Fatal(err)
	}

	// A full plan over the failure record lets the reviewer accept both the
	// unaffected document group and the failed acceptance group (written to
	// the pending store).
	fullID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, root, fullID, "document", grValidateReport([]string{"1", gaterun.ConsistencyCheck}, map[string][]string{
		"1":                  {front, desc},
		gaterun.ConsistencyCheck: {main + ": all"},
	}))
	grSubmitOK(t, root, fullID, "acceptance", grValidateReport([]string{"5"}, map[string][]string{
		"5": {accept},
	}))

	// The replacement delta plan over the same failure record must import the
	// unaffected pending document judgment and leave the failed acceptance
	// check to execute.
	repairID, err := grPlanRaw(root, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--mode", "delta")
	if err != nil {
		t.Fatalf("delta plan over the failure record with pending judgments: %v", err)
	}
	repair := mustLoadRun(t, root, repairID)
	if repair.CoverageByKey("document") == nil || repair.CoverageByKey("acceptance") == nil {
		t.Fatalf("the plan must require both the changed document group and the failed acceptance group, got %v", coverageKeysOf(repair))
	}
	document, err := grLoadSessionState(root, repair, "document")
	if err != nil {
		t.Fatal(err)
	}
	if document.Status != gaterun.SessionAccepted || document.ImportedFrom == "" {
		t.Fatalf("the unaffected pending document group must be imported, got %+v", document)
	}
	acceptance, err := grLoadSessionState(root, repair, "acceptance")
	if err != nil {
		t.Fatal(err)
	}
	if acceptance.Status == gaterun.SessionAccepted {
		t.Fatalf("the failure baseline's failed check must not be satisfied by a pending judgment: %+v", acceptance)
	}
	if !strings.Contains(strings.Join(repair.Notices, " "), "failure baseline requires this judgment to execute") {
		t.Fatalf("the plan must disclose why the failed pending group was not imported, got %v", repair.Notices)
	}
}

// TestFullPlanRerunForcesExecutionInsteadOfImportingPending pins the explicit
// force-execution override on a full plan: replacing an open run normally
// imports an accepted pending judgment, but --rerun must keep the named key (a
// unit validate check forces its whole group) out of the import so the plan
// actually executes it.
func TestFullPlanRerunForcesExecutionInsteadOfImportingPending(t *testing.T) {
	root := createValidateRepo(t)
	grEnableMissionLayout(t, root)
	main := grWriteSpec(t, root, "auth")

	runID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, root, runID, "document", grValidateReport([]string{"1", gaterun.ConsistencyCheck}, map[string][]string{
		"1":                  {main + ": Description"},
		gaterun.ConsistencyCheck: {main + ": all"},
	}))

	importedID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	imported, err := grLoadSessionState(root, mustLoadRun(t, root, importedID), "document")
	if err != nil {
		t.Fatal(err)
	}
	if imported.Status != gaterun.SessionAccepted {
		t.Fatalf("a plain full replacement did not import the accepted document judgment: %+v", imported)
	}

	forcedID, err := grPlanRaw(root, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--rerun", "1")
	if err != nil {
		t.Fatalf("a full plan with --rerun was rejected: %v", err)
	}
	forced, err := grLoadSessionState(root, mustLoadRun(t, root, forcedID), "document")
	if err != nil {
		t.Fatal(err)
	}
	if forced.Status == gaterun.SessionAccepted {
		t.Fatalf("--rerun did not force the document group to execute: %+v", forced)
	}
}

// TestFullPlanRejectsUnknownRerunKey pins the fail-closed side of the full-plan
// override: a typo must reject the plan instead of being silently ignored while
// a matching pending judgment is imported.
func TestFullPlanRejectsUnknownRerunKey(t *testing.T) {
	root := createValidateRepo(t)
	grWriteSpec(t, root, "auth")
	if _, err := grPlanRaw(root, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--rerun", "99"); err == nil || !strings.Contains(err.Error(), "not a unit validate check") {
		t.Fatalf("an unknown full-plan --rerun key must fail closed, got %v", err)
	}
}

// TestReplacingAcceptedSynthesisDisclosesDerivedConclusion pins the cross
// session's replacement contract: it has no pending record, so it does not
// protect the run, but a replacement plan must say that its accepted synthesis
// is a derived conclusion and will be re-derived.
func TestReplacingAcceptedSynthesisDisclosesDerivedConclusion(t *testing.T) {
	root := createValidateRepo(t)
	grEnableMissionLayout(t, root)
	main := grWriteSpec(t, root, "auth")

	runID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--relationships", "cross_unit_cohesion")
	grSubmitOK(t, root, runID, "document", grValidateReport([]string{"1", gaterun.ConsistencyCheck}, map[string][]string{
		"1":                  {main + ": Description"},
		gaterun.ConsistencyCheck: {main + ": all"},
	}))
	grSubmitOK(t, root, runID, "design", grValidateReport([]string{"2", "3", "4"}, map[string][]string{
		"2": {main + ": Description"},
		"3": {main + ": Acceptance Items"},
		"4": {main + ": Description"},
	}))
	grSubmitOK(t, root, runID, "acceptance", grValidateReport([]string{"5"}, map[string][]string{
		"5": {main + ": Acceptance Items"},
	}))
	grSubmitOK(t, root, runID, "external", grDependenciesReport(map[string][]string{
		"6": {main + ": Acceptance Items"},
		"7": {main + ": Description"},
		"8": {main + ": Description"},
	}))
	grSubmitOK(t, root, runID, "cross", grCrossReport(main, "Description"))

	var out, errOut bytes.Buffer
	if err := runGatePlan([]string{
		"--repo-root", root,
		"--gate", "validate",
		"--unit", "auth",
		"--target", "candidate",
		"--relationships", "none",
	}, &out, &errOut); err != nil {
		t.Fatalf("replacement plan: %v (%s)", err, errOut.String())
	}
	if !strings.Contains(out.String(), "accepted final synthesis is a derived conclusion") {
		t.Fatalf("replacement did not disclose the derived synthesis: %s", out.String())
	}
}

// TestValidateReplanRejectsPendingRecordForDifferentObject pins the object half
// of the check-group import rule: a delta session judges only the objects its
// plan re-ran, so a pending check-6 judgment over file A cannot stand in for a
// new plan that re-runs check 6 for file B.
func TestValidateReplanRejectsPendingRecordForDifferentObject(t *testing.T) {
	root := createValidateRepo(t)
	grEnableMissionLayout(t, root)
	main := grWriteSpecItems(t, root, "auth", "none", "none", []string{"auth.core"})
	// Stable confirmation can assess a missing anchor. Candidate planning
	// rejects it before creating any run.
	stable := grWriteFile(t, root, "docs/specs/units/stable/unit_auth.md", mustRead(t, main))
	if err := os.Remove(main); err != nil {
		t.Fatal(err)
	}
	main = stable
	data, err := os.ReadFile(main)
	if err != nil {
		t.Fatal(err)
	}
	data = []byte(strings.Replace(string(data), "    runnable: yes\n", "    runnable: yes\n    affects:\n      files:\n        - docs/notes/auth_a.md\n        - docs/notes/auth_b.md\n", 1))
	if err := os.WriteFile(main, data, 0644); err != nil {
		t.Fatal(err)
	}
	grWriteFile(t, root, "docs/notes/auth_a.md", "# A\n")
	grWriteFile(t, root, "docs/notes/auth_b.md", "# B\n")

	fullID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "stable")
	grSubmitValidateSessions(t, root, fullID, main)
	grFinalizeOK(t, root, fullID)

	if err := os.Remove(filepath.Join(root, "docs/notes/auth_a.md")); err != nil {
		t.Fatal(err)
	}
	deltaID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "stable", "--mode", "delta")
	deltaRun := mustLoadRun(t, root, deltaID)
	if got := strings.Join(coverageKeysOf(deltaRun), ","); got != "external" {
		t.Fatalf("coverage = %s, want external", got)
	}
	spec, err := gaterun.BuildSessionSpec(root, deltaRun, []string{"external"})
	if err != nil {
		t.Fatal(err)
	}
	var report strings.Builder
	for _, check := range spec.CheckKeys {
		verdict := "PASS"
		if check == "6" {
			verdict = "FAIL"
		}
		fmt.Fprintf(&report, "%s. %s: %s — fixture\n", check, grCheckNames[check], verdict)
	}
	report.WriteString("\n")
	for _, check := range spec.CheckKeys {
		fmt.Fprintf(&report, "check-%s: %s: Description\n", check, main)
	}
	fmt.Fprintf(&report, "[P1] docs/notes/auth_a.md — missing (actionable)\nFinding affects: %s = 6\n", grRunFindingID(deltaID, "external", 1))
	grSubmitOK(t, root, deltaID, "external", report.String())

	// Restore A and remove B: the new plan requires check 6's B object, which
	// the pending session never judged.
	grWriteFile(t, root, "docs/notes/auth_a.md", "# A\n")
	if err := os.Remove(filepath.Join(root, "docs/notes/auth_b.md")); err != nil {
		t.Fatal(err)
	}
	replanID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "stable", "--mode", "delta", "--replace-open")
	replan := mustLoadRun(t, root, replanID)
	imported, err := grLoadSessionState(root, replan, "external")
	if err != nil {
		t.Fatal(err)
	}
	if imported.Status == gaterun.SessionAccepted {
		t.Fatalf("pending check-6 judgment over file A was imported for file B: %+v", imported)
	}
}

// TestValidateReplanProjectsPendingRecordToRequiredChecks pins the carried-check
// half: a pending external group judged check 6 FAIL and checks 7/8/9 PASS; the
// new delta plan carries 6 from the baseline and re-runs 7/8/9. Importing the
// whole pending result would overwrite the carried check 6 pass and force the
// final synthesis to dispose a stale finding.
func TestValidateReplanProjectsPendingRecordToRequiredChecks(t *testing.T) {
	root := createValidateRepo(t)
	grEnableMissionLayout(t, root)
	rulePath := "docs/specs/rules/stable/b_rule_auth.md"
	grWriteFile(t, root, rulePath, e2eRuleContent("Must use TLS."))
	main := grWriteSpecItems(t, root, "auth", "none", "b_rule_auth", []string{"auth.core"})
	// Stable confirmation can assess a missing anchor. Candidate planning
	// rejects it before creating any run.
	stable := grWriteFile(t, root, "docs/specs/units/stable/unit_auth.md", mustRead(t, main))
	if err := os.Remove(main); err != nil {
		t.Fatal(err)
	}
	main = stable
	data, err := os.ReadFile(main)
	if err != nil {
		t.Fatal(err)
	}
	data = []byte(strings.Replace(string(data), "    runnable: yes\n", "    runnable: yes\n    affects:\n      files:\n        - docs/notes/auth_contract.md\n", 1))
	if err := os.WriteFile(main, data, 0644); err != nil {
		t.Fatal(err)
	}
	grWriteFile(t, root, "docs/notes/auth_contract.md", "# Auth contract\n")

	fullID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "stable")
	grSubmitValidateSessions(t, root, fullID, main)
	grFinalizeOK(t, root, fullID)

	// Remove the affects file and change the rule: the external group re-runs
	// check 6 (file presence) and checks 7/8/9 (rule).
	if err := os.Remove(filepath.Join(root, "docs/notes/auth_contract.md")); err != nil {
		t.Fatal(err)
	}
	grWriteFile(t, root, rulePath, e2eRuleContent("Must use mutual TLS."))
	deltaID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "stable", "--mode", "delta")
	deltaRun := mustLoadRun(t, root, deltaID)
	if got := strings.Join(coverageKeysOf(deltaRun), ","); got != "external" {
		t.Fatalf("coverage = %s, want external", got)
	}
	report := fmt.Sprintf("6. %s: FAIL — the declared affects file is missing\n7. %s: PASS — checked\n8. %s: PASS — checked\n9. %s: PASS — checked\n\n", grCheckNames["6"], grCheckNames["7"], grCheckNames["8"], grCheckNames["9"])
	report += fmt.Sprintf("check-6: %s: Acceptance Items\ncheck-7: %s: Description\ncheck-8: %s: Description\ncheck-9: %s: Description\n", main, main, main, main)
	report += fmt.Sprintf("[P1] docs/notes/auth_contract.md — the declared affects file is missing (actionable)\nFinding affects: %s = 6\n", grRunFindingID(deltaID, "external", 1))
	grSubmitOK(t, root, deltaID, "external", report)

	// Restore the file (check 6 carries) and keep the rule changed (7/8/9 re-run).
	grWriteFile(t, root, "docs/notes/auth_contract.md", "# Auth contract\n")
	replanID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "stable", "--mode", "delta", "--replace-open")
	replan := mustLoadRun(t, root, replanID)
	if !strings.Contains(strings.Join(replan.CarriedKeys, ","), "6") {
		t.Fatalf("expected check 6 to carry, got carried=%v coverage=%v", replan.CarriedKeys, coverageKeysOf(replan))
	}
	imported, err := grLoadSessionState(root, replan, "external")
	if err != nil {
		t.Fatal(err)
	}
	if imported.Status == gaterun.SessionAccepted {
		if _, ok := imported.Result.Verdicts["6"]; ok {
			t.Fatalf("imported state still carries check 6 verdict %q; it would override the carried baseline status: %+v", imported.Result.Verdicts["6"], imported.Result.Verdicts)
		}
	}
	grFinalizeOK(t, root, replanID)
	cache := grReadCache(t, root, "docs/specs/meta/validation/unit/auth/validate_result.md")
	if !strings.Contains(cache, `"6":"pass"`) {
		t.Fatalf("carried check 6 did not stay pass after importing the wider pending group:\n%s", cache)
	}
}

// TestVerifyReplanRejectsFullScanIntoRowScopedPlan pins the unit-scan row-set
// precondition in the narrowing direction: a full-catalog session judged every
// row, but a row-scoped delta assigns only the re-run rows. Importing the full
// result would close coverage and then make gate-finalize reject rows the run
// never assigned.
func TestVerifyReplanRejectsFullScanIntoRowScopedPlan(t *testing.T) {
	root, main := deltaBaseline(t, "", nil)

	// Add a promise entry plus its covering acceptance item so a later delta
	// derives a row-scoped scan (the new declaration row, the new coverage row,
	// and the reopened surplus row).
	edited := strings.Replace(mustRead(t, main),
		"## Acceptance Items",
		"  - id: auth.api\n    summary: New API contract.\n    source: [Narrative]\n    contract: {invariants: [api]}\n\n## Acceptance Items",
		1)
	edited = strings.Replace(edited,
		"    pass_condition: Passes.\n    runnable: yes\n",
		"    pass_condition: Passes.\n    runnable: yes\n  - id: auth.api\n    promise: auth.api\n    source: [Narrative]\n    description: Given X, When Y, Then Z.\n    verification_type: testable\n    verification_surface: api\n    implementation_surface: contracts.js\n    verification_method: test\n    pass_condition: Passes.\n    runnable: yes\n",
		1)
	grWriteFile(t, root, "docs/specs/units/candidate/unit_auth.md", edited)

	// A full run accepts the complete scan; it is not finalized.
	fullID := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--relationships", "none")
	fullRun := mustLoadRun(t, root, fullID)
	if err := sharedSubmit(t, root, fullID, "unit:auth", grVerifyUnitScanReport(t, root, fullRun, "unit:auth")); err != nil {
		t.Fatalf("submit full unit scan: %v", err)
	}

	delta := deltaPlan(t, root)
	if len(delta.ScanRows) == 0 {
		t.Fatalf("expected a row-scoped delta, coverage=%v", coverageKeysOf(delta))
	}
	state, err := grLoadSessionState(root, delta, "unit:auth")
	if err != nil {
		t.Fatal(err)
	}
	if state.Status == gaterun.SessionAccepted {
		t.Fatalf("full unit-scan pending judgment was imported into a row-scoped plan: %+v", state)
	}
	if coveredKeys(t, root, delta)["unit:auth"] {
		t.Fatal("unit:auth is covered although the row-set-mismatched import must be refused")
	}
	if !strings.Contains(strings.Join(delta.Notices, "\n"), "does not match this plan's assigned rows") {
		t.Fatalf("plan did not report the row-set refusal: %v", delta.Notices)
	}
}

// TestVerifyReplanRejectsScopedScanIntoFullPlan pins the widening direction: a
// row-scoped session judged a subset, but a full plan assigns the complete
// catalog. The merged record pins are full even for a scoped session, so only
// the result's own row set can prove the mismatch.
func TestVerifyReplanRejectsScopedScanIntoFullPlan(t *testing.T) {
	root, _ := deltaBaseline(t, "", nil)

	// One-line code edit derives a row-scoped delta.
	grWriteFile(t, root, "contracts.js", "export function response(token) { return {token, edited: true}; }\n")
	delta := deltaPlan(t, root)
	if len(delta.ScanRows) == 0 {
		t.Fatalf("expected a row-scoped delta, coverage=%v", coverageKeysOf(delta))
	}
	report := "row decl:promise:auth.core: match — files: contracts.js\nrow surplus:contracts.js: clean — no undeclared behavior\n"
	if err := sharedSubmit(t, root, delta.RunID, "unit:auth", report); err != nil {
		t.Fatalf("submit scoped unit scan: %v", err)
	}

	fullID := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--relationships", "none")
	fullRun := mustLoadRun(t, root, fullID)
	state, err := grLoadSessionState(root, fullRun, "unit:auth")
	if err != nil {
		t.Fatal(err)
	}
	if state.Status == gaterun.SessionAccepted {
		t.Fatalf("row-scoped unit-scan pending judgment was imported into a full plan: %+v", state)
	}
	if coveredKeys(t, root, fullRun)["unit:auth"] {
		t.Fatal("unit:auth is covered although the row-set-mismatched import must be refused")
	}
	if !strings.Contains(strings.Join(fullRun.Notices, "\n"), "does not match this plan's assigned rows") {
		t.Fatalf("plan did not report the row-set refusal: %v", fullRun.Notices)
	}
}

// TestVerifyReplanImportsFullScanIntoFullPlan pins the allowed case: a full
// plan assigns the complete catalog and the pending session judged exactly
// that catalog, so the judgment is imported with its source run recorded.
func TestVerifyReplanImportsFullScanIntoFullPlan(t *testing.T) {
	root := createCLITestRepo(t)
	grEnableMissionLayout(t, root)
	grWriteSpecSurface(t, root, "auth", "contracts.js", "")
	grWriteFile(t, root, "contracts.js", "export function response(token) { return {token}; }\n")

	oldID := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--relationships", "none")
	oldRun := mustLoadRun(t, root, oldID)
	if err := sharedSubmit(t, root, oldID, "unit:auth", grVerifyUnitScanReport(t, root, oldRun, "unit:auth")); err != nil {
		t.Fatalf("submit full unit scan: %v", err)
	}

	newID := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--relationships", "none")
	newRun := mustLoadRun(t, root, newID)
	state, err := grLoadSessionState(root, newRun, "unit:auth")
	if err != nil {
		t.Fatal(err)
	}
	if state.Status != gaterun.SessionAccepted {
		t.Fatalf("matching full unit-scan pending judgment was not imported: %+v", state)
	}
	if !strings.HasPrefix(state.ImportedFrom, oldID+"/") {
		t.Fatalf("imported unit-scan judgment lost its provenance: %+v", state)
	}
}
