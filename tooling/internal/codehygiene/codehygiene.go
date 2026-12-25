// Package codehygiene computes mechanical, read-only code-hygiene diagnostics.
// These diagnostics are objective formatting facts; they are never reviewer
// findings and never enter a gate result or cache.
package codehygiene

import (
	"bytes"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/repopath"
)

type Diagnostic struct {
	Path    string `json:"path"`
	Line    int    `json:"line"`
	Column  int    `json:"column,omitempty"`
	Rule    string `json:"rule"`
	Message string `json:"message"`
}

// Scan computes mechanical diagnostics for one text file.
func Scan(path string, data []byte) []Diagnostic {
	var out []Diagnostic
	if len(data) == 0 {
		return out
	}
	lines := strings.Split(string(data), "\n")
	for i, line := range lines {
		trimmed := strings.TrimRight(line, " \t")
		if len(trimmed) != len(line) {
			col := len(trimmed) + 1
			out = append(out, Diagnostic{
				Path: path, Line: i + 1, Column: col, Rule: "trailing-whitespace",
				Message: "line ends with whitespace",
			})
		}
	}
	if !bytes.HasSuffix(data, []byte("\n")) {
		out = append(out, Diagnostic{
			Path: path, Line: len(lines), Rule: "missing-final-newline",
			Message: "file does not end with a newline",
		})
	} else {
		// Count trailing blank lines: a blank line is an empty line before the
		// final newline terminator. More than one trailing newline is a
		// trailing blank line.
		trimmed := strings.TrimRight(string(data), "\n")
		trailing := len(data) - len(trimmed)
		if trailing > 1 {
			out = append(out, Diagnostic{
				Path: path, Line: len(lines) - trailing + 1, Rule: "trailing-blank-lines",
				Message: fmt.Sprintf("file ends with %d trailing newlines", trailing),
			})
		}
	}
	if strings.HasSuffix(path, ".go") {
		formatted, err := format.Source(data)
		if err == nil && !bytes.Equal(formatted, data) {
			line := firstDifferenceLine(lines, strings.Split(string(formatted), "\n"))
			out = append(out, Diagnostic{
				Path: path, Line: line, Rule: "go-formatting",
				Message: "file is not gofmt-formatted",
			})
		}
	}
	return out
}

func firstDifferenceLine(a, b []string) int {
	for i := 0; i < len(a) || i < len(b); i++ {
		if i >= len(a) || i >= len(b) || a[i] != b[i] {
			return i + 1
		}
	}
	return 1
}

// ScanPaths resolves each repository-relative path and scans it. It is
// read-only and fails closed when a path is missing, outside the repository,
// or not a regular file.
func ScanPaths(repoRoot string, paths []string) ([]Diagnostic, error) {
	seen := map[string]bool{}
	var all []Diagnostic
	for _, raw := range paths {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		canonical, err := repopath.Canonical(repoRoot, raw)
		if err != nil {
			return nil, err
		}
		if seen[canonical] {
			continue
		}
		seen[canonical] = true
		full := filepath.Join(repoRoot, filepath.FromSlash(canonical))
		info, err := os.Stat(full)
		if err != nil {
			return nil, err
		}
		if info.IsDir() {
			return nil, fmt.Errorf("lint path %s is a directory; pass code files", raw)
		}
		data, err := os.ReadFile(full)
		if err != nil {
			return nil, err
		}
		all = append(all, Scan(canonical, data)...)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Path != all[j].Path {
			return all[i].Path < all[j].Path
		}
		if all[i].Line != all[j].Line {
			return all[i].Line < all[j].Line
		}
		if all[i].Rule != all[j].Rule {
			return all[i].Rule < all[j].Rule
		}
		return all[i].Message < all[j].Message
	})
	return all, nil
}
