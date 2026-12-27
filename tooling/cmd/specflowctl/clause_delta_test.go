package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/gaterun"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validationcache"
)

const databaseTerms = `---
rule_id: g_rule_data
rule_scope: global
---
# Storage
Background.
## Clauses
clauses:
  - id: deletion
    applies_when: The unit deletes records.
    constraint: Use soft deletion.
  - id: response
    applies_when: The unit returns a token.
    constraint: Use the response field.
`

func TestClauseDeltaAndNegativeEvidence(t *testing.T) {
	root, _, _ := sharedFixture(t)
	path := grWriteFile(t, root, "docs/specs/rules/stable/g_rule_data.md", databaseTerms)
	args := []string{"--gate", "verify", "--unit", "auth", "--target", "candidate"}
	id := grPlan(t, root, args...)
	run := mustLoadRun(t, root, id)
	report := grVerifyUnitScanReport(t, root, run, "unit:auth")
	if err := sharedSubmit(t, root, id, "unit:auth", report+"Clause: g_rule_data/deletion NA contracts.js has no delete operations\n"); err == nil || !strings.Contains(err.Error(), "missing clause") {
		t.Fatalf("incomplete assessment accepted: %v", err)
	}
	if err := sharedSubmit(t, root, id, "unit:auth", report+"Clause: g_rule_data/deletion NA contracts.js has no delete operations\nClause: g_rule_data/response PASS contracts.js returns token\n"); err != nil {
		t.Fatal(err)
	}
	sharedFinish(t, root, id)
	replaceInFile(t, path, "Background.", "Editorial only.")
	replaceInFile(t, path, "Use soft deletion.", "Record a deletion timestamp.")
	if check, err := validationcache.CheckVerify(root, "auth"); err != nil || !check.Fresh {
		t.Fatalf("unrelated edit: %+v %v", check, err)
	}
	args = append(args, "--mode", "delta")
	if _, err := grPlanRaw(root, args...); err == nil || !strings.Contains(err.Error(), "cache is fresh") {
		t.Fatalf("unused requirement triggered work: %v", err)
	}
	replaceInFile(t, path, "Use the response field.", "Return a response token.")
	id = grPlan(t, root, args...)
	run = mustLoadRun(t, root, id)
	if strings.Join(run.ClauseKeys(), ",") != "g_rule_data/response" || strings.Join(run.ScanRows, ",") != "decl:rules" || len(run.Coverage) != 1 {
		t.Fatalf("wrong delta: %v %v %v %v", run.ClauseKeys(), run.ScanRows, coverageKeysOf(run), run.Notices)
	}
	sharedFinish(t, root, id)
	replaceInFile(t, path, "deletes records", "deletes or archives records")
	id = grPlan(t, root, args...)
	if keys := mustLoadRun(t, root, id).ClauseKeys(); strings.Join(keys, ",") != "g_rule_data/deletion" {
		t.Fatalf("scope change: %v", keys)
	}
	sharedFinish(t, root, id)
	replaceInFile(t, filepath.Join(root, "contracts.js"), "return {token}", "archive(token); return {token}")
	id = grPlan(t, root, args...)
	if len(mustLoadRun(t, root, id).ClauseKeys()) != 2 {
		t.Fatal("a behavior change must revisit applicability")
	}
}
func TestClauseDeltaReopensOnImplementationBodyEdit(t *testing.T) {
	root := createCLITestRepo(t)
	grWriteSpecSurface(t, root, "auth", "src", "")
	codePath := grWriteFile(t, root, "src/main.go", "package main\n\nfunc Login() string { return helper() }\nfunc helper() string { return \"v1\" }\n")
	grWriteFile(t, root, "docs/specs/rules/stable/g_rule_data.md", databaseTerms)

	id := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	run := mustLoadRun(t, root, id)
	if !stringInList(run.ScanCatalog, "decl:rules") {
		t.Fatalf("full verify plan has no decl:rules row: %v", run.ScanCatalog)
	}
	sharedFinish(t, root, id)

	replaceInFile(t, codePath, "return \"v1\"", "return \"v2\"")
	delta := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta")
	planned := mustLoadRun(t, root, delta)
	if !stringInList(planned.ScanRows, "decl:rules") {
		t.Fatalf("a function-body edit must re-run decl:rules rule compliance, got scan rows %v (notices %v)", planned.ScanRows, planned.Notices)
	}
}

