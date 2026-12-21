package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/gaterun"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/judgments"
)

// TestGateSubmitPreflightLeavesNoPartialStateOnInputDrift is the #131
// regression: a submission whose later key fails validation after an earlier
// key would have published its public record and pending files must leave no
// public judgment record, no pending judgment file, no run-state binding, and
// record one input-class rejected attempt the coordinator can act on.
func TestGateSubmitPreflightLeavesNoPartialStateOnInputDrift(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grEnableMissionLayout(t, repoRoot)
	grWriteSpec(t, repoRoot, "auth")
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")
	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	run := mustLoadRun(t, repoRoot, runID)

	keys := []string{"code:src/auth.go", "design:auth:src/auth.go"}
	sessionID := gaterun.SessionID(keys)
	report := grAdaptReport(run, grCoBatchedPairedReport())
	reportPath := grWriteFile(t, t.TempDir(), "report.md", report)

	// Drift a spec region read by the design key after planning. The code key's
	// public record still derives from the unchanged code file, so the old
	// write-interleaved submission published it before the design pending
	// record failed.
	specPath := filepath.Join(repoRoot, "docs", "specs", "units", "candidate", "unit_auth.md")
	specData, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(specData), "Prose.") {
		t.Fatalf("fixture spec lost its narrative sentence:\n%s", specData)
	}
	edited := strings.Replace(string(specData), "Prose.", "Prose edited after plan.", 1)
	if err := os.WriteFile(specPath, []byte(edited), 0644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	err = runGateSubmit([]string{"--repo-root", repoRoot, "--run", runID, "--session", sessionID, "--keys", gateList(keys), "--report", reportPath}, &stdout, &stderr)
	if err == nil {
		t.Fatalf("drifted submission was accepted; stdout=%s", stdout.String())
	}
	if !strings.Contains(err.Error(), "judgment input changed") {
		t.Fatalf("expected the input-drift error, got: %v", err)
	}
	if !strings.Contains(err.Error(), "coordinator must replan") {
		t.Fatalf("error must distinguish the input failure from a fixable report error, got: %v", err)
	}

	after := mustLoadRun(t, repoRoot, runID)
	pending, lerr := gaterun.ListPending(repoRoot, after)
	if lerr != nil {
		t.Fatal(lerr)
	}
	if len(pending) != 0 {
		t.Fatalf("failed submission left pending records behind: %+v", pending)
	}
	if _, ok := after.Records["code:src/auth.go"]; ok {
		t.Fatalf("failed submission left a public binding in run state: %+v", after.Records)
	}
	codeRecords, jerr := judgments.List(repoRoot, judgments.Code)
	if jerr != nil {
		t.Fatal(jerr)
	}
	if len(codeRecords) != 0 {
		t.Fatalf("failed submission left canonical public records behind: %+v", codeRecords)
	}

	state, serr := gaterun.LoadSessionState(repoRoot, after, sessionID)
	if serr != nil {
		t.Fatal(serr)
	}
	if state.Status != gaterun.SessionRejected {
		t.Fatalf("session state = %q, want rejected; %+v", state.Status, state)
	}
	if len(state.Attempts) != 1 {
		t.Fatalf("expected one recorded rejected attempt, got %+v", state.Attempts)
	}
	attempt := state.Attempts[0]
	if attempt.Status != gaterun.SessionRejected || attempt.RejectionKind != gaterun.RejectionKindInput || !strings.Contains(attempt.RejectionReason, "judgment input changed") {
		t.Fatalf("rejected attempt did not record the input-class reason: %+v", attempt)
	}

	var statusOut bytes.Buffer
	if err := runGateStatus([]string{"--repo-root", repoRoot, "--run", runID, "--format", "json"}, &statusOut, &stderr); err != nil {
		t.Fatal(err)
	}
	var view gateRunView
	if err := json.Unmarshal(statusOut.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if len(view.Sessions) != 1 || view.Sessions[0].Status != gaterun.SessionRejected ||
		view.Sessions[0].LastRejectionKind != gaterun.RejectionKindInput {
		t.Fatalf("gate-status did not expose the input-class rejected attempt: %+v", view.Sessions)
	}
	if view.NextAction != "replan" || len(view.ReviewerBatches) != 0 {
		t.Fatalf("gate-status must route an input-class rejection to replan, not re-mission: %+v", view)
	}

	var statusText bytes.Buffer
	if err := runGateStatus([]string{"--repo-root", repoRoot, "--run", runID}, &statusText, &stderr); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(statusText.String(), "replan the run") || strings.Contains(statusText.String(), "gate-mission --run "+runID) {
		t.Fatalf("gate-status text must route the input rejection to replan, not gate-mission:\n%s", statusText.String())
	}

	var missionOut bytes.Buffer
	if err := runGateMission([]string{"--repo-root", repoRoot, "--run", runID, "--keys", gateList(keys), "--format", "prompt"}, &missionOut, &stderr); err == nil {
		t.Fatalf("gate-mission must refuse an input-rejected session, got prompt:\n%s", missionOut.String())
	} else if !strings.Contains(err.Error(), "replan") || !strings.Contains(err.Error(), "cannot be re-missioned") {
		t.Fatalf("gate-mission refusal must direct the coordinator to replan, got: %v", err)
	}
}

// TestGateSubmitDependencyDriftRecordsInputRejection covers input drift caught
// while projecting an accepted public record for a design session: it must be
// recorded as an input-class rejection, not a reviewer-fixable report defect.
func TestGateSubmitDependencyDriftRecordsInputRejection(t *testing.T) {
	root, _, _ := sharedFixture(t)
	runID := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	run := mustLoadRun(t, root, runID)
	designKey := "design:auth:contracts.js"
	grPreparePublic(t, root, run, []string{designKey})
	run = mustLoadRun(t, root, runID)
	var missionOut, missionErr bytes.Buffer
	if err := runGateMission([]string{"--repo-root", root, "--run", runID, "--keys", designKey, "--format", "prompt"}, &missionOut, &missionErr); err != nil {
		t.Fatalf("design mission failed before drift: %v", err)
	}
	grWriteFile(t, root, "contracts.js", "export function response(token) { return {token, extra: true}; }\n")
	report := grDefaultQualityReport(run, *run.CoverageByKey(designKey))
	reportPath := grWriteFile(t, t.TempDir(), "design-report.md", report)
	var stdout, stderr bytes.Buffer
	err := runGateSubmit([]string{"--repo-root", root, "--run", runID, "--session", designKey, "--keys", designKey, "--report", reportPath}, &stdout, &stderr)
	if err == nil {
		t.Fatal("drifted design submission was accepted")
	}
	if !strings.Contains(err.Error(), "input/run-state failure") || !strings.Contains(err.Error(), "coordinator must replan") {
		t.Fatalf("dependency drift must be rejected as input/run-state failure, got: %v", err)
	}
	state, serr := gaterun.LoadSessionState(root, run, designKey)
	if serr != nil {
		t.Fatal(serr)
	}
	if state.Status != gaterun.SessionRejected || len(state.Attempts) != 1 || state.Attempts[0].RejectionKind != gaterun.RejectionKindInput {
		t.Fatalf("dependency drift did not record an input-class rejected attempt: %+v", state.Attempts)
	}
}

// TestGateSubmitSpecDriftDuringSpecBasisRecordsInputRejection covers input
// drift caught while resolving a design report's Spec basis anchors: a changed
// spec is an input failure even when an anchor no longer resolves.
func TestGateSubmitSpecDriftDuringSpecBasisRecordsInputRejection(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grEnableMissionLayout(t, repoRoot)
	specPath := grWriteSpec(t, repoRoot, "auth")
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")
	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	run := mustLoadRun(t, repoRoot, runID)
	keys := []string{"code:src/auth.go", "design:auth:src/auth.go"}
	sessionID := gaterun.SessionID(keys)
	report := grAdaptReport(run, grCoBatchedPairedReport())
	reportPath := grWriteFile(t, t.TempDir(), "report.md", report)
	specData, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(specData), "### Narrative", "### Story", 1)
	if edited == string(specData) {
		t.Fatalf("fixture spec lost its narrative heading:\n%s", specData)
	}
	if err := os.WriteFile(specPath, []byte(edited), 0644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	err = runGateSubmit([]string{"--repo-root", repoRoot, "--run", runID, "--session", sessionID, "--keys", gateList(keys), "--report", reportPath}, &stdout, &stderr)
	if err == nil {
		t.Fatal("spec-drifted submission was accepted")
	}
	if !strings.Contains(err.Error(), "input/run-state failure") || !strings.Contains(err.Error(), "coordinator must replan") {
		t.Fatalf("spec drift during Spec basis validation must be an input failure, got: %v", err)
	}
	state, serr := gaterun.LoadSessionState(repoRoot, run, sessionID)
	if serr != nil {
		t.Fatal(serr)
	}
	if state.Status != gaterun.SessionRejected || len(state.Attempts) != 1 || state.Attempts[0].RejectionKind != gaterun.RejectionKindInput {
		t.Fatalf("spec drift did not record an input-class rejected attempt: %+v", state.Attempts)
	}
}

// TestGateSubmitTerminalSessionStateNotOverwrittenOnRunStateError is the
// terminality regression: a resubmission to an already accepted session must be
// refused before run-state loading or rejection recording can overwrite its
// accepted state, even when another session state file is unreadable.
func TestGateSubmitTerminalSessionStateNotOverwrittenOnRunStateError(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grEnableMissionLayout(t, repoRoot)
	grWriteSpec(t, repoRoot, "auth")
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")
	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	run := mustLoadRun(t, repoRoot, runID)
	key := "code:src/auth.go"
	sessionID := gaterun.SessionID([]string{key})
	report := grDefaultQualityReport(run, *run.CoverageByKey(key))
	if err := sharedSubmit(t, repoRoot, runID, key, report); err != nil {
		t.Fatal(err)
	}
	sessionsDir := filepath.Join(repoRoot, "meta", "gate_runs", runID, "sessions")
	if err := os.WriteFile(filepath.Join(sessionsDir, "broken.json"), []byte("{"), 0644); err != nil {
		t.Fatal(err)
	}
	reportPath := grWriteFile(t, t.TempDir(), "report.md", report)
	var stdout, stderr bytes.Buffer
	err := runGateSubmit([]string{"--repo-root", repoRoot, "--run", runID, "--session", sessionID, "--keys", key, "--report", reportPath}, &stdout, &stderr)
	if err == nil {
		t.Fatal("resubmission to an accepted session was accepted")
	}
	if !strings.Contains(err.Error(), "already accepted (terminal)") {
		t.Fatalf("expected terminal-state refusal, got: %v", err)
	}
	state, serr := gaterun.LoadSessionStateRecord(repoRoot, run, sessionID)
	if serr != nil {
		t.Fatal(serr)
	}
	if state.Status != gaterun.SessionAccepted || len(state.Attempts) != 1 {
		t.Fatalf("accepted terminal state changed: status=%s attempts=%d", state.Status, len(state.Attempts))
	}
}

// TestGateSubmitUnitScanBadRowFileIsReportRejection proves a unit-scan row's
// `files:` declaration is validated as report content: citing a file outside
// the session's read refs is a reviewer-fixable report rejection that can be
// corrected and resubmitted, not an input/run-state failure that forces
// replanning.
func TestGateSubmitUnitScanBadRowFileIsReportRejection(t *testing.T) {
	root, _, _ := sharedFixture(t)
	runID := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	run := mustLoadRun(t, root, runID)
	good := grVerifyUnitScanReport(t, root, run, "unit:auth")
	bad := strings.Replace(good, "files: contracts.js", "files: does-not-exist.js", 1)
	if bad == good {
		t.Fatalf("fixture report lost its row files clause:\n%s", good)
	}
	badPath := grWriteFile(t, t.TempDir(), "bad-report.md", bad)
	var stdout, stderr bytes.Buffer
	err := runGateSubmit([]string{"--repo-root", root, "--run", runID, "--session", "unit:auth", "--keys", "unit:auth", "--report", badPath}, &stdout, &stderr)
	if err == nil {
		t.Fatalf("unit-scan report citing an unknown row file was accepted: %s", stdout.String())
	}
	if !strings.Contains(err.Error(), "does-not-exist.js") || !strings.Contains(err.Error(), "fix the report and re-submit") {
		t.Fatalf("bad row file must be rejected as a fixable report error, got: %v", err)
	}
	if strings.Contains(err.Error(), "replan") {
		t.Fatalf("bad row file must not require replanning the run, got: %v", err)
	}
	state, serr := gaterun.LoadSessionStateRecord(root, run, "unit:auth")
	if serr != nil {
		t.Fatal(serr)
	}
	if state.Status != gaterun.SessionRejected || len(state.Attempts) != 1 || state.Attempts[0].RejectionKind != gaterun.RejectionKindReport || gaterun.InputRejected(state) {
		t.Fatalf("bad row file did not record a report-class rejection: %+v", state)
	}
	goodPath := grWriteFile(t, t.TempDir(), "good-report.md", good)
	stdout.Reset()
	stderr.Reset()
	if err := runGateSubmit([]string{"--repo-root", root, "--run", runID, "--session", "unit:auth", "--keys", "unit:auth", "--report", goodPath}, &stdout, &stderr); err != nil {
		t.Fatalf("corrected report was refused after a report rejection: %v", err)
	}
	after, serr := gaterun.LoadSessionStateRecord(root, run, "unit:auth")
	if serr != nil {
		t.Fatal(serr)
	}
	if after.Status != gaterun.SessionAccepted || len(after.Attempts) != 2 {
		t.Fatalf("corrected submission state = %+v, want accepted with 2 attempts", after)
	}
}

// TestGateSubmitRefusesInputRejectedResubmission proves an input-rejected
// session cannot be accepted by resubmitting after the drifted input is
// restored; the coordinator must replan the run instead.
func TestGateSubmitRefusesInputRejectedResubmission(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grEnableMissionLayout(t, repoRoot)
	specPath := grWriteSpec(t, repoRoot, "auth")
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")
	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	run := mustLoadRun(t, repoRoot, runID)
	keys := []string{"code:src/auth.go", "design:auth:src/auth.go"}
	sessionID := gaterun.SessionID(keys)
	report := grAdaptReport(run, grCoBatchedPairedReport())
	reportPath := grWriteFile(t, t.TempDir(), "report.md", report)
	specData, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(specData), "Prose.", "Prose edited after plan.", 1)
	if edited == string(specData) {
		t.Fatalf("fixture spec lost its narrative sentence:\n%s", specData)
	}
	if err := os.WriteFile(specPath, []byte(edited), 0644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	err = runGateSubmit([]string{"--repo-root", repoRoot, "--run", runID, "--session", sessionID, "--keys", gateList(keys), "--report", reportPath}, &stdout, &stderr)
	if err == nil {
		t.Fatal("drifted submission was accepted")
	}
	if !strings.Contains(err.Error(), "input/run-state failure") {
		t.Fatalf("expected an input-class rejection, got: %v", err)
	}
	if err := os.WriteFile(specPath, specData, 0644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	err = runGateSubmit([]string{"--repo-root", repoRoot, "--run", runID, "--session", sessionID, "--keys", gateList(keys), "--report", reportPath}, &stdout, &stderr)
	if err == nil {
		t.Fatal("input-rejected session resubmission was accepted")
	}
	if !strings.Contains(err.Error(), "replan") {
		t.Fatalf("expected replan refusal, got: %v", err)
	}
	state, serr := gaterun.LoadSessionStateRecord(repoRoot, run, sessionID)
	if serr != nil {
		t.Fatal(serr)
	}
	if state.Status != gaterun.SessionRejected || len(state.Attempts) != 1 || state.Attempts[0].RejectionKind != gaterun.RejectionKindInput {
		t.Fatalf("input-rejected session state changed: %+v", state)
	}
}
