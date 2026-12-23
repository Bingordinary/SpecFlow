package clauses

import (
	"strings"
	"testing"
)

const example = "## Clauses\nclauses:\n  - id: storage.delete\n    applies_when: Deletes records\n    constraint: Save timestamp\n"

func TestFormalTerms(t *testing.T) {
	for _, bad := range []string{"", example + example, example + "---\n{}\n", example + "  - id: storage.delete\n    applies_when: Other\n    constraint: One\n", example + "    extra: forbidden\n", strings.Replace(example, "Deletes records", "", 1), strings.Replace(example, "Save timestamp", "", 1), strings.Replace(example, "storage.delete", "/id", 1)} {
		if _, err := Parse("g_rule_data", bad); err == nil {
			t.Errorf("accepted invalid rule %q", bad)
		}
	}
}

func TestExclusionMustHoldForBothGates(t *testing.T) {
	rule, key := "b_rule_data", "b_rule_data/storage.delete"
	load := func(s string) Set {
		terms, err := Parse(rule, s)
		if err != nil {
			t.Fatal(err)
		}
		return terms
	}
	old := load(example)
	draft := load(strings.Replace(example, "Save timestamp", "Append log", 1))
	expanded := load(strings.Replace(example, "Deletes records", "Modifies records", 1))
	decision := old[key]
	decision.Result = "NA"
	decision.Evidence = "Read-only unit"
	excluded := Set{key: decision}
	decision.Result = "PASS"
	applies := Set{key: decision}
	if !Equivalent(rule, old, draft, excluded, excluded) || Equivalent(rule, old, draft, excluded, applies) || Equivalent(rule, old, draft, excluded, nil) || Equivalent(rule, old, expanded, excluded, excluded) {
		t.Fatal("unsafe rule equivalence")
	}
	if len(excluded.Changes(rule, nil)) != 1 || len(Set{}.Changes(rule, draft)) != 1 || len(excluded.Changes(rule, draft)) != 0 {
		t.Fatal("clause membership or exclusion ignored")
	}
}
