package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/gaterun"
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

func TestValidateReplanImportsAcceptedSessions(t *testing.T) {
	root := createValidateRepo(t)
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
	root := createValidateRepo(t)
	grWriteSpec(t, root, "auth")
	spec := "docs/specs/units/candidate/unit_auth.md"

	oldRun := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitValidateSessions(t, root, oldRun, spec)

	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(spec)))
	if err != nil {
		t.Fatal(err)
	}
	grWriteFile(t, root, spec, strings.Replace(string(data), "Prose.", "A new design statement.", 1))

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
