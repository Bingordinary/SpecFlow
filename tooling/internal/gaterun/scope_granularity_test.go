package gaterun

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/judgments"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validationcache"
)

func writeGoAnchorUnit(t *testing.T, root string) string {
	t.Helper()
	specPath := "docs/specs/units/candidate/unit_auth.md"
	writeFile(t, root, specPath, `---
id: auth
rule_refs: none
---

# auth

## Design Narrative
### Narrative
Narrative behavior.

## Promises

promises:
  - id: auth.core
    summary: Core contract.
    source: [Narrative]
    contract: {invariants: [core]}

## Acceptance Items

acceptance_item_set:
  - id: auth.core
    promise: auth.core
    source: [Narrative]
    description: Given X, When Y, Then Z.
    verification_type: testable
    verification_surface: api
    implementation_surface: src/auth.go
    verification_method: test.
    pass_condition: Passes.
    runnable: yes
`)
	writeFile(t, root, "src/auth.go", "package auth\n\nfunc Login() string {\n\treturn \"old\"\n}\n\nfunc Logout() {}\n")
	return specPath
}

func TestDeltaRuleRefsEditRerunsItemAffects(t *testing.T) {
	repoRoot := newValidateRepo(t)
	writeRule(t, repoRoot, "candidate", "b_rule_x")
	writeUnit(t, repoRoot, "candidate", "auth", "none", "none", "src", "")
	specEntry := evidenceEntryWithChecks(t, repoRoot, "docs/specs/units/candidate/unit_auth.md", mainCheckMarkers())
	ruleEntry := evidenceEntryWithChecks(t, repoRoot, "rule:b_rule_x", nil)
	writeValidateBaseline(t, repoRoot, []validationcache.FileEntry{specEntry, ruleEntry}, "pass", false, "full")

	specPath := "docs/specs/units/candidate/unit_auth.md"
	original, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(specPath)))
	if err != nil {
		t.Fatal(err)
	}
	updated := strings.Replace(string(original), "rule_refs: none", "rule_refs: b_rule_x", 1)
	if updated == string(original) {
		t.Fatal("rule_refs edit did not apply")
	}
	writeFile(t, repoRoot, specPath, updated)

	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !containsRerunObject(run, "item:auth.core:affects") {
		t.Fatalf("a frontmatter rule_refs edit must re-run item:affects Check 6; rerun=%v mode=%s", run.RerunObjects, run.Mode)
	}
}

