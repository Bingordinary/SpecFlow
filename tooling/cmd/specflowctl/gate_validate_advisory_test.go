package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/gaterun"
)

// TestValidateNonBlockingAdvisory: a validate P2 finding is a non-blocking
// advisory. It is recorded in the cache (p2_count) with the gate result PASS,
// it never blocks promote, and a delta run carries it with its check's carried
// judgment instead of re-raising it.
func TestValidateNonBlockingAdvisory(t *testing.T) {
	root := createValidateRepo(t)
	main := grWriteSpec(t, root, "auth")
	runID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--relationships", "none")
	grSubmitOK(t, root, runID, "document", grValidateReport([]string{"1", gaterun.ConsistencyCheck}, map[string][]string{
		"1": {main + ": Description"},
		"3": {main + ": Acceptance Items"},
		"6": {main + ": Acceptance Items"},
	}))
	advisory := "[P2] " + main + ": Description — the same statement is carried twice (actionable)\n" +
		"  problem: the same invariant is stated in two places\n" +
		"  evidence: \"invariants: [core]\" — Promises\n" +
		"  impact: a future edit must land in two places or reopen a contradiction\n" +
		"  fix: keep the statement once, in the promise\n"
	grSubmitOK(t, root, runID, "design", "2. Design soundness: PASS — ok\n3. Scope integrity: PASS — checked\n4. Evidence-driven vs design-driven consistency: PASS — ok\n\n"+
		advisory+"check-2: "+main+": Description\ncheck-4: "+main+": Description\n"+grFindingAffects(runID, "design", 1)+"\n")
	grSubmitOK(t, root, runID, "acceptance", grValidateReport([]string{"5"}, map[string][]string{"5": {main + ": Acceptance Items"}}))
	grSubmitOK(t, root, runID, "external", grDependenciesReport(map[string][]string{
		"7": {main + ": Description"},
		"8": {main + ": Description"},
	}))
	grSubmitClarity(t, root, runID, main)
	// The advisory does not require a synthesis and never blocks: the run
	// finalizes directly with the P2 recorded.
	planned := mustLoadRun(t, root, runID)
	states, err := gaterun.LoadSessionStates(root, planned)
	if err != nil {
		t.Fatal(err)
	}
	if action := gateNextAction(planned, states, nil); action != "finalize" {
		t.Fatalf("a P2-only validate run finalizes without a synthesis, got %q", action)
	}
	grFinalizeOK(t, root, runID, "--result", "pass", "--p2-count", "1")
	cache := grReadCache(t, root, "docs/specs/meta/validation/unit/auth/validate_result.md")
	if !strings.Contains(cache, "p2_count: 1") || !strings.Contains(cache, "blocking: false") {
		t.Fatalf("expected a passing cache recording the P2 advisory, got:\n%s", cache)
	}
	if !strings.Contains(cache, "result: pass") {
		t.Fatalf("a P2 advisory must not block the gate, got:\n%s", cache)
	}
	if !strings.Contains(cache, "actionable_count: 1") || !strings.Contains(cache, "needs_decision_count: 0") {
		t.Fatalf("expected the cache to record the actionable resolution count, got:\n%s", cache)
	}
}

