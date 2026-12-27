package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/judgments"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specpaths"
)

// procReadCount returns the process's read syscall count, or -1 when the host
// does not expose it.
func procReadCount() int64 {
	data, err := os.ReadFile("/proc/self/io")
	if err != nil {
		return -1
	}
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "syscr:") {
			continue
		}
		value, err := strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(line, "syscr:")), 10, 64)
		if err != nil {
			return -1
		}
		return value
	}
	return -1
}

// saveUnrelatedRecord files one accepted judgment for an item no unit
// declares, so it is reachable only by walking the store's slots.
func saveUnrelatedRecord(t *testing.T, root string, index int, protocol, hash string) {
	t.Helper()
	subject := fmt.Sprintf("extra/file-%04d.go", index)
	if _, err := judgments.Save(root, judgments.Record{
		Version:      judgments.RecordVersion,
		Kind:         judgments.Item,
		Unit:         "orphan",
		Subject:      subject,
		SpecContext:  judgments.Digest([]byte("spec-" + subject)),
		Coverage:     []string{"item:orphan:" + subject},
		Inputs:       []string{"contracts.js"},
		Dependencies: []judgments.Dependency{{Path: "contracts.js", Hash: hash}},
		Protocol:     protocol,
		Verdict:      "ALIGNED",
		Result:       json.RawMessage(`{"verdicts":{}}`),
		Report:       "filler facts",
		ReportDigest: judgments.Digest([]byte("filler facts")),
		SourceRun:    "20260101-000000-filler",
	}); err != nil {
		t.Fatalf("save filler record: %v", err)
	}
}

// measureFreshReads runs the fresh command once to settle any one-time work and
// then returns the reads the next run performs.
func measureFreshReads(t *testing.T, root, unit string) int64 {
	t.Helper()
	if err := runFresh([]string{"--repo-root", root, "--unit", unit}, io.Discard, io.Discard); err != nil {
		t.Fatalf("fresh: %v", err)
	}
	before := procReadCount()
	if before < 0 {
		t.Skip("read accounting needs /proc/self/io")
	}
	if err := runFresh([]string{"--repo-root", root, "--unit", unit}, io.Discard, io.Discard); err != nil {
		t.Fatalf("fresh: %v", err)
	}
	return procReadCount() - before
}

// TestFreshReadsDoNotGrowWithStoreSize pins the freshness report's cost
// invariant: a unit's freshness is decided from the records its own cache
// binds, so filing records for other files must not make the report slower.
func TestFreshReadsDoNotGrowWithStoreSize(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("read accounting needs /proc/self/io")
	}
	root, _, _ := sharedFixture(t)
	runID := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "full", "--relationships", "none")
	// sharedFinish drives every key to accepted and finalizes the run.
	sharedFinish(t, root, runID)

	protocol, err := judgments.VerifySessionFingerprint(root, judgments.ProtocolSessionItem)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := specpaths.FileHash(filepath.Join(root, "contracts.js"))
	if err != nil {
		t.Fatal(err)
	}

	const small = 20
	for i := 0; i < small; i++ {
		saveUnrelatedRecord(t, root, i, protocol, hash)
	}
	before := measureFreshReads(t, root, "auth")

	const large = 1500
	for i := small; i < large; i++ {
		saveUnrelatedRecord(t, root, i, protocol, hash)
	}
	after := measureFreshReads(t, root, "auth")

	t.Logf("fresh reads: %d with %d filed records, %d with %d filed records", before, small, after, large)
	if grew := after - before; grew > 40 {
		t.Fatalf("fresh reads grew by %d (from %d to %d) after filing %d more unrelated records: the freshness report is scanning the store instead of reading the records its cache binds",
			grew, before, after, large-small)
	}
}
