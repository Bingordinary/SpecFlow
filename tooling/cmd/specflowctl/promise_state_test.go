package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/contenthash"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specpaths"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specvalidation"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validationcache"
)

// promiseStateRepo is a git worktree: the merged verify check derives the
// expected coverage set, and directory code surfaces expand over Git content.
func promiseStateRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if out, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	return root
}

func writePromiseStateUnit(t *testing.T, repoRoot, unit, promiseID, dependsOn, contractText string) {
	t.Helper()
	depends := ""
	if dependsOn != "" {
		depends = "    depends_on: [" + dependsOn + "]\n"
	}
	content := "---\nid: " + unit + "\nrule_refs: none\n---\n\n# " + unit + "\n\n" +
		"## Design Narrative\n### Narrative\n\nNarrative.\n\n" +
		"## Promises\n\npromises:\n  - id: " + promiseID + "\n    summary: Contract.\n    source: [Narrative]\n    contract: {invariants: [" + contractText + "]}\n" + depends + "\n" +
		"## Acceptance Items\n\nacceptance_item_set:\n  - id: " + unit + ".core\n    promise: " + promiseID + "\n    source: [Narrative]\n    description: Given X, When Y, Then Z.\n    verification_type: testable\n    verification_surface: api\n    implementation_surface: src/" + unit + ".go\n    verification_method: test.\n    pass_condition: Passes.\n    runnable: yes\n"
	dir := filepath.Join(repoRoot, "docs/specs/units/candidate")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "unit_"+unit+".md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func promiseSourcePinsFor(t *testing.T, repoRoot, unit, layer string) []validationcache.PromiseSourcePin {
	t.Helper()
	specPath := filepath.Join(repoRoot, "docs/specs/units", layer, "unit_"+unit+".md")
	data, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	content := specpaths.NormalizeText(string(data))
	promises, issues := specvalidation.ParsePromises(content)
	if len(issues) > 0 {
		t.Fatal(strings.Join(issues, "; "))
	}
	var pins []validationcache.PromiseSourcePin
	for _, promise := range promises {
		for _, anchor := range promise.Source {
			cid, ok := contenthash.NarrativeSourceCID(content, anchor)
			if !ok {
				t.Fatalf("source %q of %q does not resolve", anchor, promise.ID)
			}
			pins = append(pins, validationcache.PromiseSourcePin{ID: promise.ID, Anchor: anchor, CID: cid})
		}
	}
	return pins
}

func promiseFingerprint(t *testing.T, repoRoot, unit, promiseID string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repoRoot, "docs/specs/units/candidate", "unit_"+unit+".md"))
	if err != nil {
		t.Fatal(err)
	}
	promises, issues := specvalidation.ParsePromises(string(data))
	if len(issues) > 0 {
		t.Fatal(strings.Join(issues, "; "))
	}
	for _, promise := range promises {
		if promise.ID == promiseID {
			fingerprint, err := specvalidation.PromiseFingerprint(promise)
			if err != nil {
				t.Fatal(err)
			}
			return fingerprint
		}
	}
	t.Fatalf("promise %q not found", promiseID)
	return ""
}

// writeLayerPromiseUnit writes a promise-spec unit into one layer.
func writeLayerPromiseUnit(t *testing.T, repoRoot, layer, unit, promiseID, dependsOn, contractText string) {
	t.Helper()
	depends := ""
	if dependsOn != "" {
		depends = "    depends_on: [" + dependsOn + "]\n"
	}
	content := "---\nid: " + unit + "\nrule_refs: none\n---\n\n# " + unit + "\n\n" +
		"## Design Narrative\n### Narrative\n\nNarrative.\n\n" +
		"## Promises\n\npromises:\n  - id: " + promiseID + "\n    summary: Contract.\n    source: [Narrative]\n    contract: {invariants: [" + contractText + "]}\n" + depends + "\n" +
		"## Acceptance Items\n\nacceptance_item_set:\n  - id: " + unit + ".core\n    promise: " + promiseID + "\n    source: [Narrative]\n    description: Given X, When Y, Then Z.\n    verification_type: testable\n    verification_surface: api\n    implementation_surface: src/" + unit + ".go\n    verification_method: test.\n    pass_condition: Passes.\n    runnable: yes\n"
	dir := filepath.Join(repoRoot, "docs/specs/units", layer)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "unit_"+unit+".md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func promiseStateText(t *testing.T, root, unit, layer string) string {
	t.Helper()
	report, err := computePromiseState(root, unit, layer)
	if err != nil {
		t.Fatalf("compute promise state: %v", err)
	}
	var out bytes.Buffer
	writePromiseStateDetail(&out, report)
	return out.String()
}

