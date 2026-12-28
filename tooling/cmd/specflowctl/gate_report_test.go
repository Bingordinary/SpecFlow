package main

import (
	"strings"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/gaterun"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validatekeys"
)

// TestExtractFindingsSkeletonIndentedEntries is the regression guard for the
// unified report skeleton's finding format: entries live at one indentation
// level under `Findings:` and their detail lines are deeper. A sibling entry
// must open a new finding, never be absorbed as the previous entry's detail.
func TestExtractFindingsSkeletonIndentedEntries(t *testing.T) {
	report := "Findings:\n" +
		"  [P2] src/a.go:1 — advisory issue (actionable)\n" +
		"    spec_context: design says X\n" +
		"  [P0] src/a.go:2 — blocking issue (actionable)\n" +
		"    spec_context: design says Y\n"
	got := extractFindings(report)
	if len(got) != 2 {
		t.Fatalf("expected 2 findings, got %d: %#v", len(got), got)
	}
	if got[0].severity != "P2" || got[1].severity != "P0" {
		t.Fatalf("expected severities P2, P0 — got %s, %s", got[0].severity, got[1].severity)
	}
	if strings.Contains(got[0].detail, "blocking issue") {
		t.Fatalf("first finding's detail swallowed the second finding:\n%s", got[0].detail)
	}
	if !strings.Contains(got[0].detail, "spec_context: design says X") {
		t.Fatalf("first finding's detail lost its own detail line:\n%s", got[0].detail)
	}
	if !strings.Contains(got[1].detail, "spec_context: design says Y") {
		t.Fatalf("second finding's detail lost its own detail line:\n%s", got[1].detail)
	}
}

// TestExtractFindingsUnindentedEntries keeps the flat spelling working: both
// entries at column zero, details indented below them.
func TestExtractFindingsUnindentedEntries(t *testing.T) {
	report := "[P2] src/a.go:1 — advisory issue (actionable)\n" +
		"  spec_context: X\n" +
		"\n" +
		"[P0] src/a.go:2 — blocking issue (actionable)\n" +
		"  spec_context: Y\n"
	got := extractFindings(report)
	if len(got) != 2 || got[0].severity != "P2" || got[1].severity != "P0" {
		t.Fatalf("expected 2 findings P2/P0, got %#v", got)
	}
}

// TestExtractFindingsDeeperQuotedFindingStaysDetail pins the other half of the
// rule: a deeper-indented `[Px]` line is a quoted detail line, not a new
// finding entry.
func TestExtractFindingsDeeperQuotedFindingStaysDetail(t *testing.T) {
	report := "  [P2] src/a.go:1 — advisory issue (actionable)\n" +
		"    spec_context: the spec quotes this older record:\n" +
		"      [P1] src/a.go:2 — quoted from the spec, not a finding\n" +
		"  [P0] src/a.go:3 — real blocking issue (actionable)\n"
	got := extractFindings(report)
	if len(got) != 2 {
		t.Fatalf("expected the deeper quoted line to stay detail — got %d findings: %#v", len(got), got)
	}
	if got[0].severity != "P2" || !strings.Contains(got[0].detail, "[P1] src/a.go:2") {
		t.Fatalf("expected the quoted line in the first finding's detail: %#v", got[0])
	}
	if got[1].severity != "P0" {
		t.Fatalf("expected the second entry to be P0, got %s", got[1].severity)
	}
}

// TestExtractVerdictItemIDMetacharacters verifies the item-id pattern is
// escaped: an id containing a regex metacharacter must not fail compilation
// or alias another id's line.
func TestExtractVerdictItemIDMetacharacters(t *testing.T) {
	spec := &gaterun.SessionSpec{Kind: gaterun.SessionKindItem, CheckKeys: []string{"auth.co(re"}}
	token, _, _, err := extractVerdict(gaterun.TargetKindUnit, spec, "auth.co(re", "- auth.co(re: ALIGNED — src/auth.go:1\n")
	if err != nil {
		t.Fatalf("an item id with a regex metacharacter must not break verdict parsing: %v", err)
	}
	if token != "ALIGNED" {
		t.Fatalf("expected ALIGNED, got %q", token)
	}
}

