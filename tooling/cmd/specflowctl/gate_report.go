package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/gaterun"
)

// parsedReport is the mechanically extracted content of one session report:
// verdicts, findings, and synthesis records.
type parsedReport struct {
	Observations            []gaterun.Finding
	ObservationDispositions []gaterun.FindingDisposition
	Verdicts                map[string]string // check key -> verdict token
	CrossItems              map[string]string // fixed cross item -> PASS | FAIL
	CrossItemFindings       map[string]string // failed cross item -> new cross finding id
	Findings                []gaterun.Finding
	// FindingNumber is the highest report-order finding number the parser
	// assigned across every block (code observations and design findings
	// share one counter). The design retain path continues from it so a
	// retained observation never reuses another finding's id.
	FindingNumber      int
	EffectiveStatus    map[string]string
	QualityConclusions map[string]string
	Dispositions       []gaterun.FindingDisposition
	// BaselineDispositions is a validate check session's disposition of each
	// injected baseline finding (framework/verification_scope.md §Delta Runs
	// → Failure recovery).
	BaselineDispositions []gaterun.FindingDisposition
	Ownerships           []gaterun.FindingOwnership
	Analysis             map[string]string
	FileGateFindings     map[string]string // file key -> gate_findings content
	// SpecBasis records, per design key, the spec anchors the block declared
	// (narrative-block headings and promise entry ids). The design record's
	// spec pins are derived from them.
	SpecBasis map[string][]string
	// CodeBasis records, per verify item key, the code anchors the item block
	// declared (`path#symbol`).
	CodeBasis map[string][]string
	// RelationshipConsumed records the Cross item keys declaration of one
	// final-synthesis relationship.
	RelationshipConsumed map[string][]string
	// Rows is a unit-scan session's checklist row results
	// (framework/validation_cache.md §Unit-scan row bookkeeping).
	Rows []gaterun.ScanRowResult
}

// itemMismatchTypeSet is the fixed MISMATCH type vocabulary of an item
// session's detection verdict (`MISMATCH (type)`; see
// framework/verification_scope.md §Sub-agent Prompt Assembly). Surplus belongs
// to the unit-level scan, not to an item.
var itemMismatchTypeSet = func() map[string]bool {
	out := make(map[string]bool, len(itemMismatchTypes))
	for _, value := range itemMismatchTypes {
		out[value] = true
	}
	return out
}()

var (
	findingRe           = regexp.MustCompile(`^[ \t]*-?[ \t]*\[(P0|P1|P2|P3)\][ \t]*(.+)$`)
	resolutionLabelRe   = regexp.MustCompile(`\((?:actionable|needs_decision)\)\s*$`)
	factAnchorRe        = regexp.MustCompile(`(?m)^[ \t]*-?[ \t]*fact_anchor:\s*\S`)
	gateFindingsRe      = regexp.MustCompile(`(?mi)^[ \t]*gate_findings:\s*(\S[^\n]*)$`)
	gateFindingsEntryRe = regexp.MustCompile(`^\[(?:P0|P1)\][ \t]+\S`)
	reasonCharRe        = regexp.MustCompile(`[\p{L}\p{N}]`)
	dispositionRe       = regexp.MustCompile(`(?m)^[ \t]*-?[ \t]*Finding disposition:\s*(\S+)\s*=\s*(` + strings.Join(crossDispositions, "|") + `)(?:\s*->\s*(\S+))?(?:\s+[—-]\s+(.+))?\s*$`)
	baselineRe          = regexp.MustCompile(`(?m)^[ \t]*-?[ \t]*Baseline finding:\s*(\S+)\s*=\s*(fixed|not fixed|superseded)(?:\s+[—-]\s+(.+))?\s*$`)
	findingAffectsRe    = regexp.MustCompile(`(?m)^[ \t]*-?[ \t]*Finding affects:\s*(\S+)\s*=\s*(.+?)\s*$`)
	findingObjectsRe    = regexp.MustCompile(`(?m)^[ \t]*-?[ \t]*Finding objects:\s*(\S+)\s*=\s*(.+?)\s*$`)
	codeBasisLineRe     = regexp.MustCompile(`(?m)^[ \t]*-?[ \t]*Code basis:\s*(\S[^\n]*?)\s*$`)
	ownershipRe         = regexp.MustCompile(`(?m)^[ \t]*-?[ \t]*Finding ownership:\s*(\S+)\s*=\s*owned_by\s+(\S+)\s+[—-]\s+evidence:\s*(.+?)\s*;\s*reason:\s*(.+?)\s*$`)
	ownershipLineRe     = regexp.MustCompile(`(?m)^[ \t]*-?[ \t]*Finding ownership:`)
	crossItemLineRe     = regexp.MustCompile(`^Cross item:\s*([a-z][a-z0-9_]*)\s*=\s*(PASS|FAIL)\s+[—-]\s+(\S.*)$`)
	crossItemFindingRe  = regexp.MustCompile(`^Cross item finding:\s*([a-z][a-z0-9_]*)\s*=\s*(\S+)\s*$`)
	crossItemKeysRe     = regexp.MustCompile(`^Cross item keys:\s*([a-z][a-z0-9_]*)\s*=\s*(\S.*)$`)
	crossSummaryRe      = regexp.MustCompile(`(?m)^[ \t]*-?[ \t]*Cross-check:[ \t]*(\d+)[ \t]*/[ \t]*(\d+)[ \t]+(PASS|FAIL)[ \t]+[—-][ \t]+(\S[^\n]*)$`)
)

