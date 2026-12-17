package reviewrun

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func findingBlock(id, severity, blocking, title string) string {
	return "## " + id + " (" + severity + ", blocking: " + blocking + ") — " + title + "\n" +
		"The executor cannot know which repair to run next.\n" +
		"- evidence: framework/spec_flow_review.md:1\n" +
		"- recommended fix: state the exact repair owner.\n" +
		"- blocking: " + blocking + "\n"
}

func writeTempFile(path, content string) error {
	return os.WriteFile(path, []byte(content), 0o644)
}

func TestCheckFindingsFileDerivesBlockingAndAnyBlocking(t *testing.T) {
	root := t.TempDir()
	report := filepath.Join(root, "scoped_review_report.md")
	text := "# Scoped Review\n\n" +
		"## Scope mode\n\nscoped_review\n\n" +
		"## Findings\n\n" +
		findingBlock("F-001", "P1", "yes", "Blocking repair gap") + "\n" +
		findingBlock("F-002", "P2", "no", "Non-blocking wording gap") + "\n" +
		findingBlock("F-003", "P0", "yes", "Critical truth gap") + "\n" +
		findingBlock("F-004", "P3", "no", "Minor clarity gap") + "\n" +
		"## Conclusion\n\nscoped_blocked\n"
	if err := writeTempFile(report, text); err != nil {
		t.Fatal(err)
	}
	result := CheckFindingsFile(report)
	if !result.Valid {
		t.Fatalf("expected valid findings check, got diagnostics: %+v", result.Diagnostics)
	}
	if len(result.Findings) != 4 {
		t.Fatalf("expected four findings, got %+v", result.Findings)
	}
	want := map[string]string{
		"F-001": "yes",
		"F-002": "no",
		"F-003": "yes",
		"F-004": "no",
	}
	for _, finding := range result.Findings {
		if want[finding.ID] != finding.Blocking {
			t.Fatalf("expected %s derived blocking %s, got %+v", finding.ID, want[finding.ID], finding)
		}
	}
	if !result.AnyBlocking || strings.Join(result.BlockingFindings, ",") != "F-001,F-003" {
		t.Fatalf("unexpected blocking summary: %+v", result)
	}
}

func TestCheckFindingsFileAllNonBlockingFindingsHaveNoBlocking(t *testing.T) {
	root := t.TempDir()
	report := filepath.Join(root, "scoped_review_report.md")
	text := "## Findings\n\n" +
		findingBlock("F-001", "P2", "no", "First finding") + "\n" +
		findingBlock("F-002", "P3", "no", "Second finding") + "\n" +
		"## Conclusion\n\nscoped_pass\n"
	if err := writeTempFile(report, text); err != nil {
		t.Fatal(err)
	}
	result := CheckFindingsFile(report)
	if !result.Valid {
		t.Fatalf("expected valid findings check, got diagnostics: %+v", result.Diagnostics)
	}
	if result.AnyBlocking || len(result.BlockingFindings) != 0 {
		t.Fatalf("expected no blocking findings, got %+v", result)
	}
}

func TestCheckFindingsFileAcceptsNone(t *testing.T) {
	root := t.TempDir()
	report := filepath.Join(root, "spec_flow_review.md")
	if err := writeTempFile(report, "# Review\n\n## Findings\n\nnone\n\n## Resume\n\nnone\n"); err != nil {
		t.Fatal(err)
	}
	result := CheckFindingsFile(report)
	if !result.Valid || len(result.Findings) != 0 || result.AnyBlocking {
		t.Fatalf("expected valid none findings result, got %+v", result)
	}
}

func TestCheckFindingsFileIgnoresFollowingSectionStartingWithF(t *testing.T) {
	root := t.TempDir()
	report := filepath.Join(root, "scoped_review_report.md")
	if err := writeTempFile(report, "## Findings\n\nnone\n\n## Conclusion\n\nscoped_pass\n\n## Follow-up\n\ntext\n"); err != nil {
		t.Fatal(err)
	}
	result := CheckFindingsFile(report)
	if !result.Valid || len(result.Findings) != 0 || result.AnyBlocking {
		t.Fatalf("expected following section to stay outside Findings, got %+v", result)
	}
}

func TestFindingsCheckRejectsMalformedHeadingAfterValidFinding(t *testing.T) {
	root := t.TempDir()
	report := filepath.Join(root, "scoped_review_report.md")
	text := "## Findings\n\n" +
		findingBlock("F-001", "P2", "no", "Valid finding") + "\n" +
		"## Finding 2 (P1, blocking: yes) — Mistyped heading\n" +
		"Story.\n" +
		"- evidence: framework/commands.md:1\n" +
		"- recommended fix: fix it.\n" +
		"- blocking: yes\n\n" +
		"## Conclusion\n\nscoped_blocked\n"
	if err := writeTempFile(report, text); err != nil {
		t.Fatal(err)
	}
	result := CheckFindingsFile(report)
	if result.Valid || !containsDiagnostic(result.Diagnostics, "malformed finding heading") {
		t.Fatalf("malformed heading after a valid finding must be rejected, got valid=%v diagnostics=%+v", result.Valid, result.Diagnostics)
	}
	if result.AnyBlocking {
		t.Fatalf("invalid findings must not publish a blocking summary: %+v", result)
	}
}