func TestFocusedRecoveryAndReadOnlyPreview(t *testing.T) {
	root, _, _ := sharedFixture(t)
	args := []string{"--gate", "verify", "--target", "candidate", "--unit", "auth"}
	sharedFinish(t, root, grPlan(t, root, args...))
	key := "item:auth:auth.core"
	if _, err := gaterun.InvalidateTargeted(root, "verify", "unit", "auth", "candidate", []string{key}); err != nil {
		t.Fatal(err)
	}
	args = append(args, "--mode", "delta", "--focus", key)
	var out bytes.Buffer
	if err := runGatePlan(append([]string{"--repo-root", root, "--preview"}, args...), &out, &out); err != nil || !strings.Contains(out.String(), key) {
		t.Fatalf("preview: %v %s", err, out.String())
	}
	if runs, err := gaterun.ListRuns(root); err != nil || len(runs) > 0 {
		t.Fatalf("preview mutated runs %v %v", runs, err)
	}
	id := grPlan(t, root, args...)
	r := mustLoadRun(t, root, id)
	if len(r.Coverage) != 1 || r.Coverage[0].Key != key {
		t.Fatalf("unrelated work: %v", r.Coverage)
	}
	sharedFinish(t, root, id)
	if check, err := validationcache.CheckVerify(root, "auth"); err != nil || !check.Fresh {
		t.Fatalf("failed recovery %+v %v", check, err)
	}
}
func TestProviderChangeScopesUnitScan(t *testing.T) {
	root := createCLITestRepo(t)
	auth, _ := writeConsumerPair(t, root)
	replaceInFile(t, auth, "{invariants: [login]}", "{invariants: [login changed]}")
	id := grPlan(t, root, "--gate", "verify", "--target", "candidate", "--unit", "web", "--mode", "delta")
	run := mustLoadRun(t, root, id)
	if len(run.ScanRows) != 1 || !strings.HasPrefix(run.ScanRows[0], "decl:promise:") {
		t.Fatalf("provider change widened to whole scan: %v %v", run.ScanRows, run.Notices)
	}
}

func TestFocusCheckpointsBeforeCompleteRecovery(t *testing.T) {
	root, _, _ := sharedFixture(t)
	args := []string{"--gate", "verify", "--unit", "auth", "--target", "candidate"}
	sharedFinish(t, root, grPlan(t, root, args...))
	item := "item:auth:auth.core"
	if _, err := gaterun.InvalidateTargeted(root, "verify", "unit", "auth", "candidate", []string{item, "unit:auth"}); err != nil {
		t.Fatal(err)
	}
	args = append(args, "--mode", "delta", "--focus")
	id := grPlan(t, root, append(args, item)...)
	r := mustLoadRun(t, root, id)
	if err := sharedSubmit(t, root, id, item, grVerifyItemReport(item, r.RequiredFiles[0], "contracts.js")); err != nil {
		t.Fatal(err)
	}
	view, err := gateRunSnapshot(root, r)
	if err != nil || view.NextAction != "checkpoint" {
		t.Fatalf("unexpected focused progress %+v %v", view, err)
	}
	if check, err := validationcache.CheckVerify(root, "auth"); err != nil || check.Fresh {
		t.Fatalf("early pass %+v %v", check, err)
	}
	id = grPlan(t, root, append(args, "unit:auth")...)
	view, err = gateRunSnapshot(root, mustLoadRun(t, root, id))
	if err != nil || len(view.UncoveredKeys) != 1 || view.UncoveredKeys[0] != "unit:auth" {
		t.Fatalf("lost repair %+v %v", view, err)
	}
	sharedFinish(t, root, id)
	if check, err := validationcache.CheckVerify(root, "auth"); err != nil || !check.Fresh {
		t.Fatalf("unrecovered %+v %v", check, err)
	}
}

