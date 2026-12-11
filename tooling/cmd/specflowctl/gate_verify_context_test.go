package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/gaterun"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/judgments"
)

func TestVerifyContextReplanCarriesTestAndCalleeEvidence(t *testing.T) {
	root := createCLITestRepo(t)
	grEnableMissionLayout(t, root)
	grWriteSpecSurface(t, root, "auth", "src/auth.go", "")
	grWriteFile(t, root, "src/auth.go", "package auth\n")
	grWriteFile(t, root, "tests/auth_test.go", "package tests\n")
	grWriteFile(t, root, "internal/helper.go", "package internal\n")
	main := "docs/specs/units/candidate/unit_auth.md"

	oldRun := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	oldMission := missionJSON(t, root, oldRun, "auth.core")
	if strings.Contains(strings.Join(oldMission.Sessions[0].ReadRefs, ","), "tests/auth_test.go") || !strings.Contains(strings.Join(oldMission.Constraints, " "), "missing read ref") {
		t.Fatalf("initial mission did not expose the missing-context boundary: %+v", oldMission.Sessions[0])
	}
	oldState, err := grLoadSessionState(root, mustLoadRun(t, root, oldRun), "auth.core")
	if err != nil || oldState.Status != gaterun.SessionPending {
		t.Fatalf("an incomplete report must leave the session pending: state=%+v err=%v", oldState, err)
	}
	if _, err := grSubmitRaw(t, root, oldRun, "auth.core", "Verification could not complete — missing read ref: tests/auth_test.go\n"); err == nil {
		t.Fatal("an incomplete report was accepted as a verdict")
	}

	runID := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate",
		"--replace-open",
		"--inputs-file", grInputsManifest(t, "tests/auth_test.go", "internal/helper.go"))
	if _, err := gaterun.Load(root, oldRun); err == nil {
		t.Fatal("the replaced run is still available")
	}
	newRun := mustLoadRun(t, root, runID)
	spec, err := grBuildSessionSpec(root, newRun, []string{"auth.core"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"tests/auth_test.go", "internal/helper.go"} {
		if !strings.Contains(strings.Join(spec.ReadRefs, ","), want) {
			t.Fatalf("auth.core session lacks discovered evidence %q: %+v", want, spec.ReadRefs)
		}
	}

	detection := strings.Replace(grVerifyItemBody("auth.core", "MISMATCH (acceptance)", "src/auth.go:1 differs"),
		"Part B: skipped — no test files in this fixture", "Part B: B1-B6 checked", 1) +
		grVerifyAnalysisFields("auth.core", "P2") +
		"auth.core: " + main + ": acceptance_item:auth.core\n" +
		"auth.core: src/auth.go: all\n" +
		"auth.core: tests/auth_test.go: all\n" +
		"auth.core: internal/helper.go: all\n"
	grSubmitOK(t, root, runID, "auth.core", detection)
	grSubmitOK(t, root, runID, "cross", grCrossReport(main, "Description"))
	grFinalizeOK(t, root, runID)
	cache := grReadCache(t, root, "docs/specs/meta/validation/unit/auth/verify_result.md")
	for _, path := range []string{"tests/auth_test.go", "internal/helper.go"} {
		if !strings.Contains(cache, path) {
			t.Fatalf("verify cache lost %s evidence:\n%s", path, cache)
		}
	}
}

func TestVerifyReplanImportsCoBatchedPublicAndDesign(t *testing.T) {
	root := createCLITestRepo(t)
	grWriteSpec(t, root, "auth")
	grWriteFile(t, root, "src/auth.go", "package auth\n")

	oldRun := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	grSubmitKeys(t, root, oldRun, []string{"code:src/auth.go", "design:auth:src/auth.go"}, grCoBatchedPairedReport())

	runID := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	newRun := mustLoadRun(t, root, runID)
	codeState, err := grLoadSessionState(root, newRun, "code:src/auth.go")
	if err != nil || codeState.Status != gaterun.SessionAccepted {
		t.Fatalf("public code judgment was not imported: state=%+v err=%v", codeState, err)
	}
	designState, err := grLoadSessionState(root, newRun, "design:auth:src/auth.go")
	if err != nil || designState.Status != gaterun.SessionAccepted {
		t.Fatalf("design judgment was not imported: state=%+v err=%v", designState, err)
	}
	if designState.ConsumedResultDigests["code:src/auth.go"] != codeState.Result.ReportDigest {
		t.Fatalf("imported design lost its public-consumption digest: %+v", designState.ConsumedResultDigests)
	}
	// The imported design must remain finalizable: its consumed digest is the
	// value gate-finalize re-derives from the dependency state.
	grSubmitOK(t, root, runID, "auth.core", grVerifyItemReport("auth.core", "docs/specs/units/candidate/unit_auth.md", "src/auth.go"))
	grFinalizeOK(t, root, runID, "--result", "pass")
}

