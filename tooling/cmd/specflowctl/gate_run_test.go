package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/contenthash"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/gaterun"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/judgments"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validationcache"
)

// ------------------------------------------------------------
// Fixtures and helpers
// ------------------------------------------------------------

// grWriteSpec writes a candidate unit spec with frontmatter and one
// acceptance-bearing section.
func grWriteSpec(t *testing.T, repoRoot, name string) string {
	t.Helper()
	return grWriteSpecWithRefs(t, repoRoot, name, "none", "none")
}

// grWriteSpecWithRefs writes a candidate unit spec whose promise depends on
// the given provider units, with the given rule_refs.
func grWriteSpecWithRefs(t *testing.T, repoRoot, name, providerUnits, ruleRefs string) string {
	t.Helper()
	return grWriteSpecItems(t, repoRoot, name, providerUnits, ruleRefs, []string{name + ".core"})
}

// grWriteSpecItems writes a candidate unit spec with the given acceptance
// item ids (each with implementation_surface src).
func grWriteSpecItems(t *testing.T, repoRoot, name, providerUnits, ruleRefs string, items []string) string {
	t.Helper()
	dir := filepath.Join(repoRoot, "docs/specs/units/candidate")
	os.MkdirAll(dir, 0755)
	path := filepath.Join(dir, "unit_"+name+".md")
	var b strings.Builder
	promiseBlock := fmt.Sprintf("promises:\n  - id: %s.core\n    summary: Core contract.\n    source: [Narrative]\n    contract: {invariants: [core]}", name)
	if providerUnits != "" && !strings.EqualFold(providerUnits, "none") {
		var ids []string
		for _, unit := range strings.Split(providerUnits, ",") {
			unit = strings.Trim(strings.TrimSpace(unit), "[]")
			if unit != "" {
				ids = append(ids, unit+".core")
			}
		}
		if len(ids) > 0 {
			promiseBlock += "\n    depends_on: [" + strings.Join(ids, ", ") + "]"
		}
	}
	fmt.Fprintf(&b, "---\nid: %s\nrule_refs: %s\n---\n\n# %s\n\n## Design Narrative\n### Narrative\n\nProse.\n\n## Promises\n\n%s\n\n## Acceptance Items\n\nacceptance_item_set:\n", name, ruleRefs, name, promiseBlock)
	for _, item := range items {
		fmt.Fprintf(&b, "  - id: %s\n    promise: %s.core\n    source: [Narrative]\n    description: Given a caller, When the behavior runs, Then it is accepted.\n    verification_type: testable\n    verification_surface: api\n    implementation_surface: src\n    verification_method: test\n    pass_condition: Passes.\n    runnable: yes\n", item, name)
	}
	if err := os.WriteFile(path, []byte(b.String()), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

// grWriteSpecSurface writes a candidate unit spec whose single acceptance
// item declares the given implementation_surface (plus optional extra item
// content).
func grWriteSpecSurface(t *testing.T, repoRoot, name, surface, extra string) string {
	t.Helper()
	content := "---\nid: " + name + "\nrule_refs: none\n---\n\n# " + name + "\n\n" +
		"## Design Narrative\n### Narrative\n\nProse.\n\n" +
		"## Promises\n\npromises:\n  - id: " + name + ".core\n    summary: Core contract.\n    source: [Narrative]\n    contract: {invariants: [core]}\n\n" +
		"## Acceptance Items\n\nacceptance_item_set:\n" +
		"  - id: " + name + ".core\n    promise: " + name + ".core\n    source: [Narrative]\n    description: Given a caller, When the behavior runs, Then it is accepted.\n    verification_type: testable\n    verification_surface: api\n    implementation_surface: " + surface + "\n    verification_method: test\n    pass_condition: Passes.\n    runnable: yes\n" + extra
	return grWriteFile(t, repoRoot, "docs/specs/units/candidate/unit_"+name+".md", content)
}

// grWriteFile writes one repo file.
func grWriteFile(t *testing.T, repoRoot, rel, content string) string {
	t.Helper()
	path := filepath.Join(repoRoot, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

// grInputsManifest writes an input manifest outside the repository (scratch
// input, not evidence) and returns its path for --inputs-file.
func grInputsManifest(t *testing.T, values ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "plan_inputs.txt")
	content := strings.Join(values, "\n")
	if content != "" {
		content += "\n"
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

// grFrameworkFixtureSections lists, per fixture framework document, the
// headings the protocol inliner resolves against it (level and full heading
// title). grFrameworkFixtureDoc completes each document with every mechanism
// section the protocol fingerprint declares for the real document, so a
// fixture satisfies both consumers of the framework documents: the mission
// inliner and judgments.Protocol.
var grFrameworkFixtureSections = map[string][]struct {
	level int
	title string
}{
	"unit_validate_checklist.md": {
		{2, "Prerequisite — Read all unit files"},
		{2, "Target-layer applicability"},
		{2, "Execution Rules"},
		{2, "Check 1 — Structural integrity"},
		{2, "Check 2 — Design soundness"},
		{2, "Check 3 — Scope integrity"},
		{2, "Check 4 — Evidence-driven vs design-driven consistency"},
		{2, "Check 5 — Acceptance coverage & correctness"},
		{2, "Check 6 — Affects-source validity"},
		{2, "Check 7 — Cross-unit consistency"},
		{2, "Check 8 — Constraint alignment"},
		{2, "Check 9 — File associations (mechanical)"},
		{2, "Check 10 — Clarity"},
		{2, "Extraction re-verification (Check 2 Step 1, Check 5)"},
		{3, "Severity handling"},
	},
	"rule_validate_checklist.md": {
		{2, "Execution Rules"},
		{2, "Target-layer applicability"},
		{3, "Check 1 — Frontmatter Completeness"},
		{3, "Check 2 — ID/Scope Consistency"},
		{3, "Check 3 — File Path Consistency"},
		{3, "Check 4 — Rule documentation field"},
		{3, "Check 5 — Prohibited Fields"},
		{3, "Check 6 — Rule Body Quality"},
		{2, "Severity handling"},
	},
	"unit_verify_checklist.md": {
		{2, "Prerequisite — Read all unit files"},
		{2, "Target-layer applicability"},
		{2, "Quality Lens Standard"},
		{4, "Dimension 8: Architectural Design Quality"},
		{2, "Step 1 — Structural alignment"},
		{2, "Step 2 — Acceptance alignment"},
		{2, "Step 3 — Scope accuracy"},
		{2, "Step 4 — Retirement verification"},
		{2, "Step 5 — Implementation integrity & surplus detection"},
		{2, "Step 6 — Stub & Placeholder Scan"},
		{2, "Step 7 — First-principles divergence analysis"},
	},
	"verification_scope.md": {
		{3, "The validate delta boundary"},
		{3, "Final synthesis"},
		{3, "Relationship vocabulary"},
	},
	"spec_writing_guide.md": {
		{3, "15.2 Externally observable only"},
	},
	"shared_judgments.md":   {},
	"core/promise_model.md": {},
	"severity_policy.md": {
		{2, "4. Severity Levels"},
		{2, "5. Blocking Relationship"},
		{2, "9. Severity Consistency Check"},
	},
}

// grFrameworkFixtureDoc renders one fixture framework document from the
// explicit protocol section manifest, so every declared judging and
// non-judging heading resolves for both missions and fingerprint checks.
func grFrameworkFixtureDoc(file string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Fixture %s\n\n", strings.TrimSuffix(file, ".md"))
	for _, decl := range judgments.DeclaredProtocolSections(file) {
		fmt.Fprintf(&b, "%s %s\n\nFixture %s.\n\n", strings.Repeat("#", decl.Level), decl.Heading, decl.Heading)
	}
	return b.String()
}

func grEnableMissionLayout(t *testing.T, repoRoot string) {
	t.Helper()
	frameworkRoot := "framework"
	if _, err := os.Stat(filepath.Join(repoRoot, "specflow", "tooling", "manifest.tsv")); err == nil {
		// An installed-project fixture keeps its framework under specflow/.
		frameworkRoot = "specflow/framework"
	} else {
		grWriteFile(t, repoRoot, "tooling/manifest.tsv", "tooling fixture\n")
	}
	for file := range grFrameworkFixtureSections {
		grWriteFile(t, repoRoot, frameworkRoot+"/"+file, grFrameworkFixtureDoc(file))
	}
}

// grPlan runs gate-plan and returns the run id.
func grPlan(t *testing.T, repoRoot string, args ...string) string {
	t.Helper()
	runID, err := grPlanRaw(repoRoot, args...)
	if err != nil {
		t.Fatalf("gate-plan failed: %v", err)
	}
	grFixtureUnits.Store(runID, mustLoadRun(t, repoRoot, runID).TargetName)
	return runID
}

var grFixtureUnits sync.Map

// grGateRunIDs returns the sorted run-directory names under meta/gate_runs.
func grGateRunIDs(t *testing.T, repoRoot string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(repoRoot, "meta", "gate_runs"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		ids = append(ids, entry.Name())
	}
	sort.Strings(ids)
	return ids
}

// grPlanRaw runs gate-plan and returns the run id or an error.
func grPlanRaw(repoRoot string, args ...string) (string, error) {
	var stdout, stderr bytes.Buffer
	full := append([]string{"--repo-root", repoRoot}, args...)
	if stringInList(args, "--unit") && !stringInList(args, "--relationships") {
		full = append(full, "--relationships", "none")
	}
	if err := runGatePlan(full, &stdout, &stderr); err != nil {
		return "", fmt.Errorf("%w (stderr=%s)", err, strings.TrimSpace(stderr.String()))
	}
	for _, line := range strings.Split(stdout.String(), "\n") {
		if after, ok := strings.CutPrefix(line, "Gate run planned: "); ok {
			return strings.TrimSpace(after), nil
		}
	}
	return "", fmt.Errorf("no run id in gate-plan output:\n%s", stdout.String())
}

// grSessionKeys maps a legacy single-session id used by the fixtures to the
// coverage key set the session now submits for: the reserved final key for the
// cross synthesis, the rule check keys for a rule "checks" session, the item
// id stripped from a legacy detect:/analysis: id, or the key itself.
func grSessionKeys(run *gaterun.Run, sessionID string) []string {
	if sessionID == "cross" {
		return []string{"cross"}
	}
	if run.TargetKind == gaterun.TargetKindRule && sessionID == "checks" {
		return []string{"1", "2", "3", "4", "5", "6"}
	}
	sessionID = strings.TrimPrefix(strings.TrimPrefix(sessionID, "detect:"), "analysis:")
	if run.Gate == gaterun.GateVerify {
		for _, ck := range run.Coverage {
			if ck.Kind == gaterun.SessionKindItem && ck.Item == sessionID || ck.Kind == gaterun.SessionKindDesign && ck.File == sessionID {
				return []string{ck.Key}
			}
		}
		for _, key := range run.CarriedKeys {
			if key == "item:"+run.TargetName+":"+sessionID || key == "design:"+run.TargetName+":"+sessionID {
				return []string{key}
			}
		}
	}
	return []string{sessionID}
}

func grAdaptReport(run *gaterun.Run, report string) string {
	if run.Gate != gaterun.GateVerify {
		return report
	}
	keys := append([]string(nil), run.CarriedKeys...)
	for _, ck := range run.Coverage {
		keys = append(keys, ck.Key)
	}
	for _, key := range keys {
		old := ""
		if strings.HasPrefix(key, "item:"+run.TargetName+":") {
			old = strings.TrimPrefix(key, "item:"+run.TargetName+":")
		}
		if strings.HasPrefix(key, "design:"+run.TargetName+":") {
			old = strings.TrimPrefix(key, "design:"+run.TargetName+":")
		}
		if old == "" {
			continue
		}
		report = regexp.MustCompile(`(?m)^([ \t]*-?[ \t]*)`+regexp.QuoteMeta(old)+`:`).ReplaceAllString(report, "${1}"+key+":")
		report = strings.ReplaceAll(report, "File: "+old+"\n", "File: "+key+"\n")
		report = strings.ReplaceAll(report, "Effective status: "+old+" =", "Effective status: "+key+" =")
		report = strings.ReplaceAll(report, run.RunID+"/"+old+"/F", run.RunID+"/"+key+"/F")
		report = strings.ReplaceAll(report, "= "+old+"\n", "= "+key+"\n")
	}
	lines := strings.Split(report, "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, "Finding affects:") {
			prefix, rhs, ok := strings.Cut(line, " = ")
			if ok {
				parts := strings.Split(rhs, ",")
				for j, p := range parts {
					parts[j] = grSessionKeys(run, strings.TrimSpace(p))[0]
				}
				lines[i] = prefix + " = " + strings.Join(parts, ", ")
			}
		}
	}
	return strings.Join(lines, "\n")
}

// grSubmit writes a report to a temp file and runs gate-submit.
func grSubmit(t *testing.T, repoRoot, runID, sessionID, report string) (string, error) {
	t.Helper()
	run, loadErr := gaterun.Load(repoRoot, runID)
	if loadErr == nil {
		if sessionID == "cross" {
			grAutoSubmitRemaining(t, repoRoot, runID)
			report = grWithCrossItems(run, report)
			report = grWithRelationshipEvidence(run, report)
			report = grCompleteCrossReport(t, repoRoot, run, grAdaptReport(run, report))
		}
	}
	if loadErr == nil && len(run.Clauses) > 0 {
		spec, err := gaterun.BuildSessionSpec(repoRoot, run, grSessionKeys(run, sessionID))
		if err == nil && run.JudgesClauses(spec) && !strings.Contains(report, "Clause: ") {
			for _, k := range run.ClauseKeys() {
				report += "\nClause: " + k + " PASS checked fixture behavior\n"
				if run.Gate == gaterun.GateValidate {
					report += "Clause basis: " + k + " = whole-unit\n"
				}
			}
		}
	}
	report = grCompleteFindingDetails(report)
	return grSubmitRaw(t, repoRoot, runID, sessionID, report)
}

// grCompleteFindingDetails fills the unified finding detail block into fixture
// reports that use a bare finding entry. Tests that exercise the report
// contract's rejections use grSubmitRaw directly; ordinary gate-behavior
// fixtures are about the gate, not about repeating the detail block.
func grCompleteFindingDetails(report string) string {
	lines := strings.Split(report, "\n")
	findingLine := regexp.MustCompile(`^([ \t]*)-?[ \t]*\[(P0|P1|P2|P3)\]`)
	var out []string
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		out = append(out, line)
		match := findingLine.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		indent := match[1]
		hasDetail := false
		for j := i + 1; j < len(lines); j++ {
			next := lines[j]
			trimmed := strings.TrimSpace(next)
			if trimmed == "" {
				continue
			}
			nextIndent := next[:len(next)-len(strings.TrimLeft(next, " \t"))]
			if len(nextIndent) <= len(indent) {
				break
			}
			lower := strings.ToLower(trimmed)
			if strings.HasPrefix(lower, "problem:") {
				hasDetail = true
			}
			if strings.HasPrefix(lower, "problem:") || strings.HasPrefix(lower, "finding affects:") {
				break
			}
		}
		if !hasDetail {
			out = append(out,
				indent+"  problem: fixture finding",
				indent+"  evidence: fixture evidence",
				indent+"  impact: fixture impact",
			)
			if strings.Contains(line, "(needs_decision)") {
				out = append(out,
					indent+"  decision: fixture decision",
					indent+"  options:",
					indent+"    - fixture option",
				)
			} else {
				out = append(out, indent+"  fix: fixture repair")
			}
		}
	}
	return strings.Join(out, "\n")
}

// grAutoSubmitRemaining covers the coverage keys a fixture does not judge
// itself: every uncovered quality-lens key and the unit-level alignment scan.
// Acceptance-item keys stay explicit — a test asserting an item's verdict owns
// its report.
func grAutoSubmitRemaining(t *testing.T, repoRoot, runID string) {
	t.Helper()
	run, err := gaterun.Load(repoRoot, runID)
	if err != nil {
		t.Fatal(err)
	}
	if run.Gate != gaterun.GateVerify || len(run.RequiredFiles) == 0 {
		return
	}
	for _, ck := range run.Coverage {
		if ck.Lens != gaterun.LensQuality && ck.Kind != gaterun.SessionKindUnit {
			continue
		}
		states, err := gaterun.LoadSessionStates(repoRoot, run)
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
		report := grDefaultQualityReport(run, ck)
		if ck.Kind == gaterun.SessionKindUnit {
			report = grVerifyUnitScanReport(t, repoRoot, run, ck.Key)
		}
		path := grWriteFile(t, t.TempDir(), "quality-report.md", report)
		var stdout, stderr bytes.Buffer
		if err := runGateSubmit([]string{"--repo-root", repoRoot, "--run", runID, "--session", gaterun.SessionID([]string{ck.Key}), "--keys", gateList([]string{ck.Key}), "--report", path}, &stdout, &stderr); err != nil {
			t.Fatalf("auto submit %s: %v", ck.Key, err)
		}
	}
}
func grDefaultQualityReport(run *gaterun.Run, ck gaterun.CoverageKey) string {
	if ck.Kind == gaterun.SessionKindCode {
		// Public code checks carry no Dependency scope lines: their whole
		// public evidence surface is recorded by the tooling.
		return "File: " + ck.Key + "\nconclusion: FACTS\nfacts: no potential problems in fixture\n"
	}
	if ck.Kind == gaterun.SessionKindArchitecture {
		report := strings.Replace(grQualityArchitecture(ck.Key, "acceptable"), "File:", "Unit:", 1)
		report += ck.Key + ": " + run.RequiredFiles[0] + ": Description\n"
		for _, surface := range run.Surfaces {
			for _, file := range surface.Entries {
				report += ck.Key + ": " + file.Path + ": all\n"
			}
		}
		return report
	}
	return grQualityArchitecture(ck.Key, "acceptable") + ck.Key + ": " + run.RequiredFiles[0] + ": Description\n" + ck.Key + ": " + ck.File + ": all\n"
}
func grPreparePublic(t *testing.T, root string, run *gaterun.Run, keys []string) {
	inBatch := map[string]bool{}
	for _, key := range keys {
		inBatch[key] = true
	}
	for _, key := range keys {
		ck := run.CoverageByKey(key)
		if ck == nil || ck.Kind != gaterun.SessionKindDesign {
			continue
		}
		public := run.CoverageByKey("code:" + ck.File)
		if public == nil || inBatch[public.Key] {
			// A co-batched pair supplies its own public record.
			continue
		}
		states, err := gaterun.LoadSessionStates(root, run)
		if err != nil {
			t.Fatal(err)
		}
		covered, _, err := gaterun.CoverageProgress(run, states)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := covered[public.Key]; ok {
			continue
		}
		path := grWriteFile(t, t.TempDir(), "public-report.md", grDefaultQualityReport(run, *public))
		var out, errOut bytes.Buffer
		if err := runGateSubmit([]string{"--repo-root", root, "--run", run.RunID, "--session", public.Key, "--keys", public.Key, "--report", path}, &out, &errOut); err != nil {
			t.Fatal(err)
		}
	}
}

// grSubmitRaw submits the exact report supplied by a test without fixture
// completion. Contract-rejection tests use it to exercise missing fields.
func grSubmitRaw(t *testing.T, repoRoot, runID, sessionID, report string) (string, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "report.md")
	if err := os.WriteFile(path, []byte(report), 0644); err != nil {
		t.Fatal(err)
	}
	run, err := gaterun.Load(repoRoot, runID)
	if err != nil {
		return "", err
	}
	keys := grSessionKeys(run, sessionID)
	grPreparePublic(t, repoRoot, run, keys)
	report = grAdaptReport(run, report)
	if err := os.WriteFile(path, []byte(report), 0644); err != nil {
		t.Fatal(err)
	}
	derivedID := gaterun.SessionID(keys)
	var stdout, stderr bytes.Buffer
	err = runGateSubmit([]string{"--repo-root", repoRoot, "--run", runID, "--session", derivedID, "--keys", gateList(keys), "--report", path}, &stdout, &stderr)
	if err != nil && stderr.Len() > 0 {
		return stdout.String(), fmt.Errorf("%w (stderr=%s)", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), err
}

// grSubmitOK fails the test when gate-submit errors.
func grSubmitOK(t *testing.T, repoRoot, runID, sessionID, report string) string {
	t.Helper()
	out, err := grSubmit(t, repoRoot, runID, sessionID, report)
	if err != nil {
		t.Fatalf("gate-submit %s failed: %v", sessionID, err)
	}
	return out
}

// grSubmitKeys submits one session report for an explicit coverage key batch.
func grSubmitKeys(t *testing.T, repoRoot, runID string, keys []string, report string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "report.md")
	if err := os.WriteFile(path, []byte(report), 0644); err != nil {
		t.Fatal(err)
	}
	run, err := gaterun.Load(repoRoot, runID)
	if err != nil {
		t.Fatal(err)
	}
	for i, key := range keys {
		keys[i] = grSessionKeys(run, key)[0]
	}
	grPreparePublic(t, repoRoot, run, keys)
	report = grAdaptReport(run, report)
	report = grCompleteFindingDetails(report)
	if err := os.WriteFile(path, []byte(report), 0644); err != nil {
		t.Fatal(err)
	}
	sessionID := gaterun.SessionID(keys)
	var stdout, stderr bytes.Buffer
	err = runGateSubmit([]string{"--repo-root", repoRoot, "--run", runID, "--session", sessionID, "--keys", gateList(keys), "--report", path}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("gate-submit %v failed: %v (stderr=%s)", keys, err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String()
}

// grFinalize runs gate-finalize and returns its stdout and error.
func grFinalize(t *testing.T, repoRoot, runID string, args ...string) (string, error) {
	t.Helper()
	// A missing run is returned as the helper's error, not a test abort: a
	// concluded run is a legitimate expectation under test.
	if _, err := gaterun.Load(repoRoot, runID); err != nil {
		return "", err
	}
	grAutoSubmitRemaining(t, repoRoot, runID)
	var stdout, stderr bytes.Buffer
	var supported []string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--result", "--p0-count", "--p1-count", "--p2-count", "--p3-count":
			i++
		default:
			supported = append(supported, args[i])
		}
	}
	full := append([]string{"--repo-root", repoRoot, "--run", runID}, supported...)
	err := runGateFinalize(full, &stdout, &stderr)
	if err != nil && stderr.Len() > 0 {
		return stdout.String(), fmt.Errorf("%w (stderr=%s)", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), err
}

// grFinalizeOK fails the test when gate-finalize errors.
func grFinalizeOK(t *testing.T, repoRoot, runID string, args ...string) string {
	t.Helper()
	out, err := grFinalize(t, repoRoot, runID, args...)
	if err != nil {
		t.Fatalf("gate-finalize failed: %v", err)
	}
	return out
}

var grCheckNames = map[string]string{
	"1":  "Structural integrity",
	"2":  "Design soundness",
	"3":  "Scope integrity",
	"4":  "Evidence-driven vs design-driven consistency",
	"5":  "Acceptance coverage & correctness",
	"6":  "Affects-source validity",
	"7":  "Cross-unit consistency",
	"8":  "Constraint alignment",
	"9":  "File associations & shared agreements",
	"10": "Clarity",
}

// grValidateReport builds a validate session report: PASS verdicts for the
// given checks plus one scope line per entry of scopes (check key -> raw
// "{file}: {declaration}" strings).
func grValidateReport(checks []string, scopes map[string][]string) string {
	var b strings.Builder
	for _, c := range checks {
		fmt.Fprintf(&b, "%s. %s: PASS — checked\n", c, grCheckNames[c])
		if c == "5" {
			for _, subcheck := range []string{"5a", "5b", "5e", "5h"} {
				fmt.Fprintf(&b, "  %s. Required acceptance sub-check: PASS — checked\n", subcheck)
			}
		}
	}
	b.WriteString("\n")
	for _, c := range checks {
		for _, line := range scopes[c] {
			fmt.Fprintf(&b, "check-%s: %s\n", c, line)
		}
	}
	return b.String()
}

// grDependenciesReport builds a dependency-group validate report. Check 9
// (file associations) joined the group; when the caller provides no legacy
// scope line for it, check 7's line is reused — scope lines are inert
// fixtures now (reports carry no dependency declarations) and these tests
// exercise the gate mechanics.
func grDependenciesReport(scopes map[string][]string) string {
	if _, ok := scopes["9"]; !ok {
		if lines, ok := scopes["7"]; ok {
			scopes["9"] = lines
		} else if lines, ok := scopes["8"]; ok {
			scopes["9"] = lines
		}
	}
	if _, ok := scopes["6"]; !ok {
		if lines, ok := scopes["8"]; ok {
			scopes["6"] = lines
		} else if lines, ok := scopes["7"]; ok {
			scopes["6"] = lines
		}
	}
	return grValidateReport([]string{"6", "7", "8", "9"}, scopes)
}

// grCrossReport builds a cross-check session report.
func grCrossReport(scopeFile, scopeDecl string) string {
	return fmt.Sprintf("Cross-check: 3/3 PASS — consistent\n\ncross: %s: %s\n", scopeFile, scopeDecl)
}

// grWithCrossItems upgrades shared fixture reports to the complete unit cross
// contract. Tests of malformed cross-item reports submit their text directly.
func grWithCrossItems(run *gaterun.Run, report string) string {
	items := crossItemsFor(run)
	if len(items) == 0 {
		if match := crossSummaryRe.FindStringSubmatch(report); match != nil {
			report = strings.Replace(report, match[0], "Cross-check: "+match[3]+" — "+match[4], 1)
		}
		return report
	}
	if strings.Contains(report, "Cross item:") {
		return report
	}
	match := crossSummaryRe.FindStringSubmatch(report)
	if match == nil {
		return report
	}
	passed, _ := strconv.Atoi(match[1])
	total, _ := strconv.Atoi(match[2])
	passed = len(items) - (total - passed)
	if passed < 0 {
		passed = 0
	}
	var lines strings.Builder
	hasCrossFinding := len(extractFindings(report)) > 0
	for index, item := range items {
		verdict := "FAIL"
		if index < passed {
			verdict = "PASS"
		}
		fmt.Fprintf(&lines, "Cross item: %s = %s — fixture judgment\n", item, verdict)
		if verdict == "FAIL" && hasCrossFinding {
			fmt.Fprintf(&lines, "Cross item finding: %s = %s/cross/F1\n", item, run.RunID)
		}
	}
	report = strings.Replace(report, match[0], fmt.Sprintf("Cross-check: %d/%d %s — %s", passed, len(items), match[3], match[4]), 1)
	index := strings.Index(report, "Cross-check:")
	return report[:index] + lines.String() + report[index:]
}

// Complete evidence/status fields for the relationship scope explicitly
// selected by fixtures. Raw parser tests still submit reports unchanged.
func grWithRelationshipEvidence(run *gaterun.Run, report string) string {
	var scope string
	for _, line := range strings.Split(report, "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "cross:"); ok {
			scope = rest
			break
		}
	}
	for _, name := range run.Relationships {
		key := gaterun.RelationshipKey(name)
		status := "pass"
		if strings.Contains(report, "Cross item: "+name+" = FAIL") {
			status = "fail"
			prefix := "Cross item finding: " + name + " = "
			for _, line := range strings.Split(report, "\n") {
				if id, ok := strings.CutPrefix(line, prefix); ok {
					for _, affects := range strings.Split(report, "\n") {
						if strings.HasPrefix(affects, "Finding affects: "+id+" = ") && !strings.Contains(affects, key) {
							report = strings.Replace(report, affects, affects+", "+key, 1)
						}
					}
				}
			}
		}
		if !strings.Contains(report, key+": ") {
			report += key + ":" + scope + "\n"
		}
		if !strings.Contains(report, "Effective status: "+key+" = ") {
			report += "Effective status: " + key + " = " + status + "\n"
		}
	}
	return report
}

// grRunFindingID renders the run-scoped finding id the parser assigns to the
// n-th finding of a session report: {run_id}/{session_id}/F{n}. The prefix is
// the run id printed in the session context (gate-mission's `Run:` line), so
// report authors copy it instead of inventing ids.
func grRunFindingID(runID, sessionID string, n int) string {
	if unit, ok := grFixtureUnits.Load(runID); ok && strings.Contains(sessionID, "/") && !strings.Contains(sessionID, ":") {
		sessionID = "design:" + unit.(string) + ":" + sessionID
	}
	if !strings.Contains(sessionID, ":") && strings.Contains(sessionID, ".") && !strings.Contains(sessionID, "/") {
		sessionID = "item:" + strings.Split(sessionID, ".")[0] + ":" + sessionID
	}
	return fmt.Sprintf("%s/%s/F%d", runID, sessionID, n)
}

func grCompleteCrossReport(t *testing.T, repoRoot string, run *gaterun.Run, report string) string {
	report = grAdaptReport(run, report)
	t.Helper()
	states, err := gaterun.LoadSessionStates(repoRoot, run)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	b.WriteString(strings.TrimRight(report, "\n"))
	b.WriteString("\n")
	dispositionSeen := map[string]bool{}
	for _, m := range dispositionRe.FindAllStringSubmatch(report, -1) {
		dispositionSeen[strings.TrimSpace(m[1])] = true
	}
	for _, state := range states {
		if state.Status != gaterun.SessionAccepted || state.Result == nil || state.SessionID == gaterun.CrossKey {
			continue
		}
		for _, finding := range state.Result.Findings {
			if !dispositionSeen[finding.ID] {
				fmt.Fprintf(&b, "Finding disposition: %s = retained\n", finding.ID)
				dispositionSeen[finding.ID] = true
			}
		}
	}
	for _, result := range run.CarriedResults {
		for _, finding := range result.Findings {
			if !dispositionSeen[finding.ID] {
				fmt.Fprintf(&b, "Finding disposition: %s = retained\n", finding.ID)
				dispositionSeen[finding.ID] = true
			}
		}
	}
	grCompleteQualityConclusions(run, states, &b)
	return b.String()
}

// grCompleteQualityConclusions authors the default final quality assessments
// for fixtures. Tests may supply explicit conclusions to exercise a different
// reviewer decision or an invalid contract.
func grCompleteQualityConclusions(run *gaterun.Run, states []*gaterun.SessionState, b *strings.Builder) {
	if run.Gate != gaterun.GateVerify {
		return
	}
	conclusions := map[string]string{}
	var input []gaterun.Finding
	consume := func(result *gaterun.SessionResult) {
		for key, verdict := range result.Verdicts {
			if strings.HasPrefix(key, "design:") || strings.HasPrefix(key, "architecture:") {
				conclusions[key] = verdict
			}
		}
		input = append(input, resultFindings(result)...)
	}
	for _, state := range states {
		if state.Status == gaterun.SessionAccepted && state.Result != nil && state.SessionID != gaterun.CrossKey {
			consume(state.Result)
		}
	}
	for i := range run.CarriedResults {
		consume(&run.CarriedResults[i])
	}
	for _, deferred := range run.DeferredFindings {
		input = append(input, deferred.Finding)
	}
	parsed := &parsedReport{EffectiveStatus: map[string]string{}}
	for i, finding := range extractFindings(b.String()) {
		parsed.Findings = append(parsed.Findings, gaterun.Finding{ID: fmt.Sprintf("%s/cross/F%d", run.RunID, i+1), Severity: finding.severity, SourceKey: gaterun.CrossKey})
	}
	retained := input
	if err := parseCrossSynthesis(b.String(), parsed); err == nil {
		if resolved, err := resolveCrossFindings(input, parsed.Findings, parsed.Dispositions); err == nil {
			if owned, err := applyOwnerships(resolved, parsed.Ownerships); err == nil {
				retained = owned
			}
		}
	}
	var keys []string
	for key := range conclusions {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if strings.Contains(b.String(), "Quality conclusion: "+key+" =") {
			continue
		}
		blocking, attention := false, false
		for _, finding := range retained {
			if findingKeySet(finding)[key] && gateDriving(finding, run.TargetName) {
				attention = true
				blocking = blocking || finding.Severity == "P0" || finding.Severity == "P1"
			}
		}
		verdict := conclusions[key]
		if blocking {
			verdict = "unacceptable"
		} else if attention && verdict == "acceptable" {
			verdict = "needs_attention"
		} else if verdict == "unacceptable" {
			verdict = "acceptable"
		}
		fmt.Fprintf(b, "Quality conclusion: %s = %s — fixture final assessment\n", key, verdict)
	}
}

// grClarityReport builds the clarity group's standard checks report for check
// 10, declaring the unit spec's Description section.
func grClarityReport(specPath, verdict string) string {
	return fmt.Sprintf("10. Clarity: %s — %s\n\ncheck-10: %s: Description\n", verdict, "clarity fixture judgment", specPath)
}

// grSubmitClarity submits the document group's session (checks 1 and 10) when
// the run carries the coverage key and it is not already accepted. Runs
// without it (verify, rule validate) are skipped, so the helper is safe to call
// before any cross submission.
func grSubmitClarity(t *testing.T, repoRoot, runID, specPath string) {
	t.Helper()
	run, err := gaterun.Load(repoRoot, runID)
	if err != nil {
		t.Fatal(err)
	}
	if run.CoverageByKey("document") == nil {
		return
	}
	state, err := grLoadSessionState(repoRoot, run, "document")
	if err != nil {
		t.Fatal(err)
	}
	if state.Status == gaterun.SessionAccepted {
		return
	}
	grSubmitOK(t, repoRoot, runID, "document", grValidateReport([]string{"1", gaterun.ClarityCheck}, map[string][]string{
		"1":                  {specPath + ": all"},
		gaterun.ClarityCheck: {specPath + ": all"},
	}))
}

// grBaselineLines returns the `Baseline finding:` disposition lines the run's
// injected baseline findings require for one session (all `fixed` — the
// default well-formed recovery), or "" when the run injects nothing for it.
func grBaselineLines(t *testing.T, repoRoot, runID, sessionID string) string {
	t.Helper()
	run := mustLoadRun(t, repoRoot, runID)
	if run.CoverageByKey(sessionID) == nil {
		return ""
	}
	spec, err := gaterun.BuildSessionSpec(repoRoot, run, []string{sessionID})
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, finding := range gaterun.BaselineFindingsForSession(run, spec) {
		fmt.Fprintf(&b, "Baseline finding: %s = fixed — resolved in the current content\n", finding.ID)
	}
	return b.String()
}

// grSubmitValidateSessions submits the four-group validate plan for a spec.
// extraScopes are appended to the document session's check-1 scope lines
// (e.g. evidence-record declarations).
func grSubmitValidateSessions(t *testing.T, repoRoot, runID, specPath string, extraScopes ...string) {
	t.Helper()
	desc := specPath + ": Description"
	accept := specPath + ": Acceptance Items"
	front := specPath + ": frontmatter"
	grSubmitOK(t, repoRoot, runID, "document", grValidateReport([]string{"1", gaterun.ClarityCheck}, map[string][]string{
		"1":                  append([]string{front, desc}, extraScopes...),
		gaterun.ClarityCheck: {specPath + ": all"},
	})+grBaselineLines(t, repoRoot, runID, "document"))
	grSubmitOK(t, repoRoot, runID, "design", grValidateReport([]string{"2", "3", "4"}, map[string][]string{
		"2": {desc},
		"3": {accept},
		"4": {desc},
	})+grBaselineLines(t, repoRoot, runID, "design"))
	grSubmitOK(t, repoRoot, runID, "acceptance", grValidateReport([]string{"5"}, map[string][]string{
		"5": {accept},
	})+grBaselineLines(t, repoRoot, runID, "acceptance"))
	grSubmitOK(t, repoRoot, runID, "external", grDependenciesReport(map[string][]string{
		"6": {accept},
		"7": {desc},
		"8": {desc},
	})+grBaselineLines(t, repoRoot, runID, "external"))
	run := mustLoadRun(t, repoRoot, runID)
	states, err := gaterun.LoadSessionStates(repoRoot, run)
	if err != nil {
		t.Fatal(err)
	}
	_, uncovered, err := gaterun.CoverageProgress(run, states)
	if err != nil {
		t.Fatal(err)
	}
	if gateNextAction(run, states, uncovered) == "synthesize" {
		grSubmitOK(t, repoRoot, runID, "cross", grCrossReport(specPath, "Description"))
	}
}

// grSubmitPlannedValidateSessions submits exactly the coverage keys the run's
// plan carries — used for delta/repair runs whose coverage set is a subset of
// the full validate plan.
func grSubmitPlannedValidateSessions(t *testing.T, repoRoot, runID, specPath string) {
	t.Helper()
	run := mustLoadRun(t, repoRoot, runID)
	desc := specPath + ": Description"
	accept := specPath + ": Acceptance Items"
	front := specPath + ": frontmatter"
	reports := map[string]string{
		"document": grValidateReport([]string{"1", gaterun.ClarityCheck}, map[string][]string{
			"1":                  {front, desc},
			gaterun.ClarityCheck: {specPath + ": all"},
		}),
		"design": grValidateReport([]string{"2", "3", "4"}, map[string][]string{
			"2": {desc},
			"3": {accept},
			"4": {desc},
		}),
		"acceptance": grValidateReport([]string{"5"}, map[string][]string{
			"5": {accept},
		}),
		"external": grDependenciesReport(map[string][]string{
			"6": {accept},
			"7": {desc},
			"8": {desc},
		}),
	}
	for _, ck := range run.Coverage {
		if report, ok := reports[ck.Key]; ok {
			grSubmitOK(t, repoRoot, runID, ck.Key, report)
		}
	}
}

// grVerifyItemReport builds a verify item session report with an ALIGNED
// verdict and spec + code scope lines.
func grVerifyItemReport(item, specPath, codeFile string) string {
	return fmt.Sprintf("- %s: ALIGNED — %s:1\n  evidence: %s:1 implements the declared behavior\n  deterministic: true\n  Part A: No concerns\n  Part B: skipped — no test files in this fixture\n\n%s: %s: Acceptance Items\n%s: %s: all\n", item, codeFile, codeFile, item, specPath, item, codeFile)
}

func grVerifyItemBody(item, verdict, evidence string) string {
	return fmt.Sprintf("- %s: %s — %s\n  evidence: %s\n  deterministic: true\n  Part A: No concerns\n  Part B: skipped — no test files in this fixture\n\n", item, verdict, evidence, evidence)
}

// grVerifyAnalysisFields renders the inline finding fields of a MISMATCH item
// block: the finding's root cause, evidence, impact, fix, severity, and
// confidence.
func grVerifyAnalysisFields(item string, severity ...string) string {
	sev := "P1"
	if len(severity) > 0 && severity[0] != "" {
		sev = severity[0]
	}
	return fmt.Sprintf("  Problem: the declared behavior disagrees with the implementation for %s\n  Evidence:\n    - spec: declared behavior — acceptance item %s\n    - code: implemented behavior\n  Impact: the acceptance surface cannot be satisfied as declared\n  Fix: align the implementation with the declared behavior\n  Root cause: incomplete\n  Suggested direction: code_gap\n  Severity: %s\n  Confidence: high\n", item, item, sev)
}

// grVerifyMismatchReport builds a complete verify item session report for a
// MISMATCH: the item verdict and evidence fields, the inline finding fields,
// and the spec + code scope lines.
func grVerifyMismatchReport(item, specPath, codeFile, severity string) string {
	return grVerifyItemBody(item, "MISMATCH (acceptance)", codeFile+":1") + grVerifyAnalysisFields(item, severity) +
		fmt.Sprintf("%s: %s: acceptance_item:%s\n%s: %s: all\n", item, specPath, item, item, codeFile)
}

// grVerifyDecisionMismatchReport builds a MISMATCH report whose suggested
// direction needs_design makes the finding a needs_decision finding.
func grVerifyDecisionMismatchReport(item, specPath, codeFile, severity string) string {
	return grVerifyItemBody(item, "MISMATCH (acceptance)", codeFile+":1") +
		fmt.Sprintf("  Problem: the declared behavior disagrees with the implementation for %s\n  Evidence:\n    - spec: declared behavior — acceptance item %s\n    - code: implemented behavior\n  Impact: the acceptance surface cannot be satisfied as declared\n  Decision: choose which behavior is authoritative\n  Options:\n    - align the implementation with the declared behavior\n    - update the declared behavior\n  Root cause: incomplete\n  Suggested direction: needs_design\n  Severity: %s\n  Confidence: high\n", item, item, severity) +
		fmt.Sprintf("%s: %s: acceptance_item:%s\n%s: %s: all\n", item, specPath, item, item, codeFile)
}

func grQualityArchitecture(file, conclusion string) string {
	gateFindings := "none"
	if strings.HasPrefix(conclusion, "unacceptable") {
		gateFindings = "[P1] gate-level architectural boundary defect"
	}
	return fmt.Sprintf("File: %s\nspec_requirements: requirements checked — fixture design evidence\nSpec basis: Narrative\nSpec basis: Promises\nArchitecture assessment:\n  conclusion: %s\n  module_boundaries: sound — reviewed module boundary\n  responsibility_organization: sound — reviewed responsibility placement\n  dependency_clarity: sound — reviewed dependency direction\n  abstraction_level: sound — reviewed abstraction level\n  extension_landing_points: sound — reviewed extension seams\n  engineering_patterns: sound — reviewed engineering patterns\n  gate_findings: %s\n\nSuppressed by spec (0):\n", file, conclusion, gateFindings)
}

// grQualityReport builds a complete quality file session report with an
// acceptable conclusion and spec + file scope lines.
func grQualityReport(file, specPath string) string {
	return fmt.Sprintf("%s\n%s: %s: Description\n%s: %s: all\n", grQualityArchitecture(file, "acceptable"), file, specPath, file, file)
}

func grReadCache(t *testing.T, repoRoot, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func grReadJudgmentBaseline(t *testing.T, repoRoot, targetKind, targetName, gate string) gaterun.JudgmentBaseline {
	t.Helper()
	baseline, err := validationcache.ReadGateBaseline(repoRoot, targetKind, targetName, gate)
	if err != nil {
		t.Fatal(err)
	}
	var state gaterun.JudgmentBaseline
	if err := json.Unmarshal([]byte(baseline.Judgments), &state); err != nil {
		t.Fatalf("decode judgment baseline: %v", err)
	}
	return state
}

func grContainsString(values []string, want string) bool {
	for _, value := range values {
		if value == want || strings.HasPrefix(value, "item:") && strings.HasSuffix(value, ":"+want) || strings.HasPrefix(value, "design:") && strings.HasSuffix(value, ":"+want) {
			return true
		}
	}
	return false
}

func grRefByName(run *gaterun.Run, name string) (gaterun.Ref, bool) {
	for _, ref := range run.Refs {
		if ref.Ref == name {
			return ref, true
		}
	}
	return gaterun.Ref{}, false
}

// ------------------------------------------------------------
// Plan generation
// ------------------------------------------------------------

func TestGatePlanValidateUnitPlan(t *testing.T) {
	repoRoot := createValidateRepo(t)
	grWriteSpec(t, repoRoot, "auth")

	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	run, err := gaterun.Load(repoRoot, runID)
	if err != nil {
		t.Fatal(err)
	}
	if run.Mode != "full" || len(run.Coverage) != 4 {
		t.Fatalf("expected a 4-key full coverage set, got mode %q with %d keys", run.Mode, len(run.Coverage))
	}
	wantIDs := []string{"document", "design", "acceptance", "external"}
	if got := strings.Join(coverageKeysOf(run), ","); got != strings.Join(wantIDs, ",") {
		t.Fatalf("expected coverage keys %v, got %s", wantIDs, got)
	}
	if got := strings.Join(run.ReportKeys(*run.CoverageByKey("document")), ","); got != "1,10" {
		t.Fatalf("expected document checks 1,10, got %s", got)
	}
	document, err := grBuildSessionSpec(repoRoot, run, []string{"document"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(document.CheckKeys, ",") != "1,10" {
		t.Fatalf("the document session must own checks 1 and 10, got %+v", document)
	}
	if run.CoverageByKey("cross") != nil {
		t.Fatal("the final synthesis must not be a coverage key")
	}
	if len(run.RequiredFiles) != 1 || run.RequiredFiles[0] != "docs/specs/units/candidate/unit_auth.md" {
		t.Fatalf("expected the main spec as required file, got %v", run.RequiredFiles)
	}
}

// TestValidateClarityGroupIsNormalCheck pins D8: the clarity group is a single
// normal checks session that owns check 10 with check 1, reads the unit spec,
// and obeys the standard verdict/finding contract (a FAIL needs a P0/P1
// finding).
func TestValidateClarityGroupIsNormalCheck(t *testing.T) {
	repoRoot := createValidateRepo(t)
	grEnableMissionLayout(t, repoRoot)
	grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"
	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")

	spec := grRunSpec(t, repoRoot, runID, "document")
	if strings.Join(spec.CheckKeys, ",") != "1,10" {
		t.Fatalf("document session checks = %v, want 1,10", spec.CheckKeys)
	}
	if !grContainsString(spec.ReadRefs, main) {
		t.Fatalf("document session must read the unit main spec, got %v", spec.ReadRefs)
	}

	noFinding := "1. Structural integrity: PASS — checked\n10. Clarity: FAIL — ambiguous\n\ncheck-1: " + main + ": all\ncheck-10: " + main + ": Description\n"
	if _, err := grSubmit(t, repoRoot, runID, "document", noFinding); err == nil || !strings.Contains(err.Error(), "requires at least one P0/P1 finding") {
		t.Fatalf("expected a clarity FAIL without a finding to be rejected, got %v", err)
	}
	withFinding := "1. Structural integrity: PASS — checked\n10. Clarity: FAIL — ambiguous\n\n[P1] clarity — the spec is ambiguous (actionable)\nFinding affects: " + grRunFindingID(runID, "document", 1) + " = 10\n\ncheck-1: " + main + ": all\ncheck-10: " + main + ": Description\n"
	grSubmitOK(t, repoRoot, runID, "document", withFinding)
}

func TestStableGateMissionExternalContextIncludesUnresolvedLogicalReference(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grEnableMissionLayout(t, repoRoot)
	path := grWriteSpecWithRefs(t, repoRoot, "auth", "none", "b_rule_missing")
	if err := os.MkdirAll(filepath.Join(repoRoot, "docs/specs/units/stable"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, filepath.Join(repoRoot, "docs/specs/units/stable/unit_auth.md")); err != nil {
		t.Fatal(err)
	}

	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "stable")
	external := grRunSpec(t, repoRoot, runID, "external")
	if !grContainsString(external.ReadRefs, "rule:b_rule_missing") {
		t.Fatalf("external session must retain the unresolved Check 6 reference, got %+v", external)
	}
	if design := grRunSpec(t, repoRoot, runID, "design"); grContainsString(design.ReadRefs, "rule:b_rule_missing") {
		t.Fatalf("design session must not receive the unrelated logical reference, got %+v", design)
	}

	var stdout, stderr bytes.Buffer
	if err := runGateMission([]string{"--repo-root", repoRoot, "--run", runID, "--keys", "external"}, &stdout, &stderr); err != nil {
		t.Fatalf("gate-mission failed: %v (stderr=%s)", err, strings.TrimSpace(stderr.String()))
	}
	if !strings.Contains(stdout.String(), "  - rule:b_rule_missing\n") {
		t.Fatalf("structural execution context must expose the unresolved reference, got:\n%s", stdout.String())
	}
}

// TestGatePlanRejectsUnresolvedImplementationSurface verifies the end-to-end
// fail-closed path: a non-<pending> implementation_surface that cannot
// resolve to a code file rejects verify planning with the item id and
// the reason, and leaves no run state behind. The declared files exist — the
// value is rejected because a semicolon list is not a path.
func TestGatePlanRejectsUnresolvedImplementationSurface(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteFile(t, repoRoot, "internal/demo/a.go", "package demo\n")
	grWriteFile(t, repoRoot, "internal/demo/b.go", "package demo\n")
	grWriteSpecSurface(t, repoRoot, "demo", "internal/demo/a.go; internal/demo/b.go", "")

	_, err := grPlanRaw(repoRoot, "--gate", "verify", "--unit", "demo", "--target", "candidate")
	if err == nil || !strings.Contains(err.Error(), "demo.core") || !strings.Contains(err.Error(), "path does not exist") {
		t.Fatalf("expected the item-granular surface rejection, got %v", err)
	}
	entries, readErr := os.ReadDir(filepath.Join(repoRoot, "meta/gate_runs"))
	if readErr != nil && !os.IsNotExist(readErr) {
		t.Fatal(readErr)
	}
	if len(entries) != 0 {
		t.Fatalf("a rejected verify plan must not persist run state, found %d entries", len(entries))
	}
}

// TestGatePlanRejectsEmptyAcceptanceItemSet verifies the end-to-end work-set
// precondition: a spec whose acceptance_item_set has no items is
// promise-model invalid (coverage requires every promise to be covered by at
// least one acceptance item), so both gates reject the plan before any run
// state is written and point at the promise-model validator.
func TestGatePlanRejectsEmptyAcceptanceItemSet(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteSpecItems(t, repoRoot, "demo", "none", "none", nil)

	_, err := grPlanRaw(repoRoot, "--gate", "verify", "--unit", "demo", "--target", "candidate")
	if err == nil || !strings.Contains(err.Error(), "promise model invalid") {
		t.Fatalf("expected the promise-model rejection, got %v", err)
	}
	entries, readErr := os.ReadDir(filepath.Join(repoRoot, "meta/gate_runs"))
	if readErr != nil && !os.IsNotExist(readErr) {
		t.Fatal(readErr)
	}
	if len(entries) != 0 {
		t.Fatalf("a rejected verify plan must not persist run state, found %d entries", len(entries))
	}
	if _, err := grPlanRaw(repoRoot, "--gate", "validate", "--unit", "demo", "--target", "candidate"); err == nil || !strings.Contains(err.Error(), "promise model invalid") {
		t.Fatalf("validate planning must refuse a promise-invalid spec for the same reason, got %v", err)
	}
}

// TestGatePlanVerifyAcceptsLiteralMetacharacterSurface verifies the
// end-to-end positive path for a real path containing glob metacharacters:
// the value is matched literally, so a bracketed route file is planned and
// reaches the session read refs instead of being misread as a wildcard
// pattern.
func TestGatePlanVerifyAcceptsLiteralMetacharacterSurface(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grEnableMissionLayout(t, repoRoot)
	grWriteFile(t, repoRoot, "app/[id]/route.ts", "export {}\n")
	grWriteSpecSurface(t, repoRoot, "demo", "app/[id]/route.ts", "")

	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "demo", "--target", "candidate")

	var stdout, stderr bytes.Buffer
	if err := runGateMission([]string{"--repo-root", repoRoot, "--run", runID, "--keys", "item:demo:demo.core"}, &stdout, &stderr); err != nil {
		t.Fatalf("gate-mission failed: %v (stderr=%s)", err, strings.TrimSpace(stderr.String()))
	}
	if out := stdout.String(); !strings.Contains(out, "  - app/[id]/route.ts\n") {
		t.Fatalf("expected the literal bracketed path in the session read refs, got:\n%s", out)
	}
}

// TestGatePlanRejectsDuplicateAcceptanceItemIDsBeforePersistingRun rejects a
// plan with duplicate acceptance-item ids before any run state is written.
func TestGatePlanRejectsDuplicateAcceptanceItemIDsBeforePersistingRun(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteSpecItems(t, repoRoot, "auth", "none", "none", []string{"auth.login", "auth.login"})
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")

	if _, err := grPlanRaw(repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate"); err == nil || !strings.Contains(err.Error(), `duplicate key "item:auth:auth.login"`) {
		t.Fatalf("expected duplicate acceptance item ids to reject the coverage set, got %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(repoRoot, "meta/gate_runs"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("invalid plan must not persist run state, found %d entries", len(entries))
	}
}

func TestGatePlanRejectsPhysicalInputsOutsideProject(t *testing.T) {
	repoRoot := createValidateRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	external := grWriteFile(t, t.TempDir(), "outside.txt", "outside\n")

	if _, err := grPlanRaw(repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--inputs-file", grInputsManifest(t, external)); err == nil || !strings.Contains(err.Error(), "outside the repository root") {
		t.Fatalf("expected an absolute external input to be rejected, got %v", err)
	}

	link := filepath.Join(repoRoot, "external-link")
	if err := os.Symlink(external, link); err != nil {
		t.Fatal(err)
	}
	if _, err := grPlanRaw(repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--inputs-file", grInputsManifest(t, "external-link")); err == nil || !strings.Contains(err.Error(), "resolves outside the repository root") {
		t.Fatalf("expected an escaping symlink input to be rejected, got %v", err)
	}
}

func coverageKeysOf(run *gaterun.Run) []string {
	var ids []string
	for _, ck := range run.Coverage {
		ids = append(ids, ck.Key)
	}
	return ids
}

// grRunSpec materializes a session spec from the run for one coverage key.
func grRunSpec(t *testing.T, repoRoot, runID, key string) *gaterun.SessionSpec {
	t.Helper()
	run, err := gaterun.Load(repoRoot, runID)
	if err != nil {
		t.Fatal(err)
	}
	spec, err := grBuildSessionSpec(repoRoot, run, grSessionKeys(run, key))
	if err != nil {
		t.Fatal(err)
	}
	return spec
}

func TestGatePlanRulePlan(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteFile(t, repoRoot, "docs/specs/rules/candidate/b_rule_http.md", "---\nrule_id: b_rule_http\nrule_scope: bound\n---\n\n# Rule\n\n## Clauses\nclauses:\n  - id: behavior\n    applies_when: All operations\n    constraint: Must use TLS.\n")

	runID := grPlan(t, repoRoot, "--gate", "validate", "--rule", "b_rule_http", "--target", "candidate")
	run, err := gaterun.Load(repoRoot, runID)
	if err != nil {
		t.Fatal(err)
	}
	if len(run.Coverage) != 6 {
		t.Fatalf("expected the six rule check keys, got %+v", coverageKeysOf(run))
	}
	if _, err := grPlanRaw(repoRoot, "--gate", "verify", "--rule", "b_rule_http", "--target", "candidate"); err == nil || !strings.Contains(err.Error(), "validate gate only") {
		t.Fatalf("expected rule verify to be rejected, got %v", err)
	}
}

// ------------------------------------------------------------
// Full runs
// ------------------------------------------------------------

func TestGateRunValidatePassBasic(t *testing.T) {
	repoRoot := createValidateRepo(t)
	specPath := grWriteSpec(t, repoRoot, "auth")

	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitValidateSessions(t, repoRoot, runID, "docs/specs/units/candidate/unit_auth.md")
	out := grFinalizeOK(t, repoRoot, runID, "--result", "pass")
	if !strings.Contains(out, "Cache written:") || !strings.Contains(out, "Self-check: FRESH") {
		t.Fatalf("unexpected output:\n%s", out)
	}

	res, err := validationcache.CheckValidate(repoRoot, "auth")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fresh {
		t.Fatalf("expected written cache to be fresh, got: %s", res.Reason)
	}

	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/auth/validate_result.md")
	if !strings.Contains(cache, "mode: full") || !strings.Contains(cache, "basis: full") {
		t.Fatalf("expected full-mode cache, got:\n%s", cache)
	}
	// The unit cache binds one standard per coverage group. This run has no
	// synthesis conclusion, so it records no cross binding.
	if !strings.Contains(cache, "standards:") {
		t.Fatalf("expected a per-group standards block, got:\n%s", cache)
	}
	for _, group := range gaterun.ValidateUnitGroupIDs() {
		if !strings.Contains(cache, "  "+group+": ") {
			t.Fatalf("expected the %s group standard, got:\n%s", group, cache)
		}
	}
	if strings.Contains(cache, "  cross: ") {
		t.Fatalf("a cache with no synthesis conclusion must not bind a synthesis standard, got:\n%s", cache)
	}
	_ = specPath
}

// TestGateRunValidateGroupStandardMoveRerunsOnlyThatGroup is the end-to-end
// per-group binding test: after a full pass cache, editing only Check 5's
// judging text makes its acceptance group stale while the other three groups
// carry, and the rewritten cache still records every group standard.
func TestGateRunValidateGroupStandardMoveRerunsOnlyThatGroup(t *testing.T) {
	repoRoot := createValidateRepo(t)
	deployFixtureStandard(t, repoRoot, "unit")
	specPath := grWriteSpec(t, repoRoot, "auth")

	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitValidateSessions(t, repoRoot, runID, "docs/specs/units/candidate/unit_auth.md")
	grFinalizeOK(t, repoRoot, runID, "--result", "pass")

	docPath := filepath.Join(repoRoot, "framework", "unit_validate_checklist.md")
	data, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatal(err)
	}
	old := "## Check 5 — Acceptance coverage & correctness\n\nFixture."
	if !strings.Contains(string(data), old) {
		t.Fatalf("fixture checklist has no Check 5 section:\n%s", data)
	}
	edited := strings.Replace(string(data), old, "## Check 5 — Acceptance coverage & correctness\n\nFixture edited.", 1)
	if err := os.WriteFile(docPath, []byte(edited), 0644); err != nil {
		t.Fatal(err)
	}

	freshOut, err := freshRun(t, repoRoot, "--unit", "auth")
	if err != nil {
		t.Fatalf("fresh: %v", err)
	}
	if !strings.Contains(freshOut, "standards:") || !strings.Contains(freshOut, "acceptance STALE") {
		t.Fatalf("fresh must name the moved group standard:\n%s", freshOut)
	}
	for _, group := range []string{"document", "design", "external"} {
		if !strings.Contains(freshOut, group+" FRESH") {
			t.Fatalf("fresh must report %s as fresh, got:\n%s", group, freshOut)
		}
	}

	deltaID, err := grPlanRaw(repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--mode", "delta")
	if err != nil {
		t.Fatalf("delta plan after a single group standard move: %v", err)
	}
	run := mustLoadRun(t, repoRoot, deltaID)
	if run.Mode != gaterun.ModeDelta {
		t.Fatalf("one moved group must keep the delta basis, got %q", run.Mode)
	}
	var groups []string
	for _, ck := range run.Coverage {
		groups = append(groups, ck.Key)
	}
	if got := strings.Join(groups, ","); got != "acceptance" {
		t.Fatalf("coverage = %s, want acceptance", got)
	}
	for _, key := range []string{"1", "2", "3", "4", "6", "7", "8", "9", gaterun.ClarityCheck} {
		if !stringInList(run.CarriedKeys, key) {
			t.Fatalf("check %s must carry under the unchanged group standards, carried=%v", key, run.CarriedKeys)
		}
	}

	acceptKey := "docs/specs/units/candidate/unit_auth.md: Acceptance Items"
	grSubmitOK(t, repoRoot, deltaID, "acceptance", grValidateReport([]string{"5"}, map[string][]string{"5": {acceptKey}}))
	out := grFinalizeOK(t, repoRoot, deltaID)
	if !strings.Contains(out, "Self-check: FRESH") {
		t.Fatalf("delta finalize self-check failed:\n%s", out)
	}
	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/auth/validate_result.md")
	for _, group := range gaterun.ValidateUnitGroupIDs() {
		if !strings.Contains(cache, "  "+group+": ") {
			t.Fatalf("the rewritten cache lost the %s group standard:\n%s", group, cache)
		}
	}
	res, err := validationcache.CheckValidate(repoRoot, "auth")
	if err != nil || !res.Fresh {
		t.Fatalf("rewritten cache must be fresh: %v %s", err, res.Reason)
	}
	_ = specPath
}

// TestGateRunFrameworkMechanismEditsKeepFresh proves the end-to-end
// decoupling: editing non-judging framework sections (report, presentation,
// workflow, tooling storage, validation command) does not move any deployed
// standard, so existing validate and verify caches stay fresh instead of
// becoming stale.
func TestGateRunFrameworkMechanismEditsKeepFresh(t *testing.T) {
	repoRoot := createValidateRepo(t)
	deployFixtureStandard(t, repoRoot, "unit")
	grWriteSpec(t, repoRoot, "auth")

	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitValidateSessions(t, repoRoot, runID, "docs/specs/units/candidate/unit_auth.md")
	grFinalizeOK(t, repoRoot, runID, "--result", "pass")
	currentVerifyFixture(t, repoRoot, "auth", "candidate", "")

	edits := []struct{ doc, old, replacement string }{
		{"unit_validate_checklist.md", "## Present Findings\n", "## Present Findings\n\nPresentation wording changed.\n"},
		{"unit_verify_checklist.md", "## Unified Report Skeleton\n", "## Unified Report Skeleton\n\nReport layout changed.\n"},
		{"spec_writing_guide.md", "## Guide Scope\n", "## Guide Scope\n\nFramework guide wording changed.\n"},
		{"core/promise_model.md", "## Validation command\n", "## Validation command\n\nCommand wording changed.\n"},
		{"verification_scope.md", "## Output Format\n", "## Output Format\n\nResult presentation changed.\n"},
		{"severity_policy.md", "### 7. Finding Output Format\n", "### 7. Finding Output Format\n\nFinding presentation changed.\n"},
		{"severity_policy.md", "### 5.1 Report Finding Block\n", "### 5.1 Report Finding Block\n\nGovernance report block changed.\n"},
		{"shared_judgments.md", "### Association display\n", "### Association display\n\nAssociation display changed.\n"},
		{"shared_judgments.md", "### Report and record shape\n", "### Report and record shape\n\nReport shape changed.\n"},
		{"verification_scope.md", "#### Final Synthesis Mechanics\n", "#### Final Synthesis Mechanics\n\nFinal synthesis mechanics changed.\n"},
	}
	for _, edit := range edits {
		path := filepath.Join(repoRoot, "framework", filepath.FromSlash(edit.doc))
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), edit.old) {
			t.Fatalf("%s has no %q section", edit.doc, edit.old)
		}
		if err := os.WriteFile(path, []byte(strings.Replace(string(data), edit.old, edit.replacement, 1)), 0644); err != nil {
			t.Fatal(err)
		}
	}

	freshOut, err := freshRun(t, repoRoot, "--unit", "auth")
	if err != nil {
		t.Fatalf("fresh: %v", err)
	}
	for _, gate := range []string{"validate", "verify"} {
		assertGateStatus(t, freshOut, gate, "FRESH")
	}
	if strings.Contains(freshOut, "STALE") {
		t.Fatalf("non-judging framework edits made a cache stale:\n%s", freshOut)
	}
}

// TestGateRunValidateSharedStandardMoveRerunsEveryGroup proves the shared
// judging baseline: an edit to the guide's judging text moves every local
// group standard, so fresh names all four groups stale and the delta plan
// covers the full scope. A check-section edit stays group-local and is covered
// by TestGateRunValidateGroupStandardMoveRerunsOnlyThatGroup.
func TestGateRunValidateSharedStandardMoveRerunsEveryGroup(t *testing.T) {
	repoRoot := createValidateRepo(t)
	deployFixtureStandard(t, repoRoot, "unit")
	grWriteSpec(t, repoRoot, "auth")

	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--relationships", "coverage_scope")
	grSubmitValidateSessions(t, repoRoot, runID, "docs/specs/units/candidate/unit_auth.md")
	grFinalizeOK(t, repoRoot, runID, "--result", "pass")

	docPath := filepath.Join(repoRoot, "framework", "spec_writing_guide.md")
	data, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatal(err)
	}
	old := "### Reader Contract\n\nFixture."
	if !strings.Contains(string(data), old) {
		t.Fatalf("fixture guide has no judging text section:\n%s", data)
	}
	if err := os.WriteFile(docPath, []byte(strings.Replace(string(data), old, "### Reader Contract\n\nFixture edited.", 1)), 0644); err != nil {
		t.Fatal(err)
	}

	freshOut, err := freshRun(t, repoRoot, "--unit", "auth")
	if err != nil {
		t.Fatalf("fresh: %v", err)
	}
	for _, group := range gaterun.ValidateUnitGroupIDs() {
		if !strings.Contains(freshOut, group+" STALE") {
			t.Fatalf("fresh must report %s stale after a shared-document edit:\n%s", group, freshOut)
		}
	}
	if !strings.Contains(freshOut, "synthesis FRESH") {
		t.Fatalf("a shared local judgment edit must not move the synthesis standard:\n%s", freshOut)
	}

	deltaID, err := grPlanRaw(repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--mode", "delta")
	if err != nil {
		t.Fatalf("delta plan after a shared standard move: %v", err)
	}
	run := mustLoadRun(t, repoRoot, deltaID)
	if run.Mode != gaterun.ModeFull {
		t.Fatalf("a shared-document edit moves every group and must cover the full scope, got %q", run.Mode)
	}
	want := map[string]bool{}
	for _, group := range gaterun.ValidateUnitGroupIDs() {
		want[group] = true
	}
	for _, ck := range run.Coverage {
		delete(want, ck.Key)
	}
	if len(want) > 0 {
		t.Fatalf("full-scope coverage is missing groups %v: %v", want, run.Coverage)
	}
}

// TestGateRunValidateSynthesisStandardMoveRerunsSynthesisOnly proves the
// final-synthesis binding: a cache that carries a synthesis conclusion records
// the cross standard, and a change to a synthesis-only section re-runs the
// synthesis while every local group carries.
func TestGateRunValidateSynthesisStandardMoveRerunsSynthesisOnly(t *testing.T) {
	repoRoot := createValidateRepo(t)
	deployFixtureStandard(t, repoRoot, "unit")
	specPath := grWriteSpec(t, repoRoot, "auth")

	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--relationships", "coverage_scope")
	grSubmitValidateSessions(t, repoRoot, runID, "docs/specs/units/candidate/unit_auth.md")
	grFinalizeOK(t, repoRoot, runID, "--result", "pass")

	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/auth/validate_result.md")
	if !strings.Contains(cache, "  cross: ") {
		t.Fatalf("a cache carrying a synthesis conclusion must bind the cross standard, got:\n%s", cache)
	}

	docPath := filepath.Join(repoRoot, "framework", "verification_scope.md")
	data, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatal(err)
	}
	old := "### Relationship vocabulary\n\nFixture."
	if !strings.Contains(string(data), old) {
		t.Fatalf("fixture scope document has no Relationship vocabulary section:\n%s", data)
	}
	edited := strings.Replace(string(data), old, "### Relationship vocabulary\n\nFixture edited.", 1)
	if err := os.WriteFile(docPath, []byte(edited), 0644); err != nil {
		t.Fatal(err)
	}

	deltaID, err := grPlanRaw(repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--mode", "delta")
	if err != nil {
		t.Fatalf("synthesis-only delta plan: %v", err)
	}
	run := mustLoadRun(t, repoRoot, deltaID)
	if run.Mode != gaterun.ModeDelta {
		t.Fatalf("a synthesis-only change must keep the delta basis, got %q", run.Mode)
	}
	if len(run.Coverage) != 0 {
		t.Fatalf("every local group must carry, got coverage %v", run.Coverage)
	}
	if !run.SynthesisRerun || !stringInList(run.Relationships, "coverage_scope") {
		t.Fatalf("the synthesis must re-run with the standing relationship, got rerun=%t relationships=%v", run.SynthesisRerun, run.Relationships)
	}

	grSubmitOK(t, repoRoot, deltaID, "cross", grCrossReport(specPath, "Description"))
	out := grFinalizeOK(t, repoRoot, deltaID)
	if !strings.Contains(out, "Self-check: FRESH") {
		t.Fatalf("synthesis-only finalize self-check failed:\n%s", out)
	}
	res, err := validationcache.CheckValidate(repoRoot, "auth")
	if err != nil || !res.Fresh {
		t.Fatalf("rewritten cache must be fresh: %v %s", err, res.Reason)
	}
}

// Finalize rides judgment store collection in the same transaction:
// stale-protocol records that no live reference reaches are collected as a
// side effect of publishing the cache, with no extra step in the flow.
func TestGateFinalizeCollectsStaleProtocolOrphans(t *testing.T) {
	repoRoot := createValidateRepo(t)
	grWriteSpec(t, repoRoot, "auth")

	plant := func(subject string) judgments.Reference {
		t.Helper()
		report := "stale report " + subject
		ref, err := judgments.Save(repoRoot, judgments.Record{
			Version: judgments.RecordVersion, Kind: judgments.Code, Subject: subject,
			Coverage: []string{"code:" + subject}, Inputs: []string{subject},
			Dependencies: []judgments.Dependency{{Path: subject, Hash: "deadbeef"}},
			Protocol:     "pre-update-protocol-fingerprint", Verdict: "FACTS",
			Result: json.RawMessage(`{"observations":[]}`), Report: report,
			ReportDigest: judgments.Digest([]byte(report)), SourceRun: "20250101-000000-aaaaaa",
		})
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	orphanA := plant("legacy-a.js")
	orphanB := plant("legacy-b.js")

	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitValidateSessions(t, repoRoot, runID, "docs/specs/units/candidate/unit_auth.md")
	out := grFinalizeOK(t, repoRoot, runID, "--result", "pass")
	if !strings.Contains(out, "Judgment collection: 2 stale-protocol record(s)") {
		t.Fatalf("expected collection report in finalize output:\n%s", out)
	}
	listed, err := judgments.List(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range listed {
		if ref.ID == orphanA.ID || ref.ID == orphanB.ID {
			t.Fatal("stale-protocol orphan survived finalize")
		}
	}
	res, err := validationcache.CheckValidate(repoRoot, "auth")
	if err != nil || !res.Fresh {
		t.Fatalf("expected the published cache to stay fresh after collection: %v %s", err, res.Reason)
	}
}

func TestGateRunRecordsWholeFileEvidence(t *testing.T) {
	repoRoot := createValidateRepo(t)
	specPath := grWriteSpec(t, repoRoot, "auth")

	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	main := "docs/specs/units/candidate/unit_auth.md"
	grSubmitOK(t, repoRoot, runID, "document", grValidateReport([]string{"1", gaterun.ClarityCheck}, map[string][]string{
		"1": {main + ": all"},
		"3": {main + ": all"},
		"6": {main + ": all"},
	}))
	grSubmitOK(t, repoRoot, runID, "design", grValidateReport([]string{"2", "3", "4"}, map[string][]string{
		"2": {main + ": all"},
		"4": {main + ": all"},
	}))
	grSubmitOK(t, repoRoot, runID, "acceptance", grValidateReport([]string{"5"}, map[string][]string{"5": {main + ": all"}}))
	grSubmitOK(t, repoRoot, runID, "external", grDependenciesReport(map[string][]string{
		"7": {main + ": all"},
		"8": {main + ": all"},
	}))
	grSubmitClarity(t, repoRoot, runID, main)
	grSubmitOK(t, repoRoot, runID, "cross", grCrossReport(main, "all"))
	grFinalizeOK(t, repoRoot, runID, "--result", "pass")

	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/auth/validate_result.md")
	text, err := contenthash.FileText(specPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(cache, "hash: "+contenthash.FileHashText(text)) {
		t.Fatalf("expected computed hash in cache, got:\n%s", cache)
	}
	if !strings.Contains(cache, "chunker: "+contenthash.ChunkerVersion) {
		t.Fatalf("expected the chunker version in cache, got:\n%s", cache)
	}
	for _, c := range contenthash.ChunkRecords(text) {
		if !strings.Contains(cache, "cid: "+c.CID) {
			t.Fatalf("expected chunk CID %s in the recorded chunk sequence, got:\n%s", c.CID, cache)
		}
	}
}

// TestGateFinalizeEmptyFileSurface pins that a run whose input surface
// contains an empty repository-content file — a 0-byte .gitkeep admitted by
// directory expansion, a documented manifest form — is completable. The
// chunker produces no chunk for content that normalizes to nothing, so the
// entry records the chunker with an empty chunk list, which is current-format
// evidence. Before the fix, gate-finalize rejected its own rendered cache
// ("no comparable chunk evidence") after every session had been accepted,
// leaving no recovery but a full re-plan (issue #81).
func TestGateFinalizeEmptyFileSurface(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n\nfunc Login() {}\n")
	grWriteFile(t, repoRoot, "eval/runtime/.gitkeep", "")

	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate",
		"--inputs-file", grInputsManifest(t, "eval/runtime"))
	grSubmitOK(t, repoRoot, runID, "auth.core", grVerifyItemReport("auth.core", "docs/specs/units/candidate/unit_auth.md", "src/auth.go"))
	grSubmitClarity(t, repoRoot, runID, "docs/specs/units/candidate/unit_auth.md")
	grSubmitOK(t, repoRoot, runID, "cross", grCrossReport("docs/specs/units/candidate/unit_auth.md", "Description"))
	grFinalizeOK(t, repoRoot, runID, "--result", "pass")

	res, err := validationcache.CheckVerify(repoRoot, "auth")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fresh {
		t.Fatalf("expected verify cache fresh, got: %s", res.Reason)
	}
	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/auth/verify_result.md")
	idx := strings.Index(cache, "- path: eval/runtime/.gitkeep")
	if idx < 0 {
		t.Fatalf("expected the empty file in the recorded input surface, got:\n%s", cache)
	}
	entry := cache[idx:]
	if end := strings.Index(entry, "\n  - path: "); end >= 0 {
		entry = entry[:end]
	}
	if !strings.Contains(entry, "chunker: "+contenthash.ChunkerVersion) || !strings.Contains(entry, "chunks:") {
		t.Fatalf("expected recorded chunk evidence on the empty-file entry, got:\n%s", entry)
	}
}

func TestGateRunLogicalReference(t *testing.T) {
	repoRoot := createValidateRepo(t)
	grWriteSpec(t, repoRoot, "auth") // dependency unit
	grWriteSpecWithRefs(t, repoRoot, "self", "auth", "none")

	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "self", "--target", "candidate")
	main := "docs/specs/units/candidate/unit_self.md"
	grSubmitOK(t, repoRoot, runID, "document", grValidateReport([]string{"1", gaterun.ClarityCheck}, map[string][]string{
		"1": {main + ": frontmatter", main + ": Description"},
		"3": {main + ": Acceptance Items"},
		"6": {main + ": Acceptance Items"},
	}))
	grSubmitOK(t, repoRoot, runID, "design", grValidateReport([]string{"2", "3", "4"}, map[string][]string{
		"2": {main + ": Description"},
		"4": {main + ": Description"},
	}))
	grSubmitOK(t, repoRoot, runID, "acceptance", grValidateReport([]string{"5"}, map[string][]string{
		"5": {main + ": Acceptance Items"},
	}))
	grSubmitOK(t, repoRoot, runID, "external", grDependenciesReport(map[string][]string{
		"7": {"unit:auth: Acceptance Items"},
		"8": {main + ": Description"},
	}))
	grSubmitClarity(t, repoRoot, runID, main)
	grSubmitOK(t, repoRoot, runID, "cross", grCrossReport(main, "Description"))
	grFinalizeOK(t, repoRoot, runID, "--result", "pass")

	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/self/validate_result.md")
	if !strings.Contains(cache, "- path: unit:auth") || !strings.Contains(cache, "hash: sha256:") {
		t.Fatalf("expected the logical reference entry with computed hash, got:\n%s", cache)
	}
	res, err := validationcache.CheckValidate(repoRoot, "self")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fresh {
		t.Fatalf("expected FRESH, got: %s", res.Reason)
	}
}

func TestGateRunGlobalRuleUsesStableTruth(t *testing.T) {
	repoRoot := createValidateRepo(t)
	mainPath := grWriteSpec(t, repoRoot, "self")
	stableRulePath := grWriteFile(t, repoRoot, "docs/specs/rules/stable/g_rule_http.md", "---\nrule_id: g_rule_http\nrule_scope: global\n---\n## Clauses\nclauses:\n  - id: behavior\n    applies_when: All operations\n    constraint: Stable constraint.\n")
	grWriteFile(t, repoRoot, "docs/specs/rules/candidate/g_rule_http.md", "---\nrule_id: g_rule_http\nrule_scope: global\n---\nCandidate draft.\n")
	grWriteFile(t, repoRoot, "docs/specs/rules/candidate/g_rule_draft.md", "---\nrule_id: g_rule_draft\nrule_scope: global\n---\nCandidate-only draft.\n")

	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "self", "--target", "candidate")
	run, err := gaterun.Load(repoRoot, runID)
	if err != nil {
		t.Fatal(err)
	}
	global, ok := grRefByName(run, "rule:g_rule_http")
	if !ok || global.Resolved != "docs/specs/rules/stable/g_rule_http.md" {
		t.Fatalf("planned global rule must resolve to stable truth, got %+v", global)
	}
	if _, ok := grRefByName(run, "rule:g_rule_draft"); ok {
		t.Fatalf("candidate-only global rule must not enter the plan: %+v", run.Refs)
	}

	main := filepath.ToSlash(strings.TrimPrefix(mainPath, repoRoot+string(filepath.Separator)))
	grSubmitOK(t, repoRoot, runID, "document", grValidateReport([]string{"1", gaterun.ClarityCheck}, map[string][]string{
		"1": {main + ": frontmatter", main + ": Description"},
		"3": {main + ": Acceptance Items"},
		"6": {main + ": Acceptance Items"},
	}))
	grSubmitOK(t, repoRoot, runID, "design", grValidateReport([]string{"2", "3", "4"}, map[string][]string{
		"2": {main + ": Description"},
		"4": {main + ": Description"},
	}))
	grSubmitOK(t, repoRoot, runID, "acceptance", grValidateReport([]string{"5"}, map[string][]string{
		"5": {main + ": Acceptance Items"},
	}))
	grSubmitOK(t, repoRoot, runID, "external", grDependenciesReport(map[string][]string{
		"7": {main + ": frontmatter"},
		"8": {"rule:g_rule_http: all"},
	}))
	grSubmitClarity(t, repoRoot, runID, main)
	grSubmitOK(t, repoRoot, runID, "cross", grCrossReport(main, "Description"))
	grFinalizeOK(t, repoRoot, runID)

	stableText, err := contenthash.FileText(stableRulePath)
	if err != nil {
		t.Fatal(err)
	}
	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/self/validate_result.md")
	if !strings.Contains(cache, "- path: rule:g_rule_http") || !strings.Contains(cache, "hash: "+contenthash.FileHashText(stableText)) {
		t.Fatalf("cache must retain the logical global ref with the stable hash, got:\n%s", cache)
	}
	result, err := validationcache.CheckValidate(repoRoot, "self")
	if err != nil {
		t.Fatal(err)
	}
	if !result.Fresh {
		t.Fatalf("finalized cache must be fresh against stable global truth: %s", result.Reason)
	}
}

// TestGateRunGlobalRuleWithBoundRuleStaysFresh pins issue #115: a unit that
// declares a bound rule and runs in a repository with a stable global rule
// records both rules in its catalog. finalize's self-check, fresh, and the
// delta planner must all accept the cache the run wrote.
func TestGateRunGlobalRuleWithBoundRuleStaysFresh(t *testing.T) {
	repoRoot := createValidateRepo(t)
	mainPath := grWriteSpecWithRefs(t, repoRoot, "self", "none", "b_rule_local")
	grWriteFile(t, repoRoot, "docs/specs/rules/stable/g_rule_http.md", "---\nrule_id: g_rule_http\nrule_scope: global\n---\n## Clauses\nclauses:\n  - id: behavior\n    applies_when: All operations\n    constraint: Stable constraint.\n")
	grWriteFile(t, repoRoot, "docs/specs/rules/candidate/b_rule_local.md", "---\nid: b_rule_local\nscope: unit\n---\n\n# Rule\n\n## Clauses\nclauses:\n  - id: behavior\n    applies_when: All operations\n    constraint: Must use TLS.\n")

	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "self", "--target", "candidate")
	run, err := gaterun.Load(repoRoot, runID)
	if err != nil {
		t.Fatal(err)
	}
	var plannedReads []string
	for _, object := range run.ValidateObjects {
		if object.ID == "global:rule-interactions" {
			plannedReads = object.Reads
			break
		}
	}
	if !stringInList(plannedReads, "rule:b_rule_local") || !stringInList(plannedReads, "rule:g_rule_http") {
		t.Fatalf("planned global:rule-interactions must read the bound and global rules, got: %v", plannedReads)
	}

	main := filepath.ToSlash(strings.TrimPrefix(mainPath, repoRoot+string(filepath.Separator)))
	grSubmitOK(t, repoRoot, runID, "document", grValidateReport([]string{"1", gaterun.ClarityCheck}, map[string][]string{
		"1": {main + ": frontmatter", main + ": Description"},
		"3": {main + ": Acceptance Items"},
		"6": {main + ": Acceptance Items"},
	}))
	grSubmitOK(t, repoRoot, runID, "design", grValidateReport([]string{"2", "3", "4"}, map[string][]string{
		"2": {main + ": Description"},
		"4": {main + ": Description"},
	}))
	grSubmitOK(t, repoRoot, runID, "acceptance", grValidateReport([]string{"5"}, map[string][]string{
		"5": {main + ": Acceptance Items"},
	}))
	grSubmitOK(t, repoRoot, runID, "external", grDependenciesReport(map[string][]string{
		"7": {main + ": frontmatter"},
		"8": {"rule:b_rule_local: all", "rule:g_rule_http: all"},
	}))
	grSubmitClarity(t, repoRoot, runID, main)
	grSubmitOK(t, repoRoot, runID, "cross", grCrossReport(main, "Description"))
	out := grFinalizeOK(t, repoRoot, runID)
	if !strings.Contains(out, "Self-check: FRESH") {
		t.Fatalf("finalize must accept the cache it wrote, got:\n%s", out)
	}

	result, err := validationcache.CheckValidate(repoRoot, "self")
	if err != nil {
		t.Fatal(err)
	}
	if !result.Fresh {
		t.Fatalf("fresh must accept the cache finalize wrote: %s", result.Reason)
	}
	if _, err := grPlanRaw(repoRoot, "--gate", "validate", "--unit", "self", "--target", "candidate", "--mode", "delta"); err == nil || !strings.Contains(err.Error(), "cache is fresh") {
		t.Fatalf("a fresh cache must leave nothing to re-run, got: %v", err)
	}

	// A newly published global rule is a new required input: the cache stales
	// so the rule objects re-run, even though the unit spec did not change.
	grWriteFile(t, repoRoot, "docs/specs/rules/stable/g_rule_new.md", "---\nrule_id: g_rule_new\nrule_scope: global\n---\n## Clauses\nclauses:\n  - id: behavior\n    applies_when: All operations\n    constraint: New constraint.\n")
	result, err = validationcache.CheckValidate(repoRoot, "self")
	if err != nil {
		t.Fatal(err)
	}
	if result.Fresh || !strings.Contains(result.Reason, "rule:g_rule_new") {
		t.Fatalf("a new global rule must stale the cache and name the input: %s", result.Reason)
	}
}

// TestGateRunValidateExtendedRuleStaysFresh pins the boundary between the
// required catalog and a read-only extra input: gate-extend may add a rule
// file to the run's read surface without making it a catalog object, and the
// finalize self-check must not demand a judgment for it.
func TestGateRunValidateExtendedRuleStaysFresh(t *testing.T) {
	repoRoot := createValidateRepo(t)
	mainPath := grWriteSpecWithRefs(t, repoRoot, "self", "none", "b_rule_local")
	grWriteFile(t, repoRoot, "docs/specs/rules/stable/g_rule_http.md", "---\nrule_id: g_rule_http\nrule_scope: global\n---\n## Clauses\nclauses:\n  - id: behavior\n    applies_when: All operations\n    constraint: Stable constraint.\n")
	grWriteFile(t, repoRoot, "docs/specs/rules/candidate/b_rule_local.md", "---\nid: b_rule_local\nscope: unit\n---\n\n# Rule\n\n## Clauses\nclauses:\n  - id: behavior\n    applies_when: All operations\n    constraint: Must use TLS.\n")

	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "self", "--target", "candidate")
	grWriteFile(t, repoRoot, "docs/specs/rules/candidate/b_rule_extra.md", "---\nid: b_rule_extra\nscope: unit\n---\n\n# Rule\n\n## Clauses\nclauses:\n  - id: behavior\n    applies_when: All operations\n    constraint: Read-only extra evidence.\n")
	var extendOut, extendErr bytes.Buffer
	if err := runGateExtend([]string{"--repo-root", repoRoot, "--run", runID, "--paths", "rule:b_rule_extra"}, &extendOut, &extendErr); err != nil {
		t.Fatalf("gate-extend: %v %s", err, extendErr.String())
	}

	main := filepath.ToSlash(strings.TrimPrefix(mainPath, repoRoot+string(filepath.Separator)))
	grSubmitOK(t, repoRoot, runID, "document", grValidateReport([]string{"1", gaterun.ClarityCheck}, map[string][]string{
		"1": {main + ": frontmatter", main + ": Description"},
		"3": {main + ": Acceptance Items"},
		"6": {main + ": Acceptance Items"},
	}))
	grSubmitOK(t, repoRoot, runID, "design", grValidateReport([]string{"2", "3", "4"}, map[string][]string{
		"2": {main + ": Description"},
		"4": {main + ": Description"},
	}))
	grSubmitOK(t, repoRoot, runID, "acceptance", grValidateReport([]string{"5"}, map[string][]string{
		"5": {main + ": Acceptance Items"},
	}))
	grSubmitOK(t, repoRoot, runID, "external", grDependenciesReport(map[string][]string{
		"7": {main + ": frontmatter"},
		"8": {"rule:b_rule_local: all", "rule:g_rule_http: all", "rule:b_rule_extra: all"},
	}))
	grSubmitClarity(t, repoRoot, runID, main)
	grSubmitOK(t, repoRoot, runID, "cross", grCrossReport(main, "Description"))
	out := grFinalizeOK(t, repoRoot, runID)
	if !strings.Contains(out, "Self-check: FRESH") {
		t.Fatalf("finalize must accept a cache with a read-only extended rule, got:\n%s", out)
	}
	result, err := validationcache.CheckValidate(repoRoot, "self")
	if err != nil {
		t.Fatal(err)
	}
	if !result.Fresh {
		t.Fatalf("fresh must accept the cache with the extended read-only rule: %s", result.Reason)
	}
	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/self/validate_result.md")
	if !strings.Contains(cache, "- path: rule:b_rule_extra") {
		t.Fatalf("the extended rule must be part of the cache input surface, got:\n%s", cache)
	}
	if strings.Contains(cache, `"id":"rule:b_rule_extra`) {
		t.Fatalf("a read-only extended rule must not become a catalog object, got:\n%s", cache)
	}
}

func TestGateRunVerifyFlow(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n\nfunc Login() {}\n")

	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, repoRoot, runID, "auth.core", grVerifyItemReport("auth.core", "docs/specs/units/candidate/unit_auth.md", "src/auth.go"))
	grSubmitClarity(t, repoRoot, runID, "docs/specs/units/candidate/unit_auth.md")
	grSubmitOK(t, repoRoot, runID, "cross", grCrossReport("docs/specs/units/candidate/unit_auth.md", "Description"))
	grFinalizeOK(t, repoRoot, runID, "--result", "pass", "--p2-count", "1")

	res, err := validationcache.CheckVerify(repoRoot, "auth")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fresh {
		t.Fatalf("expected verify cache fresh, got: %s", res.Reason)
	}
	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/auth/verify_result.md")
	if !strings.Contains(cache, `check: "item:auth:auth.core"`) || !strings.Contains(cache, "- path: src/auth.go") {
		t.Fatalf("expected the per-item and code declarations, got:\n%s", cache)
	}
}
func TestGateRunRuleTarget(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	rulePath := "docs/specs/rules/candidate/b_rule_http.md"
	grWriteFile(t, repoRoot, rulePath, "---\nrule_id: b_rule_http\nrule_scope: bound\n---\n\n# Rule\n\n## Clauses\nclauses:\n  - id: behavior\n    applies_when: All operations\n    constraint: Must use TLS.\n")

	runID := grPlan(t, repoRoot, "--gate", "validate", "--rule", "b_rule_http", "--target", "candidate")
	var b strings.Builder
	for c := 1; c <= 6; c++ {
		fmt.Fprintf(&b, "%d. %s: PASS — checked\n", c, grCheckNames[fmt.Sprint(c)])
	}
	for c := 1; c <= 6; c++ {
		fmt.Fprintf(&b, "check-%d: %s: Constraint\n", c, rulePath)
	}
	grSubmitOK(t, repoRoot, runID, "checks", b.String())
	grFinalizeOK(t, repoRoot, runID, "--result", "pass")

	res, err := validationcache.CheckRuleValidate(repoRoot, "b_rule_http")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fresh {
		t.Fatalf("expected rule validate cache fresh, got: %s", res.Reason)
	}
}

