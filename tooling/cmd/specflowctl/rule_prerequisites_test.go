package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/clauses"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specpaths"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validatekeys"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validationcache"
)

// validateJudgmentsForSpec builds the per-object catalog a fresh validate
// cache must carry.
func validateJudgmentsForSpec(t *testing.T, specPath, unitName string) string {
	t.Helper()
	data, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	graph, err := validatekeys.Parse(unitName, string(data))
	if err != nil {
		t.Fatal(err)
	}
	contract, err := validatekeys.DefaultContract()
	if err != nil {
		t.Fatal(err)
	}
	layer := "candidate"
	if strings.Contains(filepath.ToSlash(specPath), "/stable/") {
		layer = "stable"
	}
	root := strings.Split(filepath.ToSlash(specPath), "/docs/specs/")[0]
	globalRules, err := specpaths.GlobalRuleIDs(root)
	if err != nil {
		t.Fatal(err)
	}
	evidenceBase := ""
	var evidenceSections []validatekeys.EvidenceSection
	recordPath := filepath.Join(root, "docs/specs/units", layer, "evidence", "unit_"+unitName+".md")
	if recordData, rerr := os.ReadFile(recordPath); rerr == nil {
		base := "unit_" + unitName
		evidenceBase = base
		parsed, perr := validatekeys.ParseEvidenceRecord(base, string(recordData), graph)
		if perr != nil {
			t.Fatal(perr)
		}
		evidenceSections = parsed
	}
	catalog := validatekeys.BuildCatalog(graph, validatekeys.CatalogInput{Unit: unitName, Rules: globalRules, EvidenceBase: evidenceBase, EvidenceSections: evidenceSections}, contract).Keys
	out, err := json.Marshal(struct {
		Clauses         clauses.Set        `json:"rule_clauses,omitempty"`
		SchemaVersion   int                `json:"schema_version"`
		ValidateObjects []validatekeys.Key `json:"validate_objects"`
	}{Clauses: fixtureClauseJudgments(root, append(globalRules, graph.Rules...)), SchemaVersion: validationcache.RecordStateSchemaValidate, ValidateObjects: catalog})
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func publicationRuleText(id, scope, constraint string) string {
	return fmt.Sprintf("---\nrule_id: %s\nrule_scope: %s\n---\n## Clauses\nclauses:\n  - id: behavior\n    applies_when: All operations\n    constraint: %q\n", id, scope, constraint)
}

func writePublicationUnit(t *testing.T, root, name, ruleRefs string, ruleInputs []string) {
	t.Helper()
	specPath := grWriteSpecItems(t, root, name, "none", ruleRefs, []string{name + ".core"})
	codeRef := "src/" + name + ".go"
	grWriteFile(t, root, codeRef, "package demo\n")
	spec, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(specPath, []byte(strings.ReplaceAll(string(spec), "implementation_surface: src\n", "implementation_surface: "+codeRef+"\n")), 0644); err != nil {
		t.Fatal(err)
	}
	specRef := specpaths.CandidateUnitSpecFileRef(name)
	globalRules, err := specpaths.GlobalRuleIDs(root)
	if err != nil {
		t.Fatal(err)
	}
	inputs := append([]string{specRef}, ruleInputs...)
	for _, id := range globalRules {
		inputs = append(inputs, "rule:"+id)
	}
	seenInputs := map[string]bool{}
	var validateEntries []validationcache.FileEntry
	for _, ref := range inputs {
		if seenInputs[ref] {
			continue
		}
		seenInputs[ref] = true
		entry, err := validationcache.BuildEvidenceEntry(root, ref)
		if err != nil {
			t.Fatal(err)
		}
		validateEntries = append(validateEntries, *entry)
	}
	if _, err := validationcache.WriteCache(root, "unit", name, withPromiseFormat(t, root, name, "candidate", validationcache.CacheWrite{
		Command: "validate", Unit: name, Mode: "full", Result: "pass", Target: "candidate", Standards: fixtureStandards(t, root), Entries: validateEntries,
		Judgments: validateJudgmentsForSpec(t, specPath, name),
	})); err != nil {
		t.Fatal(err)
	}
	currentVerifyFixture(t, root, name, "candidate", "")
}

func publicationPromote(t *testing.T, root, kind, name string) (string, error) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	err := runPromote([]string{"--repo-root", root, "--" + kind, name}, &stdout, &stderr)
	return stdout.String(), err
}

func publicationFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	if err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files[path] = string(data)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return files
}

func TestRulePublicationBlocksFreshAndPromoteWithoutWrites(t *testing.T) {
	stable := publicationRuleText("b_rule_http", "bound", "Use HTTPS.")
	for _, tc := range []struct {
		name, stable, candidate string
	}{
		{"candidate only", "", publicationRuleText("b_rule_http", "bound", "Use HTTPS.")},
		{"constraint changed", stable, publicationRuleText("b_rule_http", "bound", "Reject HTTP.")},
		{"wording only", stable, publicationRuleText("b_rule_http", "bound", "Always use HTTPS.")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := createCLITestRepo(t)
			if tc.stable != "" {
				grWriteFile(t, root, specpaths.RuleStableFileRef("b_rule_http"), tc.stable)
			}
			grWriteFile(t, root, specpaths.RuleCandidateFileRef("b_rule_http"), tc.candidate)
			writePublicationUnit(t, root, "consumer", "b_rule_http", []string{"rule:b_rule_http"})
			grWriteFile(t, root, specpaths.StableUnitSpecFileRef("consumer"), "previous stable unit\n")
			grWriteFile(t, root, "docs/specs/meta/baseline/unit/consumer.yaml", "previous baseline\n")
			before := publicationFiles(t, root)
			detail, err := freshRun(t, root, "--unit", "consumer")
			if err != nil {
				t.Fatal(err)
			}
			assertGateStatus(t, detail, "validate", "FRESH")
			assertGateStatus(t, detail, "verify", "FRESH")
			if !strings.Contains(detail, "RULE PREREQUISITES: BLOCKED") || !strings.Contains(detail, "READY FOR PROMOTE: no") {
				t.Fatalf("fresh must block publication independently of caches:\n%s", detail)
			}
			summary, err := freshRun(t, root, "--scope", "candidate")
			if err != nil || !strings.Contains(summary, "rules: BLOCKED") || !strings.Contains(summary, "READY: false") {
				t.Fatalf("summary must show the same rule blocker: %v\n%s", err, summary)
			}
			output, err := publicationPromote(t, root, "unit", "consumer")
			if err == nil || !strings.Contains(output, "b_rule_http") || strings.Contains(output, "Validate cache:") {
				t.Fatalf("rule blocker must precede cache checks: %v\n%s", err, output)
			}
			if after := publicationFiles(t, root); !reflect.DeepEqual(before, after) {
				t.Fatal("fresh or rejected promote changed candidate, stable, caches, or baseline")
			}
		})
	}
}

func TestRulePublicationAllowsPublishedContent(t *testing.T) {
	root := createCLITestRepo(t)
	bound := publicationRuleText("b_rule_http", "bound", "Use HTTPS.")
	grWriteFile(t, root, specpaths.RuleStableFileRef("b_rule_http"), bound)
	grWriteFile(t, root, specpaths.RuleCandidateFileRef("b_rule_http"), strings.ReplaceAll(strings.TrimSuffix(bound, "\n"), "\n", "\r\n"))
	global := publicationRuleText("g_rule_updated", "global", "Current global.")
	grWriteFile(t, root, specpaths.RuleStableFileRef("g_rule_updated"), global)
	grWriteFile(t, root, specpaths.RuleCandidateFileRef("g_rule_updated"), strings.ReplaceAll(strings.TrimSuffix(global, "\n"), "\n", "\r\n"))
	grWriteFile(t, root, specpaths.RuleCandidateFileRef("b_rule_unrelated"), publicationRuleText("b_rule_unrelated", "bound", "Other constraint."))
	writePublicationUnit(t, root, "consumer", "b_rule_http", []string{"rule:b_rule_http", "rule:g_rule_updated"})
	detail, err := freshRun(t, root, "--unit", "consumer")
	if err != nil || !strings.Contains(detail, "READY FOR PROMOTE: yes") || strings.Contains(detail, "b_rule_unrelated") || strings.Contains(detail, "g_rule_updated") {
		t.Fatalf("published equivalent rules must allow ready: %v\n%s", err, detail)
	}
	output, err := publicationPromote(t, root, "unit", "consumer")
	if err != nil {
		t.Fatalf("published equivalent rules must allow promote: %v\n%s", err, output)
	}
	stable, err := freshRun(t, root, "--unit", "consumer")
	if err != nil || strings.Contains(stable, "RULE PREREQUISITES") {
		t.Fatalf("stable confirmation must not gain promotion prerequisites: %v\n%s", err, stable)
	}
}

