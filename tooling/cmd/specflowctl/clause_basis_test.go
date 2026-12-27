package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/gaterun"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validationcache"
)

const clauseToolRule = `---
rule_id: g_rule_tool
rule_scope: global
---
# Tool constraints
## Clauses
clauses:
  - id: alpha
    applies_when: The unit runs core operations.
    constraint: Core operations must be logged.
  - id: beta
    applies_when: The unit deletes records.
    constraint: Use soft deletion.
  - id: gamma
    applies_when: The unit exports reports.
    constraint: Reports must include status.
`

const clauseAuxRule = `---
rule_id: g_rule_aux
rule_scope: global
---
# Auxiliary constraints
## Clauses
clauses:
  - id: delta
    applies_when: The unit runs auxiliary operations.
    constraint: Auxiliary operations stay bounded.
`

type clauseJudgment struct {
	verdict  string
	evidence string
	basis    []string
}

func clauseJudgmentLines(keys []string, judgments map[string]clauseJudgment) string {
	var b strings.Builder
	for _, key := range keys {
		j, ok := judgments[key]
		if !ok {
			continue
		}
		fmt.Fprintf(&b, "Clause: %s %s %s\n", key, j.verdict, j.evidence)
		for _, anchor := range j.basis {
			fmt.Fprintf(&b, "Clause basis: %s = %s\n", key, anchor)
		}
	}
	return b.String()
}

func writeClauseToolSpec(t *testing.T, root string) string {
	t.Helper()
	content := `---
id: tool
rule_refs: none
---

# tool

## Design Narrative

### Narrative

Core operations are logged and reports include status.

## Promises

promises:
  - id: tool.core
    summary: Core contract.
    source: [Narrative]
    contract: {invariants: [core]}

## Acceptance Items

acceptance_item_set:
  - id: tool.item_a
    promise: tool.core
    source: [Narrative]
    description: Given a caller, When item A runs, Then it is accepted.
    verification_type: testable
    verification_surface: api
    implementation_surface: src
    verification_method: test
    pass_condition: Item A passes.
    runnable: yes
  - id: tool.item_b
    promise: tool.core
    source: [Narrative]
    description: Given a caller, When item B runs, Then it is accepted.
    verification_type: testable
    verification_surface: api
    implementation_surface: src
    verification_method: test
    pass_condition: Item B passes.
    runnable: yes
`
	return grWriteFile(t, root, "docs/specs/units/candidate/unit_tool.md", content)
}

func newClauseToolRepo(t *testing.T) (string, string) {
	t.Helper()
	root := createValidateRepo(t)
	grWriteFile(t, root, "docs/specs/rules/stable/g_rule_tool.md", clauseToolRule)
	spec := writeClauseToolSpec(t, root)
	return root, spec
}

func submitClauseValidateRun(t *testing.T, root, runID, spec string, judgments map[string]clauseJudgment) {
	t.Helper()
	run := mustLoadRun(t, root, runID)
	desc := spec + ": Description"
	accept := spec + ": Acceptance Items"
	front := spec + ": frontmatter"
	reports := map[string]string{
		"document": grValidateReport([]string{"1", gaterun.ConsistencyCheck}, map[string][]string{
			"1":                  {front, desc},
			gaterun.ConsistencyCheck: {spec + ": all"},
		}),
		"design": grValidateReport([]string{"2", "3", "4"}, map[string][]string{
			"2": {desc},
			"3": {accept},
			"4": {desc},
		}),
		"acceptance": grValidateReport([]string{"5"}, map[string][]string{
			"5": {accept},
		}),
	}
	keys := run.ClauseKeys()
	for _, ck := range run.Coverage {
		report, ok := reports[ck.Key]
		if !ok && ck.Key == "external" {
			report = grDependenciesReport(map[string][]string{
				"6": {accept},
				"7": {desc},
				"8": {desc},
			}) + clauseJudgmentLines(keys, judgments)
		}
		if !ok && ck.Key != "external" {
			continue
		}
		grSubmitOK(t, root, runID, ck.Key, report)
	}
}

