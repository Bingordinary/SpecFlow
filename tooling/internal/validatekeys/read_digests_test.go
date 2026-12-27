package validatekeys

import (
	"strings"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/contenthash"
)

func TestRegionReadDigests(t *testing.T) {
	g, err := Parse("auth", fixtureSpec)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	base := RegionReadDigests(fixtureSpec, g, "", nil)
	for _, ref := range []string{
		"section:Authentication model",
		"item:AUTH-AC-001",
		"promise:auth.login_api",
	} {
		if base[ref] == "" {
			t.Fatalf("expected a region identity for %s, got %v", ref, base)
		}
	}

	// CRLF checkout yields the same identities.
	crlf := RegionReadDigests(strings.ReplaceAll(fixtureSpec, "\n", "\r\n"), g, "", nil)
	for ref, cid := range base {
		if crlf[ref] != cid {
			t.Fatalf("CRLF identity differs for %s: %s vs %s", ref, crlf[ref], cid)
		}
	}

	// Editing one section changes only that section's identity; other regions
	// keep theirs.
	edited := strings.Replace(fixtureSpec, "Email/password login issues a token.", "Email/password login issues a short-lived token.", 1)
	if edited == fixtureSpec {
		t.Fatal("fixture edit did not apply")
	}
	changed := RegionReadDigests(edited, g, "", nil)
	if changed["section:Authentication model"] == base["section:Authentication model"] {
		t.Fatal("an edited section must change its identity")
	}
	if changed["item:AUTH-AC-001"] != base["item:AUTH-AC-001"] {
		t.Fatal("an untouched item must keep its identity when another region is edited")
	}

	// Promise identities match the exact located promise region and stay
	// stable when only a neighboring promise or heading changes.
	for _, promise := range g.Promises {
		region, ok := contenthash.LocatePromiseRegion(fixtureSpec, promise.ID)
		if !ok {
			t.Fatalf("promise %q must be locatable", promise.ID)
		}
		if got, want := base["promise:"+promise.ID], contenthash.RegionCID(region.Text); got != want {
			t.Fatalf("promise %q digest = %s, want RegionCID(region.Text) %s", promise.ID, got, want)
		}
	}
	neighborEdited := strings.Replace(fixtureSpec, "- id: auth.session", "- id: auth.session_renamed", 1)
	if neighborEdited == fixtureSpec {
		t.Fatal("neighbor promise edit did not apply")
	}
	gNeighbor, err := Parse("auth", neighborEdited)
	if err != nil {
		t.Fatalf("Parse neighbor edit: %v", err)
	}
	nb := RegionReadDigests(neighborEdited, gNeighbor, "", nil)
	if nb["promise:auth.login_api"] != base["promise:auth.login_api"] {
		t.Fatalf("editing the next promise changed an untouched promise identity: %s vs %s", base["promise:auth.login_api"], nb["promise:auth.login_api"])
	}

	// A file-final section keeps its identity when a new section is appended
	// immediately, and so does a file-final evidence section.
	appended := fixtureSpec + "## Extra\nextra content\n"
	gAppended, err := Parse("auth", appended)
	if err != nil {
		t.Fatalf("Parse appended: %v", err)
	}
	appendedDigests := RegionReadDigests(appended, gAppended, "", nil)
	if appendedDigests["section:Acceptance Items"] != base["section:Acceptance Items"] {
		t.Fatalf("appending a section changed the untouched last section identity: %s vs %s", base["section:Acceptance Items"], appendedDigests["section:Acceptance Items"])
	}

	// An evidence-record section gets its own identity keyed by the bound item.
	evidence := "---\nunit: auth\n---\n\n# Evidence\n\n## Login behavior\n\nKeys:\n  - item:AUTH-AC-001\n\nObserved login.\n"
	sections, err := ParseEvidenceRecord("unit_auth", evidence, g)
	if err != nil {
		t.Fatalf("ParseEvidenceRecord: %v", err)
	}
	withEvidence := RegionReadDigests(fixtureSpec, g, evidence, sections)
	if withEvidence["evidence_section:AUTH-AC-001"] == "" {
		t.Fatalf("expected an evidence-section identity, got %v", withEvidence)
	}
	updatedEvidence := strings.Replace(evidence, "Observed login.", "Observed logout.", 1)
	updatedSections, err := ParseEvidenceRecord("unit_auth", updatedEvidence, g)
	if err != nil {
		t.Fatalf("ParseEvidenceRecord updated: %v", err)
	}
	updated := RegionReadDigests(fixtureSpec, g, updatedEvidence, updatedSections)
	if updated["evidence_section:AUTH-AC-001"] == withEvidence["evidence_section:AUTH-AC-001"] {
		t.Fatal("an edited evidence section must change its identity")
	}
	if updated["item:AUTH-AC-001"] != withEvidence["item:AUTH-AC-001"] {
		t.Fatal("editing the evidence record must not change the spec item identity")
	}
	appendedEvidence := evidence + "## Logout behavior\n\nKeys:\n  - item:AUTH-AC-002\n\nObserved logout.\n"
	appendedSections, err := ParseEvidenceRecord("unit_auth", appendedEvidence, g)
	if err != nil {
		t.Fatalf("ParseEvidenceRecord appended: %v", err)
	}
	appendedEvidenceDigests := RegionReadDigests(fixtureSpec, g, appendedEvidence, appendedSections)
	if appendedEvidenceDigests["evidence_section:AUTH-AC-001"] != withEvidence["evidence_section:AUTH-AC-001"] {
		t.Fatal("appending an evidence section changed an untouched evidence-section identity")
	}
}