func TestSplitSectionsStopsFindingsAtFollowingNonFindingHeading(t *testing.T) {
	sections := splitSections("## Findings\n\n## F-001 (P2, blocking: no) — Gap\nStory.\n\n## Resume\n\ntext\n")
	if !strings.Contains(sections["Findings"], "## F-001") {
		t.Fatalf("finding heading left the Findings section: %q", sections["Findings"])
	}
	if strings.Contains(sections["Findings"], "Resume") || sections["Resume"] != "text" {
		t.Fatalf("following section was not split out: %+v", sections)
	}
}

func TestSplitSectionsKeepsMalformedHeadingInFindingsForValidation(t *testing.T) {
	sections := splitSections("## Findings\n\n## F-001 (P2, blocking: no) — Gap\nStory.\n\n## Finding 2 (P1, blocking: yes) — Typo\nStory.\n\n## Resume\n\ntext\n")
	if !strings.Contains(sections["Findings"], "## Finding 2") {
		t.Fatalf("malformed finding heading was split out of Findings: %+v", sections)
	}
	if sections["Resume"] != "text" {
		t.Fatalf("following Resume section was not split out: %+v", sections)
	}
	if diagnostics := ValidateFindings(sections["Findings"]); !containsDiagnostic(diagnostics, "malformed finding heading") {
		t.Fatalf("expected validation to reject the malformed heading, got %+v", diagnostics)
	}
}

func TestFindingsCheckRejectsBlockingMismatchWithRequiredValue(t *testing.T) {
	root := t.TempDir()
	report := filepath.Join(root, "spec_flow_review.md")
	text := "## Findings\n\n" +
		"## F-001 (P2, blocking: yes) — Wording gap\n" +
		"Story.\n" +
		"- evidence: framework/commands.md:1\n" +
		"- recommended fix: tighten wording.\n" +
		"- blocking: yes\n"
	if err := writeTempFile(report, text); err != nil {
		t.Fatal(err)
	}
	result := CheckFindingsFile(report)
	if result.Valid {
		t.Fatalf("expected invariant violation for P2 blocking yes, got %+v", result)
	}
	if !containsDiagnostic(result.Diagnostics, "F-001: severity P2 requires blocking: no, heading declares blocking: yes") ||
		!containsDiagnostic(result.Diagnostics, "F-001: severity P2 requires blocking: no, field declares blocking: yes") {
		t.Fatalf("expected mismatch diagnostics naming finding and required value, got %+v", result.Diagnostics)
	}
}

func TestFindingsCheckRejectsHeadingFieldDisagreement(t *testing.T) {
	root := t.TempDir()
	report := filepath.Join(root, "spec_flow_review.md")
	text := "## Findings\n\n" +
		"## F-001 (P2, blocking: no) — Wording gap\n" +
		"Story.\n" +
		"- evidence: framework/commands.md:1\n" +
		"- recommended fix: tighten wording.\n" +
		"- blocking: yes\n"
	if err := writeTempFile(report, text); err != nil {
		t.Fatal(err)
	}
	result := CheckFindingsFile(report)
	if result.Valid {
		t.Fatalf("expected heading/field disagreement to fail, got %+v", result)
	}
	if !containsDiagnostic(result.Diagnostics, "F-001: heading blocking: no disagrees with field blocking: yes") {
		t.Fatalf("expected disagreement diagnostic, got %+v", result.Diagnostics)
	}
}