func TestRulePublicationBlocksUnpublishedGlobalRules(t *testing.T) {
	for _, tc := range []struct {
		name, stable string
	}{
		{"changed global", publicationRuleText("g_rule_x", "global", "Old global.")},
		{"candidate-only global", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := createCLITestRepo(t)
			if tc.stable != "" {
				grWriteFile(t, root, specpaths.RuleStableFileRef("g_rule_x"), tc.stable)
			}
			grWriteFile(t, root, specpaths.RuleCandidateFileRef("g_rule_x"), publicationRuleText("g_rule_x", "global", "New global."))
			writePublicationUnit(t, root, "consumer", "none", nil)
			grWriteFile(t, root, specpaths.StableUnitSpecFileRef("consumer"), "previous stable unit\n")
			grWriteFile(t, root, "docs/specs/meta/baseline/unit/consumer.yaml", "previous baseline\n")
			before := publicationFiles(t, root)
			detail, err := freshRun(t, root, "--unit", "consumer")
			if err != nil {
				t.Fatal(err)
			}
			assertGateStatus(t, detail, "validate", "FRESH")
			assertGateStatus(t, detail, "verify", "FRESH")
			if !strings.Contains(detail, "RULE PREREQUISITES: BLOCKED") || !strings.Contains(detail, "g_rule_x") || !strings.Contains(detail, "READY FOR PROMOTE: no") || strings.Contains(detail, "PENDING GLOBAL RULES") {
				t.Fatalf("unpublished global must block publication independently of caches:\n%s", detail)
			}
			summary, err := freshRun(t, root, "--scope", "candidate")
			if err != nil || strings.Count(summary, "BLOCKING RULES (publication prerequisites):") != 1 || strings.Count(summary, "g_rule_x:") != 1 || !strings.Contains(summary, "rules: BLOCKED") {
				t.Fatalf("summary must show the global blocker once and mark the unit: %v\n%s", err, summary)
			}
			output, err := publicationPromote(t, root, "unit", "consumer")
			if err == nil || !strings.Contains(output, "g_rule_x") || strings.Contains(output, "Validate cache:") {
				t.Fatalf("global blocker must precede cache checks: %v\n%s", err, output)
			}
			if after := publicationFiles(t, root); !reflect.DeepEqual(before, after) {
				t.Fatal("fresh or rejected promote changed candidate, stable, caches, or baseline")
			}
		})
	}
}

func TestRulePublicationSummaryListsGlobalBlockerOnce(t *testing.T) {
	root := createCLITestRepo(t)
	for _, name := range []string{"one", "two"} {
		writePublicationUnit(t, root, name, "none", nil)
	}
	grWriteFile(t, root, specpaths.RuleCandidateFileRef("g_rule_new"), publicationRuleText("g_rule_new", "global", "New global."))
	output, err := freshRun(t, root, "--scope", "all")
	if err != nil || strings.Count(output, "BLOCKING RULES (publication prerequisites):") != 1 || strings.Count(output, "g_rule_new:") != 1 {
		t.Fatalf("summary must display the global blocker once: %v\n%s", err, output)
	}
	if !strings.Contains(output, "READY FOR PROMOTE: 0 of 3") {
		t.Fatalf("unpublished global must lower unit readiness:\n%s", output)
	}
}

