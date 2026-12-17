package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/gaterun"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/judgments"
)

// TestUnitScanCoverageAndMission locks the unit-level scan's split from the item
// sessions: the coverage set carries one alignment key for the whole unit, the
// unit mission runs Steps 1 and 5 only, and the item missions run Steps 2, 3, 4,
// 6 and 7 only.
func TestUnitScanCoverageAndMission(t *testing.T) {
	root := createCLITestRepo(t)
	grEnableMissionLayout(t, root)
	grWriteSpec(t, root, "auth")
	grWriteFile(t, root, "src/auth.go", "package auth\n")
	runID := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	run := mustLoadRun(t, root, runID)

	ck := run.CoverageByKey("unit:auth")
	if ck == nil || ck.Kind != gaterun.SessionKindUnit || ck.Lens != gaterun.LensAlignment {
		t.Fatalf("verify coverage must carry the unit-level alignment key, got %+v", run.Coverage)
	}

	unit := missionJSON(t, root, runID, "unit:auth")
	if unit.Sessions[0].ProtocolScope != "Target-layer applicability and Steps 1 and 5 over the whole unit" {
		t.Fatalf("unit mission protocol scope = %q", unit.Sessions[0].ProtocolScope)
	}
	template := unit.Sessions[0].ReportContract.Template
	for _, class := range unitScanClasses {
		if !strings.Contains(template, "declarations."+class+": checked=<n> — <result>") {
			t.Fatalf("unit mission template lacks the %s scan line:\n%s", class, template)
		}
	}
	if !strings.Contains(template, "surplus: found=<n> — <result>") {
		t.Fatalf("unit mission template lacks the surplus line:\n%s", template)
	}
	if !strings.Contains(template, "non_runnable: count=<n> — <result>") {
		t.Fatalf("unit mission template lacks the non-runnable line:\n%s", template)
	}
	if !strings.Contains(template, "MISMATCH (structural|surplus)") {
		t.Fatalf("unit mission template must restrict the mismatch types:\n%s", template)
	}

	item := missionJSON(t, root, runID, "auth.core")
	if item.Sessions[0].ProtocolScope != "Target-layer applicability and Steps 2, 3, 4, 6, 7 for acceptance item(s) item:auth:auth.core" {
		t.Fatalf("item mission protocol scope = %q", item.Sessions[0].ProtocolScope)
	}
	if strings.Contains(strings.Join(item.Sessions[0].Context, " "), "Steps 1 (structural alignment) and 5") == false {
		t.Fatalf("item mission must state that Steps 1 and 5 belong to the unit scan: %v", item.Sessions[0].Context)
	}
}