// TestGateRunRuleCacheExcludesConsumerUnits pins the one-way dependency for
// rule validate (issue #100): a consumer unit spec is not an input-surface
// entry. An unrelated consumer edit — including dropping the rule from its
// rule_refs — leaves the cache FRESH, while an edit to the rule file itself
// stales it.
func TestGateRunRuleCacheExcludesConsumerUnits(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	rulePath := "docs/specs/rules/candidate/b_rule_http.md"
	ruleContent := "---\nrule_id: b_rule_http\nrule_scope: bound\n---\n\n# Rule\n\n## Clauses\nclauses:\n  - id: behavior\n    applies_when: All operations\n    constraint: Must use TLS.\n"
	grWriteFile(t, repoRoot, rulePath, ruleContent)
	grWriteSpecWithRefs(t, repoRoot, "auth", "none", "b_rule_http")

	runID := grPlan(t, repoRoot, "--gate", "validate", "--rule", "b_rule_http", "--target", "candidate")
	var b strings.Builder
	for c := 1; c <= 6; c++ {
		fmt.Fprintf(&b, "%d. %s: PASS — checked\n", c, grCheckNames[fmt.Sprint(c)])
	}
	for c := 1; c <= 6; c++ {
		fmt.Fprintf(&b, "check-%d: %s: Constraint\n", c, rulePath)
	}
	grSubmitOK(t, repoRoot, runID, "checks", b.String())
	grFinalizeOK(t, repoRoot, runID, "--result", "pass")

	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/rule/b_rule_http/validate_result.md")
	if strings.Contains(cache, "unit:auth") || strings.Contains(cache, "docs/specs/units/") {
		t.Fatalf("a consumer unit spec must not be a rule validate input-surface entry, got:\n%s", cache)
	}
	if judgments := grGateJudgments(t, cache); !strings.Contains(judgments, `"findings":[]`) {
		t.Fatalf("expected the zero-finding rule judgment baseline to record an empty findings array, got:\n%s", judgments)
	}

	// A consumer-side edit — even dropping the rule reference — is not a rule
	// input change and must not stale the cache (framework/validation_cache.md;
	// see also spec_writing_guide.md §6.3).
	grWriteSpecWithRefs(t, repoRoot, "auth", "none", "none")
	grWriteSpecWithRefs(t, repoRoot, "unrelated", "none", "none")
	res, err := validationcache.CheckRuleValidate(repoRoot, "b_rule_http")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fresh {
		t.Fatalf("expected the rule validate cache to stay fresh after unit-side edits, got: %s", res.Reason)
	}

	// The rule file itself remains the bound input.
	grWriteFile(t, repoRoot, rulePath, ruleContent+"\nAdditional constraint.\n")
	res, err = validationcache.CheckRuleValidate(repoRoot, "b_rule_http")
	if err != nil {
		t.Fatal(err)
	}
	if res.Fresh {
		t.Fatalf("expected the rule validate cache to go stale after a rule file edit")
	}
}