// TestHasReasonAcceptsCJK guards issue #89: a reason written entirely in CJK
// (with punctuation) is a real reason. The test must not depend on an ASCII
// token being present, or Chinese-language projects get spurious
// "carries no reason" rejections.
func TestHasReasonAcceptsCJK(t *testing.T) {
	line := "4. Acceptance coverage & verifiability: PASS — 见下列四项子检查，正文/附录行为域与验收项双向对应成立，改动点均有承载，无子检查失败。"
	if !hasReason(line, "PASS") {
		t.Fatalf("an all-CJK reason must count as a reason: %q", line)
	}
}

// TestHasReasonRejectsPunctuationOnly pins the other half of the rule: a
// verdict followed by nothing but punctuation still carries no reason.
func TestHasReasonRejectsPunctuationOnly(t *testing.T) {
	for _, line := range []string{
		"4. Acceptance coverage: PASS — 。，！",
		"4. Acceptance coverage: PASS — ---",
		"4. Acceptance coverage: PASS — ",
	} {
		if hasReason(line, "PASS") {
			t.Fatalf("a verdict followed by punctuation only must not count as a reason: %q", line)
		}
	}
}

// TestValidateUnitAcceptanceBodyAcceptsCJKReasons covers the Check 4 sub-check
// call site of hasReason (#89): all-CJK sub-check reasons must validate.
func TestValidateUnitAcceptanceBodyAcceptsCJKReasons(t *testing.T) {
	report := "4a. coverage: PASS — 正文与验收项双向对应成立\n" +
		"4b. correctness: PASS — 改动点均有承载，无遗漏\n" +
		"4e. evidence: PASS — 证据行为域与正文一致\n" +
		"4h. disposition: PASS — 无子检查失败\n"
	if err := validateUnitAcceptanceBody(report); err != nil {
		t.Fatalf("all-CJK sub-check reasons must validate: %v", err)
	}
}

// TestValidateUnitAcceptanceBodyRejectsPunctuationOnlyReason keeps the
// pure-punctuation rejection intact after the #89 widening.
func TestValidateUnitAcceptanceBodyRejectsPunctuationOnlyReason(t *testing.T) {
	report := "4a. coverage: PASS — 。，\n" +
		"4b. correctness: PASS — 改动点均有承载\n" +
		"4e. evidence: PASS — 证据行为域与正文一致\n" +
		"4h. disposition: PASS — 无子检查失败\n"
	if err := validateUnitAcceptanceBody(report); err == nil {
		t.Fatal("a punctuation-only sub-check reason must be rejected")
	}
}

func TestAnalysisEvidenceBlockStopsAtAnalysisFields(t *testing.T) {
	report := "Problem: the declared behavior disagrees\n  Evidence:\n    - spec: declared behavior\n    - code: implemented behavior\n  Impact: the surface cannot be satisfied\n  Fix: align the implementation\n  Root cause: incomplete\n  Suggested direction: code_gap\n  Severity: P1\n  Confidence: high\n"
	got := analysisBlockLines(report, "Evidence")
	want := "- spec: declared behavior|- code: implemented behavior"
	if strings.Join(got, "|") != want {
		t.Fatalf("evidence block = %v, want %s", got, want)
	}
}

func TestParseFindingObjectsBindsValidateObject(t *testing.T) {
	spec := &gaterun.SessionSpec{ValidateObjects: []validatekeys.Key{
		{ID: "item:auth.core:substance", Check: "5"},
		{ID: "item:auth.aux:substance", Check: "5"},
	}}
	out := &parsedReport{Findings: []gaterun.Finding{
		{ID: "run/session/F1", Severity: "P1", AffectedKeys: []string{"5"}},
	}}
	report := "Finding objects: run/session/F1 = item:auth.core:substance\n"
	if err := parseFindingObjects(report, out, spec); err != nil {
		t.Fatal(err)
	}
	if len(out.Findings[0].AffectedObjects) != 1 || out.Findings[0].AffectedObjects[0] != "item:auth.core:substance" {
		t.Fatalf("affected objects = %v", out.Findings[0].AffectedObjects)
	}
	if err := parseFindingObjects("Finding objects: run/session/F1 = item:auth.missing:substance\n", out, spec); err == nil {
		t.Fatal("an unassigned object id was accepted")
	}
}

