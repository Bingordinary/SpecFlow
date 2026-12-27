package main

import (
	"os/exec"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/gaterun"
)

func TestGateListRoundTrip(t *testing.T) {
	keys := []string{"code:src/a,b.go", "design:auth:src/a,b.go", "code:src/a \"b\".go"}
	got, err := parseGateList(gateList(keys))
	if err != nil || !reflect.DeepEqual(got, keys) {
		t.Fatalf("parsed %q: %v", got, err)
	}
	parsed := &parsedReport{Findings: []gaterun.Finding{{ID: "cross/F1"}}}
	if err := parseFindingAffects("Finding affects: cross/F1 = "+displayGateList(keys), parsed); err != nil || !reflect.DeepEqual(parsed.Findings[0].AffectedKeys, keys) {
		t.Fatalf("finding lost assigned keys: %v (%v)", parsed.Findings, err)
	}
	if id := gaterun.SessionID([]string{keys[2]}); strings.ContainsAny(id, " \t") {
		t.Fatalf("session id would split a finding or observation id: %q", id)
	}
	for _, bad := range []string{"a,,b", "\"abc", "a\nb"} {
		if _, err := parseGateList(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

// Parse the printed commands through a shell using only the test's own
// filenames. The handlers run in-process against the temporary project.
func printedGateArgs(t *testing.T, printed string) []string {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil || runtime.GOOS == "windows" {
		t.Skip("requires POSIX shell")
	}
	out, err := exec.Command("sh", "-c", "set -- "+printed+"; printf '%s\\000' \"$@\"").Output()
	if err != nil {
		t.Fatalf("cannot parse %s: %v", printed, err)
	}
	return strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")[2:]
}
