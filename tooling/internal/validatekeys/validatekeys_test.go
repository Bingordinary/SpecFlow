package validatekeys

import (
	"sort"
	"strings"
	"testing"
)

const fixtureSpec = `---
id: auth
rule_refs: [b_rule_x]
non_behavior_blocks:
  - "Why this design"
---

# Auth

## Design Narrative

### Authentication model
Email/password login issues a token.

### Why this design
Background rationale.

## Promises

promises:
- id: auth.login_api
  summary: Login returns a token.
  source: [Authentication model]
  contract:
    operations:
      login:
        outputs:
          token: {type: string}
- id: auth.session
  summary: Session refresh.
  source: [Authentication model]
  contract:
    operations:
      refresh:
        outputs:
          token: {type: string}

## Acceptance Items

acceptance_item_set:
- id: AUTH-AC-001
  promise: auth.login_api
  source: [Authentication model]
  implementation_surface: src/auth/login.go
  affects:
    files:
    - src/auth/login.go
    evidence_files:
    - docs/evidence.md
    rules:
    - b_rule_x
- id: AUTH-AC-002
  promise: auth.session
  source: [Authentication model]
  affects:
    files:
    - src/auth/session.go
`

func TestParseGraph(t *testing.T) {
	g, err := Parse("auth", fixtureSpec)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(g.Promises) != 2 {
		t.Fatalf("promises = %d, want 2", len(g.Promises))
	}
	if len(g.Items) != 2 {
		t.Fatalf("items = %d, want 2", len(g.Items))
	}
	if !g.NonBehavior["Why this design"] {
		t.Fatalf("non_behavior_blocks was not parsed: %+v", g.NonBehavior)
	}
	if got := g.Items[0].Sources; len(got) != 1 || got[0] != "Authentication model" {
		t.Fatalf("item sources = %v", got)
	}
	if got := g.Items[0].Files; len(got) != 1 || got[0] != "src/auth/login.go" {
		t.Fatalf("item files = %v", got)
	}
	if got := g.Items[0].Rules; len(got) != 1 || got[0] != "b_rule_x" {
		t.Fatalf("item rules = %v", got)
	}
	if got := g.Items[0].EvidenceFiles; len(got) != 1 || got[0] != "docs/evidence.md" {
		t.Fatalf("item evidence files = %v", got)
	}
	if len(g.UnresolvedRefs) != 0 {
		t.Fatalf("unresolved refs = %v", g.UnresolvedRefs)
	}
}

