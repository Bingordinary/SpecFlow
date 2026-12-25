package gaterun

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/judgments"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specpaths"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specvalidation"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/testsupport"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validatekeys"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validationcache"
)

// baselineStandard is the judging standard a fixture validate baseline
// records: the value gate-finalize writes for the same repository.
func testProtocolFor(t *testing.T, root, gate, targetKind string) string {
	t.Helper()
	testsupport.DeployStandard(t, root)
	return judgments.MustProtocol(root, gate, targetKind)
}

// testCodeProtocol is the deployed standard a public code record binds.
func testCodeProtocol(t *testing.T, root string) string {
	t.Helper()
	testsupport.DeployStandard(t, root)
	return judgments.MustVerifySessionFingerprint(root, judgments.ProtocolSessionCode)
}

// testItemProtocol is the deployed standard an acceptance-item record binds.
func testItemProtocol(t *testing.T, root string) string {
	t.Helper()
	testsupport.DeployStandard(t, root)
	return judgments.MustVerifySessionFingerprint(root, judgments.ProtocolSessionItem)
}

func baselineStandards(t *testing.T, repoRoot string) map[string]string {
	t.Helper()
	testsupport.DeployStandard(t, repoRoot)
	standards, err := ValidateUnitStandards(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	return standards
}

// promiseCacheFormat supplies the unit-cache promise fields for a fixture:
// the format marker for every unit cache, and the provider pins for a
// validate cache. A pass cache's pins are its freshness snapshot; a failure
// record's pins are its repair attribution snapshot.
func promiseCacheFormat(t *testing.T, root, unit, command, result string) (string, []validationcache.PromisePin, bool) {
	t.Helper()
	if command != GateValidate {
		return validationcache.PromisePinFormat, nil, false
	}
	pins := []validationcache.PromisePin{}
	data, err := os.ReadFile(filepath.Join(root, "docs/specs/units/candidate", "unit_"+unit+".md"))
	if err != nil {
		return validationcache.PromisePinFormat, pins, true
	}
	ids := specvalidation.PromiseDependencyIDs(string(data))
	if len(ids) == 0 {
		return validationcache.PromisePinFormat, pins, true
	}
	current, issues := specvalidation.PromiseFingerprintsForScope(root, specvalidation.PromiseScopeForLayer(TargetCandidate))
	if len(issues) > 0 {
		t.Fatalf("promise graph: %s", strings.Join(issues, "; "))
	}
	for _, id := range ids {
		fingerprint, ok := current[id]
		if !ok {
			t.Fatalf("dependency promise %q is unresolved", id)
		}
		pins = append(pins, validationcache.PromisePin{ID: id, Fingerprint: fingerprint})
	}
	return validationcache.PromisePinFormat, pins, true
}

// validateObjectBaseline derives the per-object catalog from the fixture unit
// spec. The catalog is the coverage record; no per-object verdict is stored.
func validateObjectBaseline(t *testing.T, repoRoot, unit string) []validatekeys.Key {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repoRoot, "docs/specs/units/candidate", "unit_"+unit+".md"))
	if err != nil {
		t.Fatal(err)
	}
	graph, err := validatekeys.Parse(unit, string(data))
	if err != nil {
		t.Fatal(err)
	}
	contract, err := validatekeys.DefaultContract()
	if err != nil {
		t.Fatal(err)
	}
	var evidenceBase string
	var evidenceSections []validatekeys.EvidenceSection
	recordPath := filepath.Join(repoRoot, "docs/specs/units/candidate/evidence", "unit_"+unit+".md")
	if recordData, err := os.ReadFile(recordPath); err == nil {
		base := "unit_" + unit
		evidenceBase = base
		parsed, err := validatekeys.ParseEvidenceRecord(base, string(recordData), graph)
		if err != nil {
			t.Fatal(err)
		}
		evidenceSections = parsed
	} else if !os.IsNotExist(err) {
		t.Fatal(err)
	}
	globalRules, err := specpaths.StableGlobalRuleIDs(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	return validatekeys.BuildCatalog(graph, validatekeys.CatalogInput{Unit: unit, Rules: globalRules, EvidenceBase: evidenceBase, EvidenceSections: evidenceSections}, contract).Keys
}

// filePresenceForKeys records whether each `file:` read resolves, matching the
// baseline finalize writes.
func filePresenceForKeys(t *testing.T, repoRoot string, keys []validatekeys.Key) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for _, key := range keys {
		for _, read := range key.Reads {
			if !strings.HasPrefix(read, "file:") {
				continue
			}
			path := strings.TrimPrefix(read, "file:")
			info, err := os.Stat(filepath.Join(repoRoot, filepath.FromSlash(path)))
			out[path] = err == nil && !info.IsDir()
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// writeValidateBaseline writes a validate cache for unit auth with the given
// result/blocking and per-check behaviour.
func writeValidateBaseline(t *testing.T, repoRoot string, entries []validationcache.FileEntry, result string, blocking bool, basis string) {
	t.Helper()
	writeValidateBaselineFor(t, repoRoot, "auth", entries, result, blocking, basis)
}

// writeValidateBaselineFor writes a validate cache for the named unit. Findings
// are the baseline's recorded findings (a pass cache carries P2/P3 advisories).
func writeValidateBaselineFor(t *testing.T, repoRoot, unit string, entries []validationcache.FileEntry, result string, blocking bool, basis string, findings ...Finding) {
	t.Helper()
	statuses := map[string]string{}
	for _, entry := range entries {
		for _, check := range entry.Checks {
			status := check.Status
			if status == "" {
				status = "pass"
			}
			statuses[check.Check] = status
		}
	}
	catalog := validateObjectBaseline(t, repoRoot, unit)
	objectStatus := map[string]string{}
	for _, object := range catalog {
		if statuses[object.Check] != "fail" {
			objectStatus[object.ID] = "pass"
			continue
		}
		bound := map[string]bool{}
		unbound := false
		for _, finding := range findings {
			for _, key := range BaselineFindingKeys(finding) {
				if key != object.Check {
					continue
				}
				if len(finding.AffectedObjects) == 0 {
					unbound = true
					continue
				}
				for _, id := range finding.AffectedObjects {
					bound[id] = true
				}
			}
		}
		if unbound || len(bound) == 0 || bound[object.ID] {
			objectStatus[object.ID] = "fail"
		} else {
			objectStatus[object.ID] = "pass"
		}
	}
	judgments, err := json.Marshal(JudgmentBaseline{SchemaVersion: validationcache.RecordStateSchemaValidate, LogicalStatus: statuses, ObjectStatus: objectStatus, Findings: findings, SynthesisDigest: "sha256:test", ValidateObjects: catalog, FilePresence: filePresenceForKeys(t, repoRoot, catalog)})
	if err != nil {
		t.Fatal(err)
	}
	pinFormat, pins, pinsSet := promiseCacheFormat(t, repoRoot, unit, GateValidate, result)
	_, err = validationcache.WriteCache(repoRoot, "unit", unit, validationcache.CacheWrite{
		Command:        "validate",
		Unit:           unit,
		Mode:           "full",
		Basis:          basis,
		Result:         result,
		Target:         "candidate",
		Blocking:       blocking,
		PinFormat:      pinFormat,
		PromisePins:    pins,
		PromisePinsSet: pinsSet,
		Standards:      baselineStandards(t, repoRoot),
		Timestamp:      "2026-01-01T00:00:00Z",
		Judgments:      string(judgments),
		Entries:        entries,
	})
	if err != nil {
		t.Fatal(err)
	}
}

// mainCheckMarkers lists every validate check as a cache check marker.
func mainCheckMarkers() []validationcache.CheckEntry {
	var checks []validationcache.CheckEntry
	for _, key := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", ClarityCheck} {
		checks = append(checks, validationcache.CheckEntry{Check: key})
	}
	return checks
}

// evidenceEntryWithChecks builds one evidence entry for path with the given
// check markers attached.
func evidenceEntryWithChecks(t *testing.T, root, path string, checks []validationcache.CheckEntry) validationcache.FileEntry {
	t.Helper()
	entry, err := validationcache.BuildEvidenceEntry(root, path)
	if err != nil {
		t.Fatal(err)
	}
	if entry == nil {
		t.Fatalf("no evidence entry resolves for %s", path)
	}
	entry.Checks = append(entry.Checks, checks...)
	return *entry
}

// coverageKeysOf lists a run's coverage keys in plan order.
func coverageKeysOf(run *Run) []string {
	var keys []string
	for _, ck := range run.Coverage {
		keys = append(keys, ck.Key)
	}
	return keys
}

func TestUnitValidateCoverageReadRefs(t *testing.T) {
	repoRoot := newValidateRepo(t)
	writeUnit(t, repoRoot, "candidate", "dep", "none", "none", "src/dep", "")
	writeRule(t, repoRoot, "candidate", "b_rule_http")
	writeUnit(t, repoRoot, "candidate", "auth", "dep", "b_rule_http", "src/auth", "")

	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeFull, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"external"} {
		spec, serr := BuildSessionSpec(repoRoot, run, []string{key})
		if serr != nil {
			t.Fatal(serr)
		}
		for _, ref := range []string{"unit:dep", "rule:b_rule_http"} {
			if !stringInSlice(spec.ReadRefs, ref) {
				t.Fatalf("%s session read refs = %v, want %s", key, spec.ReadRefs, ref)
			}
		}
	}
	for _, key := range []string{"document", "design", "acceptance"} {
		spec, serr := BuildSessionSpec(repoRoot, run, []string{key})
		if serr != nil {
			t.Fatal(serr)
		}
		for _, ref := range []string{"unit:dep", "rule:b_rule_http"} {
			if stringInSlice(spec.ReadRefs, ref) {
				t.Fatalf("%s session received unrelated logical ref %s: %v", key, ref, spec.ReadRefs)
			}
		}
	}
}

// TestUnitValidateExcludesCodeSurface pins issue #69's boundary: a unit validate
// run's input surface and every session read ref carry no implementation file.
// implementation_surface, affects.files, and affects.evidence_files are verify
// inputs — validate judges only their declarations, never their contents.
func TestUnitValidateExcludesCodeSurface(t *testing.T) {
	repoRoot := newRepo(t)
	writeUnit(t, repoRoot, "candidate", "auth", "none", "none", "src/auth",
		"    affects:\n      files:\n        - src/extra.go\n      evidence_files:\n        - peer/peer_test.go\n")
	writeFile(t, repoRoot, "src/auth/impl.go", "package auth\n")
	writeFile(t, repoRoot, "src/extra.go", "package auth\n")
	writeFile(t, repoRoot, "peer/peer_test.go", "package peer\n")

	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeFull, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"src/auth/impl.go", "src/extra.go", "peer/peer_test.go"} {
		if _, ok := refByRef(run, code); ok {
			t.Fatalf("validate input surface carries code file %q: %+v", code, run.Refs)
		}
		if _, ok := surfaceByPath(run, code); ok {
			t.Fatalf("validate run carries a code surface entry %q", code)
		}
	}
	for i := range run.Coverage {
		ck := run.Coverage[i]
		if ck.Kind != SessionKindChecks {
			continue
		}
		reads := coverageReadRefs(repoRoot, run, ck)
		for _, ref := range reads {
			if !isLogicalRef(ref) && strings.HasSuffix(ref, ".go") {
				t.Fatalf("%s validate group read refs carry a code file %q: %v", ck.Key, ref, reads)
			}
		}
	}
}

