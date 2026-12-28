package main

import (
	"bytes"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/gaterun"
)

func ownershipCandidate(t *testing.T, root, unit string) {
	t.Helper()
	code := "src/" + unit + ".go"
	grWriteFile(t, root, code, "package demo\n")
	grWriteSpecSurface(t, root, unit, code, "")
}

func ownershipCheckCandidate(t *testing.T, root, unit string) {
	t.Helper()
	id := grPlan(t, root, "--gate", "validate", "--unit", unit, "--target", "candidate")
	run := mustLoadRun(t, root, id)
	for _, key := range run.Coverage {
		session, err := gaterun.BuildSessionSpec(root, run, []string{key.Key})
		if err != nil {
			t.Fatal(err)
		}
		scopes := map[string][]string{}
		for _, check := range session.CheckKeys {
			for _, path := range session.ReadRefs {
				scopes[check] = append(scopes[check], path+": all")
			}
		}
		grSubmitOK(t, root, id, key.Key, grValidateReport(session.CheckKeys, scopes))
	}
	grFinalizeOK(t, root, id)
	currentVerifyFixture(t, root, unit, "candidate", "")
}

// runCandidateGates runs the full candidate validate/verify gate set for a
// unit without publishing it.
func runCandidateGates(t *testing.T, root, name string) {
	t.Helper()
	runID := grPlan(t, root, "--gate", "validate", "--unit", name, "--target", "candidate")
	run := mustLoadRun(t, root, runID)
	for _, ck := range run.Coverage {
		session, err := gaterun.BuildSessionSpec(root, run, []string{ck.Key})
		if err != nil {
			t.Fatal(err)
		}
		scopes := map[string][]string{}
		for _, key := range session.CheckKeys {
			for _, path := range session.ReadRefs {
				scopes[key] = append(scopes[key], path+": all")
			}
		}
		grSubmitOK(t, root, runID, ck.Key, grValidateReport(session.CheckKeys, scopes))
	}
	grFinalizeOK(t, root, runID)
	verify := grPlan(t, root, "--gate", "verify", "--unit", name, "--target", "candidate")
	sharedFinish(t, root, verify)
}

// publishUnitThroughGates runs the full candidate validate/verify gate set and
// publishes the unit to stable — the standard pre-promote fixture.
func publishUnitThroughGates(t *testing.T, root, name string) {
	t.Helper()
	runCandidateGates(t, root, name)
	var out, errOut bytes.Buffer
	if err := runPromote([]string{"--repo-root", root, "--unit", name}, &out, &errOut); err != nil {
		t.Fatalf("publish %s: %v\n%s", name, err, out.String())
	}
}