func TestCatalogKeysAndReads(t *testing.T) {
	g, err := Parse("auth", fixtureSpec)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	contract, err := DefaultContract()
	if err != nil {
		t.Fatal(err)
	}
	catalog := BuildCatalog(g, CatalogInput{Unit: "auth"}, contract)
	byID := map[string]Key{}
	for _, k := range catalog.Keys {
		byID[k.ID] = k
	}

	want := []string{
		"item:AUTH-AC-001:substance",
		"item:AUTH-AC-001:promise",
		"item:AUTH-AC-001:source",
		"item:AUTH-AC-001:affects",
		"item:AUTH-AC-002:substance",
		"promise:auth.login_api:contract",
		"promise:auth.login_api:source",
		"promise:auth.login_api:coverage",
		"section:Authentication model:design",
		"section:Authentication model:clarity",
		"section:Authentication model:structure",
		"rule:b_rule_x:section:Authentication model",
		"file:src/auth/login.go",
		"global:graph",
		"global:scope",
		"global:goal-means",
		"global:narrative-coherence",
		"global:cross-behavior-interactions",
	}
	for _, id := range want {
		if _, ok := byID[id]; !ok {
			t.Fatalf("missing key %q", id)
		}
	}

	checkRead := func(id string, reads ...string) {
		t.Helper()
		k, ok := byID[id]
		if !ok {
			t.Fatalf("missing key %q", id)
		}
		for _, read := range reads {
			if !contains(k.Reads, read) {
				t.Fatalf("key %q reads %v, want %q", id, k.Reads, read)
			}
		}
	}
	checkRead("item:AUTH-AC-001:promise", "item:AUTH-AC-001", "promise:auth.login_api")
	checkRead("item:AUTH-AC-001:source", "item:AUTH-AC-001", "section:Authentication model")
	checkRead("item:AUTH-AC-001:affects", "affects_scope:AUTH-AC-001:"+g.affectsDigest["AUTH-AC-001"], "file:src/auth/login.go", "file:docs/evidence.md", "rule:b_rule_x", "affects:AUTH-AC-001:implementation_surface:src/auth/login.go")
	hasRuleDeclarations := false
	for _, read := range byID["item:AUTH-AC-001:affects"].Reads {
		if strings.HasPrefix(read, "rule_declarations:auth:") {
			hasRuleDeclarations = true
		}
	}
	if !hasRuleDeclarations {
		t.Fatalf("item:affects reads %v, missing rule_declarations", byID["item:AUTH-AC-001:affects"].Reads)
	}
	checkRead("section:Authentication model:design", "section:Authentication model", "item:AUTH-AC-001", "promise:auth.login_api")
	if reads := byID["global:graph"].Reads; len(reads) != 1 || !strings.HasPrefix(reads[0], "structure:auth:sha256:") {
		t.Fatalf("global:graph reads %v, want its structural layout fingerprint", reads)
	}
	foundCluster := false
	for _, key := range catalog.Keys {
		if strings.HasPrefix(key.ID, "contradiction:cluster:") && contains(key.Reads, "item:AUTH-AC-001") && contains(key.Reads, "item:AUTH-AC-002") {
			foundCluster = true
			if !contains(key.Reads, "section:Authentication model") {
				t.Fatalf("contradiction cluster reads %v, missing Design Narrative source section", key.Reads)
			}
			for _, promise := range []string{"promise:auth.login_api", "promise:auth.session"} {
				if !contains(key.Reads, promise) {
					t.Fatalf("contradiction cluster reads %v, missing promise contract %q", key.Reads, promise)
				}
			}
		}
	}
	if !foundCluster {
		t.Fatalf("missing contradiction cluster reading AUTH-AC-001 and AUTH-AC-002: %+v", catalog.Keys)
	}
}

func TestCatalogItemAffectsReadsInlineEvidenceFiles(t *testing.T) {
	content := strings.Replace(fixtureSpec, "    evidence_files:\n    - docs/evidence.md", "    evidence_files: [docs/evidence.md]", 1)
	if content == fixtureSpec {
		t.Fatal("fixture edit did not apply")
	}
	g, err := Parse("auth", content)
	if err != nil {
		t.Fatal(err)
	}
	if got := g.Items[0].EvidenceFiles; len(got) != 1 || got[0] != "docs/evidence.md" {
		t.Fatalf("inline evidence files = %v", got)
	}
	contract, err := DefaultContract()
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range BuildCatalog(g, CatalogInput{Unit: "auth"}, contract).Keys {
		if key.ID == "item:AUTH-AC-001:affects" && !contains(key.Reads, "file:docs/evidence.md") {
			t.Fatalf("inline evidence file is not a read ref: %v", key.Reads)
		}
	}
}

func TestCatalogItemAffectsReadsImplementationSurfaceChange(t *testing.T) {
	contract, err := DefaultContract()
	if err != nil {
		t.Fatal(err)
	}
	readsFor := func(content string) []string {
		g, err := Parse("auth", content)
		if err != nil {
			t.Fatal(err)
		}
		for _, key := range BuildCatalog(g, CatalogInput{Unit: "auth"}, contract).Keys {
			if key.ID == "item:AUTH-AC-001:affects" {
				return key.Reads
			}
		}
		t.Fatal("item:AUTH-AC-001:affects missing")
		return nil
	}
	before := strings.Join(readsFor(fixtureSpec), "|")
	changed := strings.Replace(fixtureSpec, "implementation_surface: src/auth/login.go", "implementation_surface: src/auth/session.go", 1)
	if changed == fixtureSpec {
		t.Fatal("fixture edit did not apply")
	}
	after := strings.Join(readsFor(changed), "|")
	if before == after {
		t.Fatalf("implementation_surface change left item:affects read set unchanged: %s", before)
	}
}