// The layer flag selects the promise graph scope: the stable layer evaluates the
// stable spec's own depends_on against published stable providers and must not
// be affected by the candidate layer's declarations.
func TestPromiseStateStableLayerUsesStableGraph(t *testing.T) {
	root := promiseStateRepo(t)
	writeLayerPromiseUnit(t, root, "stable", "auth", "auth.legacy_api", "", "legacy")
	writeLayerPromiseUnit(t, root, "stable", "web", "web.session_api", "auth.legacy_api", "session")
	writeLayerPromiseUnit(t, root, "candidate", "web", "web.session_api", "ghost.api", "session")

	stableOut := promiseStateText(t, root, "web", "stable")
	if !strings.Contains(stableOut, "graph: PASS") {
		t.Fatalf("stable layer must resolve the stable provider, got:\n%s", stableOut)
	}
	if strings.Contains(stableOut, "ghost.api") {
		t.Fatalf("stable layer must not evaluate candidate declarations, got:\n%s", stableOut)
	}

	candidateOut := promiseStateText(t, root, "web", "candidate")
	if !strings.Contains(candidateOut, "unresolved depends_on") {
		t.Fatalf("candidate layer must report its unresolved declaration, got:\n%s", candidateOut)
	}
}

func TestPromiseStatePublicationRequiresStableProvider(t *testing.T) {
	root := promiseStateRepo(t)
	writePromiseStateUnit(t, root, "auth", "auth.login_api", "", "login")
	writePromiseStateUnit(t, root, "web", "web.session_api", "auth.login_api", "session")
	webFP := promiseFingerprint(t, root, "web", "web.session_api")
	authFP := promiseFingerprint(t, root, "auth", "auth.login_api")
	statePath, err := validationcache.PromiseStatePath(root, "web", "candidate")
	if err != nil {
		t.Fatal(err)
	}
	if err := validationcache.WritePromiseStateFile(statePath, validationcache.PromiseStateFile{
		Unit:       "web",
		Layer:      "candidate",
		Promises:   []validationcache.PromisePin{{ID: "web.session_api", Fingerprint: webFP}},
		SourcePins: promiseSourcePinsFor(t, root, "web", "candidate"),
		Pins:       []validationcache.PromisePin{{ID: "auth.login_api", Fingerprint: authFP}},
	}); err != nil {
		t.Fatal(err)
	}

	report, err := computePromiseState(root, "web", "candidate")
	if err != nil {
		t.Fatal(err)
	}
	if report.Closure != "CLOSED" {
		t.Fatalf("candidate layer closure = %s — %v", report.Closure, report.ClosureReasons)
	}
	if ready, _ := promiseReadiness(report, ""); ready {
		t.Fatal("a candidate-only provider must not make the consumer READY FOR PROMOTE")
	}
	if len(report.Publication) != 1 || report.Publication[0].Status != validationcache.PromiseUnresolved {
		t.Fatalf("expected an unresolved publication pin, got %+v", report.Publication)
	}
	if !strings.Contains(report.Publication[0].Reason, "not published") {
		t.Fatalf("publication reason must name the missing stable publication, got %q", report.Publication[0].Reason)
	}

	writeLayerPromiseUnit(t, root, "stable", "auth", "auth.login_api", "", "login")
	report, err = computePromiseState(root, "web", "candidate")
	if err != nil {
		t.Fatal(err)
	}
	if ready, reason := promiseReadiness(report, ""); !ready {
		t.Fatalf("published provider must make the consumer ready: %s", reason)
	}
}

func TestPromiseStateCLOSED(t *testing.T) {
	root := promiseStateRepo(t)
	writePromiseStateUnit(t, root, "auth", "auth.login_api", "", "login")
	writePromiseStateUnit(t, root, "web", "web.session_api", "auth.login_api", "session")

	authFP := promiseFingerprint(t, root, "auth", "auth.login_api")
	webFP := promiseFingerprint(t, root, "web", "web.session_api")
	statePath, err := validationcache.PromiseStatePath(root, "web", "candidate")
	if err != nil {
		t.Fatal(err)
	}
	if err := validationcache.WritePromiseStateFile(statePath, validationcache.PromiseStateFile{
		Unit:       "web",
		Layer:      "candidate",
		Promises:   []validationcache.PromisePin{{ID: "web.session_api", Fingerprint: webFP}},
		SourcePins: promiseSourcePinsFor(t, root, "web", "candidate"),
		Pins:       []validationcache.PromisePin{{ID: "auth.login_api", Fingerprint: authFP}},
	}); err != nil {
		t.Fatal(err)
	}

	out := promiseStateText(t, root, "web", "candidate")
	if !strings.Contains(out, "promise CLOSED") {
		t.Fatalf("expected CLOSED, got:\n%s", out)
	}
}

