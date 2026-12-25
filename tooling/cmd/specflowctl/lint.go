package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/codehygiene"
)

func runLint(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("lint", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repoRootPtr := fs.String("repo-root", ".", "repository root")
	pathsPtr := fs.String("paths", "", "comma-separated repository-relative code file paths")
	formatPtr := fs.String("format", "text", "output format: text or json")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*pathsPtr) == "" {
		return fmt.Errorf("--paths is required (comma-separated repository-relative code file paths)")
	}
	paths := []string{}
	for _, p := range strings.Split(*pathsPtr, ",") {
		if p = strings.TrimSpace(p); p != "" {
			paths = append(paths, p)
		}
	}
	diagnostics, err := codehygiene.ScanPaths(*repoRootPtr, paths)
	if err != nil {
		return err
	}
	switch strings.TrimSpace(*formatPtr) {
	case "json":
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(struct {
			Diagnostics []codehygiene.Diagnostic `json:"diagnostics"`
			Count       int                      `json:"count"`
		}{Diagnostics: diagnostics, Count: len(diagnostics)})
	case "", "text":
		if len(diagnostics) == 0 {
			fmt.Fprintln(stdout, "lint: clean")
			return nil
		}
		for _, d := range diagnostics {
			col := ""
			if d.Column > 0 {
				col = fmt.Sprintf(":%d", d.Column)
			}
			fmt.Fprintf(stdout, "%s:%d%s: %s: %s\n", d.Path, d.Line, col, d.Rule, d.Message)
		}
		fmt.Fprintf(stdout, "lint: %d mechanical diagnostic(s)\n", len(diagnostics))
		return nil
	default:
		return fmt.Errorf("unsupported --format %q (use text or json)", *formatPtr)
	}
}
