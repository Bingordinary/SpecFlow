package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/gaterun"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/judgments"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specpaths"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validationcache"
)

// assertSynthesisEvidenceRecorded verifies that the evidence a final
// synthesis relied on is part of the recorded input surface (its file is a
// cache entry), so a later change to it is visible to the change report, and
// that the final synthesis never creates an independent cache check.
func assertSynthesisEvidenceRecorded(t *testing.T, root, gate, path string) {
	t.Helper()
	baseline, err := validationcache.ReadGateBaseline(root, "unit", "auth", gate)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, entry := range baseline.Entries {
		for _, check := range entry.Checks {
			if check.Check == gaterun.CrossKey {
				t.Fatal("final synthesis created an independent cache check")
			}
		}
		if gaterun.CanonicalDeclPath(root, entry.Path) == gaterun.CanonicalDeclPath(root, path) {
			found = true
		}
	}
	if !found {
		t.Fatalf("synthesis evidence %s is missing from the recorded input surface", path)
	}
}

func TestValidateSuppressionEvidenceControlsFreshnessAndPromote(t *testing.T) {
	root := createCLITestRepo(t)
	main := grWriteSpec(t, root, "auth")
	grWriteFile(t, root, "src/auth.go", "package auth\n")
	proof := "evidence/decision.md"
	grWriteFile(t, root, proof, "The complete source resolves the apparent contradiction.\n")
	id := grPlan(t, root, "--gate", "validate", "--unit", "auth", "--target", "candidate", "--inputs-file", grInputsManifest(t, proof))
	desc := main + ": Description"
	accept := main + ": Testability / Acceptance Criteria"
	grSubmitOK(t, root, id, "document", grValidateReport([]string{"1", gaterun.ConsistencyCheck}, map[string][]string{"1": {main + ": frontmatter", desc}, "3": {accept}, "6": {accept}}))
	grSubmitOK(t, root, id, "design", "2. Design soundness: FAIL — apparent contradiction\n3. Scope integrity: PASS — checked\n4. Evidence-driven consistency: PASS — checked\n[P1] design — apparent contradiction (actionable)\n  problem: two design statements appear to disagree\n  evidence: both design statements\n  impact: implementation direction is unclear\n  fix: resolve the apparent contradiction\ncheck-2: "+desc+"\ncheck-4: "+desc+"\nFinding affects: "+grRunFindingID(id, "design", 1)+" = 2\n")
	grSubmitOK(t, root, id, "acceptance", grValidateReport([]string{"5"}, map[string][]string{"5": {accept}}))
	grSubmitOK(t, root, id, "external", grDependenciesReport(map[string][]string{"7": {desc}, "8": {desc}}))
	grSubmitClarity(t, root, id, main)
	grSubmitOK(t, root, id, "cross", "Cross-check: PASS — complete decision resolves the apparent contradiction\nFinding disposition: "+grRunFindingID(id, "design", 1)+" = suppressed — the decision evidence resolves the apparent contradiction\nEffective status: 2 = pass\nEffective status: cross = pass\ncross: "+proof+": all\n")
	grFinalizeOK(t, root, id)
	assertSynthesisEvidenceRecorded(t, root, "validate", proof)
	currentVerifyFixture(t, root, "auth", "candidate", "")
	check, err := validationcache.CheckValidate(root, "auth")
	if err != nil || !check.Fresh {
		t.Fatalf("unchanged suppression evidence must be fresh: %+v %v", check, err)
	}

	grWriteFile(t, root, proof, "The decision now confirms the design contradiction.\n")
	check, err = validationcache.CheckValidate(root, "auth")
	if err != nil || check.Fresh || check.Category != validationcache.CategoryStale {
		t.Fatalf("changed suppression evidence must stale validate: %+v %v", check, err)
	}
	var out, errOut bytes.Buffer
	if err := runFresh([]string{"--repo-root", root, "--unit", "auth"}, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "validate  STALE") {
		t.Fatalf("fresh command did not report stale validate evidence: %s", out.String())
	}
	out.Reset()
	if err := runPromote([]string{"--repo-root", root, "--unit", "auth"}, &out, &errOut); err == nil || !strings.Contains(out.String(), "Validate cache check: FAIL") {
		t.Fatalf("promote accepted stale suppression evidence: %v %s", err, out.String())
	}
	if _, err := os.Stat(main); err != nil {
		t.Fatalf("rejected promotion changed the candidate: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "docs/specs/units/stable/unit_auth.md")); !os.IsNotExist(err) {
		t.Fatalf("rejected promotion created a stable unit: %v", err)
	}

}

func TestVerifySuppressionExtendsCarriedItemEvidence(t *testing.T) {
	root, main, _ := sharedFixture(t)
	proof := "evidence/decision.md"
	grWriteFile(t, root, proof, "The full contract resolves the local mismatch.\n")
	id := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--relationships", "contract_consistency", "--inputs-file", grInputsManifest(t, proof))
	grSubmitOK(t, root, id, "auth.core", grVerifyMismatchReport("auth.core", main, "contracts.js", "P2"))
	grAutoSubmitRemaining(t, root, id)
	grSubmitOK(t, root, id, "cross", relationshipReport(t, root, id, map[string]string{"contract_consistency": proof}, ""))
	grFinalizeOK(t, root, id)
	finding := grReadJudgmentBaseline(t, root, "unit", "auth", "verify").Findings[0].ID

	delta := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta", "--relationships", "contract_consistency", "--inputs-file", grInputsManifest(t, proof))
	key := "item:auth:auth.core"
	if run := mustLoadRun(t, root, delta); len(coverageKeysOf(run)) != 0 || !stringInList(run.CarriedKeys, key) {
		t.Fatalf("relationship-only run must carry the item: %+v", run)
	}
	report := relationshipReport(t, root, delta, map[string]string{"contract_consistency": proof}, "")
	report = strings.ReplaceAll(report, "Finding disposition: "+finding+" = retained", "Finding disposition: "+finding+" = suppressed — the complete decision proves alignment")
	report = strings.ReplaceAll(report, "Effective status: "+key+" = fail", "Effective status: "+key+" = pass")
	report += "cross: " + proof + ": all\ncross: " + main + ": Description\n"
	grSubmitOK(t, root, delta, "cross", report)
	grFinalizeOK(t, root, delta)
	assertSynthesisEvidenceRecorded(t, root, "verify", proof)
	record := synthesisItemRecord(t, root, "auth")
	if record.Verdict != "ALIGNED" {
		t.Fatalf("carried mismatch was not suppressed: %s", record.Verdict)
	}
	state := grReadJudgmentBaseline(t, root, "unit", "auth", "verify")
	binding := state.Records[key]
	grWriteFile(t, root, proof, "The full contract confirms the local mismatch.\n")
	// The item record pins only its own spec object: a changed synthesis
	// evidence file does not invalidate it mechanically — the recorded change
	// set below is what the delta plan judges.
	if err := judgments.Check(root, binding.Reference, binding.Layer); err != nil {
		t.Fatalf("the item record's own object is unchanged; it must stay valid: %v", err)
	}
	check, err := checkUnitVerifyCoverage(freshDerivation(t, root), root, "auth", "candidate")
	if err != nil || check.Fresh {
		t.Fatalf("changed synthesis evidence left verify fresh: %+v %v", check, err)
	}
	changeReport, rerr := validationcache.DeriveChangeReport(root, "unit", "auth", "verify")
	if rerr != nil || changeReport.Empty() {
		t.Fatalf("changed synthesis evidence did not appear in the change report: %+v %v", changeReport, rerr)
	}
}

// TestVerifyDeltaDropsSynthesisPinsWithoutCarriedConclusion pins the pin-carry
// predicate: when a verify delta carries local keys but no synthesis conclusion
// (no carried relationship and no carried cross finding), the rewritten
// baseline must not keep the previous synthesis's supplied-evidence pins. A
// retained orphan pin would mark the cache stale when a background file that
// no current conclusion depends on changes.
func TestVerifyDeltaDropsSynthesisPinsWithoutCarriedConclusion(t *testing.T) {
	root := createCLITestRepo(t)
	main := grWriteSpecSurface(t, root, "auth", "src", "")
	grWriteFile(t, root, "src/auth.go", "package auth\n\nfunc Login() string { return \"ok\" }\n\nfunc Logout() {}\n")
	proof := "evidence/decision.md"
	grWriteFile(t, root, proof, "decision resolves the finding\n")
	id := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--relationships", "none", "--inputs-file", grInputsManifest(t, proof))
	run := mustLoadRun(t, root, id)
	var itemKey string
	for _, ck := range run.Coverage {
		if ck.Kind == gaterun.SessionKindItem {
			itemKey = ck.Key
		}
	}
	itemReport := grVerifyMismatchReport("auth.core", main, "src/auth.go", "P1")
	itemReport = strings.Replace(itemReport, "  Part A: No concerns", "  Part A: No concerns\n  Code basis: src/auth.go#Login", 1)
	grSubmitOK(t, root, id, itemKey, itemReport)
	grAutoSubmitRemaining(t, root, id)
	findingID := grRunFindingID(id, "auth.core", 1)
	cross := "Cross-check: PASS — suppressed the unfaithful local finding\nFinding disposition: " + findingID + " = suppressed — the decision evidence resolves the finding\ncross: " + proof + ": all\n"
	cross = grCompleteCrossReport(t, root, mustLoadRun(t, root, id), cross)
	grSubmitOK(t, root, id, "cross", cross)
	grFinalizeOK(t, root, id)

	full := grReadJudgmentBaseline(t, root, "unit", "auth", "verify")
	if full.LogicalStatus[gaterun.CrossKey] == "" || len(full.SynthesisEvidence) == 0 {
		t.Fatalf("fixture did not record a synthesis conclusion with pins: cross=%q pins=%v", full.LogicalStatus[gaterun.CrossKey], full.SynthesisEvidence)
	}

	grWriteFile(t, root, "src/auth.go", "package auth\n\nfunc Login() string { return \"ok\" }\n\nfunc Logout() { println(\"bye\") }\n")
	delta := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta", "--relationships", "none", "--inputs-file", grInputsManifest(t, proof))
	drun := mustLoadRun(t, root, delta)
	if len(drun.Relationships) != 0 || len(drun.CarriedKeys) == 0 {
		t.Fatalf("fixture delta must carry local keys with no relationship scope: relationships=%v carried=%v", drun.Relationships, drun.CarriedKeys)
	}
	grAutoSubmitRemaining(t, root, delta)
	grFinalizeOK(t, root, delta)
	after := grReadJudgmentBaseline(t, root, "unit", "auth", "verify")
	if len(after.SynthesisEvidence) != 0 {
		t.Fatalf("a delta carrying no synthesis conclusion must drop synthesis pins: %+v", after.SynthesisEvidence)
	}

	grWriteFile(t, root, proof, "changed decision evidence\n")
	check, err := validationcache.CheckVerify(root, "auth")
	if err != nil || !check.Fresh {
		t.Fatalf("background evidence change must not stale the carried delta cache: %+v %v", check, err)
	}
}

// TestVerifyCarriedRelationshipKeepsSynthesisEvidence pins the carried
// synthesis dependency: when a verify delta carries a standing relationship
// conclusion without running the final synthesis, the rewritten baseline must
// keep the synthesis's supplied-evidence pins so a later change to cited
// evidence still stales the cache and re-runs the synthesis.
func TestVerifyCarriedRelationshipKeepsSynthesisEvidence(t *testing.T) {
	root := createCLITestRepo(t)
	grWriteSpec(t, root, "auth")
	grWriteFile(t, root, "src/auth.go", "package auth\n\nfunc Login() string { return \"ok\" }\n\nfunc Logout() {}\n")
	proof := "evidence/decision.md"
	grWriteFile(t, root, proof, "decision evidence\n")
	id := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--relationships", "contract_consistency", "--inputs-file", grInputsManifest(t, proof))
	itemReport := grVerifyItemReport("auth.core", "docs/specs/units/candidate/unit_auth.md", "src/auth.go")
	itemReport = strings.Replace(itemReport, "  Part A: No concerns", "  Part A: No concerns\n  Code basis: src/auth.go#Login", 1)
	grSubmitOK(t, root, id, "auth.core", itemReport)
	grAutoSubmitRemaining(t, root, id)
	report := relationshipReport(t, root, id, map[string]string{"contract_consistency": proof}, "")
	report += "Cross item keys: contract_consistency = item:auth:auth.core\n"
	grSubmitOK(t, root, id, "cross", report)
	grFinalizeOK(t, root, id)
	before := grReadJudgmentBaseline(t, root, "unit", "auth", "verify")
	if len(before.SynthesisEvidence) == 0 {
		t.Fatalf("full synthesis did not record its supplied-evidence pins: %+v", before.SynthesisEvidence)
	}

	// An unrelated function-body edit reruns code/design/unit keys while the
	// item's Code basis stays valid and the recorded consumed key carries.
	grWriteFile(t, root, "src/auth.go", "package auth\n\nfunc Login() string { return \"ok\" }\n\nfunc Logout() { println(\"bye\") }\n")
	delta := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta", "--relationships", "none", "--inputs-file", grInputsManifest(t, proof))
	run := mustLoadRun(t, root, delta)
	if grContainsString(run.Relationships, "contract_consistency") {
		t.Fatalf("fixture relationship should carry, got assigned %v", run.Relationships)
	}
	if !grContainsString(run.CarriedKeys, "relationship:contract_consistency") {
		t.Fatalf("fixture did not carry the standing relationship: %v", run.CarriedKeys)
	}
	grAutoSubmitRemaining(t, root, delta)
	grFinalizeOK(t, root, delta)
	after := grReadJudgmentBaseline(t, root, "unit", "auth", "verify")
	found := false
	for _, pin := range after.SynthesisEvidence {
		if pin.Path == proof && pin.Hash != "" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("carried synthesis lost its supplied-evidence pins: %+v", after.SynthesisEvidence)
	}

	grWriteFile(t, root, proof, "changed decision evidence\n")
	check, err := validationcache.CheckVerify(root, "auth")
	if err != nil || check.Fresh {
		t.Fatalf("changed cited synthesis evidence must stale the carried synthesis cache: %+v %v", check, err)
	}
	next := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta", "--relationships", "none", "--inputs-file", grInputsManifest(t, proof))
	nextRun := mustLoadRun(t, root, next)
	if !grContainsString(nextRun.Relationships, "contract_consistency") {
		t.Fatalf("changed cited evidence must re-run the carried relationship synthesis, got %v", nextRun.Relationships)
	}
}

// TestVerifySynthesisRerunDropsDisposedCarriedPins pins the carried-synthesis
// pin rule: when a verify delta re-runs the final synthesis because a pinned
// synthesis-evidence file changed, the accepted synthesis is the recorded
// conclusion. A baseline cross finding it suppresses is an input awaiting
// disposition, not evidence that the baseline synthesis conclusion carried, so
// the rewritten cache records only the new synthesis's pin for that path and
// finalizes instead of failing its stale-evidence self-check.
func TestVerifySynthesisRerunDropsDisposedCarriedPins(t *testing.T) {
	root := createCLITestRepo(t)
	main := grWriteSpec(t, root, "auth")
	grWriteFile(t, root, "src/auth.go", "package auth\n")
	proof := "evidence/decision.md"
	grWriteFile(t, root, proof, "decision evidence v1\n")
	manifest := grInputsManifest(t, proof)
	itemKey := "item:auth:auth.core"

	full := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--relationships", "contract_consistency", "--inputs-file", manifest)
	grSubmitOK(t, root, full, "auth.core", grVerifyItemReport("auth.core", main, "src/auth.go"))
	grAutoSubmitRemaining(t, root, full)
	grSubmitOK(t, root, full, "cross", fmt.Sprintf(
		"Cross item: contract_consistency = FAIL — producer and consumer disagree\n"+
			"Cross item finding: contract_consistency = %s/cross/F1\n"+
			"relationship:contract_consistency: %s: all\n"+
			"Cross-check: 0/1 PASS — advisory relationship failure linked to a P2 finding\n"+
			"[P2] relationship — two otherwise valid parts disagree (actionable)\n"+
			"  problem: definitions disagree\n"+
			"  evidence: both definitions read\n"+
			"  impact: combined behavior drifts\n"+
			"  fix: reconcile the definitions\n"+
			"Finding affects: %s/cross/F1 = relationship:contract_consistency,%s\n",
		full, proof, full, itemKey))
	grFinalizeOK(t, root, full)

	before := grReadJudgmentBaseline(t, root, "unit", "auth", "verify")
	var oldFindingID string
	for _, finding := range before.Findings {
		if finding.SourceKey == gaterun.CrossKey {
			oldFindingID = finding.ID
		}
	}
	if oldFindingID == "" {
		t.Fatalf("fixture baseline has no cross finding: %+v", before.Findings)
	}
	oldPin := ""
	for _, pin := range before.SynthesisEvidence {
		if pin.Path == proof {
			oldPin = pin.Hash
		}
	}
	if oldPin == "" {
		t.Fatalf("fixture baseline has no synthesis pin for %s: %+v", proof, before.SynthesisEvidence)
	}

	grWriteFile(t, root, proof, "decision evidence v2 — the relationship now resolves\n")
	delta := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta", "--relationships", "none", "--inputs-file", manifest)
	run := mustLoadRun(t, root, delta)
	if !grNoticeContains(run.Notices, "synthesis evidence changed: "+proof) {
		t.Fatalf("plan did not disclose the changed synthesis evidence: %v", run.Notices)
	}
	if !grContainsString(run.Relationships, "contract_consistency") {
		t.Fatalf("changed synthesis evidence must re-run the standing relationship, got %v", run.Relationships)
	}
	if !grContainsString(run.CarriedKeys, itemKey) {
		t.Fatalf("the item must carry while the synthesis re-runs, got %v", run.CarriedKeys)
	}
	carriedOld := false
	for _, result := range run.CarriedResults {
		for _, finding := range result.Findings {
			if finding.ID == oldFindingID {
				carriedOld = true
			}
		}
	}
	if !carriedOld {
		t.Fatalf("fixture did not attach baseline cross finding %s to a carried result", oldFindingID)
	}

	grSubmitOK(t, root, delta, "cross", fmt.Sprintf(
		"Cross item: contract_consistency = PASS — the changed decision evidence resolves the disagreement\n"+
			"relationship:contract_consistency: %s: all\n"+
			"Cross-check: 1/1 PASS — relationships re-derived over the changed decision evidence\n"+
			"Finding disposition: %s = suppressed — the changed decision evidence resolves the disagreement\n",
		proof, oldFindingID))
	grFinalizeOK(t, root, delta)

	after := grReadJudgmentBaseline(t, root, "unit", "auth", "verify")
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(proof)))
	if err != nil {
		t.Fatal(err)
	}
	wantPin := specpaths.HashText(data)
	pins := 0
	for _, pin := range after.SynthesisEvidence {
		if pin.Path == proof {
			pins++
			if pin.Hash != wantPin || pin.Hash == oldPin {
				t.Fatalf("synthesis pin for %s = %s, want current hash %s (stale %s must be dropped)", proof, pin.Hash, wantPin, oldPin)
			}
		}
	}
	if pins != 1 {
		t.Fatalf("expected exactly one synthesis pin for %s, got %d: %+v", proof, pins, after.SynthesisEvidence)
	}
	for _, finding := range after.Findings {
		if finding.ID == oldFindingID {
			t.Fatalf("suppressed baseline cross finding %s remained in the outcome: %+v", oldFindingID, after.Findings)
		}
	}
	check, err := validationcache.CheckVerify(root, "auth")
	if err != nil || !check.Fresh {
		t.Fatalf("finalized verify cache with the re-run synthesis must be fresh: %+v %v", check, err)
	}
}