func TestPromiseStateREOPENED(t *testing.T) {
	root := promiseStateRepo(t)
	writePromiseStateUnit(t, root, "auth", "auth.login_api", "", "login")
	writePromiseStateUnit(t, root, "web", "web.session_api", "auth.login_api", "session")

	authFP := promiseFingerprint(t, root, "auth", "auth.login_api")
	webFP := promiseFingerprint(t, root, "web", "web.session_api")
	statePath, err := validationcache.PromiseStatePath(root, "web", "candidate")
	if err != nil {
		t.Fatal(err)
	}
	if err := validationcache.WritePromiseStateFile(statePath, validationcache.PromiseStateFile{
		Unit:       "web",
		Layer:      "candidate",
		Promises:   []validationcache.PromisePin{{ID: "web.session_api", Fingerprint: webFP}},
		SourcePins: promiseSourcePinsFor(t, root, "web", "candidate"),
		Pins:       []validationcache.PromisePin{{ID: "auth.login_api", Fingerprint: authFP}},
	}); err != nil {
		t.Fatal(err)
	}

	writePromiseStateUnit(t, root, "auth", "auth.login_api", "", "login changed")

	out := promiseStateText(t, root, "web", "candidate")
	if !strings.Contains(out, "promise REOPENED") {
		t.Fatalf("expected REOPENED, got:\n%s", out)
	}
}

func TestPromiseStateUnrelatedCycleDoesNotFailGraph(t *testing.T) {
	root := promiseStateRepo(t)
	writePromiseStateUnit(t, root, "auth", "auth.a", "web.b", "a")
	writePromiseStateUnit(t, root, "web", "web.b", "auth.a", "b")
	writePromiseStateUnit(t, root, "other", "other.c", "", "c")

	out := promiseStateText(t, root, "other", "candidate")
	if !strings.Contains(out, "graph: PASS") {
		t.Fatalf("unrelated unit must not be blocked by another unit's cycle:\n%s", out)
	}
}

func TestPromiseStateOPENMissingDependencyPin(t *testing.T) {
	root := promiseStateRepo(t)
	writePromiseStateUnit(t, root, "auth", "auth.login_api", "", "login")
	writePromiseStateUnit(t, root, "web", "web.session_api", "auth.login_api", "session")

	webFP := promiseFingerprint(t, root, "web", "web.session_api")
	statePath, err := validationcache.PromiseStatePath(root, "web", "candidate")
	if err != nil {
		t.Fatal(err)
	}
	if err := validationcache.WritePromiseStateFile(statePath, validationcache.PromiseStateFile{
		Unit:       "web",
		Layer:      "candidate",
		Promises:   []validationcache.PromisePin{{ID: "web.session_api", Fingerprint: webFP}},
		SourcePins: promiseSourcePinsFor(t, root, "web", "candidate"),
	}); err != nil {
		t.Fatal(err)
	}

	out := promiseStateText(t, root, "web", "candidate")
	if !strings.Contains(out, "promise OPEN") || !strings.Contains(out, "dependency pin missing") {
		t.Fatalf("expected OPEN for missing dependency pin, got:\n%s", out)
	}
}

func TestPromiseStateOPENWithoutRecord(t *testing.T) {
	root := promiseStateRepo(t)
	writePromiseStateUnit(t, root, "web", "web.session_api", "", "session")

	out := promiseStateText(t, root, "web", "candidate")
	if !strings.Contains(out, "promise OPEN") {
		t.Fatalf("expected OPEN, got:\n%s", out)
	}
}

