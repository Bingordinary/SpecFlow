package contenthash

import (
	"strings"
	"testing"
)

const clauseBasisSpec = "---\nid: tool\nrule_refs: none\n---\n\n# tool\n\n## Design Narrative\n\n### Narrative\n\nCore behavior.\n\n## Promises\n\npromises:\n  - id: tool.core\n    summary: Core.\n    source: [Narrative]\n    contract: {invariants: [core]}\n\n## Acceptance Items\n\nacceptance_item_set:\n  - id: tool.item_a\n    promise: tool.core\n    source: [Narrative]\n    description: Given a, When b, Then c.\n    pass_condition: A passes.\n  - id: tool.item_b\n    promise: tool.core\n    source: [Narrative]\n    description: Given d, When e, Then f.\n    pass_condition: B passes.\n"

func TestClauseBasisDepResolvesAndHoldsByRegion(t *testing.T) {
	cases := []struct {
		anchor string
		prefix string
	}{
		{"item:tool.item_a", "region:acceptance_item:tool.item_a:"},
		{"item:tool.item_b", "region:acceptance_item:tool.item_b:"},
		{"promise:tool.core", "region:promise:tool.core:"},
		{"tool.core", "region:promise:tool.core:"},
		{"Design Narrative", "region:section:Design Narrative:"},
		{"Narrative", "region:subsection:Narrative:"},
		{"whole-unit", "region:unit:"},
	}
	deps := map[string]string{}
	for _, tc := range cases {
		dep, ok := ClauseBasisDep(clauseBasisSpec, tc.anchor)
		if !ok {
			t.Fatalf("anchor %q must resolve", tc.anchor)
		}
		if !strings.HasPrefix(dep, tc.prefix) {
			t.Fatalf("anchor %q resolved to %q, want prefix %q", tc.anchor, dep, tc.prefix)
		}
		if !ClauseBasisUsable([]string{dep}) {
			t.Fatalf("anchor %q produced unusable pin %q", tc.anchor, dep)
		}
		if !DepsPresent(clauseBasisSpec, []string{dep}) {
			t.Fatalf("anchor %q pin %q must hold for the same text", tc.anchor, dep)
		}
		deps[tc.anchor] = dep
	}
	editedA := strings.Replace(clauseBasisSpec, "pass_condition: A passes.", "pass_condition: A passes after edit.", 1)
	if DepsPresent(editedA, []string{deps["item:tool.item_a"]}) {
		t.Fatal("an edit inside the item must invalidate its item anchor")
	}
	if !DepsPresent(editedA, []string{deps["item:tool.item_b"]}) {
		t.Fatal("an edit to another item must not invalidate the item anchor")
	}
	if !DepsPresent(editedA, []string{deps["Design Narrative"]}) {
		t.Fatal("an item edit must not invalidate an unrelated section anchor")
	}
	if DepsPresent(editedA, []string{deps["whole-unit"]}) {
		t.Fatal("any spec edit must invalidate the whole-unit anchor")
	}
}

func TestClauseBasisUsableRejectsMissingAndMalformedRecords(t *testing.T) {
	if ClauseBasisUsable(nil) || ClauseBasisUsable([]string{}) {
		t.Fatal("an empty basis record must be unusable")
	}
	for _, bad := range []string{"bogus", "region:", "region:unknown:sha256:0123", "region:section:Heading:not-a-cid", "region:unit:sha256:short"} {
		if ClauseBasisUsable([]string{bad}) {
			t.Fatalf("malformed basis %q must be unusable", bad)
		}
	}
}
