package gaterun

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validationcache"
)

const evidenceScopeSpec = `---
id: auth
rule_refs: none
---

# auth

## Design Narrative
### Login flow

The login behavior.

### Logout flow

The logout behavior.

## Promises

promises:
  - id: auth.core
    summary: Core contract.
    source: [Login flow]
    contract: {invariants: [core]}

## Acceptance Items

acceptance_item_set:
  - id: AUTH-1
    promise: auth.core
    source: [Login flow]
    description: Given a caller, When login runs, Then it is accepted.
    verification_type: testable
    verification_surface: api
    implementation_surface: src
    verification_method: test
    pass_condition: Passes.
    runnable: yes
  - id: AUTH-2
    promise: auth.core
    source: [Logout flow]
    description: Given a caller, When logout runs, Then it is accepted.
    verification_type: testable
    verification_surface: api
    implementation_surface: src
    verification_method: test
    pass_condition: Passes.
    runnable: yes
`

// scopeSpecLarge keeps the narrative blocks long enough that an object-level
// delta remains cheaper than a full four-group run.
func scopeSpecLarge() string {
	var b strings.Builder
	b.WriteString("---\nid: auth\nrule_refs: none\n---\n\n# auth\n\n## Design Narrative\n### Login flow\n\n")
	for i := 0; i < 160; i++ {
		fmt.Fprintf(&b, "Login behavior %d keeps token rotation and audit evidence for round %d.\n", i, i*7+3)
	}
	b.WriteString("\n### Logout flow\n\n")
	for i := 0; i < 160; i++ {
		fmt.Fprintf(&b, "Logout behavior %d keeps session cleanup and audit evidence for round %d.\n", i, i*11+5)
	}
	b.WriteString(`

## Promises

promises:
  - id: auth.core
    summary: Core contract.
    source: [Login flow]
    contract: {invariants: [core]}

## Acceptance Items

acceptance_item_set:
  - id: AUTH-1
    promise: auth.core
    source: [Login flow]
    description: Given a caller, When login runs, Then it is accepted.
    verification_type: testable
    verification_surface: api
    implementation_surface: src
    verification_method: test
    pass_condition: Passes.
    runnable: yes
  - id: AUTH-2
    promise: auth.core
    source: [Logout flow]
    description: Given a caller, When logout runs, Then it is accepted.
    verification_type: testable
    verification_surface: api
    implementation_surface: src
    verification_method: test
    pass_condition: Passes.
    runnable: yes
`)
	return b.String()
}

func writeEvidenceScopeRepo(t *testing.T) string {
	t.Helper()
	repoRoot := newRepo(t)
	writeFile(t, repoRoot, "src/main.go", "package main\n")
	writeFile(t, repoRoot, "docs/specs/units/candidate/unit_auth.md", scopeSpecLarge())
	return repoRoot
}

func writeEvidenceScopeBaseline(t *testing.T, repoRoot string) {
	t.Helper()
	entries := []validationcache.FileEntry{
		evidenceEntryWithChecks(t, repoRoot, "docs/specs/units/candidate/unit_auth.md", mainCheckMarkers()),
	}
	writeValidateBaseline(t, repoRoot, entries, "pass", false, "full")
}

func containsRerunObject(run *Run, id string) bool {
	return stringInSlice(run.RerunObjects, id)
}

func hasValidateObject(run *Run, id string) bool {
	for _, object := range run.ValidateObjects {
		if object.ID == id {
			return true
		}
	}
	return false
}