// TestVerifyReplanReplacesReusedPublicJudgment pins the replacement boundary: a
// reused canonical judgment is already durable in the judgment store, so an
// accepted design session beside it must not make the next plan demand
// --replace-open. Before the fix, the synthetic accepted state projected from
// the reuse binding was misread as an accepted session without a pending record.
func TestVerifyReplanReplacesReusedPublicJudgment(t *testing.T) {
	root := createCLITestRepo(t)
	grWriteSpec(t, root, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"
	grWriteFile(t, root, "src/auth.go", "package auth\n")

	first := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, root, first, "auth.core", grVerifyItemReport("auth.core", main, "src/auth.go"))
	grSubmitKeys(t, root, first, []string{"code:src/auth.go", "design:auth:src/auth.go"}, grCoBatchedPairedReport())
	grFinalizeOK(t, root, first, "--result", "pass")

	second := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	run := mustLoadRun(t, root, second)
	binding, ok := run.Records["code:src/auth.go"]
	if !ok || binding.Source != "reused" {
		t.Fatalf("expected the finalized public record to be reused, got %+v", binding)
	}
	grSubmitOK(t, root, second, "design:auth:src/auth.go", grDefaultQualityReport(run, *run.CoverageByKey("design:auth:src/auth.go")))

	third, err := grPlanRaw(root, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	if err != nil {
		t.Fatalf("a reused canonical judgment blocked replacement: %v", err)
	}
	if third == second {
		t.Fatal("the replacement plan reused the old run id")
	}
	if _, err := gaterun.Load(root, second); err == nil {
		t.Fatal("the replaced run survived")
	}
}

func TestVerifyReplanDoesNotImportOverChangedCode(t *testing.T) {
	root := createCLITestRepo(t)
	grEnableMissionLayout(t, root)
	grWriteSpecSurface(t, root, "auth", "src/auth.go", "")
	grWriteFile(t, root, "src/auth.go", "package auth\n")

	oldRun := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, root, oldRun, "auth.core", grVerifyItemReport("auth.core", "docs/specs/units/candidate/unit_auth.md", "src/auth.go"))
	grWriteFile(t, root, "src/auth.go", "package auth\n\n// changed\n")

	runID := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	state, err := grLoadSessionState(root, mustLoadRun(t, root, runID), "auth.core")
	if err != nil {
		t.Fatal(err)
	}
	if state.Status == gaterun.SessionAccepted {
		t.Fatalf("item judgment was imported over changed code: %+v", state)
	}
}

// TestVerifyReplanDoesNotImportOverNewSurfaceFile pins the current-required-
// evidence precondition: a directory implementation_surface that gained a file
// after the judgment was accepted must re-run the item, even though every file
// the old judgment read is unchanged.
func TestVerifyReplanDoesNotImportOverNewSurfaceFile(t *testing.T) {
	root := createCLITestRepo(t)
	grEnableMissionLayout(t, root)
	specPath := grWriteSpecSurface(t, root, "auth", "src", "")
	grWriteFile(t, root, "src/auth.go", "package auth\n")

	oldRun := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, root, oldRun, "auth.core", grVerifyItemRegionReport("auth.core", specPath, "src/auth.go"))

	grWriteFile(t, root, "src/extra.go", "package auth\n\nfunc Extra() {}\n")

	runID := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	state, err := grLoadSessionState(root, mustLoadRun(t, root, runID), "auth.core")
	if err != nil {
		t.Fatal(err)
	}
	if state.Status == gaterun.SessionAccepted {
		t.Fatalf("item judgment was imported without reading the newly required src/extra.go: %+v", state)
	}
}

