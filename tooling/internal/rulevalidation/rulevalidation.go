package rulevalidation

import (
	"fmt"
	"strings"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/clauses"
)

type CheckResult struct {
	Name    string
	Status  CheckStatus
	Details string
}

type CheckStatus int

const (
	Pass CheckStatus = iota
	Fail
	Warn
)

func (s CheckStatus) String() string {
	switch s {
	case Pass:
		return "PASS"
	case Fail:
		return "FAIL"
	case Warn:
		return "WARN"
	default:
		return "UNKNOWN"
	}
}

type RuleResult struct {
	RuleID string
	Passed bool
	Checks []CheckResult
}

func ValidateRule(repoRoot, ruleID string) *RuleResult {
	r := &RuleResult{RuleID: ruleID}

	r.Checks = append(r.Checks, checkFrontmatter(repoRoot, ruleID))
	r.Checks = append(r.Checks, checkFilenameConsistency(repoRoot, ruleID))
	r.Checks = append(r.Checks, checkIDScopeConsistency(repoRoot, ruleID))
	r.Checks = append(r.Checks, checkPromotionOwner(repoRoot, ruleID))
	r.Checks = append(r.Checks, checkProhibitedFields(repoRoot, ruleID))

	content, err := readRuleFile(repoRoot, ruleID)
	if err != nil {
		r.Checks = append(r.Checks, CheckResult{Name: "Clauses", Status: Fail, Details: err.Error()})
	} else if _, err = clauses.Parse(ruleID, content); err != nil {
		r.Checks = append(r.Checks, CheckResult{Name: "Clauses", Status: Fail, Details: err.Error()})
	} else {
		r.Checks = append(r.Checks, CheckResult{Name: "Clauses", Status: Pass})
	}
	r.Passed = len(r.Failures()) == 0
	return r
}

// Failures returns only the mechanical blockers used by planning and publication.
func (r *RuleResult) Failures() []string {
	var issues []string
	for _, check := range r.Checks {
		if check.Status == Fail {
			issues = append(issues, check.Name+": "+check.Details)
		}
	}
	return issues
}

func FormatResult(r *RuleResult) string {
	var buf strings.Builder

	fmt.Fprintf(&buf, "Rule: %s\n", r.RuleID)
	fmt.Fprintf(&buf, "Validate result: ")
	if r.Passed {
		buf.WriteString("PASS\n")
	} else {
		buf.WriteString("FAIL\n")
	}
	fmt.Fprintf(&buf, "Failed checks: %d\n\n", len(r.Failures()))

	for _, c := range r.Checks {
		fmt.Fprintf(&buf, "%s: %s", c.Name, c.Status)
		if c.Details != "" {
			fmt.Fprintf(&buf, " — %s", c.Details)
		}
		buf.WriteString("\n")
	}

	if !r.Passed {
		buf.WriteString("\nFix the issues above and re-run validate.\n")
	} else {
		buf.WriteString("\nGo-level checks passed. Agent should complete Check 6 (Rule Body Quality) before writing cache.\n")
	}
	return buf.String()
}
