package main

import (
	"fmt"
	"strings"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/gaterun"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validatekeys"
)

// These declarations drive both session instructions and fixed-field report
// validation. Dynamic synthesis checks remain in gate-submit.
var unitAcceptanceSubchecks = []string{"5a", "5b", "5e", "5h"}
var verifyItemFields = []string{"evidence", "deterministic", "Part A"}
var qualityDimensions = []string{"module_boundaries", "responsibility_organization", "dependency_clarity", "abstraction_level", "extension_landing_points", "engineering_patterns"}
var analysisFields = []string{"Problem", "Impact", "Root cause", "Suggested direction", "Severity", "Confidence"}

// itemMismatchTypes is the MISMATCH vocabulary of the item sessions: Step 2
// acceptance alignment, Step 3 scope accuracy, Step 4 retirement verification
// (a structural residue) and Step 6 stub adjudication. Surplus detection is
// Step 5, owned by the unit-level scan (unitMismatchTypes), so `surplus` is
// not an item type.
var itemMismatchTypes = []string{"structural", "acceptance", "scope", "stub"}

// unitScanClasses are the structural-declaration classes Step 1 compares against
// the implementation. The unit-level session reports one line per class so a
// class that was never examined is visible as a missing line instead of
// disappearing into prose.
var unitScanClasses = []string{"api_endpoints", "function_signatures", "data_structures", "enums_constants", "error_types", "error_messages", "state_machines", "configuration_keys"}

// unitMismatchTypes is the MISMATCH vocabulary of the unit-level scan: Step 1
// structures and Step 5 Part A surplus. Scope accuracy stays with the item
// sessions (Step 3), so an acceptance/scope/stub mismatch is rejected here.
var unitMismatchTypes = []string{"structural", "surplus"}
var analysisRootCauses = []string{"incomplete", "stale", "shadow_spec", "divergence", "accident", "blocked"}
var analysisDirections = []string{"spec_gap", "code_gap", "needs_design", "blocked"}
var analysisConfidences = []string{"high", "medium", "low"}
var severityLevels = []string{"P0", "P1", "P2", "P3"}
var crossDispositions = []string{"retained", "suppressed", "merged", "regraded"}
var verifyCrossItems = gaterun.RelationshipNames(gaterun.GateVerify)
var validateCrossItems = gaterun.RelationshipNames(gaterun.GateValidate)

func crossItemsFor(run *gaterun.Run) []string {
	return run.Relationships
}

func unitAcceptanceAllowed(subcheck string) []string {
	return []string{"PASS", "FAIL"}
}

// isUnitValidateCheck5 reports whether the session judges the unit validate
// Check 5 batch (acceptance coverage & correctness), whose report carries the
// fixed 5a/5b/5e/5h sub-check lines in addition to the check verdict.
func isUnitValidateCheck5(run *gaterun.Run, spec *gaterun.SessionSpec) bool {
	return run.Gate == gaterun.GateValidate && run.TargetKind == gaterun.TargetKindUnit &&
		spec.Kind == gaterun.SessionKindChecks && stringInList(spec.CheckKeys, "5")
}

type reportVerdict struct {
	Key               string   `json:"key"`
	Line              string   `json:"line"`
	Allowed           []string `json:"allowed"`
	ReasonRequiredFor []string `json:"reason_required_for"`
}

func verdictContractFor(targetKind, kind, key string) reportVerdict {
	v := reportVerdict{Key: key, Line: key, Allowed: []string{}, ReasonRequiredFor: []string{}}
	switch kind {
	case gaterun.SessionKindChecks:
		v.Line = key + ". <check name>"
		v.Allowed = validateCheckVerdicts(targetKind, key)
		v.ReasonRequiredFor = append([]string{}, v.Allowed...)
	case gaterun.SessionKindItem, gaterun.SessionKindUnit:
		v.Allowed = []string{"ALIGNED", "MISMATCH", "CANNOT_DETERMINE"}
		v.ReasonRequiredFor = append([]string{}, v.Allowed...)
	case gaterun.SessionKindDesign, gaterun.SessionKindArchitecture:
		v.Line = "conclusion"
		v.Allowed = []string{"acceptable", "needs_attention", "unacceptable"}
		v.ReasonRequiredFor = []string{"unacceptable"}
	case gaterun.SessionKindCode:
		v.Line = "conclusion"
		v.Allowed = []string{"FACTS"}
	case gaterun.SessionKindCross:
		v.Line = "Cross-check"
		v.Allowed = []string{"PASS", "FAIL"}
		v.ReasonRequiredFor = append([]string{}, v.Allowed...)
	}
	return v
}