func baselineClauseToolRun(t *testing.T, root, spec string, judgments map[string]clauseJudgment) string {
	t.Helper()
	id := grPlan(t, root, "--gate", "validate", "--unit", "tool", "--target", "candidate", "--relationships", "none")
	submitClauseValidateRun(t, root, id, spec, judgments)
	grFinalizeOK(t, root, id, "--result", "pass")
	return id
}

func TestValidateClauseEditCarriesUnaffectedClauses(t *testing.T) {
	root, spec := newClauseToolRepo(t)
	judgments := map[string]clauseJudgment{
		"g_rule_tool/alpha": {verdict: "PASS", evidence: "alpha evidence", basis: []string{"item:tool.item_a"}},
		"g_rule_tool/beta":  {verdict: "PASS", evidence: "beta evidence", basis: []string{"item:tool.item_b"}},
		"g_rule_tool/gamma": {verdict: "PASS", evidence: "gamma evidence", basis: []string{"Design Narrative"}},
	}
	baselineClauseToolRun(t, root, spec, judgments)

	replaceInFile(t, spec, "pass_condition: Item B passes.", "pass_condition: Item B passes after edit.")
	deltaID := grPlan(t, root, "--gate", "validate", "--unit", "tool", "--target", "candidate", "--relationships", "none", "--mode", "delta")
	run := mustLoadRun(t, root, deltaID)
	if got := strings.Join(run.ClauseKeys(), ","); got != "g_rule_tool/beta" {
		t.Fatalf("acceptance-item edit reran clauses %v, want only g_rule_tool/beta (notices %v)", run.ClauseKeys(), run.Notices)
	}
	externalSelected := false
	for _, ck := range run.Coverage {
		if ck.Key == "external" {
			externalSelected = true
		}
	}
	if !run.ReviewRules || !externalSelected {
		t.Fatalf("clause work did not select the Check 8 group: review_rules=%v coverage=%v", run.ReviewRules, coverageKeysOf(run))
	}
	submitClauseValidateRun(t, root, deltaID, spec, map[string]clauseJudgment{
		"g_rule_tool/beta": {verdict: "PASS", evidence: "beta evidence after edit", basis: []string{"item:tool.item_b"}},
	})
	grFinalizeOK(t, root, deltaID, "--result", "pass")
	baseline := grReadJudgmentBaseline(t, root, "unit", "tool", "validate")
	if baseline.Clauses["g_rule_tool/alpha"].Evidence != "alpha evidence" || baseline.Clauses["g_rule_tool/gamma"].Evidence != "gamma evidence" {
		t.Fatalf("unaffected clauses did not carry: %+v", baseline.Clauses)
	}
	if baseline.Clauses["g_rule_tool/beta"].Evidence != "beta evidence after edit" {
		t.Fatalf("affected clause did not re-run: %+v", baseline.Clauses)
	}
	if c, err := validationcache.CheckValidate(root, "tool"); err != nil || !c.Fresh {
		t.Fatalf("delta cache is not fresh: %+v %v", c, err)
	}
}

