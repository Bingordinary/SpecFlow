package reviewrun

import (
	"fmt"
	"os"
	"regexp"
	"strings"
)

var findingHeadingPattern = regexp.MustCompile(`^(F-[A-Za-z0-9][A-Za-z0-9._-]*) \((P[0-3]), blocking: (yes|no)\) — (.+)$`)

// Finding is one mechanically parsed review finding block. Blocking is the
// severity-derived value; it is not an independent judgment.
type Finding struct {
	ID       string
	Severity string
	Blocking string
}

// FindingsCheckResult reports the read-only validation of a review output
// file's ## Findings section.
type FindingsCheckResult struct {
	File             string
	Findings         []Finding
	BlockingFindings []string
	AnyBlocking      bool
	Diagnostics      []string
	Valid            bool
}

// ValidateFindings validates the fixed finding block metadata in a review
// output file's ## Findings section content. It checks only the mechanical
// envelope: finding IDs, severity, blocking consistency, and required fields.
func ValidateFindings(section string) []string {
	_, diagnostics := parseFindingsSection(section)
	return diagnostics
}

// CheckFindingsFile reads one review output file, validates its ## Findings
// section, and reports each finding's severity-derived blocking result plus
// blocking_findings and any_blocking. It never writes files or decides the
// review conclusion.
func CheckFindingsFile(file string) FindingsCheckResult {
	result := FindingsCheckResult{File: file}
	raw, err := os.ReadFile(file)
	if err != nil {
		result.Diagnostics = append(result.Diagnostics, fmt.Sprintf("cannot read review output file: %v", err))
		return result
	}
	section, present, diagnostics := extractFindingsSection(string(raw))
	if len(diagnostics) > 0 {
		result.Diagnostics = append(result.Diagnostics, diagnostics...)
		return result
	}
	if !present {
		result.Diagnostics = append(result.Diagnostics, "missing ## Findings section")
		return result
	}
	findings, diagnostics := parseFindingsSection(section)
	result.Diagnostics = append(result.Diagnostics, diagnostics...)
	result.Findings = findings
	for _, finding := range findings {
		if finding.Blocking == "yes" {
			result.BlockingFindings = append(result.BlockingFindings, finding.ID)
		}
	}
	result.AnyBlocking = len(result.BlockingFindings) > 0
	result.Valid = len(result.Diagnostics) == 0
	return result
}

func parseFindingsSection(section string) ([]Finding, []string) {
	trimmed := strings.TrimSpace(strings.ReplaceAll(section, "\r\n", "\n"))
	if trimmed == "" {
		return nil, []string{"Findings section is empty; use none or fixed finding blocks"}
	}
	if trimmed == "none" {
		return nil, nil
	}
	lines := strings.Split(strings.ReplaceAll(section, "\r\n", "\n"), "\n")
	findings := []Finding{}
	diagnostics := []string{}
	seenIDs := map[string]bool{}
	var current *findingBuilder
	finish := func() {
		if current == nil {
			return
		}
		diagnostics = append(diagnostics, current.validate()...)
		findings = append(findings, Finding{
			ID:       current.id,
			Severity: current.severity,
			Blocking: blockingForSeverity(current.severity),
		})
		current = nil
	}
	for i, rawLine := range lines {
		lineNo := i + 1
		line := strings.TrimRight(rawLine, " \t")
		trimmedLine := strings.TrimSpace(line)
		if trimmedLine == "" {
			continue
		}
		if strings.HasPrefix(line, "## ") {
			finish()
			heading := strings.TrimSpace(strings.TrimPrefix(line, "## "))
			match := findingHeadingPattern.FindStringSubmatch(heading)
			if match == nil {
				diagnostics = append(diagnostics, fmt.Sprintf("line %d: malformed finding heading %q; expected ## F-<id> (P0|P1|P2|P3, blocking: yes|no) — <title>", lineNo, line))
				continue
			}
			id := match[1]
			if seenIDs[id] {
				diagnostics = append(diagnostics, "duplicate finding id: "+id)
			}
			seenIDs[id] = true
			current = &findingBuilder{
				id:             id,
				severity:       match[2],
				headerBlocking: match[3],
			}
			continue
		}
		if current == nil {
			diagnostics = append(diagnostics, fmt.Sprintf("line %d: unexpected content in Findings section before the first finding heading: %q", lineNo, trimmedLine))
			continue
		}
		if !strings.HasPrefix(trimmedLine, "- ") {
			continue
		}
		field := strings.TrimSpace(strings.TrimPrefix(trimmedLine, "- "))
		switch {
		case strings.HasPrefix(field, "blocking:"):
			current.blocking = append(current.blocking, strings.TrimSpace(strings.TrimPrefix(field, "blocking:")))
		case strings.HasPrefix(field, "evidence:"):
			current.evidence = append(current.evidence, strings.TrimSpace(strings.TrimPrefix(field, "evidence:")))
		case strings.HasPrefix(field, "recommended fix:"):
			current.recommendedFix = append(current.recommendedFix, strings.TrimSpace(strings.TrimPrefix(field, "recommended fix:")))
		}
	}
	finish()
	return findings, diagnostics
}

