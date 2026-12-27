package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/gaterun"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validationcache"
)

func sharedFixture(t *testing.T) (string, string, string) {
	t.Helper()
	root := createCLITestRepo(t)
	grEnableMissionLayout(t, root)
	grWriteSpecSurface(t, root, "auth", "contracts.js", "")
	grWriteSpecSurface(t, root, "order", "contracts.js", "")
	a := "docs/specs/units/candidate/unit_auth.md"
	o := "docs/specs/units/candidate/unit_order.md"
	grWriteFile(t, root, "contracts.js", "export function response(token) { return {token}; }\n")

	return root, a, o
}

func sharedSubmit(t *testing.T, root, runID, key, report string) error {
	t.Helper()
	if strings.HasPrefix(key, "unit:") && !strings.Contains(report, "Clause: ") {
		for _, k := range mustLoadRun(t, root, runID).ClauseKeys() {
			report += "\nClause: " + k + " PASS checked fixture behavior\n"
		}
	}
	p := grWriteFile(t, t.TempDir(), "report.md", report)
	var out, errOut bytes.Buffer
	return runGateSubmit([]string{"--repo-root", root, "--run", runID, "--session", gaterun.SessionID([]string{key}), "--keys", key, "--report", p}, &out, &errOut)
}

func sharedFinish(t *testing.T, root, id string) {
	t.Helper()
	run, err := gaterun.Load(root, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, ck := range run.Coverage {
		states, err := gaterun.LoadSessionStates(root, run)
		if err != nil {
			t.Fatal(err)
		}
		covered, _, err := gaterun.CoverageProgress(run, states)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := covered[ck.Key]; ok {
			continue
		}
		var report string
		switch {
		case ck.Kind == gaterun.SessionKindUnit:
			report = grVerifyUnitScanReport(t, root, run, ck.Key)
		case gaterun.IsItemKind(ck.Kind):
			report = grVerifyItemReport(ck.Key, run.RequiredFiles[0], "contracts.js")
		default:
			t.Fatalf("unexpected coverage kind %q", ck.Kind)
		}
		if err := sharedSubmit(t, root, id, ck.Key, report); err != nil {
			t.Fatalf("%s: %v", ck.Key, err)
		}
	}
	var out, errOut bytes.Buffer
	if err := runGateFinalize([]string{"--repo-root", root, "--run", id}, &out, &errOut); err != nil {
		t.Fatal(err)
	}
}

func sharedValidateFixture(t *testing.T, root, unit string) {
	t.Helper()
	entry, err := validationcache.BuildEvidenceEntry(root, "docs/specs/units/candidate/unit_"+unit+".md")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validationcache.WriteCache(root, "unit", unit, withPromiseFormat(t, root, unit, "candidate", validationcache.CacheWrite{Command: "validate", Unit: unit, Mode: "full", Result: "pass", Target: "candidate", Standards: fixtureStandards(t, root), Entries: []validationcache.FileEntry{*entry}})); err != nil {
		t.Fatal(err)
	}
}
