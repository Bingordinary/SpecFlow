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
	status := run.ObjectStatus(states, map[string]string{"2": "fail", "5": "fail"})
	if status["item:a"] != "fail" || status["item:b"] != "pass" || status["section:c"] != "fail" {
		t.Fatalf("incorrect attribution: %v", status)
	}
}
