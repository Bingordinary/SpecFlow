package codehygiene

import (
	"os"
	"path/filepath"
	"testing"
)

func rules(ds []Diagnostic) map[string]bool {
	out := map[string]bool{}
	for _, d := range ds {
		out[d.Rule] = true
	}
	return out
}

func TestScanReportsMechanicalRules(t *testing.T) {
	ds := Scan("main.go", []byte("package main\nfunc main() {  \nprintln(\"x\")\n}\n\n\n"))
	got := rules(ds)
	for _, want := range []string{"go-formatting", "trailing-whitespace", "trailing-blank-lines"} {
		if !got[want] {
			t.Errorf("missing rule %s in %+v", want, ds)
		}
	}
	noNewline := rules(Scan("a.txt", []byte("hello")))
	if !noNewline["missing-final-newline"] {
		t.Fatal("missing final newline was not reported")
	}
	if ds := Scan("clean.go", []byte("package main\n\nfunc main() {}\n")); len(ds) != 0 {
		t.Fatalf("clean file reported diagnostics: %+v", ds)
	}
}

func TestScanPathsReadOnlyAndCanonical(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "src"), 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "src", "a.txt")
	original := []byte("value \n")
	if err := os.WriteFile(path, original, 0644); err != nil {
		t.Fatal(err)
	}
	ds, err := ScanPaths(root, []string{"./src/a.txt", "src/a.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if len(ds) != 1 || ds[0].Rule != "trailing-whitespace" || ds[0].Path != "src/a.txt" {
		t.Fatalf("diagnostics = %+v", ds)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(original) {
		t.Fatal("lint modified the file")
	}
}
