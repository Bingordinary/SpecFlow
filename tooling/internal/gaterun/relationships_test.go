package gaterun

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/judgments"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validationcache"
)

// TestFullRunCarriesCarriedRelationship pins the full-run carry rule for a
// relationship recorded as `carried`: it is an unchanged passing conclusion,
// not a failed one, so an unchanged unit carries it mechanically.
func TestFullRunCarriesCarriedRelationship(t *testing.T) {
	repoRoot := newRepo(t)
	writeUnit(t, repoRoot, "candidate", "auth", "none", "none", "src", "")

	checks := mainCheckMarkers()
	checks = append(checks, validationcache.CheckEntry{Check: RelationshipKey("coverage_scope"), Status: "carried"})
	entry := evidenceEntryWithChecks(t, repoRoot, "docs/specs/units/candidate/unit_auth.md", checks)

	statuses := map[string]string{}
	for _, check := range checks {
		status := check.Status
		if status == "" {
			status = "pass"
		}
		statuses[check.Check] = status
	}
	catalog := validateObjectBaseline(t, repoRoot, "auth")
	judgments, err := json.Marshal(JudgmentBaseline{
		SchemaVersion:   validationcache.RecordStateSchemaValidate,
		LogicalStatus:   statuses,
		Relationships:   []string{"coverage_scope"},
		SynthesisDigest: "sha256:test",
		ValidateObjects: catalog,
		ReadDigests:     readDigestsForKeys(t, repoRoot, "auth", catalog),
		FilePresence:    filePresenceForKeys(t, repoRoot, catalog),
	})
	if err != nil {
		t.Fatal(err)
	}
	pinFormat, pins, pinsSet := promiseCacheFormat(t, repoRoot, "auth", GateValidate, "pass")
	if _, err := validationcache.WriteCache(repoRoot, "unit", "auth", validationcache.CacheWrite{
		Command:        "validate",
		Unit:           "auth",
		Mode:           "full",
		Basis:          "repair",
		Result:         "pass",
		Target:         "candidate",
		PinFormat:      pinFormat,
		PromisePins:    pins,
		PromisePinsSet: pinsSet,
		Standards:      baselineStandards(t, repoRoot),
		Timestamp:      "2026-01-01T00:00:00Z",
		Judgments:      string(judgments),
		Entries:        []validationcache.FileEntry{entry},
	}); err != nil {
		t.Fatal(err)
	}

	run := &Run{Gate: GateValidate, TargetKind: TargetKindUnit, TargetName: "auth", Target: TargetCandidate, Standards: baselineStandards(t, repoRoot)}
	carried, notices, err := planFullRunCarry(repoRoot, run)
	if err != nil {
		t.Fatal(err)
	}
	if len(run.Relationships) != 0 {
		t.Fatalf("an unchanged carried relationship must carry, got re-run scope %v", run.Relationships)
	}
	if strings.Join(carried, ",") != RelationshipKey("coverage_scope") {
		t.Fatalf("expected the carried relationship candidate, got %v", carried)
	}
	if !strings.Contains(strings.Join(notices, " "), "carry mechanically") {
		t.Fatalf("expected the mechanical-carry notice, got %v", notices)
	}
}

func TestRelationshipConsumesChangedKeysUsesRecordedKeys(t *testing.T) {
	consumed := []string{"item:auth:auth.core", "code:src/auth.go"}
	if !RelationshipConsumesChangedKeys(consumed, map[string]bool{"code:src/auth.go": true}) {
		t.Fatal("a changed consumed key must re-check the relationship")
	}
	if RelationshipConsumesChangedKeys(consumed, map[string]bool{"design:auth:src/auth.go": true}) {
		t.Fatal("an unrecorded key must not re-check the relationship")
	}
}

// TestVerifyDeltaChangedSynthesisEvidenceDoesNotReportCarriedRelationship
// pins the plan-notice contract when a changed pinned synthesis evidence file
// re-runs the standing relationships without moving the synthesis standard:
// the relationship is assigned to the synthesis and must not also be reported
// as carried.
func TestVerifyDeltaChangedSynthesisEvidenceDoesNotReportCarriedRelationship(t *testing.T) {
	root := newRepo(t)
	writeUnitItemsSpec(t, root, "auth.core")
	proof := "evidence/proof.md"
	writeFile(t, root, proof, "proof content\n")

	entries, state := buildVerifyBaselineFixture(t, root, nil, nil)
	state.Relationships = []string{"contract_consistency"}
	state.LogicalStatus[RelationshipKey("contract_consistency")] = "pass"
	state.SynthesisEvidence = []EvidencePin{{Path: proof, Hash: "sha256:deadbeef"}}
	entries[0].Checks = append(entries[0].Checks, validationcache.CheckEntry{Check: RelationshipKey("contract_consistency"), Status: "pass"})
	stateData, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	crossStandard, err := judgments.VerifySessionFingerprint(root, judgments.ProtocolSessionCross)
	if err != nil {
		t.Fatal(err)
	}
	pinFormat, pins, pinsSet := promiseCacheFormat(t, root, "auth", GateVerify, "pass")
	if _, err := validationcache.WriteCache(root, "unit", "auth", validationcache.CacheWrite{
		Command: GateVerify, Unit: "auth", Mode: "full", Basis: "full", Result: "pass", Target: TargetCandidate,
		PinFormat: pinFormat, PromisePins: pins, PromisePinsSet: pinsSet,
		Standards: map[string]string{CrossKey: crossStandard},
		Timestamp: "2026-01-01T00:00:00Z", Judgments: string(stateData), Entries: entries,
	}); err != nil {
		t.Fatal(err)
	}

	run, err := Plan(root, GateVerify, TargetKindUnit, "auth", TargetCandidate, ModeDelta, []string{proof}, nil, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !stringInSlice(run.Relationships, "contract_consistency") {
		t.Fatalf("changed pinned synthesis evidence must re-check the standing relationship, got %v", run.Relationships)
	}
	if stringInSlice(run.CarriedKeys, RelationshipKey("contract_consistency")) {
		t.Fatalf("the rechecked relationship must not carry, got %v", run.CarriedKeys)
	}
	notices := strings.Join(run.Notices, " ")
	if strings.Contains(notices, "standing relationship conclusions whose consumed keys did not re-run and whose recorded status passed carry: contract_consistency") {
		t.Fatalf("the plan notice claims a carried relationship that changed synthesis evidence re-checks: %v", run.Notices)
	}
	if !strings.Contains(notices, "synthesis evidence changed: "+proof) {
		t.Fatalf("the plan notice must explain the synthesis re-run: %v", run.Notices)
	}
}