// TestUnitScanReportRejectsSkippedClassAndForeignMismatchType pins the anti-skip
// contract: every declaration class must be reported (a skipped class is a
// rejected report, not a silent gap), and a scope mismatch stays with the item
// sessions.
func TestUnitScanReportRejectsSkippedClassAndForeignMismatchType(t *testing.T) {
	root, main, _ := sharedFixture(t)
	grEnableMissionLayout(t, root)
	id := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate")

	missing := strings.Replace(grVerifyUnitScanReport(t, root, mustLoadRun(t, root, id), "unit:auth"), "declarations.error_types: checked=0 — fixture scan\n", "", 1)
	if _, err := grSubmit(t, root, id, "unit:auth", missing); err == nil || !strings.Contains(err.Error(), "declarations.error_types") {
		t.Fatalf("a report that skips a declaration class must be rejected, got %v", err)
	}

	noRunnable := strings.Replace(grVerifyUnitScanReport(t, root, mustLoadRun(t, root, id), "unit:auth"), "non_runnable: count=0 — fixture scan\n", "", 1)
	if _, err := grSubmit(t, root, id, "unit:auth", noRunnable); err == nil || !strings.Contains(err.Error(), "non_runnable") {
		t.Fatalf("a report that omits the Step 5 Part 2 line must be rejected, got %v", err)
	}

	scope := grVerifyUnitScanReport(t, root, mustLoadRun(t, root, id), "unit:auth")
	scope = strings.Replace(scope, "unit:auth: ALIGNED — fixture scan", "unit:auth: MISMATCH (scope) — declared surface points elsewhere", 1)
	scope += grVerifyAnalysisFields("unit:auth")
	if _, err := grSubmit(t, root, id, "unit:auth", scope); err == nil || !strings.Contains(err.Error(), "structural | surplus") {
		t.Fatalf("the unit scan must reject a scope mismatch type, got %v", err)
	}

	grSubmitOK(t, root, id, "unit:auth", grVerifyUnitScanReport(t, root, mustLoadRun(t, root, id), "unit:auth"))
	key := "item:auth:auth.core"
	sharedSubmit(t, root, id, key, grVerifyItemBody(key, "ALIGNED", "contracts.js:1")+key+": "+main+": acceptance_item:auth.core\n")
	sharedFinish(t, root, id)

	state, ok := grReadJudgmentBaseline(t, root, "unit", "auth", "verify").Records["unit:auth"]
	if !ok {
		t.Fatalf("the finalized unit scan must publish its judgment")
	}
	record, err := judgments.Load(root, state.Reference)
	if err != nil {
		t.Fatal(err)
	}
	if record.Kind != judgments.Unit {
		t.Fatalf("unit scan judgment kind = %q, want %q", record.Kind, judgments.Unit)
	}
	// The unit scan pins the unit's own spec through its row bookkeeping: a
	// row's spec-side region dependency is an owned dependency of the record.
	found := false
	for _, row := range record.Rows {
		for _, dep := range row.Deps {
			if dep.Own && strings.HasSuffix(dep.Path, ".md") {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("the unit scan judgment must pin the unit's own spec through its rows: %+v", record.Rows)
	}
}

// unitScanMismatchReport renders a unit scan report that retains two independent
// mismatches, each as its own `Problem:` finding block under the verdict line.
// The mismatching checklist rows are reported as row lines.
func unitScanMismatchReport(t *testing.T, root string, run *gaterun.Run) string {
	t.Helper()
	report := grVerifyUnitScanReport(t, root, run, "unit:auth")
	report = strings.Replace(report,
		"unit:auth: ALIGNED — fixture scan\n",
		"unit:auth: MISMATCH (structural) — two retained mismatches\n"+grVerifyAnalysisFields("unit:auth", "P1")+grVerifyAnalysisFields("unit:auth", "P2"), 1)
	report = strings.Replace(report,
		"row decl:promise:auth.core: match — files: contracts.js",
		"row decl:promise:auth.core: mismatch — files: contracts.js", 1)
	report = strings.Replace(report,
		"row surplus:contracts.js: clean — no undeclared behavior",
		"row surplus:contracts.js: surplus — one surplus construct", 1)
	return report
}

// TestUnitScanRetainsMultipleFindings locks the anti-loss contract: one MISMATCH
// verdict carries one finding block per retained mismatch, so a scan that finds
// several Step 1 or Step 5 mismatches does not have to drop or merge them.
func TestUnitScanRetainsMultipleFindings(t *testing.T) {
	root, _, _ := sharedFixture(t)
	grEnableMissionLayout(t, root)
	id := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate")

	grSubmitOK(t, root, id, "unit:auth", unitScanMismatchReport(t, root, mustLoadRun(t, root, id)))

	run := mustLoadRun(t, root, id)
	states, err := gaterun.LoadSessionStates(root, run)
	if err != nil {
		t.Fatal(err)
	}
	var result *gaterun.SessionResult
	for i := range states {
		for _, key := range states[i].Keys {
			if key == "unit:auth" {
				result = states[i].Result
			}
		}
	}
	if result == nil {
		t.Fatal("the unit scan session must be accepted")
	}
	if len(result.Findings) != 2 {
		t.Fatalf("a two-mismatch unit scan must retain two findings, got %d: %+v", len(result.Findings), result.Findings)
	}
	if !strings.HasSuffix(result.Findings[0].ID, "/F1") || !strings.HasSuffix(result.Findings[1].ID, "/F2") {
		t.Fatalf("findings must be numbered in report order, got %q and %q", result.Findings[0].ID, result.Findings[1].ID)
	}
	if result.Findings[0].Severity != "P1" || result.Findings[1].Severity != "P2" {
		t.Fatalf("each finding must keep its own severity, got %q and %q", result.Findings[0].Severity, result.Findings[1].Severity)
	}
}

// TestUnitScanMismatchRequiresAFindingBlock pins the failure path: a MISMATCH
// verdict with no `Problem:` block is rejected instead of being accepted with
// no finding.
func TestUnitScanMismatchRequiresAFindingBlock(t *testing.T) {
	root, _, _ := sharedFixture(t)
	grEnableMissionLayout(t, root)
	id := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate")

	report := "unit:auth: MISMATCH (structural) — no finding block\n"
	for _, class := range unitScanClasses {
		report += fmt.Sprintf("declarations.%s: checked=1 — fixture scan\n", class)
	}
	report += "surplus: found=0 — none\n"
	report += "non_runnable: count=0 — none\n"
	if _, err := grSubmit(t, root, id, "unit:auth", report); err == nil || !strings.Contains(err.Error(), "at least one finding block") {
		t.Fatalf("a MISMATCH without a finding block must be rejected, got %v", err)
	}
}

// TestAlignmentTemplateHasNoHeaderlessFragment pins the alignment template
// invariant: the emitted template is exactly the per-key bodies, so no
// headerless field line follows the per-key blocks. A requirement's example
// belongs to the "Required report lines and values" listing, never to the
// template body. The mandatory unit-scan lines are rendered once, in key
// context.
func TestAlignmentTemplateHasNoHeaderlessFragment(t *testing.T) {
	root := createCLITestRepo(t)
	grEnableMissionLayout(t, root)
	grWriteSpecItems(t, root, "auth", "none", "none", []string{"auth.a", "auth.b"})
	grWriteFile(t, root, "src/auth.go", "package auth\n")
	runID := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate")

	// Lines the pre-fix code appended after the per-key blocks, with no key
	// header of their own.
	fragments := []string{
		"evidence: <value>",
		"deterministic: <true|false>",
		"Part A: <value>",
		"  Problem: <value>",
		"  Impact: <value>",
		"  Suggested direction: <value>",
	}
	item := missionJSON(t, root, runID, "item:auth:auth.a", "item:auth:auth.b").Sessions[0].ReportContract.Template
	if got := strings.Count(item, "item:auth:auth.a:"); got != 1 {
		t.Fatalf("item template must render one block per key, got %d blocks for auth.a:\n%s", got, item)
	}
	for _, fragment := range fragments {
		if strings.Contains(item, "\n"+fragment+"\n") {
			t.Errorf("item template carries a headerless fragment %q:\n%s", fragment, item)
		}
	}

	unit := missionJSON(t, root, runID, "unit:auth").Sessions[0].ReportContract.Template
	for _, class := range unitScanClasses {
		if got := strings.Count(unit, "declarations."+class+": checked=<n> — <result>"); got != 1 {
			t.Errorf("unit template must render declarations.%s exactly once, got %d:\n%s", class, got, unit)
		}
	}
	for _, fragment := range fragments {
		if strings.Contains(unit, "\n"+fragment+"\n") {
			t.Errorf("unit template carries a headerless fragment %q:\n%s", fragment, unit)
		}
	}
}