// validateCheckVerdicts resolves the allowed verdict tokens from the single
// machine contract that owns each target's checks: the embedded unit contract
// YAML for unit validate and the rule validate check declaration for rule
// validate. An unknown target layer falls back to the unit contract, matching
// the historical unit default.
func validateCheckVerdicts(targetKind, key string) []string {
	if targetKind == gaterun.TargetKindRule {
		return gaterun.RuleValidateCheckVerdicts(key)
	}
	contract, err := validatekeys.DefaultContract()
	if err != nil {
		return nil
	}
	return contract.CheckVerdicts(key)
}

type reportRequirement struct {
	ID          string   `json:"id"`
	Description string   `json:"description"`
	When        string   `json:"when"`
	MinCount    int      `json:"min_count"`
	MaxCount    int      `json:"max_count"`
	CountBasis  string   `json:"count_basis,omitempty"`
	Allowed     []string `json:"allowed,omitempty"`
}

type gateReportContract struct {
	Format       string              `json:"format"`
	Verdicts     []reportVerdict     `json:"verdicts"`
	Requirements []reportRequirement `json:"requirements"`
	Template     string              `json:"template"`
}

func reportContractFor(run *gaterun.Run, session *gaterun.SessionSpec) gateReportContract {
	c := gateReportContract{Format: "text", Verdicts: []reportVerdict{}, Requirements: []reportRequirement{}}
	var lines []string
	codeKeys := map[string]bool{}
	for _, key := range session.CheckKeys {
		if ck := run.CoverageByKey(key); ck != nil && ck.Kind == gaterun.SessionKindCode {
			codeKeys[key] = true
		}
	}
	for _, key := range session.CheckKeys {
		// A co-batched code+design session carries both kinds: each block
		// follows its own coverage kind's report contract.
		kind := session.Kind
		if ck := run.CoverageByKey(key); ck != nil {
			kind = ck.Kind
		}
		v := verdictContractFor(run.TargetKind, kind, key)
		switch kind {
		case gaterun.SessionKindChecks:
			lines = append(lines, fmt.Sprintf("%s: <%s> — <reason>", v.Line, strings.Join(v.Allowed, "|")))
		case gaterun.SessionKindUnit:
			if session.ScanRowScoped {
				lines = append(lines,
					"# row-scoped re-run: report exactly one `row` line per assigned row, in the listed order — no aggregate summary lines and no overall verdict line",
					"# assigned rows: "+displayGateList(session.ScanRows),
					"row <row-id>: <match|undetermined|mismatch|clean|surplus|ok|defect> — files: <comma-separated code files>",
					"  # declaration rows (decl:promise:<id>, decl:evidence:<item>) verify every structural declaration of that source; a match row cites the files it verified them in",
					"  # surplus rows (surplus:<file>) judge that file's undeclared-behavior question; non-runnable rows (non_runnable:<item>) assess that `runnable: no` item; the coverage row (coverage:<item-set-id>) assesses the Step 5 Part 2 runnable-set coverage over the complete acceptance-item set",
					"  # for a mismatch or surplus row, append one finding block per retained mismatch (Problem: onward, same format as below)",
					"  Problem: <one line>",
					"  Evidence:",
					"    - spec: <quoted fact or absence and searched scope>",
					"    - code: <quoted fact or absence and searched scope>",
					"  Impact: <one line>",
					"  Fix: <repair>   # or Decision: <choice> with at least one indented Options: entry (needs_design or blocked)",
					"  Root cause: <incomplete|stale|shadow_spec|divergence|accident|blocked>",
					"  Suggested direction: <spec_gap|code_gap|needs_design|blocked>",
					"  Severity: <P0|P1|P2|P3>",
					"  Confidence: <high|medium|low>")
				break
			}
			lines = append(lines,
				fmt.Sprintf("%s: <ALIGNED|MISMATCH ("+strings.Join(unitMismatchTypes, "|")+")|CANNOT_DETERMINE> — <reason>", key),
				"  # for a MISMATCH, append one finding block per retained mismatch (each Step 1 declaration-class or Step 5 surplus mismatch), in report order:",
				"  Problem: <one line>",
				"  Evidence:",
				"    - spec: <quoted fact or absence and searched scope>",
				"    - code: <quoted fact or absence and searched scope>",
				"  Impact: <one line>",
				"  Fix: <repair>   # or Decision: <choice> with at least one indented Options: entry (needs_design or blocked)",
				"  Root cause: <incomplete|stale|shadow_spec|divergence|accident|blocked>",
				"  Suggested direction: <spec_gap|code_gap|needs_design|blocked>",
				"  Severity: <P0|P1|P2|P3>",
				"  Confidence: <high|medium|low>",
				"  # repeat the whole finding block (Problem: onward) once per retained mismatch; each block carries its own root cause, direction, and severity")
			for _, class := range unitScanClasses {
				lines = append(lines, "declarations."+class+": checked=<n> — <result>")
			}
			lines = append(lines,
				"surplus: found=<n> — <result>",
				"non_runnable: count=<n> — <result>",
				"  # checklist rows: exactly one `row` line per assigned catalog row — one declaration row per promise entry (decl:promise:<id>) and per evidence-record section (decl:evidence:<item>), one surplus row per declared code file (surplus:<file>), one non-runnable row per `runnable: no` item (non_runnable:<item>), and one coverage row for the Step 5 Part 2 runnable-set assessment (coverage:<item-set-id>)",
				"row decl:promise:<promise-id>: <match|undetermined|mismatch> — files: <comma-separated code files>",
				"row decl:evidence:<item-id>: <match|undetermined|mismatch> — files: <comma-separated code files>",
				"row surplus:<file>: <clean|surplus> — <detail>",
				"row non_runnable:<item-id>: <ok|defect> — <detail>",
				"row coverage:<item-set-id>: <ok|defect> — <detail>",
				"  # the coverage row assesses the remaining runnable set over the complete acceptance-item set; ok means meaningful runnable coverage, defect means the Step 5 Part 2 concern",
				"# assigned catalog rows: "+displayGateList(session.ScanRows))
		case gaterun.SessionKindItem:
			lines = append(lines,
				fmt.Sprintf("%s: <ALIGNED|MISMATCH (type)|CANNOT_DETERMINE> — <reason>", key),
				"  evidence: <file:line or quoted fact>",
				"  deterministic: <true|false>",
				"  Part A: <concerns or No concerns>",
				"  # optional: add Code basis: path#symbol lines to pin exactly the code symbols this item verified",
				"  # for a MISMATCH, append one finding block per retained mismatch, in report order:",
				"  Problem: <one line>",
				"  Evidence:",
				"    - spec: <quoted fact or absence and searched scope>",
				"    - code: <quoted fact or absence and searched scope>",
				"  Impact: <one line>",
				"  Fix: <repair>   # or Decision: <choice> with at least one indented Options: entry (needs_design or blocked)",
				"  Root cause: <incomplete|stale|shadow_spec|divergence|accident|blocked>",
				"  Suggested direction: <spec_gap|code_gap|needs_design|blocked>",
				"  Severity: <P0|P1|P2|P3>",
				"  Confidence: <high|medium|low>",
				"  # repeat the whole finding block (Problem: onward) once per retained mismatch; each block carries its own root cause, direction, and severity")
		case gaterun.SessionKindCode:
			lines = append(lines,
				"File: "+key,
				"conclusion: FACTS",
				"facts: <code facts and potential problems; no unit design rationale>",
				"  # a public potential finding is a finding block written inside this code block,",
				"  # after facts: and before the next File: line; its id is the finding's report-order id:",
				"  # [P2] <location> — <potential problem> (actionable)",
				"  #   problem: <one-sentence statement naming the concrete subject>",
				"  #   evidence: <quoted source content — file:line>",
				"  #   impact: <consequence if unaddressed>",
				"  #   fix: <concrete repair action>   # or decision:/options: for needs_decision",
				"  #   fact_anchor: <required for a P3 observation>",
				"")
		case gaterun.SessionKindDesign, gaterun.SessionKindArchitecture:
			prefix := "File: "
			if kind == gaterun.SessionKindArchitecture {
				prefix = "Unit: "
			}
			lines = append(lines, prefix+key, "conclusion: <acceptable|needs_attention|unacceptable> — <reason>")
			if kind == gaterun.SessionKindArchitecture {
				lines = append(lines,
					"Spec basis: <narrative block heading text or promise id>",
					"  # at least one Spec basis line per unit block, one anchor each: the spec",
					"  # design content this assessment relied on — a promise id, or the heading text",
					"  # of a ## section or ###/deeper narrative block. Every anchor must resolve; an",
					"  # edit to a declared anchor re-runs the assessment, an edit elsewhere does not.")
				for _, field := range qualityDimensions {
					lines = append(lines, field+": <assessment> — <basis>")
				}
			} else {
				lines = append(lines, "spec_requirements: <active check of the unit requirements> — <basis>")
				lines = append(lines,
					"Spec basis: <narrative block heading text or promise id>",
					"  # at least one Spec basis line per file block, one anchor each: the spec",
					"  # anchors this judgment relied on — a promise id, or the heading text of a",
					"  # ### (or deeper) narrative block or a ## section. Heading text is the heading",
					"  # line without its leading '#' markers and surrounding space: the heading",
					"  # `### 3. Data Structures` is named `3. Data Structures`. Every anchor must",
					"  # resolve; an edit to an anchor you declared re-runs this judgment, an edit",
					"  # elsewhere does not.")
				lines = append(lines, "Observation disposition: <public observation id> = <retained|suppressed> — <unit-specific evidence and reason>")
			}
			lines = append(lines,
				"gate_findings: none | [P0|P1] {finding};",
				"  # gate_findings accepts only `none` or one or more [P0|P1] {finding} entries separated by `;`.",
				"  # A retained P2/P3 observation enters the result through its Observation disposition",
				"  # alone, never here; the design block never repeats the observation's finding block.")
			if kind == gaterun.SessionKindArchitecture {
				lines = append(lines, "Suppressed by spec (0):")
			}
			lines = append(lines,
				"  # a finding block is written inside this block, after the lines above and before the",
				"  # next "+prefix+"line; its id is the finding's report-order id:",
				"  #   [P2] <location> — <new design finding> (actionable)",
				"  #     problem: <problem>",
				"  #     evidence: <evidence>",
				"  #     impact: <impact>",
				"  #     fix: <repair>   # or decision:/options: for needs_decision",
				"")

		case gaterun.SessionKindCross:
			if items := crossItemsFor(run); len(items) > 0 {
				for _, item := range items {
					addLine := "Cross item: " + item + " = <PASS|FAIL> — <reason>"
					lines = append(lines, addLine)
				}
				lines = append(lines, fmt.Sprintf("Cross-check: <passed>/%d <PASS|FAIL> — <reason>", len(items)))
				if run.Gate == gaterun.GateValidate {
					lines = append(lines,
						"  # a Cross-check FAIL requires a new linked cross finding at P0/P1, and every",
						"  # validate relationship finding must be P0/P1, so a failed item also fails the summary")
				} else {
					lines = append(lines,
						"  # a Cross-check FAIL requires a new linked cross finding at P0/P1; an item FAIL",
						"  # carrying only P2/P3 findings keeps the summary as <passed>/N PASS, and still",
						"  # needs its own new finding at any severity",
						"  # optional, per assigned relationship: the local coverage keys the comparison consumed;",
						"  # a later verify delta re-checks the relationship only when one of these keys re-runs",
						"  # Cross item keys: <relationship_name> = <local_key>[,<local_key>...]")
				}
			} else {
				lines = append(lines, "Cross-check: <PASS|FAIL> — <reason>")
			}
		}
		c.Verdicts = append(c.Verdicts, v)
	}
	// add registers a required report line; it never emits a template line.
	// The per-key loop above is the sole template source for the fields it
	// renders per key, so emitting such a field here would append a headerless
	// duplicate after the per-key blocks.
	add := func(id, description string) {
		c.Requirements = append(c.Requirements, reportRequirement{ID: id, Description: description, When: "always", MinCount: 1, MaxCount: 1})
	}
	// addLine registers a required report line AND emits its example as a
	// template line. Use it only for a line the per-key loop does not render (a
	// conditional or auxiliary line); a per-key-rendered field uses add.
	addLine := func(id, description, example string) {
		add(id, description)
		if example != "" {
			lines = append(lines, example)
		}
	}
	if isUnitValidateCheck5(run, session) {
		for _, sub := range unitAcceptanceSubchecks {
			allowed := strings.Join(unitAcceptanceAllowed(sub), "|")
			addLine("check-"+sub, "exactly one "+sub+" verdict with reason ("+allowed+")", sub+". <name>: <"+allowed+"> — <reason>")
			c.Requirements[len(c.Requirements)-1].Allowed = unitAcceptanceAllowed(sub)
		}
	}
	if baseline := gaterun.BaselineFindingsForSession(run, session); len(baseline) > 0 {
		addLine("baseline-disposition", "exactly one `Baseline finding:` line per injected baseline finding, each with evidence — dispose every finding the mission's Baseline findings section lists; a `not fixed` disposition requires the owning check's FAIL verdict, and the finding keeps its baseline grade and stays blocking", "Baseline finding: <baseline_finding_id> = <fixed|not fixed|superseded> — <evidence>")
		c.Requirements[len(c.Requirements)-1].When = "if_baseline_findings"
		c.Requirements[len(c.Requirements)-1].MinCount = len(baseline)
		c.Requirements[len(c.Requirements)-1].MaxCount = len(baseline)
		c.Requirements[len(c.Requirements)-1].CountBasis = "per_baseline_finding"
		c.Requirements[len(c.Requirements)-1].Allowed = []string{"fixed", "not fixed", "superseded"}
	}
	if gaterun.IsItemKind(session.Kind) {
		add("mismatch-type", "MISMATCH requires one of: "+strings.Join(itemMismatchTypes, ", ")+"; when several are retained the verdict-line type names the primary one and each finding block carries its own root cause and severity")
		c.Requirements[len(c.Requirements)-1].When = "if_mismatch"
		c.Requirements[len(c.Requirements)-1].MinCount = 0
		c.Requirements[len(c.Requirements)-1].Allowed = itemMismatchTypes
		for _, field := range verifyItemFields {
			add("verify-"+field, "exactly one non-empty "+field+" line per item")
			if field == "deterministic" {
				c.Requirements[len(c.Requirements)-1].Allowed = []string{"true", "false"}
			}
		}
		for _, field := range analysisFields {
			allowed := analysisAllowed(field)
			add("item-"+field, "for a MISMATCH, one non-empty "+field+" line per retained mismatch finding block")
			c.Requirements[len(c.Requirements)-1].When = "if_mismatch"
			c.Requirements[len(c.Requirements)-1].MinCount = 0
			c.Requirements[len(c.Requirements)-1].MaxCount = -1
			c.Requirements[len(c.Requirements)-1].CountBasis = "per_mismatch_finding"
			c.Requirements[len(c.Requirements)-1].Allowed = allowed
		}
		add("item-finding-blocks", "for a MISMATCH, one finding block per retained mismatch, each introduced by a `Problem:` line, in report order — a single item may retain several independent mismatches")
		c.Requirements[len(c.Requirements)-1].When = "if_mismatch"
		c.Requirements[len(c.Requirements)-1].MinCount = 0
		c.Requirements[len(c.Requirements)-1].MaxCount = -1
		c.Requirements[len(c.Requirements)-1].CountBasis = "per_mismatch_finding"
		add("item-evidence", "for a MISMATCH, each retained mismatch finding block's Evidence contains spec and code sub-lines")
		c.Requirements[len(c.Requirements)-1].When = "if_mismatch"
		c.Requirements[len(c.Requirements)-1].MinCount = 0
		c.Requirements[len(c.Requirements)-1].MaxCount = -1
		c.Requirements[len(c.Requirements)-1].CountBasis = "per_mismatch_finding"
		add("item-resolution", "for each MISMATCH finding block with spec_gap or code_gap use Fix; with needs_design or blocked use Decision and at least one indented Options entry")
		c.Requirements[len(c.Requirements)-1].When = "if_mismatch"
		c.Requirements[len(c.Requirements)-1].MinCount = 0
		c.Requirements[len(c.Requirements)-1].MaxCount = -1
		c.Requirements[len(c.Requirements)-1].CountBasis = "per_mismatch_finding"
	}
	if session.Kind == gaterun.SessionKindUnit {
		if session.ScanRowScoped {
			add("unit-scan-rows-scoped", "report exactly one `row` line per assigned row ("+displayGateList(session.ScanRows)+") and nothing else: no aggregate `declarations.`/`surplus:`/`non_runnable:` lines and no overall verdict line; a match declaration row cites at least one code file; a mismatched or surplus row carries its finding block; a coverage row states the Step 5 Part 2 runnable-set result")
		} else {
			add("mismatch-type", "MISMATCH requires one of: "+strings.Join(unitMismatchTypes, ", ")+"; when several are retained the verdict-line type names the primary one and each finding block carries its own root cause and severity")
			c.Requirements[len(c.Requirements)-1].When = "if_mismatch"
			c.Requirements[len(c.Requirements)-1].MinCount = 0
			c.Requirements[len(c.Requirements)-1].Allowed = unitMismatchTypes
			for _, class := range unitScanClasses {
				add("unit-scan-"+class, "exactly one `declarations."+class+": checked=<n> — <result>` line; n is how many declarations of this class were located and compared — a class you did not examine is reported as checked=0 with the reason, so a skipped class is visible")
			}
			add("unit-scan-surplus", "exactly one `surplus: found=<n> — <result>` line; n is the number of surplus candidates that survived the design-decision filter")
			add("unit-scan-non-runnable", "exactly one `non_runnable: count=<n> — <result>` line; n is the number of acceptance items marked `runnable: no`, and the result states whether each carries a substantive not_runnable_reason with external evidence and whether the remaining runnable set gives meaningful coverage (Step 5 Part 2)")
			add("unit-scan-rows", "exactly one `row` line per assigned catalog row ("+displayGateList(session.ScanRows)+") — one declaration row per promise entry and per evidence-record section, one surplus row per declared code file, one non-runnable row per `runnable: no` item, and one coverage row for the Step 5 Part 2 runnable-set assessment; a match declaration row cites the code files it verified the declarations in; a mismatched or surplus row carries its finding block; a coverage row states ok or defect over the complete acceptance-item set")
		}
		for _, field := range analysisFields {
			allowed := analysisAllowed(field)
			add("unit-"+field, "for a MISMATCH, one non-empty "+field+" line per retained mismatch finding block")
			c.Requirements[len(c.Requirements)-1].When = "if_mismatch"
			c.Requirements[len(c.Requirements)-1].MinCount = 0
			c.Requirements[len(c.Requirements)-1].MaxCount = -1
			c.Requirements[len(c.Requirements)-1].CountBasis = "per_mismatch_finding"
			c.Requirements[len(c.Requirements)-1].Allowed = allowed
		}
		add("unit-finding-blocks", "for a MISMATCH, one finding block per retained mismatch, each introduced by a `Problem:` line, in report order — one Step 1 declaration class or Step 5 surplus construct can each yield several independent mismatches")
		c.Requirements[len(c.Requirements)-1].When = "if_mismatch"
		c.Requirements[len(c.Requirements)-1].MinCount = 0
		c.Requirements[len(c.Requirements)-1].MaxCount = -1
		c.Requirements[len(c.Requirements)-1].CountBasis = "per_mismatch_finding"
		add("unit-evidence", "for a MISMATCH, each retained mismatch finding block's Evidence contains spec and code sub-lines")
		c.Requirements[len(c.Requirements)-1].When = "if_mismatch"
		c.Requirements[len(c.Requirements)-1].MinCount = 0
		c.Requirements[len(c.Requirements)-1].MaxCount = -1
		c.Requirements[len(c.Requirements)-1].CountBasis = "per_mismatch_finding"
		add("unit-resolution", "for each MISMATCH finding block with spec_gap or code_gap use Fix; with needs_design or blocked use Decision and at least one indented Options entry")
		c.Requirements[len(c.Requirements)-1].When = "if_mismatch"
		c.Requirements[len(c.Requirements)-1].MinCount = 0
		c.Requirements[len(c.Requirements)-1].MaxCount = -1
		c.Requirements[len(c.Requirements)-1].CountBasis = "per_mismatch_finding"
	}
	if session.Kind == gaterun.SessionKindDesign {
		add("quality-file-block", "exactly one File: <assigned path> block per file; verdicts, assessments, and findings belong to that file")
		c.Requirements[len(c.Requirements)-1].CountBasis = "per_file_key"
		for _, field := range []string{"spec_requirements"} {
			add("quality-"+field, "exactly one assessment and non-empty basis per file block")
			c.Requirements[len(c.Requirements)-1].CountBasis = "per_file_key"
		}
		add("quality-spec-basis", "at least one `Spec basis: <anchor>` line per file block, one anchor each — a promise entry id, or the heading text of a `##` section or `###`/deeper narrative block, where heading text is the heading line without its leading '#' markers and surrounding space (the heading `### 3. Data Structures` is named `3. Data Structures`); every anchor must resolve to an existing unique heading or promise entry of the unit spec, and an edit to a declared anchor re-runs the judgment while an edit elsewhere does not")
		c.Requirements[len(c.Requirements)-1].CountBasis = "per_file_key"
		add("quality-gate-findings", "exactly one gate_findings line per file block: `none` or one or more `[P0|P1] {finding}` entries separated by `;` — a retained P2/P3 observation is never listed here")
		c.Requirements[len(c.Requirements)-1].CountBasis = "per_file_key"
		add("quality-finding-id-order", "finding ids are {run}/{session}/F{n} assigned in report order across the whole report (the k-th finding block in report order is F{k}), not restarted per file; a design Observation disposition copies the id of the code block that reported it")
		c.Requirements[len(c.Requirements)-1].When = "if_findings"
		c.Requirements[len(c.Requirements)-1].MinCount = 0
		c.Requirements[len(c.Requirements)-1].MaxCount = -1
		add("quality-p3-anchor", "every P3 finding has a fact_anchor line")
		c.Requirements[len(c.Requirements)-1].When = "if_p3_finding"
		c.Requirements[len(c.Requirements)-1].MinCount = 0
		c.Requirements[len(c.Requirements)-1].MaxCount = -1
		add("design-finding-placement", "a design finding block is written inside the File: design:<unit>:<file> block of the file it judges, after that block's gate_findings: line and before the next File: line; it states a newly raised design problem — a design finding that restates a public observation is rejected, because the observation is recorded once through its Observation disposition and its finding block stays in the block that published it; a finding whose location names another file this session judges is rejected, because a finding binds to the File: block it appears in — a finding listed after the last file block binds to the last file's key")
		c.Requirements[len(c.Requirements)-1].When = "if_findings"
		c.Requirements[len(c.Requirements)-1].MinCount = 0
		c.Requirements[len(c.Requirements)-1].MaxCount = -1
	}
	if len(codeKeys) > 0 {
		add("public-facts", "one non-empty facts assessment per assigned file; the tooling records each check's own public evidence surface (its coverage key's read refs) as its dependency")
		add("public-finding-placement", "a public potential finding is a finding block written inside its own File: code:<file> block, after facts: and before the next File: line; a public observation's finding block never appears in a design block")
		c.Requirements[len(c.Requirements)-1].When = "if_findings"
		c.Requirements[len(c.Requirements)-1].MinCount = 0
		c.Requirements[len(c.Requirements)-1].MaxCount = -1
	}
	if session.Kind == gaterun.SessionKindArchitecture {
		for _, field := range qualityDimensions {
			add("architecture-"+field, "one non-empty architecture assessment and basis for "+field)
		}
		add("architecture-spec-basis", "at least one `Spec basis: <anchor>` line, one anchor each — a promise entry id, or the heading text of a `##` section or `###`/deeper narrative block (the heading line without its leading '#' markers); every anchor must resolve to the unit spec, and an edit to a declared anchor re-runs the assessment while an edit elsewhere does not")
		add("architecture-gate-findings", "one gate_findings line")
		add("architecture-suppressed", "one Suppressed by spec (N) block")
	}

	if session.Kind == gaterun.SessionKindCross {
		for _, item := range crossItemsFor(run) {
			add("cross-item-"+item, "exactly one "+item+" result with PASS or FAIL and a non-empty reason")
			c.Requirements[len(c.Requirements)-1].Allowed = []string{"PASS", "FAIL"}
		}
		if len(crossItemsFor(run)) > 0 {
			desc := "one link from each failed Cross item to a new retained cross finding, at any severity; no link for a passing item; the name is the bare relationship name the Cross item line prints, not its `relationship:<name>` logical key"
			if run.Gate == gaterun.GateValidate {
				desc = "one link from each failed Cross item to a new retained cross finding at P0/P1; no link for a passing item; the name is the bare relationship name the Cross item line prints, not its `relationship:<name>` logical key"
			}
			addLine("cross-item-finding", desc, "Cross item finding: <relationship_name> = <new_cross_finding_id>")
			c.Requirements[len(c.Requirements)-1].When = "if_cross_item_fail"
			c.Requirements[len(c.Requirements)-1].MinCount = 0
			c.Requirements[len(c.Requirements)-1].MaxCount = -1
			c.Requirements[len(c.Requirements)-1].CountBasis = "failed_cross_items"
		}
		addLine("cross-dispositions", "dispose every input finding once — retained, suppressed, merged, or regraded with a target grade strictly below the assigned one (never on a P0)", "Finding disposition: <finding_id> = <retained|suppressed|merged|regraded -> {P1|P2|P3}> [reason or merge target]")
		c.Requirements[len(c.Requirements)-1].CountBasis = "input_findings"
		c.Requirements[len(c.Requirements)-1].MinCount = 0
		c.Requirements[len(c.Requirements)-1].MaxCount = -1
		c.Requirements[len(c.Requirements)-1].Allowed = crossDispositions
		add("cross-finding-affects", "each new cross finding names the non-cross logical keys it makes fail, written as the logical keys the dependency judgments show (validate@unit check numbers; verify full coverage keys — item:<unit>:<item>, unit:<unit>, code:<file>, design:<unit>:<file>, architecture:<unit>; or a relationship:<name> key), encoded as one CSV record: quote any field containing a comma or double quote in double quotes and double each embedded double quote; the finding id is the run-scoped {run_id}/{session_id}/F{n}")
		c.Requirements[len(c.Requirements)-1].When = "if_findings"
		c.Requirements[len(c.Requirements)-1].MinCount = 0
		c.Requirements[len(c.Requirements)-1].MaxCount = -1
		if run.Gate == gaterun.GateVerify {
			addLine("cross-quality-conclusions", "one author-declared final quality conclusion with reason per design and architecture key, including carried judgments; unacceptable iff a finalized gate-driving P0/P1 finding affects that key; do not infer quality from pass/fail", "Quality conclusion: <design_or_architecture_key> = <acceptable|needs_attention|unacceptable> — <reason>")
			c.Requirements[len(c.Requirements)-1].CountBasis = "unit_quality_keys"
			c.Requirements[len(c.Requirements)-1].MinCount = 0
			c.Requirements[len(c.Requirements)-1].MaxCount = -1
			c.Requirements[len(c.Requirements)-1].Allowed = []string{"acceptable", "needs_attention", "unacceptable"}
			addLine("cross-ownership", "ownership record for every finding deferred to another unit", "Finding ownership: <finding_id> = owned_by <unit> — evidence: <read_ref>; reason: <reason>")
			c.Requirements[len(c.Requirements)-1].When = "if_deferred_finding"
			c.Requirements[len(c.Requirements)-1].MinCount = 0
			c.Requirements[len(c.Requirements)-1].MaxCount = -1
		}
	}
	if !gaterun.IsAlignmentKind(session.Kind) {
		finding := "[P1] <location> — <finding> (actionable|needs_decision)\n  problem: <problem>\n  evidence: <evidence>\n  impact: <impact>\n  fix: <repair>"
		if session.Kind == gaterun.SessionKindCross {
			finding = "[P1] <location> — <new cross finding> (actionable|needs_decision)\n  problem: <problem>\n  evidence: <evidence>\n  impact: <impact>\n  fix: <repair>   # or decision: <choice> with options: for needs_decision\nFinding affects: <new_finding_id> = <check_key>"
		}
		if gaterun.IsQualityKind(session.Kind) {
			finding = ""
		}
		findingDescription := "if findings are present, use the checklist's contiguous finding detail block"
		if session.Kind == gaterun.SessionKindChecks && run.Gate == gaterun.GateValidate && run.TargetKind == gaterun.TargetKindUnit {
			// Unit validate grades P0-P3, and a P3 is reportable only with a
			// reproducible fact anchor (framework/severity_policy.md §10/§11.3).
			finding += "\n  fact_anchor: <required for a P3 finding: the reproducible repository fact, comparison or governing reference that proves the discrepancy>"
			findingDescription += "; a P3 finding additionally carries a non-empty fact_anchor line"
		}
		addLine("finding-block", findingDescription, finding)
		c.Requirements[len(c.Requirements)-1].When = "if_findings"
		c.Requirements[len(c.Requirements)-1].MinCount = 0
		c.Requirements[len(c.Requirements)-1].MaxCount = -1
		if session.Kind == gaterun.SessionKindChecks {
			add("finding-id-order", "finding ids are {run_id}/{session_id}/F{n} assigned in report order across the whole report (the k-th finding block is F{k}); the run id and session id are printed in the mission's Run: and Session: lines")
			c.Requirements[len(c.Requirements)-1].When = "if_findings"
			c.Requirements[len(c.Requirements)-1].MinCount = 0
			c.Requirements[len(c.Requirements)-1].MaxCount = -1
		}
		if session.Kind == gaterun.SessionKindChecks && len(session.CheckKeys) > 1 {
			addLine("finding-affects", "each finding declares exactly the assigned report check keys it affects, written as the mission prints them in its Checks: line; every FAIL key has its own P0/P1 finding; encode the list as one CSV record, quoting any field containing a comma or double quote in double quotes and doubling each embedded double quote", "Finding affects: <finding_id> = <check_key>[,<check_key>...]")
			c.Requirements[len(c.Requirements)-1].When = "if_findings"
			c.Requirements[len(c.Requirements)-1].MinCount = 0
			c.Requirements[len(c.Requirements)-1].MaxCount = -1
		}
		if session.Kind == gaterun.SessionKindChecks && run.Gate == gaterun.GateValidate && run.TargetKind == gaterun.TargetKindUnit && len(session.ValidateObjects) > 0 {
			addLine("finding-objects", "when a finding is confined to specific assigned objects, declare the affected object ids (from the mission's assigned object list); omit the line only when the failure is check-wide and cannot be attributed", "Finding objects: <finding_id> = <object_id>[,<object_id>...]")
			c.Requirements[len(c.Requirements)-1].When = "if_findings"
			c.Requirements[len(c.Requirements)-1].MinCount = 0
			c.Requirements[len(c.Requirements)-1].MaxCount = -1
		}
	}
	c.Template = strings.Join(lines, "\n")
	return c
}

func analysisAllowed(field string) []string {
	switch field {
	case "Root cause":
		return analysisRootCauses
	case "Suggested direction":
		return analysisDirections
	case "Severity":
		return severityLevels
	case "Confidence":
		return analysisConfidences
	default:
		return nil
	}
}