func TestCatalogItemAffectsReadsRuleRefsChange(t *testing.T) {
	contract, err := DefaultContract()
	if err != nil {
		t.Fatal(err)
	}
	readsFor := func(content string) string {
		g, err := Parse("auth", content)
		if err != nil {
			t.Fatal(err)
		}
		for _, key := range BuildCatalog(g, CatalogInput{Unit: "auth"}, contract).Keys {
			if key.ID == "item:AUTH-AC-001:affects" {
				return strings.Join(key.Reads, "|")
			}
		}
		t.Fatal("item:AUTH-AC-001:affects missing")
		return ""
	}
	before := readsFor(fixtureSpec)
	changed := strings.Replace(fixtureSpec, "rule_refs: [b_rule_x]", "rule_refs: [b_rule_x, b_rule_y]", 1)
	if changed == fixtureSpec {
		t.Fatal("fixture edit did not apply")
	}
	after := readsFor(changed)
	if before == after {
		t.Fatalf("rule_refs change left item:affects read set unchanged: %s", before)
	}
}

func TestParseRejectsUnresolvedSource(t *testing.T) {
	content := strings.Replace(fixtureSpec, "source: [Authentication model]", "source: [No Such Block]", 1)
	g, err := Parse("auth", content)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(g.UnresolvedRefs) != 1 || g.UnresolvedRefs[0] != "No Such Block" {
		t.Fatalf("unresolved refs = %v", g.UnresolvedRefs)
	}
}

func TestParseRejectsDuplicateItemID(t *testing.T) {
	content := strings.Replace(fixtureSpec, "- id: AUTH-AC-002", "- id: AUTH-AC-001", 1)
	if _, err := Parse("auth", content); err == nil {
		t.Fatal("expected duplicate item id error")
	}
}

func TestParseNonBehaviorInlineList(t *testing.T) {
	content := strings.Replace(fixtureSpec, "non_behavior_blocks:\n  - \"Why this design\"", "non_behavior_blocks: [\"Why this design\"]", 1)
	g, err := Parse("auth", content)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !g.NonBehavior["Why this design"] {
		t.Fatalf("inline non_behavior_blocks was not parsed: %+v", g.NonBehavior)
	}
}

// TestCatalogWholeUnitJudgmentsReadEvidence pins the evidence-record input of
// the whole-unit judgments that the checklist says must include it: goal-means,
// cross-behavior interactions, scope, and acceptance coverage.
func TestCatalogWholeUnitJudgmentsReadEvidence(t *testing.T) {
	g, err := Parse("auth", fixtureSpec)
	if err != nil {
		t.Fatal(err)
	}
	contract, err := DefaultContract()
	if err != nil {
		t.Fatal(err)
	}
	catalog := BuildCatalog(g, CatalogInput{Unit: "auth", EvidenceBase: "unit_auth"}, contract)
	byID := map[string]Key{}
	for _, key := range catalog.Keys {
		byID[key.ID] = key
	}
	for _, id := range []string{"global:goal-means", "global:cross-behavior-interactions", "global:scope", "global:acceptance-coverage"} {
		key, ok := byID[id]
		if !ok {
			t.Fatalf("missing key %q", id)
		}
		if !contains(key.Reads, "evidence:unit_auth") {
			t.Fatalf("%s reads %v, want evidence:unit_auth", id, key.Reads)
		}
	}
}

