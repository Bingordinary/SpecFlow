package main

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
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

func TestGatePrintedCommandsPreservePaths(t *testing.T) {
	for _, path := range []string{"src/Order History.go", "src/a,b.go", "src/Owner's $list,1.go"} {
		t.Run(path, func(t *testing.T) {
			root := createCLITestRepo(t)
			grEnableMissionLayout(t, root)
			grWriteSpec(t, root, "auth")
			grWriteFile(t, root, path, "package auth\n")
			main := "docs/specs/units/candidate/unit_auth.md"
			id := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate")
			var out, stderr bytes.Buffer
			if err := runGateStatus([]string{"--repo-root", root, "--run", id}, &out, &stderr); err != nil {
				t.Fatal(err)
			}
			var command string
			for _, piece := range strings.Split(out.String(), "`") {
				if strings.HasPrefix(piece, "specflowctl gate-mission ") && strings.Contains(piece, "code:") {
					command = piece
					break
				}
			}
			if command == "" {
				t.Fatalf("no assignment in %s", out.String())
			}
			args := printedGateArgs(t, strings.Replace(command, "--format prompt", "--format json", 1))
			out.Reset()
			if err := runGateMission(append(args, "--repo-root", root), &out, &stderr); err != nil {
				t.Fatalf("%s: %v", command, err)
			}
			var mission gateMission
			if err := json.Unmarshal(out.Bytes(), &mission); err != nil {
				t.Fatal(err)
			}
			report := strings.ReplaceAll(grCoBatchedPairedReport(), "src/auth.go", path)
			grWriteFile(t, root, mission.Sessions[0].ReportPath, report)
			args = printedGateArgs(t, mission.Submission)
			for i, arg := range args {
				if arg == "--report" {
					args[i+1] = filepath.Join(root, args[i+1])
				}
			}
			if err := runGateSubmit(append(args, "--repo-root", root), &out, &stderr); err != nil {
				t.Fatalf("%s: %v", mission.Submission, err)
			}
			grSubmitOK(t, root, id, "auth.core", grVerifyItemReport("auth.core", main, path))
			grSubmitOK(t, root, id, "cross", grCrossReport(main, "Description"))
			grFinalizeOK(t, root, id)
			if cache := grReadCache(t, root, "docs/specs/meta/validation/unit/auth/verify_result.md"); !strings.Contains(cache, path) || !strings.Contains(cache, "result: pass") {
				t.Fatalf("missing pass for %s", path)
			}
		})
	}
}