// TestUnitValidateExcludesUnrelatedPeers pins the one-way dependency direction:
// a unit validate reads its declared promise providers and rule_refs, never
// unrelated peers. Adding an unrelated unit in either layer must not change the
// target's input surface or its session read refs (issue #68).
func TestUnitValidateExcludesUnrelatedPeers(t *testing.T) {
	repoRoot := newValidateRepo(t)
	writeUnit(t, repoRoot, "candidate", "dep", "none", "none", "src/dep", "")
	writeRule(t, repoRoot, "candidate", "b_rule_http")
	writeUnit(t, repoRoot, "candidate", "auth", "dep", "b_rule_http", "src/auth", "")

	plan := func() *Run {
		t.Helper()
		run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeFull, nil, nil, nil, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return run
	}

	before := plan()
	writeUnit(t, repoRoot, "candidate", "peer_candidate", "none", "none", "src/peer_candidate", "")
	writeUnit(t, repoRoot, "stable", "peer_stable", "none", "none", "src/peer_stable", "")
	after := plan()

	for _, ref := range []string{"unit:peer_candidate", "unit:peer_stable"} {
		if _, ok := refByRef(after, ref); ok {
			t.Fatalf("unit validate read surface carries unrelated peer %s: %+v", ref, after.Refs)
		}
	}
	if len(before.Refs) != len(after.Refs) {
		t.Fatalf("adding unrelated peers changed the read surface: before=%+v after=%+v", before.Refs, after.Refs)
	}
	for i := range before.Refs {
		if !reflect.DeepEqual(before.Refs[i], after.Refs[i]) {
			t.Fatalf("adding unrelated peers changed read surface entry %d: before=%+v after=%+v", i, before.Refs, after.Refs)
		}
	}
	for _, key := range []string{"external"} {
		spec, err := BuildSessionSpec(repoRoot, after, []string{key})
		if err != nil {
			t.Fatal(err)
		}
		for _, ref := range []string{"unit:dep", "rule:b_rule_http"} {
			if !stringInSlice(spec.ReadRefs, ref) {
				t.Fatalf("%s session read refs = %v, want %s", key, spec.ReadRefs, ref)
			}
		}
		for _, ref := range spec.ReadRefs {
			if strings.HasPrefix(ref, "unit:peer_") {
				t.Fatalf("%s session received unrelated peer ref %s: %v", key, ref, spec.ReadRefs)
			}
		}
	}
}

func TestCandidateValidateRejectsUnresolvedRuleReference(t *testing.T) {
	root := newRepo(t)
	writeUnit(t, root, "candidate", "auth", "none", "b_rule_missing", "<pending>", "")
	_, err := Plan(root, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeFull, nil, nil, nil, time.Now())
	if err == nil || !strings.Contains(err.Error(), "b_rule_missing") {
		t.Fatalf("missing rule must fail precheck: %v", err)
	}
}

func TestLoadCarriedResultsAssociatesCrossFindingWithAffectedKey(t *testing.T) {
	repoRoot := newRepo(t)
	writeUnit(t, repoRoot, "candidate", "auth", "none", "none", "src", "")
	entry := evidenceEntryWithChecks(t, repoRoot, "docs/specs/units/candidate/unit_auth.md", mainCheckMarkers())
	statuses := map[string]string{}
	for _, key := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", ClarityCheck} {
		statuses[key] = "pass"
	}
	judgments, err := json.Marshal(JudgmentBaseline{
		SchemaVersion: validationcache.RecordStateSchemaValidate,
		LogicalStatus: statuses,
		Findings: []Finding{{
			ID:           "cross/F1",
			Severity:     "P2",
			Text:         "combined advisory",
			Detail:       "[P2] combined advisory (actionable)\n  recommendation: resolve it",
			SourceKey:    CrossKey,
			AffectedKeys: []string{"1"},
		}},
		SynthesisDigest: "sha256:test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validationcache.WriteCache(repoRoot, "unit", "auth", validationcache.CacheWrite{
		Command:        GateValidate,
		Unit:           "auth",
		Mode:           ModeFull,
		Basis:          ModeFull,
		Result:         "pass",
		Target:         TargetCandidate,
		Timestamp:      "2026-01-01T00:00:00Z",
		PinFormat:      validationcache.PromisePinFormat,
		PromisePins:    []validationcache.PromisePin{},
		PromisePinsSet: true,
		Judgments:      string(judgments),
		Entries:        []validationcache.FileEntry{entry},
	}); err != nil {
		t.Fatal(err)
	}

	results, err := loadCarriedResults(repoRoot, &Run{Gate: GateValidate, TargetKind: TargetKindUnit, TargetName: "auth"}, []string{"1", "2"})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 || len(results[0].Findings) != 1 || results[0].Findings[0].ID != "cross/F1" {
		t.Fatalf("expected the cross finding on affected key 1, got %+v", results)
	}
	if len(results[1].Findings) != 0 {
		t.Fatalf("unaffected key 2 must not carry the cross finding, got %+v", results[1].Findings)
	}
}