func TestDeltaPlanDesignSectionChangeKeepsObjectDelta(t *testing.T) {
	repoRoot := writeEvidenceScopeRepo(t)
	full, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeFull, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !hasValidateObject(full, "section:Login flow:design") {
		t.Fatalf("the full catalog is missing the Login flow design object: %+v", full.ValidateObjects)
	}
	writeEvidenceScopeBaseline(t, repoRoot)

	path := filepath.Join(repoRoot, "docs/specs/units/candidate/unit_auth.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	updated := strings.Replace(string(data), "Login behavior 60 keeps", "Login behavior 60 changes", 1)
	if updated == string(data) {
		t.Fatal("design section edit did not apply")
	}
	if err := os.WriteFile(path, []byte(updated), 0644); err != nil {
		t.Fatal(err)
	}

	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if run.Mode != ModeDelta {
		t.Fatalf("a section edit must keep the object delta, got mode %q (notices %v)", run.Mode, run.Notices)
	}
	for _, id := range []string{
		"section:Login flow:design",
		"section:Login flow:consistency",
		"global:design-executability",
	} {
		if !containsRerunObject(run, id) {
			t.Fatalf("%s must re-run after its design section changed; rerun=%v", id, run.RerunObjects)
		}
	}
	for _, id := range []string{
		"section:Logout flow:design",
		"section:Logout flow:consistency",
	} {
		if containsRerunObject(run, id) {
			t.Fatalf("%s must carry when only the Login flow section changed; rerun=%v", id, run.RerunObjects)
		}
	}
	spec, err := BuildSessionSpec(repoRoot, run, []string{"design"})
	if err != nil {
		t.Fatal(err)
	}
	if !stringInSlice(spec.CheckKeys, "2") {
		t.Fatalf("the design-group session must keep Check 2 while its design object re-runs; checks=%v", spec.CheckKeys)
	}
}

func TestDeltaPlanUnboundAdvisoryCheckRerunsWholeCheck(t *testing.T) {
	repoRoot := writeEvidenceScopeRepo(t)
	entries := []validationcache.FileEntry{
		evidenceEntryWithChecks(t, repoRoot, "docs/specs/units/candidate/unit_auth.md", mainCheckMarkers()),
	}
	advisory := Finding{
		ID:        "F-ADV-1",
		Severity:  "P2",
		SourceKey: ConsistencyCheck,
		Text:      "recorded clarity advisory",
		Detail:    "problem: p\n  evidence: e\n  impact: i\n  fix: f\n",
	}
	writeValidateBaselineFor(t, repoRoot, "auth", entries, "pass", false, "full", advisory)

	path := filepath.Join(repoRoot, "docs/specs/units/candidate/unit_auth.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	updated := strings.Replace(string(data), "Logout behavior 60 keeps", "Logout behavior 60 changed", 1)
	if updated == string(data) {
		t.Fatal("spec edit did not apply")
	}
	if err := os.WriteFile(path, []byte(updated), 0644); err != nil {
		t.Fatal(err)
	}

	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if run.Mode != ModeDelta {
		t.Fatalf("expected a delta plan, got mode %q (notices %v)", run.Mode, run.Notices)
	}
	rerun := map[string]bool{}
	for _, id := range run.RerunObjects {
		rerun[id] = true
	}
	for _, object := range run.ValidateObjects {
		if object.Check != ConsistencyCheck {
			continue
		}
		if !rerun[object.ID] {
			t.Fatalf("check 9 carries a recorded advisory; object %s must re-run, rerun=%v", object.ID, run.RerunObjects)
		}
	}
	if !strings.Contains(strings.Join(run.Notices, " "), "P2/P3 advisories re-run fully: 9") {
		t.Fatalf("missing advisory atomicity notice, got %v", run.Notices)
	}
}

func TestDeltaPlanBoundAdvisoryRerunsOnlyBoundObject(t *testing.T) {
	repoRoot := writeEvidenceScopeRepo(t)
	full, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeFull, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var candidates []string
	for _, object := range full.ValidateObjects {
		if object.Check == ConsistencyCheck && (object.ID == "section:Logout flow:consistency" || object.ID == "section:Promises:consistency" || object.ID == "section:Acceptance Items:consistency") {
			candidates = append(candidates, object.ID)
		}
	}
	if len(candidates) < 2 {
		t.Fatalf("fixture needs two carrying check-9 objects, got %v", candidates)
	}
	bound, other := candidates[0], candidates[1]
	entries := []validationcache.FileEntry{
		evidenceEntryWithChecks(t, repoRoot, "docs/specs/units/candidate/unit_auth.md", mainCheckMarkers()),
	}
	advisory := Finding{
		ID: "F-ADV-BOUND", Severity: "P2", SourceKey: ConsistencyCheck,
		AffectedObjects: []string{bound},
		Text:            "recorded clarity advisory",
		Detail:          "problem: p\n  evidence: e\n  impact: i\n  fix: f\n",
	}
	writeValidateBaselineFor(t, repoRoot, "auth", entries, "pass", false, "full", advisory)

	path := filepath.Join(repoRoot, "docs/specs/units/candidate/unit_auth.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	updated := strings.Replace(string(data), "Login behavior 60 keeps", "Login behavior 60 changed", 1)
	if updated == string(data) {
		t.Fatal("spec edit did not apply")
	}
	if err := os.WriteFile(path, []byte(updated), 0644); err != nil {
		t.Fatal(err)
	}

	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if run.Mode != ModeDelta {
		t.Fatalf("expected a delta plan, got mode %q (notices %v)", run.Mode, run.Notices)
	}
	if !containsRerunObject(run, bound) {
		t.Fatalf("bound object %s must re-run; rerun=%v", bound, run.RerunObjects)
	}
	if containsRerunObject(run, other) {
		t.Fatalf("unbound check-9 object %s must carry; rerun=%v", other, run.RerunObjects)
	}
	notices := strings.Join(run.Notices, " ")
	if !strings.Contains(notices, "advisories re-run bound object(s) only") {
		t.Fatalf("missing bound-advisory notice, got %v", run.Notices)
	}
}
