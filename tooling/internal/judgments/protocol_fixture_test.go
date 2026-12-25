package judgments

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fixtureProtocolHeading returns the full declared heading title whose slug
// matches slug in the real protocol document.
func fixtureProtocolHeading(t *testing.T, document, slug string) string {
	t.Helper()
	for _, decl := range protocolSectionDeclarations[document] {
		if SectionSlug(decl.Heading) == slug {
			return decl.Heading
		}
	}
	t.Fatalf("%s: no declared heading with slug %q", document, slug)
	return ""
}

// writeProtocolFixtureDoc materializes a complete synthetic protocol document
// containing every declared heading so the classification and fingerprint code
// runs against the same document shape as the deployed source docs. overrides
// replace the default fixture body of a heading by its full title.
func writeProtocolFixtureDoc(t *testing.T, root, document string, overrides map[string]string) {
	t.Helper()
	var b strings.Builder
	b.WriteString("# Fixture " + strings.TrimSuffix(document, ".md") + "\n\n")
	for _, decl := range protocolSectionDeclarations[document] {
		content := overrides[decl.Heading]
		if content == "" {
			content = "Fixture " + decl.Heading + "."
		}
		b.WriteString(strings.Repeat("#", decl.Level) + " " + decl.Heading + "\n\n" + content + "\n\n")
	}
	path := filepath.Join(root, "framework", filepath.FromSlash(document))
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(b.String()), 0644); err != nil {
		t.Fatal(err)
	}
}

func fixtureToolingRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "tooling"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "tooling", "manifest.tsv"), []byte("fixture"), 0644); err != nil {
		t.Fatal(err)
	}
	return root
}