// TestValidateResolutionCountsMix pins that the finalized cache partitions the
// retained findings into actionable_count and needs_decision_count,
// including non-blocking advisories.
func TestValidateResolutionCountsMix(t *testing.T) {
	root := createValidateRepo(t)
	main := grWriteSpec(t, root, "auth")
	runID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--relationships", "none")
	grSubmitOK(t, root, runID, "document", grValidateReport([]string{"1", gaterun.ConsistencyCheck}, map[string][]string{
		"1": {main + ": Description"},
		"3": {main + ": Acceptance Items"},
		"6": {main + ": Acceptance Items"},
	}))
	actionable := "[P2] " + main + ": Description — the same statement is carried twice (actionable)\n" +
		"  problem: the same invariant is stated in two places\n" +
		"  evidence: \"invariants: [core]\" — Promises\n" +
		"  impact: a future edit must land in two places or reopen a contradiction\n" +
		"  fix: keep the statement once, in the promise\n"
	decision := "[P2] " + main + ": Description — the duplicate statement has no declared owner (needs_decision)\n" +
		"  problem: the duplicate statement does not say which copy is authoritative\n" +
		"  evidence: \"invariants: [core]\" — Promises\n" +
		"  impact: a future edit cannot tell which statement to keep\n" +
		"  decision: which copy is authoritative?\n" +
		"  options:\n" +
		"    - keep the promise statement\n" +
		"    - keep the narrative statement\n"
	report := "2. Design soundness: PASS — ok\n3. Scope integrity: PASS — checked\n4. Evidence-driven vs design-driven consistency: PASS — ok\n\n" +
		actionable + decision +
		"check-2: " + main + ": Description\ncheck-4: " + main + ": Description\n" + grFindingAffects(runID, "design", 1) + "\n" +
		"Finding affects: " + grRunFindingID(runID, "design", 2) + " = 2,4\n"
	grSubmitOK(t, root, runID, "design", report)
	grSubmitOK(t, root, runID, "acceptance", grValidateReport([]string{"5"}, map[string][]string{"5": {main + ": Acceptance Items"}}))
	grSubmitOK(t, root, runID, "external", grDependenciesReport(map[string][]string{
		"7": {main + ": Description"},
		"8": {main + ": Description"},
	}))
	grSubmitClarity(t, root, runID, main)
	grFinalizeOK(t, root, runID)
	cache := grReadCache(t, root, "docs/specs/meta/validation/unit/auth/validate_result.md")
	if !strings.Contains(cache, "p2_count: 2") || !strings.Contains(cache, "actionable_count: 1") || !strings.Contains(cache, "needs_decision_count: 1") {
		t.Fatalf("expected the cache to record both resolution counts, got:\n%s", cache)
	}
	if !strings.Contains(cache, "result: pass") || !strings.Contains(cache, "blocking: false") {
		t.Fatalf("both P2 findings are non-blocking advisories, got:\n%s", cache)
	}
}

// TestValidateReplanDeduplicatesCrossGroupFinding pins the import invariant:
// a pending import decomposes one multi-group validate session into single-key
// sessions, and a finding that affects checks in two groups must still reach
// the cache once. Counting it twice inflates p2_count and the advisory carry.
func TestValidateReplanDeduplicatesCrossGroupFinding(t *testing.T) {
	root := createValidateRepo(t)
	main := grWriteSpec(t, root, "auth")
	first := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--relationships", "none")

	keys := []string{"document", "design", "acceptance", "external"}
	sessionID := gaterun.SessionID(keys)
	const reportMarker = "unique-imported-report-copy"
	var b strings.Builder
	for _, c := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10"} {
		reason := "checked"
		if c == "1" {
			reason += " " + reportMarker
		}
		fmt.Fprintf(&b, "%s. %s: PASS — %s\n", c, grCheckNames[c], reason)
		if c == "5" {
			for _, sub := range []string{"5a", "5b", "5e", "5h"} {
				fmt.Fprintf(&b, "  %s. Required acceptance sub-check: PASS — checked\n", sub)
			}
		}
	}
	b.WriteString("\n[P2] " + main + ": Description — repeated statement (actionable)\n")
	b.WriteString("  problem: the same statement appears twice\n")
	b.WriteString("  evidence: \"invariants: [core]\"\n")
	b.WriteString("  impact: a later edit must change both places\n")
	b.WriteString("  fix: keep it once\n")
	fmt.Fprintf(&b, "Finding affects: %s/%s/F1 = 2,5\n", first, sessionID)
	for _, c := range []string{"1", "2", "3", "4", "10"} {
		fmt.Fprintf(&b, "check-%s: %s: Description\n", c, main)
	}
	fmt.Fprintf(&b, "check-5: %s: Acceptance Items\n", main)
	fmt.Fprintf(&b, "check-6: %s: Acceptance Items\n", main)
	for _, c := range []string{"7", "8", "9"} {
		fmt.Fprintf(&b, "check-%s: %s: Description\n", c, main)
	}
	grSubmitKeys(t, root, first, keys, b.String())

	second := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--relationships", "none")
	run := mustLoadRun(t, root, second)
	states, err := gaterun.LoadSessionStates(root, run)
	if err != nil {
		t.Fatal(err)
	}
	copies := 0
	for _, state := range states {
		if state.Status != gaterun.SessionAccepted || state.Result == nil {
			continue
		}
		for _, finding := range state.Result.Findings {
			if finding.ID == first+"/"+sessionID+"/F1" {
				copies++
			}
		}
	}
	if copies < 2 {
		t.Fatalf("fixture did not split the cross-group finding across pending records: %d copies", copies)
	}
	grFinalizeOK(t, root, second)
	cache := grReadCache(t, root, "docs/specs/meta/validation/unit/auth/validate_result.md")
	if !strings.Contains(cache, "p2_count: 1") || strings.Contains(cache, "p2_count: 2") {
		t.Fatalf("cross-group advisory was not deduplicated in the cache:\n%s", cache)
	}
	if got := strings.Count(cache, reportMarker); got != 1 {
		t.Fatalf("one accepted report must render once in the cache body; marker appears %d times:\n%s", got, cache)
	}
}

