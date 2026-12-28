package judgments

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSpecContextUsesActiveContentAcrossLayers(t *testing.T) {
	root := t.TempDir()
	write := func(layer, name, content string) {
		t.Helper()
		path := filepath.Join(root, "docs/specs/units", layer, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	context := func(layer string) string {
		t.Helper()
		value, err := SpecContext(root, "auth", layer)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	write("stable", "unit_auth.md", "approved requirement\n")
	write("candidate", "unit_auth.md", "approved requirement\r\n")
	stable := context("stable")
	if context("candidate") != stable {
		t.Fatal("layer or line endings changed identical spec context")
	}
	write("candidate", "unit_auth.md", "draft requirement\n")
	if context("candidate") == stable {
		t.Fatal("a candidate main-spec change shared the stable context")
	}
}

func TestSpecContextIgnoresNonSpecFiles(t *testing.T) {
	root := t.TempDir()
	write := func(layer, content string) {
		t.Helper()
		path := filepath.Join(root, "docs/specs/units", layer, "unit_auth.md")
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("candidate", "same\n")
	before, err := SpecContext(root, "auth", "candidate")
	if err != nil {
		t.Fatal(err)
	}
	extra := filepath.Join(root, "docs/notes/unit_auth.md")
	if err := os.MkdirAll(filepath.Dir(extra), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(extra, []byte("extra\n"), 0644); err != nil {
		t.Fatal(err)
	}
	after, err := SpecContext(root, "auth", "candidate")
	if err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatal("a non-spec file changed the unit spec context")
	}
}
