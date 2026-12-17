package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/promote"
)

func TestAcceptanceSchemaValidationAndPublication(t *testing.T) {
	for _, field := range []string{"verification_method", "pass_condition", "runnable", "complete"} {
		t.Run(field, func(t *testing.T) {
			root := createCLITestRepo(t)
			grEnableMissionLayout(t, root)
			grWriteFile(t, root, "src/demo.go", "package demo\n")
			path := grWriteSpecItems(t, root, "demo", "none", "none", []string{"demo.first", "demo.second"})
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			content := string(data)
			if field != "complete" {
				index := strings.Index(content, "  - id: demo.second")
				var kept []string
				for _, line := range strings.Split(content[index:], "\n") {
					if !strings.HasPrefix(line, "    "+field+":") {
						kept = append(kept, line)
					}
				}
				content = content[:index] + strings.Join(kept, "\n")
				grWriteFile(t, root, "docs/specs/units/candidate/unit_demo.md", content)
			}
			var stdout, stderr bytes.Buffer
			err = runValidate([]string{"candidate", "--repo-root", root, "--unit", "demo"}, &stdout, &stderr)
			if field == "complete" {
				if err != nil {
					t.Fatalf("valid shape rejected: %v\n%s", err, stdout.String())
				}
			} else if err == nil || !strings.Contains(stdout.String(), "demo.second") || !strings.Contains(stdout.String(), field) {
				t.Fatalf("malformed shape accepted or unidentified: %v\n%s", err, stdout.String())
			}
			if field == "complete" {
				ownershipCheckCandidate(t, root, "demo")
				out, err := publicationPromote(t, root, "unit", "demo")
				if err != nil {
					t.Fatalf("valid publication rejected: %v\n%s", err, out)
				}
				stable := publicationFiles(t, root)[filepath.Join(root, "docs/specs/units/stable/unit_demo.md")]
				if stable != content {
					t.Fatal("valid publication did not preserve the complete spec")
				}
				return
			}
			if _, err := grPlanRaw(root, "--gate", "validate", "--unit", "demo", "--target", "candidate"); err == nil || !strings.Contains(err.Error(), field) {
				t.Fatalf("malformed spec reached planning: %v", err)
			}
			before := publicationFiles(t, root)
			result := promote.Promote(root, "demo", false)
			out := strings.Join(result.Issues, "; ")
			if result.Passed || !strings.Contains(out, "demo.second") || !strings.Contains(out, field) {
				t.Fatalf("publication accepted malformed shape or failed elsewhere: %s", out)
			}
			if after := publicationFiles(t, root); !reflect.DeepEqual(before, after) {
				t.Fatal("shape rejection changed publication files, caches or candidates")
			}
		})
	}
}