func TestPromiseStateRejectsMislayeredRecord(t *testing.T) {
	root := promiseStateRepo(t)
	writePromiseStateUnit(t, root, "web", "web.session_api", "", "session")
	webFP := promiseFingerprint(t, root, "web", "web.session_api")
	statePath, err := validationcache.PromiseStatePath(root, "web", "candidate")
	if err != nil {
		t.Fatal(err)
	}
	if err := validationcache.WritePromiseStateFile(statePath, validationcache.PromiseStateFile{
		Unit:       "web",
		Layer:      "stable",
		Promises:   []validationcache.PromisePin{{ID: "web.session_api", Fingerprint: webFP}},
		SourcePins: promiseSourcePinsFor(t, root, "web", "candidate"),
	}); err != nil {
		t.Fatal(err)
	}

	out := promiseStateText(t, root, "web", "candidate")
	if !strings.Contains(out, "promise OPEN") || !strings.Contains(out, `promise state layer is "stable", expected "candidate"`) {
		t.Fatalf("expected OPEN for a mislayered record, got:\n%s", out)
	}
}

func TestPromiseStateRejectsExtraDependencyPin(t *testing.T) {
	root := promiseStateRepo(t)
	writePromiseStateUnit(t, root, "auth", "auth.login_api", "", "login")
	writePromiseStateUnit(t, root, "other", "other.api", "", "other")
	writePromiseStateUnit(t, root, "web", "web.session_api", "auth.login_api", "session")
	webFP := promiseFingerprint(t, root, "web", "web.session_api")
	authFP := promiseFingerprint(t, root, "auth", "auth.login_api")
	otherFP := promiseFingerprint(t, root, "other", "other.api")
	statePath, err := validationcache.PromiseStatePath(root, "web", "candidate")
	if err != nil {
		t.Fatal(err)
	}
	if err := validationcache.WritePromiseStateFile(statePath, validationcache.PromiseStateFile{
		Unit:       "web",
		Layer:      "candidate",
		Promises:   []validationcache.PromisePin{{ID: "web.session_api", Fingerprint: webFP}},
		SourcePins: promiseSourcePinsFor(t, root, "web", "candidate"),
		Pins: []validationcache.PromisePin{
			{ID: "auth.login_api", Fingerprint: authFP},
			{ID: "other.api", Fingerprint: otherFP},
		},
	}); err != nil {
		t.Fatal(err)
	}

	out := promiseStateText(t, root, "web", "candidate")
	if !strings.Contains(out, "promise OPEN") || !strings.Contains(out, "dependency pin no longer declared: other.api") {
		t.Fatalf("expected OPEN for an extra dependency pin, got:\n%s", out)
	}
}

func TestPromiseStateRejectsDuplicateDependencyPin(t *testing.T) {
	root := promiseStateRepo(t)
	writePromiseStateUnit(t, root, "auth", "auth.login_api", "", "login")
	writePromiseStateUnit(t, root, "web", "web.session_api", "auth.login_api", "session")
	webFP := promiseFingerprint(t, root, "web", "web.session_api")
	authFP := promiseFingerprint(t, root, "auth", "auth.login_api")
	statePath, err := validationcache.PromiseStatePath(root, "web", "candidate")
	if err != nil {
		t.Fatal(err)
	}
	if err := validationcache.WritePromiseStateFile(statePath, validationcache.PromiseStateFile{
		Unit:       "web",
		Layer:      "candidate",
		Promises:   []validationcache.PromisePin{{ID: "web.session_api", Fingerprint: webFP}},
		SourcePins: promiseSourcePinsFor(t, root, "web", "candidate"),
		Pins: []validationcache.PromisePin{
			{ID: "auth.login_api", Fingerprint: authFP},
			{ID: "auth.login_api", Fingerprint: authFP},
		},
	}); err != nil {
		t.Fatal(err)
	}

	out := promiseStateText(t, root, "web", "candidate")
	if !strings.Contains(out, "promise OPEN") || !strings.Contains(out, `duplicate dependency pin "auth.login_api"`) {
		t.Fatalf("expected OPEN for a duplicate dependency pin, got:\n%s", out)
	}
}

