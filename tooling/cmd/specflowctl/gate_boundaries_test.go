package main

import (
	"os"
	"strings"
	"testing"
)

func TestCandidatePrecheckBeforeGatePlan(t *testing.T) {
	root := createCLITestRepo(t)
	path := grWriteSpec(t, root, "auth")
	grWriteFile(t, root, "src/auth.go", "package auth\n")
	args := []string{"--gate", "validate", "--unit", "auth", "--target", "candidate"}
	id := grPlan(t, root, args...)
	replaceInFile(t, path, "Prose.", "See docs/specs/units/candidate/unit_auth.md.")
	for _, mode := range []string{"full", "delta"} {
		if _, err := grPlanRaw(root, append(args, "--mode", mode, "--replace-open")...); err == nil || !strings.Contains(err.Error(), "Body layer-path") {
			t.Errorf("%s plan must reject a failed unit precheck: %v", mode, err)
		}
	}
	if status := mustLoadRun(t, root, id).Status; status != "open" {
		t.Fatalf("failed replacement changed the original run to %s", status)
	}
}

func TestRulePrecheckBeforeGatePlan(t *testing.T) {
	root := createCLITestRepo(t)
	id := "b_rule_http"
	path := grWriteFile(t, root, "docs/specs/rules/candidate/"+id+".md", publicationRuleText(id, "global", "## Constraint\n\nUse TLS."))
	args := []string{"--gate", "validate", "--rule", id, "--target", "candidate"}
	if _, err := grPlanRaw(root, args...); err == nil || !strings.Contains(err.Error(), "ID/Scope") {
		t.Errorf("inconsistent rule reached planning: %v", err)
	}
	replaceInFile(t, path, "rule_scope: global", "rule_scope: bound\npromotion_owner_unit: absent")
	grPlan(t, root, args...)
}

func TestStableVerifyRetainedMismatchSeverity(t *testing.T) {
	for _, tc := range []struct{ grade, result, blocking string }{
		{"P2", "pass", "false"}, {"P1", "fail", "true"},
	} {
		t.Run(tc.grade, func(t *testing.T) {
			root := createCLITestRepo(t)
			candidate := grWriteSpec(t, root, "auth")
			main := "docs/specs/units/stable/unit_auth.md"
			grWriteFile(t, root, main, mustRead(t, candidate))
			if err := os.Remove(candidate); err != nil {
				t.Fatal(err)
			}
			grWriteFile(t, root, "src/auth.go", "package auth\n")
			id := grPlan(t, root, "--gate", "verify", "--unit", "auth", "--target", "stable")
			grSubmitOK(t, root, id, "auth.core", grVerifyMismatchReport("auth.core", main, "src/auth.go", tc.grade))
			grSubmitOK(t, root, id, "cross", grCrossReport(main, "Description"))
			grFinalizeOK(t, root, id)
			cache := grReadCache(t, root, "docs/specs/meta/validation/unit/auth/verify_result.md")
			for _, want := range []string{"target: stable", "result: " + tc.result, "blocking: " + tc.blocking} {
				if !strings.Contains(cache, want) {
					t.Fatalf("expected %q in %s", want, cache)
				}
			}
		})
	}
}