func TestValidateClauseRuleChangeAndNAScope(t *testing.T) {
	root, spec := newClauseToolRepo(t)
	judgments := map[string]clauseJudgment{
		"g_rule_tool/alpha": {verdict: "PASS", evidence: "alpha evidence", basis: []string{"item:tool.item_a"}},
		"g_rule_tool/beta":  {verdict: "NA", evidence: "searched item b", basis: []string{"item:tool.item_b"}},
		"g_rule_tool/gamma": {verdict: "NA", evidence: "searched whole spec", basis: []string{"whole-unit"}},
	}
	baselineClauseToolRun(t, root, spec, judgments)

	rulePath := filepath.Join(root, "docs/specs/rules/stable/g_rule_tool.md")
	replaceInFile(t, rulePath, "Core operations must be logged.", "Core operations must be audited.")
	deltaID := grPlan(t, root, "--gate", "validate", "--unit", "tool", "--target", "candidate", "--relationships", "none", "--mode", "delta")
	run := mustLoadRun(t, root, deltaID)
	if got := strings.Join(run.ClauseKeys(), ","); got != "g_rule_tool/alpha" {
		t.Fatalf("rule clause change reran clauses %v, want only g_rule_tool/alpha", run.ClauseKeys())
	}
	submitClauseValidateRun(t, root, deltaID, spec, map[string]clauseJudgment{
		"g_rule_tool/alpha": {verdict: "PASS", evidence: "alpha evidence after rule change", basis: []string{"item:tool.item_a"}},
	})
	grFinalizeOK(t, root, deltaID, "--result", "pass")
	baseline := grReadJudgmentBaseline(t, root, "unit", "tool", "validate")
	if baseline.Clauses["g_rule_tool/alpha"].Evidence != "alpha evidence after rule change" ||
		baseline.Clauses["g_rule_tool/beta"].Evidence != "searched item b" ||
		baseline.Clauses["g_rule_tool/gamma"].Evidence != "searched whole spec" {
		t.Fatalf("rule-change carry failed: %+v", baseline.Clauses)
	}

	replaceInFile(t, spec, "pass_condition: Item A passes.", "pass_condition: Item A passes after edit.")
	deltaID = grPlan(t, root, "--gate", "validate", "--unit", "tool", "--target", "candidate", "--relationships", "none", "--mode", "delta")
	run = mustLoadRun(t, root, deltaID)
	if got := strings.Join(run.ClauseKeys(), ","); got != "g_rule_tool/alpha,g_rule_tool/gamma" {
		t.Fatalf("NA and item scope change reran clauses %v, want alpha and whole-unit gamma", run.ClauseKeys())
	}
	submitClauseValidateRun(t, root, deltaID, spec, map[string]clauseJudgment{
		"g_rule_tool/alpha": {verdict: "PASS", evidence: "alpha evidence after edit", basis: []string{"item:tool.item_a"}},
		"g_rule_tool/gamma": {verdict: "NA", evidence: "searched whole spec again", basis: []string{"whole-unit"}},
	})
	grFinalizeOK(t, root, deltaID, "--result", "pass")
	baseline = grReadJudgmentBaseline(t, root, "unit", "tool", "validate")
	if baseline.Clauses["g_rule_tool/beta"].Evidence != "searched item b" {
		t.Fatalf("unchanged item-scoped NA clause did not carry: %+v", baseline.Clauses)
	}
	if baseline.Clauses["g_rule_tool/gamma"].Evidence != "searched whole spec again" ||
		baseline.Clauses["g_rule_tool/alpha"].Evidence != "alpha evidence after edit" {
		t.Fatalf("changed clause scope did not re-run: %+v", baseline.Clauses)
	}
}

func TestValidateClauseLegacyMissingBasisFailsClosed(t *testing.T) {
	root, spec := newClauseToolRepo(t)
	judgments := map[string]clauseJudgment{
		"g_rule_tool/alpha": {verdict: "PASS", evidence: "alpha evidence", basis: []string{"item:tool.item_a"}},
		"g_rule_tool/beta":  {verdict: "PASS", evidence: "beta evidence", basis: []string{"item:tool.item_b"}},
		"g_rule_tool/gamma": {verdict: "PASS", evidence: "gamma evidence", basis: []string{"Design Narrative"}},
	}
	baselineClauseToolRun(t, root, spec, judgments)
	// Simulate a legacy clause record with no recorded unit-spec basis.
	cachePath := filepath.Join(root, "docs/specs/meta/validation/unit/tool/validate_result.md")
	data, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	legacy := patchCacheRemoveClauseBasis(t, string(data))
	if err := os.WriteFile(cachePath, []byte(legacy), 0644); err != nil {
		t.Fatal(err)
	}
	replaceInFile(t, spec, "pass_condition: Item A passes.", "pass_condition: Item A passes after edit.")
	deltaID := grPlan(t, root, "--gate", "validate", "--unit", "tool", "--target", "candidate", "--relationships", "none", "--mode", "delta")
	run := mustLoadRun(t, root, deltaID)
	keys := run.ClauseKeys()
	sort.Strings(keys)
	if got := strings.Join(keys, ","); got != "g_rule_tool/alpha,g_rule_tool/beta,g_rule_tool/gamma" {
		t.Fatalf("legacy clause records without basis did not fail closed to all rule clauses: %v", keys)
	}
}