func TestDeltaPromiseContractChangeRerunsContradictionCluster(t *testing.T) {
	repoRoot := newRepo(t)
	specPath := writeUnitItemsSpecPadded(t, repoRoot, "auth.core", "auth.aux")
	specEntry := evidenceEntryWithChecks(t, repoRoot, "docs/specs/units/candidate/unit_auth.md", mainCheckMarkers())
	writeValidateBaseline(t, repoRoot, []validationcache.FileEntry{specEntry}, "pass", false, "full")

	original, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	updated := strings.Replace(string(original), "contract: {invariants: [core]}", "contract: {invariants: [core, changed]}", 1)
	if updated == string(original) {
		t.Fatal("promise contract edit did not apply")
	}
	if err := os.WriteFile(specPath, []byte(updated), 0644); err != nil {
		t.Fatal(err)
	}

	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, object := range run.ValidateObjects {
		if strings.HasPrefix(object.ID, "contradiction:cluster:") && containsRerunObject(run, object.ID) {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("a promise contract edit must re-run its contradiction cluster; rerun=%v mode=%s coverage=%v notices=%v", run.RerunObjects, run.Mode, coverageKeysOf(run), run.Notices)
	}
}

func TestVerifyItemCodeBasisPinsOnlyDeclaredSymbols(t *testing.T) {
	root := newRepo(t)
	writeGoAnchorUnit(t, root)
	run, err := Plan(root, GateVerify, TargetKindUnit, "auth", TargetCandidate, ModeFull, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var item CoverageKey
	for _, ck := range run.Coverage {
		if ck.Kind == SessionKindItem {
			item = ck
			break
		}
	}
	if item.Key == "" {
		t.Fatalf("missing item key: %+v", run.Coverage)
	}
	result := SessionResult{Kind: item.Kind, Verdicts: map[string]string{item.Key: "ALIGNED"}, CodeBasis: map[string][]string{item.Key: {"src/auth.go#Login"}}}
	ref, err := SaveJudgment(root, run, item, &result, "fixture", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	record, err := judgments.Load(root, ref)
	if err != nil {
		t.Fatal(err)
	}
	foundSymbol := false
	for _, dep := range record.Dependencies {
		for _, d := range dep.Deps {
			if strings.HasPrefix(d, "region:code_symbol:Login:") {
				foundSymbol = true
			}
		}
	}
	if !foundSymbol {
		t.Fatalf("item record does not pin its declared code symbol: %+v", record.Dependencies)
	}
	if err := judgments.Check(root, ref, TargetCandidate); err != nil {
		t.Fatalf("fresh item record rejected: %v", err)
	}
	// An unrelated function edit carries; editing the declared symbol reopens.
	writeFile(t, root, "src/auth.go", "package auth\n\nfunc Login() string {\n\treturn \"old\"\n}\n\nfunc Logout() { println(\"bye\") }\n")
	if err := judgments.Check(root, ref, TargetCandidate); err != nil {
		t.Fatalf("unrelated function edit must not invalidate the item: %v", err)
	}
	writeFile(t, root, "src/auth.go", "package auth\n\nfunc Login() string {\n\treturn \"new\"\n}\n\nfunc Logout() {}\n")
	if err := judgments.Check(root, ref, TargetCandidate); err == nil {
		t.Fatal("editing the declared code symbol must invalidate the item")
	}
}

func TestVerifyArchitecturePinsStructuralSurface(t *testing.T) {
	root := newRepo(t)
	writeGoAnchorUnit(t, root)
	run, err := Plan(root, GateVerify, TargetKindUnit, "auth", TargetCandidate, ModeFull, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var arch CoverageKey
	for _, ck := range run.Coverage {
		if ck.Kind == SessionKindArchitecture {
			arch = ck
			break
		}
	}
	if arch.Key == "" {
		t.Fatalf("missing architecture key: %+v", run.Coverage)
	}
	result := SessionResult{Kind: arch.Kind, Verdicts: map[string]string{arch.Key: "acceptable"}, SpecBasis: map[string][]string{arch.Key: {"Narrative"}}}
	ref, err := SaveJudgment(root, run, arch, &result, "fixture", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	record, err := judgments.Load(root, ref)
	if err != nil {
		t.Fatal(err)
	}
	foundStructure := false
	for _, dep := range record.Dependencies {
		for _, d := range dep.Deps {
			if strings.HasPrefix(d, "region:code_structure:") {
				foundStructure = true
			}
		}
	}
	if !foundStructure {
		t.Fatalf("architecture record does not pin code structure: %+v", record.Dependencies)
	}
	// A function-body edit keeps the architecture structure valid; a new
	// declaration changes the structural surface.
	writeFile(t, root, "src/auth.go", "package auth\n\nfunc Login() string {\n\treturn \"changed\"\n}\n\nfunc Logout() {}\n")
	if err := judgments.Check(root, ref, TargetCandidate); err != nil {
		t.Fatalf("function-body edit must not invalidate architecture: %v", err)
	}
	writeFile(t, root, "src/auth.go", "package auth\n\nfunc Login() string {\n\treturn \"changed\"\n}\n\nfunc Logout() {}\n\nfunc Session() {}\n")
	if err := judgments.Check(root, ref, TargetCandidate); err == nil {
		t.Fatal("a new declaration must invalidate the architecture structure pin")
	}
}

func TestVerifyItemCodeBasisPinsTransitiveCallClosure(t *testing.T) {
	root := newRepo(t)
	specPath := "docs/specs/units/candidate/unit_auth.md"
	writeFile(t, root, specPath, `---
id: auth
rule_refs: none
---

# auth

## Design Narrative
### Narrative
Narrative behavior.

## Promises

promises:
  - id: auth.core
    summary: Core contract.
    source: [Narrative]
    contract: {invariants: [core]}

## Acceptance Items

acceptance_item_set:
  - id: auth.core
    promise: auth.core
    source: [Narrative]
    description: Given X, When Y, Then Z.
    verification_type: testable
    verification_surface: api
    implementation_surface: src
    verification_method: test.
    pass_condition: Passes.
    runnable: yes
`)
	writeFile(t, root, "src/auth.go", "package auth\n\nfunc Login() string { return helper() }\n\nfunc Unrelated() {}\n")
	writeFile(t, root, "src/helper.go", "package auth\n\nfunc helper() string { return \"v1\" }\n")
	run, err := Plan(root, GateVerify, TargetKindUnit, "auth", TargetCandidate, ModeFull, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var item CoverageKey
	for _, ck := range run.Coverage {
		if ck.Kind == SessionKindItem {
			item = ck
			break
		}
	}
	if item.Key == "" {
		t.Fatalf("missing item key: %+v", run.Coverage)
	}
	result := SessionResult{Kind: item.Kind, Verdicts: map[string]string{item.Key: "ALIGNED"}, CodeBasis: map[string][]string{item.Key: {"src/auth.go#Login"}}}
	ref, err := SaveJudgment(root, run, item, &result, "fixture", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	record, err := judgments.Load(root, ref)
	if err != nil {
		t.Fatal(err)
	}
	foundHelper := false
	for _, dep := range record.Dependencies {
		for _, d := range dep.Deps {
			if strings.HasPrefix(d, "region:code_symbol:helper:") {
				foundHelper = true
			}
		}
	}
	if !foundHelper {
		t.Fatalf("item record does not pin its transitive helper dependency: %+v", record.Dependencies)
	}
	writeFile(t, root, "src/auth.go", "package auth\n\nfunc Login() string { return helper() }\n\nfunc Unrelated() { println(\"x\") }\n")
	if err := judgments.Check(root, ref, TargetCandidate); err != nil {
		t.Fatalf("editing an unrelated function must keep the item valid: %v", err)
	}
	writeFile(t, root, "src/helper.go", "package auth\n\nfunc helper() string { return \"v2\" }\n")
	if err := judgments.Check(root, ref, TargetCandidate); err == nil {
		t.Fatal("editing a called helper must invalidate the item")
	}
}

func TestVerifyItemCodeBasisRecordIdentityDeterministic(t *testing.T) {
	root := newRepo(t)
	specPath := "docs/specs/units/candidate/unit_auth.md"
	writeFile(t, root, specPath, `---
id: auth
rule_refs: none
---

# auth

## Design Narrative
### Narrative
Narrative behavior.

## Promises

promises:
  - id: auth.core
    summary: Core contract.
    source: [Narrative]
    contract: {invariants: [core]}

## Acceptance Items

acceptance_item_set:
  - id: auth.core
    promise: auth.core
    source: [Narrative]
    description: Given X, When Y, Then Z.
    verification_type: testable
    verification_surface: api
    implementation_surface: src
    verification_method: test.
    pass_condition: Passes.
    runnable: yes
`)
	writeFile(t, root, "src/auth.go", "package auth\n\nfunc Login() string { return helper() + label() }\n")
	writeFile(t, root, "src/helper.go", "package auth\n\nfunc helper() string { return \"x\" }\n")
	writeFile(t, root, "src/label.go", "package auth\n\nfunc label() string { return \"y\" }\n")
	run, err := Plan(root, GateVerify, TargetKindUnit, "auth", TargetCandidate, ModeFull, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var item CoverageKey
	for _, ck := range run.Coverage {
		if ck.Kind == SessionKindItem {
			item = ck
			break
		}
	}
	if item.Key == "" {
		t.Fatalf("missing item key: %+v", run.Coverage)
	}
	result := SessionResult{Kind: item.Kind, Verdicts: map[string]string{item.Key: "ALIGNED"}, CodeBasis: map[string][]string{item.Key: {"src/auth.go#Login"}}}
	var firstID string
	for i := 0; i < 25; i++ {
		ref, err := emitJudgmentRecordWith(root, run, item, &result, "fixture", nil, nil, nil, func(record judgments.Record) (judgments.Reference, error) {
			prepared, err := judgments.Prepare(root, record)
			if err != nil {
				return judgments.Reference{}, err
			}
			return prepared.Reference, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			firstID = ref.ID
			continue
		}
		if ref.ID != firstID {
			t.Fatalf("same item judgment produced different record identities: %s vs %s", firstID, ref.ID)
		}
	}
}

func TestDeltaProseOnlyResidueEditRerunsGlobalGraph(t *testing.T) {
	repoRoot := writeEvidenceScopeRepo(t)
	writeEvidenceScopeBaseline(t, repoRoot)
	specPath := filepath.Join(repoRoot, "docs/specs/units/candidate/unit_auth.md")
	data, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	updated := string(data) + "\nThis trailing paragraph follows the acceptance item set.\n"
	if err := os.WriteFile(specPath, []byte(updated), 0644); err != nil {
		t.Fatal(err)
	}
	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !containsRerunObject(run, "global:graph") {
		t.Fatalf("a prose-only region edit must re-run global:graph; rerun=%v", run.RerunObjects)
	}
}

func TestDeltaNarrativeOnlyEditRerunsContradictionCluster(t *testing.T) {
	repoRoot := newRepo(t)
	writeFile(t, repoRoot, "src/main.go", "package main\n")
	var narrative strings.Builder
	for i := 0; i < 300; i++ {
		fmt.Fprintf(&narrative, "Line %d describes alpha%d beta%d gamma%d delta%d with token %x and condition %d.\n", i, i*17, i*31, i*47, i*61, i*2654435761, i*97)
	}
	spec := "---\nid: auth\nrule_refs: none\n---\n\n# auth\n\n## Design Narrative\n### Login flow\n\nThe login behavior. timeout 5s.\n" + narrative.String() + "\n## Promises\n\npromises:\n  - id: auth.core\n    summary: Core contract.\n    source: [Login flow]\n    contract: {invariants: [core]}\n\n## Acceptance Items\n\nacceptance_item_set:\n  - id: AUTH-1\n    promise: auth.core\n    source: [Login flow]\n    description: Given a caller, When login runs, Then it is accepted within 5s.\n    verification_type: testable\n    verification_surface: api\n    implementation_surface: src/main.go\n    verification_method: test\n    pass_condition: Passes.\n    runnable: yes\n  - id: AUTH-2\n    promise: auth.core\n    source: [Login flow]\n    description: Given a caller, When logout runs, Then it is accepted within 5s.\n    verification_type: testable\n    verification_surface: api\n    implementation_surface: src/main.go\n    verification_method: test\n    pass_condition: Passes.\n    runnable: yes\n"
	specRel := "docs/specs/units/candidate/unit_auth.md"
	specPath := filepath.Join(repoRoot, filepath.FromSlash(specRel))
	writeFile(t, repoRoot, specRel, spec)
	entry := evidenceEntryWithChecks(t, repoRoot, specRel, mainCheckMarkers())
	writeValidateBaseline(t, repoRoot, []validationcache.FileEntry{entry}, "pass", false, "full")
	data, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	updated := strings.Replace(string(data), "The login behavior. timeout 5s.", "The login behavior. timeout 30s.", 1)
	if updated == string(data) {
		t.Fatal("narrative fixture edit did not apply")
	}
	if err := os.WriteFile(specPath, []byte(updated), 0644); err != nil {
		t.Fatal(err)
	}
	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	clusterFound := false
	for _, object := range run.ValidateObjects {
		if !strings.HasPrefix(object.ID, "contradiction:cluster:") {
			continue
		}
		clusterFound = true
		if !containsRerunObject(run, object.ID) {
			t.Fatalf("a Design Narrative edit must re-run contradiction cluster %s; reads=%v rerun=%v", object.ID, object.Reads, run.RerunObjects)
		}
	}
	if !clusterFound {
		t.Fatalf("fixture produced no contradiction cluster: %+v", run.ValidateObjects)
	}
}

func TestDeltaSpecStructureChangeRerunsEvidenceStructureObjects(t *testing.T) {
	repoRoot := writeEvidenceScopeRepo(t)
	writeEvidenceScopeBaseline(t, repoRoot)

	specPath := "docs/specs/units/candidate/unit_auth.md"
	updated := strings.Replace(evidenceScopeSpec, "    runnable: yes\n", "    runnable: yes\n  - id: AUTH-3\n    promise: auth.core\n    source: [Login flow]\n    description: Given a caller, When ping runs, Then it is accepted.\n    verification_type: testable\n    verification_surface: api\n    implementation_surface: src\n    verification_method: test\n    pass_condition: Passes.\n    runnable: yes\n", 1)
	if updated == evidenceScopeSpec {
		t.Fatal("fixture edit did not apply")
	}
	writeFile(t, repoRoot, specPath, updated)

	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"evidence:unit_auth:structure", "evidence:unit_auth:clarity", "global:graph"} {
		if !containsRerunObject(run, id) {
			t.Fatalf("%s must re-run after a spec structural change; rerun=%v", id, run.RerunObjects)
		}
	}
}

func TestDeltaAffectsEvidenceFilesChangeRerunsItemAffects(t *testing.T) {
	repoRoot := newRepo(t)
	writeFile(t, repoRoot, "src/main.go", "package main\n")
	writeFile(t, repoRoot, "docs/a.md", "a\n")
	writeFile(t, repoRoot, "docs/b.md", "b\n")
	spec := `---
id: auth
rule_refs: none
---

# auth

## Design Narrative
### Flow

Behavior.

## Promises

promises:
  - id: auth.core
    summary: Core contract.
    source: [Flow]
    contract: {invariants: [core]}

## Acceptance Items

acceptance_item_set:
  - id: AUTH-1
    promise: auth.core
    source: [Flow]
    description: Given a caller, When login runs, Then it is accepted.
    verification_type: testable
    verification_surface: api
    implementation_surface: src
    affects:
      evidence_files: [docs/a.md]
    verification_method: test
    pass_condition: Passes.
    runnable: yes
`
	specPath := "docs/specs/units/candidate/unit_auth.md"
	writeFile(t, repoRoot, specPath, spec)
	writeValidateBaseline(t, repoRoot, []validationcache.FileEntry{
		evidenceEntryWithChecks(t, repoRoot, specPath, mainCheckMarkers()),
	}, "pass", false, "full")

	updated := strings.Replace(spec, "evidence_files: [docs/a.md]", "evidence_files: [docs/b.md]", 1)
	if updated == spec {
		t.Fatal("fixture edit did not apply")
	}
	writeFile(t, repoRoot, specPath, updated)

	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !containsRerunObject(run, "item:AUTH-1:affects") {
		t.Fatalf("item:AUTH-1:affects must re-run after affects.evidence_files changed; rerun=%v", run.RerunObjects)
	}
}

func TestDeltaImplementationSurfaceChangeRerunsItemAffects(t *testing.T) {
	repoRoot := newRepo(t)
	specPath := writeUnitItemsSpecPadded(t, repoRoot,
		"auth.core", "auth.aux", "auth.third", "auth.fourth", "auth.fifth",
		"auth.sixth", "auth.seventh", "auth.eighth", "auth.ninth", "auth.tenth")
	specEntry := evidenceEntryWithChecks(t, repoRoot, "docs/specs/units/candidate/unit_auth.md", mainCheckMarkers())
	writeValidateBaseline(t, repoRoot, []validationcache.FileEntry{specEntry}, "pass", false, "full")
	writeFile(t, repoRoot, "src2/auth.go", "package auth\n")
	data, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	updated := strings.Replace(string(data), "implementation_surface: src", "implementation_surface: src2", 1)
	if updated == string(data) {
		t.Fatal("implementation_surface edit did not apply")
	}
	if err := os.WriteFile(specPath, []byte(updated), 0644); err != nil {
		t.Fatal(err)
	}
	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !containsRerunObject(run, "item:auth.core:affects") {
		t.Fatalf("item:auth.core:affects must re-run after implementation_surface changed; mode=%s rerun=%v carried=%v", run.Mode, run.RerunObjects, run.CarriedKeys)
	}
}

func TestDeltaImplementationSurfaceChangeRerunsSurfaceAssociations(t *testing.T) {
	repoRoot := newRepo(t)
	writeFile(t, repoRoot, "src/a.go", "package a\n")
	writeFile(t, repoRoot, "src/b.go", "package b\n")
	spec := `---
id: auth
rule_refs: none
---

# auth

## Design Narrative
### Flow

Behavior.

## Promises

promises:
  - id: auth.core
    summary: Core contract.
    source: [Flow]
    contract: {invariants: [core]}

## Acceptance Items

acceptance_item_set:
  - id: AUTH-1
    promise: auth.core
    source: [Flow]
    description: Given a caller, When login runs, Then it is accepted.
    verification_type: testable
    verification_surface: api
    implementation_surface: src/a.go
    verification_method: test
    pass_condition: Passes.
    runnable: yes
`
	specPath := "docs/specs/units/candidate/unit_auth.md"
	writeFile(t, repoRoot, specPath, spec)
	writeValidateBaseline(t, repoRoot, []validationcache.FileEntry{
		evidenceEntryWithChecks(t, repoRoot, specPath, mainCheckMarkers()),
	}, "pass", false, "full")

	updated := strings.Replace(spec, "implementation_surface: src/a.go", "implementation_surface: src/b.go", 1)
	if updated == spec {
		t.Fatal("fixture edit did not apply")
	}
	writeFile(t, repoRoot, specPath, updated)

	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !containsRerunObject(run, "global:surface-associations") {
		t.Fatalf("global:surface-associations must re-run after implementation_surface changed; rerun=%v", run.RerunObjects)
	}
}

func TestVerifyItemCodeBasisClosureSnapshotFailureFailsClosed(t *testing.T) {
	root := newRepo(t)
	specPath := "docs/specs/units/candidate/unit_auth.md"
	writeFile(t, root, specPath, `---
id: auth
rule_refs: none
---

# auth

## Design Narrative
### Narrative
Narrative behavior.

## Promises

promises:
  - id: auth.core
    summary: Core contract.
    source: [Narrative]
    contract: {invariants: [core]}

## Acceptance Items

acceptance_item_set:
  - id: auth.core
    promise: auth.core
    source: [Narrative]
    description: Given X, When Y, Then Z.
    verification_type: testable
    verification_surface: api
    implementation_surface: src/auth.go
    verification_method: test.
    pass_condition: Passes.
    runnable: yes
  - id: auth.helper
    promise: auth.core
    source: [Narrative]
    description: Given X, When helper runs, Then it returns a value.
    verification_type: testable
    verification_surface: api
    implementation_surface: src/helper.go
    verification_method: test.
    pass_condition: Passes.
    runnable: yes
`)
	writeFile(t, root, "src/auth.go", "package auth\n\nfunc Login() string { return helper() }\n")
	writeFile(t, root, "src/helper.go", "package auth\n\nfunc helper() string { return \"v1\" }\n")
	run, err := Plan(root, GateVerify, TargetKindUnit, "auth", TargetCandidate, ModeFull, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var item CoverageKey
	for _, ck := range run.Coverage {
		if ck.Key == "item:auth:auth.core" {
			item = ck
			break
		}
	}
	if item.Key == "" {
		t.Fatalf("missing item key: %+v", run.Coverage)
	}
	// The helper is in the unit surface but outside this item's declared
	// surface. A mid-run edit to it is a judgment-input change and must reject
	// the record instead of falling back to the item's smaller whole surface.
	// Use a different-length replacement so the process-local file cache
	// cannot mask the change in this single-process unit test.
	writeFile(t, root, "src/helper.go", "package auth\n\nfunc helper() string { return \"changed-value\" }\n")
	result := SessionResult{Kind: item.Kind, Verdicts: map[string]string{item.Key: "ALIGNED"}, CodeBasis: map[string][]string{item.Key: {"src/auth.go#Login"}}}
	if _, err := SaveJudgment(root, run, item, &result, "fixture", nil, nil); err == nil {
		t.Fatal("a changed transitive helper must fail closed at judgment emission")
	}
}
