package codeanchor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveClosureCrossFileAndUnrelatedCarries(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"pkg/a.go": `package pkg

func Login() string { return helper() }

func Unrelated() {}
`,
		"pkg/helper.go": `package pkg

func helper() string { return "x" }
`,
	}
	for rel, content := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	deps, err := Resolve(root, []string{"pkg/a.go", "pkg/helper.go"}, []string{"pkg/a.go#Login"})
	if err != nil {
		t.Fatal(err)
	}
	if len(deps["pkg/helper.go"]) == 0 || !strings.Contains(strings.Join(deps["pkg/helper.go"], ","), "region:code_symbol:helper:") {
		t.Fatalf("closure missing called helper in helper.go: %+v", deps)
	}
	if strings.Contains(strings.Join(deps["pkg/a.go"], ","), "Unrelated") {
		t.Fatalf("unreferenced function entered closure: %+v", deps)
	}
}

func TestResolveTypePullsMethods(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "pkg", "a.go")
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`package pkg

type Thing struct{}

func (t Thing) Run() { helper() }

func helper() {}
`), 0644); err != nil {
		t.Fatal(err)
	}
	deps, err := Resolve(root, []string{"pkg/a.go"}, []string{"pkg/a.go#Thing"})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(deps["pkg/a.go"], ",")
	for _, want := range []string{"region:code_symbol:Thing:", "region:code_symbol:Thing.Run:", "region:code_symbol:helper:"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("type closure missing %s: %v", want, deps)
		}
	}
}

func TestResolveFallsBackOnUnsupportedAnchor(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("hi\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(root, []string{"a.txt"}, []string{"a.txt#X"}); err == nil {
		t.Fatal("non-Go anchor must fail for whole-surface fallback")
	}
}