func TestValidateClauseLegacyFailClosedPerRule(t *testing.T) {
	root, spec := newClauseToolRepo(t)
	grWriteFile(t, root, "docs/specs/rules/stable/g_rule_aux.md", clauseAuxRule)
	judgments := map[string]clauseJudgment{
		"g_rule_tool/alpha": {verdict: "PASS", evidence: "alpha evidence", basis: []string{"item:tool.item_a"}},
		"g_rule_tool/beta":  {verdict: "PASS", evidence: "beta evidence", basis: []string{"item:tool.item_b"}},
		"g_rule_tool/gamma": {verdict: "PASS", evidence: "gamma evidence", basis: []string{"Design Narrative"}},
		"g_rule_aux/delta":  {verdict: "PASS", evidence: "delta evidence", basis: []string{"item:tool.item_b"}},
	}
	baselineClauseToolRun(t, root, spec, judgments)
	cachePath := filepath.Join(root, "docs/specs/meta/validation/unit/tool/validate_result.md")
	data, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cachePath, []byte(patchCacheRemoveClauseBasisForKey(t, string(data), "g_rule_tool/alpha")), 0644); err != nil {
		t.Fatal(err)
	}
	replaceInFile(t, spec, "pass_condition: Item A passes.", "pass_condition: Item A passes after edit.")
	deltaID := grPlan(t, root, "--gate", "validate", "--unit", "tool", "--target", "candidate", "--relationships", "none", "--mode", "delta")
	run := mustLoadRun(t, root, deltaID)
	keys := run.ClauseKeys()
	sort.Strings(keys)
	if got := strings.Join(keys, ","); got != "g_rule_tool/alpha,g_rule_tool/beta,g_rule_tool/gamma" {
		t.Fatalf("missing basis did not fail closed to the affected rule's clauses only: %v", keys)
	}
}

var clauseBasisFieldRe = regexp.MustCompile(`,"basis":\[[^\]]*\]`)

func patchCacheRemoveClauseBasis(t *testing.T, cache string) string {
	t.Helper()
	if !strings.Contains(cache, "<!-- GATE_JUDGMENTS_BEGIN\n") || !strings.Contains(cache, "\nGATE_JUDGMENTS_END -->") {
		t.Fatal("cache has no GATE_JUDGMENTS block")
	}
	if !strings.Contains(cache, `"basis":[`) {
		t.Fatal("cache has no recorded clause basis to remove")
	}
	return clauseBasisFieldRe.ReplaceAllString(cache, "")
}

func patchCacheRemoveClauseBasisForKey(t *testing.T, cache, key string) string {
	t.Helper()
	pattern := regexp.MustCompile(`("` + regexp.QuoteMeta(key) + `":\{[^}]*?),"basis":\[[^\]]*\]`)
	if !pattern.MatchString(cache) {
		t.Fatalf("cache has no recorded basis for %s", key)
	}
	return pattern.ReplaceAllString(cache, "$1")
}

func TestValidateClauseReportRequiresResolvableBasis(t *testing.T) {
	root, spec := newClauseToolRepo(t)
	id := grPlan(t, root, "--gate", "validate", "--unit", "tool", "--target", "candidate", "--relationships", "none")
	base := grDependenciesReport(map[string][]string{
		"6": {spec + ": Acceptance Items"},
		"7": {spec + ": Description"},
		"8": {spec + ": Description"},
	})
	without := base + "Clause: g_rule_tool/alpha PASS evidence\nClause: g_rule_tool/beta PASS evidence\nClause: g_rule_tool/gamma PASS evidence\n"
	if _, err := grSubmitRaw(t, root, id, "external", without); err == nil || !strings.Contains(err.Error(), "Clause basis") {
		t.Fatalf("clause report without basis was accepted: %v", err)
	}
	unresolved := base +
		"Clause: g_rule_tool/alpha PASS evidence\nClause basis: g_rule_tool/alpha = No Such Section\n" +
		"Clause: g_rule_tool/beta PASS evidence\nClause basis: g_rule_tool/beta = item:tool.item_b\n" +
		"Clause: g_rule_tool/gamma PASS evidence\nClause basis: g_rule_tool/gamma = item:tool.item_a\n"
	if _, err := grSubmitRaw(t, root, id, "external", unresolved); err == nil || !strings.Contains(err.Error(), "does not resolve") {
		t.Fatalf("clause report with unresolvable basis was accepted: %v", err)
	}
}