// TestVerifySynthesisPinsLogicalEvidenceRef pins the rule that a logical
// reference the final synthesis cites is part of its recorded evidence: a
// change to the resolved dependency spec stales the verify cache, exactly as
// the physical spelling does (framework/verification_scope.md §Input roles).
func TestVerifySynthesisPinsLogicalEvidenceRef(t *testing.T) {
	root := createCLITestRepo(t)
	grWriteSpec(t, root, "dep")
	depSpec := "docs/specs/units/candidate/unit_dep.md"
	main := grWriteSpec(t, root, "auth")
	grWriteFile(t, root, "src/auth.go", "package auth\n")

	id := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--relationships", "contract_consistency", "--inputs-file", grInputsManifest(t, "unit:dep"))
	grSubmitOK(t, root, id, "auth.core", grVerifyItemReport("auth.core", main, "src/auth.go"))
	grAutoSubmitRemaining(t, root, id)
	grSubmitOK(t, root, id, "cross", relationshipReport(t, root, id, map[string]string{"contract_consistency": "unit:dep"}, ""))
	grFinalizeOK(t, root, id)

	state := grReadJudgmentBaseline(t, root, "unit", "auth", "verify")
	pinned := false
	for _, pin := range state.SynthesisEvidence {
		if pin.Path == "unit:dep" && pin.Hash != "" {
			pinned = true
		}
	}
	if !pinned {
		t.Fatalf("the cited logical reference must be pinned, got %+v", state.SynthesisEvidence)
	}
	if check, err := validationcache.CheckVerify(root, "auth"); err != nil || !check.Fresh {
		t.Fatalf("unchanged evidence must leave the cache fresh: %+v %v", check, err)
	}

	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(depSpec)))
	if err != nil {
		t.Fatal(err)
	}
	grWriteFile(t, root, depSpec, strings.Replace(string(data), "Prose.", "Prose revised.", 1))
	if check, err := validationcache.CheckVerify(root, "auth"); err != nil || check.Fresh {
		t.Fatalf("a changed pinned logical reference must stale the cache: %+v %v", check, err)
	}
	delta := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--mode", "delta", "--relationships", "none")
	run := mustLoadRun(t, root, delta)
	if !grNoticeContains(run.Notices, "synthesis evidence changed: unit:dep") {
		t.Fatalf("the plan must disclose the changed logical evidence, got %v", run.Notices)
	}
	if !grContainsString(run.Relationships, "contract_consistency") {
		t.Fatalf("the dead synthesis must re-check the standing relationship, got %v", run.Relationships)
	}
}

