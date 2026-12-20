package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/gaterun"
)

func promiseVerifyRun(unit string) *gaterun.Run {
	return &gaterun.Run{
		Gate:       gaterun.GateVerify,
		TargetKind: gaterun.TargetKindUnit,
		TargetName: unit,
		Target:     "candidate",
	}
}

// TestPrepareValidatePromisePinsRecordsRepairSnapshot pins the pin source a
// failure record uses for repair attribution: the same provider promise
// fingerprints a pass cache records for freshness.
func TestPrepareValidatePromisePinsRecordsRepairSnapshot(t *testing.T) {
	root := t.TempDir()
	writePromiseStateUnit(t, root, "auth", "auth.login_api", "", "login")
	writePromiseStateUnit(t, root, "web", "web.session_api", "auth.login_api", "session")

	fp := promiseFingerprint(t, root, "auth", "auth.login_api")
	run := &gaterun.Run{
		Gate:       gaterun.GateValidate,
		TargetKind: gaterun.TargetKindUnit,
		TargetName: "web",
		Target:     "candidate",
		Refs: []gaterun.Ref{{
			Ref: "unit:auth", PinMode: gaterun.RefPinPromises, PromiseScope: "all",
			PromisePins: []gaterun.SnapshotPromisePin{{ID: "auth.login_api", Fingerprint: fp}},
		}},
	}
	pins, err := prepareValidatePromisePins(root, run)
	if err != nil {
		t.Fatal(err)
	}
	if len(pins) != 1 || pins[0].ID != "auth.login_api" || pins[0].Fingerprint == "" {
		t.Fatalf("pins = %+v", pins)
	}
}

func TestPreparePromiseStateRecordsOwnAndPins(t *testing.T) {
	root := t.TempDir()
	writePromiseStateUnit(t, root, "auth", "auth.login_api", "", "login")
	writePromiseStateUnit(t, root, "web", "web.session_api", "auth.login_api", "session")

	run := promiseVerifyRun("web")
	fp := promiseFingerprint(t, root, "auth", "auth.login_api")
	run.Refs = []gaterun.Ref{{
		Ref: "unit:auth", PinMode: gaterun.RefPinPromises, PromiseScope: "all",
		PromisePins: []gaterun.SnapshotPromisePin{{ID: "auth.login_api", Fingerprint: fp}},
	}}
	state, path, err := preparePromiseState(root, run, "pass", nil)
	if err != nil {
		t.Fatal(err)
	}
	if state == nil {
		t.Fatal("expected promise state, got nil")
	}
	if !strings.HasSuffix(filepath.ToSlash(path), "docs/specs/meta/validation/unit/web/promise_state_candidate.yaml") {
		t.Fatalf("unexpected path: %s", path)
	}
	if len(state.Promises) != 1 || state.Promises[0].ID != "web.session_api" {
		t.Fatalf("own promises = %+v", state.Promises)
	}
	if len(state.Pins) != 1 || state.Pins[0].ID != "auth.login_api" {
		t.Fatalf("pins = %+v", state.Pins)
	}
}

func TestPreparePromiseStateSkipsFailedAndOldFormat(t *testing.T) {
	root := t.TempDir()
	writePromiseStateUnit(t, root, "web", "web.session_api", "", "session")

	state, _, err := preparePromiseState(root, promiseVerifyRun("web"), "fail", nil)
	if err != nil {
		t.Fatal(err)
	}
	if state != nil {
		t.Fatalf("failed run must not record promise state: %+v", state)
	}

	oldSpec := "---\nid: web\nrule_refs: none\n---\n\n## Description\n\nProse.\n\n## Testability / Acceptance Criteria\n\nacceptance_item_set:\n  - id: web.core\n    description: Given X, When Y, Then Z.\n    verification_type: testable\n    verification_surface: api\n    implementation_surface: src/web.go\n    verification_method: test.\n    pass_condition: Passes.\n    runnable: yes\n"
	if err := os.WriteFile(filepath.Join(root, "docs/specs/units/candidate/unit_web.md"), []byte(oldSpec), 0o644); err != nil {
		t.Fatal(err)
	}
	state, _, err = preparePromiseState(root, promiseVerifyRun("web"), "pass", nil)
	if err != nil {
		t.Fatal(err)
	}
	if state != nil {
		t.Fatalf("a non-current-format unit must not record promise state: %+v", state)
	}
}

func TestPreparePromiseStateRejectsMissingDependency(t *testing.T) {
	root := t.TempDir()
	writePromiseStateUnit(t, root, "web", "web.session_api", "auth.login_api", "session")

	_, _, err := preparePromiseState(root, promiseVerifyRun("web"), "pass", nil)
	if err == nil || !strings.Contains(err.Error(), "unresolved depends_on") {
		t.Fatalf("expected missing-dependency error, got %v", err)
	}
}