// ------------------------------------------------------------
// Co-batched code+design sessions
// ------------------------------------------------------------

// grCoBatchedPairedReport is one paired co-batched report: a file's public
// facts block and its unit design block in one session.
func grCoBatchedPairedReport() string {
	return "File: code:src/auth.go\n" +
		"conclusion: FACTS\n" +
		"facts: no potential problems in fixture\n" +
		"\n" +
		"File: design:auth:src/auth.go\n" +
		"spec_requirements: fixture design evidence\n" +
		"Spec basis: Narrative\nSpec basis: Promises\n" +
		"Spec basis: Narrative\nSpec basis: Promises\n" +
		"Architecture assessment:\n" +
		"  conclusion: acceptable\n" +
		"  module_boundaries: sound — reviewed module boundary\n" +
		"  responsibility_organization: sound — reviewed responsibility placement\n" +
		"  dependency_clarity: sound — reviewed dependency direction\n" +
		"  abstraction_level: sound — reviewed abstraction level\n" +
		"  extension_landing_points: sound — reviewed extension seams\n" +
		"  engineering_patterns: sound — reviewed engineering patterns\n" +
		"  gate_findings: none\n" +
		"\n" +
		"Suppressed by spec (0):\n"
}

// grSubmitPrinted submits one session report using the exact session id and
// --keys list a mission printed, mirroring the coordinator's command.
func grSubmitPrinted(t *testing.T, repoRoot, runID, sessionID, keys, report string) error {
	t.Helper()
	run, err := gaterun.Load(repoRoot, runID)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parseGateList(keys)
	if err != nil {
		return err
	}
	grPreparePublic(t, repoRoot, run, parsed)
	report = grAdaptReport(run, report)
	path := filepath.Join(t.TempDir(), "report.md")
	if err := os.WriteFile(path, []byte(report), 0644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	return runGateSubmit([]string{"--repo-root", repoRoot, "--run", runID, "--session", sessionID, "--keys", keys, "--report", path}, &stdout, &stderr)
}

// TestGateRunCoBatchedCodeAndDesign submits one paired report carrying a
// file's public facts block and its unit design block; the public record
// publishes at acceptance and finalize binds the design record to it.
func TestGateRunCoBatchedCodeAndDesign(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")

	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, repoRoot, runID, "auth.core", grVerifyItemReport("auth.core", main, "src/auth.go"))

	keys := []string{"code:src/auth.go", "design:auth:src/auth.go"}
	grSubmitKeys(t, repoRoot, runID, keys, grCoBatchedPairedReport())

	run, err := gaterun.Load(repoRoot, runID)
	if err != nil {
		t.Fatal(err)
	}
	binding, ok := run.Records["code:src/auth.go"]
	if !ok || binding.Source != "executed" {
		t.Fatalf("paired submit must publish the public record, got %+v", binding)
	}
	designCk := run.CoverageByKey("design:auth:src/auth.go")
	if designCk == nil {
		t.Fatal("design coverage key missing")
	}
	public, err := gaterun.PublicResultForDesignKey(repoRoot, run, *designCk)
	if err != nil {
		t.Fatal(err)
	}
	if public.Verdicts["code:src/auth.go"] != "facts" {
		t.Fatalf("expected the published public record, got %+v", public.Verdicts)
	}
	record, err := judgments.Load(repoRoot, binding.Reference)
	if err != nil {
		t.Fatal(err)
	}
	pinned := false
	for _, dep := range record.Dependencies {
		if dep.Path == "src/auth.go" && dep.Hash != "" {
			pinned = true
		}
	}
	if !pinned {
		t.Fatalf("expected the tool-recorded whole-file evidence for the public code check, got %+v", record.Dependencies)
	}

	grSubmitOK(t, repoRoot, runID, "cross", grCrossReport(main, "Description"))
	grFinalizeOK(t, repoRoot, runID, "--result", "pass")

	res, err := validationcache.CheckVerify(repoRoot, "auth")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fresh {
		t.Fatalf("expected verify cache fresh, got: %s", res.Reason)
	}
	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/auth/verify_result.md")
	if !strings.Contains(cache, `check: "code:src/auth.go"`) {
		t.Fatalf("expected the public code check in the cache checks mapping:\n%s", cache)
	}
}

// ------------------------------------------------------------
// Failure records and result consistency
// ------------------------------------------------------------

func TestGateRunFailureRecordDerivesStatus(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")

	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, repoRoot, runID, "auth.core", grVerifyMismatchReport("auth.core", main, "src/auth.go", "P0"))
	grSubmitOK(t, repoRoot, runID, "cross", grCrossReport(main, "Description"))
	grFinalizeOK(t, repoRoot, runID, "--result", "fail", "--p0-count", "1")
	res, err := validationcache.CheckVerify(repoRoot, "auth")
	if err != nil {
		t.Fatal(err)
	}
	if res.Category != validationcache.CategoryBlocked {
		t.Fatalf("expected BLOCKED failure record, got %q: %s", res.Category, res.Reason)
	}
	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/auth/verify_result.md")
	if !strings.Contains(cache, `check: "item:auth:auth.core"`) || !strings.Contains(cache, "status: fail") {
		t.Fatalf("expected the derived per-item status map, got:\n%s", cache)
	}
	if !strings.Contains(cache, "blocking: true") || !strings.Contains(cache, "result: fail") {
		t.Fatalf("expected a failure record, got:\n%s", cache)
	}
}

func TestGateFinalizeDerivesResultAndRejectsJudgmentFlags(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")

	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, repoRoot, runID, "auth.core", grVerifyItemReport("auth.core", main, "src/auth.go"))
	grSubmitClarity(t, repoRoot, runID, main)
	grSubmitOK(t, repoRoot, runID, "cross", grCrossReport(main, "Description"))
	var stdout, stderr bytes.Buffer
	if err := runGateFinalize([]string{"--repo-root", repoRoot, "--run", runID, "--result", "fail"}, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "flag provided but not defined") {
		t.Fatalf("expected coordinator judgment flags to be rejected, got %v", err)
	}
	grFinalizeOK(t, repoRoot, runID)
	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/auth/verify_result.md")
	if !strings.Contains(cache, "result: pass") || !strings.Contains(cache, "p0_count: 0") {
		t.Fatalf("expected the result and counts to be derived from the accepted synthesis, got:\n%s", cache)
	}
	if judgments := grGateJudgments(t, cache); !strings.Contains(judgments, `"findings":[]`) {
		t.Fatalf("expected the zero-finding judgment baseline to record an empty findings array, got:\n%s", judgments)
	}
}

func TestGateCrossFailureForcesDerivedFailure(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteSpecItems(t, repoRoot, "auth", "none", "none", []string{"auth.login", "auth.logout"})
	main := "docs/specs/units/candidate/unit_auth.md"
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")

	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--relationships", strings.Join(verifyCrossItems, ","))
	grSubmitOK(t, repoRoot, runID, "auth.login", grVerifyItemReport("auth.login", main, "src/auth.go"))
	grSubmitOK(t, repoRoot, runID, "auth.logout", grVerifyItemReport("auth.logout", main, "src/auth.go"))
	missingAffected := "Cross-check: 4/5 FAIL — combined contract contradiction\n\n[P1] cross — individually valid claims conflict when combined (actionable)\n\ncross: " + main + ": Description\nEffective status: auth.login = fail\nEffective status: auth.logout = pass\nEffective status: cross = fail\n"
	if _, err := grSubmit(t, repoRoot, runID, "cross", missingAffected); err == nil || !strings.Contains(err.Error(), "at least one affected non-cross logical key") {
		t.Fatalf("expected a new cross finding without affected keys to be rejected, got %v", err)
	}
	cross := "Cross-check: 4/5 FAIL — combined contract contradiction\n\n[P1] cross — individually valid claims conflict when combined (actionable)\nFinding affects: " + grRunFindingID(runID, "cross", 1) + " = auth.login\n\ncross: " + main + ": Description\nEffective status: auth.login = fail\nEffective status: auth.logout = pass\nEffective status: cross = fail\n"
	grSubmitOK(t, repoRoot, runID, "cross", cross)
	grFinalizeOK(t, repoRoot, runID)

	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/auth/verify_result.md")
	if !strings.Contains(cache, "result: fail") || !strings.Contains(cache, "blocking: true") || !strings.Contains(cache, "p1_count: 1") {
		t.Fatalf("expected cross failure to force a blocking derived result, got:\n%s", cache)
	}
	repairID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta")
	repair := mustLoadRun(t, repoRoot, repairID)
	if got := strings.Join(coverageKeysOf(repair), ","); got != "item:auth:auth.login" {
		t.Fatalf("expected the cross finding's affected key to drive repair scope, got %s", got)
	}
	// A relationship re-checks only when its consumed keys re-ran: the failed
	// state_machine_coherence re-synthesizes, while the passing relationships
	// whose consumed keys all carried keep their recorded verdicts.
	if got := strings.Join(repair.CarriedKeys, ","); got != "architecture:auth,code:src/auth.go,design:auth:src/auth.go,item:auth:auth.logout,relationship:contract_consistency,relationship:data_definition_drift,relationship:error_code_conflict,unit:auth" {
		t.Fatalf("expected unaffected keys and unconsumed relationships to be carried, got %s", got)
	}
	if !grContainsString(repair.Relationships, "state_machine_coherence") {
		t.Fatalf("expected the failed relationship re-synthesized, got %v", repair.Relationships)
	}
}

func TestGateVerifyItemIDWithRegexMetacharacterSubmits(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	main := grWriteSpecItems(t, repoRoot, "auth", "none", "none", []string{"auth.core", "auth.co(re"})
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")

	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, repoRoot, runID, "detect:auth.co(re", grVerifyItemReport("auth.co(re", main, "src/auth.go"))
}
func TestGateVerifyMismatchRequiresStructuredType(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")

	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	noType := grVerifyItemBody("auth.core", "MISMATCH", "broken at src/auth.go:1") + "auth.core: " + main + ": Acceptance Items\n"
	if _, err := grSubmit(t, repoRoot, runID, "auth.core", noType); err == nil || !strings.Contains(err.Error(), "requires a type suffix") {
		t.Fatalf("expected the missing MISMATCH type rejection, got %v", err)
	}
	badType := grVerifyItemBody("auth.core", "MISMATCH (banana)", "broken at src/auth.go:1") + "auth.core: " + main + ": Acceptance Items\n"
	if _, err := grSubmit(t, repoRoot, runID, "auth.core", badType); err == nil || !strings.Contains(err.Error(), "requires a type suffix") {
		t.Fatalf("expected the unknown MISMATCH type rejection, got %v", err)
	}
	good := grVerifyItemBody("auth.core", "MISMATCH (structural)", "broken at src/auth.go:1") + grVerifyAnalysisFields("auth.core") + "auth.core: " + main + ": Acceptance Items\n"
	grSubmitOK(t, repoRoot, runID, "auth.core", good)
}
func TestGateFindingsRequireResolutionLabel(t *testing.T) {
	repoRoot := createValidateRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"

	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	noLabel := "2. Design soundness: FAIL — contradiction\n3. Scope integrity: PASS — checked\n4. Evidence-driven vs design-driven consistency: PASS — ok\n\n[P1] design — contradiction\n\ncheck-2: " + main + ": Description\ncheck-4: " + main + ": Description\n"
	if _, err := grSubmit(t, repoRoot, runID, "design", noLabel); err == nil || !strings.Contains(err.Error(), "carries no resolution label") {
		t.Fatalf("expected the missing-label rejection, got %v", err)
	}
	labeled := strings.Replace(noLabel, "[P1] design — contradiction\n", "[P1] design — contradiction (actionable)\n", 1)
	labeled += fmt.Sprintf("Finding affects: %s = 2\n", grRunFindingID(runID, "design", 1))
	grSubmitOK(t, repoRoot, runID, "design", labeled)
}

// TestGateFindingsRequireDetailBlock pins the unified finding contract: a
// finding authored by a validate or cross session must carry its problem,
// evidence, impact, and exactly one fix or decision (with options). The
// fixtures use grSubmitRaw so the contract rejection is not hidden by the
// fixture detail completion helper.
func TestGateFindingsRequireDetailBlock(t *testing.T) {
	repoRoot := createValidateRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"
	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	base := "2. Design soundness: FAIL — contradiction\n3. Scope integrity: PASS — checked\n4. Evidence-driven vs design-driven consistency: PASS — ok\n\n"
	affects := fmt.Sprintf("Finding affects: %s = 2\n", grRunFindingID(runID, "design", 1))

	bare := base + "[P1] design — contradiction (actionable)\n" +
		"check-2: " + main + ": Description\ncheck-4: " + main + ": Description\n" + affects
	if _, err := grSubmitRaw(t, repoRoot, runID, "design", bare); err == nil || !strings.Contains(err.Error(), `missing a non-empty "problem:"`) {
		t.Fatalf("expected the missing-detail rejection, got %v", err)
	}

	noOptions := base + "[P1] design — contradiction (needs_decision)\n" +
		"  problem: the two design statements conflict\n" +
		"  evidence: both statements\n" +
		"  impact: implementation direction is unclear\n" +
		"  decision: choose which statement is authoritative\n" +
		"check-2: " + main + ": Description\ncheck-4: " + main + ": Description\n" + affects
	if _, err := grSubmitRaw(t, repoRoot, runID, "design", noOptions); err == nil || !strings.Contains(err.Error(), "options:") {
		t.Fatalf("expected the missing-options rejection, got %v", err)
	}
}