func grFindingAffects(runID, session string, n int) string {
	return "Finding affects: " + grRunFindingID(runID, session, n) + " = 2"
}

// TestValidateP3RequiresFactAnchor: a unit-validate P3 finding is reportable
// only with a reproducible fact anchor (framework/severity_policy.md §10.2).
func TestValidateP3RequiresFactAnchor(t *testing.T) {
	root := createValidateRepo(t)
	main := grWriteSpec(t, root, "auth")
	runID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--relationships", "none")
	grSubmitOK(t, root, runID, "document", grValidateReport([]string{"1", gaterun.ConsistencyCheck}, map[string][]string{
		"1": {main + ": Description"},
		"3": {main + ": Acceptance Items"},
		"6": {main + ": Acceptance Items"},
	}))
	block := "[P3] " + main + ": Description — a localized wording gap (actionable)\n" +
		"  problem: one sentence is worded loosely\n" +
		"  evidence: \"the loosely worded sentence\"\n" +
		"  impact: a reader may need a second pass\n" +
		"  fix: tighten the sentence\n"
	report := "2. Design soundness: PASS — ok\n3. Scope integrity: PASS — checked\n4. Evidence-driven vs design-driven consistency: PASS — ok\n\n" +
		block + "check-2: " + main + ": Description\ncheck-4: " + main + ": Description\n" + grFindingAffects(runID, "design", 1) + "\n"
	if _, err := grSubmitRaw(t, root, runID, "design", report); err == nil || !strings.Contains(err.Error(), "fact_anchor") {
		t.Fatalf("a validate P3 without fact_anchor must be rejected, got %v", err)
	}
	anchored := strings.Replace(block, "  fix: tighten the sentence\n", "  fix: tighten the sentence\n  fact_anchor: the sentence uses \"loosely\" without naming the condition\n", 1)
	report = "2. Design soundness: PASS — ok\n3. Scope integrity: PASS — checked\n4. Evidence-driven vs design-driven consistency: PASS — ok\n\n" +
		anchored + "check-2: " + main + ": Description\ncheck-4: " + main + ": Description\n" + grFindingAffects(runID, "design", 1) + "\n"
	grSubmitOK(t, root, runID, "design", report)
}

// TestVerifyP2OnlyRunFinalizesWithoutSynthesis proves a verify run carrying
// only a non-blocking P2 finding does not require a final synthesis session and
// can still write a passing cache.
func TestVerifyP2OnlyRunFinalizesWithoutSynthesis(t *testing.T) {
	root, main, _ := sharedFixture(t)
	id := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--relationships", "none")
	run := mustLoadRun(t, root, id)
	for _, ck := range run.Coverage {
		var report string
		switch ck.Kind {
		case gaterun.SessionKindItem:
			report = grVerifyMismatchReport(ck.Key, main, "contracts.js", "P2")
		case gaterun.SessionKindUnit:
			report = grVerifyUnitScanReport(t, root, run, ck.Key)
		default:
			t.Fatalf("unexpected coverage kind %q", ck.Kind)
		}
		if err := sharedSubmit(t, root, id, ck.Key, report); err != nil {
			t.Fatalf("%s: %v", ck.Key, err)
		}
	}
	states, err := gaterun.LoadSessionStates(root, run)
	if err != nil {
		t.Fatal(err)
	}
	if action := gateNextAction(run, states, nil); action != "finalize" {
		t.Fatalf("a P2-only verify run must finalize without synthesis, got %q", action)
	}
	var out, errOut bytes.Buffer
	if err := runGateFinalize([]string{"--repo-root", root, "--run", id}, &out, &errOut); err != nil {
		t.Fatalf("finalize: %v (%s)", err, errOut.String())
	}
	cache := grReadCache(t, root, "docs/specs/meta/validation/unit/auth/verify_result.md")
	if !strings.Contains(cache, "result: pass") || !strings.Contains(cache, "p2_count: 1") {
		t.Fatalf("expected a passing cache recording the P2 advisory, got:\n%s", cache)
	}
}