func TestParseFindingObjectsAcceptsSingleCheckSourceKey(t *testing.T) {
	spec := &gaterun.SessionSpec{ValidateObjects: []validatekeys.Key{
		{ID: "item:auth.core:substance", Check: "5"},
	}}
	out := &parsedReport{Findings: []gaterun.Finding{
		{ID: "run/session/F1", Severity: "P1", SourceKey: "5"},
	}}
	if err := parseFindingObjects("Finding objects: run/session/F1 = item:auth.core:substance\n", out, spec); err != nil {
		t.Fatalf("single-check Finding objects rejected: %v", err)
	}
	if len(out.Findings[0].AffectedObjects) != 1 || out.Findings[0].AffectedObjects[0] != "item:auth.core:substance" {
		t.Fatalf("affected objects = %v", out.Findings[0].AffectedObjects)
	}
}

func TestParseCrossItemKeysRejectsRelationshipAndCrossKeys(t *testing.T) {
	run := &gaterun.Run{
		Gate:          gaterun.GateVerify,
		Relationships: []string{"contract_consistency"},
		Coverage: []gaterun.CoverageKey{
			{Key: "item:auth:auth.core", Kind: gaterun.SessionKindItem},
		},
		CarriedKeys: []string{"relationship:contract_consistency", "item:auth:auth.carried"},
	}
	for _, tc := range []struct {
		name string
		key  string
		ok   bool
	}{
		{"current local key", "item:auth:auth.core", true},
		{"carried local key", "item:auth:auth.carried", true},
		{"relationship key", "relationship:contract_consistency", false},
		{"cross summary key", "cross", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := &parsedReport{}
			report := "Cross-check: 1/1 PASS — consistent\n" +
				"Cross item: contract_consistency = PASS — consistent\n" +
				"Cross item keys: contract_consistency = " + tc.key + "\n"
			err := validateCrossItemBody(run, report, out)
			if tc.ok && err != nil {
				t.Fatalf("local key rejected: %v", err)
			}
			if !tc.ok && err == nil {
				t.Fatalf("non-local key %q was accepted as a consumed local key", tc.key)
			}
		})
	}
}

func TestParseCodeBasisSplitsDocumentedList(t *testing.T) {
	run := &gaterun.Run{TargetKind: gaterun.TargetKindUnit}
	spec := &gaterun.SessionSpec{Kind: gaterun.SessionKindItem, CheckKeys: []string{"item:auth:auth.core"}}
	out := &parsedReport{Verdicts: map[string]string{}}
	report := grVerifyItemBody("item:auth:auth.core", "ALIGNED", "src/auth.go:1") +
		"  Code basis: src/auth.go#Login,src/auth.go#Logout\n"
	if _, err := parseVerifyItemReport(run, spec, report, out); err != nil {
		t.Fatal(err)
	}
	got := out.CodeBasis["item:auth:auth.core"]
	if len(got) != 2 || got[0] != "src/auth.go#Login" || got[1] != "src/auth.go#Logout" {
		t.Fatalf("parsed anchors = %#v, want both list entries", got)
	}
}

func TestParseCrossItemKeysRecordsConsumedKeys(t *testing.T) {
	run := &gaterun.Run{
		Gate:          gaterun.GateVerify,
		Relationships: []string{"contract_consistency"},
		Coverage: []gaterun.CoverageKey{
			{Key: "item:auth:auth.core", Kind: gaterun.SessionKindItem},
		},
	}
	out := &parsedReport{}
	report := "Cross-check: 1/1 PASS — consistent\n" +
		"Cross item: contract_consistency = PASS — consistent\n" +
		"Cross item keys: contract_consistency = item:auth:auth.core\n"
	if err := validateCrossItemBody(run, report, out); err != nil {
		t.Fatal(err)
	}
	keys := out.RelationshipConsumed["contract_consistency"]
	if len(keys) != 1 || keys[0] != "item:auth:auth.core" {
		t.Fatalf("consumed keys = %v", keys)
	}
}