// TestResolveCrossFindingsRaisesSeverityOnMerge pins D9's conservative
// severity handling: a finding retained or merged into a terminal group takes
// the most severe grade among the group — its detail prefix is rewritten to
// match — with no severity-confirmation chain required.
func TestResolveCrossFindingsRaisesSeverityOnMerge(t *testing.T) {
	input := []gaterun.Finding{
		{ID: "p/F1", Severity: "P1", Text: "high", Detail: "[P1] high — issue", SourceKey: "1"},
		{ID: "p/F2", Severity: "P2", Text: "low", Detail: "[P2] low — issue", SourceKey: "2"},
	}
	dispositions := []gaterun.FindingDisposition{
		{FindingID: "p/F1", Action: "merged", TargetID: "p/F2"},
		{FindingID: "p/F2", Action: "retained"},
	}
	got, err := resolveCrossFindings(input, nil, dispositions)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "p/F2" || got[0].Severity != "P1" || !strings.HasPrefix(got[0].Detail, "[P1]") {
		t.Fatalf("expected the merged group raised to its most severe grade P1, got %+v", got)
	}
	if len(got[0].AffectedKeys) != 1 || got[0].AffectedKeys[0] != "1" {
		t.Fatalf("expected the merged key to flow to the terminal finding, got %+v", got[0])
	}
}