func TestPromiseStateSourcePinStalesOnNarrativeChange(t *testing.T) {
	root := promiseStateRepo(t)
	writePromiseStateUnit(t, root, "web", "web.session_api", "", "session")
	specPath := filepath.Join(root, "docs/specs/units/candidate/unit_web.md")
	data, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	cid, ok := contenthash.NarrativeSourceCID(specpaths.NormalizeText(string(data)), "Narrative")
	if !ok {
		t.Fatal("fixture source anchor must resolve")
	}
	statePath, err := validationcache.PromiseStatePath(root, "web", "candidate")
	if err != nil {
		t.Fatal(err)
	}
	if err := validationcache.WritePromiseStateFile(statePath, validationcache.PromiseStateFile{
		Unit:     "web",
		Layer:    "candidate",
		Promises: []validationcache.PromisePin{{ID: "web.session_api", Fingerprint: promiseFingerprint(t, root, "web", "web.session_api")}},
		SourcePins: []validationcache.PromiseSourcePin{{
			ID: "web.session_api", Anchor: "Narrative", CID: cid,
		}},
	}); err != nil {
		t.Fatal(err)
	}
	report, err := computePromiseState(root, "web", "candidate")
	if err != nil {
		t.Fatal(err)
	}
	if report.Closure != "CLOSED" {
		t.Fatalf("recorded source pin must be fresh, got %s: %s", report.Closure, strings.Join(report.ClosureReasons, "; "))
	}

	edited := strings.Replace(string(data), "Narrative.\n", "Narrative changed.\n", 1)
	if edited == string(data) {
		t.Fatal("narrative edit did not apply")
	}
	if err := os.WriteFile(specPath, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	report, err = computePromiseState(root, "web", "candidate")
	if err != nil {
		t.Fatal(err)
	}
	if report.Closure != "REOPENED" {
		t.Fatalf("a changed source block must reopen the promise state, got %s: %s", report.Closure, strings.Join(report.ClosureReasons, "; "))
	}
	if !strings.Contains(strings.Join(report.ClosureReasons, "; "), "source block changed") {
		t.Fatalf("expected a source-block-changed reason, got %v", report.ClosureReasons)
	}
}

func TestPromiseStateMissingSourceIsOpen(t *testing.T) {
	root := promiseStateRepo(t)
	writePromiseStateUnit(t, root, "web", "web.session_api", "", "session")
	specPath := filepath.Join(root, "docs/specs/units/candidate/unit_web.md")
	data, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(data), "    source: [Narrative]\n", "", 1)
	if edited == string(data) {
		t.Fatal("source removal did not apply")
	}
	if err := os.WriteFile(specPath, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	report, err := computePromiseState(root, "web", "candidate")
	if err != nil {
		t.Fatal(err)
	}
	if report.Closure != "OPEN" || !strings.Contains(strings.Join(report.ClosureReasons, "; "), "promise schema failed") {
		t.Fatalf("a missing source must make the promise state OPEN, got %s: %v", report.Closure, report.ClosureReasons)
	}
}

func TestPromiseStateMissingItemSourceIsOpen(t *testing.T) {
	root := promiseStateRepo(t)
	writePromiseStateUnit(t, root, "web", "web.session_api", "", "session")
	specPath := filepath.Join(root, "docs/specs/units/candidate/unit_web.md")
	data, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(data),
		"    promise: web.session_api\n    source: [Narrative]\n    description:",
		"    promise: web.session_api\n    description:", 1)
	if edited == string(data) {
		t.Fatal("item source removal did not apply")
	}
	if err := os.WriteFile(specPath, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	report, err := computePromiseState(root, "web", "candidate")
	if err != nil {
		t.Fatal(err)
	}
	if report.Closure != "OPEN" || !strings.Contains(strings.Join(report.ClosureReasons, "; "), "acceptance item source check failed") {
		t.Fatalf("a missing item source must make the promise state OPEN, got %s: %v", report.Closure, report.ClosureReasons)
	}
}

func TestPublishReportsPriorContractConsumers(t *testing.T) {
	for _, contract := range []string{"login", "renewed"} {
		t.Run(contract, func(t *testing.T) {
			root := createCLITestRepo(t)
			validate := func(name string) {
				id := grPlan(t, root, "--gate", "validate", "--unit", name, "--target", "candidate")
				grSubmitValidateSessions(t, root, id, specpaths.CandidateUnitSpecFileRef(name))
				grFinalizeOK(t, root, id)
			}
			writeLayerPromiseUnit(t, root, "stable", "auth", "auth.login_api", "", "login")
			grWriteFile(t, root, "src/auth.go", "package auth\n")
			for _, name := range []string{"web", "app", "draft"} {
				writeLayerPromiseUnit(t, root, "candidate", name, name+".session_api", "auth.login_api", "session")
				grWriteFile(t, root, "src/"+name+".go", "package "+name+"\n")
				if name != "draft" {
					validate(name)
				}
			}
			currentVerifyFixture(t, root, "web", "candidate", "")
			writeLayerPromiseUnit(t, root, "candidate", "auth", "auth.login_api", "", contract)
			replaceInFile(t, filepath.Join(root, specpaths.CandidateUnitSpecFileRef("auth")), "Narrative.", "Revised narrative.")
			validate("auth")
			currentVerifyFixture(t, root, "auth", "candidate", "")
			out, err := publicationPromote(t, root, "unit", "auth")
			if err != nil {
				t.Fatalf("promote: %v\n%s", err, out)
			}
			for _, want := range []string{"web@candidate", "app@candidate", "auth.login_api", "impact_sync", "fresh --scope all"} {
				if strings.Contains(out, want) != (contract == "renewed") {
					t.Errorf("incorrect impact for %q:\n%s", want, out)
				}
			}
			if strings.Contains(out, "draft@candidate") {
				t.Fatalf("unpinned consumer reported as affected: %s", out)
			}
		})
	}
}

func TestPublishReportsPriorContractConsumersInBothLayers(t *testing.T) {
	root := createCLITestRepo(t)
	grWriteFile(t, root, "src/auth.go", "package auth\n")
	grWriteFile(t, root, "src/web.go", "package web\n")
	writeLayerPromiseUnit(t, root, "stable", "auth", "auth.login_api", "", "login")
	writeLayerPromiseUnit(t, root, "candidate", "auth", "auth.login_api", "", "login")
	// The same consumer unit exists and pins auth.login_api in both layers.
	oldAuthFP := promiseFingerprint(t, root, "auth", "auth.login_api")
	for _, layer := range []string{"candidate", "stable"} {
		writeLayerPromiseUnit(t, root, layer, "web", "web.session_api", "auth.login_api", "session")
		statePath, err := validationcache.PromiseStatePath(root, "web", layer)
		if err != nil {
			t.Fatal(err)
		}
		if err := validationcache.WritePromiseStateFile(statePath, validationcache.PromiseStateFile{
			Unit:  "web",
			Layer: layer,
			Pins:  []validationcache.PromisePin{{ID: "auth.login_api", Fingerprint: oldAuthFP}},
		}); err != nil {
			t.Fatal(err)
		}
	}
	writeLayerPromiseUnit(t, root, "candidate", "auth", "auth.login_api", "", "renewed")
	replaceInFile(t, filepath.Join(root, specpaths.CandidateUnitSpecFileRef("auth")), "Narrative.", "Revised narrative.")
	id := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitValidateSessions(t, root, id, specpaths.CandidateUnitSpecFileRef("auth"))
	grFinalizeOK(t, root, id)
	currentVerifyFixture(t, root, "auth", "candidate", "")
	out, err := publicationPromote(t, root, "unit", "auth")
	if err != nil {
		t.Fatalf("promote: %v\n%s", err, out)
	}
	for _, want := range []string{
		"web@candidate pinned the prior contract of auth.login_api",
		"web@stable pinned the prior contract of auth.login_api",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing layered impact %q:\n%s", want, out)
		}
	}
}