func TestValidateClauseMalformedBasisFailsClosedWithChangedPin(t *testing.T) {
	root, spec := newClauseToolRepo(t)
	judgments := map[string]clauseJudgment{
		"g_rule_tool/alpha": {verdict: "PASS", evidence: "alpha evidence", basis: []string{"item:tool.item_a"}},
		"g_rule_tool/beta":  {verdict: "PASS", evidence: "beta evidence", basis: []string{"item:tool.item_b"}},
		"g_rule_tool/gamma": {verdict: "PASS", evidence: "gamma evidence", basis: []string{"Design Narrative"}},
	}
	baselineClauseToolRun(t, root, spec, judgments)
	cachePath := filepath.Join(root, "docs/specs/meta/validation/unit/tool/validate_result.md")
	data, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cachePath, []byte(patchCacheRemoveClauseBasisForKey(t, string(data), "g_rule_tool/alpha")), 0644); err != nil {
		t.Fatal(err)
	}
	rulePath := filepath.Join(root, "docs/specs/rules/stable/g_rule_tool.md")
	replaceInFile(t, rulePath, "Core operations must be logged.", "Core operations must be audited.")
	deltaID := grPlan(t, root, "--gate", "validate", "--unit", "tool", "--target", "candidate", "--relationships", "none", "--mode", "delta")
	run := mustLoadRun(t, root, deltaID)
	keys := run.ClauseKeys()
	sort.Strings(keys)
	if got := strings.Join(keys, ","); got != "g_rule_tool/alpha,g_rule_tool/beta,g_rule_tool/gamma" {
		t.Fatalf("malformed basis on a changed-pin clause did not fail closed to the whole rule: %v", keys)
	}
}

func TestValidateClauseReportInputFailureRecordedAsInput(t *testing.T) {
	root, spec := newClauseToolRepo(t)
	id := grPlan(t, root, "--gate", "validate", "--unit", "tool", "--target", "candidate", "--relationships", "none")
	base := grDependenciesReport(map[string][]string{
		"6": {spec + ": Acceptance Items"},
		"7": {spec + ": Description"},
		"8": {spec + ": Description"},
	})
	report := base +
		"Clause: g_rule_tool/alpha PASS evidence\nClause basis: g_rule_tool/alpha = whole-unit\n" +
		"Clause: g_rule_tool/beta PASS evidence\nClause basis: g_rule_tool/beta = whole-unit\n" +
		"Clause: g_rule_tool/gamma PASS evidence\nClause basis: g_rule_tool/gamma = whole-unit\n"
	if err := os.Remove(spec); err != nil {
		t.Fatal(err)
	}
	_, err := grSubmitRaw(t, root, id, "external", report)
	if err == nil || !strings.Contains(err.Error(), "input/run-state failure") {
		t.Fatalf("unreadable unit spec was not rejected as an input failure: %v", err)
	}
	state, serr := grLoadSessionState(root, mustLoadRun(t, root, id), "external")
	if serr != nil {
		t.Fatal(serr)
	}
	if len(state.Attempts) == 0 {
		t.Fatal("rejected submission recorded no attempt")
	}
	if got := state.Attempts[len(state.Attempts)-1].RejectionKind; got != gaterun.RejectionKindInput {
		t.Fatalf("rejection kind = %q, want %q", got, gaterun.RejectionKindInput)
	}
}
