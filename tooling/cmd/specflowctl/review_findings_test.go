package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReviewFindingsCheckCLIReportsDerivedBlocking(t *testing.T) {
	root := t.TempDir()
	report := filepath.Join(root, "meta/governance_review/scoped_review_report.md")
	if err := os.MkdirAll(filepath.Dir(report), 0o755); err != nil {
		t.Fatal(err)
	}
	content := "## Findings\n\n" +
		"## F-001 (P2, blocking: no) — First gap\n" +
		"Story.\n" +
		"- evidence: framework/commands.md:1\n" +
		"- recommended fix: state owner.\n" +
		"- blocking: no\n\n" +
		"## F-002 (P3, blocking: no) — Second gap\n" +
		"Story.\n" +
		"- evidence: framework/commands.md:2\n" +
		"- recommended fix: clarify line.\n" +
		"- blocking: no\n"
	if err := os.WriteFile(report, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	err := runReview([]string{"findings-check", "--repo-root", root, "--file", "meta/governance_review/scoped_review_report.md"}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("findings-check failed: %v\nstderr=%s", err, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{
		"F-001: P2 -> blocking: no",
		"F-002: P3 -> blocking: no",
		"blocking_findings: none",
		"any_blocking: no",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected output %q, got:\n%s", want, out)
		}
	}
}

func TestReviewFindingsCheckCLIReportsBlockingFindings(t *testing.T) {
	root := t.TempDir()
	report := filepath.Join(root, "report.md")
	content := "## Findings\n\n" +
		"## F-001 (P1, blocking: yes) — Blocking gap\n" +
		"Story.\n" +
		"- evidence: framework/commands.md:1\n" +
		"- recommended fix: state owner.\n" +
		"- blocking: yes\n"
	if err := os.WriteFile(report, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if err := runReview([]string{"findings-check", "--repo-root", root, "--file", "report.md"}, &stdout, &stderr); err != nil {
		t.Fatalf("findings-check failed: %v", err)
	}
	out := stdout.String()
	for _, want := range []string{
		"F-001: P1 -> blocking: yes",
		"blocking_findings: F-001",
		"any_blocking: yes",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected output %q, got:\n%s", want, out)
		}
	}
}

func TestReviewFindingsCheckCLIRejectsBlockingMismatch(t *testing.T) {
	root := t.TempDir()
	report := filepath.Join(root, "report.md")
	content := "## Findings\n\n" +
		"## F-001 (P2, blocking: yes) — Wording gap\n" +
		"Story.\n" +
		"- evidence: framework/commands.md:1\n" +
		"- recommended fix: state owner.\n" +
		"- blocking: yes\n"
	if err := os.WriteFile(report, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	err := runReview([]string{"findings-check", "--repo-root", root, "--file", "report.md"}, &stdout, &stderr)
	if err == nil {
		t.Fatalf("expected findings-check rejection, got nil")
	}
	out := stdout.String()
	if !strings.Contains(out, "F-001: severity P2 requires blocking: no, heading declares blocking: yes") {
		t.Fatalf("expected mismatch diagnostic naming finding and required value, got:\n%s", out)
	}
}