// TestVerifyReplanDoesNotImportInvalidatedRecord pins the canonical-record
// precondition: gate-invalidate --judgment leaves a marker on the public record,
// and a pending copy must not resurrect it.
func TestVerifyReplanDoesNotImportInvalidatedRecord(t *testing.T) {
	root := createCLITestRepo(t)
	grEnableMissionLayout(t, root)
	grWriteSpecSurface(t, root, "auth", "src/auth.go", "")
	grWriteFile(t, root, "src/auth.go", "package auth\n")

	oldRun := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	run := mustLoadRun(t, root, oldRun)
	key := "code:src/auth.go"
	grSubmitKeys(t, root, oldRun, []string{key}, grDefaultQualityReport(run, *run.CoverageByKey(key)))

	run = mustLoadRun(t, root, oldRun)
	binding, ok := run.Records[key]
	if !ok {
		t.Fatalf("accepted public judgment %s has no canonical binding", key)
	}
	if err := judgments.Invalidate(root, binding.Reference, "regression: contradicted by newer evidence"); err != nil {
		t.Fatal(err)
	}

	next := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	state, err := grLoadSessionState(root, mustLoadRun(t, root, next), key)
	if err != nil {
		t.Fatal(err)
	}
	if state.Status == gaterun.SessionAccepted {
		t.Fatalf("invalidated public judgment was imported from the pending store: %+v", state)
	}
}

// TestVerifyReplanHonorsRerunOverPending pins the explicit-override rule: a
// pending judgment must not satisfy a key the new plan names with --rerun.
func TestVerifyReplanHonorsRerunOverPending(t *testing.T) {
	root := createCLITestRepo(t)
	grWriteSpecItems(t, root, "auth", "none", "none", []string{"auth.login"})
	main := "docs/specs/units/candidate/unit_auth.md"
	grWriteFile(t, root, "src/auth.go", "package auth\n\nfunc Login() {}\n")

	fullID := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, root, fullID, "auth.login", grVerifyItemRegionReport("auth.login", main, "src/auth.go"))
	grFinalizeOK(t, root, fullID)

	first := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta", "--rerun", "code:src/auth.go")
	firstRun := mustLoadRun(t, root, first)
	grSubmitOK(t, root, first, "code:src/auth.go", grDefaultQualityReport(firstRun, *firstRun.CoverageByKey("code:src/auth.go")))

	second := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta", "--rerun", "code:src/auth.go")
	secondRun := mustLoadRun(t, root, second)
	state, err := grLoadSessionState(root, secondRun, "code:src/auth.go")
	if err != nil {
		t.Fatal(err)
	}
	if state.Status == gaterun.SessionAccepted {
		t.Fatalf("--rerun key was imported from pending instead of re-executing: %+v", state)
	}
	states, err := gaterun.LoadSessionStates(root, secondRun)
	if err != nil {
		t.Fatal(err)
	}
	covered, _, err := gaterun.CoverageProgress(secondRun, states)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := covered["code:src/auth.go"]; ok {
		t.Fatalf("--rerun key is already covered: %+v", covered)
	}
}

func TestValidateReplanImportsAcceptedSessions(t *testing.T) {
	root := createCLITestRepo(t)
	grWriteSpec(t, root, "auth")
	spec := "docs/specs/units/candidate/unit_auth.md"

	oldRun := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitValidateSessions(t, root, oldRun, spec)

	runID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	newRun := mustLoadRun(t, root, runID)
	for _, key := range []string{"document", "design", "acceptance", "external"} {
		state, err := grLoadSessionState(root, newRun, key)
		if err != nil || state.Status != gaterun.SessionAccepted || state.Result == nil {
			t.Fatalf("key %s was not imported: state=%+v err=%v", key, state, err)
		}
		if !strings.HasPrefix(state.ImportedFrom, oldRun+"/") {
			t.Fatalf("key %s lost its import provenance: %+v", key, state)
		}
	}
	if doc, err := grLoadSessionState(root, newRun, "document"); err != nil || doc.Result == nil || doc.Result.Verdicts["1"] == "" || doc.Result.Verdicts["10"] == "" {
		t.Fatalf("imported document group lost its per-check verdicts: %+v err=%v", doc, err)
	}
	grFinalizeOK(t, root, runID)
	pendingDir := filepath.Join(root, "meta", "pending_judgments", "validate", "unit", "auth", "candidate")
	if _, err := os.Stat(pendingDir); !os.IsNotExist(err) {
		t.Fatalf("finalize did not clear the pending judgment store: %v", err)
	}
}