// TestCatalogPairsItemsBySurfaceAndFile pins the Check 5b relation sources:
// items that share only a verification surface or an affects.files entry are
// still compared for contradictions, because the checklist requires that
// comparison even when they share no promise or source.
func TestCatalogPairsItemsBySurfaceAndFile(t *testing.T) {
	content := `---
id: auth
---
# Auth

## Design Narrative
### Login
Login behavior.

## Promises
promises:
- id: auth.login_api
  summary: Login returns a token.
  source: [Login]
  contract:
    operations:
      login:
        outputs:
          token: {type: string}

## Acceptance Items
acceptance_item_set:
- id: AUTH-AC-001
  promise: auth.login_api
  source: [Login]
  verification_surface: api
  affects:
    files:
    - src/auth/login.go
- id: AUTH-AC-002
  source: [Login]
  verification_surface: api
  affects:
    files:
    - src/auth/login.go
`
	g, err := Parse("auth", content)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if g.Items[0].VerificationSurface != "api" || g.Items[1].VerificationSurface != "api" {
		t.Fatalf("verification surfaces = %q, %q", g.Items[0].VerificationSurface, g.Items[1].VerificationSurface)
	}
	contract, err := DefaultContract()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, key := range BuildCatalog(g, CatalogInput{Unit: "auth"}, contract).Keys {
		if strings.HasPrefix(key.ID, "contradiction:cluster:") && contains(key.Reads, "item:AUTH-AC-001") && contains(key.Reads, "item:AUTH-AC-002") {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("items sharing a verification surface and an affects.files entry have no contradiction object")
	}
}

// TestCatalogHolisticReadsWholeUnit pins the dependency surfaces of the
// decomposed rule check and the still-holistic scope check: a rule × section
// object reads only that section, while scope integrity reads the whole unit.
func TestCatalogHolisticReadsWholeUnit(t *testing.T) {
	g, err := Parse("auth", fixtureSpec)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]Key{}
	contract, err := DefaultContract()
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range BuildCatalog(g, CatalogInput{Unit: "auth"}, contract).Keys {
		byID[key.ID] = key
	}
	rule, ok := byID["rule:b_rule_x:section:Authentication model"]
	if !ok {
		t.Fatal("rule:b_rule_x:section:Authentication model missing")
	}
	if contains(rule.Reads, "unit:auth") {
		t.Fatalf("a section-local rule object must not read the whole unit, got %v", rule.Reads)
	}
	if !contains(rule.Reads, "section:Authentication model") {
		t.Fatalf("rule object must read its section, got %v", rule.Reads)
	}
	scope, ok := byID["global:scope"]
	if !ok {
		t.Fatal("global:scope (Check 3) missing")
	}
	if !contains(scope.Reads, "unit:auth") {
		t.Fatalf("scope object must read the whole unit design, got %v", scope.Reads)
	}
}

func TestContradictionClusterIsPerGroupNotPerPair(t *testing.T) {
	g, err := Parse("auth", `---
id: auth
---
# Auth
## Design Narrative
### Shared
Shared behavior.
## Promises
promises:
- id: auth.core
  summary: Core.
  source: [Shared]
  contract: {invariants: [core]}
## Acceptance Items
acceptance_item_set:
- id: auth.a
  source: [Shared]
  description: Given a, When a, Then a.
- id: auth.b
  source: [Shared]
  description: Given b, When b, Then b.
- id: auth.c
  source: [Shared]
  description: Given c, When c, Then c.
`)
	if err != nil {
		t.Fatal(err)
	}
	contract, err := DefaultContract()
	if err != nil {
		t.Fatal(err)
	}
	catalog := BuildCatalog(g, CatalogInput{Unit: "auth"}, contract)
	var clusters []Key
	for _, key := range catalog.Keys {
		if strings.HasPrefix(key.ID, "contradiction:") {
			clusters = append(clusters, key)
		}
	}
	if len(clusters) != 1 {
		t.Fatalf("three related items must produce one contradiction cluster, got %d: %+v", len(clusters), clusters)
	}
	for _, id := range []string{"item:auth.a", "item:auth.b", "item:auth.c"} {
		if !contains(clusters[0].Reads, id) {
			t.Fatalf("cluster reads %v, missing %q", clusters[0].Reads, id)
		}
	}
}