func TestRulePublicationSummaryDeduplicatesBlockers(t *testing.T) {
	root := createCLITestRepo(t)
	grWriteFile(t, root, specpaths.RuleStableFileRef("b_rule_http"), publicationRuleText("b_rule_http", "bound", "Use HTTPS."))
	grWriteFile(t, root, specpaths.RuleCandidateFileRef("b_rule_http"), publicationRuleText("b_rule_http", "bound", "Reject HTTP."))
	for _, name := range []string{"one", "two"} {
		writePublicationUnit(t, root, name, "b_rule_http", []string{"rule:b_rule_http"})
	}
	output, err := freshRun(t, root, "--scope", "candidate")
	if err != nil {
		t.Fatal(err)
	}
	// One shared bound rule blocks both units: the rule fact is stated once.
	if strings.Count(output, "BLOCKING RULES (publication prerequisites):") != 1 ||
		strings.Count(output, "b_rule_http: candidate content differs from stable") != 1 {
		t.Fatalf("summary must display a bound-rule blocker once:\n%s", output)
	}
	// Each affected unit still carries its own verdict.
	if strings.Count(output, "rules: BLOCKED") != 2 {
		t.Fatalf("each affected unit must keep its BLOCKED verdict:\n%s", output)
	}
	if !strings.Contains(output, "READY FOR PROMOTE: 0 of 3") {
		t.Fatalf("two blocked units and the unvalidated rule are not ready:\n%s", output)
	}
}

func TestRulePublicationExplicitGlobalRuleBlockedOnce(t *testing.T) {
	root := createCLITestRepo(t)
	grWriteFile(t, root, specpaths.RuleCandidateFileRef("g_rule_x"), publicationRuleText("g_rule_x", "global", "New global."))
	grWriteSpecItems(t, root, "alpha", "none", "g_rule_x", []string{"alpha.core"})
	grWriteSpecItems(t, root, "beta", "none", "none", []string{"beta.core"})
	output, err := freshRun(t, root, "--scope", "candidate")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(output, "BLOCKING RULES (publication prerequisites):") != 1 ||
		strings.Count(output, "g_rule_x:") != 1 {
		t.Fatalf("a global rule blocking both units must be stated once at rule level:\n%s", output)
	}
	if strings.Count(output, "rules: BLOCKED") != 2 {
		t.Fatalf("every affected unit must show its own BLOCKED verdict:\n%s", output)
	}
}

func TestRulePublicationPrecedesMissingCachesAndReportsAllBlockers(t *testing.T) {
	root := createCLITestRepo(t)
	grWriteSpecItems(t, root, "consumer", "none", "[b_rule_z, b_rule_a, b_rule_z]", []string{"consumer.core"})
	for _, id := range []string{"b_rule_z", "b_rule_a"} {
		grWriteFile(t, root, specpaths.RuleCandidateFileRef(id), publicationRuleText(id, "bound", "Constraint."))
	}
	output, err := publicationPromote(t, root, "unit", "consumer")
	if err == nil || strings.Contains(output, "cache not found") || strings.Count(output, "b_rule_a:") != 1 || strings.Count(output, "b_rule_z:") != 1 || strings.Index(output, "b_rule_a:") > strings.Index(output, "b_rule_z:") {
		t.Fatalf("all rule blockers must precede missing gates, sorted and deduplicated: %v\n%s", err, output)
	}
}

func TestRulePublicationReadErrorStopsFreshAndPromote(t *testing.T) {
	root := createCLITestRepo(t)
	grWriteSpecItems(t, root, "consumer", "none", "b_rule_http", []string{"consumer.core"})
	path := filepath.Join(root, specpaths.RuleCandidateFileRef("b_rule_http"))
	if err := os.MkdirAll(path, 0755); err != nil {
		t.Fatal(err)
	}
	before := publicationFiles(t, root)
	for _, args := range [][]string{{"--unit", "consumer"}, {"--scope", "candidate"}} {
		output, err := freshRun(t, root, args...)
		if err == nil || !strings.Contains(err.Error(), path) || strings.Contains(output, "READY FOR PROMOTE: yes") {
			t.Fatalf("fresh must stop on a read error: %v\n%s", err, output)
		}
	}
	output, err := publicationPromote(t, root, "unit", "consumer")
	if err == nil || !strings.Contains(output, path) {
		t.Fatalf("promote must report the failing path: %v\n%s", err, output)
	}
	if after := publicationFiles(t, root); !reflect.DeepEqual(before, after) {
		t.Fatal("read error modified files")
	}
}