func TestFindingsCheckRejectsMalformedEnvelope(t *testing.T) {
	cases := []struct {
		name   string
		text   string
		expect string
	}{
		{
			name:   "missing findings section",
			text:   "# Review\n\n## Conclusion\n\nscoped_pass\n",
			expect: "missing ## Findings section",
		},
		{
			name:   "empty findings section",
			text:   "## Findings\n\n\n## Conclusion\n\nscoped_pass\n",
			expect: "Findings section is empty",
		},
		{
			name:   "unexpected content before first heading",
			text:   "## Findings\n\nThere is a problem with the rule.\n",
			expect: "unexpected content in Findings section",
		},
		{
			name:   "malformed heading",
			text:   "## Findings\n\n## F-001 (P2, blocking: no) Wording gap\n",
			expect: "malformed finding heading",
		},
		{
			name:   "duplicate finding id",
			text:   "## Findings\n\n" + findingBlock("F-001", "P2", "no", "First") + "\n" + findingBlock("F-001", "P3", "no", "Second"),
			expect: "duplicate finding id: F-001",
		},
		{
			name: "missing blocking field",
			text: "## Findings\n\n## F-001 (P2, blocking: no) — Gap\n\n" +
				"The executor cannot know the next step.\n" +
				"- evidence: framework/commands.md:1\n" +
				"- recommended fix: fix it.\n",
			expect: "F-001: missing required field: - blocking: no",
		},
		{
			name: "missing evidence field",
			text: "## Findings\n\n## F-001 (P2, blocking: no) — Gap\n\n" +
				"The executor cannot know the next step.\n" +
				"- recommended fix: fix it.\n" +
				"- blocking: no\n",
			expect: "F-001: missing required field: - evidence: <text>",
		},
		{
			name: "empty recommended fix",
			text: "## Findings\n\n## F-001 (P2, blocking: no) — Gap\n\n" +
				"The executor cannot know the next step.\n" +
				"- evidence: framework/commands.md:1\n" +
				"- recommended fix:   \n" +
				"- blocking: no\n",
			expect: "F-001: field - recommended fix must not be empty",
		},
		{
			name: "undefined severity",
			text: "## Findings\n\n## F-001 (P4, blocking: no) — Gap\n\n" +
				"The executor cannot know the next step.\n" +
				"- evidence: framework/commands.md:1\n" +
				"- recommended fix: fix it.\n" +
				"- blocking: no\n",
			expect: "malformed finding heading",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			report := filepath.Join(root, "report.md")
			if err := writeTempFile(report, tc.text); err != nil {
				t.Fatal(err)
			}
			result := CheckFindingsFile(report)
			if result.Valid || !containsDiagnostic(result.Diagnostics, tc.expect) {
				t.Fatalf("expected diagnostic %q, got valid=%v diagnostics=%+v", tc.expect, result.Valid, result.Diagnostics)
			}
		})
	}
}

func TestParseFileRequiresFindingsSection(t *testing.T) {
	_, file, _ := createInitializedRun(t)
	content := mustRead(t, file)
	content = strings.Replace(content, "## Findings\n\nnone\n", "", 1)
	mustWrite(t, file, content)
	if _, err := parseFile(file); err == nil || !strings.Contains(err.Error(), "missing section: Findings") {
		t.Fatalf("expected missing Findings section error, got %v", err)
	}
}

func TestRunStateWithFindingHeadingsRoundTripsAndValidates(t *testing.T) {
	repoRoot, file, now := createInitializedRun(t)
	state := mustParse(t, file)
	state.Findings = findingBlock("F-001", "P2", "no", "Wording gap")
	mustWrite(t, file, renderState(mustConfig(t, FlowSpecFlowReview), state))

	parsed := mustParse(t, file)
	if strings.TrimSpace(parsed.Findings) != strings.TrimSpace(state.Findings) {
		t.Fatalf("finding headings were not preserved by parse/render:\nwant=%q\ngot=%q", state.Findings, parsed.Findings)
	}
	validation := ValidateFile(repoRoot, FlowSpecFlowReview, file, now)
	if !validation.Valid {
		t.Fatalf("expected valid run-state with finding, got diagnostics: %+v", validation.Diagnostics)
	}

	if _, err := Touch(repoRoot, FlowSpecFlowReview, file, now.Add(1)); err != nil {
		t.Fatalf("Touch: %v", err)
	}
	parsed = mustParse(t, file)
	if strings.TrimSpace(parsed.Findings) != strings.TrimSpace(state.Findings) {
		t.Fatalf("Touch dropped finding content: %q", parsed.Findings)
	}

	state = parsed
	state.Findings = "## F-001 (P2, blocking: yes) — Wording gap\nStory.\n- evidence: e\n- recommended fix: f\n- blocking: yes\n"
	mustWrite(t, file, renderState(mustConfig(t, FlowSpecFlowReview), state))
	validation = ValidateFile(repoRoot, FlowSpecFlowReview, file, now)
	if validation.Valid || !containsDiagnostic(validation.Diagnostics, "F-001: severity P2 requires blocking: no, heading declares blocking: yes") {
		t.Fatalf("expected run-validate to reject blocking mismatch, got valid=%v diagnostics=%+v", validation.Valid, validation.Diagnostics)
	}

	state = parsed
	state.Findings = findingBlock("F-001", "P2", "no", "Valid gap") + "\n## Finding 2 (P1, blocking: yes) — Typo\nStory.\n- evidence: e\n- recommended fix: f\n- blocking: yes\n"
	mustWrite(t, file, renderState(mustConfig(t, FlowSpecFlowReview), state))
	validation = ValidateFile(repoRoot, FlowSpecFlowReview, file, now)
	if validation.Valid || !containsDiagnostic(validation.Diagnostics, "malformed finding heading") {
		t.Fatalf("expected run-validate to reject a malformed heading after a valid finding, got valid=%v diagnostics=%+v", validation.Valid, validation.Diagnostics)
	}
}
