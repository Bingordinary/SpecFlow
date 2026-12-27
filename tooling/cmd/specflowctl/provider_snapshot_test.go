package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/gaterun"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validationcache"
)

func providerSnapshotFixture(t *testing.T) string {
	t.Helper()
	root := createValidateRepo(t)
	writePromiseStateUnit(t, root, "auth", "auth.login_api", "", "login")
	writePromiseStateUnit(t, root, "web", "web.session_api", "auth.login_api", "session")
	grWriteFile(t, root, "src/web.go", "package src\n")
	return root
}

func editProviderSpec(t *testing.T, root, old, new string) {
	t.Helper()
	path := filepath.Join(root, "docs/specs/units/candidate/unit_auth.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	updated := strings.Replace(string(data), old, new, 1)
	if updated == string(data) {
		t.Fatalf("provider edit did not apply: %q", old)
	}
	if err := os.WriteFile(path, []byte(updated), 0644); err != nil {
		t.Fatal(err)
	}
}

func submitValidateAllSessions(t *testing.T, root, runID, main string) {
	t.Helper()
	grSubmitOK(t, root, runID, "document", grValidateReport([]string{"1", gaterun.ConsistencyCheck}, map[string][]string{
		"1": {main + ": Narrative"},
	}))
	grSubmitOK(t, root, runID, "design", grValidateReport([]string{"2", "3", "4"}, map[string][]string{
		"2": {main + ": Narrative"},
		"4": {main + ": Narrative"},
	}))
	grSubmitOK(t, root, runID, "acceptance", grValidateReport([]string{"5"}, map[string][]string{
		"5": {main + ": Acceptance Items"},
	}))
	grSubmitOK(t, root, runID, "external", grDependenciesReport(map[string][]string{
		"7": {"unit:auth: Narrative"},
		"8": {main + ": Narrative"},
	}))
	grSubmitOK(t, root, runID, "cross", grCrossReport(main, "Narrative"))
}

func TestValidateInFlightProviderNarrativeEditKeepsSubmissionValid(t *testing.T) {
	root := providerSnapshotFixture(t)
	main := "docs/specs/units/candidate/unit_web.md"
	runID := grPlan(t, root, "--gate", "validate", "--unit", "web", "--target", "candidate")

	editProviderSpec(t, root, "Narrative.", "Narrative rewritten.")
	submitValidateAllSessions(t, root, runID, main)

	run := mustLoadRun(t, root, runID)
	pending, err := gaterun.ListPending(root, run)
	if err != nil {
		t.Fatal(err)
	}
	foundPromise := false
	for _, record := range pending {
		if record.Key != "external" {
			continue
		}
		for _, dep := range record.Record.Dependencies {
			if dep.Promise == "auth.login_api" {
				foundPromise = true
			}
			if dep.Promise == "" && (dep.Path == "unit:auth" || strings.Contains(dep.Path, "unit_auth")) {
				t.Fatalf("validate pending record pins the provider file as a whole-file dependency: %+v", dep)
			}
		}
	}
	if !foundPromise {
		t.Fatalf("validate pending record does not pin the consumed provider promise: %+v", pending)
	}

	out := grFinalizeOK(t, root, runID, "--result", "pass")
	if strings.Contains(out, "Input drift since gate-plan") || strings.Contains(out, "Salvaged:") {
		t.Fatalf("unrelated provider edit must not drift the run:\n%s", out)
	}
	cache := grReadCache(t, root, "docs/specs/meta/validation/unit/web/validate_result.md")
	if !strings.Contains(cache, "promise_pins:") || !strings.Contains(cache, "id: auth.login_api") {
		t.Fatalf("cache must record the consumed promise pin, got:\n%s", cache)
	}
	res, err := validationcache.CheckValidate(root, "web")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fresh {
		t.Fatalf("cache must stay fresh after an unrelated provider edit: %s", res.Reason)
	}
}

func TestValidateInFlightProviderContractEditRejectsSubmit(t *testing.T) {
	root := providerSnapshotFixture(t)
	main := "docs/specs/units/candidate/unit_web.md"
	runID := grPlan(t, root, "--gate", "validate", "--unit", "web", "--target", "candidate")

	editProviderSpec(t, root, "{invariants: [login]}", "{invariants: [login changed]}")
	_, err := grSubmit(t, root, runID, "external", grDependenciesReport(map[string][]string{
		"7": {"unit:auth: Narrative"},
		"8": {main + ": Narrative"},
	}))
	if err == nil || !strings.Contains(err.Error(), "judgment input changed: promise auth.login_api") {
		t.Fatalf("expected consumed promise change to reject submission, got %v", err)
	}
}

func TestValidateSalvageNarrowsProviderContractDriftToReadingCheck(t *testing.T) {
	root := providerSnapshotFixture(t)
	main := "docs/specs/units/candidate/unit_web.md"
	runID := grPlan(t, root, "--gate", "validate", "--unit", "web", "--target", "candidate")
	submitValidateAllSessions(t, root, runID, main)

	editProviderSpec(t, root, "{invariants: [login]}", "{invariants: [login changed]}")
	out := grFinalizeOK(t, root, runID, "--result", "pass")
	if !strings.Contains(out, "Input drift since gate-plan: unit:auth") {
		t.Fatalf("expected consumed provider contract drift to be reported:\n%s", out)
	}
	if !strings.Contains(out, "invalidated check(s): 7") {
		t.Fatalf("expected only the check that reads the provider promise to be invalidated, got:\n%s", out)
	}
	cache := grReadCache(t, root, "docs/specs/meta/validation/unit/web/validate_result.md")
	if !strings.Contains(cache, "invalidated_checks:") || !strings.Contains(cache, `  - "7"`) {
		t.Fatalf("expected check 7 in invalidated_checks, got:\n%s", cache)
	}
	for _, key := range []string{`  - "6"`, `  - "8"`, `  - "9"`} {
		if strings.Contains(cache, key) {
			t.Fatalf("unaffected check %s must not be invalidated, got:\n%s", key, cache)
		}
	}
}

func submitVerifyAllSessions(t *testing.T, root, runID, main string) {
	t.Helper()
	run := mustLoadRun(t, root, runID)
	for _, ck := range run.Coverage {
		var report string
		switch {
		case ck.Kind == gaterun.SessionKindUnit:
			report = grVerifyUnitScanReport(t, root, run, ck.Key)
		case gaterun.IsItemKind(ck.Kind):
			report = grVerifyItemReport(ck.Key, main, "src/web.go")
		default:
			t.Fatalf("unexpected coverage kind %q", ck.Kind)
		}
		path := filepath.Join(t.TempDir(), "report.md")
		if err := os.WriteFile(path, []byte(report), 0644); err != nil {
			t.Fatal(err)
		}
		var out, errOut bytes.Buffer
		if err := runGateSubmit([]string{"--repo-root", root, "--run", runID, "--session", gaterun.SessionID([]string{ck.Key}), "--keys", ck.Key, "--report", path}, &out, &errOut); err != nil {
			t.Fatalf("gate-submit %s failed: %v (stderr=%s)", ck.Key, err, strings.TrimSpace(errOut.String()))
		}
	}
}

func TestVerifyInFlightProviderNarrativeEditKeepsSubmitAndFinalizeValid(t *testing.T) {
	root := providerSnapshotFixture(t)
	main := "docs/specs/units/candidate/unit_web.md"
	runID := grPlan(t, root, "--gate", "verify", "--unit", "web", "--target", "candidate")

	editProviderSpec(t, root, "Narrative.", "Narrative rewritten.")
	submitVerifyAllSessions(t, root, runID, main)

	run := mustLoadRun(t, root, runID)
	pending, err := gaterun.ListPending(root, run)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, record := range pending {
		for _, dep := range record.Record.Dependencies {
			if dep.Promise == "auth.login_api" {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("verify pending record does not pin the provider promise: %+v", pending)
	}

	out := grFinalizeOK(t, root, runID, "--result", "pass")
	if strings.Contains(out, "Input drift since gate-plan") || strings.Contains(out, "Salvaged:") {
		t.Fatalf("unrelated provider edit must not drift the verify run:\n%s", out)
	}
	res, err := validationcache.CheckVerify(root, "web")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fresh {
		t.Fatalf("verify cache must stay fresh after an unrelated provider edit: %s", res.Reason)
	}
}

func TestVerifyInFlightProviderContractEditRejectsSubmit(t *testing.T) {
	root := providerSnapshotFixture(t)
	main := "docs/specs/units/candidate/unit_web.md"
	runID := grPlan(t, root, "--gate", "verify", "--unit", "web", "--target", "candidate")
	run := mustLoadRun(t, root, runID)
	var itemKey string
	for _, ck := range run.Coverage {
		if gaterun.IsItemKind(ck.Kind) {
			itemKey = ck.Key
			break
		}
	}
	if itemKey == "" {
		t.Fatal("verify plan has no item coverage key")
	}

	editProviderSpec(t, root, "{invariants: [login]}", "{invariants: [login changed]}")
	err := sharedSubmit(t, root, runID, itemKey, grVerifyItemReport(itemKey, main, "src/web.go"))
	if err == nil || !strings.Contains(err.Error(), "judgment input changed: promise auth.login_api") {
		t.Fatalf("expected consumed promise change to reject verify submission, got %v", err)
	}
}

func TestValidateComparisonCopyEditDoesNotDriftRun(t *testing.T) {
	root := createValidateRepo(t)
	writeLayerPromiseUnit(t, root, "stable", "auth", "auth.login_api", "", "login")
	writeLayerPromiseUnit(t, root, "candidate", "auth", "auth.login_api", "", "login")
	writeLayerPromiseUnit(t, root, "candidate", "web", "web.session_api", "auth.login_api", "session")
	grWriteFile(t, root, "src/web.go", "package src\n")
	main := "docs/specs/units/candidate/unit_web.md"
	runID := grPlan(t, root, "--gate", "validate", "--unit", "web", "--target", "candidate")

	stableAuth := filepath.Join(root, "docs/specs/units/stable/unit_auth.md")
	data, err := os.ReadFile(stableAuth)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stableAuth, []byte(strings.Replace(string(data), "Narrative.", "Narrative rewritten.", 1)), 0644); err != nil {
		t.Fatal(err)
	}
	submitValidateAllSessions(t, root, runID, main)
	out := grFinalizeOK(t, root, runID, "--result", "pass")
	if strings.Contains(out, "Input drift since gate-plan") || strings.Contains(out, "Salvaged:") {
		t.Fatalf("a comparison-copy edit must not drift the run:\n%s", out)
	}
	res, err := validationcache.CheckValidate(root, "web")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fresh {
		t.Fatalf("cache must stay fresh after a comparison-copy edit: %s", res.Reason)
	}
}

func TestVerifySalvageNarrowsProviderContractDriftToPromiseConsumers(t *testing.T) {
	root := providerSnapshotFixture(t)
	main := "docs/specs/units/candidate/unit_web.md"
	runID := grPlan(t, root, "--gate", "verify", "--unit", "web", "--target", "candidate")
	submitVerifyAllSessions(t, root, runID, main)

	editProviderSpec(t, root, "{invariants: [login]}", "{invariants: [login changed]}")
	out := grFinalizeOK(t, root, runID, "--result", "pass")
	if !strings.Contains(out, "Input drift since gate-plan: unit:auth") {
		t.Fatalf("expected consumed provider contract drift to be reported:\n%s", out)
	}
	if !strings.Contains(out, "invalidated check(s): item:web:web.core, unit:web") {
		t.Fatalf("expected only the promise-consuming verify keys to be invalidated, got:\n%s", out)
	}
	res, err := validationcache.CheckVerify(root, "web")
	if err != nil {
		t.Fatal(err)
	}
	if res.Fresh || res.Category != validationcache.CategoryStale {
		t.Fatalf("salvaged verify cache must be stale, got %+v", res)
	}
}

func TestValidatePendingImportSurvivesProviderNarrativeEdit(t *testing.T) {
	root := providerSnapshotFixture(t)
	main := "docs/specs/units/candidate/unit_web.md"
	runID := grPlan(t, root, "--gate", "validate", "--unit", "web", "--target", "candidate")
	editProviderSpec(t, root, "Narrative.", "Narrative rewritten.")
	grSubmitOK(t, root, runID, "document", grValidateReport([]string{"1", gaterun.ConsistencyCheck}, map[string][]string{
		"1": {main + ": Narrative"},
	}))
	grSubmitOK(t, root, runID, "design", grValidateReport([]string{"2", "3", "4"}, map[string][]string{
		"2": {main + ": Narrative"},
		"4": {main + ": Narrative"},
	}))
	grSubmitOK(t, root, runID, "acceptance", grValidateReport([]string{"5"}, map[string][]string{
		"5": {main + ": Acceptance Items"},
	}))
	grSubmitOK(t, root, runID, "external", grDependenciesReport(map[string][]string{
		"7": {"unit:auth: Narrative"},
		"8": {main + ": Narrative"},
	}))

	nextID := grPlan(t, root, "--gate", "validate", "--unit", "web", "--target", "candidate")
	next := mustLoadRun(t, root, nextID)
	states, err := gaterun.LoadSessionStates(root, next)
	if err != nil {
		t.Fatal(err)
	}
	importedExternal := false
	for _, state := range states {
		if state.Status == gaterun.SessionAccepted && strings.Contains(strings.Join(state.Keys, ","), "external") {
			importedExternal = true
		}
	}
	if !importedExternal {
		t.Fatalf("external pending judgment must import after an unrelated provider edit, states=%+v notices=%v", states, next.Notices)
	}
}

func TestValidateIgnoresUnconsumedProviderPromiseContractEdit(t *testing.T) {
	root := createValidateRepo(t)
	authSpec := `---
id: auth
rule_refs: none
---

# auth

## Design Narrative
### Narrative

Narrative.

## Promises

promises:
  - id: auth.login_api
    summary: Login.
    source: [Narrative]
    contract: {invariants: [login]}
  - id: auth.logout_api
    summary: Logout.
    source: [Narrative]
    contract: {invariants: [logout]}

## Acceptance Items

acceptance_item_set:
  - id: auth.login
    promise: auth.login_api
    source: [Narrative]
    description: Given X, When Y, Then Z.
    verification_type: testable
    verification_surface: api
    implementation_surface: src/auth.go
    verification_method: test.
    pass_condition: Passes.
    runnable: yes
  - id: auth.logout
    promise: auth.logout_api
    source: [Narrative]
    description: Given X, When Y, Then Z.
    verification_type: testable
    verification_surface: api
    implementation_surface: src/auth.go
    verification_method: test.
    pass_condition: Passes.
    runnable: yes
`
	grWriteFile(t, root, "docs/specs/units/candidate/unit_auth.md", authSpec)
	writePromiseStateUnit(t, root, "web", "web.session_api", "auth.login_api", "session")
	grWriteFile(t, root, "src/auth.go", "package src\n")
	grWriteFile(t, root, "src/web.go", "package src\n")
	main := "docs/specs/units/candidate/unit_web.md"
	runID := grPlan(t, root, "--gate", "validate", "--unit", "web", "--target", "candidate")

	authPath := filepath.Join(root, "docs/specs/units/candidate/unit_auth.md")
	data, err := os.ReadFile(authPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(authPath, []byte(strings.Replace(string(data), "{invariants: [logout]}", "{invariants: [logout changed]}", 1)), 0644); err != nil {
		t.Fatal(err)
	}
	run := mustLoadRun(t, root, runID)
	divergences, err := gaterun.Compare(root, run)
	if err != nil {
		t.Fatal(err)
	}
	if len(divergences) != 0 {
		t.Fatalf("an unconsumed provider promise edit must not drift the run: %v", divergences)
	}
	submitValidateAllSessions(t, root, runID, main)
	out := grFinalizeOK(t, root, runID, "--result", "pass")
	if strings.Contains(out, "Input drift since gate-plan") || strings.Contains(out, "Salvaged:") {
		t.Fatalf("an unconsumed provider promise edit must not salvage the run:\n%s", out)
	}
	res, err := validationcache.CheckValidate(root, "web")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fresh {
		t.Fatalf("cache must stay fresh after an unconsumed promise edit: %s", res.Reason)
	}
}

// providerPromisePairFixture creates an auth provider with two promise
// contracts and a web consumer whose single promise depends on webDepends.
func providerPromisePairFixture(t *testing.T, webDepends string) string {
	t.Helper()
	root := createValidateRepo(t)
	authSpec := `---
id: auth
rule_refs: none
---

# auth

## Design Narrative
### Narrative

Narrative.

## Promises

promises:
  - id: auth.login_api
    summary: Login.
    source: [Narrative]
    contract: {invariants: [login]}
  - id: auth.logout_api
    summary: Logout.
    source: [Narrative]
    contract: {invariants: [logout]}

## Acceptance Items

acceptance_item_set:
  - id: auth.login
    promise: auth.login_api
    source: [Narrative]
    description: Given X, When Y, Then Z.
    verification_type: testable
    verification_surface: api
    implementation_surface: src/auth.go
    verification_method: test.
    pass_condition: Passes.
    runnable: yes
  - id: auth.logout
    promise: auth.logout_api
    source: [Narrative]
    description: Given X, When Y, Then Z.
    verification_type: testable
    verification_surface: api
    implementation_surface: src/auth.go
    verification_method: test.
    pass_condition: Passes.
    runnable: yes
`
	webSpec := `---
id: web
rule_refs: none
---

# web

## Design Narrative
### Narrative

Narrative.

## Promises

promises:
  - id: web.session_api
    summary: Session.
    source: [Narrative]
    contract: {invariants: [session]}
    depends_on: [` + webDepends + `]

## Acceptance Items

acceptance_item_set:
  - id: web.core
    promise: web.session_api
    source: [Narrative]
    description: Given X, When Y, Then Z.
    verification_type: testable
    verification_surface: api
    implementation_surface: src/web.go
    verification_method: test.
    pass_condition: Passes.
    runnable: yes
`
	grWriteFile(t, root, "docs/specs/units/candidate/unit_auth.md", authSpec)
	grWriteFile(t, root, "docs/specs/units/candidate/unit_web.md", webSpec)
	grWriteFile(t, root, "src/auth.go", "package src\n")
	grWriteFile(t, root, "src/web.go", "package src\n")
	return root
}

func TestValidateMidRunConsumedPromiseSetChangeRejectsStructurally(t *testing.T) {
	root := providerPromisePairFixture(t, "auth.login_api")
	main := "docs/specs/units/candidate/unit_web.md"
	runID := grPlan(t, root, "--gate", "validate", "--unit", "web", "--target", "candidate")
	submitValidateAllSessions(t, root, runID, main)

	path := filepath.Join(root, main)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	updated := strings.Replace(string(data), "    depends_on: [auth.login_api]\n", "    depends_on: [auth.login_api, auth.logout_api]\n", 1)
	if updated == string(data) {
		t.Fatal("web depends_on edit did not apply")
	}
	if err := os.WriteFile(path, []byte(updated), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = grFinalize(t, root, runID, "--result", "pass")
	if err == nil || !strings.Contains(err.Error(), "provider promise added: auth.logout_api") || !strings.Contains(err.Error(), "input(s) changed since gate-plan") {
		t.Fatalf("expected a structural rejection naming the added promise, got %v", err)
	}
	if _, loadErr := gaterun.Load(root, runID); loadErr == nil {
		t.Fatal("a structural divergence must discard the run state")
	}
}

func TestVerifyMidRunConsumedPromiseSetChangeRejectsStructurally(t *testing.T) {
	root := providerPromisePairFixture(t, "auth.login_api")
	main := "docs/specs/units/candidate/unit_web.md"
	runID := grPlan(t, root, "--gate", "verify", "--unit", "web", "--target", "candidate")
	submitVerifyAllSessions(t, root, runID, main)

	path := filepath.Join(root, main)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	updated := strings.Replace(string(data), "    depends_on: [auth.login_api]\n", "    depends_on: [auth.login_api, auth.logout_api]\n", 1)
	if updated == string(data) {
		t.Fatal("web depends_on edit did not apply")
	}
	if err := os.WriteFile(path, []byte(updated), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = grFinalize(t, root, runID, "--result", "pass")
	if err == nil || !strings.Contains(err.Error(), "provider promise added: auth.logout_api") || !strings.Contains(err.Error(), "input(s) changed since gate-plan") {
		t.Fatalf("expected a structural rejection naming the added promise, got %v", err)
	}
	if _, loadErr := gaterun.Load(root, runID); loadErr == nil {
		t.Fatal("a structural divergence must discard the run state")
	}
}

func TestValidateSalvageMarksOnlyChangedProviderPromise(t *testing.T) {
	root := providerPromisePairFixture(t, "auth.login_api, auth.logout_api")
	main := "docs/specs/units/candidate/unit_web.md"
	loginFP := promiseFingerprint(t, root, "auth", "auth.login_api")
	logoutFP := promiseFingerprint(t, root, "auth", "auth.logout_api")
	runID := grPlan(t, root, "--gate", "validate", "--unit", "web", "--target", "candidate")
	submitValidateAllSessions(t, root, runID, main)

	editProviderSpec(t, root, "{invariants: [logout]}", "{invariants: [logout changed]}")
	grFinalizeOK(t, root, runID, "--result", "pass")
	cache := grReadCache(t, root, "docs/specs/meta/validation/unit/web/validate_result.md")
	if strings.Contains(cache, "fingerprint: salvaged:"+loginFP) {
		t.Fatalf("unchanged login promise must keep its exact pin, got:\n%s", cache)
	}
	if !strings.Contains(cache, "fingerprint: "+loginFP) {
		t.Fatalf("changed cache must record the exact login pin, got:\n%s", cache)
	}
	if !strings.Contains(cache, "fingerprint: salvaged:"+logoutFP) {
		t.Fatalf("changed logout promise must carry the salvage mark, got:\n%s", cache)
	}
	report, err := validationcache.DeriveChangeReport(root, "unit", "web", "validate")
	if err != nil {
		t.Fatal(err)
	}
	var promises []string
	for _, entry := range report.Entries {
		if entry.Kind == "promise" {
			promises = append(promises, entry.Promise)
		}
	}
	if strings.Join(promises, ",") != "auth.logout_api" {
		t.Fatalf("change report must name only the changed promise, got %v", promises)
	}
}

func TestVerifySalvageMarksOnlyChangedProviderPromise(t *testing.T) {
	root := providerPromisePairFixture(t, "auth.login_api, auth.logout_api")
	main := "docs/specs/units/candidate/unit_web.md"
	loginFP := promiseFingerprint(t, root, "auth", "auth.login_api")
	logoutFP := promiseFingerprint(t, root, "auth", "auth.logout_api")
	runID := grPlan(t, root, "--gate", "verify", "--unit", "web", "--target", "candidate")
	submitVerifyAllSessions(t, root, runID, main)

	editProviderSpec(t, root, "{invariants: [logout]}", "{invariants: [logout changed]}")
	grFinalizeOK(t, root, runID, "--result", "pass")
	statePath := filepath.Join(root, "docs/specs/meta/validation/unit/web/promise_state_candidate.yaml")
	data, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	state := string(data)
	if strings.Contains(state, "fingerprint: salvaged:"+loginFP) || !strings.Contains(state, "fingerprint: "+loginFP) {
		t.Fatalf("unchanged login promise must keep its exact pin, got:\n%s", state)
	}
	if !strings.Contains(state, "fingerprint: salvaged:"+logoutFP) {
		t.Fatalf("changed logout promise must carry the salvage mark, got:\n%s", state)
	}
}

func TestValidateMissionAfterProviderPromoteResolvesStablePath(t *testing.T) {
	root := providerPromisePairFixture(t, "auth.login_api")
	grEnableMissionLayout(t, root)
	runID := grPlan(t, root, "--gate", "validate", "--unit", "web", "--target", "candidate")

	depCandidate := filepath.Join(root, "docs/specs/units/candidate/unit_auth.md")
	depStable := filepath.Join(root, "docs/specs/units/stable/unit_auth.md")
	data, err := os.ReadFile(depCandidate)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(depStable), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(depStable, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(depCandidate); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if err := runGateMission([]string{"--repo-root", root, "--run", runID, "--keys", "external", "--format", "prompt"}, &out, &errOut); err != nil {
		t.Fatalf("gate-mission failed: %v (stderr=%s)", err, errOut.String())
	}
	mission := out.String()
	if !strings.Contains(mission, "unit:auth -> docs/specs/units/stable/unit_auth.md") {
		t.Fatalf("mission must resolve the promoted provider to its stable path:\n%s", mission)
	}
	if strings.Contains(mission, "unit:auth -> docs/specs/units/candidate/unit_auth.md") {
		t.Fatalf("mission must not point at the deleted candidate path:\n%s", mission)
	}
}
