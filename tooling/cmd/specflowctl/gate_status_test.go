package main

import (
	"bytes"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/gaterun"
)

// gateMissionHintRe extracts the key list of every `gate-mission` command the
// next-step hint prints.
var gateMissionHintRe = regexp.MustCompile("gate-mission --run [^ ]+ --keys ([^ `]+)")

// gateStatusHintBatches returns the key batches the hint for one run prints.
func gateStatusHintBatches(t *testing.T, root, runID string) [][]string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if err := runGateStatus([]string{"--repo-root", root, "--run", runID}, &stdout, &stderr); err != nil {
		t.Fatalf("gate-status failed: %v (%s)", err, stderr.String())
	}
	var batches [][]string
	for _, m := range gateMissionHintRe.FindAllStringSubmatch(stdout.String(), -1) {
		batches = append(batches, strings.Split(m[1], ","))
	}
	if len(batches) == 0 {
		t.Fatalf("hint carries no gate-mission command:\n%s", stdout.String())
	}
	return batches
}

// grMission runs gate-mission for one key batch.
func grMission(t *testing.T, root, runID, keys string) error {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if err := runGateMission([]string{"--repo-root", root, "--run", runID, "--keys", keys}, &stdout, &stderr); err != nil {
		return fmt.Errorf("%w (%s)", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func TestGateStatusHintPrintsRunnableBatches(t *testing.T) {
	t.Run("verify splits item and unit kinds", func(t *testing.T) {
		root := createCLITestRepo(t)
		grEnableMissionLayout(t, root)
		grWriteSpecItems(t, root, "auth", "none", "none", []string{"auth.core"})
		grWriteFile(t, root, "src/auth.go", "package auth\n\nfunc Core() {}\n")

		verifyID := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate")
		assertHintBatches(t, root, verifyID)
	})

	t.Run("verify delta has no review batch", func(t *testing.T) {
		root := createCLITestRepo(t)
		grEnableMissionLayout(t, root)
		specPath := grWriteSpecItems(t, root, "auth", "none", "none", []string{"auth.core"})
		main := "docs/specs/units/candidate/unit_auth.md"
		grWriteFile(t, root, "src/auth.go", "package auth\n\nfunc Core() {}\n")

		validateID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate")
		grSubmitValidateSessions(t, root, validateID, main)
		grFinalizeOK(t, root, validateID)
		verifyID := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate")
		grSubmitOK(t, root, verifyID, "auth.core", grVerifyItemReport("auth.core", main, "src/auth.go"))
		grAutoSubmitRemaining(t, root, verifyID)
		grFinalizeOK(t, root, verifyID)

		data, err := os.ReadFile(specPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(specPath, []byte(strings.Replace(string(data), "Prose.", "Prose. Edited.", 1)), 0644); err != nil {
			t.Fatal(err)
		}

		deltaID := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta")
		batches := assertHintBatches(t, root, deltaID)
		for _, batch := range batches {
			if grContainsString(batch, "review") {
				t.Fatalf("a verify delta plan has no review session, got %v", batches)
			}
		}
	})
}

// assertHintBatches pins the hint's shape and acceptability: every printed
// batch must materialize as a real session through gate-mission, and the single
// joined command the old hint printed must be rejected for mixing report kinds.
func assertHintBatches(t *testing.T, root, runID string) [][]string {
	t.Helper()
	batches := gateStatusHintBatches(t, root, runID)
	if len(batches) < 1 {
		t.Fatalf("hint must split the uncovered keys into runnable sessions, got %v", batches)
	}
	run := mustLoadRun(t, root, runID)
	var all []string
	for _, batch := range batches {
		all = append(all, batch...)
	}
	if len(batches) > 1 {
		if _, err := gaterun.BuildSessionSpec(root, run, all); err == nil || !strings.Contains(err.Error(), "mixes report kinds") {
			t.Fatalf("premise: the joined mixed-kind batch must be rejected, got %v", err)
		}
	}
	// gate-mission is the hint's real contract: it rejects a batch that mixes
	// kinds or lenses, or whose design dependency is not yet ready. Materializing
	// every printed batch here proves each printed command actually runs.
	for _, batch := range batches {
		if err := grMission(t, root, runID, strings.Join(batch, ",")); err != nil {
			t.Fatalf("printed batch %v is not runnable: %v", batch, err)
		}
	}
	return batches
}