func TestRulePublicationDroppedBindingDoesNotBlock(t *testing.T) {
	root := createCLITestRepo(t)
	id := "b_rule_dropped"
	grWriteFile(t, root, specpaths.RuleStableFileRef(id), publicationRuleText(id, "bound", "Old constraint."))
	grWriteFile(t, root, specpaths.RuleCandidateFileRef(id), publicationRuleText(id, "bound", "New constraint."))
	grWriteFile(t, root, specpaths.StableUnitSpecFileRef("consumer"), "---\nid: consumer\nrule_refs: b_rule_dropped\n---\n\n## Design Narrative\n### Narrative\n\nProse.\n\n## Promises\n\npromises:\n  - id: consumer.core\n    summary: Core contract.\n    source: [Narrative]\n    contract: {invariants: [core]}\n\n## Acceptance Items\n\nacceptance_item_set:\n  - id: consumer.core\n    promise: consumer.core\n    source: [Narrative]\n    description: Core.\n    verification_type: inspectable\n    verification_surface: api\n    implementation_surface: src\n    verification_method: inspect.\n    pass_condition: Passes.\n    runnable: yes\n")
	writePublicationUnit(t, root, "consumer", "none", nil)
	detail, err := freshRun(t, root, "--unit", "consumer")
	if err != nil || !strings.Contains(detail, "READY FOR PROMOTE: yes") || strings.Contains(detail, id) {
		t.Fatalf("old stable binding must not block current candidate: %v\n%s", err, detail)
	}
	if output, err := publicationPromote(t, root, "unit", "consumer"); err != nil {
		t.Fatalf("dropped binding blocked promote: %v\n%s", err, output)
	}
}

func TestCandidateGlobalRuleStalesUnitGates(t *testing.T) {
	root := createCLITestRepo(t)
	id := "g_rule_x"
	grWriteFile(t, root, specpaths.RuleStableFileRef(id), publicationRuleText(id, "global", "Use old policy."))
	writePublicationUnit(t, root, "consumer", "none", nil)
	before, err := freshRun(t, root, "--unit", "consumer")
	if err != nil || !strings.Contains(before, "READY FOR PROMOTE: yes") {
		t.Fatalf("stable baseline must be ready: %v\n%s", err, before)
	}
	assertGateStatus(t, before, "validate", "FRESH")
	assertGateStatus(t, before, "verify", "FRESH")

	grWriteFile(t, root, specpaths.RuleCandidateFileRef(id), publicationRuleText(id, "global", "Use new policy."))
	after, err := freshRun(t, root, "--unit", "consumer")
	if err != nil {
		t.Fatal(err)
	}
	assertGateStatus(t, after, "validate", "STALE")
	assertGateStatus(t, after, "verify", "STALE")
	if !strings.Contains(after, "RULE PREREQUISITES: BLOCKED") || !strings.Contains(after, "READY FOR PROMOTE: no") {
		t.Fatalf("candidate global rule must block promote and stale both gates:\n%s", after)
	}
	summary, err := freshRun(t, root, "--scope", "candidate")
	if err != nil || !strings.Contains(summary, "rules: BLOCKED") || !strings.Contains(summary, "READY: false") {
		t.Fatalf("summary must show the blocked candidate global rule: %v\n%s", err, summary)
	}
}

func TestRulePublicationEndToEndPreservesUnitGateEvidence(t *testing.T) {
	root := createCLITestRepo(t)
	id := "b_rule_http"
	grWriteFile(t, root, specpaths.RuleStableFileRef(id), publicationRuleText(id, "bound", "Use HTTPS."))
	candidate := grWriteFile(t, root, specpaths.RuleCandidateFileRef(id), publicationRuleText(id, "bound", "Reject HTTP."))
	writeRuleCache(t, root, id, []cacheFileSpec{{path: specpaths.RuleCandidateFileRef(id), hash: computeHash(candidate)}})
	writePublicationUnit(t, root, "consumer", id, []string{"rule:" + id})
	cacheDir := filepath.Join(root, "docs/specs/meta/validation/unit/consumer")
	beforeValidate, _ := os.ReadFile(filepath.Join(cacheDir, "validate_result.md"))
	beforeVerify, _ := os.ReadFile(filepath.Join(cacheDir, "verify_result.md"))
	if output, err := publicationPromote(t, root, "unit", "consumer"); err == nil {
		t.Fatalf("unit promoted before its rule:\n%s", output)
	}
	if output, err := publicationPromote(t, root, "rule", id); err != nil {
		t.Fatalf("rule promote failed: %v\n%s", err, output)
	}
	afterValidate, _ := os.ReadFile(filepath.Join(cacheDir, "validate_result.md"))
	afterVerify, _ := os.ReadFile(filepath.Join(cacheDir, "verify_result.md"))
	if !bytes.Equal(beforeValidate, afterValidate) || !bytes.Equal(beforeVerify, afterVerify) {
		t.Fatal("rule promote changed the unit's passing gate evidence")
	}
	output, err := freshRun(t, root, "--unit", "consumer")
	if err != nil || !strings.Contains(output, "READY FOR PROMOTE: yes") {
		t.Fatalf("same published content must preserve gate freshness: %v\n%s", err, output)
	}
	assertGateStatus(t, output, "validate", "FRESH")
	assertGateStatus(t, output, "verify", "FRESH")
	if output, err := publicationPromote(t, root, "unit", "consumer"); err != nil {
		t.Fatalf("unit promote failed after rule publication: %v\n%s", err, output)
	}
	if _, err := os.Stat(filepath.Join(root, specpaths.StableUnitSpecFileRef("consumer"))); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, specpaths.CandidateUnitSpecFileRef("consumer"))); !os.IsNotExist(err) {
		t.Fatalf("candidate unit was not cleaned up: %v", err)
	}
}