// parseSessionReport validates one session report against its planned session:
// every check key has exactly one verdict line with an allowed token and
// blocking verdicts carry a reason. The tooling records evidence from the
// run's input surface — the report declares no dependency scope. See
// framework/verification_scope.md §Coverage Model → Session report contract.
func parseSessionReport(absRoot string, run *gaterun.Run, spec *gaterun.SessionSpec, report string) (*parsedReport, error) {
	if strings.TrimSpace(report) == "" {
		return nil, fmt.Errorf("empty report")
	}
	report = strings.ReplaceAll(report, "\r\n", "\n")
	if gaterun.IsQualityKind(spec.Kind) {
		return parseQualitySessionReport(absRoot, run, spec, report)
	}
	out := &parsedReport{Verdicts: map[string]string{}, EffectiveStatus: map[string]string{}, Analysis: map[string]string{}}
	verdictLines := map[int]bool{}
	if gaterun.IsItemKind(spec.Kind) {
		// A verify session judges its acceptance items directly: each item
		// carries an alignment verdict and, for a mismatch, the finding with
		// its root cause, severity, and repair direction (there is no separate
		// analysis session in the coverage model).
		lines, err := parseVerifyItemReport(run, spec, report, out)
		if err != nil {
			return nil, err
		}
		verdictLines = lines
	} else if spec.Kind == gaterun.SessionKindUnit {
		// The unit-level scan session reports Step 1 (structural alignment) and
		// Step 5 (implementation integrity and surplus) once for the whole unit.
		lines, err := parseVerifyUnitReport(run, spec, report, out)
		if err != nil {
			return nil, err
		}
		verdictLines = lines
	} else {
		for _, key := range spec.CheckKeys {
			token, _, lineIdx, err := extractVerdict(run.TargetKind, spec, key, report)
			if err != nil {
				return nil, err
			}
			out.Verdicts[key] = token
			verdictLines[lineIdx] = true
		}
		if err := validateSessionBodyStructure(run, spec, report, out); err != nil {
			return nil, err
		}
	}
	if !gaterun.IsAlignmentKind(spec.Kind) {
		// Finding ids are run-scoped — {run_id}/{session_id}/F{n} — so they
		// are unique by construction across runs: a finding authored by this
		// report can never collide with a carried finding from an earlier
		// run (see framework/verification_scope.md §Coverage Model →
		// Session report contract).
		for i, extracted := range extractFindings(report) {
			// The unified finding format carries a resolution label on the
			// entry line (framework/_atoms/misc/report_skeleton.md); the final
			// synthesis's new findings use the same label so a blocking
			// needs_decision finding reaches the failure record and fresh.
			if !resolutionLabelRe.MatchString(extracted.text) {
				return nil, fmt.Errorf("finding [%s] %s carries no resolution label (`(actionable)` or `(needs_decision)`)", extracted.severity, extracted.text)
			}
			if err := validateFindingDetail(extracted.detail, extracted.resolution); err != nil {
				return nil, fmt.Errorf("finding [%s] %s: %w", extracted.severity, extracted.text, err)
			}
			sourceKey := ""
			if spec.Kind == gaterun.SessionKindCross {
				sourceKey = gaterun.CrossKey
			}
			if len(spec.CheckKeys) == 1 {
				sourceKey = spec.CheckKeys[0]
			}
			out.Findings = append(out.Findings, gaterun.Finding{
				ID:         fmt.Sprintf("%s/%s/F%d", run.RunID, spec.SessionID, i+1),
				Severity:   extracted.severity,
				Resolution: extracted.resolution,
				Text:       extracted.text,
				Detail:     extracted.detail,
				SourceKey:  sourceKey,
			})
		}
	}
	if spec.Kind == gaterun.SessionKindChecks {
		if err := parseFindingAffects(report, out); err != nil {
			return nil, err
		}
		if err := parseFindingObjects(report, out, spec); err != nil {
			return nil, err
		}
		seenBaseline := map[string]bool{}
		for _, m := range baselineRe.FindAllStringSubmatch(report, -1) {
			id := strings.TrimSpace(m[1])
			if seenBaseline[id] {
				return nil, fmt.Errorf("report disposes baseline finding %q more than once", id)
			}
			seenBaseline[id] = true
			if strings.TrimSpace(m[3]) == "" {
				return nil, fmt.Errorf("baseline finding disposition %q (%s) requires evidence — what the current content shows at the finding's location", id, m[2])
			}
			out.BaselineDispositions = append(out.BaselineDispositions, gaterun.FindingDisposition{FindingID: id, Action: m[2], Reason: strings.TrimSpace(m[3])})
		}
		for i := range out.Findings {
			finding := &out.Findings[i]
			keys := findingKeySet(*finding)
			if len(keys) == 0 {
				return nil, fmt.Errorf("finding %q must declare Finding affects with its check keys", finding.ID)
			}
			for key := range keys {
				if !stringInList(spec.CheckKeys, key) {
					return nil, fmt.Errorf("finding %q affects unassigned check %q", finding.ID, key)
				}
			}
			if finding.SourceKey == "" {
				finding.SourceKey = sortedFindingKeys(keys, "")[0]
			}
			finding.AffectedKeys = sortedFindingKeys(keys, finding.SourceKey)
		}
	}
	if spec.Kind == gaterun.SessionKindCross {
		if err := parseCrossSynthesis(report, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func validateSessionBodyStructure(run *gaterun.Run, spec *gaterun.SessionSpec, report string, out *parsedReport) error {
	switch {
	case isUnitValidateCheck5(run, spec):
		return validateUnitAcceptanceBody(report)
	case spec.Kind == gaterun.SessionKindCross:
		return validateCrossItemBody(run, report, out)
	default:
		return nil
	}
}

func runHasCurrentOrCarriedKey(run *gaterun.Run, key string) bool {
	if key == "" || key == gaterun.CrossKey || gaterun.IsRelationshipKey(key) {
		return false
	}
	if ck := run.CoverageByKey(key); ck != nil {
		return true
	}
	return stringInList(run.CarriedKeys, key)
}

func validateCrossItemBody(run *gaterun.Run, report string, out *parsedReport) error {
	gate := run.Gate
	items := crossItemsFor(run)
	seen := make(map[string]bool, len(items))
	links := make(map[string]string, len(items))
	out.CrossItems = make(map[string]string, len(items))
	if out.Analysis == nil {
		out.Analysis = map[string]string{}
	}
	passed := 0
	summaryLines := 0
	for _, line := range strings.Split(report, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Cross-check:") || strings.HasPrefix(line, "- Cross-check:") {
			summaryLines++
		}
		if strings.HasPrefix(line, "Cross item keys:") {
			match := crossItemKeysRe.FindStringSubmatch(line)
			if match == nil {
				return fmt.Errorf("malformed Cross item keys line %q: expected `Cross item keys: <relationship_name> = <key>[,<key>...]`", line)
			}
			if !stringInList(items, match[1]) {
				return fmt.Errorf("unknown Cross item keys key %q", match[1])
			}
			if out.RelationshipConsumed == nil {
				out.RelationshipConsumed = map[string][]string{}
			}
			if _, exists := out.RelationshipConsumed[match[1]]; exists {
				return fmt.Errorf("duplicate Cross item keys for %q", match[1])
			}
			keys, err := parseGateList(match[2])
			if err != nil {
				return fmt.Errorf("Cross item keys %q: %w", match[1], err)
			}
			if len(keys) == 0 {
				return fmt.Errorf("Cross item keys %q declares no keys", match[1])
			}
			for _, key := range keys {
				if !runHasCurrentOrCarriedKey(run, key) {
					return fmt.Errorf("Cross item keys %q names key %q that is not a local coverage key in this run's coverage or carried keys", match[1], key)
				}
			}
			out.RelationshipConsumed[match[1]] = keys
			continue
		}
		if strings.HasPrefix(line, "Cross item finding:") {
			match := crossItemFindingRe.FindStringSubmatch(line)
			if match == nil {
				return fmt.Errorf("malformed Cross item finding line %q: expected `Cross item finding: <relationship_name> = <finding_id>`, where <relationship_name> is the bare relationship name the Cross item line prints, not its `relationship:<name>` logical key", line)
			}
			if !stringInList(items, match[1]) {
				hint := ""
				if len(items) > 0 {
					hint = " — use the bare relationship name the Cross item line prints (" + strings.Join(items, ", ") + "), not its `relationship:<name>` logical key"
				}
				return fmt.Errorf("unknown Cross item finding key %q for %s%s", match[1], gate, hint)
			}
			if _, exists := links[match[1]]; exists {
				return fmt.Errorf("duplicate Cross item finding for %q", match[1])
			}
			links[match[1]] = match[2]
			continue
		}
		if !strings.HasPrefix(line, "Cross item:") {
			continue
		}
		match := crossItemLineRe.FindStringSubmatch(line)
		if match == nil {
			return fmt.Errorf("malformed Cross item line %q: expected `Cross item: <key> = PASS|FAIL — <reason>`", line)
		}
		key := match[1]
		if !stringInList(items, key) {
			return fmt.Errorf("unknown Cross item %q for %s", key, gate)
		}
		if seen[key] {
			return fmt.Errorf("duplicate Cross item %q", key)
		}
		seen[key] = true
		out.CrossItems[key] = match[2]
		out.Analysis[gaterun.RelationshipKey(key)] = match[2]
		if match[2] == "PASS" {
			passed++
		}
	}
	for _, item := range items {
		if !seen[item] {
			return fmt.Errorf("missing Cross item %q", item)
		}
		if out.CrossItems[item] == "FAIL" && links[item] == "" {
			return fmt.Errorf("failed Cross item %q has no Cross item finding", item)
		}
		if out.CrossItems[item] == "PASS" && links[item] != "" {
			return fmt.Errorf("passing Cross item %q must not declare a Cross item finding", item)
		}
	}
	if len(items) == 0 {
		if summaryLines != 1 || crossSummaryRe.MatchString(report) {
			return fmt.Errorf("finding-only synthesis requires exactly one `Cross-check: PASS|FAIL — reason` summary without relationship counts")
		}
		return nil
	}
	summaries := crossSummaryRe.FindAllStringSubmatch(report, -1)
	if summaryLines != 1 || len(summaries) != 1 {
		return fmt.Errorf("%s cross report requires exactly one `Cross-check: N/%d PASS|FAIL — <reason>` summary", gate, len(items))
	}
	gotPassed, err := strconv.Atoi(summaries[0][1])
	if err != nil {
		return fmt.Errorf("invalid Cross-check passed count %q: %w", summaries[0][1], err)
	}
	gotTotal, err := strconv.Atoi(summaries[0][2])
	if err != nil {
		return fmt.Errorf("invalid Cross-check total count %q: %w", summaries[0][2], err)
	}
	if gotPassed != passed || gotTotal != len(items) {
		return fmt.Errorf("Cross-check count %d/%d contradicts Cross item results: expected %d/%d", gotPassed, gotTotal, passed, len(items))
	}
	out.CrossItemFindings = links
	return nil
}

func validateUnitAcceptanceBody(report string) error {
	for _, subcheck := range unitAcceptanceSubchecks {
		allowed := strings.Join(unitAcceptanceAllowed(subcheck), "|")
		re := regexp.MustCompile(`(?m)^[ \t]*` + subcheck + `\.[^\n:]*:\s*(` + allowed + `)\b[^\n]*$`)
		matches := re.FindAllStringSubmatch(report, -1)
		if len(matches) != 1 {
			return fmt.Errorf("unit validate Check 5 report must declare exactly one %s verdict line", subcheck)
		}
		if !hasReason(matches[0][0], matches[0][1]) {
			return fmt.Errorf("unit validate Check 5 sub-check %s carries no reason", subcheck)
		}
	}
	return nil
}

// itemContinuationBlock returns the verdict line at idx plus its contiguous
// indented continuation lines — the per-item block a verify session report
// must carry. The block ends at the first non-empty, unindented line (the next
// item's verdict).
func itemContinuationBlock(lines []string, idx int) []string {
	block := []string{lines[idx]}
	for i := idx + 1; i < len(lines); i++ {
		line := lines[i]
		if strings.TrimSpace(line) == "" {
			continue
		}
		if line[0] != ' ' && line[0] != '\t' {
			break
		}
		block = append(block, line)
	}
	return block
}

// validateVerifyItemBlock validates one acceptance item's field block: one
// non-empty evidence, deterministic, and Part A line. Test meaningfulness is
// owned by the quality lens (see framework/unit_verify_checklist.md Step 2).
func validateVerifyItemBlock(block []string) error {
	text := strings.Join(block, "\n")
	for _, field := range verifyItemFields {
		pat := `(?mi)^[ \t]*-?[ \t]*` + regexp.QuoteMeta(field) + `:[ \t]*(\S[^\n]*)$`
		if field == "deterministic" {
			pat = `(?mi)^[ \t]*-?[ \t]*deterministic:[ \t]*(true|false)[ \t]*$`
		}
		if field == "Part A" {
			pat = `(?mi)^[ \t]*` + regexp.QuoteMeta(field) + `:[ \t]*(\S[^\n]*)$`
		}
		if count := len(regexp.MustCompile(pat).FindAllStringSubmatch(text, -1)); count != 1 {
			return fmt.Errorf("verify item block must declare exactly one non-empty %s field", field)
		}
	}
	return nil
}

func validateQualityFileBody(report string) error {
	for _, field := range qualityDimensions {
		re := regexp.MustCompile(`(?mi)^[ \t]*` + regexp.QuoteMeta(field) + `:\s*(\S[^\n]*?)\s+[—-]\s+(\S[^\n]*)$`)
		if count := len(re.FindAllStringSubmatch(report, -1)); count != 1 {
			return fmt.Errorf("quality file report must declare exactly one %s assessment with a non-empty basis", field)
		}
	}
	required := []struct {
		name string
		pat  string
	}{
		{"gate_findings", `(?mi)^[ \t]*gate_findings:\s*(\S[^\n]*)$`},
		{"Suppressed by spec", `(?mi)^[ \t]*Suppressed by spec\s*\(\d+\):\s*$`},
	}
	for _, field := range required {
		if count := len(regexp.MustCompile(field.pat).FindAllStringSubmatch(report, -1)); count != 1 {
			return fmt.Errorf("quality file report must declare exactly one %s field", field.name)
		}
	}
	return nil
}

func stringInList(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

type extractedFinding struct {
	severity   string
	resolution string
	text       string
	detail     string
}

// findingStatement returns the finding's entry line without its trailing
// resolution label, so the same statement published as a public observation and
// repeated as a design finding compares equal: the label states how to resolve
// the finding, not which problem it is.
func findingStatement(text string) string {
	return strings.TrimSpace(resolutionLabelRe.ReplaceAllString(strings.TrimSpace(text), ""))
}

// findingResolution reads the mechanical resolution label from a finding entry
// line. An absent label is empty; the session parser rejects it for every new
// finding, including the final synthesis.
func findingResolution(text string) string {
	trimmed := strings.TrimSpace(text)
	switch {
	case strings.HasSuffix(trimmed, "(needs_decision)"):
		return "needs_decision"
	case strings.HasSuffix(trimmed, "(actionable)"):
		return "actionable"
	default:
		return ""
	}
}

// extractFindings captures the canonical finding line and its contiguous
// indented detail lines. Dependency declarations and later report sections
// are deliberately excluded, so the stored detail can be rendered on its own
// when a delta/repair run carries the finding forward. A finding entry at the
// same or shallower indentation than the current entry starts a new finding —
// an indented sibling entry must never be absorbed as detail. A deeper-indented
// `[Px]` line is a quoted detail line and stays part of the block.
func extractFindings(report string) []extractedFinding {
	lines := strings.Split(report, "\n")
	var out []extractedFinding
	for i := 0; i < len(lines); i++ {
		match := findingRe.FindStringSubmatch(lines[i])
		if match == nil {
			continue
		}
		entryIndent := indentWidth(lines[i])
		block := []string{strings.TrimSpace(lines[i])}
		for j := i + 1; j < len(lines); j++ {
			line := strings.TrimRight(lines[j], " \t")
			if strings.TrimSpace(line) == "" || (line[0] != ' ' && line[0] != '\t') {
				break
			}
			if findingRe.MatchString(line) && indentWidth(line) <= entryIndent {
				break
			}
			block = append(block, line)
			i = j
		}
		out = append(out, extractedFinding{
			severity:   match[1],
			resolution: findingResolution(match[2]),
			text:       strings.TrimSpace(match[2]),
			detail:     strings.Join(block, "\n"),
		})
	}
	return out
}

// indentWidth returns the number of leading space or tab characters on a
// line. It is the indentation scale compared when deciding whether an
// indented `[Px]` line opens a new finding entry or continues the current
// entry's detail.
func indentWidth(line string) int {
	return len(line) - len(strings.TrimLeft(line, " \t"))
}

// findingDetailFieldRe matches one indented `name: value` line of a finding's
// detail block. Evidence sub-lines start with `- ` and are continuations, not
// fields.
var findingDetailFieldRe = regexp.MustCompile(`(?i)^([a-z_]+):\s*(.*)$`)

// findingDetailFieldNames lists the fields that terminate one detail field and
// start another. An unknown field-looking line inside the block is treated as
// continuation text, not a new field, so a quoted `note: ...` line does not
// silently satisfy a required field.
var findingDetailFieldNames = map[string]bool{
	"problem":      true,
	"evidence":     true,
	"impact":       true,
	"fix":          true,
	"decision":     true,
	"options":      true,
	"fact_anchor":  true,
	"spec_context": true,
	"ref":          true,
	"root_cause":   true,
	"direction":    true,
	"confidence":   true,
	"ownership":    true,
}

// validateFindingDetail enforces the unified finding block for a finding
// authored by a validate or final-synthesis session. The report contract
// requires problem, evidence, impact, and exactly one of fix or decision;
// a decision additionally requires at least one options entry. The alignment
// lens has its own parser (parseItemMismatch) and is not checked here.
func validateFindingDetail(detail, resolution string) error {
	lines := strings.Split(detail, "\n")
	fields := map[string][]string{}
	current := ""
	for i, raw := range lines {
		if i == 0 {
			continue // the entry line
		}
		if strings.TrimSpace(raw) == "" {
			continue
		}
		if raw[0] != ' ' && raw[0] != '\t' {
			continue // only indented lines belong to the finding block
		}
		trimmed := strings.TrimSpace(raw)
		if match := findingDetailFieldRe.FindStringSubmatch(trimmed); match != nil {
			name := strings.ToLower(match[1])
			if findingDetailFieldNames[name] {
				current = name
				fields[name] = append(fields[name], strings.TrimSpace(match[2]))
				continue
			}
		}
		if current != "" {
			fields[current] = append(fields[current], trimmed)
		}
	}
	for _, field := range []string{"problem", "evidence", "impact"} {
		if !findingDetailFieldNonEmpty(fields[field]) {
			return fmt.Errorf("finding detail block is missing a non-empty %q line", field+":")
		}
	}
	fix := findingDetailFieldNonEmpty(fields["fix"])
	decision := findingDetailFieldNonEmpty(fields["decision"])
	if resolution == "needs_decision" {
		if decision == fix {
			return fmt.Errorf("needs_decision finding detail block must declare exactly one non-empty decision: line and no fix: line")
		}
		if !findingDetailFieldNonEmpty(fields["options"]) {
			return fmt.Errorf("needs_decision finding detail block must declare a non-empty options: entry")
		}
		return nil
	}
	if fix == decision {
		return fmt.Errorf("actionable finding detail block must declare exactly one non-empty fix: line and no decision: line")
	}
	return nil
}

func findingDetailFieldNonEmpty(lines []string) bool {
	for _, line := range lines {
		if strings.TrimSpace(line) != "" {
			return true
		}
	}
	return false
}

// parseVerifyItemReport parses a verify session report: one alignment verdict
// per assigned acceptance item, each with its evidence block, and — when the
// verdict is MISMATCH — the inline finding fields (problem, evidence, impact,
// root cause, suggested direction, severity, confidence). It returns the
// verdict line indexes so the generic scope parser skips them.
func parseVerifyItemReport(run *gaterun.Run, spec *gaterun.SessionSpec, report string, out *parsedReport) (map[int]bool, error) {
	verdictLines := map[int]bool{}
	lines := strings.Split(report, "\n")
	for _, item := range spec.CheckKeys {
		token, _, lineIdx, err := extractVerdict(run.TargetKind, spec, item, report)
		if err != nil {
			return nil, err
		}
		out.Verdicts[item] = token
		verdictLines[lineIdx] = true
		block := itemContinuationBlock(lines, lineIdx)
		if err := validateVerifyItemBlock(block); err != nil {
			return nil, fmt.Errorf("check %q: %w", item, err)
		}
		if matches := codeBasisLineRe.FindAllStringSubmatch(strings.Join(block, "\n"), -1); len(matches) > 0 {
			for _, m := range matches {
				// The documented value is one CSV record of path#symbol
				// anchors. A malformed entry falls back to the whole declared
				// surface, matching the checklist's absent/malformed rule.
				anchors, err := parseGateList(m[1])
				if err != nil || len(anchors) == 0 {
					continue
				}
				if out.CodeBasis == nil {
					out.CodeBasis = map[string][]string{}
				}
				out.CodeBasis[item] = append(out.CodeBasis[item], anchors...)
			}
		}
		if token == "MISMATCH" {
			if err := parseAlignmentFindings(run, spec, item, block, out); err != nil {
				return nil, err
			}
		}
	}
	return verdictLines, nil
}

// parseVerifyUnitReport parses the unit-level scan session: one alignment
// verdict over the whole unit, the fixed declaration-class lines that make a
// skipped class visible, and the inline finding fields of a MISMATCH.
func parseVerifyUnitReport(run *gaterun.Run, spec *gaterun.SessionSpec, report string, out *parsedReport) (map[int]bool, error) {
	if len(spec.CheckKeys) != 1 {
		return nil, fmt.Errorf("a unit-level scan session judges exactly one key, got %d", len(spec.CheckKeys))
	}
	key := spec.CheckKeys[0]
	verdictLines := map[int]bool{}
	scoped := spec.ScanRowScoped
	if !scoped {
		token, _, lineIdx, err := extractVerdict(run.TargetKind, spec, key, report)
		if err != nil {
			return nil, err
		}
		out.Verdicts[key] = token
		if err := validateUnitScanLines(report); err != nil {
			return nil, err
		}
		if token == "MISMATCH" {
			lines := strings.Split(report, "\n")
			block := itemContinuationBlock(lines, lineIdx)
			if err := parseAlignmentFindings(run, spec, key, block, out); err != nil {
				return nil, err
			}
		}
		verdictLines[lineIdx] = true
	} else if err := rejectUnitScanAggregateLines(spec, key, report); err != nil {
		return nil, err
	}
	// Row lines are mandatory in both modes: a full run reports the complete
	// catalog, a row-scoped delta reports exactly its assigned rows. The
	// assigned set is carried by the mission, so a missing or foreign row is
	// rejected here — before the run reaches a finalize that cannot replace an
	// accepted session.
	rows, rowLines, err := parseUnitScanRowLines(run, spec, report, out, scoped)
	if err != nil {
		return nil, err
	}
	out.Rows = rows
	for _, idx := range rowLines {
		verdictLines[idx] = true
	}
	// The recorded verdict is recomposed from the rows. A full report's
	// overall verdict must agree with its own row verdicts; a row-scoped
	// report carries no overall verdict line, so the recomposed value is the
	// session result's verdict — it feeds the gate outcome and the record's
	// effective status (framework/validation_cache.md §Unit-scan row
	// bookkeeping).
	aggregate := gaterun.AggregateUnitScanVerdict(rows)
	if !scoped && aggregate != out.Verdicts[key] {
		return nil, fmt.Errorf("unit-scan report verdict %q disagrees with its row verdicts (%q)", out.Verdicts[key], aggregate)
	}
	out.Verdicts[key] = aggregate
	// Each retained mismatch or surplus row is its own repairable finding: a
	// report that collapses several rows into fewer blocks drops the repair
	// detail of the missing rows (framework/unit_verify_checklist.md §Output
	// Format).
	requiredFindings := 0
	for _, row := range rows {
		if row.Verdict == gaterun.RowMismatch || row.Verdict == gaterun.RowSurplus {
			requiredFindings++
		}
	}
	if len(out.Findings) < requiredFindings {
		return nil, fmt.Errorf("unit-scan report retains %d mismatched or surplus row(s) but declares only %d finding block(s) — write one finding block per retained row", requiredFindings, len(out.Findings))
	}
	return verdictLines, nil
}

// scanRowLineRe parses one checklist row line of a unit-scan report:
// `row <row-id>: <verdict> — files: <comma-separated code files> — <detail>`.
// The row id may contain colons (decl:promise:<id>), so the id group is lazy
// up to the verdict token. Everything after the verdict is the row's
// remainder; a `files:` clause inside it cites the verified code files.
var scanRowLineRe = regexp.MustCompile(`(?mi)^[ \t]*-?[ \t]*row[ \t]+(.+?):[ \t]*(match|undetermined|mismatch|clean|surplus|ok|defect)\b(?:[ \t]*[—–-][ \t]*(.+))?$`)

// scanRowVerdicts lists the allowed verdict tokens per row kind.
var scanRowVerdicts = map[string][]string{
	gaterun.RowKindDeclaration: {gaterun.RowMatch, gaterun.RowUndetermined, gaterun.RowMismatch},
	gaterun.RowKindSurplus:     {gaterun.RowClean, gaterun.RowSurplus},
	gaterun.RowKindNonRunnable: {gaterun.RowOK, gaterun.RowDefect},
	gaterun.RowKindCoverage:    {gaterun.RowOK, gaterun.RowDefect},
}

func scanRowKind(id string) string {
	switch {
	case id == "decl:rules", strings.HasPrefix(id, "decl:promise:"), strings.HasPrefix(id, "decl:evidence:"):
		return gaterun.RowKindDeclaration
	case strings.HasPrefix(id, "surplus:"):
		return gaterun.RowKindSurplus
	case strings.HasPrefix(id, "non_runnable:"):
		return gaterun.RowKindNonRunnable
	case strings.HasPrefix(id, "coverage:"):
		return gaterun.RowKindCoverage
	}
	return ""
}

// parseUnitScanRowLines parses every `row` line of a unit-scan report. In
// scoped mode the reported row set must equal the assigned rows exactly; in
// full mode the row set is validated against the mechanical catalog by the
// record builder. A mismatched or surplus row must carry its finding block.
func parseUnitScanRowLines(run *gaterun.Run, spec *gaterun.SessionSpec, report string, out *parsedReport, scoped bool) ([]gaterun.ScanRowResult, []int, error) {
	if len(spec.CheckKeys) != 1 {
		return nil, nil, fmt.Errorf("a unit-level scan session judges exactly one key, got %d", len(spec.CheckKeys))
	}
	key := spec.CheckKeys[0]
	if len(spec.ScanRows) == 0 {
		return nil, nil, fmt.Errorf("the unit-scan session carries no assigned row catalog — plan a new run with the current tooling")
	}
	assigned := map[string]bool{}
	for _, id := range spec.ScanRows {
		assigned[id] = true
	}
	lines := strings.Split(report, "\n")
	var rows []gaterun.ScanRowResult
	var rowLines []int
	seen := map[string]bool{}
	for i, line := range lines {
		match := scanRowLineRe.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		id := strings.TrimSpace(match[1])
		verdict := match[2]
		remainder := strings.TrimSpace(match[3])
		var files []string
		if remainder != "" {
			if rest, ok := strings.CutPrefix(remainder, "files:"); ok {
				var err error
				files, err = parseGateList(rest)
				if err != nil {
					return nil, nil, fmt.Errorf("unit-scan row %q files: %w", id, err)
				}
			}
		}
		kind := scanRowKind(id)
		if kind == "" {
			return nil, nil, fmt.Errorf("unit-scan row %q has an unknown row id prefix", id)
		}
		allowed := scanRowVerdicts[kind]
		if !stringInList(allowed, verdict) {
			return nil, nil, fmt.Errorf("unit-scan row %q verdict %q is not one of %s", id, verdict, strings.Join(allowed, "|"))
		}
		if !assigned[id] {
			return nil, nil, fmt.Errorf("unit-scan report judges row %q, which this run did not assign", id)
		}
		if seen[id] {
			return nil, nil, fmt.Errorf("unit-scan report declares row %q more than once", id)
		}
		seen[id] = true
		row := gaterun.ScanRowResult{ID: id, Verdict: verdict, Files: files}
		if kind == gaterun.RowKindDeclaration && verdict == gaterun.RowMatch && len(row.Files) == 0 {
			return nil, nil, fmt.Errorf("unit-scan row %q declares match but cites no code files — cite the files the declarations were verified in", id)
		}
		// In a row-scoped report there is no aggregate verdict line, so each
		// mismatched or surplus row carries its own finding block; in a full
		// report the findings sit under the aggregate verdict line instead.
		if scoped && (verdict == gaterun.RowMismatch || verdict == gaterun.RowSurplus) {
			block := itemContinuationBlock(lines, i)
			if err := parseAlignmentFindings(run, spec, key, block, out); err != nil {
				return nil, nil, fmt.Errorf("unit-scan row %q: %w", id, err)
			}
		}
		rows = append(rows, row)
		rowLines = append(rowLines, i)
	}
	for id := range assigned {
		if !seen[id] {
			return nil, nil, fmt.Errorf("unit-scan report does not judge assigned row %q", id)
		}
	}
	return rows, rowLines, nil
}

// rejectUnitScanAggregateLines rejects a row-scoped report that carries the
// full report's aggregate machinery. The overall verdict line and the three
// summary-line families belong to a full report: the row-scoped verdict is
// recomposed from the rows, and findings written under a stray verdict or
// summary line would sit outside every parsed row block and be silently
// dropped instead of rejected.
func rejectUnitScanAggregateLines(spec *gaterun.SessionSpec, key, report string) error {
	allowed := strings.Join(verdictContractFor(gaterun.TargetKindUnit, spec.Kind, key).Allowed, "|")
	verdictRe := regexp.MustCompile(`(?m)^[ \t]*-?[ \t]*` + regexp.QuoteMeta(key) + `:\s*(` + allowed + `)\b`)
	if verdictRe.MatchString(report) {
		return fmt.Errorf("a row-scoped unit-scan report must not carry an overall verdict line for %s — report only the assigned `row` lines; the aggregate verdict is recomposed from the rows", key)
	}
	for _, class := range unitScanClasses {
		re := regexp.MustCompile(`(?mi)^[ \t]*-?[ \t]*declarations\.` + regexp.QuoteMeta(class) + `:[ \t]*checked=`)
		if re.MatchString(report) {
			return fmt.Errorf("a row-scoped unit-scan report must not carry `declarations.%s:` summary lines — report only the assigned `row` lines", class)
		}
	}
	if regexp.MustCompile(`(?mi)^[ \t]*-?[ \t]*surplus:[ \t]*found=`).MatchString(report) {
		return fmt.Errorf("a row-scoped unit-scan report must not carry a `surplus:` summary line — report only the assigned `row` lines")
	}
	if regexp.MustCompile(`(?mi)^[ \t]*-?[ \t]*non_runnable:[ \t]*count=`).MatchString(report) {
		return fmt.Errorf("a row-scoped unit-scan report must not carry a `non_runnable:` summary line — report only the assigned `row` lines")
	}
	return nil
}

// validateUnitScanLines enforces the unit-level scan's anti-skip contract: one
// `declarations.<class>: checked=<n> — <result>` line for every declaration
// class Step 1 compares, plus one `surplus: found=<n> — <result>` line for
// Step 5 Part A and one `non_runnable: count=<n> — <result>` line for Step 5
// Part 2. A class the reviewer never examined has no line and is rejected,
// instead of disappearing silently now that one session replaces the unit-wide
// work every item session used to repeat; Step 5 Part 2 is a whole-step output
// too, so its result is a mandatory line rather than silent prose.
func validateUnitScanLines(report string) error {
	for _, class := range unitScanClasses {
		re := regexp.MustCompile(`(?mi)^[ \t]*-?[ \t]*declarations\.` + regexp.QuoteMeta(class) + `:[ \t]*checked=[ \t]*\d+[ \t]*[—–-][ \t]*(\S[^\n]*)$`)
		if n := len(re.FindAllStringSubmatch(report, -1)); n != 1 {
			return fmt.Errorf("the unit-level scan report must declare exactly one `declarations.%s: checked=<n> — <result>` line", class)
		}
	}
	re := regexp.MustCompile(`(?mi)^[ \t]*-?[ \t]*surplus:[ \t]*found=[ \t]*\d+[ \t]*[—–-][ \t]*(\S[^\n]*)$`)
	if n := len(re.FindAllStringSubmatch(report, -1)); n != 1 {
		return fmt.Errorf("the unit-level scan report must declare exactly one `surplus: found=<n> — <result>` line")
	}
	re = regexp.MustCompile(`(?mi)^[ \t]*-?[ \t]*non_runnable:[ \t]*count=[ \t]*\d+[ \t]*[—–-][ \t]*(\S[^\n]*)$`)
	if n := len(re.FindAllStringSubmatch(report, -1)); n != 1 {
		return fmt.Errorf("the unit-level scan report must declare exactly one `non_runnable: count=<n> — <result>` line")
	}
	return nil
}

// mismatchFindingBlocks splits an alignment verdict's continuation block into
// its finding blocks. Each retained mismatch is one finding block introduced by
// a `Problem:` line, so a single MISMATCH verdict carries one block per retained
// mismatch instead of being limited to one. The lines before the first
// `Problem:` (an item session's evidence/deterministic/Part A verdict fields)
// belong to no finding.
func mismatchFindingBlocks(block []string) [][]string {
	openRe := regexp.MustCompile(`(?mi)^[ \t]*Problem:`)
	var out [][]string
	var current []string
	for _, line := range block {
		if openRe.MatchString(line) {
			if len(current) > 0 {
				out = append(out, current)
			}
			current = []string{line}
			continue
		}
		if len(current) > 0 {
			current = append(current, line)
		}
	}
	if len(current) > 0 {
		out = append(out, current)
	}
	return out
}

// parseAlignmentFindings parses every finding block of one alignment verdict.
// A MISMATCH declares one block per retained mismatch (Step 1 declaration
// classes and Step 5 surplus constructs can each yield several independent
// mismatches), each introduced by a `Problem:` line; findings are numbered by
// the run-scoped report order {run}/{session}/F{n}.
func parseAlignmentFindings(run *gaterun.Run, spec *gaterun.SessionSpec, key string, block []string, out *parsedReport) error {
	blocks := mismatchFindingBlocks(block)
	if len(blocks) == 0 {
		return fmt.Errorf("check %q MISMATCH must declare at least one finding block introduced by a `Problem:` line", key)
	}
	for _, findingBlock := range blocks {
		finding, err := parseItemMismatch(run, spec, key, findingBlock, len(out.Findings)+1)
		if err != nil {
			return err
		}
		out.Findings = append(out.Findings, *finding)
	}
	return nil
}

// parseItemMismatch parses and validates the inline finding fields of one
// MISMATCH item block and composes the finding.
func parseItemMismatch(run *gaterun.Run, spec *gaterun.SessionSpec, item string, block []string, index int) (*gaterun.Finding, error) {
	text := strings.Join(block, "\n")
	analysis := map[string]string{}
	for _, field := range analysisFields {
		re := regexp.MustCompile(`(?mi)^[ \t]*` + regexp.QuoteMeta(field) + `:\s*([^\n]+)$`)
		matches := re.FindAllStringSubmatch(text, -1)
		if len(matches) != 1 || strings.TrimSpace(matches[0][1]) == "" {
			return nil, fmt.Errorf("check %q MISMATCH must declare exactly one non-empty %s field", item, field)
		}
		analysis[field] = strings.TrimSpace(matches[0][1])
	}
	evidence, err := analysisEvidenceBlock(text)
	if err != nil {
		return nil, fmt.Errorf("check %q: %w", item, err)
	}
	severity := strings.ToUpper(analysis["Severity"])
	if !oneOf(severity, analysisAllowed("Severity")...) {
		return nil, fmt.Errorf("check %q has invalid Severity %q", item, analysis["Severity"])
	}
	if !oneOf(analysis["Root cause"], analysisAllowed("Root cause")...) {
		return nil, fmt.Errorf("check %q has invalid Root cause %q", item, analysis["Root cause"])
	}
	direction := analysis["Suggested direction"]
	if !oneOf(direction, analysisAllowed("Suggested direction")...) {
		return nil, fmt.Errorf("check %q has invalid Suggested direction %q", item, direction)
	}
	if !oneOf(strings.ToLower(analysis["Confidence"]), analysisAllowed("Confidence")...) {
		return nil, fmt.Errorf("check %q has invalid Confidence %q", item, analysis["Confidence"])
	}
	resolution := "actionable"
	if direction == "needs_design" || direction == "blocked" {
		resolution = "needs_decision"
	}
	fixBlock, err := analysisFixBlock(text, resolution)
	if err != nil {
		return nil, fmt.Errorf("check %q: %w", item, err)
	}
	var evidenceRendered strings.Builder
	for _, line := range evidence {
		evidenceRendered.WriteString("\n    " + line)
	}
	detail := fmt.Sprintf("[%s] %s — verify mismatch analysis (%s)\n  problem: %s\n  evidence:%s\n  impact: %s\n%s\n  root_cause: %s\n  direction: %s (confidence: %s)",
		severity, item, resolution, analysis["Problem"], evidenceRendered.String(), analysis["Impact"], fixBlock, analysis["Root cause"], direction, strings.ToLower(analysis["Confidence"]))
	return &gaterun.Finding{
		ID:         fmt.Sprintf("%s/%s/F%d", run.RunID, spec.SessionID, index),
		Severity:   severity,
		Resolution: resolution,
		Text:       "verify mismatch analysis for " + item,
		Detail:     detail,
		SourceKey:  item,
	}, nil
}

// analysisBlockLines returns the contiguous indented sub-lines that follow the
// `{name}:` header line of an analysis report. The block ends at the first
// blank line or line that is not indented; a missing header yields no lines.
func analysisBlockLines(report, name string) []string {
	headerRe := regexp.MustCompile(`(?mi)^[ \t]*` + regexp.QuoteMeta(name) + `:\s*$`)
	loc := headerRe.FindStringIndex(report)
	if loc == nil {
		return nil
	}
	lines := strings.Split(report[loc[1]:], "\n")
	// A finding block indents every analysis field by two spaces, so the
	// Evidence block must stop at the next known field header instead of
	// swallowing Impact/Fix/Root cause/... as evidence sub-lines.
	fieldHeaders := map[string]bool{
		"Problem": true, "Evidence": true, "Impact": true, "Fix": true,
		"Decision": true, "Options": true, "Root cause": true,
		"Suggested direction": true, "Severity": true, "Confidence": true,
	}
	var out []string
	for _, raw := range lines[1:] {
		if strings.TrimSpace(raw) == "" || (raw[0] != ' ' && raw[0] != '\t') {
			break
		}
		trimmed := strings.TrimSpace(raw)
		if key, _, ok := strings.Cut(trimmed, ":"); ok && fieldHeaders[strings.TrimSpace(key)] {
			break
		}
		out = append(out, trimmed)
	}
	return out
}

// analysisEvidenceBlock requires the finding block's Evidence section: at least
// one spec-side and one code-side sub-line (see
// framework/verification_scope.md §Coverage Model → Session report contract).
func analysisEvidenceBlock(report string) ([]string, error) {
	lines := analysisBlockLines(report, "Evidence")
	hasSpec, hasCode := false, false
	for _, line := range lines {
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "- spec:") {
			hasSpec = true
		}
		if strings.HasPrefix(lower, "- code:") {
			hasCode = true
		}
	}
	if !hasSpec || !hasCode {
		return nil, fmt.Errorf("Evidence must carry at least one `- spec:` and one `- code:` sub-line")
	}
	return lines, nil
}

// analysisFixBlock requires exactly one of Fix (actionable) or Decision with at
// least one Options entry (needs_decision), matching the suggested direction.
func analysisFixBlock(report, resolution string) (string, error) {
	fixRe := regexp.MustCompile(`(?mi)^[ \t]*Fix:\s*([^\n]+)$`)
	decisionRe := regexp.MustCompile(`(?mi)^[ \t]*Decision:\s*([^\n]+)$`)
	fixes := fixRe.FindAllStringSubmatch(report, -1)
	decisions := decisionRe.FindAllStringSubmatch(report, -1)
	if resolution == "actionable" {
		if len(fixes) != 1 || strings.TrimSpace(fixes[0][1]) == "" {
			return "", fmt.Errorf("actionable analysis must declare exactly one non-empty Fix field")
		}
		if len(decisions) != 0 {
			return "", fmt.Errorf("actionable analysis must not declare a Decision field")
		}
		return "  fix: " + strings.TrimSpace(fixes[0][1]), nil
	}
	if len(decisions) != 1 || strings.TrimSpace(decisions[0][1]) == "" {
		return "", fmt.Errorf("needs_decision analysis must declare exactly one non-empty Decision field")
	}
	if len(fixes) != 0 {
		return "", fmt.Errorf("needs_decision analysis must not declare a Fix field")
	}
	options := analysisBlockLines(report, "Options")
	if len(options) == 0 {
		return "", fmt.Errorf("needs_decision analysis must declare at least one Options entry")
	}
	block := "  decision: " + strings.TrimSpace(decisions[0][1]) + "\n  options:"
	for _, option := range options {
		block += "\n    " + option
	}
	return block, nil
}

func oneOf(value string, allowed ...string) bool {
	value = strings.TrimSpace(value)
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}

func parseCrossSynthesis(report string, out *parsedReport) error {
	out.QualityConclusions = map[string]string{}
	for _, line := range strings.Split(report, "\n") {
		rest, declared := strings.CutPrefix(strings.TrimSpace(line), "Quality conclusion:")
		if !declared {
			continue
		}
		key, value, ok := strings.Cut(rest, "=")
		key = strings.TrimSpace(key)
		verdict, reason, hasReason := strings.Cut(value, "—")
		verdict = strings.TrimSpace(verdict)
		if !ok || key == "" || !oneOf(verdict, "acceptable", "needs_attention", "unacceptable") || !hasReason || strings.TrimSpace(reason) == "" {
			return fmt.Errorf("invalid Quality conclusion: expected <key> = <acceptable|needs_attention|unacceptable> — <reason>")
		}
		if _, exists := out.QualityConclusions[key]; exists {
			return fmt.Errorf("cross report declares Quality conclusion for %q more than once", key)
		}
		out.QualityConclusions[key] = verdict
	}
	seen := map[string]bool{}
	for _, m := range dispositionRe.FindAllStringSubmatch(report, -1) {
		id, action := m[1], m[2]
		if seen[id] {
			return fmt.Errorf("cross report disposes finding %q more than once", id)
		}
		seen[id] = true
		d := gaterun.FindingDisposition{FindingID: id, Action: action, TargetID: strings.TrimSpace(m[3]), Reason: strings.TrimSpace(m[4])}
		if (action == "suppressed" || action == "merged" || action == "regraded") && d.Reason == "" {
			return fmt.Errorf("finding disposition %q (%s) requires a reason", id, action)
		}
		if action == "merged" && d.TargetID == "" {
			return fmt.Errorf("finding disposition %q (merged) requires a target id", id)
		}
		if action == "regraded" {
			if _, ok := severityRank(d.TargetID); !ok {
				return fmt.Errorf("finding disposition %q (regraded) requires a target grade: `= regraded -> {P1|P2|P3} — {evidence-backed reason}`", id)
			}
		}
		out.Dispositions = append(out.Dispositions, d)
	}
	if err := parseFindingAffects(report, out); err != nil {
		return err
	}
	ownershipMatches := ownershipRe.FindAllStringSubmatch(report, -1)
	if len(ownershipMatches) != len(ownershipLineRe.FindAllString(report, -1)) {
		return fmt.Errorf("cross report carries a malformed Finding ownership line — expected `Finding ownership: {finding_id} = owned_by {unit} — evidence: {read_ref}; reason: {one line}`")
	}
	ownershipSeen := map[string]bool{}
	for _, m := range ownershipMatches {
		id := strings.TrimSpace(m[1])
		if ownershipSeen[id] {
			return fmt.Errorf("cross report declares ownership for finding %q more than once", id)
		}
		ownershipSeen[id] = true
		out.Ownerships = append(out.Ownerships, gaterun.FindingOwnership{
			FindingID:    id,
			OwnerUnit:    strings.TrimSpace(m[2]),
			EvidencePath: strings.TrimSpace(m[3]),
			Reason:       strings.TrimSpace(m[4]),
		})
	}
	return nil
}

func parseFindingAffects(report string, out *parsedReport) error {
	findingByID := map[string]*gaterun.Finding{}
	for i := range out.Findings {
		findingByID[out.Findings[i].ID] = &out.Findings[i]
	}
	affectedSeen := map[string]bool{}
	for _, m := range findingAffectsRe.FindAllStringSubmatch(report, -1) {
		id := strings.TrimSpace(m[1])
		finding := findingByID[id]
		if finding == nil {
			return fmt.Errorf("report declares affected keys for unknown new finding %q", id)
		}
		if affectedSeen[id] {
			return fmt.Errorf("report declares affected keys for finding %q more than once", id)
		}
		affectedSeen[id] = true
		seenKeys := map[string]bool{}
		keys, err := parseGateList(m[2])
		if err != nil {
			return fmt.Errorf("finding %q affected keys: %w", id, err)
		}
		if len(keys) == 0 {
			return fmt.Errorf("finding %q carries no affected keys", id)
		}
		for _, key := range keys {
			if !seenKeys[key] {
				seenKeys[key] = true
				finding.AffectedKeys = append(finding.AffectedKeys, key)
			}
		}
	}
	return nil
}

// parseFindingObjects attaches optional per-finding validate object ids. A
// validate check can fail because of one local object; naming that object lets
// the failure record and a later repair re-run only the affected object
// instead of every object of the check. The ids are validated against the
// session's assigned ValidateObjects and must belong to a check the finding
// already affects.
func parseFindingObjects(report string, out *parsedReport, spec *gaterun.SessionSpec) error {
	byID := map[string]*gaterun.Finding{}
	for i := range out.Findings {
		byID[out.Findings[i].ID] = &out.Findings[i]
	}
	objectCheck := map[string]string{}
	for _, object := range spec.ValidateObjects {
		objectCheck[object.ID] = object.Check
	}
	seen := map[string]bool{}
	for _, m := range findingObjectsRe.FindAllStringSubmatch(report, -1) {
		id := strings.TrimSpace(m[1])
		finding := byID[id]
		if finding == nil {
			return fmt.Errorf("report declares affected objects for unknown new finding %q", id)
		}
		if seen[id] {
			return fmt.Errorf("report declares affected objects for finding %q more than once", id)
		}
		seen[id] = true
		objects, err := parseGateList(m[2])
		if err != nil {
			return fmt.Errorf("finding %q affected objects: %w", id, err)
		}
		if len(objects) == 0 {
			return fmt.Errorf("finding %q carries no affected objects", id)
		}
		affectedKeys := map[string]bool{}
		for _, key := range gaterun.BaselineFindingKeys(*finding) {
			affectedKeys[key] = true
		}
		for _, objectID := range objects {
			check, ok := objectCheck[objectID]
			if !ok {
				return fmt.Errorf("finding %q names object %q that is not assigned to this session (assigned objects: %s)", id, objectID, strings.Join(assignedObjectIDs(spec), ", "))
			}
			if !affectedKeys[check] {
				return fmt.Errorf("finding %q names object %q of check %q, which the finding does not affect", id, objectID, check)
			}
			finding.AffectedObjects = append(finding.AffectedObjects, objectID)
		}
	}
	return nil
}

func assignedObjectIDs(spec *gaterun.SessionSpec) []string {
	out := make([]string, 0, len(spec.ValidateObjects))
	for _, object := range spec.ValidateObjects {
		out = append(out, object.ID)
	}
	return out
}

// extractGateFindings parses the quality file session's `gate_findings:` line.
// The documented forms are `none` or one or more `[P0|P1] {finding}` entries;
// any other content is rejected so the conclusion mapping can be checked
// mechanically (see framework/unit_verify_checklist.md §Output Format).
func extractGateFindings(report string) (string, error) {
	matches := gateFindingsRe.FindAllStringSubmatch(report, -1)
	if len(matches) != 1 {
		return "", fmt.Errorf("quality file report must declare exactly one gate_findings field")
	}
	content, _, err := parseGateFindings(matches[0][1])
	return content, err
}

// parseGateFindings validates the complete `gate_findings` grammar — `none` or
// one or more `[P0|P1] {finding}` entries separated by `;` — and reports
// whether at least one P0/P1 gate finding is declared. Whole-line validation
// (not a substring probe) keeps a line such as `none [P1] x` or
// `[P1] x; [P3] y` from satisfying the conclusion mapping.
func parseGateFindings(content string) (string, bool, error) {
	content = strings.TrimSpace(content)
	if strings.EqualFold(content, "none") {
		return "none", false, nil
	}
	for _, segment := range strings.Split(content, ";") {
		segment = strings.TrimSpace(segment)
		if segment == "" || !gateFindingsEntryRe.MatchString(segment) {
			return "", false, fmt.Errorf(
				"gate_findings must be `none` or one or more `[P0|P1] {finding}` entries separated by `;`, got %q",
				content)
		}
	}
	return content, true, nil
}

// gateFindingsDeclareBlocking reports whether the gate_findings content names
// at least one P0/P1 gate finding.
func gateFindingsDeclareBlocking(content string) bool {
	_, blocking, err := parseGateFindings(content)
	return err == nil && blocking
}

// extractVerdict finds the single verdict line of one check key and returns
// the token, the line text, and its index.
func extractVerdict(targetKind string, spec *gaterun.SessionSpec, key, report string) (string, string, int, error) {
	var pat string
	contract := verdictContractFor(targetKind, spec.Kind, key)
	allowed := strings.Join(contract.Allowed, "|")
	switch spec.Kind {
	case gaterun.SessionKindChecks:
		pat = `(?m)^[ \t]*-?[ \t]*` + regexp.QuoteMeta(key) + `\.[^\n]*?:[ \t]*(` + allowed + `)\b`
	case gaterun.SessionKindItem, gaterun.SessionKindUnit:
		pat = `(?m)^[ \t]*-?[ \t]*` + regexp.QuoteMeta(key) + `:\s*(` + allowed + `)\b(?:\s*\(([^)\n]*)\))?`
	case gaterun.SessionKindDesign, gaterun.SessionKindCode, gaterun.SessionKindArchitecture:
		pat = `(?m)^[ \t]*-?[ \t]*conclusion:\s*((?i:` + allowed + `))\b`
	case gaterun.SessionKindCross:
		pat = `(?m)^[ \t]*-?[ \t]*Cross-check:\s*(?:\d+\s*/\s*\d+\s+)?(` + allowed + `)\b`
	default:
		return "", "", 0, fmt.Errorf("unknown session kind %q", spec.Kind)
	}
	re, err := regexp.Compile(pat)
	if err != nil {
		return "", "", 0, err
	}
	locs := re.FindAllStringSubmatchIndex(report, -1)
	if len(locs) == 0 {
		if spec.Kind == gaterun.SessionKindChecks {
			if token, ok := invalidCheckVerdictToken(report, key); ok && !stringInList(contract.Allowed, token) {
				return "", "", 0, fmt.Errorf("check %q verdict %q must be one of %s", key, token, allowed)
			}
		}
		return "", "", 0, fmt.Errorf("check %q has no verdict line", key)
	}
	if len(locs) > 1 {
		return "", "", 0, fmt.Errorf("check %q has %d verdict lines — exactly one is required", key, len(locs))
	}
	match := re.FindStringSubmatch(report[locs[0][0]:locs[0][1]])
	token := match[1]
	if gaterun.IsItemKind(spec.Kind) && token == "MISMATCH" {
		// The detection verdict is `MISMATCH (type)` with a fixed type
		// vocabulary; a missing or unknown type is rejected so the analysis
		// session always receives a classified mismatch.
		verdictType := ""
		if len(match) > 2 {
			verdictType = strings.TrimSpace(match[2])
		}
		if !itemMismatchTypeSet[verdictType] {
			return "", "", 0, fmt.Errorf("check %q MISMATCH verdict requires a type suffix from `structural | acceptance | scope | stub`, got %q", key, verdictType)
		}
	}
	if spec.Kind == gaterun.SessionKindUnit && token == "MISMATCH" {
		// The unit-level scan's MISMATCH types are structural (Step 1) and
		// surplus (Step 5 Part A): scope, acceptance and stub judgments belong
		// to the item sessions.
		verdictType := ""
		if len(match) > 2 {
			verdictType = strings.TrimSpace(match[2])
		}
		if !stringInList(unitMismatchTypes, verdictType) {
			return "", "", 0, fmt.Errorf("unit-level scan %q MISMATCH verdict requires a type suffix from `structural | surplus`, got %q", key, verdictType)
		}
	}
	if gaterun.IsQualityKind(spec.Kind) {
		token = strings.ToLower(token)
	}
	lineIdx := strings.Count(report[:locs[0][0]], "\n")
	line := report[lineStart(report, locs[0][0]):lineEnd(report, locs[0][0])]
	if stringInList(contract.ReasonRequiredFor, token) && !hasReason(line, token) {
		return "", "", 0, fmt.Errorf("check %q verdict %s carries no reason", key, token)
	}
	return token, line, lineIdx, nil
}

// invalidCheckVerdictToken extracts the token a check line presents in the
// verdict position when it is not an allowed verdict, so the rejection names
// the actual token. The check name may contain colons; the delimiter is the
// colon whose following word is followed by a reason separator or end of line.
func invalidCheckVerdictToken(report, key string) (string, bool) {
	lineRe := regexp.MustCompile(`(?m)^[ \t]*-?[ \t]*` + regexp.QuoteMeta(key) + `\.([^\n]*)$`)
	tokenRe := regexp.MustCompile(`:[ \t]*([A-Za-z0-9_]+)\b[ \t]*(?:[—–-]|$)`)
	for _, line := range lineRe.FindAllStringSubmatch(report, -1) {
		if match := tokenRe.FindStringSubmatch(line[1]); len(match) > 1 {
			return match[1], true
		}
	}
	return "", false
}

func lineStart(s string, pos int) int {
	if i := strings.LastIndexByte(s[:pos], '\n'); i >= 0 {
		return i + 1
	}
	return 0
}

func lineEnd(s string, pos int) int {
	if i := strings.IndexByte(s[pos:], '\n'); i >= 0 {
		return pos + i
	}
	return len(s)
}

// hasReason reports whether text follows a verdict token: at least one
// Unicode letter or digit beyond a parenthesized type suffix and punctuation.
func hasReason(line, token string) bool {
	idx := strings.Index(line, token)
	if idx < 0 {
		return false
	}
	rest := strings.TrimSpace(line[idx+len(token):])
	if strings.HasPrefix(rest, "(") {
		if end := strings.Index(rest, ")"); end >= 0 {
			rest = strings.TrimSpace(rest[end+1:])
		}
	}
	rest = strings.Trim(rest, " \t—–-:()[]`,;")
	return reasonCharRe.MatchString(rest)
}