func TestFreshDoesNotIgnoreScopeWithDetail(t *testing.T) {
	root := createCLITestRepo(t)
	for _, flag := range []string{"--unit", "--rule"} {
		var out bytes.Buffer
		err := runFresh([]string{"--repo-root", root, "--scope", "stable", flag, "auth"}, &out, &out)
		if err == nil || !strings.Contains(err.Error(), "--scope") || strings.Contains(out.String(), "FRESHNESS REPORT") {
			t.Errorf("detail ignored scope for %s: %v: %s", flag, err, out.String())
		}
	}
}

func TestFreshAllSeparatesSameNamedLayers(t *testing.T) {
	root := createCLITestRepo(t)
	grWriteFile(t, root, "src/auth.go", "package auth\n")
	for _, layer := range []string{"stable", "candidate"} {
		writeLayerPromiseUnit(t, root, layer, "auth", "auth.login_api", "", "login")
	}
	id := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate")
	grSubmitValidateSessions(t, root, id, specpaths.CandidateUnitSpecFileRef("auth"))
	grFinalizeOK(t, root, id)
	currentVerifyFixture(t, root, "auth", "candidate", "")
	var out bytes.Buffer
	if err := runFresh([]string{"--repo-root", root, "--scope", "all"}, &out, &out); err != nil {
		t.Fatal(err)
	}
	candidate, stable, found := strings.Cut(strings.Join(strings.Fields(out.String()), " "), "STABLE UNITS")
	if !found || !strings.Contains(candidate, "auth validate: FRESH verify: FRESH") || !strings.Contains(stable, "auth validate: STALE verify: STALE") {
		t.Fatalf("candidate evidence must not confirm stable:\n%s", out.String())
	}
}