func TestRulePublicationEndToEndGlobalRulePreservesUnitGateEvidence(t *testing.T) {
	root := createCLITestRepo(t)
	id := "g_rule_x"
	grWriteFile(t, root, specpaths.RuleStableFileRef(id), publicationRuleText(id, "global", "Use old policy."))
	candidate := grWriteFile(t, root, specpaths.RuleCandidateFileRef(id), publicationRuleText(id, "global", "Use new policy."))
	writeRuleCache(t, root, id, []cacheFileSpec{{path: specpaths.RuleCandidateFileRef(id), hash: computeHash(candidate)}})
	writePublicationUnit(t, root, "consumer", "none", nil)
	cacheDir := filepath.Join(root, "docs/specs/meta/validation/unit/consumer")
	beforeValidate, _ := os.ReadFile(filepath.Join(cacheDir, "validate_result.md"))
	beforeVerify, _ := os.ReadFile(filepath.Join(cacheDir, "verify_result.md"))
	detail, err := freshRun(t, root, "--unit", "consumer")
	if err != nil || !strings.Contains(detail, "RULE PREREQUISITES: BLOCKED") || !strings.Contains(detail, id) {
		t.Fatalf("fresh must block on the candidate global rule: %v\n%s", err, detail)
	}
	assertGateStatus(t, detail, "validate", "FRESH")
	assertGateStatus(t, detail, "verify", "FRESH")
	if output, err := publicationPromote(t, root, "unit", "consumer"); err == nil || !strings.Contains(output, id) {
		t.Fatalf("unit promoted before its global rule:\n%s", output)
	}
	if output, err := publicationPromote(t, root, "rule", id); err != nil {
		t.Fatalf("global rule promote failed: %v\n%s", err, output)
	}
	afterValidate, _ := os.ReadFile(filepath.Join(cacheDir, "validate_result.md"))
	afterVerify, _ := os.ReadFile(filepath.Join(cacheDir, "verify_result.md"))
	if !bytes.Equal(beforeValidate, afterValidate) || !bytes.Equal(beforeVerify, afterVerify) {
		t.Fatal("global rule promote changed the unit's passing gate evidence")
	}
	output, err := freshRun(t, root, "--unit", "consumer")
	if err != nil || !strings.Contains(output, "READY FOR PROMOTE: yes") {
		t.Fatalf("same published global content must preserve gate freshness: %v\n%s", err, output)
	}
	assertGateStatus(t, output, "validate", "FRESH")
	assertGateStatus(t, output, "verify", "FRESH")
	if output, err := publicationPromote(t, root, "unit", "consumer"); err != nil {
		t.Fatalf("unit promote failed after global rule publication: %v\n%s", err, output)
	}
}

func fixtureClauseJudgments(root string, ids []string) clauses.Set {
	out := clauses.Set{}
	for _, id := range ids {
		terms, _ := clauses.Load(id, specpaths.ResolveRuleFile(root, id))
		for k, p := range terms {
			p.Result = "PASS"
			p.Evidence = "fixture"
			out[k] = p
		}
	}
	return out
}