// TestResolveCrossFindingsMergesAffectedObjects pins object-level repair
// attribution across a terminal retain/merge group: a finding merged into the
// retained target keeps both findings' bound objects so the saved failure
// record marks every affected object failed.
func TestResolveCrossFindingsMergesAffectedObjects(t *testing.T) {
	input := []gaterun.Finding{
		{ID: "p/F1", Severity: "P1", Text: "source", Detail: "[P1] source — issue", SourceKey: "5", AffectedKeys: []string{"5"}, AffectedObjects: []string{"item:auth:b:substance"}},
		{ID: "p/F2", Severity: "P1", Text: "target", Detail: "[P1] target — issue", SourceKey: "5", AffectedKeys: []string{"5"}, AffectedObjects: []string{"item:auth:a:substance"}},
	}
	got, err := resolveCrossFindings(input, nil, []gaterun.FindingDisposition{
		{FindingID: "p/F1", Action: "merged", TargetID: "p/F2", Reason: "same root cause"},
		{FindingID: "p/F2", Action: "retained"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("expected one terminal retained finding, got %+v", got)
	}
	if strings.Join(got[0].AffectedObjects, ",") != "item:auth:a:substance,item:auth:b:substance" {
		t.Fatalf("merged affected objects = %v, want both bound objects", got[0].AffectedObjects)
	}

	merged, err := mergeFindingsByID([]gaterun.Finding{
		{ID: "p/F3", Severity: "P1", Text: "same", Detail: "[P1] same — issue", SourceKey: "5", AffectedKeys: []string{"5"}, AffectedObjects: []string{"item:auth:b:substance"}},
		{ID: "p/F3", Severity: "P1", Text: "same", Detail: "[P1] same — issue", SourceKey: "5", AffectedKeys: []string{"5"}, AffectedObjects: []string{"item:auth:a:substance"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(merged) != 1 || strings.Join(merged[0].AffectedObjects, ",") != "item:auth:a:substance,item:auth:b:substance" {
		t.Fatalf("duplicate-session merge affected objects = %+v", merged)
	}

	// Merging a bound finding with an unattributed one stays check-wide; a
	// merge must never narrow a check-wide finding to the bound member's
	// objects.
	input = append(input, gaterun.Finding{
		ID: "p/F4", Severity: "P1", Text: "wide", Detail: "[P1] wide — issue",
		SourceKey: "5", AffectedKeys: []string{"5"},
	})
	wide, err := resolveCrossFindings(input, nil, []gaterun.FindingDisposition{
		{FindingID: "p/F1", Action: "merged", TargetID: "p/F4", Reason: "same root cause"},
		{FindingID: "p/F2", Action: "suppressed", Reason: "duplicate"},
		{FindingID: "p/F4", Action: "retained"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(wide) != 1 || len(wide[0].AffectedObjects) != 0 {
		t.Fatalf("bound+unbound merge must stay check-wide, got %+v", wide)
	}
	dupWide, err := mergeFindingsByID([]gaterun.Finding{
		{ID: "p/F5", Severity: "P1", Text: "same", Detail: "[P1] same — issue", SourceKey: "5", AffectedKeys: []string{"5"}, AffectedObjects: []string{"item:auth:a:substance"}},
		{ID: "p/F5", Severity: "P1", Text: "same", Detail: "[P1] same — issue", SourceKey: "5", AffectedKeys: []string{"5"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(dupWide) != 1 || len(dupWide[0].AffectedObjects) != 0 {
		t.Fatalf("duplicate bound+unbound merge must stay check-wide, got %+v", dupWide)
	}
}

// TestResolveCrossFindingsRegradeLowersWithEvidence pins the evidence-backed
// regrade: the final synthesis may lower a retained finding's grade through a
// `regraded` disposition — the detail prefix follows the lowered grade, a
// merge group still takes the most severe effective grade among its members,
// and the mechanical envelope (strictly lower, never on a P0) rejects
// everything else (framework/severity_policy.md §9.4).
func TestResolveCrossFindingsRegradeLowersWithEvidence(t *testing.T) {
	input := []gaterun.Finding{
		{ID: "p/F1", Severity: "P1", Text: "misplaced", Detail: "[P1] misplaced — issue", SourceKey: "5h"},
	}
	got, err := resolveCrossFindings(input, nil, []gaterun.FindingDisposition{
		{FindingID: "p/F1", Action: "regraded", TargetID: "P2", Reason: "the promise states the same fields completely — placement only"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Severity != "P2" || !strings.HasPrefix(got[0].Detail, "[P2]") {
		t.Fatalf("expected the regraded finding at P2 with the rewritten prefix, got %+v", got)
	}

	// A merged group keeps its most severe effective grade: the regraded P2
	// contributes P2, the merged P1 member keeps the group at P1.
	group := append(append([]gaterun.Finding(nil), input...),
		gaterun.Finding{ID: "p/F0", Severity: "P1", Text: "high", Detail: "[P1] high — issue", SourceKey: "5h"})
	got, err = resolveCrossFindings(group, nil, []gaterun.FindingDisposition{
		{FindingID: "p/F0", Action: "merged", TargetID: "p/F1"},
		{FindingID: "p/F1", Action: "regraded", TargetID: "P2", Reason: "placement only"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Severity != "P1" {
		t.Fatalf("expected the merged group to stay at its most severe effective grade P1, got %+v", got)
	}

	for _, bad := range []gaterun.FindingDisposition{
		{FindingID: "p/F1", Action: "regraded", TargetID: "P1", Reason: "same grade"},
		{FindingID: "p/F1", Action: "regraded", TargetID: "P0", Reason: "higher grade"},
		{FindingID: "p/F1", Action: "regraded", TargetID: "banana", Reason: "not a grade"},
	} {
		if _, err := resolveCrossFindings(input, nil, []gaterun.FindingDisposition{bad}); err == nil {
			t.Fatalf("expected the invalid regrade %+v to be rejected", bad)
		}
	}
	p0 := []gaterun.Finding{{ID: "p/P0", Severity: "P0", Text: "ceiling", Detail: "[P0] ceiling — issue", SourceKey: "1"}}
	if _, err := resolveCrossFindings(p0, nil, []gaterun.FindingDisposition{
		{FindingID: "p/P0", Action: "regraded", TargetID: "P1", Reason: "the ceiling is never regraded"},
	}); err == nil {
		t.Fatal("expected a P0 regrade to be rejected")
	}
}

// TestGateVerifyMismatchFindingIsSelfContained pins the merged verify-item
// contract: a MISMATCH session composes one run-scoped finding whose detail
// carries the shared finding block (problem, evidence, impact, fix, root cause,
// direction), and the final synthesis mission carries that finding as a compact
// judgment record without embedding the report prose.
func TestGateVerifyMismatchFindingIsSelfContained(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grEnableMissionLayout(t, repoRoot)
	grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")

	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, repoRoot, runID, "auth.core", grVerifyMismatchReport("auth.core", main, "src/auth.go", "P1"))
	grAutoSubmitRemaining(t, repoRoot, runID)
	state, err := grLoadSessionState(repoRoot, mustLoadRun(t, repoRoot, runID), "auth.core")
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Result.Findings) != 1 || state.Result.Findings[0].ID != grRunFindingID(runID, "auth.core", 1) {
		t.Fatalf("expected the mismatch finding to carry the run-scoped id, got %+v", state.Result.Findings)
	}
	detail := state.Result.Findings[0].Detail
	for _, want := range []string{"problem:", "evidence:", "- spec:", "- code:", "impact:", "fix:", "root_cause:", "direction:"} {
		if !strings.Contains(detail, want) {
			t.Fatalf("expected the finding detail to carry the self-contained finding block (%q), got:\n%s", want, detail)
		}
	}

	var contextOut, contextErr bytes.Buffer
	if err := runGateMission([]string{"--repo-root", repoRoot, "--run", runID, "--final"}, &contextOut, &contextErr); err != nil {
		t.Fatal(err)
	}
	contextText := contextOut.String()
	for _, want := range []string{
		"auth.core",
		"verdicts: item:auth:auth.core=MISMATCH",
		"root_cause: incomplete",
		grRunFindingID(runID, "auth.core", 1),
	} {
		if !strings.Contains(contextText, want) {
			t.Fatalf("expected the final synthesis context to carry the compact judgment record (%q), got:\n%s", want, contextText)
		}
	}
	if strings.Contains(contextText, "broken at src/auth.go:1") {
		t.Fatalf("the final synthesis context must not embed the accepted report, got:\n%s", contextText)
	}
}

// TestVerifyItemBindsOnlyItsOwnResultInDelta pins the result-binding contract:
// a verify item session consumes no other session's result, so its consumed
// digests stay empty (only the final synthesis binds every accepted result
// plus the carried judgments).
func TestVerifyItemBindsOnlyItsOwnResultInDelta(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	specPath := grWriteSpecItems(t, repoRoot, "auth", "none", "none", []string{"auth.login", "auth.logout"})
	main := "docs/specs/units/candidate/unit_auth.md"
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n\nfunc Login() {}\n")

	fullID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, repoRoot, fullID, "auth.login", grVerifyItemRegionReport("auth.login", main, "src/auth.go"))
	grSubmitOK(t, repoRoot, fullID, "auth.logout", grVerifyItemRegionReport("auth.logout", main, "src/auth.go"))
	grSubmitOK(t, repoRoot, fullID, "cross", fmt.Sprintf("Cross-check: 3/3 PASS — consistent\n\ncross: %s: acceptance_items\n", main))
	grFinalizeOK(t, repoRoot, fullID)

	data, _ := os.ReadFile(specPath)
	edited := strings.Replace(string(data), "    description: Given a caller, When the behavior runs, Then it is accepted.", "    description: Given a caller, When the behavior runs, Then it is accepted. With an edit.", 1)
	if edited == string(data) {
		t.Fatal("item edit did not apply — fixture assumption broken")
	}
	if err := os.WriteFile(specPath, []byte(edited), 0644); err != nil {
		t.Fatal(err)
	}

	deltaID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta")
	deltaRun := mustLoadRun(t, repoRoot, deltaID)
	if !grContainsString(coverageKeysOf(deltaRun), "item:auth:auth.login") {
		t.Fatalf("expected the invalidated item in coverage, got %v", coverageKeysOf(deltaRun))
	}
	if grContainsString(coverageKeysOf(deltaRun), "review") {
		t.Fatalf("a verify delta plan has no review key, got %v", coverageKeysOf(deltaRun))
	}
	// The item edit re-runs the edited item and the judgments that pin the
	// whole spec; the per-file design judgment and the private code record
	// stay carried.
	for _, want := range []string{"code:src/auth.go", "item:auth:auth.logout"} {
		if !grContainsString(deltaRun.CarriedKeys, want) {
			t.Fatalf("expected %s carried over, got %v", want, deltaRun.CarriedKeys)
		}
	}
	if grContainsString(deltaRun.CarriedKeys, "item:auth:auth.login") {
		t.Fatalf("a re-run item must leave the carry set: %v", deltaRun.CarriedKeys)
	}
	grSubmitOK(t, repoRoot, deltaID, "auth.login", grVerifyMismatchReport("auth.login", main, "src/auth.go", "P1"))

	state, err := grLoadSessionState(repoRoot, deltaRun, "auth.login")
	if err != nil {
		t.Fatal(err)
	}
	if len(state.ConsumedResultDigests) != 0 {
		t.Fatalf("expected a verify item to bind no other result, got %v", state.ConsumedResultDigests)
	}
}

// TestRerunOfCodeKeyForcesExecution is the #80 `--rerun` regression: an
// unchanged public `code:<file>` key named with `--rerun` must execute, not be
// silently reused.
func TestRerunOfCodeKeyForcesExecution(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	specPath := grWriteSpecItems(t, repoRoot, "auth", "none", "none", []string{"auth.login"})
	main := "docs/specs/units/candidate/unit_auth.md"
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n\nfunc Login() {}\n")

	fullID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, repoRoot, fullID, "auth.login", grVerifyItemRegionReport("auth.login", main, "src/auth.go"))
	grSubmitOK(t, repoRoot, fullID, "cross", fmt.Sprintf("Cross-check: 3/3 PASS — consistent\n\ncross: %s: acceptance_items\n", main))
	grFinalizeOK(t, repoRoot, fullID)

	data, _ := os.ReadFile(specPath)
	edited := strings.Replace(string(data), "Given a caller, When the behavior runs, Then it is accepted.", "Given a caller, When the behavior runs, Then it is accepted, revised.", 1)
	if err := os.WriteFile(specPath, []byte(edited), 0644); err != nil {
		t.Fatal(err)
	}

	deltaID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta", "--rerun", "code:src/auth.go")
	assertCodeKeyForcedToExecute(t, repoRoot, deltaID, "code:src/auth.go")
}

// assertCodeKeyForcedToExecute pins the single forced-key semantics: the public
// key is marked executed with its own task, is not satisfied by a reused
// record, and stays uncovered until its own report is accepted.
func assertCodeKeyForcedToExecute(t *testing.T, repoRoot, runID, key string) {
	t.Helper()
	run := mustLoadRun(t, repoRoot, runID)
	ck := run.CoverageByKey(key)
	if ck == nil {
		t.Fatalf("%s missing from coverage: %v", key, coverageKeysOf(run))
	}
	if ck.Source != "executed" || ck.Task == "" {
		t.Fatalf("%s must execute with its own task, got source=%q task=%q", key, ck.Source, ck.Task)
	}
	if _, bound := run.Records[key]; bound {
		t.Fatalf("%s must not be satisfied by a reused record: %+v", key, run.Records[key])
	}
	states, err := gaterun.LoadSessionStates(repoRoot, run)
	if err != nil {
		t.Fatal(err)
	}
	covered, _, err := gaterun.CoverageProgress(run, states)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := covered[key]; ok {
		t.Fatalf("%s must still require execution, not be already covered", key)
	}
}

func TestGateFinalizeRejectsCrossDigestMismatch(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")

	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, repoRoot, runID, "auth.core", grVerifyItemReport("auth.core", main, "src/auth.go"))
	grSubmitClarity(t, repoRoot, runID, main)
	grSubmitOK(t, repoRoot, runID, "cross", grCrossReport(main, "Description"))
	run := mustLoadRun(t, repoRoot, runID)
	state, err := grLoadSessionState(repoRoot, run, "cross")
	if err != nil {
		t.Fatal(err)
	}
	for key := range state.ConsumedResultDigests {
		state.ConsumedResultDigests[key] = "sha256:tampered"
		break
	}
	if err := gaterun.SaveSessionState(repoRoot, run, state); err != nil {
		t.Fatal(err)
	}
	if _, err := grFinalize(t, repoRoot, runID); err == nil || !strings.Contains(err.Error(), "consumed digest") {
		t.Fatalf("expected consumed-result digest mismatch to reject finalize, got %v", err)
	}
}

func TestGateRunValidateCandidateFailWritesFailureRecord(t *testing.T) {
	repoRoot := createValidateRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"

	// Seed an existing pass cache that the full-run failure must replace.
	seedRun := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitValidateSessions(t, repoRoot, seedRun, main)
	grFinalizeOK(t, repoRoot, seedRun, "--result", "pass")

	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, repoRoot, runID, "document", grValidateReport([]string{"1", gaterun.ClarityCheck}, map[string][]string{
		"1": {main + ": Description"},
		"3": {main + ": Acceptance Items"},
		"6": {main + ": Acceptance Items"},
	}))
	grSubmitOK(t, repoRoot, runID, "design", "2. Design soundness: FAIL — contradiction\n3. Scope integrity: PASS — checked\n4. Evidence-driven vs design-driven consistency: PASS — ok\n\n[P1] design — contradiction (actionable)\n\ncheck-2: "+main+": Description\ncheck-4: "+main+": Description\n"+fmt.Sprintf("Finding affects: %s = 2\n", grRunFindingID(runID, "design", 1)))
	grSubmitOK(t, repoRoot, runID, "acceptance", grValidateReport([]string{"5"}, map[string][]string{"5": {main + ": Acceptance Items"}}))
	grSubmitOK(t, repoRoot, runID, "external", grDependenciesReport(map[string][]string{
		"7": {main + ": Description"},
		"8": {main + ": Description"},
	}))
	grSubmitClarity(t, repoRoot, runID, main)
	grSubmitOK(t, repoRoot, runID, "cross", grCrossReport(main, "Description"))
	out := grFinalizeOK(t, repoRoot, runID, "--result", "fail", "--p0-count", "1")
	if !strings.Contains(out, "Self-check: BLOCKED") || !strings.Contains(out, "Cache written:") {
		t.Fatalf("expected a published failure record, got:\n%s", out)
	}

	// The failure record replaces the prior pass cache — same shape as a
	// verify full-run FAIL: basis: full, complete pass/fail status map,
	// no carried entries.
	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/auth/validate_result.md")
	for _, want := range []string{"result: fail", "blocking: true", "basis: full", "promise_pins: []", `check: "2"`, "status: fail"} {
		if !strings.Contains(cache, want) {
			t.Fatalf("expected %q in the failure record, got:\n%s", want, cache)
		}
	}
	if strings.Contains(cache, "status: carried") {
		t.Fatalf("a full-run record must not carry judgments, got:\n%s", cache)
	}
	res, err := validationcache.CheckValidate(repoRoot, "auth")
	if err != nil {
		t.Fatal(err)
	}
	if res.Category != validationcache.CategoryBlocked {
		t.Fatalf("expected BLOCKED, got %q: %s", res.Category, res.Reason)
	}

	// fresh shows BLOCKED with the repair recovery advice.
	freshOut, err := freshRun(t, repoRoot, "--unit", "auth")
	if err != nil {
		t.Fatal(err)
	}
	assertGateStatus(t, freshOut, "validate", "BLOCKED")
	if !strings.Contains(freshOut, "revalidate@auth (repair recovery from the failure record)") {
		t.Fatalf("expected the repair advice, got:\n%s", freshOut)
	}
}

// TestGateRunValidateFullFailRecoveryFlow: a candidate validate full FAIL is
// the failure-recovery baseline — the derived run covers the full scope and
// writes a full-basis pass cache.
func TestGateRunValidateFullFailRecoveryFlow(t *testing.T) {
	repoRoot := createValidateRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"

	fullRun := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, repoRoot, fullRun, "document", grValidateReport([]string{"1", gaterun.ClarityCheck}, map[string][]string{
		"1": {main + ": Description"},
		"3": {main + ": Acceptance Items"},
		"6": {main + ": Acceptance Items"},
	}))
	grSubmitOK(t, repoRoot, fullRun, "design", "2. Design soundness: FAIL — contradiction\n3. Scope integrity: PASS — checked\n4. Evidence-driven vs design-driven consistency: PASS — ok\n\n[P1] design — contradiction (actionable)\n\ncheck-2: "+main+": Description\ncheck-4: "+main+": Description\n"+fmt.Sprintf("Finding affects: %s = 2\n", grRunFindingID(fullRun, "design", 1)))
	grSubmitOK(t, repoRoot, fullRun, "acceptance", grValidateReport([]string{"5"}, map[string][]string{"5": {main + ": Acceptance Items"}}))
	grSubmitOK(t, repoRoot, fullRun, "external", grDependenciesReport(map[string][]string{
		"7": {main + ": Description"},
		"8": {main + ": Description"},
	}))
	grSubmitClarity(t, repoRoot, fullRun, main)
	grSubmitOK(t, repoRoot, fullRun, "cross", grCrossReport(main, "Description"))
	grFinalizeOK(t, repoRoot, fullRun, "--result", "fail", "--p0-count", "1")

	// A failure record derives a repair: the failed check re-runs fully, the
	// unchanged pass checks carry, and the record's local P0/P1 finding is
	// injected for disposition.
	recoveryRun := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--mode", "delta")
	recovery := mustLoadRun(t, repoRoot, recoveryRun)
	if recovery.Mode != gaterun.ModeRepair {
		t.Fatalf("a unit validate failure record must derive a repair, got mode %q / %v", recovery.Mode, coverageKeysOf(recovery))
	}
	if got, want := strings.Join(coverageKeysOf(recovery), ","), "design"; got != want {
		t.Fatalf("repair coverage = %s, want %s (carried %v)", got, want, recovery.CarriedKeys)
	}
	// Check 4 has no catalog object, so it re-runs with its design group; it
	// is not a carry candidate. The object-backed pass checks carry.
	for _, key := range []string{"1", "3", "5", "6", "7", "8", "9", gaterun.ClarityCheck} {
		if !stringInList(recovery.CarriedKeys, key) {
			t.Fatalf("pass check %s must carry, got %v", key, recovery.CarriedKeys)
		}
	}
	if !strings.Contains(strings.Join(recovery.Notices, " "), "validate repair") {
		t.Fatalf("expected the validate-repair notice, got %v", recovery.Notices)
	}
	baselineID := grReadJudgmentBaseline(t, repoRoot, "unit", "auth", "validate").Findings[0].ID
	if len(recovery.BaselineFindings) != 1 || recovery.BaselineFindings[0].ID != baselineID {
		t.Fatalf("expected the failure record's local P0/P1 finding injected, got %v", recovery.BaselineFindings)
	}
	if !strings.Contains(strings.Join(recovery.Notices, " "), "injected into the re-run sessions") {
		t.Fatalf("expected the injection notice, got %v", recovery.Notices)
	}

	// The repair re-runs only the failed Check 2. Disposing the finding
	// `not fixed` keeps the defect blocking under its baseline grade — no
	// session-authored finding is needed, the owning check reports FAIL — and
	// the written failure record carries the finding under its original id.
	notFixedReport := "2. Design soundness: FAIL — contradiction persists\n" +
		"4. Evidence-driven vs design-driven consistency: PASS — ok\n" +
		"\ncheck-2: " + main + ": Description\ncheck-4: " + main + ": Description\n" +
		"Baseline finding: " + baselineID + " = not fixed — the contradiction is still in the narrative\n"
	grSubmitOK(t, repoRoot, recoveryRun, "design", notFixedReport)
	grFinalizeOK(t, repoRoot, recoveryRun, "--result", "fail", "--p1-count", "1")

	record := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/auth/validate_result.md")
	for _, want := range []string{"result: fail", "basis: repair", baselineID, "baseline_dispositions", "status: carried", `check: "2"`, "status: fail"} {
		if !strings.Contains(record, want) {
			t.Fatalf("expected the failure record to carry %q, got:\n%s", want, record)
		}
	}

	// The next recovery plan re-injects the unresolved finding.
	nextRun := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--mode", "delta")
	next := mustLoadRun(t, repoRoot, nextRun)
	if len(next.BaselineFindings) != 1 || next.BaselineFindings[0].ID != baselineID {
		t.Fatalf("expected the unresolved finding re-injected, got %v", next.BaselineFindings)
	}

	// Disposing it `fixed` recovers the repair pass cache.
	if next.Mode != gaterun.ModeRepair {
		t.Fatalf("the unresolved finding must keep the recovery on the repair path, got %q (notices %v)", next.Mode, next.Notices)
	}
	fixedReport := "2. Design soundness: PASS — contradiction resolved\n" +
		"4. Evidence-driven vs design-driven consistency: PASS — ok\n" +
		"\ncheck-2: " + main + ": Description\ncheck-4: " + main + ": Description\n" +
		"Baseline finding: " + baselineID + " = fixed — the contradiction was removed from the narrative\n"
	grSubmitOK(t, repoRoot, nextRun, "design", fixedReport)
	grFinalizeOK(t, repoRoot, nextRun, "--result", "pass")

	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/auth/validate_result.md")
	if !strings.Contains(cache, "basis: repair") || !strings.Contains(cache, `check: "2"`) {
		t.Fatalf("expected a repair-basis recovery cache, got:\n%s", cache)
	}
	res, err := validationcache.CheckValidate(repoRoot, "auth")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fresh {
		t.Fatalf("expected the recovery cache to be fresh, got: %s", res.Reason)
	}
}

// ------------------------------------------------------------
// Submit-level validation
// ------------------------------------------------------------

func TestGateSubmitValidation(t *testing.T) {
	repoRoot := createValidateRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"
	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")

	// Empty report.
	if _, err := grSubmit(t, repoRoot, runID, "document", ""); err == nil || !strings.Contains(err.Error(), "empty report") {
		t.Fatalf("expected an empty-report rejection, got %v", err)
	}
	// Missing verdict line.
	if _, err := grSubmit(t, repoRoot, runID, "document", "check-1: "+main+": Description\n"); err == nil || !strings.Contains(err.Error(), "no verdict line") {
		t.Fatalf("expected a missing-verdict rejection, got %v", err)
	}
	// A FAIL verdict with no P0/P1 finding is inconsistent.
	failWithoutFinding := "1. Structural integrity: FAIL — broken\n10. Clarity: PASS — ok\n"
	if _, err := grSubmit(t, repoRoot, runID, "document", failWithoutFinding); err == nil || !strings.Contains(err.Error(), "P0/P1 finding") {
		t.Fatalf("expected a FAIL-without-finding rejection, got %v", err)
	}
	// A report with no dependency declarations is valid: reports carry no
	// scope lines — the tooling records the run's input surface.

	// The rejected attempts are recorded; a valid submission is accepted and
	// terminal.
	grSubmitValidateSessions(t, repoRoot, runID, main)
	state, err := grLoadSessionState(repoRoot, mustLoadRun(t, repoRoot, runID), "document")
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Attempts) != 4 {
		t.Fatalf("expected 4 recorded attempts (3 rejected + 1 accepted), got %d", len(state.Attempts))
	}
	if state.Status != gaterun.SessionAccepted {
		t.Fatalf("expected the structural session accepted, got %q", state.Status)
	}
	if _, err := grSubmit(t, repoRoot, runID, "document", grValidateReport([]string{"1", gaterun.ClarityCheck}, map[string][]string{
		"1": {main + ": Description"},
		"3": {main + ": Acceptance Items"},
		"6": {main + ": Acceptance Items"},
	})); err == nil || !strings.Contains(err.Error(), "already covered") {
		t.Fatalf("expected the accepted session to be terminal, got %v", err)
	}
	for i, a := range state.Attempts {
		if i < 3 && (a.Status != "rejected" || a.RejectionReason == "") {
			t.Fatalf("expected attempt %d to carry a rejection reason, got %+v", i+1, a)
		}
	}
}

func TestConcurrentGateSubmitKeepsFirstTerminalResult(t *testing.T) {
	repoRoot := createValidateRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"
	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	report := grValidateReport([]string{"5"}, map[string][]string{
		"5": {main + ": Acceptance Items"},
	})

	reportPaths := []string{
		grWriteFile(t, repoRoot, "reports/first.md", report+"\nfirst-marker\n"),
		grWriteFile(t, repoRoot, "reports/second.md", report+"\nsecond-marker\n"),
	}
	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for _, reportPath := range reportPaths {
		wg.Add(1)
		go func(path string) {
			defer wg.Done()
			<-start
			var stdout, stderr bytes.Buffer
			errs <- runGateSubmit([]string{"--repo-root", repoRoot, "--run", runID, "--session", "acceptance", "--keys", "acceptance", "--report", path}, &stdout, &stderr)
		}(reportPath)
	}
	close(start)
	wg.Wait()
	close(errs)

	successes, terminalFailures := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			successes++
		case strings.Contains(err.Error(), "already covered"):
			terminalFailures++
		default:
			t.Fatalf("unexpected concurrent submit result: %v", err)
		}
	}
	if successes != 1 || terminalFailures != 1 {
		t.Fatalf("expected one accepted submission and one terminal rejection, got success=%d terminal=%d", successes, terminalFailures)
	}

	run := mustLoadRun(t, repoRoot, runID)
	state, err := grLoadSessionState(repoRoot, run, "acceptance")
	if err != nil {
		t.Fatal(err)
	}
	if state.Status != gaterun.SessionAccepted || len(state.Attempts) != 1 {
		t.Fatalf("expected one immutable accepted attempt, got status=%s attempts=%d", state.Status, len(state.Attempts))
	}
	first := strings.Contains(state.Report, "first-marker")
	second := strings.Contains(state.Report, "second-marker")
	if first == second {
		t.Fatalf("expected exactly one submitted report to persist, got report:\n%s", state.Report)
	}
}

func TestGateFinalizeLoadsRunInsideMutationLock(t *testing.T) {
	repoRoot := createValidateRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitValidateSessions(t, repoRoot, runID, "docs/specs/units/candidate/unit_auth.md")

	lockHeld := make(chan struct{})
	deleteRun := make(chan struct{})
	holderDone := make(chan error, 1)
	go func() {
		holderDone <- gaterun.WithMutation(repoRoot, func() error {
			close(lockHeld)
			<-deleteRun
			run, err := gaterun.Load(repoRoot, runID)
			if err != nil {
				return err
			}
			return gaterun.Delete(repoRoot, run)
		})
	}()
	<-lockHeld

	finalizeStarted := make(chan struct{})
	finalizeDone := make(chan error, 1)
	go func() {
		close(finalizeStarted)
		var stdout, stderr bytes.Buffer
		finalizeDone <- runGateFinalize([]string{"--repo-root", repoRoot, "--run", runID}, &stdout, &stderr)
	}()
	<-finalizeStarted
	close(deleteRun)
	if err := <-holderDone; err != nil {
		t.Fatalf("replace run while holding mutation lock: %v", err)
	}
	if err := <-finalizeDone; err == nil || !strings.Contains(err.Error(), "cannot read gate run") {
		t.Fatalf("expected finalize to reload after replacement and reject the deleted run, got %v", err)
	}
	cachePath := filepath.Join(repoRoot, "docs/specs/meta/validation/unit/auth/validate_result.md")
	if _, err := os.Stat(cachePath); !os.IsNotExist(err) {
		t.Fatalf("replaced run must not publish a cache, stat err=%v", err)
	}
}

func mustLoadRun(t *testing.T, repoRoot, runID string) *gaterun.Run {
	t.Helper()
	run, err := gaterun.Load(repoRoot, runID)
	if err != nil {
		t.Fatal(err)
	}
	return run
}

// ------------------------------------------------------------
// Coverage and publication
// ------------------------------------------------------------

func TestGateRunEvidenceCoverage(t *testing.T) {
	repoRoot := createValidateRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"
	evidence := "docs/specs/units/candidate/evidence/unit_auth.md"
	grWriteFile(t, repoRoot, evidence, "---\nunit: auth\n---\n\n## auth.core — observed\n\nKeys:\n  - item:auth.core\n\nPOST /login.\n")

	// The structural session declares the evidence record as evidence, so
	// the record reaches the validated surface.
	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitValidateSessions(t, repoRoot, runID, main, evidence+": all")
	grFinalizeOK(t, repoRoot, runID, "--result", "pass")
	res, err := validationcache.CheckValidate(repoRoot, "auth")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fresh {
		t.Fatalf("expected FRESH with the evidence record, got: %s", res.Reason)
	}

	// A rejected finalize must not destroy or rewrite the last valid
	// canonical cache. Re-validation and publication are ordered: an error
	// leaves the cache untouched.
	cachePath := filepath.Join(repoRoot, "docs/specs/meta/validation/unit/auth/validate_result.md")
	before, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	runID = grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	if _, err := grFinalize(t, repoRoot, runID, "--result", "pass"); err == nil {
		t.Fatal("expected finalize with pending sessions to reject")
	}
	after, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, before) {
		t.Fatal("rejected finalize changed the prior canonical cache")
	}
	res, err = validationcache.CheckValidate(repoRoot, "auth")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fresh {
		t.Fatalf("expected the preserved cache to remain FRESH, got: %s", res.Reason)
	}

	// A valid later candidate replaces the canonical cache.
	runID = grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitValidateSessions(t, repoRoot, runID, main, evidence+": all")
	grFinalizeOK(t, repoRoot, runID, "--result", "pass", "--timestamp", "2026-09-17T12:34:56Z")
	replaced, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(replaced, before) || !bytes.Contains(replaced, []byte(`timestamp: "2026-09-17T12:34:56Z"`)) {
		t.Fatal("successful finalize did not replace the canonical cache")
	}
}

func TestEvidenceSnapshotDivergencesBindsEntryHash(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")

	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	run, err := gaterun.Load(repoRoot, runID)
	if err != nil {
		t.Fatal(err)
	}
	expected, ok := run.SnapshotHash(repoRoot, "src/auth.go")
	if !ok || expected == "" {
		t.Fatalf("planned surface has no snapshot hash: hash=%q ok=%t", expected, ok)
	}
	matching := []validationcache.FileEntry{{Path: "src/auth.go", Hash: "sha256:" + expected}}
	if got := evidenceSnapshotDivergences(repoRoot, run, matching); len(got) != 0 {
		t.Fatalf("matching evidence unexpectedly diverged: %v", got)
	}
	// Every entry is bound to the plan snapshot: a whole-file change between
	// plan and finalize must reject the finalize, whoever assembled it.
	mismatched := []validationcache.FileEntry{{Path: "src/auth.go", Hash: "sha256:different"}}
	if got := evidenceSnapshotDivergences(repoRoot, run, mismatched); !reflect.DeepEqual(got, []string{"evidence differs from snapshot: src/auth.go"}) {
		t.Fatalf("unexpected mismatch result: %v", got)
	}
	missing := []validationcache.FileEntry{{Path: "src/not-planned.go", Hash: expected}}
	if got := evidenceSnapshotDivergences(repoRoot, run, missing); !reflect.DeepEqual(got, []string{"evidence path absent from snapshot: src/not-planned.go"}) {
		t.Fatalf("unexpected missing-path result: %v", got)
	}
}

func TestGateRunSnapshotDivergences(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	specPath := grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"
	evidence := "docs/specs/units/candidate/evidence/unit_auth.md"
	grWriteFile(t, repoRoot, evidence, "---\nunit: auth\n---\n\n## auth.core — observed\n\nKeys:\n  - item:auth.core\n\nprotocol details\n")
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")
	grWriteFile(t, repoRoot, "tests/auth_test.go", "package tests\n")

	// verifySortedKeys lists every merged verify key of the fixture: the drift
	// in these cases is in material every session reads (the declared surface,
	// or an extra input), so every key is invalidated.
	verifySortedKeys := "architecture:auth,code:src/auth.go,design:auth:src/auth.go,item:auth:auth.core,unit:auth"
	// validateSortedKeys lists every unit validate report key: every group
	// reads the unit's own spec files, so a spec or evidence-record edit invalidates
	// all of them.
	validateSortedKeys := "1,10,2,3,4,5,6,7,8,9"

	cases := []struct {
		name     string
		plan     []string
		sessions func(runID string)
		mutate   func()
		salvage  bool
		// invalidated lists the check keys the salvage must record, joined by
		// commas. Empty means the finalize must still be rejected.
		invalidated string
	}{
		{
			name: "modified spec",
			plan: []string{"--gate", "validate", "--unit", "auth", "--target", "candidate"},
			sessions: func(runID string) {
				grSubmitValidateSessions(t, repoRoot, runID, main, evidence+": all")
			},
			mutate: func() {
				data, _ := os.ReadFile(specPath)
				os.WriteFile(specPath, []byte(strings.Replace(string(data), "Prose.", "Prose. Edited.", 1)), 0644)
			},
			salvage:     true,
			invalidated: validateSortedKeys,
		},
		{
			name: "modified evidence record",
			plan: []string{"--gate", "validate", "--unit", "auth", "--target", "candidate"},
			sessions: func(runID string) {
				grSubmitValidateSessions(t, repoRoot, runID, main, evidence+": all")
			},
			mutate: func() {
				grWriteFile(t, repoRoot, evidence, "---\nunit: auth\n---\n\n## auth.core — observed\n\nKeys:\n  - item:auth.core\n\nPOST /login.\n")
			},
			salvage:     true,
			invalidated: validateSortedKeys,
		},
		{
			name: "modified code",
			plan: []string{"--gate", "verify", "--unit", "auth", "--target", "candidate"},
			sessions: func(runID string) {
				grSubmitOK(t, repoRoot, runID, "auth.core", grVerifyItemReport("auth.core", main, "src/auth.go"))
				grSubmitClarity(t, repoRoot, runID, main)
				grSubmitOK(t, repoRoot, runID, "cross", grCrossReport(main, "Description"))
			},
			mutate:      func() { grWriteFile(t, repoRoot, "src/auth.go", "package auth // edited\n") },
			salvage:     true,
			invalidated: verifySortedKeys,
		},
		{
			name: "modified discovered test input",
			plan: []string{"--gate", "verify", "--unit", "auth", "--target", "candidate", "--inputs-file", grInputsManifest(t, "tests/auth_test.go")},
			sessions: func(runID string) {
				grSubmitOK(t, repoRoot, runID, "auth.core", grVerifyItemReport("auth.core", main, "src/auth.go"))
				grSubmitClarity(t, repoRoot, runID, main)
				grSubmitOK(t, repoRoot, runID, "cross", grCrossReport(main, "Description"))
			},
			mutate:      func() { grWriteFile(t, repoRoot, "tests/auth_test.go", "package tests // edited\n") },
			salvage:     true,
			invalidated: verifySortedKeys,
		},
		{
			// A surface file that appeared mid-run changes the entry set itself
			// (the cache's files list IS the input surface), so the run is
			// discarded instead of salvaged.
			name: "added surface file",
			plan: []string{"--gate", "verify", "--unit", "auth", "--target", "candidate"},
			sessions: func(runID string) {
				grSubmitOK(t, repoRoot, runID, "auth.core", grVerifyItemReport("auth.core", main, "src/auth.go"))
				grSubmitClarity(t, repoRoot, runID, main)
				grSubmitOK(t, repoRoot, runID, "cross", grCrossReport(main, "Description"))
			},
			mutate: func() { grWriteFile(t, repoRoot, "src/extra.go", "package auth\n") },
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runID := grPlan(t, repoRoot, tc.plan...)
			tc.sessions(runID)
			tc.mutate()
			out, err := grFinalize(t, repoRoot, runID, "--result", "pass")
			if !tc.salvage {
				if err == nil {
					t.Fatal("expected the finalize to be rejected after a structural input change")
				}
				if !strings.Contains(err.Error(), "Run state discarded") {
					t.Fatalf("expected the run state to be discarded, got: %v", err)
				}
				if _, serr := os.Stat(filepath.Join(repoRoot, "meta/gate_runs", runID)); !os.IsNotExist(serr) {
					t.Fatal("expected the discarded run state to be removed")
				}
				return
			}
			if err != nil {
				t.Fatalf("expected the content drift to be salvaged, got: %v", err)
			}
			joined := strings.Join(strings.Split(tc.invalidated, ","), ", ")
			if !strings.Contains(out, "Salvaged: result persisted") || !strings.Contains(out, "invalidated check(s): "+joined) {
				t.Fatalf("expected the salvage notice with the affected keys %s, got:\n%s", tc.invalidated, out)
			}
			// The run concluded: the salvaged cache is the run's record.
			if _, serr := os.Stat(filepath.Join(repoRoot, "meta/gate_runs", runID)); !os.IsNotExist(serr) {
				t.Fatal("expected the concluded run state to be removed")
			}
			var cachePath string
			if strings.Contains(strings.Join(tc.plan, " "), "validate") {
				cachePath = "docs/specs/meta/validation/unit/auth/validate_result.md"
			} else {
				cachePath = "docs/specs/meta/validation/unit/auth/verify_result.md"
			}
			cache := grReadCache(t, repoRoot, cachePath)
			if !strings.Contains(cache, "invalidated_checks:") {
				t.Fatalf("expected the salvaged cache to record invalidated checks, got:\n%s", cache)
			}
			for _, key := range strings.Split(tc.invalidated, ",") {
				if !strings.Contains(cache, `  - "`+key+`"`+"\n") {
					t.Fatalf("expected invalidated check %q in the salvaged cache, got:\n%s", key, cache)
				}
			}
			// The gate's own freshness chain reports the salvaged baseline
			// stale: the drifted evidence keeps its plan-time hash and the
			// invalidations are pending until repair re-runs them.
			res, cerr := validationcache.CheckValidate(repoRoot, "auth")
			if strings.Contains(strings.Join(tc.plan, " "), "verify") {
				res, cerr = validationcache.CheckVerify(repoRoot, "auth")
			}
			if cerr != nil {
				t.Fatal(cerr)
			}
			if res.Fresh || res.Category != validationcache.CategoryStale || !strings.Contains(res.Reason, "pending invalidations") {
				t.Fatalf("expected the salvaged cache to be stale with pending invalidations, got fresh=%t category=%s reason=%s", res.Fresh, res.Category, res.Reason)
			}
		})
	}
}

func TestGateRunSalvagesLogicalRefLayerMove(t *testing.T) {
	repoRoot := createValidateRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	grWriteSpecWithRefs(t, repoRoot, "self", "auth", "none")
	main := "docs/specs/units/candidate/unit_self.md"

	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "self", "--target", "candidate")
	grSubmitOK(t, repoRoot, runID, "document", grValidateReport([]string{"1", gaterun.ClarityCheck}, map[string][]string{
		"1": {main + ": Description"},
		"3": {main + ": Acceptance Items"},
		"6": {main + ": Acceptance Items"},
	}))
	grSubmitOK(t, repoRoot, runID, "design", grValidateReport([]string{"2", "3", "4"}, map[string][]string{
		"2": {main + ": Description"},
		"4": {main + ": Description"},
	}))
	grSubmitOK(t, repoRoot, runID, "acceptance", grValidateReport([]string{"5"}, map[string][]string{
		"5": {main + ": Acceptance Items"},
	}))
	grSubmitOK(t, repoRoot, runID, "external", grDependenciesReport(map[string][]string{
		"7": {"unit:auth: Description"},
		"8": {main + ": Description"},
	}))
	grSubmitClarity(t, repoRoot, runID, main)
	grSubmitOK(t, repoRoot, runID, "cross", grCrossReport(main, "Description"))

	// A concurrent promote of the dependency unit moves the logical ref
	// unit:auth to the stable file while its consumed promise contract stays
	// identical. A promise-governed provider ref is not keyed by file bytes or
	// layer path, so the run finalizes without drift or salvage.
	depCandidate := filepath.Join(repoRoot, "docs/specs/units/candidate/unit_auth.md")
	depStable := filepath.Join(repoRoot, "docs/specs/units/stable/unit_auth.md")
	data, _ := os.ReadFile(depCandidate)
	os.MkdirAll(filepath.Dir(depStable), 0755)
	os.WriteFile(depStable, data, 0644)
	os.Remove(depCandidate)

	out, err := grFinalize(t, repoRoot, runID, "--result", "pass")
	if err != nil {
		t.Fatalf("a provider promote with an unchanged contract must not reject or salvage, got %v", err)
	}
	if strings.Contains(out, "Input drift since gate-plan") || strings.Contains(out, "Salvaged:") {
		t.Fatalf("a provider promote with an unchanged contract must not drift, got:\n%s", out)
	}
	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/self/validate_result.md")
	if strings.Contains(cache, "invalidated_checks:") {
		t.Fatalf("an unchanged provider contract must not invalidate checks, got:\n%s", cache)
	}
	res, err := validationcache.CheckValidate(repoRoot, "self")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fresh {
		t.Fatalf("cache must be fresh after a contract-preserving provider promote: %s", res.Reason)
	}
}

func TestGateRunSalvageRepairRecovery(t *testing.T) {
	repoRoot := createValidateRepo(t)
	grEnableMissionLayout(t, repoRoot)
	grWriteSpecWithRefs(t, repoRoot, "self", "auth", "none")
	grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_self.md"

	// A full run finishes executing while a parallel session promotes the
	// dependency unit with a changed contract.
	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "self", "--target", "candidate")
	grSubmitOK(t, repoRoot, runID, "document", grValidateReport([]string{"1", gaterun.ClarityCheck}, map[string][]string{
		"1": {main + ": Description"},
		"3": {main + ": Acceptance Items"},
		"6": {main + ": Acceptance Items"},
	}))
	grSubmitOK(t, repoRoot, runID, "design", grValidateReport([]string{"2", "3", "4"}, map[string][]string{
		"2": {main + ": Description"},
		"4": {main + ": Description"},
	}))
	grSubmitOK(t, repoRoot, runID, "acceptance", grValidateReport([]string{"5"}, map[string][]string{
		"5": {main + ": Acceptance Items"},
	}))
	grSubmitOK(t, repoRoot, runID, "external", grDependenciesReport(map[string][]string{
		"7": {"unit:auth: Description"},
		"8": {main + ": Description"},
	}))
	grSubmitClarity(t, repoRoot, runID, main)
	grSubmitOK(t, repoRoot, runID, "cross", grCrossReport(main, "Description"))

	depCandidate := filepath.Join(repoRoot, "docs/specs/units/candidate/unit_auth.md")
	depStable := filepath.Join(repoRoot, "docs/specs/units/stable/unit_auth.md")
	data, _ := os.ReadFile(depCandidate)
	changed := strings.Replace(string(data), "{invariants: [core]}", "{invariants: [core changed]}", 1)
	if changed == string(data) {
		t.Fatal("fixture contract edit did not apply")
	}
	os.MkdirAll(filepath.Dir(depStable), 0755)
	os.WriteFile(depStable, []byte(changed), 0644)
	os.Remove(depCandidate)

	grFinalizeOK(t, repoRoot, runID, "--result", "pass")

	// Recover only the affected checks.
	deltaRun := grPlan(t, repoRoot, "--gate", "validate", "--unit", "self", "--target", "candidate", "--mode", "delta")
	run := mustLoadRun(t, repoRoot, deltaRun)
	if run.Mode != gaterun.ModeDelta || len(run.Coverage) != 1 || run.Coverage[0].Key != "external" {
		t.Fatalf("a salvaged baseline recovers only affected checks, got mode %q / %v", run.Mode, coverageKeysOf(run))
	}
	if !strings.Contains(strings.Join(run.Notices, " "), "pending invalidations") {
		t.Fatalf("expected the pending-invalidation notice, got %v", run.Notices)
	}
	grSubmitPlannedValidateSessions(t, repoRoot, deltaRun, main)
	grFinalizeOK(t, repoRoot, deltaRun, "--result", "pass")

	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/self/validate_result.md")
	if !strings.Contains(cache, "basis: delta") || strings.Contains(cache, "invalidated_checks:") {
		t.Fatalf("expected the delta recovery cache to clear the invalidations, got:\n%s", cache)
	}
	if !strings.Contains(cache, `check: "2"`) {
		t.Fatalf("expected the carried check 2 evidence, got:\n%s", cache)
	}
	res, err := validationcache.CheckValidate(repoRoot, "self")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fresh {
		t.Fatalf("expected the recovery cache to be fresh, got: %s", res.Reason)
	}

}

func TestGateRunSalvagedDriftStalesEvidence(t *testing.T) {
	repoRoot := createValidateRepo(t)
	specPath := grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"

	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitValidateSessions(t, repoRoot, runID, main)

	// The drift happens inside the run window; the salvaged cache must record
	// the plan-time hash, not the post-drift content, for the drifted file.
	planRun := mustLoadRun(t, repoRoot, runID)
	planHash, ok := planRun.SnapshotHash(repoRoot, main)
	if !ok || planHash == "" {
		t.Fatal("expected the main spec in the plan snapshot")
	}
	data, _ := os.ReadFile(specPath)
	os.WriteFile(specPath, []byte(strings.Replace(string(data), "Prose.", "Prose. Edited.", 1)), 0644)

	grFinalizeOK(t, repoRoot, runID, "--result", "pass")

	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/auth/validate_result.md")
	if !strings.Contains(cache, "hash: sha256:"+planHash) {
		t.Fatalf("expected the drifted entry to keep the plan-time hash %s, got:\n%s", planHash, cache)
	}
}

// TestGateRunSalvagesRemovedSurfaceFile proves a recorded input that
// disappears mid-run is salvaged like any other content drift: the cache keeps
// the plan-time entry (path + hash, empty chunk sequence), the judgments that
// read the file are invalidated, and the unaffected judgments carry.
func TestGateRunSalvagesRemovedSurfaceFile(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")
	grWriteFile(t, repoRoot, "src/other.go", "package auth\n")

	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, repoRoot, runID, "auth.core", grVerifyItemReport("auth.core", main, "src/auth.go"))
	grSubmitOK(t, repoRoot, runID, "cross", grCrossReport(main, "Description"))

	if err := os.Remove(filepath.Join(repoRoot, "src/auth.go")); err != nil {
		t.Fatal(err)
	}

	out, err := grFinalize(t, repoRoot, runID, "--result", "pass")
	if err != nil {
		t.Fatalf("expected the removed input to be salvaged, got %v", err)
	}
	if !strings.Contains(out, "Salvaged: result persisted") {
		t.Fatalf("expected the salvage notice, got:\n%s", out)
	}
	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/auth/verify_result.md")
	if !strings.Contains(cache, "  - path: src/auth.go") {
		t.Fatalf("expected the removed file to keep its plan-time evidence entry, got:\n%s", cache)
	}
	if !strings.Contains(cache, `  - "code:src/auth.go"`) {
		t.Fatalf("expected the removed file's key to be invalidated, got:\n%s", cache)
	}
	if strings.Contains(cache, `  - "code:src/other.go"`) {
		t.Fatalf("an unaffected key must not be invalidated, got:\n%s", cache)
	}
	if !strings.Contains(cache, `check: "code:src/other.go"`) {
		t.Fatalf("expected the unaffected code key to stay covered, got:\n%s", cache)
	}

	res, err := validationcache.CheckVerify(repoRoot, "auth")
	if err != nil {
		t.Fatal(err)
	}
	if res.Fresh || res.Category != validationcache.CategoryStale {
		t.Fatalf("expected the salvaged cache to be stale, got fresh=%t category=%s", res.Fresh, res.Category)
	}
	if !strings.Contains(res.Reason, "pending invalidations") || !strings.Contains(res.Reason, "reverify@auth") {
		t.Fatalf("expected the verify-gate recovery command in the reason, got: %s", res.Reason)
	}

	var freshOut, freshErr bytes.Buffer
	if err := runFresh([]string{"--repo-root", repoRoot, "--unit", "auth"}, &freshOut, &freshErr); err != nil {
		t.Fatalf("fresh: %v (%s)", err, freshErr.String())
	}
	if !strings.Contains(freshOut.String(), "reverify@auth (repair recovery from pending invalidations)") {
		t.Fatalf("expected the repair recovery suggestion, got:\n%s", freshOut.String())
	}
}

// TestGateRunSalvagedFailureRecordReportsStale proves a salvaged failure
// record whose recorded evidence changed reports STALE (the gate's
// stale-over-blocking precedence) without losing its failure-record
// disclosure: the reason still names the unresolved findings and the pending
// invalidations, and the recovery is repair, not delta.
func TestGateRunSalvagedFailureRecordReportsStale(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")

	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, repoRoot, runID, "auth.core", grVerifyMismatchReport("auth.core", main, "src/auth.go", "P1"))
	grSubmitOK(t, repoRoot, runID, "cross", grCrossReport(main, "Description"))

	grWriteFile(t, repoRoot, "src/auth.go", "package auth // edited\n")

	out, err := grFinalize(t, repoRoot, runID)
	if err != nil {
		t.Fatalf("expected the salvaged failure record, got %v", err)
	}
	if !strings.Contains(out, "Self-check: STALE") || strings.Contains(out, "Self-check: BLOCKED") {
		t.Fatalf("a salvaged write must report STALE, got:\n%s", out)
	}
	res, err := validationcache.CheckVerify(repoRoot, "auth")
	if err != nil {
		t.Fatal(err)
	}
	if res.Category != validationcache.CategoryStale || !res.RepairOnly || !res.FailureRecord {
		t.Fatalf("expected a repair-only stale failure record, got category=%s repairOnly=%t failureRecord=%t reason=%s", res.Category, res.RepairOnly, res.FailureRecord, res.Reason)
	}
	if !strings.Contains(res.Reason, "failure record") || !strings.Contains(res.Reason, "pending invalidations") {
		t.Fatalf("expected the failure-record findings and pending invalidations to stay disclosed, got: %s", res.Reason)
	}
}

// ------------------------------------------------------------
// Delta and repair
// ------------------------------------------------------------

func TestGateRunDeltaFlow(t *testing.T) {
	repoRoot := createValidateRepo(t)
	grEnableMissionLayout(t, repoRoot)
	specPath := grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"

	fullRun := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitValidateSessions(t, repoRoot, fullRun, main)
	grFinalizeOK(t, repoRoot, fullRun, "--result", "pass")

	// Editing the unit's own spec is a whole-document change: the mechanical
	// plan covers the full scope and records the run as a full run.
	data, _ := os.ReadFile(specPath)
	os.WriteFile(specPath, []byte(strings.Replace(string(data), "Prose.", "Prose. Edited.", 1)), 0644)

	deltaRun := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--mode", "delta")
	run := mustLoadRun(t, repoRoot, deltaRun)
	if run.Mode != gaterun.ModeDelta {
		t.Fatalf("a section-local edit keeps the object-level delta, got mode %q", run.Mode)
	}
	if len(run.CarriedKeys) == 0 {
		t.Fatalf("a delta plan must carry unaffected checks, got no carried keys")
	}
	grSubmitPlannedValidateSessions(t, repoRoot, deltaRun, main)
	grFinalizeOK(t, repoRoot, deltaRun, "--result", "pass")

	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/auth/validate_result.md")
	if !strings.Contains(cache, "basis: delta") {
		t.Fatalf("expected basis: delta, got:\n%s", cache)
	}
	res, err := validationcache.CheckValidate(repoRoot, "auth")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fresh {
		t.Fatalf("expected the rewritten cache to be fresh, got: %s", res.Reason)
	}

	// A delta plan with nothing changed is refused.
	if _, err := grPlanRaw(repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--mode", "delta"); err == nil || !strings.Contains(err.Error(), "cache is fresh") {
		t.Fatalf("expected the freshness refusal, got %v", err)
	}
}

func TestGateRunDeltaNewEvidenceRecordCoversFullScope(t *testing.T) {
	repoRoot := createValidateRepo(t)
	grEnableMissionLayout(t, repoRoot)
	grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"

	fullRun := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitValidateSessions(t, repoRoot, fullRun, main)
	grFinalizeOK(t, repoRoot, fullRun, "--result", "pass")

	evidence := "docs/specs/units/candidate/evidence/unit_auth.md"
	grWriteFile(t, repoRoot, evidence, "---\nunit: auth\n---\n\n## auth.core — observed\n\nKeys:\n  - item:auth.core\n\nMore.\n")

	deltaRun := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--mode", "delta")
	run := mustLoadRun(t, repoRoot, deltaRun)
	if run.Mode != gaterun.ModeFull {
		t.Fatalf("a new own evidence record is own content and must cover the full scope, got %q", run.Mode)
	}
	if len(run.Coverage) != 4 {
		t.Fatalf("expected the four coverage groups, got %v", coverageKeysOf(run))
	}
	if !strings.Contains(strings.Join(run.Notices, " "), evidence) {
		t.Fatalf("expected the changed evidence record in the notice, got %v", run.Notices)
	}
}

func TestGateRunPeerEditDoesNotStaleValidateCache(t *testing.T) {
	repoRoot := createValidateRepo(t)
	grEnableMissionLayout(t, repoRoot)
	specPath := grWriteSpec(t, repoRoot, "auth")
	peerPath := grWriteSpec(t, repoRoot, "beta")
	main := specPath
	desc := main + ": Description"
	accept := main + ": Acceptance Items"

	fullRun := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, repoRoot, fullRun, "document", grValidateReport([]string{"1", gaterun.ClarityCheck}, map[string][]string{
		"1": {main + ": frontmatter", desc},
		"3": {accept},
		"6": {accept},
	}))
	grSubmitOK(t, repoRoot, fullRun, "design", grValidateReport([]string{"2", "3", "4"}, map[string][]string{
		"2": {desc},
		"4": {desc},
	}))
	grSubmitOK(t, repoRoot, fullRun, "acceptance", grValidateReport([]string{"5"}, map[string][]string{
		"5": {accept},
	}))
	grSubmitOK(t, repoRoot, fullRun, "external", grDependenciesReport(map[string][]string{
		"7": {desc},
		"8": {desc},
		"9": {accept},
	}))
	grSubmitClarity(t, repoRoot, fullRun, main)
	grSubmitOK(t, repoRoot, fullRun, "cross", grCrossReport(main, "Description"))
	grFinalizeOK(t, repoRoot, fullRun, "--result", "pass")

	res, err := validationcache.CheckValidate(repoRoot, "auth")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fresh {
		t.Fatalf("expected the fresh cache, got: %s", res.Reason)
	}

	// An unrelated peer's edit must leave auth's validate cache fresh: beta is
	// not among auth's promise providers, so it is not part of auth's input surface.
	data, err := os.ReadFile(peerPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(peerPath, []byte(strings.Replace(string(data), "Given a caller, When the behavior runs, Then it is accepted.", "Given a caller, When the behavior runs, Then it is accepted. Changed.", 1)), 0644); err != nil {
		t.Fatal(err)
	}

	res, err = validationcache.CheckValidate(repoRoot, "auth")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fresh {
		t.Fatalf("peer edit must not stale the validate cache, got stale: %s", res.Reason)
	}

	// Nothing in auth's own surface changed, so a delta plan is refused.
	if _, err := grPlanRaw(repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--mode", "delta"); err == nil || !strings.Contains(err.Error(), "cache is fresh") {
		t.Fatalf("expected the freshness refusal after an unrelated peer edit, got %v", err)
	}
}

func TestRuleOutcomeRejectsCarriedRerunOverlap(t *testing.T) {
	run := &gaterun.Run{
		TargetKind:  gaterun.TargetKindRule,
		CarriedKeys: []string{"1"},
		CarriedResults: []gaterun.SessionResult{{
			SessionID:       "carried:1",
			EffectiveStatus: map[string]string{"1": "pass"},
		}},
	}
	report := reportRef{
		spec: &gaterun.SessionSpec{SessionID: "checks", Kind: gaterun.SessionKindChecks},
		result: &gaterun.SessionResult{
			SessionID: "checks",
			Verdicts:  map[string]string{"1": "PASS"},
		},
	}
	if _, err := deriveGateOutcome(run, []reportRef{report}); err == nil || !strings.Contains(err.Error(), "both carried and re-run") {
		t.Fatalf("expected carried/re-run overlap to fail closed, got %v", err)
	}
}

func TestRuleOutcomeDeduplicatesCarriedFindings(t *testing.T) {
	shared := gaterun.Finding{ID: "checks/F1", Severity: "P1", Resolution: "actionable", Text: "shared", SourceKey: "1", AffectedKeys: []string{"2"}}
	run := &gaterun.Run{TargetKind: gaterun.TargetKindRule}
	for i := 1; i <= 5; i++ {
		key := fmt.Sprint(i)
		run.CarriedKeys = append(run.CarriedKeys, key)
		status := "pass"
		if i == 1 || i == 2 {
			status = "fail"
		}
		result := gaterun.SessionResult{SessionID: "carried:" + key, EffectiveStatus: map[string]string{key: status}}
		if i == 1 || i == 2 {
			result.Findings = []gaterun.Finding{shared}
		}
		run.CarriedResults = append(run.CarriedResults, result)
	}
	report := reportRef{
		spec: &gaterun.SessionSpec{SessionID: "checks", Kind: gaterun.SessionKindChecks},
		result: &gaterun.SessionResult{
			SessionID: "checks",
			Verdicts:  map[string]string{"6": "PASS"},
		},
	}
	outcome, err := deriveGateOutcome(run, []reportRef{report})
	if err != nil {
		t.Fatal(err)
	}
	if len(outcome.Findings) != 1 || outcome.Counts[1] != 1 || len(outcome.EffectiveStatus) != 6 || outcome.SynthesisDigest == "" {
		t.Fatalf("expected one canonical carried finding and a complete outcome, got %+v", outcome)
	}
	if outcome.ActionableCount != 1 || outcome.NeedsDecisionCount != 0 {
		t.Fatalf("expected the carried actionable finding to be reflected in the resolution counts, got actionable=%d needs_decision=%d",
			outcome.ActionableCount, outcome.NeedsDecisionCount)
	}
}

func TestValidateFailureRecordRecoversWithFullRun(t *testing.T) {
	repoRoot := createValidateRepo(t)
	specPath := grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"

	fullRun := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitValidateSessions(t, repoRoot, fullRun, main)
	grFinalizeOK(t, repoRoot, fullRun)

	data, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(data), "## Design Narrative\n### Narrative\n\nProse.", "## Design Narrative\n### Narrative\n\nProse. Changed.", 1)
	if err := os.WriteFile(specPath, []byte(edited), 0644); err != nil {
		t.Fatal(err)
	}

	// An own-content change covers the full scope; the design group fails.
	deltaRun := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--mode", "delta")
	run := mustLoadRun(t, repoRoot, deltaRun)
	if run.Mode != gaterun.ModeDelta {
		t.Fatalf("expected the object-level delta, got mode %q", run.Mode)
	}
	for _, ck := range run.Coverage {
		checks := run.ReportKeys(ck)
		scopes := map[string][]string{}
		for _, key := range checks {
			scopes[key] = []string{main + ": Description"}
		}
		report := grValidateReport(checks, scopes)
		if ck.Key == "design" {
			report = strings.Replace(report, "2. Design soundness: PASS — checked", "2. Design soundness: FAIL — combined design contradiction", 1)
			report += "\n[P1] design — combined design contradiction (actionable)\n"
			report += fmt.Sprintf("Finding affects: %s = 2\n", grRunFindingID(deltaRun, "design", 1))
		}
		grSubmitOK(t, repoRoot, deltaRun, ck.Key, report)
	}
	grSubmitOK(t, repoRoot, deltaRun, "cross", grCrossReport(main, "Description"))
	grFinalizeOK(t, repoRoot, deltaRun)

	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/auth/validate_result.md")
	if !strings.Contains(cache, "result: fail") || !strings.Contains(cache, "basis: delta") || !strings.Contains(cache, "blocking: true") {
		t.Fatalf("expected a delta failure record, got:\n%s", cache)
	}
	if _, err := grPlanRaw(repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--mode", "repair"); err == nil || !strings.Contains(err.Error(), "must be full or delta") {
		t.Fatalf("expected the repair value to be rejected, got %v", err)
	}
	// The full run is the recovery path.
	if _, err := grPlanRaw(repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--mode", "full"); err != nil {
		t.Fatalf("expected the full recovery plan, got %v", err)
	}
}

func TestGateRunRepairFlow(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grEnableMissionLayout(t, repoRoot)
	grWriteSpecItems(t, repoRoot, "auth", "none", "none", []string{"auth.login", "auth.logout"})
	main := "docs/specs/units/candidate/unit_auth.md"
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")

	fullRun := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, repoRoot, fullRun, "auth.login", grVerifyMismatchReport("auth.login", main, "src/auth.go", "P0"))
	grSubmitOK(t, repoRoot, fullRun, "auth.logout", grVerifyItemReport("auth.logout", main, "src/auth.go"))
	grSubmitOK(t, repoRoot, fullRun, "cross", grCrossReport(main, "Description"))
	grFinalizeOK(t, repoRoot, fullRun, "--result", "fail", "--p0-count", "1")

	repairRun := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta")
	run := mustLoadRun(t, repoRoot, repairRun)
	if got := coverageKeysOf(run); strings.Join(got, ",") != "item:auth:auth.login" {
		t.Fatalf("expected the failed item, got %v", got)
	}
	if strings.Join(run.CarriedKeys, ",") != "architecture:auth,code:src/auth.go,design:auth:src/auth.go,item:auth:auth.logout,unit:auth" {
		t.Fatalf("expected auth.logout and the quality key carried over, got %v", run.CarriedKeys)
	}
	repairMission := missionJSON(t, repoRoot, repairRun, "auth.login")
	if repairMission.Mode != "repair" || strings.Join(repairMission.Sessions[0].CheckKeys, ",") != "item:auth:auth.login" {
		t.Fatalf("repair mission repeats a carried check: %+v", repairMission)
	}
	grSubmitOK(t, repoRoot, repairRun, "auth.login", grVerifyItemReport("auth.login", main, "src/auth.go"))
	repairCross := missionJSON(t, repoRoot, repairRun, "cross")
	if len(repairCross.Sessions[0].CarriedResults) == 0 || len(repairCross.Sessions[0].Dependencies) != 1 {
		t.Fatalf("repair cross mission lost carried or dependency results: %+v", repairCross.Sessions[0])
	}
	grSubmitClarity(t, repoRoot, repairRun, main)
	grSubmitOK(t, repoRoot, repairRun, "cross", grCrossReport(main, "Description"))
	grFinalizeOK(t, repoRoot, repairRun, "--result", "pass")

	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/auth/verify_result.md")
	if !strings.Contains(cache, "basis: repair") || !strings.Contains(cache, `check: "item:auth:auth.logout"`) {
		t.Fatalf("expected a repair cache carrying auth.logout, got:\n%s", cache)
	}
	res, err := validationcache.CheckVerify(repoRoot, "auth")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fresh {
		t.Fatalf("expected the repair cache to be fresh, got: %s", res.Reason)
	}
}

// ------------------------------------------------------------
// Status, usage, lifecycle
// ------------------------------------------------------------

func TestGateStatusReportsProgress(t *testing.T) {
	repoRoot := createValidateRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"
	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, repoRoot, runID, "document", grValidateReport([]string{"1", gaterun.ClarityCheck}, map[string][]string{
		"1": {main + ": Description"},
		"3": {main + ": Acceptance Items"},
		"6": {main + ": Acceptance Items"},
	}))

	var stdout, stderr bytes.Buffer
	if err := runGateStatus([]string{"--repo-root", repoRoot}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), runID) || !strings.Contains(stdout.String(), "coverage 1/4 covered") || !strings.Contains(stdout.String(), "1 session(s) (1 accepted, 0 pending, 0 rejected, 0 over capacity)") {
		t.Fatalf("unexpected status listing:\n%s", stdout.String())
	}

	stdout.Reset()
	if err := runGateStatus([]string{"--repo-root", repoRoot, "--run", runID}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	out := stdout.String()
	if !strings.Contains(out, "accepted") || !strings.Contains(out, "gate-submit") {
		t.Fatalf("expected session detail and the next submit action, got:\n%s", out)
	}
	if !strings.Contains(out, "next rejection") && !strings.Contains(out, "pending") {
		t.Fatalf("expected pending session detail, got:\n%s", out)
	}
}