func TestLoadCarriedResultsRejectsOldJudgmentSchema(t *testing.T) {
	repoRoot := newRepo(t)
	writeUnit(t, repoRoot, "candidate", "auth", "none", "none", "src", "")
	entry := evidenceEntryWithChecks(t, repoRoot, "docs/specs/units/candidate/unit_auth.md", mainCheckMarkers())
	judgments, err := json.Marshal(JudgmentBaseline{
		SchemaVersion:   1,
		LogicalStatus:   map[string]string{"1": "pass"},
		SynthesisDigest: "sha256:test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validationcache.WriteCache(repoRoot, "unit", "auth", validationcache.CacheWrite{
		Command:        GateValidate,
		Unit:           "auth",
		Mode:           ModeFull,
		Result:         "pass",
		Target:         TargetCandidate,
		Timestamp:      "2026-01-01T00:00:00Z",
		PinFormat:      validationcache.PromisePinFormat,
		PromisePins:    []validationcache.PromisePin{},
		PromisePinsSet: true,
		Judgments:      string(judgments),
		Entries:        []validationcache.FileEntry{entry},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := loadCarriedResults(repoRoot, &Run{Gate: GateValidate, TargetKind: TargetKindUnit, TargetName: "auth"}, []string{"1"}); err == nil || !strings.Contains(err.Error(), "run the full command") {
		t.Fatalf("expected a non-current schema to require a full run, got %v", err)
	}
}

func TestPlanCommandRendersRunnableTargets(t *testing.T) {
	unit := &Run{Gate: GateValidate, TargetKind: TargetKindUnit, TargetName: "auth", Target: TargetCandidate}
	rule := &Run{Gate: GateValidate, TargetKind: TargetKindRule, TargetName: "frontmatter", Target: TargetCandidate}

	if got, want := PlanCommand(unit, ModeFull), "`specflowctl gate-plan --gate validate --unit auth --target candidate --relationships <names|none> --mode full`"; got != want {
		t.Fatalf("unit full command = %s, want %s", got, want)
	}
	if got, want := PlanCommand(unit, ModeDelta), "`specflowctl gate-plan --gate validate --unit auth --target candidate --relationships <names|none> --mode delta`"; got != want {
		t.Fatalf("unit delta command = %s, want %s", got, want)
	}
	if got, want := PlanCommand(rule, ModeFull), "`specflowctl gate-plan --gate validate --rule frontmatter --target candidate --mode full`"; got != want {
		t.Fatalf("rule full command = %s, want %s", got, want)
	}
}

// TestDeltaPlanFailureRecordDerivesRepair verifies that a unit validate
// failure record is a repair baseline: the failed check's objects re-run
// fully, unchanged pass checks carry, and the record's local P0/P1 finding is
// injected. It also keeps the missing-baseline refusal intact.
func TestDeltaPlanFailureRecordDerivesRepair(t *testing.T) {
	repoRoot := newValidateRepo(t)
	writeUnit(t, repoRoot, "candidate", "auth", "none", "none", "src", "")

	if _, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now()); err == nil || !strings.Contains(err.Error(), "no baseline cache") {
		t.Fatalf("expected a missing-baseline error, got %v", err)
	} else if !strings.Contains(err.Error(), "--relationships <names|none>") || !strings.Contains(err.Error(), "--mode full") {
		t.Fatalf("the missing-baseline guidance must print a runnable full-run plan, got %v", err)
	}

	checks := mainCheckMarkers()
	for i := range checks {
		checks[i].Status = "pass"
		if checks[i].Check == "5" {
			checks[i].Status = "fail"
		}
	}
	entry := evidenceEntryWithChecks(t, repoRoot, "docs/specs/units/candidate/unit_auth.md", checks)
	finding := Finding{
		ID: "baseline/acceptance/F1", Severity: "P1", Text: "fixture check 5 finding",
		Detail: "fixture detail", SourceKey: "5", AffectedKeys: []string{"5"},
	}
	writeValidateBaselineFor(t, repoRoot, "auth", []validationcache.FileEntry{entry}, "fail", true, "full", finding)

	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if run.Mode != ModeRepair {
		t.Fatalf("a unit validate failure record must derive a repair, got mode %q", run.Mode)
	}
	if got, want := strings.Join(coverageKeysOf(run), ","), "acceptance"; got != want {
		t.Fatalf("repair coverage = %s, want %s (carried %v)", got, want, run.CarriedKeys)
	}
	if len(run.BaselineFindings) != 1 || run.BaselineFindings[0].ID != finding.ID {
		t.Fatalf("expected the failure record's local finding injected, got %v", run.BaselineFindings)
	}
	for _, object := range run.ValidateObjects {
		if object.Check == "5" && !stringInSlice(run.RerunObjects, object.ID) {
			t.Fatalf("every Check 5 object must re-run, missing %s in %v", object.ID, run.RerunObjects)
		}
	}
	for _, key := range []string{"1", "2", "3", "4", "6", "7", "8", "9", ClarityCheck} {
		if !stringInSlice(run.CarriedKeys, key) {
			t.Fatalf("pass check %s must carry, got %v", key, run.CarriedKeys)
		}
	}
	notices := strings.Join(run.Notices, " ")
	if !strings.Contains(notices, "validate repair") || !strings.Contains(notices, "repair cost") {
		t.Fatalf("expected the repair scope and cost notices, got %v", run.Notices)
	}
	if !strings.Contains(notices, fmt.Sprintf("%d object(s) re-run", len(run.RerunObjects))) {
		t.Fatalf("the plan must report the final re-run object count (%d), got %v", len(run.RerunObjects), run.Notices)
	}
}

// TestDeltaPlanRepairAttributesProviderByPromisePins verifies that a failure
// record's promise pins are the repair attribution surface: a provider
// narrative edit keeps the repair local (the provider spec is excluded from
// the change set and the Check 7 objects carry), while a provider contract
// edit re-runs the objects that read that provider promise instead of
// escalating to the full scope.
func TestDeltaPlanRepairAttributesProviderByPromisePins(t *testing.T) {
	repoRoot := newValidateRepo(t)
	writeUnit(t, repoRoot, "candidate", "dep", "none", "none", "src/dep", "")
	writeUnit(t, repoRoot, "stable", "dep", "none", "none", "src/dep", "")
	writeUnit(t, repoRoot, "candidate", "auth", "dep", "none", "src/auth", "")

	checks := mainCheckMarkers()
	for i := range checks {
		checks[i].Status = "pass"
		if checks[i].Check == "5" {
			checks[i].Status = "fail"
		}
	}
	mainEntry := evidenceEntryWithChecks(t, repoRoot, "docs/specs/units/candidate/unit_auth.md", checks)
	providerEntry, err := validationcache.BuildEvidenceEntry(repoRoot, "unit:dep")
	if err != nil || providerEntry == nil {
		t.Fatalf("build provider entry: %v", err)
	}
	stableProviderEntry, err := validationcache.BuildEvidenceEntry(repoRoot, "docs/specs/units/stable/unit_dep.md")
	if err != nil || stableProviderEntry == nil {
		t.Fatalf("build stable provider entry: %v", err)
	}
	finding := Finding{
		ID: "baseline/acceptance/F1", Severity: "P1", Text: "fixture check 5 finding",
		Detail: "fixture detail", SourceKey: "5", AffectedKeys: []string{"5"},
	}
	writeValidateBaselineFor(t, repoRoot, "auth",
		[]validationcache.FileEntry{mainEntry, *providerEntry, *stableProviderEntry},
		"fail", true, "full", finding)

	// The provider is promoted: the candidate spec disappears and the stable
	// spec's narrative changes. The contract fingerprint is unchanged.
	if err := os.Remove(filepath.Join(repoRoot, "docs/specs/units/candidate/unit_dep.md")); err != nil {
		t.Fatal(err)
	}
	editFixtureFile(t, filepath.Join(repoRoot, "docs/specs/units/stable/unit_dep.md"), "Prose.", "Prose rewritten.")

	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if run.Mode != ModeRepair {
		t.Fatalf("a provider narrative edit must keep the repair, got mode %q (notices %v)", run.Mode, run.Notices)
	}
	notices := strings.Join(run.Notices, " ")
	if !strings.Contains(notices, "validate repair") {
		t.Fatalf("expected a repair notice, got %v", run.Notices)
	}
	if strings.Contains(notices, "not part of the unit's own spec union") {
		t.Fatalf("the provider pin must attribute the comparison copy, got %v", run.Notices)
	}
	if !stringInSlice(run.CarriedKeys, "7") {
		t.Fatalf("check 7 must carry over a provider narrative edit, got %v", run.CarriedKeys)
	}
	for _, object := range run.ValidateObjects {
		if object.Check == "7" && stringInSlice(run.RerunObjects, object.ID) {
			t.Fatalf("check 7 object %s must carry over a provider narrative edit", object.ID)
		}
	}

	// A provider contract change is a promise-level change: the objects that
	// read provider:dep.core re-run, still under the repair.
	editFixtureFile(t, filepath.Join(repoRoot, "docs/specs/units/stable/unit_dep.md"), "{invariants: [core]}", "{invariants: [core changed]}")
	run, err = Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if run.Mode != ModeRepair {
		t.Fatalf("a provider contract change must stay a repair, got mode %q (notices %v)", run.Mode, run.Notices)
	}
	rerunCheck7 := false
	for _, object := range run.ValidateObjects {
		if object.Check == "7" && stringInSlice(run.RerunObjects, object.ID) {
			rerunCheck7 = true
		}
	}
	if !rerunCheck7 {
		t.Fatalf("a provider contract change must re-run the Check 7 objects, got rerun %v", run.RerunObjects)
	}
	if strings.Contains(strings.Join(run.Notices, " "), "not part of the unit's own spec union") {
		t.Fatalf("the promise pin must attribute the provider contract change, got %v", run.Notices)
	}
}

// editFixtureFile replaces one occurrence of old with new in place.
func editFixtureFile(t *testing.T, path, old, new string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	updated := strings.Replace(string(data), old, new, 1)
	if updated == string(data) {
		t.Fatalf("fixture edit did not apply in %s: %q", path, old)
	}
	if err := os.WriteFile(path, []byte(updated), 0644); err != nil {
		t.Fatal(err)
	}
}

// TestDeltaPlanRepairCarriesUnchangedPassChecks verifies the repair's carry
// rule: a pass check whose objects are unchanged keeps its recorded verdict,
// while the failed check's objects all re-run.
func TestDeltaPlanRepairCarriesUnchangedPassChecks(t *testing.T) {
	repoRoot := newRepo(t)
	writeUnitItemsSpec(t, repoRoot, "auth.core")

	checks := mainCheckMarkers()
	for i := range checks {
		checks[i].Status = "pass"
		switch checks[i].Check {
		case "3":
			checks[i].Status = "carried"
		case "5":
			checks[i].Status = "fail"
		}
	}
	entry := evidenceEntryWithChecks(t, repoRoot, "docs/specs/units/candidate/unit_auth.md", checks)
	finding := Finding{
		ID: "baseline/acceptance/F1", Severity: "P1", Text: "fixture check 5 finding",
		Detail: "fixture detail", SourceKey: "5", AffectedKeys: []string{"5"},
	}
	writeValidateBaselineFor(t, repoRoot, "auth", []validationcache.FileEntry{entry}, "fail", true, "delta", finding)

	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if run.Mode != ModeRepair {
		t.Fatalf("a failure record must derive a repair, got %q", run.Mode)
	}
	if got, want := strings.Join(coverageKeysOf(run), ","), "acceptance"; got != want {
		t.Fatalf("repair coverage = %s, want %s (carried %v)", got, want, run.CarriedKeys)
	}
	if !stringInSlice(run.CarriedKeys, "3") {
		t.Fatalf("the unchanged carried check 3 must stay carried, got %v", run.CarriedKeys)
	}
	for _, object := range run.ValidateObjects {
		if object.Check == "5" && !stringInSlice(run.RerunObjects, object.ID) {
			t.Fatalf("every Check 5 object must re-run, missing %s in %v", object.ID, run.RerunObjects)
		}
	}
}

// TestDeltaPlanRepairBoundFindingForcesOnlyBoundObjects verifies object-level
// finding attribution: a failed check whose finding names concrete objects
// re-runs only those objects, while other objects of the same check carry.
func TestDeltaPlanRepairBoundFindingForcesOnlyBoundObjects(t *testing.T) {
	repoRoot := newRepo(t)
	writeUnitItemsSpec(t, repoRoot, "auth.one", "auth.two")

	checks := mainCheckMarkers()
	for i := range checks {
		checks[i].Status = "pass"
		if checks[i].Check == "5" {
			checks[i].Status = "fail"
		}
	}
	entry := evidenceEntryWithChecks(t, repoRoot, "docs/specs/units/candidate/unit_auth.md", checks)
	finding := Finding{
		ID: "baseline/acceptance/F1", Severity: "P1", Resolution: "actionable",
		Text: "fixture check 5 finding", Detail: "fixture detail",
		SourceKey: "5", AffectedKeys: []string{"5"},
		AffectedObjects: []string{"item:auth.one:substance"},
	}
	writeValidateBaselineFor(t, repoRoot, "auth", []validationcache.FileEntry{entry}, "fail", true, "full", finding)

	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if run.Mode != ModeRepair {
		t.Fatalf("a failure record must derive a repair, got %q", run.Mode)
	}
	if len(run.RerunObjects) != 1 || run.RerunObjects[0] != "item:auth.one:substance" {
		t.Fatalf("bound finding must force only item:auth.one:substance, got %v", run.RerunObjects)
	}
	notices := strings.Join(run.Notices, " ")
	if strings.Contains(notices, "re-run all their objects") {
		t.Fatalf("a bound finding must not claim the whole check re-runs: %v", run.Notices)
	}
	if !strings.Contains(notices, "check 5 (1 of") {
		t.Fatalf("the repair notice must report the forced fraction, got %v", run.Notices)
	}
}

// writeUnitItemsSpecPadded writes the item fixture with a large Narrative
// paragraph so content-defined chunk boundaries fall inside the spec. Adding
// or removing an item at the end then localizes the change report to the tail
// chunk instead of rewriting the whole small file as one chunk.
func writeUnitItemsSpecPadded(t *testing.T, repoRoot string, itemIDs ...string) string {
	t.Helper()
	path := writeUnitItemsSpec(t, repoRoot, itemIDs...)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	filler := strings.Repeat("Narrative filler sentence for stable content-defined chunk boundaries. ", 100)
	updated := strings.Replace(string(data), "Prose.", "Prose. "+filler, 1)
	if updated == string(data) {
		t.Fatal("padded fixture edit did not apply")
	}
	if err := os.WriteFile(path, []byte(updated), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestDeltaPlanRepairStructureChangeRerunsChangedObjects verifies the repair's
// object-level structural rule: adding an acceptance item keeps the repair,
// re-runs the new item's objects and the objects that read the changed whole
// unit, and carries the unchanged objects of the existing items. A carried
// check that gains a new object re-runs that object through its group instead
// of failing the whole plan.
func TestDeltaPlanRepairStructureChangeRerunsChangedObjects(t *testing.T) {
	repoRoot := newRepo(t)
	var ids []string
	for i := 1; i <= 20; i++ {
		ids = append(ids, fmt.Sprintf("auth.item%02d", i))
	}
	writeUnitItemsSpecPadded(t, repoRoot, ids...)

	checks := mainCheckMarkers()
	for i := range checks {
		checks[i].Status = "pass"
		if checks[i].Check == "3" {
			checks[i].Status = "fail"
		}
		if checks[i].Check == "5" {
			checks[i].Status = "carried"
		}
	}
	entry := evidenceEntryWithChecks(t, repoRoot, "docs/specs/units/candidate/unit_auth.md", checks)
	finding := Finding{
		ID: "baseline/design/F1", Severity: "P1", Text: "fixture check 3 finding",
		Detail: "fixture detail", SourceKey: "3", AffectedKeys: []string{"3"},
	}
	writeValidateBaselineFor(t, repoRoot, "auth", []validationcache.FileEntry{entry}, "fail", true, "delta", finding)

	// Add one acceptance item after the record: the current catalog gains the
	// new item's objects, while the existing items' own objects are unchanged.
	ids = append(ids, "auth.item21")
	writeUnitItemsSpecPadded(t, repoRoot, ids...)

	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if run.Mode != ModeRepair {
		t.Fatalf("a catalog addition must keep the repair, got mode %q (notices %v)", run.Mode, run.Notices)
	}
	notices := strings.Join(run.Notices, " ")
	if strings.Contains(notices, "per-object catalog changed") {
		t.Fatalf("a catalog addition must not trigger the old structural full-scope upgrade: %v", run.Notices)
	}
	newObjectFound, carriedObjectFound := false, false
	for _, object := range run.ValidateObjects {
		if strings.HasPrefix(object.ID, "item:auth.item21") {
			newObjectFound = true
			if !stringInSlice(run.RerunObjects, object.ID) {
				t.Fatalf("new object %s must re-run, got %v", object.ID, run.RerunObjects)
			}
		}
		if object.ID == "item:auth.item01:substance" && !stringInSlice(run.RerunObjects, object.ID) {
			carriedObjectFound = true
		}
	}
	if !newObjectFound {
		t.Fatalf("the current catalog carries no object for the new item: %+v", run.ValidateObjects)
	}
	if !carriedObjectFound {
		t.Fatalf("an unchanged object of an existing item must carry, got rerun %v", run.RerunObjects)
	}
	if len(run.RerunObjects) >= len(run.ValidateObjects) {
		t.Fatalf("the repair must carry at least one object, rerun %d of %d", len(run.RerunObjects), len(run.ValidateObjects))
	}
	if !strings.Contains(notices, "forced check(s) check 3") {
		t.Fatalf("the repair notice must name the forced check and its object count, got %v", run.Notices)
	}
}

// TestDeltaPlanRepairStructureRemovalKeepsRepair verifies the removal half of
// the object-level structural rule: deleting an acceptance item keeps the
// repair, drops the deleted item's objects, and carries unchanged objects of
// the remaining items.
func TestDeltaPlanRepairStructureRemovalKeepsRepair(t *testing.T) {
	repoRoot := newRepo(t)
	var ids []string
	for i := 1; i <= 20; i++ {
		ids = append(ids, fmt.Sprintf("auth.item%02d", i))
	}
	writeUnitItemsSpecPadded(t, repoRoot, ids...)

	checks := mainCheckMarkers()
	for i := range checks {
		checks[i].Status = "pass"
		if checks[i].Check == "3" {
			checks[i].Status = "fail"
		}
	}
	entry := evidenceEntryWithChecks(t, repoRoot, "docs/specs/units/candidate/unit_auth.md", checks)
	finding := Finding{
		ID: "baseline/design/F1", Severity: "P1", Text: "fixture check 3 finding",
		Detail: "fixture detail", SourceKey: "3", AffectedKeys: []string{"3"},
	}
	writeValidateBaselineFor(t, repoRoot, "auth", []validationcache.FileEntry{entry}, "fail", true, "delta", finding)

	// Remove the last item after the failure record.
	ids = ids[:19]
	writeUnitItemsSpecPadded(t, repoRoot, ids...)

	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if run.Mode != ModeRepair {
		t.Fatalf("a catalog removal must keep the repair, got mode %q (notices %v)", run.Mode, run.Notices)
	}
	carriedObjectFound := false
	for _, object := range run.ValidateObjects {
		if strings.HasPrefix(object.ID, "item:auth.item20") {
			t.Fatalf("the removed item's object %s must leave the current catalog", object.ID)
		}
		if object.ID == "item:auth.item01:substance" && !stringInSlice(run.RerunObjects, object.ID) {
			carriedObjectFound = true
		}
	}
	if !carriedObjectFound {
		t.Fatalf("an unchanged object of a remaining item must carry, got rerun %v", run.RerunObjects)
	}
	if len(run.RerunObjects) >= len(run.ValidateObjects) {
		t.Fatalf("the repair must carry at least one object, rerun %d of %d", len(run.RerunObjects), len(run.ValidateObjects))
	}
}

// TestValidateObjectMissingReadRefReruns pins the fail-closed missing-region
// rule: a baseline object whose read ref no longer resolves in the current
// document re-runs instead of treating the missing region as unchanged.
func TestValidateObjectMissingReadRefReruns(t *testing.T) {
	repoRoot := newValidateRepo(t)
	writeUnit(t, repoRoot, "candidate", "auth", "none", "none", "src", "")
	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeFull, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	fake := validatekeys.Key{ID: "section:Ghost:structure", Family: validatekeys.FamilySection, Check: "1", Reads: []string{"section:Ghost"}}
	run.ValidateObjects = append(run.ValidateObjects, fake)
	state := JudgmentBaseline{ValidateObjects: append([]validatekeys.Key(nil), run.ValidateObjects...)}
	d, err := NewDerivation(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := d.selectValidateObjectScope(run, state, &validationcache.ChangeReport{})
	if err != nil {
		t.Fatal(err)
	}
	if !scope.RerunObjects[fake.ID] {
		t.Fatalf("a missing section ref must re-run the object, got scope %+v", scope.RerunObjects)
	}
}

// TestDeltaPlanRepairEveryObjectRerunsCoversFullScope verifies the cost floor:
// when the failure record forces every object, the repair is not cheaper than
// the full run and the plan upgrades.
func TestDeltaPlanRepairEveryObjectRerunsCoversFullScope(t *testing.T) {
	repoRoot := newRepo(t)
	writeUnitItemsSpec(t, repoRoot, "auth.core")

	checks := mainCheckMarkers()
	for i := range checks {
		checks[i].Status = "fail"
	}
	entry := evidenceEntryWithChecks(t, repoRoot, "docs/specs/units/candidate/unit_auth.md", checks)
	finding := Finding{
		ID: "baseline/acceptance/F1", Severity: "P1", Text: "fixture check 5 finding",
		Detail: "fixture detail", SourceKey: "5", AffectedKeys: []string{"5"},
	}
	writeValidateBaselineFor(t, repoRoot, "auth", []validationcache.FileEntry{entry}, "fail", true, "delta", finding)

	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if run.Mode != ModeFull {
		t.Fatalf("an all-failed repair must cover the full scope, got mode %q (coverage %v)", run.Mode, coverageKeysOf(run))
	}
	if !strings.Contains(strings.Join(run.Notices, " "), "every object re-runs in the repair") {
		t.Fatalf("expected the every-object repair notice, got %v", run.Notices)
	}
	if !strings.Contains(strings.Join(run.Notices, " "), "forced check(s):") {
		t.Fatalf("the every-object upgrade notice must name the forced checks, got %v", run.Notices)
	}
}

// TestDeltaPlanRepairCostUpgradeReportsCarriedWork verifies the cost upgrade
// disclosure: when the repair touches every coverage group and gives up only a
// few carried objects, the plan still upgrades to full but reports the cost
// inputs and the checks/objects it would have carried.
func TestDeltaPlanRepairCostUpgradeReportsCarriedWork(t *testing.T) {
	repoRoot := newRepo(t)
	writeUnitItemsSpec(t, repoRoot, "auth.one")
	main := "docs/specs/units/candidate/unit_auth.md"
	evidence := "docs/specs/units/candidate/evidence/unit_auth.md"
	writeFile(t, repoRoot, evidence, "---\nunit: auth\n---\n\n## auth.one observed\n\nKeys:\n  - item:auth.one\n\nObserved behavior.\n")

	checks := mainCheckMarkers()
	for i := range checks {
		checks[i].Status = "fail"
		if checks[i].Check == "4" {
			checks[i].Status = "pass"
		}
	}
	entries := []validationcache.FileEntry{
		evidenceEntryWithChecks(t, repoRoot, main, checks),
		evidenceEntryWithChecks(t, repoRoot, evidence, nil),
	}
	finding := Finding{
		ID: "baseline/acceptance/F1", Severity: "P1", Text: "fixture check 5 finding",
		Detail: "fixture detail", SourceKey: "5", AffectedKeys: []string{"5"},
	}
	writeValidateBaselineFor(t, repoRoot, "auth", entries, "fail", true, "full", finding)

	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if run.Mode != ModeFull {
		t.Fatalf("the cost upgrade must cover the full scope, got mode %q (coverage %v)", run.Mode, coverageKeysOf(run))
	}
	notices := strings.Join(run.Notices, " ")
	for _, want := range []string{"estimated cost", "re-run object(s)", "full session(s)", "forced check(s):", "would have carried check(s): check 4"} {
		if !strings.Contains(notices, want) {
			t.Fatalf("expected the cost upgrade notice to contain %q, got %v", want, run.Notices)
		}
	}
}

// TestDeltaPlanRepairDefectiveStatusMapCoversFullScope verifies the repair's
// fail-closed status-map rule: a failure record whose per-check statuses are
// absent cannot say which judgments failed, so the plan covers the full scope.
func TestDeltaPlanRepairDefectiveStatusMapCoversFullScope(t *testing.T) {
	repoRoot := newValidateRepo(t)
	writeUnit(t, repoRoot, "candidate", "auth", "none", "none", "src", "")
	entry := evidenceEntryWithChecks(t, repoRoot, "docs/specs/units/candidate/unit_auth.md", mainCheckMarkers())
	writeValidateBaseline(t, repoRoot, []validationcache.FileEntry{entry}, "fail", true, "full")

	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if run.Mode != ModeFull {
		t.Fatalf("a defective status map must cover the full scope, got mode %q (coverage %v)", run.Mode, coverageKeysOf(run))
	}
	if !strings.Contains(strings.Join(run.Notices, " "), "incomplete per-check status map") {
		t.Fatalf("expected the status-map defect notice, got %v", run.Notices)
	}
}

// TestVerifyDeltaRejectsConflictingBaseline verifies that a verify baseline
// whose result and blocking declarations disagree is rejected instead of being
// accepted as a pass baseline.
func TestVerifyDeltaRejectsConflictingBaseline(t *testing.T) {
	repoRoot := newRepo(t)
	writeUnit(t, repoRoot, "candidate", "auth", "none", "none", "src", "")
	writeFile(t, repoRoot, "src/main.go", "package main\n")
	entry := evidenceEntryWithChecks(t, repoRoot, "docs/specs/units/candidate/unit_auth.md", mainCheckMarkers())

	writeGateBaseline(t, repoRoot, "verify", "fail", "full", false, []validationcache.FileEntry{entry}, map[string]string{"1": "fail"})
	if _, err := Plan(repoRoot, GateVerify, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now()); err == nil || !strings.Contains(err.Error(), "declarations conflict") {
		t.Fatalf("expected a fail/non-blocking verify baseline to be rejected, got %v", err)
	}

	writeGateBaseline(t, repoRoot, "verify", "pass", "full", true, []validationcache.FileEntry{entry}, map[string]string{"1": "pass"})
	if _, err := Plan(repoRoot, GateVerify, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now()); err == nil || !strings.Contains(err.Error(), "declarations conflict") {
		t.Fatalf("expected a pass/blocking verify baseline to be rejected, got %v", err)
	}
}

// writeUnitItemsSpec writes a unit spec with the given acceptance item ids.
// The items declare implementation_surface src, so the helper also creates a
// real file there — verify planning rejects a surface that does not
// resolve.
func writeUnitItemsSpec(t *testing.T, repoRoot string, itemIDs ...string) string {
	t.Helper()
	writeFile(t, repoRoot, "src/main.go", "package main\n")
	specPath := filepath.Join(repoRoot, "docs/specs/units/candidate", "unit_auth.md")
	if err := os.MkdirAll(filepath.Dir(specPath), 0755); err != nil {
		t.Fatal(err)
	}
	content := "---\nid: auth\nrule_refs: none\n---\n\n# auth\n\n" +
		"## Design Narrative\n### Narrative\n\nProse.\n\n" +
		"## Promises\n\npromises:\n  - id: auth.core\n    summary: Core contract.\n    source: [Narrative]\n    contract: {invariants: [core]}\n\n" +
		"## Acceptance Items\n\nacceptance_item_set:\n"
	for _, id := range itemIDs {
		content += "  - id: " + id + "\n    promise: auth.core\n    source: [Narrative]\n    description: Given a caller, When invoked, Then it satisfies " + id + ".\n    verification_type: testable\n    verification_surface: api\n    implementation_surface: src\n    verification_method: test\n    pass_condition: Passes.\n    runnable: yes\n"
	}
	if err := os.WriteFile(specPath, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return specPath
}

// writeGateBaseline writes a unit gate baseline cache with the given logical
// statuses.
func writeGateBaseline(t *testing.T, repoRoot, command, result, basis string, blocking bool, entries []validationcache.FileEntry, statuses map[string]string, designAnchors ...[]string) {
	t.Helper()
	state := JudgmentBaseline{SchemaVersion: validationcache.RecordStateSchemaValidate, LogicalStatus: statuses, SynthesisDigest: "sha256:test"}
	if command == GateVerify {
		entries, state = buildVerifyBaselineFixture(t, repoRoot, entries, statuses, designAnchors...)
	}
	judgments, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	pinFormat, pins, pinsSet := promiseCacheFormat(t, repoRoot, "auth", command, result)
	w := validationcache.CacheWrite{
		Command:        command,
		Unit:           "auth",
		Mode:           "full",
		Basis:          basis,
		Result:         result,
		Target:         TargetCandidate,
		Blocking:       blocking,
		Timestamp:      "2026-01-01T00:00:00Z",
		Judgments:      string(judgments),
		Entries:        entries,
		PinFormat:      pinFormat,
		PromisePins:    pins,
		PromisePinsSet: pinsSet,
	}
	if command == GateValidate {
		w.Standards = baselineStandards(t, repoRoot)
	}
	if _, err := validationcache.WriteCache(repoRoot, "unit", "auth", w); err != nil {
		t.Fatal(err)
	}
}

// TestVerifyCoverageUnionsLenses verifies a merged verify plan covers the
// alignment items and the declared code files, each tagged with its lens.
func TestVerifyCoverageUnionsLenses(t *testing.T) {
	repoRoot := newRepo(t)
	writeUnitItemsSpec(t, repoRoot, "auth.core", "auth.aux")

	run, err := Plan(repoRoot, GateVerify, TargetKindUnit, "auth", TargetCandidate, ModeFull, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, ck := range run.Coverage {
		got[ck.Key] = ck.Lens
	}
	want := map[string]string{"item:auth:auth.core": LensAlignment, "item:auth:auth.aux": LensAlignment, "unit:auth": LensAlignment, "code:src/main.go": LensQuality, "design:auth:src/main.go": LensQuality, "architecture:auth": LensQuality}
	if len(got) != len(want) {
		t.Fatalf("coverage = %v, want %v", got, want)
	}
	for key, lens := range want {
		if got[key] != lens {
			t.Fatalf("coverage key %q lens = %q, want %q (coverage %v)", key, got[key], lens, got)
		}
	}
}

// TestPlanDerivesValidateObjectCatalog pins the per-object catalog a unit
// validate plan records. The catalog is derived from the spec's existing
// item/promise/source fields, not from a new map.
func TestPlanDerivesValidateObjectCatalog(t *testing.T) {
	repoRoot := newRepo(t)
	writeUnitItemsSpec(t, repoRoot, "auth.core", "auth.aux")

	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeFull, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(run.ValidateObjects) == 0 {
		t.Fatal("expected a per-object validate catalog")
	}
	found := false
	for _, object := range run.ValidateObjects {
		if object.ID == "item:auth.core:substance" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("catalog does not contain item:auth.core:substance: %+v", run.ValidateObjects)
	}
}

// TestValidateSessionCarriesObjectBatch pins the object batch a validate
// check session receives. The acceptance group owns the item and promise
// judgments; the document group owns structure/clarity.
func TestValidateSessionCarriesObjectBatch(t *testing.T) {
	repoRoot := newRepo(t)
	writeUnitItemsSpec(t, repoRoot, "auth.core")

	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeFull, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	acceptance, err := BuildSessionSpec(repoRoot, run, []string{"acceptance"})
	if err != nil {
		t.Fatal(err)
	}
	if len(acceptance.ValidateObjects) == 0 {
		t.Fatal("acceptance session has no per-object batch")
	}
	foundItem := false
	for _, object := range acceptance.ValidateObjects {
		if object.ID == "item:auth.core:substance" {
			foundItem = true
		}
	}
	if !foundItem {
		t.Fatalf("acceptance session does not carry item:auth.core:substance: %+v", acceptance.ValidateObjects)
	}
	document, err := BuildSessionSpec(repoRoot, run, []string{"document"})
	if err != nil {
		t.Fatal(err)
	}
	foundSection := false
	for _, object := range document.ValidateObjects {
		if strings.HasPrefix(object.ID, "section:Narrative:") {
			foundSection = true
		}
	}
	if !foundSection {
		t.Fatalf("document session does not carry section keys: %+v", document.ValidateObjects)
	}
}

// TestBuildSessionSpecRejectsMixedLenses verifies lens purity: a session's
// assigned key batch must be entirely within one lens.
func TestBuildSessionSpecRejectsMixedLenses(t *testing.T) {
	repoRoot := newRepo(t)
	writeUnitItemsSpec(t, repoRoot, "auth.core")

	run, err := Plan(repoRoot, GateVerify, TargetKindUnit, "auth", TargetCandidate, ModeFull, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := BuildSessionSpec(repoRoot, run, []string{"item:auth:auth.core", "code:src/main.go"}); err == nil || !strings.Contains(err.Error(), "mixes") {
		t.Fatalf("expected a mixed-lens batch to be rejected, got %v", err)
	}
	// Each lens alone is a legal batch.
	if _, err := BuildSessionSpec(repoRoot, run, []string{"item:auth:auth.core"}); err != nil {
		t.Fatalf("alignment-only batch rejected: %v", err)
	}
	if _, err := BuildSessionSpec(repoRoot, run, []string{"code:src/main.go"}); err != nil {
		t.Fatalf("quality-only batch rejected: %v", err)
	}
}

// TestBuildSessionSpecCoBatchesCodeAndDesign verifies the code+design pairing:
// one session may hold a file's code key and its unit's design key — it is
// self-contained (no DependsOn for the paired file) and carries the combined
// instruction context — while every other kind mix stays rejected.
func TestBuildSessionSpecCoBatchesCodeAndDesign(t *testing.T) {
	repoRoot := newRepo(t)
	writeUnitItemsSpec(t, repoRoot, "auth.core")

	run, err := Plan(repoRoot, GateVerify, TargetKindUnit, "auth", TargetCandidate, ModeFull, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	spec, err := BuildSessionSpec(repoRoot, run, []string{"code:src/main.go", "design:auth:src/main.go"})
	if err != nil {
		t.Fatalf("code+design pairing rejected: %v", err)
	}
	if spec.Kind != SessionKindDesign {
		t.Fatalf("paired session kind = %q, want %q", spec.Kind, SessionKindDesign)
	}
	if len(spec.DependsOn) != 0 {
		t.Fatalf("paired session depends on %v — it must be self-contained", spec.DependsOn)
	}
	combined := false
	for _, c := range spec.Context {
		if strings.Contains(c, "Co-batched public+design session") {
			combined = true
		}
	}
	if !combined {
		t.Fatalf("paired session lacks the combined context, got %v", spec.Context)
	}
	// An unpaired design key in the same batch keeps its dependency.
	spec, err = BuildSessionSpec(repoRoot, run, []string{"design:auth:src/main.go"})
	if err != nil {
		t.Fatal(err)
	}
	if len(spec.DependsOn) == 0 {
		t.Fatal("unpaired design session must still depend on its code session")
	}
	// Architecture keys cannot join a pair.
	if _, err := BuildSessionSpec(repoRoot, run, []string{"code:src/main.go", "architecture:auth"}); err == nil || !strings.Contains(err.Error(), "pair") {
		t.Fatalf("expected code+architecture mix to be rejected, got %v", err)
	}
}

func TestValidateDeltaRerunsOnlyTheGroupWhoseStandardMoved(t *testing.T) {
	repoRoot := newValidateRepo(t)
	validateDeltaBaseline(t, repoRoot)
	current := baselineStandards(t, repoRoot)

	cachePath := filepath.Join(repoRoot, "docs/specs/meta/validation/unit/auth/validate_result.md")
	data, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	movedFrom := "  acceptance: " + current["acceptance"]
	if !strings.Contains(string(data), movedFrom) {
		t.Fatalf("the fixture baseline records no acceptance standard to move:\n%s", data)
	}
	moved := strings.Replace(string(data), movedFrom, "  acceptance: sha256:previous-group-standard", 1)
	if err := os.WriteFile(cachePath, []byte(moved), 0644); err != nil {
		t.Fatal(err)
	}

	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if run.Mode != ModeDelta {
		t.Fatalf("one moved group must keep the delta basis, got mode %q", run.Mode)
	}
	if got := strings.Join(coverageKeysOf(run), ","); got != "acceptance" {
		t.Fatalf("coverage = %s, want acceptance", got)
	}
	for _, key := range []string{"1", "2", "3", "4", "6", "7", "8", "9", ClarityCheck} {
		if !stringInSlice(run.CarriedKeys, key) {
			t.Fatalf("check %s must carry: its group standard is unchanged, carried=%v", key, run.CarriedKeys)
		}
	}
	if stringInSlice(run.CarriedKeys, "5") {
		t.Fatalf("check 5 must re-run under the moved acceptance standard, carried=%v", run.CarriedKeys)
	}
	notices := strings.Join(run.Notices, " ")
	if !strings.Contains(notices, "acceptance") {
		t.Fatalf("the notice must name the moved group, got %v", run.Notices)
	}
}

func TestValidateDeltaMovedAllGroupStandardsCoversFullScope(t *testing.T) {
	repoRoot := newValidateRepo(t)
	validateDeltaBaseline(t, repoRoot)
	current := baselineStandards(t, repoRoot)

	cachePath := filepath.Join(repoRoot, "docs/specs/meta/validation/unit/auth/validate_result.md")
	data, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	for _, group := range ValidateUnitGroupIDs() {
		content = strings.Replace(content, "  "+group+": "+current[group], "  "+group+": sha256:previous-group-standard", 1)
	}
	if err := os.WriteFile(cachePath, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if run.Mode != ModeFull {
		t.Fatalf("every moved group must cover the full scope, got mode %q", run.Mode)
	}
	if len(run.CarriedKeys) != 0 {
		t.Fatalf("a full-scope plan carries nothing, got %v", run.CarriedKeys)
	}
	if got, want := strings.Join(coverageKeysOf(run), ","), "document,design,acceptance,external"; got != want {
		t.Fatalf("coverage = %s, want %s", got, want)
	}
}

func TestValidateDeltaMovedSynthesisStandardRerunsSynthesisOnly(t *testing.T) {
	repoRoot := newValidateRepo(t)
	writeUnit(t, repoRoot, "candidate", "auth", "none", "none", "src", "")
	entry := evidenceEntryWithChecks(t, repoRoot, "docs/specs/units/candidate/unit_auth.md", mainCheckMarkers())
	writeValidateBaselineWithRelationships(t, repoRoot, []validationcache.FileEntry{entry}, []string{"coverage_scope"})
	current := baselineStandards(t, repoRoot)

	cachePath := filepath.Join(repoRoot, "docs/specs/meta/validation/unit/auth/validate_result.md")
	data, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	movedFrom := "  cross: " + current[CrossKey]
	if !strings.Contains(string(data), movedFrom) {
		t.Fatalf("the fixture baseline records no synthesis standard to move:\n%s", data)
	}
	moved := strings.Replace(string(data), movedFrom, "  cross: sha256:previous-synthesis-standard", 1)
	if err := os.WriteFile(cachePath, []byte(moved), 0644); err != nil {
		t.Fatal(err)
	}

	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if run.Mode != ModeDelta {
		t.Fatalf("a moved synthesis standard must keep the delta basis, got mode %q", run.Mode)
	}
	if len(run.Coverage) != 0 {
		t.Fatalf("local groups must carry, got coverage %v", coverageKeysOf(run))
	}
	if !run.SynthesisRerun {
		t.Fatal("the moved synthesis standard must rerun the final synthesis")
	}
	if !stringInSlice(run.Relationships, "coverage_scope") {
		t.Fatalf("standing relationships must re-check, got %v", run.Relationships)
	}
}

// TestValidateDeltaMovedSynthesisStandardWithoutRelationships pins the
// synthesis-only delta: a pass cache may carry a final-synthesis conclusion
// without any relationship (a repair that fixes all findings under a moved
// synthesis standard writes exactly that cache). When the synthesis standard
// moves again, the plan must re-run the synthesis alone instead of rejecting
// the run as an empty coverage set.
func TestValidateDeltaMovedSynthesisStandardWithoutRelationships(t *testing.T) {
	repoRoot := newValidateRepo(t)
	writeUnit(t, repoRoot, "candidate", "auth", "none", "none", "src", "")
	entry := evidenceEntryWithChecks(t, repoRoot, "docs/specs/units/candidate/unit_auth.md", mainCheckMarkers())
	writeValidateBaselineWithRelationships(t, repoRoot, []validationcache.FileEntry{entry}, nil)
	current := baselineStandards(t, repoRoot)
	if res, err := validationcache.CheckValidate(repoRoot, "auth"); err != nil || !res.Fresh {
		t.Fatalf("the fixture must be a valid pass cache: %v %s", err, res.Reason)
	}

	cachePath := filepath.Join(repoRoot, "docs/specs/meta/validation/unit/auth/validate_result.md")
	data, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	movedFrom := "  cross: " + current[CrossKey]
	if !strings.Contains(string(data), movedFrom) {
		t.Fatalf("the fixture baseline records no synthesis standard to move:\n%s", data)
	}
	moved := strings.Replace(string(data), movedFrom, "  cross: sha256:previous-synthesis-standard", 1)
	if err := os.WriteFile(cachePath, []byte(moved), 0644); err != nil {
		t.Fatal(err)
	}

	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatalf("synthesis-only delta must plan with no relationship: %v", err)
	}
	if run.Mode != ModeDelta || !run.SynthesisRerun {
		t.Fatalf("mode=%s synthesis_rerun=%t, want delta with a synthesis rerun", run.Mode, run.SynthesisRerun)
	}
	if len(run.Coverage) != 0 || len(run.Relationships) != 0 {
		t.Fatalf("the local groups and relationships must carry, got coverage=%v relationships=%v", coverageKeysOf(run), run.Relationships)
	}
	loaded, err := Load(repoRoot, run.RunID)
	if err != nil {
		t.Fatalf("a synthesis-only run must load: %v", err)
	}
	if !loaded.SynthesisRerun {
		t.Fatal("the loaded run lost its synthesis rerun")
	}
}

func TestVerifyRepairRemovedFailedKeyDegrades(t *testing.T) {
	repoRoot := newRepo(t)
	writeUnitItemsSpec(t, repoRoot, "auth.core")
	writeFile(t, repoRoot, "src/extra.go", "package main\n\nfunc Extra() {}\n")

	// The failure record marks the extra file's judgments failed.
	writeGateBaseline(t, repoRoot, GateVerify, "fail", "full", true, nil, map[string]string{"src/extra.go": "fail"})

	// The object leaves the surface before the repair attempt.
	if err := os.Remove(filepath.Join(repoRoot, "src/extra.go")); err != nil {
		t.Fatal(err)
	}

	run, err := Plan(repoRoot, GateVerify, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatalf("a failed key no longer in the surface must degrade, not abort the plan: %v", err)
	}
	if run.Mode != ModeRepair {
		t.Fatalf("a failure-record baseline must derive the repair, got mode %q", run.Mode)
	}
	if got := strings.Join(coverageKeysOf(run), ","); got != "item:auth:auth.core,unit:auth,code:src/main.go,design:auth:src/main.go,architecture:auth" {
		t.Fatalf("expected the full current coverage set, got %s", got)
	}
	if len(run.CarriedKeys) != 0 {
		t.Fatalf("a degraded plan carries nothing over, got %v", run.CarriedKeys)
	}
	if notice := strings.Join(run.Notices, " "); !strings.Contains(notice, "is not in the current coverage surface — the plan covers the full scope") {
		t.Fatalf("missing the unmappable-failed-key degradation notice: %v", run.Notices)
	}
}

func TestInvalidateTargetedMarksMatchingOpenRunOnly(t *testing.T) {
	repoRoot := newRepo(t)
	writeUnit(t, repoRoot, "candidate", "auth", "none", "none", "src", "")
	writeFile(t, repoRoot, "src/main.go", "package main\n")

	validateRun, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeFull, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	verifyRun, err := Plan(repoRoot, GateVerify, TargetKindUnit, "auth", TargetCandidate, ModeFull, nil, nil, nil, time.Now().Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	result, err := InvalidateTargeted(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, []string{"2"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(result.InvalidatedRunIDs, ",") != validateRun.RunID {
		t.Fatalf("invalidated runs = %v, want %s", result.InvalidatedRunIDs, validateRun.RunID)
	}
	if _, err := Load(repoRoot, validateRun.RunID); err == nil || !os.IsNotExist(errors.Unwrap(err)) {
		t.Fatalf("the invalidated run state must be removed, got %v", err)
	}
	loadedVerify, err := Load(repoRoot, verifyRun.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if loadedVerify.Status != StatusOpen {
		t.Fatalf("unrelated run status = %q", loadedVerify.Status)
	}
}

// TestPlanRejectsReservedCrossItemID verifies that an acceptance item named
// with the reserved final-synthesis key is rejected before any run state is
// written (reserved-id collision).
func TestPlanRejectsReservedCrossItemID(t *testing.T) {
	repoRoot := newRepo(t)
	writeUnitItemsSpec(t, repoRoot, "cross", "auth.core")

	run, err := Plan(repoRoot, GateVerify, TargetKindUnit, "auth", TargetCandidate, ModeFull, nil, nil, nil, time.Now())
	if err != nil || run.CoverageByKey("item:auth:cross") == nil {
		t.Fatalf("namespaced item must be distinct from synthesis: %v", err)
	}
}

// TestDeltaStableMissingBaselineMessage verifies that a stable-only target
// with no usable confirmation baseline gets the documented message (full
// confirmation run or fork) in delta mode.
func TestDeltaStableMissingBaselineMessage(t *testing.T) {
	repoRoot := newRepo(t)
	writeUnit(t, repoRoot, "stable", "auth", "none", "none", "src", "")

	for _, mode := range []string{ModeDelta} {
		_, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetStable, mode, nil, nil, nil, time.Now())
		if err == nil {
			t.Fatalf("%s: expected the no-baseline error", mode)
		}
		if !strings.Contains(err.Error(), "No usable confirmation baseline") || !strings.Contains(err.Error(), "fork --unit auth") {
			t.Fatalf("%s: expected the documented stable-only message, got %v", mode, err)
		}
	}
}

// TestDeltaPlanUpgradesBaselineWithoutJudgments verifies that a baseline with
// no structured judgment state cannot localize anything, so the plan covers
// the full scope instead of refusing.
func TestDeltaPlanUpgradesBaselineWithoutJudgments(t *testing.T) {
	repoRoot := newValidateRepo(t)
	writeUnit(t, repoRoot, "candidate", "auth", "none", "none", "src", "")

	var decls []validationcache.CheckEntry
	decls = append(decls, validationcache.CheckEntry{Check: "1"})
	for _, key := range []string{"2", "3", "4", "5", "6", "7", "8", "9"} {
		decls = append(decls, validationcache.CheckEntry{Check: key})
	}
	entry := evidenceEntryWithChecks(t, repoRoot, "docs/specs/units/candidate/unit_auth.md", decls)
	// A baseline with per-check evidence but no structured judgment state.
	if _, err := validationcache.WriteCache(repoRoot, "unit", "auth", validationcache.CacheWrite{
		Command:        "validate",
		Unit:           "auth",
		Mode:           "full",
		Basis:          "full",
		Result:         "pass",
		Target:         TargetCandidate,
		Timestamp:      "2026-01-01T00:00:00Z",
		PinFormat:      validationcache.PromisePinFormat,
		PromisePins:    []validationcache.PromisePin{},
		PromisePinsSet: true,
		Entries:        []validationcache.FileEntry{entry},
	}); err != nil {
		t.Fatal(err)
	}

	// Edit only the Description section: check 1 re-runs, checks 2-8 would be
	// carried over, so the baseline's judgment state is required.
	specPath := filepath.Join(repoRoot, "docs/specs/units/candidate/unit_auth.md")
	content, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(specPath, []byte(strings.Replace(string(content), "Prose.", "Changed prose.", 1)), 0644); err != nil {
		t.Fatal(err)
	}

	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeDelta, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if run.Mode != ModeFull || len(run.Coverage) != 4 {
		t.Fatalf("a baseline without judgment state must cover the full scope, got mode %q / %v", run.Mode, coverageKeysOf(run))
	}
	if !strings.Contains(strings.Join(run.Notices, " "), "judgment state is unusable") {
		t.Fatalf("expected the unusable-judgment-state notice, got %v", run.Notices)
	}
}

// TestRuleChecklistMatchesPlannedCoverage verifies the semantic checklist's
// rule-check headings and Body format verdict tokens agree with the generated
// coverage and the declared verdict contract without another independently
// maintained count.
func TestRuleChecklistMatchesPlannedCoverage(t *testing.T) {
	content, err := os.ReadFile(filepath.Join("..", "..", "..", "framework", "rule_validate_checklist.md"))
	if err != nil {
		t.Fatal(err)
	}
	var checklistKeys []string
	for _, match := range regexp.MustCompile(`(?m)^### Check ([0-9]+) — `).FindAllStringSubmatch(string(content), -1) {
		checklistKeys = append(checklistKeys, match[1])
	}
	if len(checklistKeys) == 0 {
		t.Fatal("rule checklist has no semantic check headings")
	}
	bodyStart := strings.Index(string(content), "## Body format (rule validate)")
	if bodyStart < 0 {
		t.Fatal("rule checklist has no Body format (rule validate) section")
	}
	bodyFormat := string(content)[bodyStart:]
	if end := strings.Index(bodyFormat, "\n## "); end >= 0 {
		bodyFormat = bodyFormat[:end]
	}
	lineRe := regexp.MustCompile(`(?m)^(\d+)\.\s+[^\n]*?:\s+((?:PASS|WARNING|FAIL)(?:\s*\|\s*(?:PASS|WARNING|FAIL))*)\s+—\s+reason$`)
	verdictsByCheck := map[string][]string{}
	for _, match := range lineRe.FindAllStringSubmatch(bodyFormat, -1) {
		var verdicts []string
		for _, part := range strings.Split(match[2], "|") {
			verdicts = append(verdicts, strings.TrimSpace(part))
		}
		verdictsByCheck[match[1]] = verdicts
	}
	if len(verdictsByCheck) != len(ruleValidateCheckDecls) {
		t.Fatalf("rule checklist body format lists %d checks, declaration lists %d", len(verdictsByCheck), len(ruleValidateCheckDecls))
	}
	for _, decl := range ruleValidateCheckDecls {
		want, ok := verdictsByCheck[decl.ID]
		if !ok {
			t.Fatalf("rule checklist body format has no verdict line for check %s", decl.ID)
		}
		if got := strings.Join(decl.Verdicts, "|"); got != strings.Join(want, "|") {
			t.Fatalf("rule check %s declared verdicts = %q, checklist body format = %q", decl.ID, got, strings.Join(want, "|"))
		}
	}
	repoRoot := newRepo(t)
	writeRule(t, repoRoot, "candidate", "b_rule_http")
	run, err := Plan(repoRoot, GateValidate, TargetKindRule, "b_rule_http", TargetCandidate, ModeFull, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(coverageKeysOf(run), ","), strings.Join(checklistKeys, ","); got != want {
		t.Fatalf("planned rule coverage %s differs from semantic checklist %s", got, want)
	}
	if got, want := strings.Join(RuleValidateChecks(), ","), strings.Join(checklistKeys, ","); got != want {
		t.Fatalf("finalization check set %s differs from semantic checklist %s", got, want)
	}
}

// TestRulePlanIncludesDirectoryInputEvidence verifies that a rule validate plan
// exposes the files expanded from a directory input to its session
// (framework/verification_scope.md §Input roles: manifest evidence is readable
// and declarable by every session).
func TestRulePlanIncludesDirectoryInputEvidence(t *testing.T) {
	repoRoot := newRepo(t)
	writeRule(t, repoRoot, "candidate", "b_rule_http")
	writeRule(t, repoRoot, "stable", "b_rule_http")
	writeUnit(t, repoRoot, "candidate", "auth", "none", "none", "src", "")
	writeUnit(t, repoRoot, "stable", "dep", "none", "none", "src", "")
	writeFile(t, repoRoot, "docs/evidence/note_a.md", "note a\n")
	writeFile(t, repoRoot, "docs/evidence/note_b.md", "note b\n")

	run, err := Plan(repoRoot, GateValidate, TargetKindRule, "b_rule_http", TargetCandidate, ModeFull, []string{"docs/evidence"}, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(run.Coverage) != 6 {
		t.Fatalf("expected the six rule check keys, got %v", coverageKeysOf(run))
	}
	spec, err := BuildSessionSpec(repoRoot, run, coverageKeysOf(run))
	if err != nil {
		t.Fatal(err)
	}
	refs := map[string]bool{}
	for _, ref := range spec.ReadRefs {
		refs[ref] = true
	}
	for _, want := range []string{"docs/evidence/note_a.md", "docs/evidence/note_b.md"} {
		if !refs[want] {
			t.Fatalf("expected directory input %q in the rule session read refs, got %v", want, spec.ReadRefs)
		}
	}
}

func TestSessionIDAndBatching(t *testing.T) {
	if got := SessionID([]string{"item:auth:auth.core"}); got != "item:auth:auth.core" {
		t.Fatalf("single-key session id = %q, want the key", got)
	}
	batch := SessionID([]string{"design", "document"})
	if batch != SessionID([]string{"document", "design"}) || !strings.HasPrefix(batch, "batch-") {
		t.Fatalf("batch session id must be order-independent and derived, got %q", batch)
	}

	repoRoot := newValidateRepo(t)
	writeUnit(t, repoRoot, "candidate", "dep", "none", "none", "src", "")
	writeUnit(t, repoRoot, "candidate", "auth", "dep", "none", "src", "")
	run, err := Plan(repoRoot, GateValidate, TargetKindUnit, "auth", TargetCandidate, ModeFull, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	spec, err := BuildSessionSpec(repoRoot, run, []string{"document", "design"})
	if err != nil {
		t.Fatal(err)
	}
	if spec.SessionID != batch {
		t.Fatalf("spec id = %q, want %q", spec.SessionID, batch)
	}
	if strings.Join(spec.CheckKeys, ",") != "1,10,2,3,4" {
		t.Fatalf("batched check keys = %v, want the union in coverage order", spec.CheckKeys)
	}
	if _, err := BuildSessionSpec(repoRoot, run, []string{"not-a-key"}); err == nil {
		t.Fatal("a key outside the coverage set must be rejected")
	}
}

// TestCoverageProgressClosure pins the mechanical coverage closure helper: an
// accepted session covers its keys; a duplicate cover is an error.
func TestCoverageProgressClosure(t *testing.T) {
	run := &Run{
		RunID: "20260917-123456-a0b1c2",
		Coverage: []CoverageKey{
			{Key: "document", Kind: SessionKindChecks},
			{Key: "design", Kind: SessionKindChecks},
		},
	}
	states := []*SessionState{
		{SessionID: "document", Keys: []string{"document"}, Status: SessionAccepted},
	}
	covered, uncovered, err := CoverageProgress(run, states)
	if err != nil || covered["document"] != "document" || strings.Join(uncovered, ",") != "design" {
		t.Fatalf("progress = %v / %v / %v", covered, uncovered, err)
	}
	states = append(states, &SessionState{SessionID: "batch-x", Keys: []string{"document"}, Status: SessionAccepted})
	if _, _, err := CoverageProgress(run, states); err == nil {
		t.Fatal("a key covered by two accepted sessions must be an error")
	}
}

// TestPartitionBatchesGroupsRunnableSessions pins issue #85's root fix: a hint
// that batches uncovered keys must emit sessions the tool accepts and can
// materialize. A verify run's alignment and quality keys never share a batch,
// and a file's quality `code:<file>` key co-batches its unit's
// `design:<unit>:<file>` key — the one-pass public+design composition whose
// design judgment is ready without a separately accepted public record.
func TestPartitionBatchesGroupsRunnableSessions(t *testing.T) {
	verify := &Run{
		RunID: "20261016-130829-d75443",
		Coverage: []CoverageKey{
			{Key: "item:auth:auth.core", Kind: SessionKindItem, Lens: LensAlignment},
			{Key: "unit:auth", Kind: SessionKindUnit, Lens: LensAlignment},
			{Key: "code:src/auth.go", Kind: SessionKindCode, Lens: LensQuality, File: "src/auth.go"},
			{Key: "design:auth:src/auth.go", Kind: SessionKindDesign, Lens: LensQuality, File: "src/auth.go"},
		},
	}
	all := []string{"item:auth:auth.core", "unit:auth", "code:src/auth.go", "design:auth:src/auth.go"}
	want := [][]string{{"item:auth:auth.core"}, {"unit:auth"}, {"code:src/auth.go", "design:auth:src/auth.go"}}
	if got := PartitionBatches(verify, all); !reflect.DeepEqual(got, want) {
		t.Fatalf("verify batches = %v, want the file's code+design co-batched %v", got, want)
	}
	// An uncovered design key whose code key is not in the set (already
	// accepted or carried) stays alone — its public record is ready — and a key
	// outside the coverage set is ignored rather than rendered into a batch the
	// tool would reject.
	if got, want := PartitionBatches(verify, []string{"design:auth:src/auth.go", "unit:auth", "ghost"}), [][]string{{"unit:auth"}, {"design:auth:src/auth.go"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("subset batches = %v, want %v", got, want)
	}
	if got, want := PartitionBatches(verify, []string{"code:src/auth.go", "design:auth:src/auth.go"}), [][]string{{"code:src/auth.go", "design:auth:src/auth.go"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("pair batches = %v, want the code+design pair co-batched %v", got, want)
	}
}

func buildVerifyBaselineFixture(t *testing.T, root string, entries []validationcache.FileEntry, statuses map[string]string, designAnchors ...[]string) ([]validationcache.FileEntry, JudgmentBaseline) {
	t.Helper()
	anchors := []string{"Narrative", "Promises"}
	if len(designAnchors) > 0 {
		anchors = designAnchors[0]
	}
	var extra []string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Path, "tests/") {
			extra = append(extra, entry.Path)
		}
	}
	derivation, err := NewDerivation(root)
	if err != nil {
		t.Fatal(err)
	}
	run, err := derivation.resolveRun(GateVerify, TargetKindUnit, "auth", TargetCandidate, ModeFull, extra, nil)
	if err != nil {
		t.Fatal(err)
	}
	run.RunID = "20260101-000000-abcdef"
	coverage, err := derivation.computeCoverage(run)
	if err != nil {
		t.Fatal(err)
	}
	state := JudgmentBaseline{SchemaVersion: validationcache.RecordStateSchemaVerify, LogicalStatus: map[string]string{}, SynthesisDigest: "sha256:test", Records: map[string]judgments.Binding{}}
	var generated []validationcache.FileEntry
	for _, ck := range coverage {
		old := ck.File
		if ck.Kind == SessionKindItem {
			old = ck.Item
		}
		verdict := "acceptable"
		if ck.Kind == SessionKindCode {
			verdict = "facts"
		}
		if ck.Kind == SessionKindItem {
			verdict = "ALIGNED"
		}
		status := statuses[old]
		if status == "" {
			status = "pass"
		}
		state.LogicalStatus[ck.Key] = status
		result := SessionResult{Kind: ck.Kind, Verdicts: map[string]string{ck.Key: verdict}, EffectiveStatus: map[string]string{ck.Key: status}, ReportDigest: judgments.Digest([]byte("fixture"))}
		if ck.Kind == SessionKindUnit {
			// The unit-scan fixture records the full row catalog: declaration
			// rows match (citing the declared surface), surplus rows are
			// clean, non-runnable rows are ok.
			catalog, cerr := UnitScanRowCatalog(root, run)
			if cerr != nil {
				t.Fatal(cerr)
			}
			files := surfaceFiles(run, true)
			for _, row := range catalog {
				rowResult := ScanRowResult{ID: row.ID}
				switch row.Kind {
				case RowKindDeclaration:
					if len(files) == 0 {
						rowResult.Verdict = RowUndetermined
					} else {
						rowResult.Verdict = RowMatch
						rowResult.Files = append([]string(nil), files...)
					}
				case RowKindSurplus:
					rowResult.Verdict = RowClean
				case RowKindNonRunnable:
					rowResult.Verdict = RowOK
				case RowKindCoverage:
					rowResult.Verdict = RowOK
				}
				result.Rows = append(result.Rows, rowResult)
			}
			result.Verdicts = map[string]string{ck.Key: AggregateUnitScanVerdict(result.Rows)}
		}
		if ck.Kind == SessionKindDesign || ck.Kind == SessionKindArchitecture {
			result.SpecBasis = map[string][]string{ck.Key: anchors}
		}
		for _, p := range coverageReadRefs(root, run, ck) {
			generated = append(generated, evidenceEntryWithChecks(t, root, p, []validationcache.CheckEntry{{Check: ck.Key, Lens: ck.Lens, Status: status}}))
		}
		ref, err := SaveJudgment(root, run, ck, &result, "fixture", func() []judgments.Binding {
			if ck.Kind == SessionKindDesign {
				return []judgments.Binding{state.Records["code:"+ck.File]}
			}
			return nil
		}(), nil)
		if err != nil {
			t.Fatal(err)
		}
		state.Records[ck.Key] = judgments.Binding{Reference: ref, Layer: TargetCandidate, Source: "executed"}
	}
	return generated, state
}

func TestLoadDeferredFindingsRebindsQualityKeysAndPreservesSource(t *testing.T) {
	root := newRepo(t)
	entry := validationcache.DeferredEntry{
		FindingID: "source-run/architecture:source/F1", OwnerUnit: "owner",
		SourceUnit: "source", SourceRun: "source-run", Severity: "P1", Resolution: "needs_decision",
		Text: "shared boundary violation", Detail: "full finding detail",
		SourceKey:    "architecture:source",
		AffectedKeys: []string{"architecture:source", "design:source:shared.go", "code:shared.go", "relationship:shared", "design:source-extra:shared.go", "code:design:source:shared.go"},
		EvidencePath: "shared.go", Reason: "owner is responsible",
	}
	if err := validationcache.WriteDeferredLedger(root, validationcache.DeferredLedger{SchemaVersion: 1, Entries: []validationcache.DeferredEntry{entry}}); err != nil {
		t.Fatal(err)
	}
	findings, err := loadDeferredFindings(root, "owner")
	if err != nil || len(findings) != 1 {
		t.Fatalf("load deferral: %+v %v", findings, err)
	}
	got := findings[0]
	if got.SourceUnit != entry.SourceUnit || got.SourceRun != entry.SourceRun || got.Finding.ID != entry.FindingID || got.Finding.SourceKey != "architecture:owner" {
		t.Fatalf("owner key or provenance lost: %+v", got)
	}
	if got.Finding.Resolution != "needs_decision" {
		t.Fatalf("finding resolution lost across deferral routing: %+v", got.Finding)
	}
	want := "architecture:owner,design:owner:shared.go,code:shared.go,relationship:shared,design:source-extra:shared.go,code:design:source:shared.go"
	if strings.Join(got.Finding.AffectedKeys, ",") != want {
		t.Fatalf("affected keys = %v", got.Finding.AffectedKeys)
	}
	ledger, err := validationcache.ReadDeferredLedger(root)
	if err != nil || len(ledger.Entries) != 1 || ledger.Entries[0].SourceKey != entry.SourceKey || strings.Join(ledger.Entries[0].AffectedKeys, ",") != strings.Join(entry.AffectedKeys, ",") {
		t.Fatalf("source ledger was rewritten: %+v %v", ledger, err)
	}
}

// TestVerifyEvidenceFilesAreReadOnlyEvidence pins the affects.evidence_files
// contract: a cited evidence file joins the run snapshot and the item
// session's read refs, but it never becomes a quality coverage key
// (code:/design:) and never enters the code surface.
func TestVerifyEvidenceFilesAreReadOnlyEvidence(t *testing.T) {
	repoRoot := newRepo(t)
	writeFile(t, repoRoot, "src/main.go", "package main\n")
	evidence := "peer/peer_test.go"
	writeFile(t, repoRoot, evidence, "package peer\n")
	writeUnit(t, repoRoot, "candidate", "auth", "none", "none", "src",
		"    affects:\n      evidence_files:\n        - "+evidence+"\n")

	d, err := NewDerivation(repoRoot)
	run, err := d.resolveRun(GateVerify, TargetKindUnit, "auth", TargetCandidate, ModeFull, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	coverage, err := d.computeCoverage(run)
	if err != nil {
		t.Fatal(err)
	}
	ref, ok := refByRef(run, evidence)
	if !ok || ref.Source != SourceDerivedAffects {
		t.Fatalf("evidence file is not a derived read-only ref: %+v (found=%v)", ref, ok)
	}
	var item *CoverageKey
	for i := range coverage {
		ck := &coverage[i]
		if ck.Key == "code:"+evidence || ck.Key == "design:auth:"+evidence {
			t.Fatalf("evidence file became a quality coverage key: %s", ck.Key)
		}
		if ck.Key == "item:auth:auth.core" {
			item = ck
		}
	}
	if _, ok := surfaceByPath(run, evidence); ok {
		t.Fatal("evidence file entered the code surface")
	}
	if item == nil {
		t.Fatal("missing item coverage key")
	}
	reads := coverageReadRefs(repoRoot, run, *item)
	found := false
	for _, p := range reads {
		if p == evidence {
			found = true
		}
	}
	if !found {
		t.Fatalf("item session cannot read its cited evidence: %v", reads)
	}
}

// TestVerifyMissingEvidenceFileFailsPlanning pins the fail-closed rule: an
// affects.evidence_files entry that does not resolve rejects the verify plan
// before any run state is written.
func TestVerifyMissingEvidenceFileFailsPlanning(t *testing.T) {
	repoRoot := newRepo(t)
	writeFile(t, repoRoot, "src/main.go", "package main\n")
	writeUnit(t, repoRoot, "candidate", "auth", "none", "none", "src",
		"    affects:\n      evidence_files:\n        - peer/missing_test.go\n")

	d, err := NewDerivation(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.resolveRun(GateVerify, TargetKindUnit, "auth", TargetCandidate, ModeFull, nil, nil); err == nil {
		t.Fatal("missing evidence file did not fail verify planning")
	}
}

// TestExtendAddsInputsInPlaceKeepsCoverage pins the gate-extend contract: an
// open run gains supplementary evidence in place (same run id, same coverage
// set), the addition is persisted, and duplicate input is refused.
func TestExtendAddsInputsInPlaceKeepsCoverage(t *testing.T) {
	repoRoot := newRepo(t)
	writeUnit(t, repoRoot, "candidate", "auth", "none", "none", "src", "")
	writeFile(t, repoRoot, "src/main.go", "package main\n")
	writeFile(t, repoRoot, "extra/helper_test.go", "package extra\n")
	run, err := Plan(repoRoot, GateVerify, TargetKindUnit, "auth", TargetCandidate, ModeFull, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	before := strings.Join(coverageKeysOf(run), ",")
	extended, err := Extend(repoRoot, run.RunID, []string{"extra/helper_test.go"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if extended.RunID != run.RunID {
		t.Fatalf("extension replaced the run: %s -> %s", run.RunID, extended.RunID)
	}
	if after := strings.Join(coverageKeysOf(extended), ","); after != before {
		t.Fatalf("extension changed the coverage set: %s -> %s", before, after)
	}
	ref, ok := refByRef(extended, "extra/helper_test.go")
	if !ok || ref.Source != SourceInput {
		t.Fatalf("extended input is not a SourceInput ref: %+v (found=%v)", ref, ok)
	}
	if !stringInSlice(extended.ExtraInputs, "extra/helper_test.go") {
		t.Fatalf("extended input missing from ExtraInputs: %v", extended.ExtraInputs)
	}
	if len(extended.Notices) == 0 || !strings.Contains(extended.Notices[len(extended.Notices)-1], "evidence extended") {
		t.Fatalf("extension notice missing: %v", extended.Notices)
	}
	reloaded, err := Load(repoRoot, run.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := refByRef(reloaded, "extra/helper_test.go"); !ok {
		t.Fatal("extended input was not persisted")
	}
	if _, err := Extend(repoRoot, run.RunID, []string{"extra/helper_test.go"}, time.Now()); err == nil || !strings.Contains(err.Error(), "no new inputs") {
		t.Fatalf("duplicate extension not refused: %v", err)
	}
}

// TestExtendRejectsUnresolvedLogicalInput pins the same snapshot-boundary rule
// for supplements: a logical reference that resolves to no file is rejected at
// the point it is added, and the open run — including its accepted sessions —
// is left unchanged and extensible with the corrected spelling.
func TestExtendRejectsUnresolvedLogicalInput(t *testing.T) {
	repoRoot := newRepo(t)
	writeUnit(t, repoRoot, "candidate", "auth", "none", "none", "src", "")
	writeFile(t, repoRoot, "src/main.go", "package main\n")
	writeFile(t, repoRoot, "docs/specs/units/candidate/evidence/unit_auth.md", "---\nunit: auth\n---\n\n# Evidence\n\n## Auth behavior\n\nKeys:\n  - item:auth.core\n\nObserved auth behavior.\n")
	run, err := Plan(repoRoot, GateVerify, TargetKindUnit, "auth", TargetCandidate, ModeFull, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Extend(repoRoot, run.RunID, []string{"unit:auth:evidence.md"}, time.Now()); err == nil || !strings.Contains(err.Error(), "unit:auth:evidence.md") {
		t.Fatalf("expected the unresolved logical input to be rejected, got %v", err)
	}
	reloaded, err := Load(repoRoot, run.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.ExtraInputs) != 0 {
		t.Fatalf("rejected extension mutated the run: extra=%v", reloaded.ExtraInputs)
	}
	if last := len(reloaded.Notices) - 1; last >= 0 && strings.Contains(reloaded.Notices[last], "evidence extended") {
		t.Fatalf("rejected extension recorded an extension notice: %v", reloaded.Notices)
	}
	extended, err := Extend(repoRoot, run.RunID, []string{"unit:auth:evidence"}, time.Now())
	if err != nil {
		t.Fatalf("the correctly spelled supplement must still extend the run: %v", err)
	}
	if _, ok := refByRef(extended, "unit:auth:evidence"); !ok {
		t.Fatalf("corrected evidence ref not added: %+v", extended.Refs)
	}
}

// TestExtendRefreshesUncoveredSessionReadRefs pins the recovery contract: a
// supplement must reach the read refs of every session that re-missions over
// it — including a public code key, whose read surface is materialized at
// plan time and must be refreshed, not left at its plan-time value.
func TestExtendRefreshesUncoveredSessionReadRefs(t *testing.T) {
	repoRoot := newRepo(t)
	writeUnit(t, repoRoot, "candidate", "auth", "none", "none", "src", "")
	writeFile(t, repoRoot, "src/main.go", "package main\n")
	writeFile(t, repoRoot, "extra/helper.go", "package extra\n")
	run, err := Plan(repoRoot, GateVerify, TargetKindUnit, "auth", TargetCandidate, ModeFull, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	extended, err := Extend(repoRoot, run.RunID, []string{"extra/helper.go"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"item:auth:auth.core", "code:src/main.go"} {
		spec, err := BuildSessionSpec(repoRoot, extended, []string{key})
		if err != nil {
			t.Fatal(err)
		}
		if !stringInSlice(spec.ReadRefs, "extra/helper.go") {
			t.Fatalf("%s session cannot read the extended input: %v", key, spec.ReadRefs)
		}
	}
}

func TestExtendRejectsClosedRun(t *testing.T) {
	repoRoot := newRepo(t)
	writeUnit(t, repoRoot, "candidate", "auth", "none", "none", "src", "")
	writeFile(t, repoRoot, "src/main.go", "package main\n")
	run, err := Plan(repoRoot, GateVerify, TargetKindUnit, "auth", TargetCandidate, ModeFull, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	run.Status = StatusConsumed
	if err := writeRun(repoRoot, run); err != nil {
		t.Fatal(err)
	}
	if _, err := Extend(repoRoot, run.RunID, []string{"src/main.go"}, time.Now()); err == nil || !strings.Contains(err.Error(), "only an open run") {
		t.Fatalf("closed run was not rejected: %v", err)
	}
}

// TestItemReadRefsAreDeclaredSurfaceOnly pins that an item session reads the
// spec-declared surface, not a name-token closure: an undeclared file that
// merely mentions a declared file is not part of the read surface. Related
// context is supplied explicitly (`--inputs-file` / `gate-extend`).
func TestItemReadRefsAreDeclaredSurfaceOnly(t *testing.T) {
	repoRoot := newRepo(t)
	writeFile(t, repoRoot, "src/main.go", "package main\n\nfunc main() {}\n")
	writeFile(t, repoRoot, "lib/lib.go", "package lib\n\n// calls main.go helpers\n")
	writeUnit(t, repoRoot, "candidate", "auth", "none", "none", "src", "")

	d, err := NewDerivation(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	run, err := d.resolveRun(GateVerify, TargetKindUnit, "auth", TargetCandidate, ModeFull, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	coverage, err := d.computeCoverage(run)
	if err != nil {
		t.Fatal(err)
	}
	var item *CoverageKey
	for i := range coverage {
		if coverage[i].Key == "item:auth:auth.core" {
			item = &coverage[i]
		}
	}
	if item == nil {
		t.Fatal("missing item coverage key")
	}
	reads := coverageReadRefs(repoRoot, run, *item)
	if stringInSlice(reads, "lib/lib.go") {
		t.Fatalf("undeclared name-token match leaked into the item read refs: %v", reads)
	}
	if !stringInSlice(reads, "src/main.go") {
		t.Fatalf("declared surface missing from the item read refs: %v", reads)
	}
}

// TestStubScanNoticeListsCandidates pins the Step 6 mechanization: gate-plan
// scans the declared code surface and records candidate hits in the run's
// notice; a clean surface produces no scan notice.
func TestStubScanNoticeListsCandidates(t *testing.T) {
	repoRoot := newRepo(t)
	writeUnit(t, repoRoot, "candidate", "auth", "none", "none", "src", "")
	writeFile(t, repoRoot, "src/main.go", "package main\n\n// placeholder implementation\n")
	run, err := Plan(repoRoot, GateVerify, TargetKindUnit, "auth", TargetCandidate, ModeFull, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	notices := strings.Join(run.Notices, "\n")
	if !strings.Contains(notices, "stub scan: 1 candidate hit") || !strings.Contains(notices, "src/main.go:3") {
		t.Fatalf("expected a stub-scan notice with the candidate, got:\n%s", notices)
	}

	// A clean surface produces no scan notice.
	writeUnit(t, repoRoot, "candidate", "beta", "none", "none", "src-beta", "")
	writeFile(t, repoRoot, "src-beta/clean.go", "package main\n\nfunc f() int { return 1 }\n")
	clean, err := Plan(repoRoot, GateVerify, TargetKindUnit, "beta", TargetCandidate, ModeFull, nil, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(clean.Notices, "\n"), "stub scan:") {
		t.Fatalf("clean surface must produce no scan notice, got: %v", clean.Notices)
	}
}
