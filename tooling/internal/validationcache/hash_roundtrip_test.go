package validationcache

import (
	"reflect"
	"strings"
	"testing"
)

// TestCacheHashOnlyRoundTrip verifies that an entry carrying only its
// whole-file hash and per-check markers survives render → parse unchanged,
// and that the rendered format never emits chunk fields.
func TestCacheHashOnlyRoundTrip(t *testing.T) {
	entry := FileEntry{
		Path: "docs/specs/units/candidate/unit_auth.md",
		Hash: "sha256:abc",
		Checks: []CheckEntry{
			{Check: "1"},
			{Check: "item:auth:AUTH-AC-001", Lens: "alignment"},
		},
	}
	w := CacheWrite{
		Command:   "validate",
		Unit:      "auth",
		Mode:      "full",
		Result:    "pass",
		Target:    "candidate",
		Timestamp: "2026-01-01T00:00:00Z",
		Entries:   []FileEntry{entry},
	}
	fm, err := renderCacheFrontmatter(w, "auth")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(fm, "chunker:") || strings.Contains(fm, "chunks:") {
		t.Fatalf("rendered cache must not emit chunk fields:\n%s", fm)
	}
	parsed, err := parseCache([]byte(fm + "\n---\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed.Files) != 1 {
		t.Fatalf("expected one parsed entry, got %d", len(parsed.Files))
	}
	got := parsed.Files[0]
	if got.Path != entry.Path || got.Hash != entry.Hash {
		t.Fatalf("hash entry did not round-trip: %+v", got)
	}
	if len(got.Checks) != len(entry.Checks) {
		t.Fatalf("checks did not round-trip: %+v", got.Checks)
	}
	for i := range entry.Checks {
		want := checkEntry{Check: entry.Checks[i].Check, Status: entry.Checks[i].Status, Lens: entry.Checks[i].Lens}
		if !reflect.DeepEqual(got.Checks[i], want) {
			t.Fatalf("check %d did not round-trip: got %+v want %+v", i, got.Checks[i], want)
		}
	}
}