func TestGateRunUsageErrors(t *testing.T) {
	repoRoot := createValidateRepo(t)
	grWriteSpec(t, repoRoot, "auth")

	planCases := []struct {
		name string
		args []string
		want string
	}{
		{"missing gate", []string{"--unit", "auth", "--target", "candidate"}, "must be validate or verify"},
		{"missing target", []string{"--gate", "validate", "--unit", "auth"}, "candidate or stable"},
		{"mutually exclusive", []string{"--gate", "validate", "--unit", "auth", "--rule", "b_rule_http", "--target", "candidate"}, "mutually exclusive"},
		{"invalid mode", []string{"--gate", "validate", "--unit", "auth", "--target", "candidate", "--mode", "nope"}, "full or delta"},
		{"traversal rule name", []string{"--gate", "validate", "--rule", "../../../tmp/evil", "--target", "candidate"}, "is invalid"},
		{"traversal unit name", []string{"--gate", "validate", "--unit", "../../auth", "--target", "candidate"}, "is invalid"},
	}
	for _, tc := range planCases {
		t.Run("plan: "+tc.name, func(t *testing.T) {
			if _, err := grPlanRaw(repoRoot, tc.args...); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}

	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	finalizeCases := []struct {
		name string
		args []string
		want string
	}{
		{"missing run", nil, "--run is required"},
		{"removed judgment flag", []string{"--run", runID, "--result", "maybe"}, "flag provided but not defined"},
	}
	for _, tc := range finalizeCases {
		t.Run("finalize: "+tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			args := append([]string{"--repo-root", repoRoot}, tc.args...)
			if err := runGateFinalize(args, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}

	// gate-submit requires its flags.
	var stdout, stderr bytes.Buffer
	if err := runGateSubmit([]string{"--repo-root", repoRoot, "--run", runID}, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "--session") {
		t.Fatalf("expected the gate-submit usage error, got %v", err)
	}
}

func TestGateRunConsumedRunCloses(t *testing.T) {
	repoRoot := createValidateRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"

	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitValidateSessions(t, repoRoot, runID, main)
	grFinalizeOK(t, repoRoot, runID, "--result", "pass")

	// The finalize concluded the run by removing its state, so the run can no
	// longer accept a second finalize or any submission.
	if _, err := grFinalize(t, repoRoot, runID, "--result", "pass"); err == nil || !strings.Contains(err.Error(), "cannot read gate run") {
		t.Fatalf("expected a concluded run to reject a second finalize, got %v", err)
	}
	if _, err := grSubmit(t, repoRoot, runID, "cross", grCrossReport(main, "Description")); err == nil || !strings.Contains(err.Error(), "cannot read gate run") {
		t.Fatalf("expected a concluded run to reject submissions, got %v", err)
	}
}

func TestGateRunReplanReplacesPreviousRun(t *testing.T) {
	repoRoot := createValidateRepo(t)
	grWriteSpec(t, repoRoot, "auth")

	first := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	second := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	if first == second {
		t.Fatal("expected distinct run ids")
	}
	if _, err := os.Stat(filepath.Join(repoRoot, "meta/gate_runs", first)); !os.IsNotExist(err) {
		t.Fatal("expected the replaced run state directory to be deleted")
	}
	grSubmitValidateSessions(t, repoRoot, second, "docs/specs/units/candidate/unit_auth.md")
	grFinalizeOK(t, repoRoot, second, "--result", "pass")
}

func TestGateRunRecordsAuditRunID(t *testing.T) {
	repoRoot := createValidateRepo(t)
	grWriteSpec(t, repoRoot, "auth")

	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitValidateSessions(t, repoRoot, runID, "docs/specs/units/candidate/unit_auth.md")
	grFinalizeOK(t, repoRoot, runID, "--result", "pass")

	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/auth/validate_result.md")
	if !strings.Contains(cache, "gate_run: "+runID) {
		t.Fatalf("expected the audit run id, got:\n%s", cache)
	}
}

func TestGateRunRoundTripWithFresh(t *testing.T) {
	repoRoot := createValidateRepo(t)
	grWriteSpec(t, repoRoot, "auth")

	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitValidateSessions(t, repoRoot, runID, "docs/specs/units/candidate/unit_auth.md")
	grFinalizeOK(t, repoRoot, runID, "--result", "pass")

	var stdout, stderr bytes.Buffer
	if err := runFresh([]string{"--repo-root", repoRoot, "--unit", "auth"}, &stdout, &stderr); err != nil {
		t.Fatalf("fresh failed: %v", err)
	}
	if out := stdout.String(); !strings.Contains(out, "validate  FRESH") {
		t.Fatalf("expected validate FRESH in fresh output, got:\n%s", out)
	}
}

func TestGateRunContentEditStales(t *testing.T) {
	repoRoot := createValidateRepo(t)
	specPath := grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"

	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitValidateSessions(t, repoRoot, runID, main)
	grFinalizeOK(t, repoRoot, runID, "--result", "pass")

	data, _ := os.ReadFile(specPath)
	os.WriteFile(specPath, []byte(strings.Replace(string(data), "Prose.", "Prose. Edited.", 1)), 0644)

	res, err := validationcache.CheckValidate(repoRoot, "auth")
	if err != nil {
		t.Fatal(err)
	}
	if res.Fresh {
		t.Fatal("expected the cache to go stale after editing a recorded file")
	}
	report, err := validationcache.DeriveChangeReport(repoRoot, "unit", "auth", "validate")
	if err != nil {
		t.Fatal(err)
	}
	if report.Empty() {
		t.Fatal("expected the recorded content change in the change report")
	}
}

// ------------------------------------------------------------
// Stable-only targets
// ------------------------------------------------------------
func TestGatePlanStableRequiresStableOnly(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	grWriteFile(t, repoRoot, "docs/specs/units/stable/unit_auth.md", "---\nid: auth\nrule_refs: none\n---\n\n# Auth\n")
	if _, err := grPlanRaw(repoRoot, "--gate", "validate", "--unit", "auth", "--target", "stable"); err == nil || !strings.Contains(err.Error(), "stable-only") {
		t.Fatalf("expected a stable-only error, got %v", err)
	}
}

// ------------------------------------------------------------
// Path-form validation
// ------------------------------------------------------------

func TestGateRunOverlappingLogicalInputIsAvailableToEverySession(t *testing.T) {
	repoRoot := createValidateRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	grWriteSpecWithRefs(t, repoRoot, "self", "auth", "none")

	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "self", "--target", "candidate", "--inputs-file", grInputsManifest(t, "unit:auth"))
	run := mustLoadRun(t, repoRoot, runID)
	for _, key := range []string{"document", "design", "acceptance", "external"} {
		spec := grRunSpec(t, repoRoot, runID, key)
		if !containsString(spec.ReadRefs, "unit:auth") {
			t.Fatalf("explicit logical input must be available to %s, got %+v", key, spec.ReadRefs)
		}
	}
	crossSpec, err := grBuildSessionSpec(repoRoot, run, []string{gaterun.CrossKey})
	if err != nil {
		t.Fatal(err)
	}
	if !containsString(crossSpec.ReadRefs, "unit:auth") {
		t.Fatalf("explicit logical input must be available to the final synthesis, got %+v", crossSpec.ReadRefs)
	}
}

// grVerifyItemRegionReport builds a verify item session report whose own-spec
// declaration is the item region (`acceptance_item:<id>`).
func grVerifyItemRegionReport(item, specPath, codeFile string) string {
	return grVerifyItemBody(item, "ALIGNED", codeFile+":1") + fmt.Sprintf("%s: %s: acceptance_item:%s\n%s: %s: all\n", item, specPath, item, item, codeFile)
}

func TestGateSubmitRejectsFinalSynthesisBeforeCoverage(t *testing.T) {
	root := createCLITestRepo(t)
	grEnableMissionLayout(t, root)
	main := grWriteSpec(t, root, "auth")
	grWriteFile(t, root, "src/auth.go", "package auth\n")
	id := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	if err := sharedSubmit(t, root, id, "cross", "Cross-check: 1/1 PASS — consistent\n\ncross: "+main+": acceptance_items\n"); err == nil || !strings.Contains(err.Error(), "uncovered") {
		t.Fatalf("early final synthesis must be rejected, got %v", err)
	}
}

func TestGateRunVerifyItemLevelDelta(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grEnableMissionLayout(t, repoRoot)
	specPath := grWriteSpecItems(t, repoRoot, "auth", "none", "none", []string{"auth.login", "auth.logout"})
	main := "docs/specs/units/candidate/unit_auth.md"
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n\nfunc Login() {}\n")

	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, repoRoot, runID, "auth.login", grVerifyItemRegionReport("auth.login", main, "src/auth.go"))
	grSubmitOK(t, repoRoot, runID, "auth.logout", grVerifyItemRegionReport("auth.logout", main, "src/auth.go"))
	grSubmitOK(t, repoRoot, runID, "cross", fmt.Sprintf("Cross-check: 3/3 PASS — consistent\n\ncross: %s: acceptance_items\n", main))
	grFinalizeOK(t, repoRoot, runID, "--result", "pass")

	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/auth/verify_result.md")
	if !strings.Contains(cache, "chunker: ") || !strings.Contains(cache, "chunks:") {
		t.Fatalf("expected the whole-file chunk evidence in the verify cache, got:\n%s", cache)
	}
	original := grReadJudgmentBaseline(t, repoRoot, "unit", "auth", "verify")
	// Each item judgment pins its own item region (located by id), so
	// reordering items never invalidates the recorded conclusion.
	for _, item := range []string{"auth.login", "auth.logout"} {
		binding, ok := original.Records["item:auth:"+item]
		if !ok {
			t.Fatalf("no judgment record for item %s", item)
		}
		record, err := judgments.Load(repoRoot, binding.Reference)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, dep := range record.Dependencies {
			for _, d := range dep.Deps {
				if strings.HasPrefix(d, "region:acceptance_item:"+item+":") {
					found = true
				}
			}
		}
		if !found {
			t.Fatalf("item %s judgment does not pin its item region: %+v", item, record.Dependencies)
		}
	}

	// Reorder the complete item blocks without changing their content. Both
	// item-level evidence and the final synthesis's semantic whole-set
	// judgment must stay fresh (item regions are order-insensitive).
	text, err := contenthash.FileText(specPath)
	if err != nil {
		t.Fatal(err)
	}
	loginRegion, ok := contenthash.LocateAcceptanceItemRegion(text, "auth.login")
	if !ok {
		t.Fatal("auth.login region not found")
	}
	logoutRegion, ok := contenthash.LocateAcceptanceItemRegion(text, "auth.logout")
	if !ok {
		t.Fatal("auth.logout region not found")
	}
	swapped := strings.Replace(text, loginRegion.Text+"\n"+logoutRegion.Text, logoutRegion.Text+"\n"+loginRegion.Text, 1)
	if swapped == text {
		swapped = strings.Replace(text, loginRegion.Text+"\n\n"+logoutRegion.Text, logoutRegion.Text+"\n\n"+loginRegion.Text, 1)
	}
	if swapped == text {
		t.Fatal("item reorder did not apply — fixture assumption broken")
	}
	if err := os.WriteFile(specPath, []byte(swapped), 0644); err != nil {
		t.Fatal(err)
	}
	res, err := validationcache.CheckVerify(repoRoot, "auth")
	if err != nil {
		t.Fatal(err)
	}
	// No recorded conclusion depends on item ordering: item regions keep their
	// content identity when reordered, and the unit-scan rows and architecture
	// anchors pin promise/evidence regions and declared design content, not the
	// whole spec file. The cache therefore stays fresh; the delta planner
	// judges the same pins when a real edit lands.
	if !res.Fresh {
		t.Fatalf("a pure item reorder invalidates no recorded conclusion — the cache must stay fresh: %s", res.Reason)
	}

	// Edit only the auth.login item — auth.logout's evidence is unchanged.
	data, _ := os.ReadFile(specPath)
	edited := strings.Replace(string(data), "  - id: auth.login\n    promise: auth.core\n    source: [Narrative]\n    description: Given a caller, When the behavior runs, Then it is accepted.", "  - id: auth.login\n    promise: auth.core\n    source: [Narrative]\n    description: Given a caller, When the behavior runs, Then it is accepted. With an edit.", 1)
	if edited == string(data) {
		t.Fatal("item edit did not apply — fixture assumption broken")
	}
	if err := os.WriteFile(specPath, []byte(edited), 0644); err != nil {
		t.Fatal(err)
	}

	deltaRun := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta")
	run := mustLoadRun(t, repoRoot, deltaRun)
	// The item edit changes the item's own region (auth.login re-runs) and the
	// whole-unit judgments that pin the spec (they re-run too); the other
	// item's region is untouched and carries mechanically.
	if !grContainsString(coverageKeysOf(run), "item:auth:auth.login") {
		t.Fatalf("expected the invalidated item in coverage, got %v", coverageKeysOf(run))
	}
	if grContainsString(coverageKeysOf(run), "review") {
		t.Fatalf("a verify delta plan has no review key, got %v", coverageKeysOf(run))
	}
	if !grContainsString(run.CarriedKeys, "item:auth:auth.logout") {
		t.Fatalf("expected auth.logout carried over, got %v", run.CarriedKeys)
	}
	if grContainsString(run.CarriedKeys, "item:auth:auth.login") {
		t.Fatalf("a re-run item must leave the carry set: %v", run.CarriedKeys)
	}

	grSubmitOK(t, repoRoot, deltaRun, "auth.login", grVerifyItemRegionReport("auth.login", main, "src/auth.go"))
	grAutoSubmitRemaining(t, repoRoot, deltaRun)
	grSubmitOK(t, repoRoot, deltaRun, "cross", fmt.Sprintf("Cross-check: 3/3 PASS — consistent\n\ncross: %s: acceptance_items\n", main))
	grFinalizeOK(t, repoRoot, deltaRun, "--result", "pass")

	cache = grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/auth/verify_result.md")
	if !strings.Contains(cache, "basis: delta") {
		t.Fatalf("expected basis: delta, got:\n%s", cache)
	}
	res, err = validationcache.CheckVerify(repoRoot, "auth")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fresh {
		t.Fatalf("expected the delta cache fresh, got: %s", res.Reason)
	}

	// The unchanged item keeps its reviewed decision but must be accepted in
	// the new spec context so stable protection can reuse it after promotion.
	state := grReadJudgmentBaseline(t, repoRoot, "unit", "auth", "verify")
	binding := state.Records["item:auth:auth.logout"]
	if binding.Source != "carried" || binding.Reference == original.Records["item:auth:auth.logout"].Reference {
		t.Fatalf("unchanged item was not carried into the new context: %+v", binding)
	}
	record, err := judgments.Load(repoRoot, binding.Reference)
	if err != nil {
		t.Fatal(err)
	}
	context, err := judgments.SpecContext(repoRoot, "auth", "candidate")
	if err != nil || record.SpecContext != context {
		t.Fatalf("carried item retained the previous spec context: %s %v", record.SpecContext, err)
	}
	synthesisPromote(t, repoRoot, "auth")
	protocol, perr := judgments.VerifySessionFingerprint(repoRoot, judgments.ProtocolSessionItem)
	if perr != nil {
		t.Fatal(perr)
	}
	latest, accepted, err := judgments.LatestItem(repoRoot, protocol, "auth", "auth.logout", "stable")
	if err != nil || !accepted || latest != binding.Reference {
		t.Fatalf("promotion lost the carried current decision: %+v %v %v", latest, accepted, err)
	}
}

func TestGateRunLogicalRefItemRegionLayerMove(t *testing.T) {
	repoRoot := createValidateRepo(t)
	depPath := grWriteSpec(t, repoRoot, "auth") // dependency unit
	grWriteSpecWithRefs(t, repoRoot, "self", "auth", "none")
	main := "docs/specs/units/candidate/unit_self.md"

	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "self", "--target", "candidate")
	grSubmitOK(t, repoRoot, runID, "document", grValidateReport([]string{"1", gaterun.ClarityCheck}, map[string][]string{
		"1": {main + ": frontmatter", main + ": Description"},
		"3": {main + ": Acceptance Items"},
		"6": {main + ": Acceptance Items"},
	}))
	grSubmitOK(t, repoRoot, runID, "design", grValidateReport([]string{"2", "3", "4"}, map[string][]string{
		"2": {main + ": Description"},
		"4": {main + ": Description"},
	}))
	grSubmitOK(t, repoRoot, runID, "acceptance", grValidateReport([]string{"5"}, map[string][]string{
		"5": {main + ": Acceptance Items"},
	}))
	grSubmitOK(t, repoRoot, runID, "external", grDependenciesReport(map[string][]string{
		"7": {"unit:auth: acceptance_item:auth.core"},
		"8": {main + ": Description"},
	}))
	grSubmitClarity(t, repoRoot, runID, main)
	grSubmitOK(t, repoRoot, runID, "cross", grCrossReport(main, "Description"))
	grFinalizeOK(t, repoRoot, runID, "--result", "pass")

	// Promote the dependency unit (the candidate file disappears; the stable
	// file holds identical content) — the item region must re-locate against
	// the current layer and stay fresh.
	stableDir := filepath.Join(repoRoot, "docs/specs/units/stable")
	os.MkdirAll(stableDir, 0755)
	if err := os.Rename(depPath, filepath.Join(stableDir, "unit_auth.md")); err != nil {
		t.Fatal(err)
	}

	res, err := validationcache.CheckValidate(repoRoot, "self")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fresh {
		t.Fatalf("expected FRESH after the dependency layer move, got: %s", res.Reason)
	}
}

func TestCrossNewFindingCoexistsWithCarriedFinding(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteSpecItems(t, repoRoot, "auth", "none", "none", []string{"auth.alpha", "auth.beta"})
	main := "docs/specs/units/candidate/unit_auth.md"
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")
	grWriteFile(t, repoRoot, "src/beta.go", "package auth\n")

	// Baseline run: the cross synthesis creates a retained P2 finding
	// affecting alpha (non-blocking pass cache).
	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--relationships", strings.Join(verifyCrossItems, ","))
	grSubmitOK(t, repoRoot, runID, "auth.alpha", strings.Replace(grVerifyItemReport("auth.alpha", main, "src/auth.go"), "Acceptance Items", "acceptance_item:auth.alpha", 1))
	grSubmitOK(t, repoRoot, runID, "auth.beta", strings.Replace(grVerifyItemReport("auth.beta", main, "src/beta.go"), "Acceptance Items", "acceptance_item:auth.beta", 1))
	cross := "Cross-check: 4/5 PASS — combined context clarified\n\n" +
		"[P2] cross — combined claim is imprecise (actionable)\n" +
		"Finding affects: " + grRunFindingID(runID, "cross", 1) + " = auth.alpha\n\n" +
		"cross: " + main + ": Description\n" +
		"Effective status: auth.alpha = fail\nEffective status: auth.beta = pass\nEffective status: cross = pass\n"
	grSubmitOK(t, repoRoot, runID, "cross", cross)
	grFinalizeOK(t, repoRoot, runID)

	baseline := grReadJudgmentBaseline(t, repoRoot, gaterun.TargetKindUnit, "auth", gaterun.GateVerify)
	if len(baseline.Findings) != 1 || baseline.Findings[0].ID != grRunFindingID(runID, "cross", 1) {
		t.Fatalf("expected the baseline finding to carry the run-scoped id, got %+v", baseline.Findings)
	}

	// Delta run: only beta's evidence went stale — alpha's finding is carried
	// into the new cross synthesis, which also creates a new finding.
	spec, err := os.ReadFile(filepath.Join(repoRoot, main))
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(spec), "  - id: auth.beta\n    promise: auth.core\n    source: [Narrative]\n    description: Given a caller, When the behavior runs, Then it is accepted.", "  - id: auth.beta\n    promise: auth.core\n    source: [Narrative]\n    description: Given a caller, When the behavior runs, Then it is accepted. With a revision.", 1)
	if edited == string(spec) {
		t.Fatal("failed to edit the auth.beta requirement")
	}
	grWriteFile(t, repoRoot, main, edited)
	deltaID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta", "--relationships", "cross_reference_integrity")
	deltaRun := mustLoadRun(t, repoRoot, deltaID)
	if !grContainsString(coverageKeysOf(deltaRun), "item:auth:auth.beta") {
		t.Fatalf("expected the invalidated item in coverage, got %v", coverageKeysOf(deltaRun))
	}
	if grContainsString(coverageKeysOf(deltaRun), "review") {
		t.Fatalf("a verify delta plan has no review key, got %v", coverageKeysOf(deltaRun))
	}
	// auth.beta re-runs; alpha and its finding are carried.
	if !grContainsString(deltaRun.CarriedKeys, "auth.alpha") || !grContainsString(coverageKeysOf(deltaRun), "item:auth:auth.beta") {
		t.Fatalf("expected only auth.beta to re-execute and auth.alpha to carry: coverage %v, carried %v", coverageKeysOf(deltaRun), deltaRun.CarriedKeys)
	}
	grSubmitOK(t, repoRoot, deltaID, "auth.beta", grVerifyItemReport("auth.beta", main, "src/beta.go"))
	deltaCross := "Cross-check: 4/5 PASS — combined context clarified\n\n" +
		"[P2] cross — combined claim is imprecise (actionable)\n" +
		"Finding affects: " + grRunFindingID(deltaID, "cross", 1) + " = auth.beta\n\n" +
		"Finding disposition: " + grRunFindingID(runID, "cross", 1) + " = retained\n" +
		"cross: " + main + ": Description\n" +
		"Effective status: auth.alpha = fail\nEffective status: auth.beta = fail\nEffective status: cross = pass\n"
	grSubmitOK(t, repoRoot, deltaID, "cross", deltaCross)
	grFinalizeOK(t, repoRoot, deltaID)

	final := grReadJudgmentBaseline(t, repoRoot, gaterun.TargetKindUnit, "auth", gaterun.GateVerify)
	if len(final.Findings) != 2 {
		t.Fatalf("expected the carried and the new finding to coexist, got %+v", final.Findings)
	}
}

// TestDeltaFinalizeUsesCarriedEvidenceSnapshot verifies that the carried
// evidence is fixed at plan time: finalize merges the snapshot and still
// succeeds after the baseline cache file is gone.
func TestDeltaFinalizeUsesCarriedEvidenceSnapshot(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteSpecItems(t, repoRoot, "auth", "none", "none", []string{"auth.alpha", "auth.beta"})
	main := "docs/specs/units/candidate/unit_auth.md"
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")
	grWriteFile(t, repoRoot, "src/beta.go", "package auth\n")

	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, repoRoot, runID, "auth.alpha", strings.Replace(grVerifyItemReport("auth.alpha", main, "src/auth.go"), "Acceptance Items", "acceptance_item:auth.alpha", 1))
	grSubmitOK(t, repoRoot, runID, "auth.beta", strings.Replace(grVerifyItemReport("auth.beta", main, "src/beta.go"), "Acceptance Items", "acceptance_item:auth.beta", 1))
	grSubmitClarity(t, repoRoot, runID, main)
	grSubmitOK(t, repoRoot, runID, "cross", grCrossReport(main, "Description"))
	grFinalizeOK(t, repoRoot, runID)

	// Only beta's evidence goes stale; alpha is carried with its snapshot.
	spec, err := os.ReadFile(filepath.Join(repoRoot, main))
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(spec), "  - id: auth.beta\n    promise: auth.core\n    source: [Narrative]\n    description: Given a caller, When the behavior runs, Then it is accepted.", "  - id: auth.beta\n    promise: auth.core\n    source: [Narrative]\n    description: Given a caller, When the behavior runs, Then it is accepted. With a revision.", 1)
	if edited == string(spec) {
		t.Fatal("failed to edit the auth.beta requirement")
	}
	grWriteFile(t, repoRoot, main, edited)
	deltaID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta")
	deltaRun := mustLoadRun(t, repoRoot, deltaID)
	if !grContainsString(coverageKeysOf(deltaRun), "item:auth:auth.beta") {
		t.Fatalf("expected the invalidated item in coverage, got %v", coverageKeysOf(deltaRun))
	}
	if grContainsString(coverageKeysOf(deltaRun), "review") {
		t.Fatalf("a verify delta plan has no review key, got %v", coverageKeysOf(deltaRun))
	}
	// Only auth.beta re-runs; alpha is carried with its snapshot.
	if !grContainsString(deltaRun.CarriedKeys, "auth.alpha") || !grContainsString(coverageKeysOf(deltaRun), "item:auth:auth.beta") {
		t.Fatalf("expected only auth.beta to re-execute and auth.alpha to carry: coverage %v, carried %v", coverageKeysOf(deltaRun), deltaRun.CarriedKeys)
	}
	if len(deltaRun.CarriedLenses) == 0 {
		t.Fatal("expected the plan to snapshot the carried check markers")
	}

	// Remove the baseline cache before submitting the delta reports: the
	// finalize must use the plan-time snapshot, not re-read the baseline.
	cachePath := filepath.Join(repoRoot, "docs/specs/meta/validation/unit/auth/verify_result.md")
	if err := os.Remove(cachePath); err != nil {
		t.Fatal(err)
	}

	grSubmitOK(t, repoRoot, deltaID, "auth.beta", grVerifyItemReport("auth.beta", main, "src/beta.go"))
	deltaCross := "Cross-check: 5/5 PASS — combined context clarified\n\ncross: " + main + ": Description\n" +
		"Effective status: auth.alpha = pass\nEffective status: auth.beta = pass\nEffective status: cross = pass\n"
	grSubmitOK(t, repoRoot, deltaID, "cross", deltaCross)
	grFinalizeOK(t, repoRoot, deltaID)

	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/auth/verify_result.md")
	if !strings.Contains(cache, "result: pass") || !strings.Contains(cache, "basis: delta") {
		t.Fatalf("expected the delta cache written from the snapshot, got:\n%s", cache)
	}
}

// TestValidateSessionExcludesAffectsFiles pins the issue-#69 boundary: affects
// declarations are verify inputs, so a validate session's read surface carries
// no implementation file. Neither affects.files nor affects.evidence_files may
// enter any validate session read refs.
func TestValidateSessionExcludesAffectsFiles(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	specPath := "docs/specs/units/candidate/unit_auth.md"
	spec := "---\nid: auth\nrule_refs: none\n---\n\n# auth\n\n" +
		"## Design Narrative\n### Narrative\n\nProse.\n\n" +
		"## Promises\n\npromises:\n  - id: auth.core\n    summary: Core contract.\n    source: [Narrative]\n    contract: {invariants: [core]}\n\n" +
		"## Acceptance Items\n\nacceptance_item_set:\n" +
		"  - id: auth.core\n    promise: auth.core\n    source: [Narrative]\n    description: Given a caller, When invoked, Then it succeeds.\n    verification_type: testable\n    verification_surface: api\n    implementation_surface: src\n    verification_method: test\n    pass_condition: Passes.\n    runnable: yes\n    affects:\n      files:\n        - docs/notes/auth_contract.md\n      evidence_files:\n        - docs/notes/auth_evidence.md\n"
	grWriteFile(t, repoRoot, specPath, spec)
	grWriteFile(t, repoRoot, "docs/notes/auth_contract.md", "# Auth contract\n")
	grWriteFile(t, repoRoot, "docs/notes/auth_evidence.md", "# Auth evidence\n")
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")

	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	for _, key := range []string{"document", "design", "acceptance"} {
		session := grRunSpec(t, repoRoot, runID, key)
		for _, ref := range session.ReadRefs {
			switch {
			case ref == "docs/notes/auth_contract.md" || ref == "docs/notes/auth_evidence.md":
				t.Fatalf("%s validate session must not read the affects path %q: %v", key, ref, session.ReadRefs)
			case strings.HasSuffix(ref, ".go"):
				t.Fatalf("%s validate session must not carry a code file %q: %v", key, ref, session.ReadRefs)
			}
		}
	}

	report := "1. Structural integrity: PASS — ok\n10. Clarity: PASS — ok\n\n" +
		"check-1: " + specPath + ": Description\n" +
		"check-10: " + specPath + ": Description\n"
	grSubmitOK(t, repoRoot, runID, "document", report)
}

// TestFinalizeDiscardsRunWhenInputSurfaceUnresolvable verifies the divergence
// class where the input surface no longer resolves at all (e.g. the main spec
// was removed after plan): finalize must reject the write and discard the run.
func TestFinalizeDiscardsRunWhenInputSurfaceUnresolvable(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")

	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, repoRoot, runID, "auth.core", grVerifyItemReport("auth.core", main, "src/auth.go"))
	grSubmitClarity(t, repoRoot, runID, main)
	grSubmitOK(t, repoRoot, runID, "cross", grCrossReport(main, "Description"))

	// Remove the main spec: the derived surface no longer resolves.
	if err := os.Remove(filepath.Join(repoRoot, main)); err != nil {
		t.Fatal(err)
	}
	if _, err := grFinalize(t, repoRoot, runID); err == nil || !strings.Contains(err.Error(), "no longer resolvable") {
		t.Fatalf("expected the unresolvable input surface to reject finalize, got %v", err)
	}
	if _, err := gaterun.Load(repoRoot, runID); err == nil {
		t.Fatal("expected the run state to be discarded with the divergence")
	}
}

// TestGateSubmitNormalizesDeclarationPaths verifies that `./`-prefixed and
// mixed-spelling declarations are recorded in canonical repo-relative form, so
// gate-finalize coverage and the cache entries stay consistent (see
// framework/validation_cache.md §Format path equivalence).
func TestGateSubmitNormalizesDeclarationPaths(t *testing.T) {
	repoRoot := createValidateRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"

	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	desc := "./" + main + ": Description"
	accept := "./" + main + ": Acceptance Items"
	front := "./" + main + ": frontmatter"
	grSubmitOK(t, repoRoot, runID, "document", grValidateReport([]string{"1", gaterun.ClarityCheck}, map[string][]string{
		"1": {front, desc, main + ": Description"},
		"3": {accept},
		"6": {accept},
	}))
	grSubmitOK(t, repoRoot, runID, "design", grValidateReport([]string{"2", "3", "4"}, map[string][]string{
		"2": {desc},
		"4": {desc},
	}))
	grSubmitOK(t, repoRoot, runID, "acceptance", grValidateReport([]string{"5"}, map[string][]string{
		"5": {accept},
	}))
	grSubmitOK(t, repoRoot, runID, "external", grDependenciesReport(map[string][]string{
		"7": {desc},
		"8": {desc},
	}))
	grSubmitClarity(t, repoRoot, runID, "./"+main)
	grSubmitOK(t, repoRoot, runID, "cross", grCrossReport("./"+main, "Description"))
	grFinalizeOK(t, repoRoot, runID)

	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/auth/validate_result.md")
	if got := strings.Count(cache, "- path: "+main+"\n"); got != 1 {
		t.Fatalf("expected exactly one canonical entry for the main spec, got %d:\n%s", got, cache)
	}
	if strings.Contains(cache, "- path: ./") {
		t.Fatalf("cache entries must not record a `./` spelling:\n%s", cache)
	}
}

// TestGateCrossNewFindingRequiresNonCrossAffectedKey verifies the documented
// cross-report requirement that a new cross finding names at least one
// affected non-cross logical key, so the effective-status closure stays
// derivable (see framework/verification_scope.md §Coverage Model).
// ------------------------------------------------------------
// Review-driven regression tests
// ------------------------------------------------------------

// grEntryHash extracts the recorded whole-file hash for one cache files entry.
func grEntryHash(t *testing.T, cache, path string) string {
	t.Helper()
	lines := strings.Split(cache, "\n")
	for i, line := range lines {
		if strings.TrimSpace(line) != "- path: "+path {
			continue
		}
		for j := i + 1; j < len(lines) && j <= i+6; j++ {
			trimmed := strings.TrimSpace(lines[j])
			if strings.HasPrefix(trimmed, "- path: ") {
				break
			}
			if after, ok := strings.CutPrefix(trimmed, "hash: "); ok {
				return strings.TrimSpace(after)
			}
		}
	}
	t.Fatalf("cache has no hash for entry %s", path)
	return ""
}

// grGateJudgments extracts the GATE_JUDGMENTS JSON block from a cache file.
func grGateJudgments(t *testing.T, cache string) string {
	t.Helper()
	const begin = "<!-- GATE_JUDGMENTS_BEGIN\n"
	const end = "\nGATE_JUDGMENTS_END -->"
	start := strings.Index(cache, begin)
	if start < 0 {
		t.Fatalf("cache has no GATE_JUDGMENTS block:\n%s", cache)
	}
	start += len(begin)
	finish := strings.Index(cache[start:], end)
	if finish < 0 {
		t.Fatalf("cache has an unterminated GATE_JUDGMENTS block:\n%s", cache)
	}
	return cache[start : start+finish]
}

func grNoticeContains(notices []string, want string) bool {
	for _, notice := range notices {
		if strings.Contains(notice, want) {
			return true
		}
	}
	return false
}

// TestGateSubmitAcceptsLeadingWhitespaceBeforeVerdicts guards the verdict line
// index against multiline whitespace matching: a strictly valid session report
// that begins with blank lines (or has a blank line before the verdict) must
// be accepted, not misread as a missing reason.
func TestGateSubmitAcceptsLeadingWhitespaceBeforeVerdicts(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")

	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, repoRoot, runID, "auth.core", "\n\n"+grVerifyItemReport("auth.core", main, "src/auth.go"))
	grSubmitOK(t, repoRoot, runID, "cross", "\n"+grCrossReport(main, "Description"))
	grFinalizeOK(t, repoRoot, runID)
}

// TestParseGateFindingsGrammar verifies the whole-line `gate_findings`
// grammar: only `none` or one or more bracketed P0/P1 entries may satisfy the
// conclusion mapping. Mixed content such as `none [P1] x` or entries carrying
// P2/P3 are rejected.
func TestParseGateFindingsGrammar(t *testing.T) {
	cases := []struct {
		content  string
		blocking bool
		wantErr  bool
	}{
		{"none", false, false},
		{"[P1] src/auth.go:1 — boundary defect", true, false},
		{"[P0] a — first; [P1] b — second", true, false},
		{"none [P1] x", false, true},
		{"[P1] x; [P3] y", false, true},
		{"[P1] x;", false, true},
		{"[P1]", false, true},
		{"", false, true},
	}
	for _, tc := range cases {
		got, blocking, err := parseGateFindings(tc.content)
		if tc.wantErr {
			if err == nil {
				t.Fatalf("parseGateFindings(%q): expected an error", tc.content)
			}
			continue
		}
		if err != nil {
			t.Fatalf("parseGateFindings(%q): %v", tc.content, err)
		}
		if blocking != tc.blocking {
			t.Fatalf("parseGateFindings(%q): blocking=%t want %t", tc.content, blocking, tc.blocking)
		}
		if strings.TrimSpace(got) == "" {
			t.Fatalf("parseGateFindings(%q): empty normalized content", tc.content)
		}
	}
	if _, err := extractGateFindings("  gate_findings: none [P1] x\n"); err == nil {
		t.Fatal("expected a mixed gate_findings line to be rejected")
	}
}

