package gaterun

import (
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validatekeys"
)

func TestAttributionCoversOnlyAssignedFailures(t *testing.T) {
	spec := &SessionSpec{ValidateObjects: []validatekeys.Key{{ID: "item:a", Check: "5"}, {ID: "item:b", Check: "5"}, {ID: "section:c", Check: "2"}}}
	for _, bad := range []string{"Failed object: unknown", "Failed object: item:a\nFailed object: item:a"} {
		if _, _, err := SplitObjectFailures(spec, bad); err == nil {
			t.Fatal("accepted " + bad)
		}
	}
	report, failed, err := SplitObjectFailures(spec, "summary\nFailed object: item:a")
	if err != nil || report != "summary" || failed["item:a"] != "5" {
		t.Fatalf("failed attribution %s %+v %v", report, failed, err)
	}
	run := &Run{ValidateObjects: spec.ValidateObjects}
	states := []*SessionState{{Status: SessionAccepted, Result: &SessionResult{FailedObjects: failed}}}
	status := run.ObjectStatus(states, nil, map[string]string{"2": "fail", "5": "fail"})
	if status["item:a"] != "fail" || status["item:b"] != "pass" || status["section:c"] != "fail" {
		t.Fatalf("incorrect attribution: %v", status)
	}
}

func TestObjectStatusMultiCheckAffectedObjectsScopePerCheck(t *testing.T) {
	run := &Run{ValidateObjects: []validatekeys.Key{
		{ID: "item:a:substance", Check: "5"},
		{ID: "item:b:substance", Check: "5"},
		{ID: "section:x:structure", Check: "1"},
		{ID: "section:y:structure", Check: "1"},
	}}
	finding := Finding{
		ID: "f1", Severity: "P1", SourceKey: "5", AffectedKeys: []string{"1"},
		AffectedObjects: []string{"item:a:substance"},
	}
	got := run.ObjectStatus(nil, []Finding{finding}, map[string]string{"5": "fail", "1": "fail"})
	if got["item:a:substance"] != "fail" || got["item:b:substance"] != "pass" {
		t.Fatalf("check 5 bound-object status = %v, want item:a fail and item:b pass", got)
	}
	if got["section:x:structure"] != "fail" || got["section:y:structure"] != "fail" {
		t.Fatalf("check 1 has no object bound by the finding and must fail all objects: %v", got)
	}
	// A second finding bound to one check-1 object must not hide that check 1
	// is still unbound by the multi-check finding for its other objects.
	second := Finding{ID: "f2", Severity: "P1", SourceKey: "1", AffectedObjects: []string{"section:x:structure"}}
	got = run.ObjectStatus(nil, []Finding{finding, second}, map[string]string{"5": "fail", "1": "fail"})
	if got["section:x:structure"] != "fail" || got["section:y:structure"] != "fail" {
		t.Fatalf("unbound multi-check finding must keep every check-1 object failed: %v", got)
	}
}

func TestObjectStatusUsesFindingAffectedObjects(t *testing.T) {
	run := &Run{ValidateObjects: []validatekeys.Key{
		{ID: "item:a:substance", Check: "5"},
		{ID: "item:b:substance", Check: "5"},
		{ID: "item:c:substance", Check: "5"},
	}}
	state := &SessionState{Status: SessionAccepted, Result: &SessionResult{
		Findings: []Finding{{
			Severity:        "P1",
			AffectedKeys:    []string{"5"},
			AffectedObjects: []string{"item:a:substance"},
		}},
	}}
	got := run.ObjectStatus([]*SessionState{state}, state.Result.Findings, map[string]string{"5": "fail"})
	if got["item:a:substance"] != "fail" || got["item:b:substance"] != "pass" || got["item:c:substance"] != "pass" {
		t.Fatalf("finding-bound object status = %v, want only item:a:substance failed", got)
	}
	// A single-check finding stores its key in SourceKey; the binding must
	// still apply rather than falling back to the whole check.
	state.Result.Findings[0].AffectedKeys = nil
	state.Result.Findings[0].SourceKey = "5"
	got = run.ObjectStatus([]*SessionState{state}, state.Result.Findings, map[string]string{"5": "fail"})
	if got["item:a:substance"] != "fail" || got["item:b:substance"] != "pass" || got["item:c:substance"] != "pass" {
		t.Fatalf("source-key finding-bound object status = %v, want only item:a:substance failed", got)
	}
	// A retained baseline finding (for example, one disposed as "not fixed")
	// must also bound its object when another finding on the check is bound
	// elsewhere.
	retained := append([]Finding(nil), state.Result.Findings...)
	retained = append(retained, Finding{
		ID: "baseline/F1", Severity: "P1", SourceKey: "5", AffectedObjects: []string{"item:b:substance"},
	})
	got = run.ObjectStatus([]*SessionState{state}, retained, map[string]string{"5": "fail"})
	if got["item:a:substance"] != "fail" || got["item:b:substance"] != "fail" || got["item:c:substance"] != "pass" {
		t.Fatalf("retained baseline finding object status = %v, want a and b failed", got)
	}
	// Without object attribution the check-wide fallback remains.
	state.Result.Findings[0].AffectedObjects = nil
	state.Result.Findings[0].SourceKey = ""
	got = run.ObjectStatus([]*SessionState{state}, state.Result.Findings, map[string]string{"5": "fail"})
	for _, id := range []string{"item:a:substance", "item:b:substance", "item:c:substance"} {
		if got[id] != "fail" {
			t.Fatalf("unattributed check failure = %v, want all check objects failed", got)
		}
	}
}
