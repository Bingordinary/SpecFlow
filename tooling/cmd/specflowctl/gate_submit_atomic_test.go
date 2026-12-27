package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/gaterun"
)

func TestGateSubmitTerminalSessionStateNotOverwrittenOnRunStateError(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grEnableMissionLayout(t, repoRoot)
	grWriteSpec(t, repoRoot, "auth")
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")
	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	run := mustLoadRun(t, repoRoot, runID)
	key := "item:auth:auth.core"
	main := "docs/specs/units/candidate/unit_auth.md"
	sessionID := gaterun.SessionID([]string{key})
	report := grVerifyItemReport(key, main, "src/auth.go")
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