// TestGateDeltaFinalizesWithCarriedItemRegion guards the item-region pin: an
// acceptance-item record's own object is its item region, so a change to a
// code file the judgment read does not invalidate the record — the item key
// stays a review candidate and must not block a delta finalize when the
// reviewer re-runs it.
func TestGateDeltaFinalizesWithCarriedItemRegion(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteSpecItems(t, repoRoot, "auth", "none", "none", []string{"auth.one", "auth.two"})
	main := "docs/specs/units/candidate/unit_auth.md"
	specPath := filepath.Join(repoRoot, filepath.FromSlash(main))

	var big strings.Builder
	for i := 1; i <= 600; i++ {
		fmt.Fprintf(&big, "func padding%03d() int { // marker %03d value %d }\n", i, i, i*7919%104729)
	}
	grWriteFile(t, repoRoot, "src/big.go", big.String())
	grWriteFile(t, repoRoot, "src/two.go", "package two\n\nvar Two = 2\n")

	// Both items declare src/two.go as their implementation surface; src/big.go
	// enters the run only through the input manifest. The test isolates the
	// item-region pin: a change to a supplied evidence file does not invalidate
	// the item's own record. An all-<pending> spec has no verifiable object and
	// is rejected at planning, so at least one real surface must remain.
	specContent, rerr := os.ReadFile(specPath)
	if rerr != nil {
		t.Fatal(rerr)
	}
	if werr := os.WriteFile(specPath, []byte(strings.ReplaceAll(string(specContent), "implementation_surface: src", "implementation_surface: src/two.go")), 0644); werr != nil {
		t.Fatal(werr)
	}

	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--inputs-file", grInputsManifest(t, "src/big.go", "src/two.go"))
	oneReport := fmt.Sprintf("- auth.one: ALIGNED — src/big.go:300\n  evidence: src/big.go:300 implements the declared behavior\n  deterministic: true\n  Part A: No concerns\n  Part B: skipped — no test files in this fixture\n\nauth.one: %s: acceptance_item:auth.one\nauth.one: src/big.go: 300-310\n", main)
	grSubmitOK(t, repoRoot, runID, "auth.one", oneReport)
	grSubmitOK(t, repoRoot, runID, "auth.two", grVerifyItemReport("auth.two", main, "src/two.go"))
	grSubmitClarity(t, repoRoot, runID, main)
	grSubmitOK(t, repoRoot, runID, "cross", grCrossReport(main, "Description"))
	grFinalizeOK(t, repoRoot, runID)

	// Change content outside the declared 300-310 range, and stale a
	// different check by editing item auth.two's spec region.
	bigPath := filepath.Join(repoRoot, "src/big.go")
	data, err := os.ReadFile(bigPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(data), "\n")
	lines[0] = "func padding001() int { // changed outside the declared range"
	if err := os.WriteFile(bigPath, []byte(strings.Join(lines, "\n")), 0644); err != nil {
		t.Fatal(err)
	}

	spec, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(spec), "  - id: auth.two\n    promise: auth.core\n    source: [Narrative]\n    description: Given a caller, When the behavior runs, Then it is accepted.", "  - id: auth.two\n    promise: auth.core\n    source: [Narrative]\n    description: Given a caller, When the behavior runs, Then it is accepted. With a revision.", 1)
	if edited == string(spec) {
		t.Fatal("failed to edit the auth.two spec region")
	}
	if err := os.WriteFile(specPath, []byte(edited), 0644); err != nil {
		t.Fatal(err)
	}

	deltaID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta", "--inputs-file", grInputsManifest(t, "src/big.go", "src/two.go"))
	run := mustLoadRun(t, repoRoot, deltaID)
	if !grContainsString(coverageKeysOf(run), "item:auth:auth.two") {
		t.Fatalf("expected the region-invalidated item in coverage, got %v", coverageKeysOf(run))
	}
	if grContainsString(coverageKeysOf(run), "review") {
		t.Fatalf("a verify delta plan has no review key, got %v", coverageKeysOf(run))
	}
	if grContainsString(coverageKeysOf(run), "item:auth:auth.one") {
		t.Fatalf("auth.one's own object is unchanged — it must carry, got %v", coverageKeysOf(run))
	}
	if !grContainsString(run.CarriedKeys, "item:auth:auth.one") {
		t.Fatalf("expected auth.one among the carried conclusions, got %v", run.CarriedKeys)
	}
	// auth.one carries: the changed supplied evidence file is not its object.
	grSubmitOK(t, repoRoot, deltaID, "auth.two", grVerifyItemReport("auth.two", main, "src/two.go"))
	grSubmitClarity(t, repoRoot, deltaID, main)
	grAutoSubmitRemaining(t, repoRoot, deltaID)
	grSubmitOK(t, repoRoot, deltaID, "cross", grCrossReport(main, "Description"))
	grFinalizeOK(t, repoRoot, deltaID)

	cacheAfter := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/auth/verify_result.md")
	if !strings.Contains(cacheAfter, "basis: delta") {
		t.Fatalf("expected a delta cache, got:\n%s", cacheAfter)
	}
	state := grReadJudgmentBaseline(t, repoRoot, "unit", "auth", "verify")
	if state.Records["item:auth:auth.one"].Source != "carried" {
		t.Fatalf("expected auth.one carried, got %+v", state.Records["item:auth:auth.one"])
	}
	if check, err := validationcache.CheckVerify(repoRoot, "auth"); err != nil || !check.Fresh {
		t.Fatalf("expected a fresh delta cache: %+v %v", check, err)
	}
}

// TestGateDeltaNewEvidenceStaysFresh pins the conclusion-bound verify delta
// scope: a newly supplied evidence file creates no coverage key and is not a
// dependency of any conclusion, so it re-runs nothing and takes nothing off
// the carry set. The former "new evidence covers the full verify scope" rule
// is gone.
func TestGateDeltaNewEvidenceStaysFresh(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteSpecItems(t, repoRoot, "auth", "none", "none", []string{"auth.core"})
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n\nfunc Core() {}\n")
	main := "docs/specs/units/candidate/unit_auth.md"

	validateID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitValidateSessions(t, repoRoot, validateID, main)
	grFinalizeOK(t, repoRoot, validateID)

	verifyID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, repoRoot, verifyID, "auth.core", grVerifyItemReport("auth.core", main, "src/auth.go"))
	grAutoSubmitRemaining(t, repoRoot, verifyID)
	grFinalizeOK(t, repoRoot, verifyID)

	// A supplied evidence file the baseline never recorded joins the run as
	// readable background material. No conclusion depends on it, so the cache
	// stays fresh and nothing is re-run.
	grWriteFile(t, repoRoot, "context/notes.md", "extra context\n")
	if check, err := checkUnitVerifyMerged(freshDerivation(t, repoRoot), repoRoot, "auth", "candidate"); err != nil || !check.Fresh {
		t.Fatalf("new evidence that no conclusion depends on must not stale the cache: %+v %v", check, err)
	}
}

// TestGatePlanRejectsEscapingLogicalInput verifies that a logical input-
// manifest entry whose resolution escapes the repository root is rejected
// before run state is written (the same containment rule physical inputs obey).
func TestGatePlanRejectsEscapingLogicalInput(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")

	external := filepath.Join(filepath.Dir(repoRoot), "tmp")
	if err := os.MkdirAll(external, 0755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(external) })
	if err := os.WriteFile(filepath.Join(external, "evil.md"), []byte("external\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// docs/specs/units/candidate/unit_ is five levels below the repo root;
	// six parent segments land in the repo root's parent, where the crafted
	// `tmp/evil.md` exists so only the containment check can reject it.
	escape := "unit:"
	for i := 0; i < 6; i++ {
		escape += "/.."
	}
	escape += "/tmp/evil"
	if _, err := grPlanRaw(repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--inputs-file", grInputsManifest(t, escape)); err == nil || !strings.Contains(err.Error(), "outside the repository root") {
		t.Fatalf("expected the escaping logical input to be rejected, got %v", err)
	}
}

// TestGatePlanRejectsUnresolvedLogicalInput verifies that a logical input-
// manifest entry that resolves to no file — an evidence reference spelled with
// its .md suffix — is rejected at plan time with the expected spelling, before
// run state is written, instead of surviving until finalize's evidence
// assembly discards a fully executed run.
func TestGatePlanRejectsUnresolvedLogicalInput(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")

	_, err := grPlanRaw(repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--inputs-file", grInputsManifest(t, "unit:auth:evidence.md"))
	if err == nil || !strings.Contains(err.Error(), "resolves to no file") || !strings.Contains(err.Error(), "unit:auth:evidence.md") {
		t.Fatalf("expected the unresolved logical input to be rejected at plan time, got %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(repoRoot, "meta/gate_runs"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("rejected plan must not persist run state, found %d entries", len(entries))
	}
}

// TestGateRuleValidateSessionSeverityDrivesResult pins D9 for rule validate:
// the single checks session sets each finding's severity directly (no
// severity-confirmation chain), and the derived result and counts come from
// that canonical severity.
func TestGateRuleValidateSessionSeverityDrivesResult(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	rulePath := "docs/specs/rules/candidate/b_rule_http.md"
	grWriteFile(t, repoRoot, rulePath, "---\nrule_id: b_rule_http\nrule_scope: bound\n---\n\n# Rule\n\n## Clauses\nclauses:\n  - id: behavior\n    applies_when: All operations\n    constraint: Must use TLS.\n")

	runID := grPlan(t, repoRoot, "--gate", "validate", "--rule", "b_rule_http", "--target", "candidate")
	var b strings.Builder
	for c := 1; c <= 6; c++ {
		if c == 6 {
			fmt.Fprintf(&b, "6. %s: FAIL — rule body contradicts the declared constraint\n", grCheckNames["6"])
			continue
		}
		fmt.Fprintf(&b, "%d. %s: PASS — checked\n", c, grCheckNames[fmt.Sprint(c)])
	}
	for c := 1; c <= 6; c++ {
		fmt.Fprintf(&b, "check-%d: %s: Constraint\n", c, rulePath)
	}
	fmt.Fprintf(&b, "[P0] %s:10 — rule body contradicts the declared constraint (needs_decision)\n", rulePath)
	fmt.Fprintf(&b, "Finding affects: %s = 6\n", grRunFindingID(runID, gaterun.SessionID(grSessionKeys(mustLoadRun(t, repoRoot, runID), "checks")), 1))
	grSubmitOK(t, repoRoot, runID, "checks", b.String())
	grFinalizeOK(t, repoRoot, runID)

	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/rule/b_rule_http/validate_result.md")
	if !strings.Contains(cache, "result: fail") || !strings.Contains(cache, "p0_count: 1") {
		t.Fatalf("expected the session-assigned P0 severity to drive the derived result, got:\n%s", cache)
	}
	judgments := grGateJudgments(t, cache)
	if !strings.Contains(judgments, `"severity":"P0"`) {
		t.Fatalf("expected the canonical session severity in the judgment baseline, got:\n%s", judgments)
	}
}

// TestGateRunRuleValidateCandidateFailWritesFailureRecord: a rule candidate
// full FAIL writes a failure record with all six check statuses, and its
// needs_decision finding does not block the full confirmation recovery run.
func TestGateRunRuleValidateCandidateFailWritesFailureRecord(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	rulePath := "docs/specs/rules/candidate/b_rule_http.md"
	grWriteFile(t, repoRoot, rulePath, "---\nrule_id: b_rule_http\nrule_scope: bound\n---\n\n# Rule\n\n## Clauses\nclauses:\n  - id: behavior\n    applies_when: All operations\n    constraint: Must use TLS.\n")

	runID := grPlan(t, repoRoot, "--gate", "validate", "--rule", "b_rule_http", "--target", "candidate")
	var b strings.Builder
	for c := 1; c <= 6; c++ {
		if c == 6 {
			fmt.Fprintf(&b, "6. %s: FAIL — rule body contradicts the declared constraint\n", grCheckNames["6"])
			continue
		}
		fmt.Fprintf(&b, "%d. %s: PASS — checked\n", c, grCheckNames[fmt.Sprint(c)])
	}
	for c := 1; c <= 6; c++ {
		fmt.Fprintf(&b, "check-%d: %s: Constraint\n", c, rulePath)
	}
	findingID := grRunFindingID(runID, gaterun.SessionID(grSessionKeys(mustLoadRun(t, repoRoot, runID), "checks")), 1)
	fmt.Fprintf(&b, "[P0] %s:5 — rule body contradicts the declared constraint (needs_decision)\n", rulePath)
	fmt.Fprintf(&b, "Finding affects: %s = 6\n", findingID)
	grSubmitOK(t, repoRoot, runID, "checks", b.String())
	out := grFinalizeOK(t, repoRoot, runID, "--result", "fail", "--p0-count", "0", "--p1-count", "1")
	if !strings.Contains(out, "Self-check: BLOCKED") {
		t.Fatalf("expected a published failure record, got:\n%s", out)
	}

	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/rule/b_rule_http/validate_result.md")
	for _, want := range []string{"result: fail", "blocking: true", "basis: full", "status: fail"} {
		if !strings.Contains(cache, want) {
			t.Fatalf("expected %q in the failure record, got:\n%s", want, cache)
		}
	}
	if _, err := grPlanRaw(repoRoot, "--gate", "validate", "--rule", "b_rule_http", "--target", "candidate", "--mode", "repair"); err == nil || !strings.Contains(err.Error(), "must be full or delta") {
		t.Fatalf("expected the repair value to be rejected, got %v", err)
	}
	if _, err := grPlanRaw(repoRoot, "--gate", "validate", "--rule", "b_rule_http", "--target", "candidate", "--mode", "full"); err != nil {
		t.Fatalf("expected the rule full recovery plan to proceed without answer state, got %v", err)
	}
	if _, err := grPlanRaw(repoRoot, "--gate", "validate", "--rule", "b_rule_http", "--target", "candidate", "--mode", "full", "--decision-answered", findingID); err == nil || !strings.Contains(err.Error(), "decision-answered") {
		t.Fatalf("expected the removed --decision-answered flag to be rejected, got %v", err)
	}
}

// TestFreshNeedsDecisionUsesNormalRecoveryAdvice pins that fresh derives its
// advice from the failure record without a tooling wait-on-user-answer state:
// a blocking needs_decision finding still routes to the ordinary recovery run.
func TestFreshNeedsDecisionUsesNormalRecoveryAdvice(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	rulePath := "docs/specs/rules/candidate/b_rule_http.md"
	grWriteFile(t, repoRoot, rulePath, "---\nrule_id: b_rule_http\nrule_scope: bound\n---\n\n# Rule\n\n## Clauses\nclauses:\n  - id: behavior\n    applies_when: All operations\n    constraint: Must use TLS.\n")

	runID := grPlan(t, repoRoot, "--gate", "validate", "--rule", "b_rule_http", "--target", "candidate")
	var b strings.Builder
	for c := 1; c <= 6; c++ {
		if c == 6 {
			fmt.Fprintf(&b, "6. %s: FAIL — rule body contradicts the declared constraint\n", grCheckNames["6"])
			continue
		}
		fmt.Fprintf(&b, "%d. %s: PASS — checked\n", c, grCheckNames[fmt.Sprint(c)])
	}
	for c := 1; c <= 6; c++ {
		fmt.Fprintf(&b, "check-%d: %s: Constraint\n", c, rulePath)
	}
	fmt.Fprintf(&b, "[P1] %s:5 — rule body contradicts the declared constraint (needs_decision)\n", rulePath)
	fmt.Fprintf(&b, "Finding affects: %s = 6\n", grRunFindingID(runID, gaterun.SessionID(grSessionKeys(mustLoadRun(t, repoRoot, runID), "checks")), 1))
	grSubmitOK(t, repoRoot, runID, "checks", b.String())
	grFinalizeOK(t, repoRoot, runID, "--result", "fail", "--p0-count", "0", "--p1-count", "1")

	freshOut, err := freshRun(t, repoRoot, "--rule", "b_rule_http")
	if err != nil {
		t.Fatalf("fresh failed: %v", err)
	}
	if strings.Contains(freshOut, "awaiting user decision") {
		t.Fatalf("a needs_decision failure record must not report a tooling wait state, got:\n%s", freshOut)
	}
	if !strings.Contains(freshOut, "resolve P0/P1") || !strings.Contains(freshOut, "validate@b_rule_http") {
		t.Fatalf("expected the normal full-run recovery advice, got:\n%s", freshOut)
	}
}

// TestGatePlanRecoveryRejudgesBlockingDecisions pins issue #126 for a unit
// validate failure record: after the candidate is updated outside a plan, no
// user-answer state is consulted. fresh gives the ordinary repair advice, the
// delta plan derives the repair and injects the blocking findings for check
// session disposition, and disposing them fixed finalizes a fresh pass cache.
func TestGatePlanRecoveryRejudgesBlockingDecisions(t *testing.T) {
	repoRoot := createValidateRepo(t)
	specPath := grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"

	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, repoRoot, runID, "document", grValidateReport([]string{"1", gaterun.ClarityCheck}, map[string][]string{
		"1":                  {main + ": Description"},
		gaterun.ClarityCheck: {main + ": all"},
	}))
	decisionOne := grRunFindingID(runID, "design", 1)
	decisionTwo := grRunFindingID(runID, "design", 2)
	advisoryDecision := grRunFindingID(runID, "design", 3)
	designReport := "2. Design soundness: FAIL — two blocking decisions and one advisory decision\n" +
		"3. Scope integrity: PASS — checked\n" +
		"4. Evidence-driven vs design-driven consistency: PASS — ok\n\n" +
		"[P1] design — first decision (needs_decision)\n" +
		"Finding affects: " + decisionOne + " = 2\n" +
		"[P1] design — second decision (needs_decision)\n" +
		"Finding affects: " + decisionTwo + " = 2\n" +
		"[P2] design — advisory decision (needs_decision)\n" +
		"Finding affects: " + advisoryDecision + " = 2\n\n" +
		"check-2: " + main + ": Description\n" +
		"check-4: " + main + ": Description\n"
	grSubmitOK(t, repoRoot, runID, "design", designReport)
	grSubmitOK(t, repoRoot, runID, "acceptance", grValidateReport([]string{"5"}, map[string][]string{
		"5": {main + ": Acceptance Items"},
	}))
	grSubmitOK(t, repoRoot, runID, "external", grDependenciesReport(map[string][]string{
		"7": {main + ": Description"},
		"8": {main + ": Description"},
	}))
	grSubmitClarity(t, repoRoot, runID, main)
	grSubmitOK(t, repoRoot, runID, "cross", grCrossReport(main, "Description"))
	grFinalizeOK(t, repoRoot, runID, "--result", "fail", "--p1-count", "2")

	baselineFindings := grReadJudgmentBaseline(t, repoRoot, "unit", "auth", "validate").Findings
	blockingIDs := map[string]bool{decisionOne: true, decisionTwo: true}
	advisorySeen := false
	for _, finding := range baselineFindings {
		if finding.ID == advisoryDecision {
			advisorySeen = true
			if finding.Resolution != "needs_decision" {
				t.Fatalf("the advisory finding lost its needs_decision label: %+v", finding)
			}
		}
		if blockingIDs[finding.ID] && finding.Resolution != "needs_decision" {
			t.Fatalf("the blocking finding %s lost its needs_decision label: %+v", finding.ID, finding)
		}
	}
	if !advisorySeen {
		t.Fatalf("expected the P2 needs_decision advisory in the failure record, got %+v", baselineFindings)
	}

	// The user's answer updates the candidate before any recovery plan is
	// created; no answer state is recorded anywhere.
	data, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(data), "Prose.", "Prose. Chosen decision applied.", 1)
	if edited == string(data) {
		t.Fatal("candidate edit did not apply — fixture assumption broken")
	}
	if err := os.WriteFile(specPath, []byte(edited), 0644); err != nil {
		t.Fatal(err)
	}

	freshOut, err := freshRun(t, repoRoot, "--unit", "auth")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(freshOut, "awaiting user decision") {
		t.Fatalf("fresh must not keep waiting on the old decision after the candidate update, got:\n%s", freshOut)
	}
	if !strings.Contains(freshOut, "revalidate@auth (repair recovery from the failure record)") {
		t.Fatalf("expected the normal repair advice, got:\n%s", freshOut)
	}

	planRunID, err := grPlanRaw(repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--relationships", "none", "--mode", "delta")
	if err != nil {
		t.Fatalf("expected the delta repair plan to proceed without answer flags, got %v", err)
	}
	run := mustLoadRun(t, repoRoot, planRunID)
	injected := map[string]bool{}
	for _, finding := range run.BaselineFindings {
		injected[finding.ID] = true
	}
	for _, id := range []string{decisionOne, decisionTwo} {
		if !injected[id] {
			t.Fatalf("expected the blocking decision %s injected for check disposition, got %+v", id, run.BaselineFindings)
		}
	}
	if injected[advisoryDecision] {
		t.Fatalf("a P2 needs_decision advisory must not be injected as a baseline finding, got %+v", run.BaselineFindings)
	}

	// The repair re-runs the failed design group and disposes the injected
	// findings fixed; finalize writes a fresh pass cache.
	desc := main + ": Description"
	accept := main + ": Acceptance Items"
	front := main + ": frontmatter"
	reports := map[string]string{
		"document": grValidateReport([]string{"1", gaterun.ClarityCheck}, map[string][]string{
			"1":                  {front, desc},
			gaterun.ClarityCheck: {main + ": all"},
		}),
		"design": grValidateReport([]string{"2", "3", "4"}, map[string][]string{
			"2": {desc},
			"3": {accept},
			"4": {desc},
		}) + grBaselineLines(t, repoRoot, planRunID, "design"),
		"acceptance": grValidateReport([]string{"5"}, map[string][]string{
			"5": {accept},
		}),
		"external": grDependenciesReport(map[string][]string{
			"6": {accept},
			"7": {desc},
			"8": {desc},
		}),
	}
	for _, ck := range run.Coverage {
		report, ok := reports[ck.Key]
		if !ok {
			t.Fatalf("unexpected coverage key %q", ck.Key)
		}
		grSubmitOK(t, repoRoot, planRunID, ck.Key, report)
	}
	states, err := gaterun.LoadSessionStates(repoRoot, run)
	if err != nil {
		t.Fatal(err)
	}
	_, uncovered, err := gaterun.CoverageProgress(run, states)
	if err != nil {
		t.Fatal(err)
	}
	if gateNextAction(run, states, uncovered) == "synthesize" {
		grSubmitOK(t, repoRoot, planRunID, "cross", grCrossReport(main, "Description"))
	}
	grFinalizeOK(t, repoRoot, planRunID, "--result", "pass")
	res, err := validationcache.CheckValidate(repoRoot, "auth")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fresh {
		t.Fatalf("expected the re-judged repair to finalize a fresh validate cache, got: %s", res.Reason)
	}
}

// TestGatePlanFullRunRejudgesBlockingDecisionFailureRecord pins the full-run
// half of issue #126: a full validate over a candidate failure record with a
// blocking needs_decision finding proceeds without answer state, re-judges the
// current candidate from scratch, and replaces the failure record on PASS.
func TestGatePlanFullRunRejudgesBlockingDecisionFailureRecord(t *testing.T) {
	repoRoot := createValidateRepo(t)
	specPath := grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"

	runID := grPlan(t, repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, repoRoot, runID, "document", grValidateReport([]string{"1", gaterun.ClarityCheck}, map[string][]string{
		"1":                  {main + ": Description"},
		gaterun.ClarityCheck: {main + ": all"},
	}))
	decisionID := grRunFindingID(runID, "design", 1)
	designReport := "2. Design soundness: FAIL — needs the user's choice\n" +
		"3. Scope integrity: PASS — checked\n" +
		"4. Evidence-driven vs design-driven consistency: PASS — ok\n\n" +
		"[P1] design — choose the authoritative behavior (needs_decision)\n" +
		"Finding affects: " + decisionID + " = 2\n\n" +
		"check-2: " + main + ": Description\n" +
		"check-4: " + main + ": Description\n"
	grSubmitOK(t, repoRoot, runID, "design", designReport)
	grSubmitOK(t, repoRoot, runID, "acceptance", grValidateReport([]string{"5"}, map[string][]string{
		"5": {main + ": Acceptance Items"},
	}))
	grSubmitOK(t, repoRoot, runID, "external", grDependenciesReport(map[string][]string{
		"7": {main + ": Description"},
		"8": {main + ": Description"},
	}))
	grSubmitClarity(t, repoRoot, runID, main)
	grSubmitOK(t, repoRoot, runID, "cross", grCrossReport(main, "Description"))
	grFinalizeOK(t, repoRoot, runID, "--result", "fail", "--p1-count", "1")

	data, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(data), "Prose.", "Prose. Chosen decision applied.", 1)
	if edited == string(data) {
		t.Fatal("candidate edit did not apply — fixture assumption broken")
	}
	if err := os.WriteFile(specPath, []byte(edited), 0644); err != nil {
		t.Fatal(err)
	}

	fullID, err := grPlanRaw(repoRoot, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--relationships", "none", "--mode", "full")
	if err != nil {
		t.Fatalf("expected the full validate plan to proceed over the needs_decision failure record, got %v", err)
	}
	fullRun := mustLoadRun(t, repoRoot, fullID)
	if fullRun.Mode != gaterun.ModeFull {
		t.Fatalf("expected a full run, got mode %q", fullRun.Mode)
	}
	if len(fullRun.BaselineFindings) != 0 {
		t.Fatalf("a full run re-judges current content and must not inject failure-record findings, got %+v", fullRun.BaselineFindings)
	}
	grSubmitValidateSessions(t, repoRoot, fullID, main)
	grFinalizeOK(t, repoRoot, fullID, "--result", "pass")

	res, err := validationcache.CheckValidate(repoRoot, "auth")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fresh {
		t.Fatalf("expected the full re-judgment to finalize a fresh validate cache, got: %s", res.Reason)
	}
}

// TestGatePlanRecoveryRejudgesBlockingVerifyDecision pins that a verify
// failure record's blocking needs_decision finding does not refuse either the
// derived repair or a full re-judgment; both plans proceed without answer
// state and leave the failure record untouched until finalize.
func TestGatePlanRecoveryRejudgesBlockingVerifyDecision(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteSpec(t, repoRoot, "auth")
	main := "docs/specs/units/candidate/unit_auth.md"
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")

	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, repoRoot, runID, "auth.core", grVerifyDecisionMismatchReport("auth.core", main, "src/auth.go", "P1"))
	grSubmitOK(t, repoRoot, runID, "cross", grCrossReport(main, "Description"))
	grFinalizeOK(t, repoRoot, runID, "--result", "fail", "--p1-count", "1")

	baselineFindings := grReadJudgmentBaseline(t, repoRoot, "unit", "auth", "verify").Findings
	if len(baselineFindings) == 0 || baselineFindings[0].Resolution != "needs_decision" {
		t.Fatalf("expected a blocking needs_decision verify finding in the failure record, got %+v", baselineFindings)
	}
	failureRecordPath := "docs/specs/meta/validation/unit/auth/verify_result.md"
	failureBefore := grReadCache(t, repoRoot, failureRecordPath)

	for _, mode := range []string{"delta", "full"} {
		planID, err := grPlanRaw(repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", mode)
		if err != nil {
			t.Fatalf("%s: expected the verify plan to proceed without answer state, got %v", mode, err)
		}
		planned := mustLoadRun(t, repoRoot, planID)
		wantMode := gaterun.ModeRepair
		if mode == "full" {
			wantMode = gaterun.ModeFull
		}
		if planned.Mode != wantMode {
			t.Fatalf("%s: expected mode %q, got %q", mode, wantMode, planned.Mode)
		}
		if after := grReadCache(t, repoRoot, failureRecordPath); after != failureBefore {
			t.Fatalf("%s: planning must leave the failure record untouched, got:\n%s", mode, after)
		}
	}
}

// TestPromoteRuleBlockedAdvisesFullConfirmation pins the rule recovery path on
// the promote surface: a BLOCKED rule cache recovers with the full
// confirmation run, never with a partial run the planner rejects.
func TestPromoteRuleBlockedAdvisesFullConfirmation(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	rulePath := "docs/specs/rules/candidate/b_rule_http.md"
	grWriteFile(t, repoRoot, rulePath, "---\nrule_id: b_rule_http\nrule_scope: bound\n---\n\n# Rule\n\n## Clauses\nclauses:\n  - id: behavior\n    applies_when: All operations\n    constraint: Must use TLS.\n")

	runID := grPlan(t, repoRoot, "--gate", "validate", "--rule", "b_rule_http", "--target", "candidate")
	var b strings.Builder
	for c := 1; c <= 6; c++ {
		if c == 6 {
			fmt.Fprintf(&b, "6. %s: FAIL — rule body contradicts the declared constraint\n", grCheckNames["6"])
			continue
		}
		fmt.Fprintf(&b, "%d. %s: PASS — checked\n", c, grCheckNames[fmt.Sprint(c)])
	}
	for c := 1; c <= 6; c++ {
		fmt.Fprintf(&b, "check-%d: %s: Constraint\n", c, rulePath)
	}
	fmt.Fprintf(&b, "[P0] %s:5 — rule body contradicts the declared constraint (actionable)\n", rulePath)
	fmt.Fprintf(&b, "Finding affects: %s = 6\n", grRunFindingID(runID, gaterun.SessionID(grSessionKeys(mustLoadRun(t, repoRoot, runID), "checks")), 1))
	grSubmitOK(t, repoRoot, runID, "checks", b.String())
	grFinalizeOK(t, repoRoot, runID, "--result", "fail", "--p0-count", "0", "--p1-count", "1")

	freshOut, err := freshRun(t, repoRoot, "--rule", "b_rule_http")
	if err != nil {
		t.Fatalf("fresh failed: %v", err)
	}
	if !strings.Contains(freshOut, "-> resolve P0/P1, then run the full `validate@b_rule_http` confirmation (rules have no partial run)") {
		t.Fatalf("expected the full-confirmation recovery advice, got:\n%s", freshOut)
	}
	if strings.Contains(freshOut, "revalidate@b_rule_http") {
		t.Fatalf("a rule target must not be advised to run a partial run, got:\n%s", freshOut)
	}

	var stdout, stderr strings.Builder
	err = runPromote([]string{"--rule", "b_rule_http", "--repo-root", repoRoot}, &stdout, &stderr)
	if err == nil {
		t.Fatal("expected promote to reject the blocked rule cache")
	}
	if !strings.Contains(stdout.String(), "then run the full `validate@b_rule_http` confirmation to recover") {
		t.Fatalf("expected the full-confirmation advice, got:\n%s", stdout.String())
	}
	if strings.Contains(stdout.String(), "revalidate@b_rule_http") {
		t.Fatalf("a rule target must not be advised to run a partial run, got:\n%s", stdout.String())
	}
}

// TestGateRepairDegradesOnConflictingStatusMap verifies that a failure
// record recording two different statuses for the same check degrades the
// repair plan to the full coverage set instead of trusting the first occurrence
// and possibly carrying a failed judgment over.
func TestGateRepairDegradesOnConflictingStatusMap(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteSpecItems(t, repoRoot, "auth", "none", "none", []string{"auth.one", "auth.two"})
	main := "docs/specs/units/candidate/unit_auth.md"
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")

	fullRun := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, repoRoot, fullRun, "auth.one", grVerifyMismatchReport("auth.one", main, "src/auth.go", "P0"))
	grSubmitOK(t, repoRoot, fullRun, "auth.two", grVerifyItemReport("auth.two", main, "src/auth.go"))
	grSubmitOK(t, repoRoot, fullRun, "cross", grCrossReport(main, "Description"))
	grFinalizeOK(t, repoRoot, fullRun)

	cachePath := filepath.Join(repoRoot, "docs/specs/meta/validation/unit/auth/verify_result.md")
	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/auth/verify_result.md")
	entryIdx := strings.Index(cache, "- path: docs/specs/units/candidate/unit_auth.md")
	if entryIdx < 0 {
		t.Fatalf("cache has no main-spec entry:\n%s", cache)
	}
	checkIdx := strings.Index(cache[entryIdx:], `check: "item:auth:auth.two"`)
	if checkIdx < 0 {
		t.Fatalf("cache has no auth.two check in the main-spec entry:\n%s", cache)
	}
	statusRel := strings.Index(cache[entryIdx+checkIdx:], "status: pass")
	if statusRel < 0 {
		t.Fatalf("cache has no pass status for auth.two in the main-spec entry:\n%s", cache)
	}
	// Duplicate the check marker with a conflicting status: the status map
	// then contradicts itself and cannot say which judgments failed.
	insertAt := entryIdx + checkIdx + statusRel + len("status: pass")
	dup := "\n      - check: \"item:auth:auth.two\"\n        status: fail"
	mutated := cache[:insertAt] + dup + cache[insertAt:]
	if err := os.WriteFile(cachePath, []byte(mutated), 0644); err != nil {
		t.Fatal(err)
	}

	repairID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta")
	run := mustLoadRun(t, repoRoot, repairID)
	if !grNoticeContains(run.Notices, "invalid per-check status map") || !grNoticeContains(run.Notices, "item:auth:auth.two=conflicting") {
		t.Fatalf("expected a conflicting status map to degrade the plan, got notices %v", run.Notices)
	}
	want := "item:auth:auth.one,item:auth:auth.two,unit:auth,code:src/auth.go,design:auth:src/auth.go,architecture:auth"
	if got := strings.Join(coverageKeysOf(run), ","); got != want {
		t.Fatalf("expected the degraded full coverage set %q, got %q", want, got)
	}
}

// TestGateRepairDegradesOnCarriedStatusInFullRecord verifies that a failure
// record with an absent basis (contract-defined as a full-run record) carrying
// a `carried` status degrades the repair plan to the full coverage set: a full
// record has no carried judgments.
func TestGateRepairDegradesOnCarriedStatusInFullRecord(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteSpecItems(t, repoRoot, "auth", "none", "none", []string{"auth.one", "auth.two"})
	main := "docs/specs/units/candidate/unit_auth.md"
	specPath := filepath.Join(repoRoot, filepath.FromSlash(main))
	grWriteFile(t, repoRoot, "src/one.go", "package one\n")
	grWriteFile(t, repoRoot, "src/two.go", "package two\n")

	itemReport := func(item, codeFile string) string {
		return fmt.Sprintf("- %s: ALIGNED — %s:1\n  evidence: %s:1 implements the declared behavior\n  deterministic: true\n  Part A: No concerns\n  Part B: skipped — no test files in this fixture\n\n%s: %s: acceptance_item:%s\n%s: %s: all\n", item, codeFile, codeFile, item, main, item, item, codeFile)
	}
	fullRun := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	grSubmitOK(t, repoRoot, fullRun, "auth.one", itemReport("auth.one", "src/one.go"))
	grSubmitOK(t, repoRoot, fullRun, "auth.two", itemReport("auth.two", "src/two.go"))
	grSubmitClarity(t, repoRoot, fullRun, main)
	grSubmitOK(t, repoRoot, fullRun, "cross", grCrossReport(main, "Description"))
	grFinalizeOK(t, repoRoot, fullRun)

	// Change only auth.two's requirement so the delta run can fail while
	// retaining auth.one's unchanged code and requirement evidence.
	spec, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(spec), "  - id: auth.two\n    promise: auth.core\n    source: [Narrative]\n    description: Given a caller, When the behavior runs, Then it is accepted.", "  - id: auth.two\n    promise: auth.core\n    source: [Narrative]\n    description: Given a caller, When the behavior runs, Then it is accepted. With a revision.", 1)
	if edited == string(spec) {
		t.Fatal("failed to edit the auth.two spec region")
	}
	if err := os.WriteFile(specPath, []byte(edited), 0644); err != nil {
		t.Fatal(err)
	}
	deltaID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta")
	deltaRun := mustLoadRun(t, repoRoot, deltaID)
	if !grContainsString(coverageKeysOf(deltaRun), "item:auth:auth.two") {
		t.Fatalf("expected the invalidated item in coverage, got %v", coverageKeysOf(deltaRun))
	}
	if grContainsString(coverageKeysOf(deltaRun), "review") {
		t.Fatalf("a verify delta plan has no review key, got %v", coverageKeysOf(deltaRun))
	}
	// auth.two re-runs mechanically; auth.one keeps its evidence.
	if !grContainsString(deltaRun.CarriedKeys, "auth.one") {
		t.Fatalf("expected auth.one to be carried over, got %v", deltaRun.CarriedKeys)
	}
	grSubmitOK(t, repoRoot, deltaID, "auth.two", grVerifyMismatchReport("auth.two", main, "src/two.go", "P0"))
	grSubmitOK(t, repoRoot, deltaID, "cross", grCrossReport(main, "Description"))
	grFinalizeOK(t, repoRoot, deltaID)

	cachePath := filepath.Join(repoRoot, "docs/specs/meta/validation/unit/auth/verify_result.md")
	cache := grReadCache(t, repoRoot, "docs/specs/meta/validation/unit/auth/verify_result.md")
	if !strings.Contains(cache, "status: carried") || !strings.Contains(cache, "basis: delta") {
		t.Fatalf("expected a delta failure record carrying auth.one, got:\n%s", cache)
	}
	stripped := strings.Replace(cache, "basis: delta\n", "", 1)
	if stripped == cache {
		t.Fatalf("failed to strip the basis line:\n%s", cache)
	}
	if err := os.WriteFile(cachePath, []byte(stripped), 0644); err != nil {
		t.Fatal(err)
	}

	repairID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta")
	run := mustLoadRun(t, repoRoot, repairID)
	if !grNoticeContains(run.Notices, "invalid per-check status map") || !grNoticeContains(run.Notices, "auth.one=carried") {
		t.Fatalf("expected a carried status in a full record to degrade the plan, got notices %v", run.Notices)
	}
	want := "item:auth:auth.one,item:auth:auth.two,unit:auth,code:src/one.go,design:auth:src/one.go,code:src/two.go,design:auth:src/two.go,architecture:auth"
	if got := strings.Join(coverageKeysOf(run), ","); got != want {
		t.Fatalf("expected the degraded full coverage set %q, got %q", want, got)
	}
}