func TestValidateReplanDoesNotImportOverChangedSpec(t *testing.T) {
	root := createCLITestRepo(t)
	grWriteSpec(t, root, "auth")
	spec := "docs/specs/units/candidate/unit_auth.md"

	oldRun := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitValidateSessions(t, root, oldRun, spec)

	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(spec)))
	if err != nil {
		t.Fatal(err)
	}
	grWriteFile(t, root, spec, strings.Replace(string(data), "## Design Narrative\n", "## Design Narrative\n\nA new design statement.\n", 1))

	runID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	newRun := mustLoadRun(t, root, runID)
	for _, key := range []string{"document", "design", "acceptance", "external"} {
		state, err := grLoadSessionState(root, newRun, key)
		if err != nil {
			t.Fatal(err)
		}
		if state.Status == gaterun.SessionAccepted {
			t.Fatalf("key %s was imported over a changed spec", key)
		}
	}
}

func TestGatePlanRefusesToReplaceMissionedRun(t *testing.T) {
	root := createCLITestRepo(t)
	grEnableMissionLayout(t, root)
	grWriteSpecSurface(t, root, "auth", "src/auth.go", "")
	grWriteFile(t, root, "src/auth.go", "package auth\n")

	oldRun := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	_ = missionJSON(t, root, oldRun, "auth.core")

	if _, err := grPlanRaw(root, "--gate", "verify", "--unit", "auth", "--target", "candidate"); err == nil || !strings.Contains(err.Error(), "refused to replace open run") {
		t.Fatalf("expected the missioned open run to be protected, got %v", err)
	}
	newRun := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--replace-open")
	if newRun == oldRun {
		t.Fatal("--replace-open did not plan a new run")
	}
	if _, err := gaterun.Load(root, oldRun); err == nil {
		t.Fatal("--replace-open left the old run behind")
	}
}

func TestGatePlanRefusesAcceptedRunWithoutPendingRecords(t *testing.T) {
	root := createCLITestRepo(t)
	grEnableMissionLayout(t, root)
	grWriteSpecSurface(t, root, "auth", "src/auth.go", "")
	grWriteFile(t, root, "src/auth.go", "package auth\n")

	oldRun := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, root, oldRun, "auth.core", grVerifyItemReport("auth.core", "docs/specs/units/candidate/unit_auth.md", "src/auth.go"))
	if err := os.RemoveAll(filepath.Join(root, "meta", "pending_judgments")); err != nil {
		t.Fatal(err)
	}
	if _, err := grPlanRaw(root, "--gate", "verify", "--unit", "auth", "--target", "candidate"); err == nil || !strings.Contains(err.Error(), "no pending record") {
		t.Fatalf("expected the accepted-without-pending run to be protected, got %v", err)
	}
	_ = grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--replace-open")
}

func TestVerifyReplanImportsAcceptedSessions(t *testing.T) {
	root := createCLITestRepo(t)
	grEnableMissionLayout(t, root)
	grWriteSpecSurface(t, root, "auth", "src/auth.go", "")
	grWriteFile(t, root, "src/auth.go", "package auth\n")
	grWriteFile(t, root, "tests/auth_test.go", "package tests\n")
	grWriteFile(t, root, "internal/helper.go", "package internal\n")
	main := "docs/specs/units/candidate/unit_auth.md"

	oldRun := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate",
		"--inputs-file", grInputsManifest(t, "tests/auth_test.go"))
	accepted := strings.Replace(grVerifyItemReport("auth.core", main, "src/auth.go"),
		"Part B: skipped — no test files in this fixture", "Part B: B1-B6 checked", 1) +
		"auth.core: tests/auth_test.go: all\n"
	grSubmitOK(t, root, oldRun, "auth.core", accepted)
	oldState, err := grLoadSessionState(root, mustLoadRun(t, root, oldRun), "auth.core")
	if err != nil || oldState.Status != gaterun.SessionAccepted {
		t.Fatalf("fixture did not accept the old session: state=%+v err=%v", oldState, err)
	}

	runID := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate",
		"--inputs-file", grInputsManifest(t, "tests/auth_test.go", "internal/helper.go"))
	if _, err := gaterun.Load(root, oldRun); err == nil {
		t.Fatal("the old run survived replanning")
	}
	newState, err := grLoadSessionState(root, mustLoadRun(t, root, runID), "auth.core")
	if err != nil || newState.Status != gaterun.SessionAccepted || newState.Result == nil {
		t.Fatalf("the replacement run did not import the accepted judgment: state=%+v err=%v", newState, err)
	}
	if !strings.HasPrefix(newState.ImportedFrom, oldRun+"/") {
		t.Fatalf("imported state lost its provenance: %+v", newState)
	}
}