// TestOversizedContradictionClusterPreservesAllPairs proves the split of a
// large connected group into bounded covering clusters: every cluster stays
// within the size limit and every original pair still appears together in at
// least one cluster, so no Check 5b comparison is dropped.
func TestOversizedContradictionClusterPreservesAllPairs(t *testing.T) {
	var b strings.Builder
	b.WriteString("---\nid: auth\n---\n# Auth\n## Design Narrative\n### Shared\nShared behavior.\n## Promises\npromises:\n- id: auth.core\n  summary: Core.\n  source: [Shared]\n  contract: {invariants: [core]}\n## Acceptance Items\nacceptance_item_set:\n")
	const itemCount = 40
	for i := 0; i < itemCount; i++ {
		id := "auth.item" + string(rune('A'+i/26)) + string(rune('a'+i%26))
		b.WriteString("- id: " + id + "\n  promise: auth.core\n  source: [Shared]\n  verification_surface: api\n  affects:\n    files:\n    - src/shared.go\n")
	}
	g, err := Parse("auth", b.String())
	if err != nil {
		t.Fatal(err)
	}
	contract, err := DefaultContract()
	if err != nil {
		t.Fatal(err)
	}
	catalog := BuildCatalog(g, CatalogInput{Unit: "auth"}, contract)
	var clusters []Key
	for _, key := range catalog.Keys {
		if strings.HasPrefix(key.ID, "contradiction:cluster:") {
			clusters = append(clusters, key)
		}
	}
	if len(clusters) < 2 {
		t.Fatalf("oversized group was not split: %d cluster(s)", len(clusters))
	}
	itemIDs := make([]string, 0, itemCount)
	for _, item := range g.Items {
		itemIDs = append(itemIDs, itemRef(item.ID))
	}
	covered := map[string]bool{}
	for _, cluster := range clusters {
		members := make([]string, 0, len(cluster.Reads))
		for _, read := range cluster.Reads {
			if strings.HasPrefix(read, "item:") {
				members = append(members, read)
			}
		}
		if len(members) > maxContradictionClusterItems {
			t.Fatalf("cluster covers %d member items, exceeds limit %d: %v", len(members), maxContradictionClusterItems, cluster.Reads)
		}
		for i := 0; i < len(members); i++ {
			for j := i + 1; j < len(members); j++ {
				pair := []string{members[i], members[j]}
				sort.Strings(pair)
				covered[strings.Join(pair, "\x00")] = true
			}
		}
	}
	for i := 0; i < len(itemIDs); i++ {
		for j := i + 1; j < len(itemIDs); j++ {
			pair := []string{itemIDs[i], itemIDs[j]}
			sort.Strings(pair)
			if !covered[strings.Join(pair, "\x00")] {
				t.Fatalf("pair %v is not covered by any contradiction cluster", pair)
			}
		}
	}
}

func TestAffectsFieldsKeepsColonInListEntry(t *testing.T) {
	files, evidenceFiles, rules, err := affectsFields("  affects:\n    files:\n    - docs/a:b.md\n    evidence_files:\n    - docs/c:d.md\n    rules:\n    - b_rule_x\n")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(files, ",") != "docs/a:b.md" || strings.Join(evidenceFiles, ",") != "docs/c:d.md" || strings.Join(rules, ",") != "b_rule_x" {
		t.Fatalf("affects fields = files %v evidence %v rules %v", files, evidenceFiles, rules)
	}
}