// TestCleanDeltaKeepsCarriedJudgmentStatus pins the clean-run synthesis: a
// delta run that carries a baseline judgment and produces no finding finalizes
// without a final synthesis, and its judgment baseline must still record the
// carried key's status so a later partial delta can carry it forward.
func grReadyVerifyCross(t *testing.T) (string, string, string) {
	t.Helper()
	root := createCLITestRepo(t)
	grEnableMissionLayout(t, root)
	grWriteSpec(t, root, "auth")
	grWriteFile(t, root, "src/auth.go", "package auth\n")
	main := "docs/specs/units/candidate/unit_auth.md"
	runID := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--relationships", strings.Join(verifyCrossItems, ","))
	grSubmitOK(t, root, runID, "auth.core", grVerifyItemReport("auth.core", main, "src/auth.go"))
	grAutoSubmitRemaining(t, root, runID)
	return root, runID, main
}

func grVerifyCrossItems(runID string, passed int, withFinding bool) string {
	var b strings.Builder
	for i, item := range verifyCrossItems {
		verdict := "FAIL"
		if i < passed {
			verdict = "PASS"
		}
		fmt.Fprintf(&b, "Cross item: %s = %s — checked\n", item, verdict)
		if verdict == "FAIL" && withFinding {
			fmt.Fprintf(&b, "Cross item finding: %s = %s/cross/F1\n", item, runID)
		}
	}
	return b.String()
}

func grVerifyCrossReport(runID, main string, passed int, severity, verdict string) string {
	var b strings.Builder
	b.WriteString(grVerifyCrossItems(runID, passed, severity != ""))
	fmt.Fprintf(&b, "Cross-check: %d/5 %s — synthesis complete\n", passed, verdict)
	if severity != "" {
		fmt.Fprintf(&b, "[%s] cross — combined claim needs repair (actionable)\n", severity)
		b.WriteString("  problem: the combined claims need repair\n")
		b.WriteString("  evidence: the compared claims conflict\n")
		b.WriteString("  impact: the combined behavior is ambiguous\n")
		b.WriteString("  fix: reconcile the compared claims\n")
		fmt.Fprintf(&b, "Finding affects: %s/cross/F1 = auth.core\n", runID)
	}
	fmt.Fprintf(&b, "cross: %s: Description\n", main)
	fmt.Fprintf(&b, "Effective status: src/auth.go = pass\nEffective status: code:src/auth.go = pass\nEffective status: architecture:auth = pass\n")
	b.WriteString("Quality conclusion: design:auth:src/auth.go = acceptable — fixture final assessment\nQuality conclusion: architecture:auth = acceptable — fixture final assessment\n")
	if severity != "" {
		fmt.Fprintf(&b, "Effective status: auth.core = fail\n")
	} else {
		b.WriteString("Effective status: auth.core = pass\n")
	}
	fmt.Fprintf(&b, "Effective status: cross = %s\n", strings.ToLower(verdict))
	return grWithRelationshipEvidence(&gaterun.Run{Relationships: verifyCrossItems}, b.String())
}

func TestVerifyCrossContractRejectsIncompleteOrContradictoryReports(t *testing.T) {
	first := "Cross item: contract_consistency = PASS — checked\n"
	cases := []struct {
		name   string
		change func(string) string
		want   string
	}{
		{"missing item", func(s string) string { return strings.Replace(s, first, "", 1) }, "missing Cross item"},
		{"duplicate item", func(s string) string { return first + s }, "duplicate Cross item"},
		{"unknown item", func(s string) string { return strings.Replace(s, "contract_consistency", "unknown_check", 1) }, "unknown Cross item"},
		{"empty reason", func(s string) string {
			return strings.Replace(s, first, "Cross item: contract_consistency = PASS — \n", 1)
		}, "malformed Cross item"},
		{"invalid verdict", func(s string) string {
			return strings.Replace(s, first, "Cross item: contract_consistency = WARNING — checked\n", 1)
		}, "malformed Cross item"},
		{"wrong passed count", func(s string) string { return strings.Replace(s, "Cross-check: 5/5", "Cross-check: 4/5", 1) }, "contradicts Cross item results"},
		{"overflowed passed count", func(s string) string {
			return strings.Replace(s, "Cross-check: 5/5", "Cross-check: 999999999999999999999999999999/5", 1)
		}, "invalid Cross-check passed count"},
		{"wrong total count", func(s string) string { return strings.Replace(s, "Cross-check: 5/5", "Cross-check: 5/3", 1) }, "contradicts Cross item results"},
		{"missing count", func(s string) string { return strings.Replace(s, "Cross-check: 5/5", "Cross-check:", 1) }, "requires exactly one"},
		{"duplicate summary", func(s string) string { return "Cross-check: 5/5 PASS — duplicate\n" + s }, "verdict lines"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root, runID, main := grReadyVerifyCross(t)
			report := tc.change(grVerifyCrossReport(runID, main, 5, "", "PASS"))
			if _, err := grSubmitRaw(t, root, runID, "cross", report); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q rejection, got %v", tc.want, err)
			}
		})
	}
}

func TestVerifyCrossContractKeepsNonblockingFourOfFivePass(t *testing.T) {
	root, runID, main := grReadyVerifyCross(t)
	mission := missionJSON(t, root, runID, "cross")
	for _, item := range verifyCrossItems {
		if !strings.Contains(mission.Sessions[0].ReportContract.Template, "Cross item: "+item) {
			t.Fatalf("mission omitted %s", item)
		}
	}
	if !strings.Contains(mission.Sessions[0].ReportContract.Template, "Cross item finding: <relationship_name> = <new_cross_finding_id>") {
		t.Fatalf("mission omitted failed-item finding links: %s", mission.Sessions[0].ReportContract.Template)
	}
	// The contract must state the summary/item coupling the validator enforces:
	// a failed item with only P2/P3 findings keeps the summary <passed>/N PASS.
	if !strings.Contains(mission.Sessions[0].ReportContract.Template, "carrying only P2/P3 findings keeps the summary as <passed>/N PASS") {
		t.Fatalf("mission omitted the non-blocking Cross-check encoding: %s", mission.Sessions[0].ReportContract.Template)
	}
	crossFinding := ""
	for _, rule := range mission.Sessions[0].ReportContract.Requirements {
		if rule.ID == "cross-item-finding" {
			crossFinding = rule.Description
		}
	}
	if !strings.Contains(crossFinding, "at any severity") {
		t.Fatalf("cross-item-finding requirement must state at any severity, got %q", crossFinding)
	}
	// The accepted spelling must be stated where the reviewer reads it: the
	// bare relationship name printed by the Cross item line, never the
	// relationship:<name> logical key (#107).
	if !strings.Contains(crossFinding, "bare relationship name") || !strings.Contains(crossFinding, "`relationship:<name>` logical key") {
		t.Fatalf("cross-item-finding requirement must declare the accepted key spelling, got %q", crossFinding)
	}
	if _, err := grSubmitRaw(t, root, runID, "cross", grVerifyCrossReport(runID, main, 4, "P2", "PASS")); err != nil {
		t.Fatal(err)
	}
	grFinalizeOK(t, root, runID)
	cache := grReadCache(t, root, "docs/specs/meta/validation/unit/auth/verify_result.md")
	if !strings.Contains(cache, "result: pass") || !strings.Contains(cache, "p2_count: 1") {
		t.Fatalf("nonblocking cross result was lost:\n%s", cache)
	}
}

func TestVerifyCrossPassRejectsBlockingNewFinding(t *testing.T) {
	root, runID, main := grReadyVerifyCross(t)
	if _, err := grSubmitRaw(t, root, runID, "cross", grVerifyCrossReport(runID, main, 4, "P1", "PASS")); err == nil || !strings.Contains(err.Error(), "Cross-check PASS contradicts") {
		t.Fatalf("expected blocking cross finding to contradict PASS, got %v", err)
	}
}

func TestVerifyCrossItemFindingLinks(t *testing.T) {
	cases := []struct {
		name   string
		change func(string, string) string
		want   string
	}{
		{"missing link", func(report, runID string) string {
			return strings.Replace(report, "Cross item finding: cross_reference_integrity = "+runID+"/cross/F1\n", "", 1)
		}, "has no Cross item finding"},
		{"duplicate link", func(report, runID string) string {
			link := "Cross item finding: cross_reference_integrity = " + runID + "/cross/F1\n"
			return strings.Replace(report, link, link+link, 1)
		}, "duplicate Cross item finding"},
		{"unknown item", func(report, runID string) string {
			return strings.Replace(report, "Cross item finding: cross_reference_integrity", "Cross item finding: unknown_check", 1)
		}, "unknown Cross item finding key"},
		{"unknown item lists accepted names", func(report, runID string) string {
			return strings.Replace(report, "Cross item finding: cross_reference_integrity", "Cross item finding: unknown_check", 1)
		}, "cross_reference_integrity"},
		{"logical key spelling", func(report, runID string) string {
			return strings.Replace(report, "Cross item finding: cross_reference_integrity", "Cross item finding: relationship:cross_reference_integrity", 1)
		}, "bare relationship name"},
		{"unknown finding", func(report, runID string) string {
			return strings.Replace(report, runID+"/cross/F1", runID+"/cross/F9", 1)
		}, "not a finding created"},
		{"passing item link", func(report, runID string) string {
			return "Cross item finding: contract_consistency = " + runID + "/cross/F1\n" + report
		}, "must not declare a Cross item finding"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root, runID, main := grReadyVerifyCross(t)
			report := tc.change(grVerifyCrossReport(runID, main, 4, "P2", "PASS"), runID)
			if _, err := grSubmitRaw(t, root, runID, "cross", report); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q rejection, got %v", tc.want, err)
			}
		})
	}
}

func TestVerifyCrossOneFindingSupportsTwoFailedItems(t *testing.T) {
	root, runID, main := grReadyVerifyCross(t)
	report := grVerifyCrossReport(runID, main, 3, "P3", "PASS")
	if _, err := grSubmitRaw(t, root, runID, "cross", report); err != nil {
		t.Fatal(err)
	}
	grFinalizeOK(t, root, runID)
	cache := grReadCache(t, root, "docs/specs/meta/validation/unit/auth/verify_result.md")
	if !strings.Contains(cache, "result: pass") || !strings.Contains(cache, "p3_count: 1") || !strings.Contains(cache, "Cross item finding: error_code_conflict = "+runID+"/cross/F1") || !strings.Contains(cache, "Cross item finding: cross_reference_integrity = "+runID+"/cross/F1") {
		t.Fatalf("shared nonblocking cross finding was lost:\n%s", cache)
	}
}

func TestVerifyCrossBlockingFindingFailsFinalGate(t *testing.T) {
	root, runID, main := grReadyVerifyCross(t)
	if _, err := grSubmitRaw(t, root, runID, "cross", grVerifyCrossReport(runID, main, 4, "P1", "FAIL")); err != nil {
		t.Fatal(err)
	}
	grFinalizeOK(t, root, runID)
	cache := grReadCache(t, root, "docs/specs/meta/validation/unit/auth/verify_result.md")
	if !strings.Contains(cache, "result: fail") || !strings.Contains(cache, "blocking: true") || !strings.Contains(cache, "p1_count: 1") {
		t.Fatalf("blocking cross finding did not fail the gate:\n%s", cache)
	}
}

func TestCrossItemFindingLinkMustBeRetained(t *testing.T) {
	id := "run/cross/F1"
	parsed := &parsedReport{Findings: []gaterun.Finding{{ID: id, Severity: "P1", AffectedKeys: []string{gaterun.RelationshipKey("contract_consistency")}}}, CrossItemFindings: map[string]string{"contract_consistency": id}}
	if err := validateCrossItemFindingLinks(gaterun.GateVerify, parsed, nil); err == nil || !strings.Contains(err.Error(), "not retained") {
		t.Fatalf("non-retained cross finding was accepted: %v", err)
	}
	parsed.Findings[0].Severity = "P2"
	if err := validateCrossItemFindingLinks(gaterun.GateValidate, parsed, parsed.Findings); err == nil || !strings.Contains(err.Error(), "must be P0 or P1") {
		t.Fatalf("validate accepted a P2 cross finding: %v", err)
	}
}

func TestValidateCrossFailedItemHasBlockingFinding(t *testing.T) {
	root := createValidateRepo(t)
	grEnableMissionLayout(t, root)
	main := grWriteSpec(t, root, "auth")
	runID := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--relationships", strings.Join(validateCrossItems, ","))
	for _, session := range []struct {
		id     string
		checks []string
	}{
		{"document", []string{"1", "10"}},
		{"design", []string{"2", "3", "4"}},
		{"acceptance", []string{"5"}},
		{"external", []string{"6", "7", "8", "9"}},
	} {
		scopes := make(map[string][]string)
		for _, check := range session.checks {
			scopes[check] = []string{main + ": Description"}
		}
		grSubmitOK(t, root, runID, session.id, grValidateReport(session.checks, scopes))
	}
	grSubmitClarity(t, root, runID, main)
	id := runID + "/cross/F1"
	report := "Cross item: design_constraints = FAIL — combined design violates a constraint\n" +
		"Cross item finding: design_constraints = " + id + "\n" +
		"Cross item: coverage_scope = PASS — checked\n" +
		"Cross item: cross_unit_cohesion = PASS — checked\n" +
		"Cross-check: 2/3 FAIL — blocking cross finding\n" +
		"[P1] cross — combined design violates a constraint (actionable)\n" +
		"  problem: the combined design violates a constraint\n" +
		"  evidence: the combined design and the constraint conflict\n" +
		"  impact: the design cannot satisfy both requirements\n" +
		"  fix: reconcile the design with the constraint\n" +
		"Finding affects: " + id + " = 2\n" +
		"cross: " + main + ": Description\n"
	for _, check := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10"} {
		status := "pass"
		if check == "2" {
			status = "fail"
		}
		report += "Effective status: " + check + " = " + status + "\n"
	}
	report += "Effective status: cross = fail\n"
	if _, err := grSubmitRaw(t, root, runID, "cross", grWithRelationshipEvidence(mustLoadRun(t, root, runID), report)); err != nil {
		t.Fatal(err)
	}
	out := grFinalizeOK(t, root, runID)
	if !strings.Contains(out, "Self-check: BLOCKED") {
		t.Fatalf("blocking validate cross finding did not fail the gate: %s", out)
	}
	cache, err := os.ReadFile(filepath.Join(root, "docs/specs/meta/validation/unit/auth/validate_result.md"))
	if err != nil {
		t.Fatalf("failed candidate validate must write a failure record: %v", err)
	}
	if !strings.Contains(string(cache), "result: fail") || !strings.Contains(string(cache), "blocking: true") {
		t.Fatalf("expected a blocking failure record, got:\n%s", cache)
	}
}

func TestValidateCrossContractUsesThreeFixedItems(t *testing.T) {
	run := &gaterun.Run{Gate: gaterun.GateValidate, Relationships: validateCrossItems}
	session := &gaterun.SessionSpec{Kind: gaterun.SessionKindCross, CheckKeys: []string{gaterun.CrossKey}}
	contract := reportContractFor(run, session)
	for _, item := range validateCrossItems {
		if !strings.Contains(contract.Template, "Cross item: "+item) {
			t.Fatalf("validate template omitted %s", item)
		}
	}
	if !strings.Contains(contract.Template, "Cross-check: <passed>/3") {
		t.Fatalf("validate summary has wrong denominator: %s", contract.Template)
	}
	// validate grades findings P0/P1 only; the contract must not offer non-blocking
	// relationship findings or an "at any severity" instruction.
	if strings.Contains(contract.Template, "P2/P3") {
		t.Fatalf("validate template must not offer non-blocking relationship findings: %s", contract.Template)
	}
	if !strings.Contains(contract.Template, "validate relationship finding must be P0/P1") {
		t.Fatalf("validate template must state the P0/P1 constraint: %s", contract.Template)
	}
	crossFinding := ""
	for _, rule := range contract.Requirements {
		if rule.ID == "cross-item-finding" {
			crossFinding = rule.Description
		}
	}
	if !strings.Contains(crossFinding, "at P0/P1") || strings.Contains(crossFinding, "at any severity") {
		t.Fatalf("validate cross-item-finding requirement must state P0/P1 only, got %q", crossFinding)
	}
	var report strings.Builder
	for _, item := range validateCrossItems {
		fmt.Fprintf(&report, "Cross item: %s = PASS — checked\n", item)
	}
	report.WriteString("Cross-check: 3/3 PASS — consistent\n")
	if err := validateCrossItemBody(&gaterun.Run{Gate: gaterun.GateValidate, Relationships: validateCrossItems}, report.String(), &parsedReport{}); err != nil {
		t.Fatalf("complete validate cross report rejected: %v", err)
	}
	missing := strings.Replace(report.String(), "Cross item: design_constraints = PASS — checked\n", "", 1)
	if err := validateCrossItemBody(&gaterun.Run{Gate: gaterun.GateValidate, Relationships: validateCrossItems}, missing, &parsedReport{}); err == nil || !strings.Contains(err.Error(), "missing Cross item") {
		t.Fatalf("incomplete validate cross report accepted: %v", err)
	}
}

func grLoadSessionState(root string, run *gaterun.Run, id string) (*gaterun.SessionState, error) {
	return gaterun.LoadSessionState(root, run, gaterun.SessionID(grSessionKeys(run, id)))
}
func grBuildSessionSpec(root string, run *gaterun.Run, keys []string) (*gaterun.SessionSpec, error) {
	mapped := make([]string, len(keys))
	for i, key := range keys {
		mapped[i] = grSessionKeys(run, key)[0]
	}
	return gaterun.BuildSessionSpec(root, run, mapped)
}

// TestGateSubmitJoinsQualityUnitsAcrossFiles pins the joining rule: the tooling
// computes one quality unit per reviewed file, but the coordinator joins the
// units of one lens into a session, so one verify quality session may hold the
// code and design keys of several files. Joining whole units — not just their
// code keys — is what the docs promise; only splitting a session's key set
// needs the over-capacity reason, because joining never widens the read
// surface.
func TestGateSubmitJoinsQualityUnitsAcrossFiles(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteSpecItems(t, repoRoot, "auth", "none", "none", []string{"auth.core"})
	grWriteFile(t, repoRoot, "src/a.go", "package auth\n")
	grWriteFile(t, repoRoot, "src/b.go", "package auth\n")
	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	run := mustLoadRun(t, repoRoot, runID)

	// The computed unit per reviewed file pairs its code key with its design key.
	var units [][]string
	for _, unit := range gaterun.PartitionBatches(run, coverageKeysOf(run)) {
		isPair := len(unit) == 2 && strings.HasPrefix(unit[0], "code:") && strings.HasPrefix(unit[1], "design:")
		if isPair {
			units = append(units, unit)
		}
	}
	if len(units) != 2 {
		t.Fatalf("expected one quality unit per reviewed file, got %v", units)
	}

	// Join both units into one session: every file's public block plus its
	// design block travel in the same report.
	var joined []string
	report := ""
	for _, unit := range units {
		var code, design string
		for _, key := range unit {
			joined = append(joined, key)
			if strings.HasPrefix(key, "code:") {
				code = key
			} else {
				design = key
			}
		}
		report += "File: " + code + "\n" +
			"conclusion: FACTS\n" +
			"facts: no potential problems in fixture\n" +
			"\n" +
			"File: " + design + "\n" +
			"spec_requirements: fixture design evidence\n" +
			"Spec basis: Narrative\nSpec basis: Promises\n" +
			"Architecture assessment:\n" +
			"  conclusion: acceptable\n" +
			"  module_boundaries: sound — reviewed module boundary\n" +
			"  responsibility_organization: sound — reviewed responsibility placement\n" +
			"  dependency_clarity: sound — reviewed dependency direction\n" +
			"  abstraction_level: sound — reviewed abstraction level\n" +
			"  extension_landing_points: sound — reviewed extension seams\n" +
			"  engineering_patterns: sound — reviewed engineering patterns\n" +
			"  gate_findings: none\n" +
			"\n" +
			"Suppressed by spec (0):\n\n"
	}
	keys := strings.Join(joined, ",")
	if err := grSubmitPrinted(t, repoRoot, runID, gaterun.SessionID(joined), keys, report); err != nil {
		t.Fatalf("a joined multi-file quality session must be accepted, got %v", err)
	}

	states, err := gaterun.LoadSessionStates(repoRoot, run)
	if err != nil {
		t.Fatal(err)
	}
	covered, _, err := gaterun.CoverageProgress(run, states)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range joined {
		if _, ok := covered[key]; !ok {
			t.Fatalf("expected the joined session to cover %q", key)
		}
	}
}

// TestGateSubmitOverCapacitySplitsBatch: a session that declares it cannot
// carry its assigned batch is recorded as over_capacity, not as a defective
// report. Its keys stay uncovered, re-submitting the same assignment is
// refused, and gate-status names those keys for a split instead of re-printing
// the batch the session already refused.
func TestGateSubmitOverCapacitySplitsBatch(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteSpecItems(t, repoRoot, "auth", "none", "none", []string{"auth.core", "auth.second"})
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")
	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	run := mustLoadRun(t, repoRoot, runID)

	var items []string
	for _, ck := range run.Coverage {
		if ck.Lens == gaterun.LensAlignment && ck.Kind == gaterun.SessionKindItem {
			items = append(items, ck.Key)
		}
	}
	if len(items) < 2 {
		t.Fatalf("expected at least two alignment item keys, got %v", items)
	}
	keys := strings.Join(items, ",")
	sessionID := gaterun.SessionID(items)

	err := grSubmitPrinted(t, repoRoot, runID, sessionID, keys, "Session over capacity: the batch exceeds what one session can carry\n")
	if err == nil || !strings.Contains(err.Error(), "over capacity") {
		t.Fatalf("expected the over-capacity declaration to be recorded, got err=%v", err)
	}

	state, lerr := gaterun.LoadSessionState(repoRoot, run, sessionID)
	if lerr != nil {
		t.Fatal(lerr)
	}
	if state.Status != gaterun.SessionOverCapacity {
		t.Fatalf("expected the session recorded as over_capacity, got %q", state.Status)
	}

	states, serr := gaterun.LoadSessionStates(repoRoot, run)
	if serr != nil {
		t.Fatal(serr)
	}
	covered, uncovered, cerr := gaterun.CoverageProgress(run, states)
	if cerr != nil {
		t.Fatal(cerr)
	}
	for _, item := range items {
		if _, ok := covered[item]; ok {
			t.Fatalf("expected %q to stay uncovered, it was reported as covered", item)
		}
	}

	if rerr := grSubmitPrinted(t, repoRoot, runID, sessionID, keys, "anything"); rerr == nil || !strings.Contains(rerr.Error(), "over_capacity") {
		t.Fatalf("expected a re-submission of the refused batch to be refused, got err=%v", rerr)
	}

	var stdout, stderr bytes.Buffer
	if herr := runGateStatus([]string{"--repo-root", repoRoot, "--run", runID}, &stdout, &stderr); herr != nil {
		t.Fatal(herr)
	}
	out := stdout.String()
	if !strings.Contains(out, "split these keys into smaller sessions of the same lens") || !strings.Contains(out, items[0]) {
		t.Fatalf("expected a split hint naming the refused keys, got:\n%s", out)
	}
	if !strings.Contains(out, "1 over capacity") {
		t.Fatalf("expected the over-capacity count in the session summary, got:\n%s", out)
	}
	if len(uncovered) == 0 {
		t.Fatal("expected uncovered keys after an over-capacity declaration")
	}

	// The JSON status exposes the same computed next step as the text hint:
	// the refused keys land in split_required_keys and never re-appear in a
	// reviewer batch.
	var statusJSON bytes.Buffer
	if jerr := runGateStatus([]string{"--repo-root", repoRoot, "--run", runID, "--format", "json"}, &statusJSON, &stderr); jerr != nil {
		t.Fatal(jerr)
	}
	var view gateRunView
	if jerr := json.Unmarshal(statusJSON.Bytes(), &view); jerr != nil {
		t.Fatal(jerr)
	}
	if view.NextAction != "execute" || !containsString(view.SplitRequiredKeys, items[0]) {
		t.Fatalf("expected JSON split_required_keys to name the refused keys, got %+v", view)
	}
	for _, batch := range view.ReviewerBatches {
		for _, key := range batch {
			if containsString(items, key) {
				t.Fatalf("JSON reviewer_batches must not re-mission the refused keys, got %v", view.ReviewerBatches)
			}
		}
	}
}

// TestGateSubmitOverCapacityReleasesSharedClaimForSplit is the #106 regression:
// a quality session that declares its batch too large is terminal, so its
// public code keys must stay missionable in smaller sessions of the same run;
// neither a re-submission nor a re-mission of the refused batch may take the
// claim back.
func TestGateSubmitOverCapacityReleasesSharedClaimForSplit(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteSpecItems(t, repoRoot, "auth", "none", "none", []string{"auth.core"})
	grWriteFile(t, repoRoot, "src/a.go", "package auth\n")
	grWriteFile(t, repoRoot, "src/b.go", "package auth\n")
	grEnableMissionLayout(t, repoRoot)
	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	run := mustLoadRun(t, repoRoot, runID)

	var quality []string
	for _, ck := range run.Coverage {
		if ck.Lens == gaterun.LensQuality && (ck.Kind == gaterun.SessionKindCode || ck.Kind == gaterun.SessionKindDesign) {
			quality = append(quality, ck.Key)
		}
	}
	if len(quality) != 4 {
		t.Fatalf("expected two quality code+design pairs, got %v", quality)
	}
	submit := func(keys []string, report string) error {
		t.Helper()
		path := grWriteFile(t, t.TempDir(), "report.md", report)
		var out, errOut bytes.Buffer
		return runGateSubmit([]string{"--repo-root", repoRoot, "--run", runID, "--session", gaterun.SessionID(keys), "--keys", gateList(keys), "--report", path}, &out, &errOut)
	}
	submitOverCapacity := func(keys []string) {
		t.Helper()
		err := submit(keys, "Session over capacity: the batch exceeds one session\n")
		if err == nil || !strings.Contains(err.Error(), "over capacity") {
			t.Fatalf("expected the over-capacity declaration to be recorded, got %v", err)
		}
	}
	mission := func(keys ...string) {
		t.Helper()
		var out, errOut bytes.Buffer
		if err := runGateMission([]string{"--repo-root", repoRoot, "--run", runID, "--keys", gateList(keys), "--format", "prompt"}, &out, &errOut); err != nil {
			t.Fatalf("split mission %v must run after the over-capacity declaration: %v (%s)", keys, err, errOut.String())
		}
	}

	// The quality batch is the case the framework's split promise could not
	// execute: its code keys carry the shared-task claim.
	submitOverCapacity(quality)

	// Re-submitting the refused batch, or missioning it again, must be refused
	// without taking the claim back: either would leave the task reserved by a
	// session that can never submit, and the split would fail again.
	if err := submit(quality, "Session over capacity: the batch exceeds one session\n"); err == nil || !strings.Contains(err.Error(), "over_capacity") {
		t.Fatalf("re-submitting a refused batch must stay terminal, got %v", err)
	}
	var refusedOut, refusedErr bytes.Buffer
	if err := runGateMission([]string{"--repo-root", repoRoot, "--run", runID, "--keys", strings.Join(quality, ","), "--format", "prompt"}, &refusedOut, &refusedErr); err == nil || !strings.Contains(err.Error(), "over_capacity") {
		t.Fatalf("missioning a refused batch must be refused instead of re-claiming its tasks, got %v", err)
	}

	pair := []string{"code:src/a.go", "design:auth:src/a.go"}
	mission(pair...)

	// A split session may itself turn out over capacity: the release must work
	// for every round, not only the first.
	submitOverCapacity(pair)
	mission("code:src/a.go")

	code := run.CoverageByKey("code:src/a.go")
	if err := grSubmitPrinted(t, repoRoot, runID, gaterun.SessionID([]string{code.Key}), code.Key, grDefaultQualityReport(run, *code)); err != nil {
		t.Fatalf("the split code session must be accepted: %v", err)
	}

	var statusJSON, errOut bytes.Buffer
	if err := runGateStatus([]string{"--repo-root", repoRoot, "--run", runID, "--format", "json"}, &statusJSON, &errOut); err != nil {
		t.Fatal(err)
	}
	var view gateRunView
	if err := json.Unmarshal(statusJSON.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if containsString(view.SplitRequiredKeys, code.Key) {
		t.Fatalf("the accepted split key must leave split_required_keys: %v", view.SplitRequiredKeys)
	}
	if !containsString(view.SplitRequiredKeys, "design:auth:src/a.go") {
		t.Fatalf("the refused remainder must stay split-required: %v", view.SplitRequiredKeys)
	}
}

// TestGateSubmitOverCapacityRequiresSplittableBatch: the over-capacity
// declaration is the recovery signal for a batch that can be reduced. A
// single-key batch — the unit-level scan, a lone item, or the final cross
// synthesis — is atomic and has no smaller batch, so the
// mission does not offer the declaration and gate-submit rejects its text as a
// defective report instead of recording an unrecoverable terminal session.
func TestGateSubmitOverCapacityRequiresSplittableBatch(t *testing.T) {
	repoRoot := createCLITestRepo(t)
	grWriteSpecItems(t, repoRoot, "auth", "none", "none", []string{"auth.core"})
	grWriteFile(t, repoRoot, "src/auth.go", "package auth\n")
	grEnableMissionLayout(t, repoRoot)
	runID := grPlan(t, repoRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	run := mustLoadRun(t, repoRoot, runID)

	const unitKey = "unit:auth"
	if run.CoverageByKey(unitKey) == nil {
		t.Fatalf("expected the unit-level scan key %q in coverage", unitKey)
	}
	spec, err := gaterun.BuildSessionSpec(repoRoot, run, []string{unitKey})
	if err != nil {
		t.Fatal(err)
	}
	if spec.Splittable() {
		t.Fatalf("a single-key batch must not be splittable: %v", spec.Keys)
	}

	// The mission for an atomic batch does not offer the over-capacity escape.
	var missionOut, missionErr bytes.Buffer
	if merr := runGateMission([]string{"--repo-root", repoRoot, "--run", runID, "--keys", unitKey, "--format", "json"}, &missionOut, &missionErr); merr != nil {
		t.Fatalf("gate-mission failed: %v (%s)", merr, missionErr.String())
	}
	var mission gateMission
	if uerr := json.Unmarshal(missionOut.Bytes(), &mission); uerr != nil {
		t.Fatal(uerr)
	}
	for _, constraint := range mission.Constraints {
		if strings.Contains(constraint, "Session over capacity") {
			t.Fatalf("an atomic batch mission must not offer the over-capacity declaration: %v", mission.Constraints)
		}
	}

	// Submitting that declaration for the atomic batch is rejected, not
	// recorded as a terminal over_capacity session.
	serr := grSubmitPrinted(t, repoRoot, runID, unitKey, unitKey, "Session over capacity: too big\n")
	if serr == nil || !strings.Contains(serr.Error(), "cannot be split") {
		t.Fatalf("expected the atomic over-capacity declaration to be rejected, got err=%v", serr)
	}
	state, lerr := gaterun.LoadSessionState(repoRoot, run, unitKey)
	if lerr != nil {
		t.Fatal(lerr)
	}
	if state.Status != gaterun.SessionRejected {
		t.Fatalf("expected a rejected session, got %q", state.Status)
	}
}

// createValidateRepo supplies a real implementation surface for candidate prechecks.
// Validate sessions do not receive the implementation as evidence.
func createValidateRepo(t *testing.T) string {
	t.Helper()
	root := createCLITestRepo(t)
	grWriteFile(t, root, "src/main.go", "package main\n")
	return root
}
