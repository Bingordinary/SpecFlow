package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specpaths"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validationcache"
)

// Use identical rule text, specs and content edits at both scales. Seed
// judgments instead of measuring agent latency in a deterministic CLI test.
func TestClauseScale(t *testing.T) {
	for _, size := range []int{10, 40} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			root := createValidateRepo(t)
			grEnableMissionLayout(t, root)
			var globals []string
			for i := 0; i < 15; i++ {
				scope := "bound"
				id := fmt.Sprintf("b_rule_area%d", i-5)
				if i < 5 {
					scope = "global"
					id = fmt.Sprintf("g_rule_area%d", i)
					globals = append(globals, id)
				}
				rule := fmt.Sprintf("---\nrule_id: %s\nrule_scope: %s\n---\nBackground.\n## Clauses\nclauses:\n", id, scope)
				for j := 0; j < 6+i%2; j++ {
					rule += fmt.Sprintf("  - id: c%d\n    applies_when: Requests of type %d\n    constraint: Enforce limit %d\n", j, j, j)
				}
				grWriteFile(t, root, specpaths.RuleStableFileRef(id), rule)
			}
			for i := 0; i < size; i++ {
				name := fmt.Sprintf("service%d", i)
				var items []string
				for j := 0; j < 20; j++ {
					items = append(items, fmt.Sprintf("%s.action%d", name, j))
				}
				provider := "none"
				if i > 0 {
					provider = fmt.Sprintf("service%d", (i-1)/2)
				}
				path := grWriteSpecItems(t, root, name, provider, fmt.Sprintf("b_rule_area%d", i%10), items)
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				text := string(data)
				var promises string
				for j := 1; j < 5; j++ {
					id := fmt.Sprintf("%s.api%d", name, j)
					promises += fmt.Sprintf("  - id: %s\n    summary: API.\n    source: [Narrative]\n    contract: {invariants: [api%d]}\n", id, j)
					text = strings.Replace(text, "id: "+items[j]+"\n    promise: "+name+".core", "id: "+items[j]+"\n    promise: "+id, 1)
				}
				text = strings.Replace(text, "\n## Acceptance Items", promises+"\n## Acceptance Items", 1)
				if err = os.WriteFile(path, []byte(text), 0644); err != nil {
					t.Fatal(err)
				}
			}
			names := make([]string, size)
			for i := range names {
				name := fmt.Sprintf("service%d", i)
				names[i] = name
				main := specpaths.CandidateUnitSpecFileRef(name)
				var entries []validationcache.FileEntry
				refs := []string{main, "rule:" + fmt.Sprintf("b_rule_area%d", i%10)}
				for _, id := range globals {
					refs = append(refs, "rule:"+id)
				}
				for _, ref := range refs {
					entry, err := validationcache.BuildEvidenceEntry(root, ref)
					if err != nil {
						t.Fatal(err)
					}
					entries = append(entries, *entry)
				}
				state := validateJudgmentsForSpec(t, filepath.Join(root, main), name)
				if i != 0 {
					state = strings.ReplaceAll(state, `"result":"PASS"`, `"result":"NA"`)
				}
				w := withPromiseFormat(t, root, name, "candidate", validationcache.CacheWrite{Command: "validate", Unit: name, Mode: "full", Result: "pass", Target: "candidate", Standards: fixtureStandards(t, root), Entries: entries, Judgments: state})
				if _, err := validationcache.WriteCache(root, "unit", name, w); err != nil {
					t.Fatal(err)
				}
			}
			check := func(label string, want int) {
				start := time.Now()
				stale := 0
				for _, name := range names {
					v, err := validationcache.CheckValidate(root, name)
					if err != nil {
						t.Fatal(err)
					}
					if !v.Fresh {
						stale++
						if label == "initial" {
							t.Fatalf("%s: %s", name, v.Reason)
						}
					}
				}
				t.Logf("%s: %d/%d stale (%v)", label, stale, size, time.Since(start))
				if stale != want {
					t.Errorf("%s stale=%d want=%d", label, stale, want)
				}
			}
			check("initial", 0)
			path := filepath.Join(root, specpaths.RuleStableFileRef(globals[0]))
			replaceInFile(t, path, "Background.", "Explanation.")
			check("prose", 0)
			replaceInFile(t, path, "Enforce limit 0", "Enforce limit 99")
			check("constraint", 1)
			replaceInFile(t, path, "Requests of type 0", "Requests of any type")
			check("scope", size)
		})
	}
}
