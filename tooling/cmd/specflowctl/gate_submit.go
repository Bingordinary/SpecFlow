package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/gaterun"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/judgments"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specpaths"
)

// runGateSubmit records one reviewer session's report for a computed
// coverage key batch. Declarations are checked against the session's read
// refs; the final cross synthesis binds the accepted dependency result digests
// it consumes.
func runGateSubmit(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("gate-submit", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repoRootPtr := fs.String("repo-root", ".", "repository root")
	runIDPtr := fs.String("run", "", "gate run id printed by gate-plan")
	sessionIDPtr := fs.String("session", "", "session id (single key, or the derived batch id from gate-mission)")
	keysPtr := fs.String("keys", "", "CSV record of coverage keys assigned to this session")
	reportPtr := fs.String("report", "", "path to the session report file")
	if err := fs.Parse(args); err != nil {
		return err
	}

	runID := strings.TrimSpace(*runIDPtr)
	sessionID := strings.TrimSpace(*sessionIDPtr)
	keys, err := parseGateList(*keysPtr)
	if err != nil {
		return fmt.Errorf("--keys: %w", err)
	}
	reportPath := strings.TrimSpace(*reportPtr)
	if runID == "" || sessionID == "" || reportPath == "" {
		writeGateSubmitUsage(stderr)
		return errors.New("--run, --session, and --report are required")
	}
	if len(keys) == 0 {
		writeGateSubmitUsage(stderr)
		return errors.New("--keys is required (a single coverage key, or `cross` for the final synthesis)")
	}

	absRoot := mustAbs(*repoRootPtr)
	return gaterun.WithMutation(absRoot, func() error {
		return submitGateSession(absRoot, runID, sessionID, keys, reportPath, stdout)
	})
}

func submitGateSession(absRoot, runID, sessionID string, keys []string, reportPath string, stdout io.Writer) error {
	run, err := gaterun.Load(absRoot, runID)
	if err != nil {
		return err
	}
	if run.Status != gaterun.StatusOpen {
		return fmt.Errorf("gate run %s is %s — only an open run accepts submissions; plan a new run", run.RunID, run.Status)
	}
	spec, err := gaterun.BuildSessionSpec(absRoot, run, keys)
	if err != nil {
		return err
	}
	if spec.SessionID != sessionID {
		return fmt.Errorf("--session %q does not match the id derived from --keys %s (%q) — use the session id printed by gate-mission", sessionID, gateList(keys), spec.SessionID)
	}

	state, err := gaterun.LoadSessionStateRecord(absRoot, run, sessionID)
	if err != nil {
		return err
	}
	if gaterun.InputRejected(state) {
		return fmt.Errorf("session %q was rejected for an input/run-state failure and cannot be accepted — the coordinator must replan the run with `specflowctl gate-plan --replace-open`", sessionID)
	}

	data, err := os.ReadFile(reportPath)
	if err != nil {
		return fmt.Errorf("read --report %s: %w", reportPath, err)
	}
	report := string(data)
	digest := reportDigest(report)
	attempt := len(state.Attempts) + 1
	now := time.Now().UTC().Format("2006-01-02T15:04:05Z")

	reject := func(kind, reason string) error {
		if err := terminalSessionStateError(sessionID, state, keys); err != nil {
			return err
		}
		state.SessionID = sessionID
		state.Keys = append([]string(nil), keys...)
		state.Status = gaterun.SessionRejected
		state.Attempts = append(state.Attempts, gaterun.Attempt{
			Attempt:         attempt,
			SubmittedAt:     now,
			Status:          gaterun.SessionRejected,
			RejectionReason: reason,
			RejectionKind:   kind,
			ResultDigest:    digest,
		})
		if saveErr := gaterun.SaveSessionState(absRoot, run, state); saveErr != nil {
			return saveErr
		}
		if kind == gaterun.RejectionKindInput {
			return fmt.Errorf("gate-submit rejected: %s (attempt %d recorded as an input/run-state failure — the reviewer cannot fix this from the report; the coordinator must replan the run)", reason, attempt)
		}
		return fmt.Errorf("gate-submit rejected: %s (attempt %d recorded — fix the report and re-submit)", reason, attempt)
	}

	states, err := gaterun.LoadSessionStates(absRoot, run)
	if err != nil {
		return reject(rejectionKindFor(err), err.Error())
	}
	if spec.Kind == gaterun.SessionKindCross {
		_, uncovered, cerr := gaterun.CoverageProgress(run, states)
		if cerr != nil {
			return reject(gaterun.RejectionKindInput, cerr.Error())
		}
		if len(uncovered) > 0 {
			return fmt.Errorf("final synthesis is not ready — %d coverage key(s) are still uncovered; complete and accept the dependency sessions first", len(uncovered))
		}
	}
	if spec.Kind != gaterun.SessionKindCross {
		covered, _, cerr := gaterun.CoverageProgress(run, states)
		if cerr != nil {
			return reject(gaterun.RejectionKindInput, cerr.Error())
		}
		for _, key := range keys {
			if owner, ok := covered[key]; ok {
				return fmt.Errorf("coverage key %q is already covered by accepted session %q — an accepted judgment cannot be replaced in this run; finalize this run, or plan a full/delta run with `--rerun` naming this key (for unit validate, any check in its group) to force a fresh execution", key, owner)
			}
		}
	}
	if err := terminalSessionStateError(sessionID, state, keys); err != nil {
		return err
	}
	// Only a live assignment may take the shared tasks: every terminal state
	// returns above, before the task claim, so a refused batch can never
	// re-claim the tasks its split must take over.
	if err := gaterun.ClaimShared(absRoot, run, keys); err != nil {
		return reject(gaterun.RejectionKindInput, err.Error())
	}
	for _, dep := range spec.DependsOn {
		depState, derr := gaterun.LoadSessionState(absRoot, run, dep)
		if derr != nil {
			return reject(rejectionKindFor(derr), derr.Error())
		}
		if depState.Status != gaterun.SessionAccepted && depState.Status != gaterun.SessionNotRequired {
			return fmt.Errorf("gate-submit rejected: dependency session %q is %s — submit it first: `specflowctl gate-submit --run %s --session %s --keys <keys> --report PATH`", dep, depState.Status, run.RunID, gateShellArg(dep))
		}
	}

	if strings.TrimSpace(report) == "" {
		return reject(gaterun.RejectionKindReport, "empty report")
	}
	// A session that cannot carry its assigned batch returns the declared
	// over-capacity line instead of a report. That is information about the
	// batch, not a defective report: record it as a terminal over_capacity
	// session — its keys stay uncovered — so the coordinator splits the batch,
	// rather than a rejection the reviewer is asked to "fix" and re-submit.
	// The declaration is the recovery signal for a batch that can be split, so
	// it applies only to a multi-key batch; a single-key batch is atomic and
	// has no smaller batch, so its over-capacity text is a defective report.
	if detail, ok := overCapacityDeclaration(report); ok {
		if !spec.Splittable() {
			return reject(gaterun.RejectionKindReport, "the assigned batch has a single key and cannot be split — the `Session over capacity:` declaration applies only to a multi-key batch; carry this report")
		}
		state.SessionID = sessionID
		state.Keys = append([]string(nil), keys...)
		state.Status = gaterun.SessionOverCapacity
		if detail == "" {
			detail = "the session declared it cannot carry its assigned batch"
		}
		state.Attempts = append(state.Attempts, gaterun.Attempt{
			Attempt:         attempt,
			SubmittedAt:     now,
			Status:          gaterun.SessionOverCapacity,
			RejectionReason: detail,
			ResultDigest:    digest,
		})
		// The session is terminal and never publishes its public tasks, so the
		// claim it holds must end with it; otherwise the documented in-run split
		// cannot mission those keys again. Release before recording the session,
		// so a failed write leaves the assignment recoverable (a claim-less
		// pending session can be claimed again), never the reverse.
		if relErr := gaterun.ReleaseShared(absRoot, run, keys); relErr != nil {
			return relErr
		}
		if saveErr := gaterun.SaveSessionState(absRoot, run, state); saveErr != nil {
			return saveErr
		}
		return fmt.Errorf("gate-submit: session %q declared it is over capacity (%s) — split these keys into smaller sessions of the same lens and mission each; this assignment is terminal: %s", sessionID, detail, gateList(keys))
	}
	body, decisions, err := run.ClauseReport(absRoot, spec, report)
	if err != nil {
		return reject(rejectionKindFor(err), err.Error())
	}
	body, failedObjects, err := gaterun.SplitObjectFailures(spec, body)
	if err != nil {
		return reject(gaterun.RejectionKindReport, err.Error())
	}
	parsed, perr := parseSessionReport(absRoot, run, spec, body)
	if perr != nil {
		return reject(rejectionKindFor(perr), perr.Error())
	}
	normalizeDeclaredPaths(absRoot, parsed)
	if derr := validateReviewDependencies(absRoot, run, spec, parsed); derr != nil {
		return reject(rejectionKindFor(derr), derr.Error())
	}
	if derr := validateSessionSemantics(absRoot, run, spec, parsed, body); derr != nil {
		return reject(rejectionKindFor(derr), derr.Error())
	}

	acceptedState := *state
	acceptedState.SessionID = sessionID
	acceptedState.Keys = append([]string{}, keys...)
	acceptedState.Status = gaterun.SessionAccepted
	acceptedState.Report = report
	acceptedState.Result = sessionResult(spec, parsed, digest)
	for id, check := range failedObjects {
		if acceptedState.Result.Verdicts[check] != "FAIL" {
			return reject(gaterun.RejectionKindReport, "failed object requires FAIL for its check: "+id)
		}
	}
	acceptedState.Result.FailedObjects = failedObjects
	acceptedState.Result.Clauses = decisions
	for k, p := range decisions {
		if p.Result == "FAIL" {
			blocked := false
			for _, f := range acceptedState.Result.Findings {
				if f.Severity == "P0" || f.Severity == "P1" {
					blocked = true
				}
			}
			if !blocked {
				return reject(gaterun.RejectionKindReport, "clause failure requires a blocking finding: "+k)
			}
		}
	}
	semanticData, _ := json.Marshal(acceptedState.Result)
	acceptedState.SemanticDigest = judgments.Digest(semanticData)
	acceptedState.ConsumedResultDigests = consumedResultDigests(absRoot, run, spec, states)
	acceptedState.Attempts = append(append([]gaterun.Attempt(nil), acceptedState.Attempts...), gaterun.Attempt{
		Attempt:      attempt,
		SubmittedAt:  now,
		Status:       gaterun.SessionAccepted,
		ResultDigest: digest,
	})
	plan, err := gaterun.PrepareAcceptedSubmission(absRoot, run, spec, &acceptedState)
	if err != nil {
		return reject(rejectionKindFor(err), err.Error())
	}
	if err := plan.Commit(); err != nil {
		return err
	}
	state = &acceptedState

	// A missioned or retried session already has a row in the pre-submit snapshot.
	states = slices.DeleteFunc(states, func(previous *gaterun.SessionState) bool {
		return previous.SessionID == sessionID
	})
	states = append(states, state)
	_, uncovered, cerr := gaterun.CoverageProgress(run, states)
	if cerr != nil {
		return cerr
	}
	accepted, pending, rejected, overCapacity := sessionCounts(states)
	fmt.Fprintf(stdout, "Session accepted: %s (keys %s, attempt %d, digest %s)\n", sessionID, displayGateList(keys), attempt, digest)
	fmt.Fprintf(stdout, "Coverage: %d/%d covered · sessions: %d accepted, %d pending, %d rejected, %d over capacity\n", len(run.Coverage)-len(uncovered), len(run.Coverage), accepted, pending, rejected, overCapacity)
	fmt.Fprintf(stdout, "Next: %s\n", gateNextStep(run, states, uncovered))
	return nil
}

// rejectionKindFor classifies a validation error as a reviewer-fixable report
// defect or an input/run-state failure the coordinator must recover by
// replanning.
func rejectionKindFor(err error) string {
	if gaterun.IsInputFailure(err) {
		return gaterun.RejectionKindInput
	}
	return gaterun.RejectionKindReport
}

// terminalSessionStateError reports the terminal state of a session that no
// submission may replace. It is checked immediately after the session record is
// loaded, before any state loading or rejection path can write a new attempt.
func terminalSessionStateError(sessionID string, state *gaterun.SessionState, keys []string) error {
	switch state.Status {
	case gaterun.SessionAccepted:
		return fmt.Errorf("session %q is already accepted (terminal) — it cannot be replaced; plan a new run if the result must change", sessionID)
	case gaterun.SessionNotRequired:
		return fmt.Errorf("session %q is not_required (terminal) — it accepts no submissions; plan a new run if the result must change", sessionID)
	case gaterun.SessionOverCapacity:
		return fmt.Errorf("session %q is over_capacity (terminal) — its assigned batch must be split into smaller sessions of the same lens, not re-submitted: %s", sessionID, gateList(keys))
	}
	return nil
}

// overCapacityDeclaration reports whether a submitted text is the declared
// over-capacity line rather than a reviewer report, and returns its detail.
// The declared line is `Session over capacity: <what it could not carry>`
// (framework/verification_scope.md §Session capacity) and stands alone as the
// session's submission.
func overCapacityDeclaration(report string) (string, bool) {
	const prefix = "Session over capacity:"
	trimmed := strings.TrimSpace(report)
	if !strings.HasPrefix(trimmed, prefix) {
		return "", false
	}
	detail := strings.TrimSpace(strings.TrimPrefix(trimmed, prefix))
	if first, _, _ := strings.Cut(detail, "\n"); strings.TrimSpace(first) != "" {
		return strings.TrimSpace(first), true
	}
	return "", true
}

// normalizeDeclaredPaths rewrites every parsed declaration path — ownership
// evidence — to its canonical repo-relative spelling before validation and
// persistence, so the run snapshot and the stored session result speak one
// path form (see framework/validation_cache.md §Format: `./` prefixes,
// absolute paths, and platform separators in a recorded path are equivalent).
func normalizeDeclaredPaths(absRoot string, parsed *parsedReport) {
	for i := range parsed.Ownerships {
		parsed.Ownerships[i].EvidencePath = gaterun.CanonicalDeclPath(absRoot, parsed.Ownerships[i].EvidencePath)
	}
}

// checkBaselineDispositions validates a validate check session's dispositions
// of the baseline findings the plan injected for it: every injected finding is
// disposed exactly once, no disposition names an unknown finding. It returns
// the logical keys the `not fixed` dispositions block — the checks a defect is
// still present under.
func checkBaselineDispositions(run *gaterun.Run, spec *gaterun.SessionSpec, parsed *parsedReport) (map[string]bool, error) {
	expected := gaterun.BaselineFindingsForSession(run, spec)
	byID := make(map[string]gaterun.Finding, len(expected))
	for _, finding := range expected {
		byID[finding.ID] = finding
	}
	notFixed := map[string]bool{}
	seen := map[string]bool{}
	for _, disposition := range parsed.BaselineDispositions {
		finding, ok := byID[disposition.FindingID]
		if !ok {
			return nil, fmt.Errorf("baseline finding disposition names unknown finding %q — dispose exactly the findings the mission's Baseline findings section lists", disposition.FindingID)
		}
		if seen[disposition.FindingID] {
			return nil, fmt.Errorf("baseline finding %q is disposed more than once", disposition.FindingID)
		}
		seen[disposition.FindingID] = true
		if disposition.Action == "not fixed" {
			for _, key := range gaterun.BaselineFindingKeys(finding) {
				notFixed[key] = true
			}
		}
	}
	for _, finding := range expected {
		if !seen[finding.ID] {
			return nil, fmt.Errorf("report does not dispose baseline finding %q — add `Baseline finding: %s = fixed | not fixed | superseded — <evidence>`", finding.ID, finding.ID)
		}
	}
	return notFixed, nil
}

func validateSessionSemantics(absRoot string, run *gaterun.Run, spec *gaterun.SessionSpec, parsed *parsedReport, report string) error {
	if len(parsed.Ownerships) > 0 && spec.Kind != gaterun.SessionKindCross {
		return errors.New("ownership records belong to the final synthesis")
	}
	switch spec.Kind {
	case gaterun.SessionKindItem:
		// A verify session authors its own alignment verdicts and, for each
		// mismatch, the finding (with severity and evidence). The parser
		// composes those findings mechanically; nothing extra is required
		// here.
	case gaterun.SessionKindUnit:
		// The unit-level scan report cites code files per declaration row.
		// Those paths are report declarations, so validate them here where a
		// bad path is a report rejection the reviewer can correct rather than
		// an input failure discovered while deriving the judgment record.
		for _, row := range parsed.Rows {
			for _, file := range row.Files {
				if !run.SessionAllowsDeclaration(absRoot, spec, file) {
					return fmt.Errorf("unit-scan row %q cites file %q outside session %q's read refs — cite a file from the session's assigned code surface", row.ID, file, spec.SessionID)
				}
				if h, ok := run.SnapshotHash(absRoot, file); !ok || h == "" {
					return fmt.Errorf("unit-scan row %q cites file %q, which is not a whole-file snapshot input in this session's read refs — cite a file from the session's assigned code surface", row.ID, file)
				}
			}
		}
	case gaterun.SessionKindChecks:
		// Injected baseline findings must each be disposed exactly once with
		// evidence, before the verdict-consistency rules run: a `not fixed`
		// disposition is the session's own blocking material for the finding's
		// check keys, so those keys must report FAIL — the defect is present
		// in the current content (framework/verification_scope.md §Delta Runs
		// → Failure recovery).
		notFixed, err := checkBaselineDispositions(run, spec, parsed)
		if err != nil {
			return err
		}
		fails := verdictCount(parsed.Verdicts, "FAIL")
		blocking := blockingFindingCount(parsed.Findings)
		if fails > 0 && blocking == 0 && len(notFixed) == 0 {
			return errors.New("a validate FAIL verdict requires at least one P0/P1 finding in the same session")
		}
		if fails == 0 && (blocking > 0 || len(notFixed) > 0) {
			if len(notFixed) > 0 {
				return errors.New("a session disposing a baseline finding as `not fixed` must report a FAIL verdict for the check it blocks — the defect is present in the current content")
			}
			return errors.New("a validate session with P0/P1 findings must report at least one FAIL verdict")
		}
		if run.Gate == gaterun.GateValidate && run.TargetKind == gaterun.TargetKindUnit {
			for _, finding := range parsed.Findings {
				if finding.Severity == "P3" && !factAnchorRe.MatchString(finding.Detail) {
					return fmt.Errorf("validate P3 finding [%s] %s carries no non-empty fact_anchor detail line (framework/severity_policy.md §10/§11.3)", finding.Severity, finding.Text)
				}
			}
		}
		if run.Gate == gaterun.GateValidate && run.TargetKind == gaterun.TargetKindRule {
			for _, finding := range parsed.Findings {
				if finding.Severity == "P2" || finding.Severity == "P3" {
					return fmt.Errorf("rule validate grades findings P0/P1 only; P2/P3 adjudication belongs to unit validate")
				}
			}
		}
		for key, verdict := range parsed.Verdicts {
			covered := false
			for _, finding := range parsed.Findings {
				if (finding.Severity == "P0" || finding.Severity == "P1") && findingKeySet(finding)[key] {
					covered = true
				}
			}
			if !covered {
				covered = notFixed[key]
			}
			if (verdict == "FAIL") != covered {
				return fmt.Errorf("validate check %q verdict must match its own P0/P1 findings", key)
			}
		}
	case gaterun.SessionKindDesign, gaterun.SessionKindArchitecture:
		// The conclusion mapping is mechanical for its P0/P1 half: the
		// conclusion, the gate_findings entries, and the report's P0/P1
		// findings must agree (see framework/unit_verify_checklist.md
		// §Output Format). The P2/P3/none distinction stays
		// author-declared — it has no machine carrier.
		for key, verdict := range parsed.Verdicts {
			var findings []gaterun.Finding
			for _, finding := range parsed.Findings {
				if finding.SourceKey == key {
					findings = append(findings, finding)
				}
			}
			unacceptable := verdict == "unacceptable"
			blocking := blockingFindingCount(findings) > 0
			gateBlocking := gateFindingsDeclareBlocking(parsed.FileGateFindings[key])
			if unacceptable != blocking || unacceptable != gateBlocking {
				return fmt.Errorf("quality file %q conclusion, gate_findings, and its own P0/P1 findings must agree", key)
			}
		}
	case gaterun.SessionKindCross:
		return validateCrossSynthesis(absRoot, run, spec, parsed)
	}
	return nil
}

// expectedLogicalKeys lists a cross run's non-cross logical keys in sorted
// order. A rejected cross finding names them so the reviewer sees the accepted
// spellings — the run's report keys (validate check numbers; verify coverage
// keys such as item:<unit>:<item> or code:<file>) and relationship:<name> keys
// — instead of having to guess or read tooling source.
func expectedLogicalKeys(status map[string]bool) []string {
	keys := make([]string, 0, len(status))
	for key := range status {
		if key != gaterun.CrossKey {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys
}

func validateCrossSynthesis(absRoot string, run *gaterun.Run, spec *gaterun.SessionSpec, parsed *parsedReport) error {
	expectedStatus := map[string]bool{gaterun.CrossKey: true}
	for _, name := range run.Relationships {
		expectedStatus[gaterun.RelationshipKey(name)] = true
	}
	for _, ck := range run.Coverage {
		for _, key := range run.ReportKeys(ck) {
			expectedStatus[key] = true
		}
	}
	for _, key := range run.CarriedKeys {
		expectedStatus[key] = true
	}
	states, err := gaterun.LoadSessionStates(absRoot, run)
	if err != nil {
		return err
	}
	var inputFindings []gaterun.Finding
	for _, state := range states {
		if state.SessionID == gaterun.CrossKey || state.Status != gaterun.SessionAccepted || state.Result == nil {
			continue
		}
		inputFindings = append(inputFindings, resultFindings(state.Result)...)
	}
	for _, result := range run.CarriedResults {
		inputFindings = append(inputFindings, resultFindings(&result)...)
	}
	for _, deferred := range run.DeferredFindings {
		inputFindings = append(inputFindings, deferred.Finding)
	}
	// A `not fixed` baseline disposition is blocking material the final
	// synthesis never sees — the finding keeps its baseline grade and bypasses
	// re-disposition — but its check keys must still derive `fail`, or the
	// stored status map would claim pass over a defect the run just confirmed
	// present.
	baselineNotFixed := map[string]bool{}
	for _, state := range states {
		if state.SessionID == gaterun.CrossKey || state.Status != gaterun.SessionAccepted || state.Result == nil {
			continue
		}
		for _, disposition := range state.Result.BaselineDispositions {
			if disposition.Action != "not fixed" {
				continue
			}
			for _, finding := range run.BaselineFindings {
				if finding.ID != disposition.FindingID {
					continue
				}
				for _, key := range gaterun.BaselineFindingKeys(finding) {
					baselineNotFixed[key] = true
				}
			}
		}
	}

	retained, err := resolveCrossFindings(inputFindings, parsed.Findings, parsed.Dispositions)
	if err != nil {
		return err
	}
	for _, finding := range parsed.Findings {
		if len(findingKeySet(finding)) == 0 {
			return fmt.Errorf("new cross finding %q must name at least one affected non-cross logical key", finding.ID)
		}
	}
	retained, err = validateOwnerships(absRoot, run, spec, parsed, retained)
	if err != nil {
		return err
	}
	if err := validateCrossItemFindingLinks(run.Gate, parsed, retained); err != nil {
		return err
	}
	qualityKeys := map[string]bool{}
	for key := range expectedStatus {
		if run.Gate == gaterun.GateVerify && (strings.HasPrefix(key, "design:") || strings.HasPrefix(key, "architecture:")) {
			qualityKeys[key] = true
			conclusion, ok := parsed.QualityConclusions[key]
			if !ok {
				return fmt.Errorf("cross report is missing Quality conclusion for %q", key)
			}
			var findings []gaterun.Finding
			for _, finding := range retained {
				if findingKeySet(finding)[key] && gateDriving(finding, run.TargetName) {
					findings = append(findings, finding)
				}
			}
			if (conclusion == "unacceptable") != (blockingFindingCount(findings) > 0) {
				return fmt.Errorf("Quality conclusion for %q must agree with its finalized P0/P1 findings", key)
			}
		}
	}
	for key := range parsed.QualityConclusions {
		if !qualityKeys[key] {
			return fmt.Errorf("cross report declares unexpected Quality conclusion for %q", key)
		}
	}
	wantStatus := make(map[string]string, len(expectedStatus))
	for key := range expectedStatus {
		if key != gaterun.CrossKey {
			wantStatus[key] = "pass"
		}
	}
	for _, finding := range retained {
		for key := range findingKeySet(finding) {
			if !expectedStatus[key] || key == gaterun.CrossKey {
				return fmt.Errorf("retained finding %q affects invalid logical key %q; name one of the run's logical keys: %s", finding.ID, key, strings.Join(expectedLogicalKeys(expectedStatus), ", "))
			}
			if gateDriving(finding, run.TargetName) {
				wantStatus[key] = "fail"
			}
		}
	}
	for key := range baselineNotFixed {
		if expectedStatus[key] {
			wantStatus[key] = "fail"
		}
	}
	for name, verdict := range parsed.CrossItems {
		key := gaterun.RelationshipKey(name)
		if (verdict == "FAIL") != (wantStatus[key] == "fail") {
			return fmt.Errorf("relationship %q verdict must match its retained findings", name)
		}
	}

	crossVerdict := parsed.Verdicts[gaterun.CrossKey]
	wantCrossStatus := "pass"
	newIDs := map[string]bool{}
	for _, id := range parsed.CrossItemFindings {
		newIDs[id] = true
	}
	var canonicalCrossFindings []gaterun.Finding
	for _, finding := range retained {
		if newIDs[finding.ID] && gateDriving(finding, run.TargetName) {
			canonicalCrossFindings = append(canonicalCrossFindings, finding)
		}
	}
	blockingCross := blockingFindingCount(canonicalCrossFindings) > 0
	if crossVerdict == "FAIL" {
		wantCrossStatus = "fail"
		if !blockingCross {
			return errors.New("Cross-check FAIL requires at least one new P0/P1 cross finding owned by this unit or unassigned")
		}
	}
	if crossVerdict == "PASS" && blockingCross {
		return errors.New("Cross-check PASS contradicts a retained gate-driving P0/P1 cross finding")
	}

	// The effective-status map is tool-derived closure over the retained
	// finding set: the session authors dispositions, new findings,
	// relationship results and quality conclusions, and the tooling computes
	// every status from them. The derived map is stored with the accepted
	// result, so gate-finalize consumes exactly what was validated here and
	// an executor-authored status can never reach the cache.
	derived := make(map[string]string, len(wantStatus)+1)
	for key, status := range wantStatus {
		derived[key] = status
	}
	derived[gaterun.CrossKey] = wantCrossStatus
	parsed.EffectiveStatus = derived

	return nil
}

func validateCrossItemFindingLinks(gate string, parsed *parsedReport, retained []gaterun.Finding) error {
	newIDs := make(map[string]bool, len(parsed.Findings))
	for _, finding := range parsed.Findings {
		newIDs[finding.ID] = true
	}
	retainedNew := make(map[string]gaterun.Finding)
	linked := map[string]bool{}
	for _, disposition := range parsed.Dispositions {
		if disposition.Action == "merged" {
			linked[disposition.TargetID] = true
		}
	}
	for _, finding := range retained {
		if newIDs[finding.ID] {
			retainedNew[finding.ID] = finding
		}
	}
	for item, id := range parsed.CrossItemFindings {
		if !newIDs[id] {
			return fmt.Errorf("Cross item %q refers to %q, which is not a finding created by this cross report", item, id)
		}
		finding, ok := retainedNew[id]
		if !ok {
			return fmt.Errorf("Cross item %q refers to cross finding %q, which is not retained", item, id)
		}
		if !findingKeySet(finding)[gaterun.RelationshipKey(item)] {
			return fmt.Errorf("Cross item %q finding must affect %s", item, gaterun.RelationshipKey(item))
		}
		linked[id] = true
		if gate == gaterun.GateValidate && finding.Severity != "P0" && finding.Severity != "P1" {
			return fmt.Errorf("validate Cross item %q refers to %s finding %q; validate findings must be P0 or P1", item, finding.Severity, id)
		}
	}
	for id := range newIDs {
		if !linked[id] {
			return fmt.Errorf("new synthesis finding %q must explain a failed assigned relationship; local checks must not be repeated", id)
		}
	}
	return nil
}

// validateOwnerships applies the final synthesis's ownership records to the
// terminal retained findings. Quality-lens findings whose recorded ownership
// belongs to another unit are the deferrable class. Each record must
// cite evidence inside the cross session's read refs, covered by a `cross`
// dependency-scope declaration, and name a unit that exists in the repository
// — a deferral to a nonexistent unit would route the finding nowhere, so it
// fails closed here.
func validateOwnerships(absRoot string, run *gaterun.Run, spec *gaterun.SessionSpec, parsed *parsedReport, findings []gaterun.Finding) ([]gaterun.Finding, error) {
	if len(parsed.Ownerships) > 0 && run.Gate != gaterun.GateVerify {
		return nil, fmt.Errorf("ownership records belong to unit verify — the %s gate has no ownership dimension", run.Gate)
	}
	canonical, err := applyOwnerships(findings, parsed.Ownerships)
	if err != nil {
		return nil, err
	}
	findingByID := make(map[string]gaterun.Finding, len(canonical))
	for _, finding := range canonical {
		findingByID[finding.ID] = finding
	}
	for _, ownership := range parsed.Ownerships {
		finding := findingByID[ownership.FindingID]
		keys := findingKeySet(finding)
		if len(keys) == 0 {
			return nil, fmt.Errorf("ownership record for finding %q has no coverage key", finding.ID)
		}
		if err := ownershipRoutingTarget(run, finding.ID, keys); err != nil {
			return nil, err
		}
		if !run.SessionAllowsDeclaration(absRoot, spec, ownership.EvidencePath) {
			return nil, fmt.Errorf("ownership record for finding %q cites %q outside session %q's read refs", ownership.FindingID, ownership.EvidencePath, spec.SessionID)
		}
		if err := specpaths.ValidateTargetName("unit", ownership.OwnerUnit); err != nil {
			return nil, fmt.Errorf("ownership record for finding %q: %w", ownership.FindingID, err)
		}
		if specpaths.ResolveUnitFile(absRoot, ownership.OwnerUnit) == "" {
			return nil, fmt.Errorf("ownership record for finding %q names unit %q, which exists in no layer — a deferral must route to a real unit", ownership.FindingID, ownership.OwnerUnit)
		}
	}
	return canonical, nil
}

// ownershipKeyScope is the shared explanation for findings whose keys cannot
// be deferred: only quality-lens findings are routable.
const ownershipKeyScope = "ownership records are quality-lens-only"

// ownershipRoutingTarget classifies a finding's logical keys for ownership
// routing. A quality finding — every key a quality-lens key — is deferrable;
// any other key (an item or relationship key) is not.
func ownershipRoutingTarget(run *gaterun.Run, findingID string, keys map[string]bool) error {
	for key := range keys {
		if run.LensForReportKey(key) != gaterun.LensQuality {
			return fmt.Errorf("%s — finding %q affects non-quality key %q", ownershipKeyScope, findingID, key)
		}
	}
	return nil
}

func verdictCount(verdicts map[string]string, token string) int {
	count := 0
	for _, verdict := range verdicts {
		if verdict == token {
			count++
		}
	}
	return count
}

func blockingFindingCount(findings []gaterun.Finding) int {
	count := 0
	for _, finding := range findings {
		if finding.Severity == "P0" || finding.Severity == "P1" {
			count++
		}
	}
	return count
}

func sessionResult(spec *gaterun.SessionSpec, parsed *parsedReport, digest string) *gaterun.SessionResult {
	return &gaterun.SessionResult{
		SessionID:               spec.SessionID,
		Kind:                    spec.Kind,
		Verdicts:                parsed.Verdicts,
		Findings:                parsed.Findings,
		Observations:            parsed.Observations,
		ObservationDispositions: parsed.ObservationDispositions,
		EffectiveStatus:         parsed.EffectiveStatus,
		QualityConclusions:      parsed.QualityConclusions,
		Dispositions:            parsed.Dispositions,
		BaselineDispositions:    parsed.BaselineDispositions,
		Ownerships:              parsed.Ownerships,
		Analysis:                parsed.Analysis,
		SpecBasis:               parsed.SpecBasis,
		CodeBasis:               parsed.CodeBasis,
		RelationshipConsumed:    parsed.RelationshipConsumed,
		Rows:                    parsed.Rows,
		ReportDigest:            digest,
	}
}

// consumedResultDigests records the accepted dependency result digests a
// session consumes: the final synthesis binds every accepted non-final
// session's digest plus the carried results.
func consumedResultDigests(absRoot string, run *gaterun.Run, spec *gaterun.SessionSpec, states []*gaterun.SessionState) map[string]string {
	if spec.Kind != gaterun.SessionKindCross {
		out := map[string]string{}
		for _, dep := range spec.DependsOn {
			state, err := gaterun.LoadSessionState(absRoot, run, dep)
			if err == nil && state.Result != nil {
				out[dep] = state.Result.ReportDigest
			}
		}
		return out
	}
	out := map[string]string{}
	for _, dep := range spec.DependsOn {
		depState, err := gaterun.LoadSessionState(absRoot, run, dep)
		if err != nil || depState.Status == gaterun.SessionNotRequired || depState.Result == nil {
			continue
		}
		out[dep] = depState.Result.ReportDigest
	}
	for _, state := range states {
		if state.SessionID == gaterun.CrossKey || state.Status != gaterun.SessionAccepted || state.Result == nil {
			continue
		}
		out[state.SessionID] = state.Result.ReportDigest
	}
	for i := range run.CarriedResults {
		out[run.CarriedResults[i].SessionID] = run.CarriedResults[i].ReportDigest
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// reportDigest is the normalized-text sha256 of a session report.
func reportDigest(report string) string {
	sum := sha256.Sum256([]byte(specpaths.NormalizeText(report)))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func writeGateSubmitUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  specflowctl gate-submit --run RUN_ID --session SESSION_ID --keys K1,K2 --report PATH [--repo-root PATH]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Records one reviewer session's report after mechanical validation: the run is")
	fmt.Fprintln(w, "open, the assigned keys belong to the run's coverage set and")
	fmt.Fprintln(w, "are not already covered by an accepted session, the session id matches the keys,")
	fmt.Fprintln(w, "its dependencies are resolved, and the report is structurally complete — every")
	fmt.Fprintln(w, "assigned check key has exactly one verdict line with an allowed token and")
	fmt.Fprintln(w, "evidence basis, and gate-specific required fields are present. Reports carry")
	fmt.Fprintln(w, "no dependency declarations: the tooling records the run's whole input surface")
	fmt.Fprintln(w, "as the cache evidence.")
	fmt.Fprintln(w, "The optional final synthesis is submitted with --session cross --keys cross; it")
	fmt.Fprintln(w, "must dispose every input finding, publish every effective logical status, and map")
	fmt.Fprintln(w, "each new cross finding to the logical keys it makes fail. A valid report is")
	fmt.Fprintln(w, "recorded as accepted (terminal); an invalid one as rejected with the reason — it")
	fmt.Fprintln(w, "can be re-submitted, and every attempt is kept.")
	fmt.Fprintln(w, "See framework/verification_scope.md §Coverage model.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Flags:")
	fmt.Fprintln(w, "  --run RUN_ID     gate run id printed by gate-plan (required)")
	fmt.Fprintln(w, "  --session ID     session id printed by gate-mission (required)")
	fmt.Fprintln(w, "  --keys K1,K2     the coverage keys assigned to this session (required)")
	fmt.Fprintln(w, "  --report PATH    file holding the session report (required)")
	fmt.Fprintln(w, "  --repo-root PATH Repository root path (default: .)")
}

func validateReviewDependencies(root string, run *gaterun.Run, spec *gaterun.SessionSpec, parsed *parsedReport) error {
	if run.Gate != gaterun.GateVerify {
		return nil
	}
	if spec.Kind == gaterun.SessionKindDesign {
		observations := map[string]gaterun.Finding{}
		for _, f := range parsed.Observations {
			observations[f.ID] = f
		}
		for _, key := range spec.CheckKeys {
			ck := run.CoverageByKey(key)
			if ck == nil || ck.Kind != gaterun.SessionKindDesign {
				continue
			}
			publicKey := gaterun.DesignPublicKey(*ck)
			if stringInList(spec.CheckKeys, publicKey) {
				// Co-batched: this report's own code block supplied the
				// facts. Re-attribute its observations to this design key so
				// a retained observation becomes this unit's own finding
				// rather than the code key's.
				for id, f := range observations {
					if f.SourceKey == publicKey {
						f.SourceKey = key
						observations[id] = f
					}
				}
				continue
			}
			result, err := gaterun.PublicResultForDesignKey(root, run, *ck)
			if err != nil {
				return err
			}
			for _, f := range result.Observations {
				f.SourceKey = key
				observations[f.ID] = f
			}
		}
		// A public observation owns its finding block: the block is published
		// in the code block (or in the carried public record), and the design
		// block records the observation once through its disposition. Snapshot
		// this report's design findings before the retain path appends to them,
		// so a finding that restates an observation is rejected here instead of
		// being stored as a second copy of the same defect and left for
		// synthesis to merge (issue #112).
		designFindings := append([]gaterun.Finding(nil), parsed.Findings...)
		seen := map[string]bool{}
		for _, d := range parsed.ObservationDispositions {
			f, ok := observations[d.FindingID]
			if !ok || seen[d.FindingID] || strings.TrimSpace(d.Reason) == "" {
				return fmt.Errorf("invalid or duplicate public observation disposition %s", d.FindingID)
			}
			seen[d.FindingID] = true
			for _, existing := range designFindings {
				if existing.SourceKey == f.SourceKey && findingStatement(existing.Text) == findingStatement(f.Text) {
					return fmt.Errorf("design finding %s restates public observation %s — a design block disposes a public observation and never re-authors its finding block; keep that finding block in the block that published the observation and put only new design findings in the design block", existing.ID, d.FindingID)
				}
			}
			if d.Action == "retained" {
				// A retained observation is a new finding for this unit.
				// Continue the report-order counter so its id never reuses
				// the code block's observation numbers or this session's own
				// finding numbers.
				parsed.FindingNumber++
				f.ID = fmt.Sprintf("%s/%s/F%d", run.RunID, spec.SessionID, parsed.FindingNumber)
				f.Detail += "\nPublic observation: " + d.FindingID + "\nUnit design reason: " + d.Reason
				parsed.Findings = append(parsed.Findings, f)
			}
		}
		if len(seen) != len(observations) {
			return fmt.Errorf("design report must dispose every public observation with unit-specific evidence")
		}
	}
	return nil
}