type findingBuilder struct {
	id             string
	severity       string
	headerBlocking string
	blocking       []string
	evidence       []string
	recommendedFix []string
}

func (f *findingBuilder) validate() []string {
	diagnostics := []string{}
	expected := blockingForSeverity(f.severity)
	if f.headerBlocking != expected {
		diagnostics = append(diagnostics, fmt.Sprintf("%s: severity %s requires blocking: %s, heading declares blocking: %s", f.id, f.severity, expected, f.headerBlocking))
	}
	switch len(f.blocking) {
	case 0:
		diagnostics = append(diagnostics, fmt.Sprintf("%s: missing required field: - blocking: %s", f.id, expected))
	case 1:
		declared := f.blocking[0]
		if declared != "yes" && declared != "no" {
			diagnostics = append(diagnostics, fmt.Sprintf("%s: field - blocking value %q must be yes|no", f.id, declared))
		} else if declared != expected {
			diagnostics = append(diagnostics, fmt.Sprintf("%s: severity %s requires blocking: %s, field declares blocking: %s", f.id, f.severity, expected, declared))
		}
		if declared != f.headerBlocking {
			diagnostics = append(diagnostics, fmt.Sprintf("%s: heading blocking: %s disagrees with field blocking: %s", f.id, f.headerBlocking, declared))
		}
	default:
		diagnostics = append(diagnostics, fmt.Sprintf("%s: field - blocking must appear exactly once", f.id))
	}
	diagnostics = append(diagnostics, validateRequiredFindingField(f.id, "evidence", f.evidence)...)
	diagnostics = append(diagnostics, validateRequiredFindingField(f.id, "recommended fix", f.recommendedFix)...)
	return diagnostics
}

func validateRequiredFindingField(findingID, name string, values []string) []string {
	switch len(values) {
	case 0:
		return []string{fmt.Sprintf("%s: missing required field: - %s: <text>", findingID, name)}
	case 1:
		if values[0] == "" {
			return []string{fmt.Sprintf("%s: field - %s must not be empty", findingID, name)}
		}
		return nil
	default:
		diagnostics := []string{fmt.Sprintf("%s: field - %s must appear exactly once", findingID, name)}
		for _, value := range values {
			if value == "" {
				diagnostics = append(diagnostics, fmt.Sprintf("%s: field - %s must not be empty", findingID, name))
			}
		}
		return diagnostics
	}
}

func extractFindingsSection(text string) (string, bool, []string) {
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	headings := 0
	start := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == "## Findings" {
			headings++
			if start == -1 {
				start = i
			}
		}
	}
	if headings == 0 {
		return "", false, nil
	}
	if headings > 1 {
		return "", true, []string{"duplicate ## Findings section"}
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		line := lines[i]
		if !strings.HasPrefix(line, "## ") {
			continue
		}
		name := strings.TrimSpace(strings.TrimPrefix(line, "## "))
		if closesFindingsSection(name) {
			end = i
			break
		}
	}
	return strings.Join(lines[start+1:end], "\n"), true, nil
}

// closesFindingsSection reports whether a level-2 heading is the fixed section
// that follows Findings in a governed review file: run-state files continue at
// Resume, and a scoped review report continues at Conclusion or ends the file.
// Every other level-2 heading inside the Findings range is malformed finding
// content, never a silent section boundary — otherwise a mistyped finding
// heading would drop that finding and its blocking status from the check.
func closesFindingsSection(name string) bool {
	switch name {
	case "Resume", "Conclusion":
		return true
	default:
		return false
	}
}

func blockingForSeverity(severity string) string {
	switch severity {
	case "P0", "P1":
		return "yes"
	case "P2", "P3":
		return "no"
	}
	return ""
}