func TestValidateClauseDeltaAndFocusedRepair(t *testing.T) {
	root := createValidateRepo(t)
	grWriteSpec(t, root, "auth")
	spec := "docs/specs/units/candidate/unit_auth.md"
	path := grWriteFile(t, root, "docs/specs/rules/stable/g_rule_data.md", databaseTerms)
	args := []string{"--gate", "validate", "--unit", "auth", "--target", "candidate"}
	id := grPlan(t, root, args...)
	grSubmitValidateSessions(t, root, id, spec)
	grFinalizeOK(t, root, id, "--result", "pass")
	replaceInFile(t, path, "Use soft deletion.", "Use tombstones.")
	args = append(args, "--mode", "delta")
	id = grPlan(t, root, args...)
	r := mustLoadRun(t, root, id)
	if strings.Join(r.ClauseKeys(), ",") != "g_rule_data/deletion" || len(r.Coverage) != 1 || r.Coverage[0].Key != "external" {
		t.Fatalf("unexpected validate work %+v %+v %+v", r.ClauseKeys(), coverageKeysOf(r), r.Notices)
	}
	grSubmitPlannedValidateSessions(t, root, id, spec)
	grFinalizeOK(t, root, id, "--result", "pass")
	if _, err := gaterun.InvalidateTargeted(root, "validate", "unit", "auth", "candidate", []string{"8"}); err != nil {
		t.Fatal(err)
	}
	id = grPlan(t, root, append(args, "--focus", "8")...)
	r = mustLoadRun(t, root, id)
	if len(r.ClauseKeys()) != 2 || len(r.Coverage) != 1 {
		t.Fatalf("unexpected focused review: %v %v", r.ClauseKeys(), coverageKeysOf(r))
	}
	grSubmitPlannedValidateSessions(t, root, id, spec)
	grFinalizeOK(t, root, id, "--result", "pass")
	if c, err := validationcache.CheckValidate(root, "auth"); err != nil || !c.Fresh {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestFocusedContradictionCannotLeaveFreshPass(t *testing.T) {
	root, _, _ := sharedFixture(t)
	args := []string{"--gate", "verify", "--unit", "auth", "--target", "candidate"}
	sharedFinish(t, root, grPlan(t, root, args...))
	key := "item:auth:auth.core"
	id := grPlan(t, root, append(args, "--mode", "delta", "--focus", key)...)
	r := mustLoadRun(t, root, id)
	if err := sharedSubmit(t, root, id, key, grVerifyMismatchReport(key, r.RequiredFiles[0], "contracts.js", "P1")); err != nil {
		t.Fatal(err)
	}
	c, err := validationcache.CheckVerify(root, "auth")
	if err != nil || c.Fresh || !strings.Contains(c.Reason, key) {
		t.Fatalf("contradicted cache %+v %v", c, err)
	}
}

func TestClauseImpactAndFullReassessment(t *testing.T) {
	root, _, _ := sharedFixture(t)
	path := grWriteFile(t, root, "docs/specs/rules/stable/g_rule_data.md", databaseTerms)
	args := []string{"--gate", "verify", "--unit", "auth", "--target", "candidate"}
	sharedFinish(t, root, grPlan(t, root, args...))
	replaceInFile(t, path, "Use soft deletion.", "Archive records.")
	var out bytes.Buffer
	if err := runConsumers([]string{"--rule", "g_rule_data", "--impact", "--repo-root", root}, &out, &out); err != nil || !strings.Contains(out.String(), "verify@auth: g_rule_data/deletion\n") {
		t.Fatalf("impact: %s %v", out.String(), err)
	}
	id := grPlan(t, root, args...)
	r := mustLoadRun(t, root, id)
	if len(r.ClauseKeys()) != 2 {
		t.Fatalf("full verify skipped an unchanged clause: %v", r.ClauseKeys())
	}
	sharedFinish(t, root, id)
}

func TestSupplementalRuleRemainsReferenceOnly(t *testing.T) {
	for _, suppliedAtPlan := range []bool{false, true} {
		root, _, _ := sharedFixture(t)
		path := grWriteFile(t, root, "docs/specs/rules/candidate/b_rule_extra.md", strings.NewReplacer("g_rule_data", "b_rule_extra", "global", "bound").Replace(databaseTerms))
		args := []string{"--gate", "verify", "--unit", "auth", "--target", "candidate"}
		if suppliedAtPlan {
			args = append(args, "--inputs-file", grInputsManifest(t, "rule:b_rule_extra"))
		}
		id := grPlan(t, root, args...)
		if !suppliedAtPlan {
			var out bytes.Buffer
			if err := runGateExtend([]string{"--repo-root", root, "--run", id, "--paths", "rule:b_rule_extra"}, &out, &out); err != nil {
				t.Fatal(err)
			}
		}
		run := mustLoadRun(t, root, id)
		if len(run.Clauses) != 0 || stringInList(run.ScanCatalog, "decl:rules") {
			t.Fatalf("supplemental rule entered formal coverage: %v %v", run.Clauses, run.ScanCatalog)
		}
		if _, ok := run.SnapshotRef(root, "rule:b_rule_extra"); !ok {
			t.Fatal("supplemental rule is not readable")
		}
		sharedFinish(t, root, id)
		replaceInFile(t, path, "Use soft deletion.", "Hard deletion only.")
		if c, err := checkUnitVerifyCoverage(freshDerivation(t, root), root, "auth", "candidate"); err != nil || !c.Fresh {
			t.Fatalf("reference-only change: %+v %v", c, err)
		}
		// An explicit binding, unlike a temporary extra input, adds obligations.
		replaceInFile(t, filepath.Join(root, "docs/specs/units/candidate/unit_auth.md"), "rule_refs: none", "rule_refs: b_rule_extra")
		id = grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta")
		run = mustLoadRun(t, root, id)
		if len(run.ClauseKeys()) != 2 || !stringInList(run.ScanCatalog, "decl:rules") {
			t.Fatalf("missing bound clauses: %v %v", run.ClauseKeys(), run.ScanCatalog)
		}
		sharedFinish(t, root, id)
		replaceInFile(t, path, "Hard deletion only.", "Record deletion.")
		if c, err := validationcache.CheckVerify(root, "auth"); err != nil || c.Fresh {
			t.Fatalf("changed formal rule: %+v %v", c, err)
		}
	}
}

func TestValidateManifestRuleRemainsReferenceOnly(t *testing.T) {
	root := createValidateRepo(t)
	grWriteSpec(t, root, "auth")
	spec := "docs/specs/units/candidate/unit_auth.md"
	path := grWriteFile(t, root, "docs/specs/rules/candidate/b_rule_extra.md", strings.NewReplacer("g_rule_data", "b_rule_extra", "global", "bound").Replace(databaseTerms))
	id := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--inputs-file", grInputsManifest(t, "rule:b_rule_extra"))
	run := mustLoadRun(t, root, id)
	if len(run.Clauses) != 0 {
		t.Fatalf("supplemental rule created clauses: %v", run.Clauses)
	}
	for _, obj := range run.ValidateObjects {
		if stringInList(obj.Reads, "rule:b_rule_extra") || strings.Contains(obj.ID, "b_rule_extra") {
			t.Fatalf("supplemental rule created a formal object: %+v", obj)
		}
	}
	if _, ok := run.SnapshotRef(root, "rule:b_rule_extra"); !ok {
		t.Fatal("supplemental rule is not readable")
	}
	grSubmitValidateSessions(t, root, id, spec)
	grFinalizeOK(t, root, id)
	replaceInFile(t, path, "Use soft deletion.", "Use tombstones.")
	if c, err := validationcache.CheckValidate(root, "auth"); err != nil || !c.Fresh {
		t.Fatalf("reference-only change: %+v %v", c, err)
	}
}

func TestExtendRulesAfterClauseSessionAccepted(t *testing.T) {
	root := createValidateRepo(t)
	grWriteSpec(t, root, "auth")
	grWriteFile(t, root, "docs/specs/rules/stable/g_rule_data.md", databaseTerms)
	id := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	spec := "docs/specs/units/candidate/unit_auth.md"
	grSubmitOK(t, root, id, "external", grDependenciesReport(map[string][]string{
		"6": {spec + ": Acceptance Items"}, "7": {spec + ": Description"}, "8": {spec + ": Description"},
	}))
	grWriteFile(t, root, "docs/specs/rules/candidate/b_rule_extra.md", strings.NewReplacer("g_rule_data", "b_rule_extra", "global", "bound").Replace(databaseTerms))
	var out bytes.Buffer
	if err := runGateExtend([]string{"--repo-root", root, "--run", id, "--paths", "rule:g_rule_data,rule:b_rule_extra"}, &out, &out); err != nil {
		t.Fatal(err)
	}
	run := mustLoadRun(t, root, id)
	if len(run.Clauses) != 2 {
		t.Fatalf("coverage changed: %v", run.Clauses)
	}
	states, err := gaterun.LoadSessionStates(root, run)
	if err != nil {
		t.Fatal(err)
	}
	covered, _, err := gaterun.CoverageProgress(run, states)
	if err != nil || covered["external"] == "" {
		t.Fatalf("lost accepted external review: %v %v", covered, err)
	}
	grSubmitOK(t, root, id, "document", grValidateReport([]string{"1", gaterun.ConsistencyCheck}, map[string][]string{"1": {spec + ": frontmatter"}, gaterun.ConsistencyCheck: {spec + ": all"}}))
	grSubmitOK(t, root, id, "design", grValidateReport([]string{"2", "3", "4"}, map[string][]string{"2": {spec + ": Description"}, "3": {spec + ": Acceptance Items"}, "4": {spec + ": Description"}}))
	grSubmitOK(t, root, id, "acceptance", grValidateReport([]string{"5"}, map[string][]string{"5": {spec + ": Acceptance Items"}}))
	grFinalizeOK(t, root, id)

	verifyRoot, _, _ := sharedFixture(t)
	grWriteFile(t, verifyRoot, "docs/specs/rules/stable/g_rule_data.md", databaseTerms)
	vid := grPlan(t, verifyRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	if err := sharedSubmit(t, verifyRoot, vid, "unit:auth", grVerifyUnitScanReport(t, verifyRoot, mustLoadRun(t, verifyRoot, vid), "unit:auth")); err != nil {
		t.Fatal(err)
	}
	grWriteFile(t, verifyRoot, "extra.js", "export const a=1;")
	grWriteFile(t, verifyRoot, "docs/specs/rules/candidate/b_rule_extra.md", strings.NewReplacer("g_rule_data", "b_rule_extra", "global", "bound").Replace(databaseTerms))
	if err := runGateExtend([]string{"--repo-root", verifyRoot, "--run", vid, "--paths", "rule:g_rule_data,extra.js,rule:b_rule_extra"}, &out, &out); err != nil {
		t.Fatal(err)
	}
	r := mustLoadRun(t, verifyRoot, vid)
	if len(r.Clauses) != 2 {
		t.Fatalf("coverage changed: %v", r.Clauses)
	}
	if _, ok := r.SnapshotRef(verifyRoot, "extra.js"); !ok {
		t.Fatal("normal evidence was rejected")
	}
	sharedFinish(t, verifyRoot, vid)
	replaceInFile(t, filepath.Join(verifyRoot, "docs/specs/rules/stable/g_rule_data.md"), "Use the response field.", "Return a response token.")
	vid = grPlan(t, verifyRoot, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta")
	if err := runGateExtend([]string{"--repo-root", verifyRoot, "--run", vid, "--paths", "rule:g_rule_data,rule:b_rule_extra,extra.js"}, &out, &out); err != nil {
		t.Fatal(err)
	}
	r = mustLoadRun(t, verifyRoot, vid)
	if len(r.ClauseKeys()) != 1 || r.ClauseKeys()[0] != "g_rule_data/response" {
		t.Fatalf("delta coverage changed: %v", r.ClauseKeys())
	}
	sharedFinish(t, verifyRoot, vid)
}

func impactOutput(t *testing.T, root, rule string, extra ...string) string {
	t.Helper()
	var out bytes.Buffer
	args := append([]string{"--rule", rule, "--impact", "--repo-root", root}, extra...)
	if err := runConsumers(args, &out, &out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestConsumersImpactCandidateGlobalRule(t *testing.T) {
	root, _, _ := sharedFixture(t)
	args := []string{"--gate", "verify", "--unit", "auth", "--target", "candidate"}
	sharedFinish(t, root, grPlan(t, root, args...))
	grWriteFile(t, root, "docs/specs/rules/candidate/g_rule_data.md", databaseTerms)
	first := impactOutput(t, root, "g_rule_data")
	if !strings.Contains(first, "preview") || !strings.Contains(first, "candidate layer") || !strings.Contains(first, "verify@auth: g_rule_data/deletion") {
		t.Fatal(first)
	}
	if c, err := validationcache.CheckVerify(root, "auth"); err != nil || !c.Fresh {
		t.Fatalf("draft changed active gate: %+v %v", c, err)
	}
	grWriteFile(t, root, "docs/specs/rules/stable/g_rule_data.md", databaseTerms)
	sharedFinish(t, root, grPlan(t, root, args...))
	replaceInFile(t, filepath.Join(root, "docs/specs/rules/candidate/g_rule_data.md"), "Use soft deletion.", "Hard deletion only.")
	active := impactOutput(t, root, "g_rule_data")
	if !strings.Contains(active, "Active rule impact") || !strings.Contains(active, "stable layer") || strings.Contains(active, "verify@auth:") {
		t.Fatal(active)
	}
	preview := impactOutput(t, root, "g_rule_data", "--layer", "candidate")
	if !strings.Contains(preview, "preview") || !strings.Contains(preview, "verify@auth: g_rule_data/deletion") {
		t.Fatal(preview)
	}
}

func TestConsumersImpactUsesCompleteVerifyCoverage(t *testing.T) {
	root, _, _ := sharedFixture(t)
	grWriteSpecSurface(t, root, "auth", "src", "")
	grWriteFile(t, root, "src/old.js", "export const a=1;")
	grWriteFile(t, root, "docs/specs/rules/stable/g_rule_data.md", databaseTerms)
	id := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate")
	run := mustLoadRun(t, root, id)
	if err := sharedSubmit(t, root, id, "item:auth:auth.core", grVerifyItemReport("item:auth:auth.core", run.RequiredFiles[0], "src/old.js")); err != nil {
		t.Fatal(err)
	}
	sharedFinish(t, root, id)
	if before := impactOutput(t, root, "g_rule_data"); strings.Contains(before, "verify@auth:") {
		t.Fatal(before)
	}
	grWriteFile(t, root, "src/delete.js", "export function remove(db){db.delete(1)};")
	after := impactOutput(t, root, "g_rule_data")
	if !strings.Contains(after, "verify@auth: unconfirmed:") || !strings.Contains(after, "src/delete.js") {
		t.Fatal(after)
	}
}
