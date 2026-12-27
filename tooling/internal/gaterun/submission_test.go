package gaterun

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/judgments"
)

// TestSubmissionCommitRollsBackEveryPreparedWrite simulates a commit failure
// after earlier files were published: an overwritten file must be restored,
// new files must be removed, a newly published judgment record must be
// removed, and directories created by the failed commit must be cleaned up.
func TestSubmissionCommitRollsBackEveryPreparedWrite(t *testing.T) {
	root := t.TempDir()
	stateDir := filepath.Join(root, "state")
	if err := os.MkdirAll(stateDir, 0755); err != nil {
		t.Fatal(err)
	}
	existingPath := filepath.Join(stateDir, "existing.json")
	if err := os.WriteFile(existingPath, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	newPath := filepath.Join(stateDir, "new.json")

	report := "report"
	prepared, err := judgments.Prepare(root, judgments.Record{
		Version:      judgments.RecordVersion,
		Kind:         judgments.Item,
		Unit:         "auth",
		Subject:      "src/a.go",
		SpecContext:  judgments.Digest([]byte("spec")),
		Coverage:     []string{"item:auth:src/a.go"},
		Inputs:       []string{"src/a.go"},
		Dependencies: []judgments.Dependency{{Path: "src/a.go", Hash: "hash"}},
		Protocol:     "proto",
		Verdict:      "ALIGNED",
		Result:       json.RawMessage(`{"verdicts":{"item:auth:src/a.go":"ALIGNED"}}`),
		Report:       report,
		ReportDigest: judgments.Digest([]byte(report)),
		SourceRun:    "20260101-000000-aaaaaa",
	})
	if err != nil {
		t.Fatal(err)
	}
	recordPath, err := judgments.StoredPath(root, prepared.Reference)
	if err != nil {
		t.Fatal(err)
	}

	blockedParent := filepath.Join(root, "blocked")
	if err := os.WriteFile(blockedParent, []byte("not a directory"), 0644); err != nil {
		t.Fatal(err)
	}
	blockedPath := filepath.Join(blockedParent, "child.json")

	plan := &SubmissionPlan{
		repoRoot: root,
		writes: []plannedWrite{
			{path: existingPath, data: []byte("new"), perm: 0644},
			{path: newPath, data: []byte("created"), perm: 0644},
			{path: recordPath, record: &prepared},
			{path: blockedPath, data: []byte("fails"), perm: 0644},
		},
	}
	if err := plan.Commit(); err == nil {
		t.Fatal("commit over an impossible path must fail")
	}

	data, err := os.ReadFile(existingPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "old" {
		t.Fatalf("overwritten file was not restored: %q", data)
	}
	if _, err := os.Stat(newPath); !os.IsNotExist(err) {
		t.Fatalf("newly created file survived rollback: %v", err)
	}
	if _, err := os.Stat(recordPath); !os.IsNotExist(err) {
		t.Fatalf("newly published judgment record survived rollback: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, judgments.Directory)); !os.IsNotExist(err) {
		t.Fatalf("judgment store directory created during the failed commit survived rollback: %v", err)
	}
}