// TestVerifySynthesisPinSurvivesLayerMove pins the ingestion normalization a
// physical manifest spelling of a unit spec gets: it is carried as the
// logical reference, so promoting the cited unit — the spec moves from
// candidate/ to stable/ — leaves the synthesis pin resolvable and the
// consumer cache fresh instead of reporting a false STALE against a retired
// path.
func TestVerifySynthesisPinSurvivesLayerMove(t *testing.T) {
	root := createCLITestRepo(t)
	grWriteSpec(t, root, "dep")
	depSpec := "docs/specs/units/candidate/unit_dep.md"
	main := grWriteSpec(t, root, "auth")
	grWriteFile(t, root, "src/auth.go", "package auth\n")

	id := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "candidate", "--relationships", "contract_consistency", "--inputs-file", grInputsManifest(t, depSpec))
	grSubmitOK(t, root, id, "auth.core", grVerifyItemReport("auth.core", main, "src/auth.go"))
	grAutoSubmitRemaining(t, root, id)
	grSubmitOK(t, root, id, "cross", relationshipReport(t, root, id, map[string]string{"contract_consistency": "unit:dep"}, ""))
	grFinalizeOK(t, root, id)

	state := grReadJudgmentBaseline(t, root, "unit", "auth", "verify")
	pinned := false
	for _, pin := range state.SynthesisEvidence {
		if pin.Path == "unit:dep" && pin.Hash != "" {
			pinned = true
		}
	}
	if !pinned {
		t.Fatalf("a physical spec spelling must be pinned as its logical reference, got %+v", state.SynthesisEvidence)
	}

	// Promote the cited unit: its spec moves from candidate/ to stable/ with
	// unchanged content. The logical pin resolves the current layer, so the
	// consumer cache must stay fresh.
	if err := os.MkdirAll(filepath.Join(root, "docs/specs/units/stable"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, filepath.FromSlash(depSpec)), filepath.Join(root, "docs/specs/units/stable/unit_dep.md")); err != nil {
		t.Fatal(err)
	}
	if check, err := validationcache.CheckVerify(root, "auth"); err != nil || !check.Fresh {
		t.Fatalf("a layer move of the cited spec must not stale the cache: %+v %v", check, err)
	}
}
