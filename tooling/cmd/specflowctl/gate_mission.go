package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/gaterun"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/judgments"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specflowlayout"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validatekeys"
)

// runGateMission materializes the reviewer mission for a computed coverage key
// batch. The reviewer is read-only on repository content; its only writes are
// its own report at the mission's Report path and the mission's single
// gate-submit command. Public missions claim their fixed batch under the
// repository lock; mission generation never persists an accepted session. With
// --final it builds the optional final cross synthesis instead.
func runGateMission(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("gate-mission", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repoRootPtr := fs.String("repo-root", ".", "repository root")
	runIDPtr := fs.String("run", "", "gate run id printed by gate-plan")
	keysPtr := fs.String("keys", "", "CSV record of coverage keys assigned to this session")
	finalPtr := fs.Bool("final", false, "build the final cross synthesis mission instead of a coverage batch")
	formatPtr := fs.String("format", "prompt", "output format: prompt | json")
	outPtr := fs.String("out", "", "write the mission to this file instead of stdout (a path outside the repository, or under meta/gate_runs/<run>/)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	runID := strings.TrimSpace(*runIDPtr)
	if runID == "" {
		return errors.New("--run is required")
	}
	if *formatPtr != "prompt" && *formatPtr != "json" {
		return fmt.Errorf("invalid --format %q: must be prompt or json", *formatPtr)
	}
	if *finalPtr && strings.TrimSpace(*keysPtr) != "" {
		return errors.New("--final and --keys are mutually exclusive")
	}
	absRoot := mustAbs(*repoRootPtr)
	run, err := gaterun.Load(absRoot, runID)
	if err != nil {
		return err
	}
	if run.Status != gaterun.StatusOpen {
		return fmt.Errorf("gate run %s is %s — only an open run can materialize a mission; plan a new run", run.RunID, run.Status)
	}
	keys := []string{gaterun.CrossKey}
	if !*finalPtr {
		keys, err = parseGateList(*keysPtr)
		if err != nil {
			return fmt.Errorf("--keys: %w", err)
		}
		if len(keys) == 0 {
			return errors.New("--keys is required (or use --final)")
		}
	}
	// Validate the scratch path before any state change: a rejected path must
	// not leave a mission marker behind.
	out := strings.TrimSpace(*outPtr)
	var absOut string
	if out != "" {
		absOut = mustAbs(out)
		if err := validateMissionOutPath(absRoot, run.RunID, absOut); err != nil {
			return err
		}
	}
	var buf bytes.Buffer
	var sessionID string
	if err := gaterun.WithMutation(absRoot, func() error {
		current, err := gaterun.Load(absRoot, runID)
		if err != nil {
			return err
		}
		if current.Status != gaterun.StatusOpen {
			return fmt.Errorf("gate run %s is %s", runID, current.Status)
		}
		spec, err := gaterun.BuildSessionSpec(absRoot, current, keys)
		if err != nil {
			return err
		}
		// The mission and the submit side enforce the same coverage facts from
		// the same CoverageProgress source, so a mission can never claim a
		// readiness its run does not have: a coverage batch refuses already
		// accepted keys, and the final synthesis refuses an uncovered run.
		states, err := gaterun.LoadSessionStates(absRoot, current)
		if err != nil {
			return err
		}
		covered, uncovered, err := gaterun.CoverageProgress(current, states)
		if err != nil {
			return err
		}
		if spec.Kind == gaterun.SessionKindCross {
			if len(uncovered) > 0 {
				return fmt.Errorf("final synthesis is not ready — %d coverage key(s) are still uncovered; complete and accept the dependency sessions first", len(uncovered))
			}
		} else {
			for _, key := range keys {
				if owner, ok := covered[key]; ok {
					return fmt.Errorf("coverage key %q is already covered by accepted session %q — its judgment is terminal", key, owner)
				}
			}
		}
		state, err := gaterun.LoadSessionState(absRoot, current, gaterun.SessionID(keys))
		if err != nil {
			return err
		}
		if gaterun.InputRejected(state) {
			return fmt.Errorf("session %q was rejected for an input/run-state failure and cannot be re-missioned — the coordinator must replan the run with `specflowctl gate-plan --replace-open`", spec.SessionID)
		}
		switch state.Status {
		case gaterun.SessionAccepted, gaterun.SessionOverCapacity, gaterun.SessionNotRequired:
			return fmt.Errorf("session %q is %s — only a pending or rejected session can receive a mission", spec.SessionID, state.Status)
		}
		// Assemble and render the complete mission before the marker exists.
		// The marker is the commit point: every fallible preparation step and
		// the scratch-file write must succeed first, so a rejected mission
		// command leaves the run unmissioned.
		mission, err := buildGateMission(absRoot, current, spec, state)
		if err != nil {
			return err
		}
		if *formatPtr == "json" {
			if err := writeGateJSON(&buf, mission); err != nil {
				return err
			}
		} else {
			writeGatePrompt(&buf, mission)
		}
		// Claim public tasks only once the mission is buildable; a claim is not
		// a mission, and a later plan can reclaim it if the marker is not
		// written.
		if err := gaterun.ClaimShared(absRoot, current, keys); err != nil {
			return err
		}
		// A mission file keeps the mission text out of the coordinator's context:
		// the coordinator passes the reviewer the path, and the reviewer reads
		// the file in full (framework/verification_scope.md §Coverage Model).
		if out != "" {
			if err := os.WriteFile(absOut, buf.Bytes(), 0o644); err != nil {
				return fmt.Errorf("write mission file: %w", err)
			}
		}
		state.SessionID = gaterun.SessionID(keys)
		state.Keys = append([]string(nil), keys...)
		if state.Status == "" {
			state.Status = gaterun.SessionPending
		}
		state.MissionedAt = time.Now().UTC().Format("2006-01-02T15:04:05Z")
		if err := gaterun.SaveSessionState(absRoot, current, state); err != nil {
			return err
		}
		sessionID = spec.SessionID
		return nil
	}); err != nil {
		return err
	}
	if out != "" {
		fmt.Fprintf(stdout, "mission written: %s (%d bytes, session %s)\n", absOut, buf.Len(), sessionID)
		return nil
	}
	_, err = stdout.Write(buf.Bytes())
	return err
}

// validateMissionOutPath enforces the mission scratch-file location rule
// (framework/verification_scope.md §Coverage Model): a mission file must not be
// repository content, so it lives either outside the repository or inside the
// run's own state directory meta/gate_runs/<run_id>/, which the orphan sweep
// removes with the run.
func validateMissionOutPath(repoRoot, runID, absOut string) error {
	repoAbs := mustAbs(repoRoot)
	rel, err := filepath.Rel(repoAbs, absOut)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil // outside the repository — allowed
	}
	relSlash := filepath.ToSlash(rel)
	want := "meta/gate_runs/" + runID
	if relSlash == want || strings.HasPrefix(relSlash, want+"/") {
		return nil
	}
	return fmt.Errorf("--out inside the repository must stay under the run's own state directory %s/ — a mission file must not be repository content: %s", want, relSlash)
}

// deferredFindingsForSession selects the pending deferrals a session executor
// must see: the final cross session receives every pending deferral (its
// synthesis disposes them all); a file session receives the deferrals whose
// affected keys name the file it reviews.
func deferredFindingsForSession(run *gaterun.Run, spec *gaterun.SessionSpec) []gaterun.DeferredFinding {
	if len(run.DeferredFindings) == 0 {
		return nil
	}
	switch spec.Kind {
	case gaterun.SessionKindCross:
		return run.DeferredFindings
	case gaterun.SessionKindDesign:
		var out []gaterun.DeferredFinding
		for _, deferred := range run.DeferredFindings {
			if deferredCoversKeys(deferred, spec.CheckKeys) {
				out = append(out, deferred)
			}
		}
		return out
	default:
		return nil
	}
}

// deferredCoversKeys reports whether a deferred finding affects one of the
// session's keys.
func deferredCoversKeys(deferred gaterun.DeferredFinding, keys []string) bool {
	for _, key := range keys {
		if key == deferred.Finding.SourceKey {
			return true
		}
		for _, affected := range deferred.Finding.AffectedKeys {
			if affected == key {
				return true
			}
		}
	}
	return false
}

func indentSessionContext(value, prefix string) string {
	value = strings.TrimRight(strings.ReplaceAll(value, "\r\n", "\n"), "\n")
	if value == "" {
		return prefix
	}
	return prefix + strings.ReplaceAll(value, "\n", "\n"+prefix)
}

// missionDependency is one compact judgment record in a session mission: the
// consumer-scoped projection of an accepted session result (dependency
// results) or of a carried baseline judgment (carried results). It carries the
// verdicts, findings with their stored details, and analysis fields the
// consuming session judges over — never the verbatim accepted report, which
// stays in run state and is assembled into the published cache body. Only the
// design consumer also receives the public observations it must dispose; every
// other consumer, including the final cross synthesis, receives judgments only.
type missionDependency struct {
	SessionID       string            `json:"session_id"`
	Kind            string            `json:"kind,omitempty"`
	Status          string            `json:"status"`
	Digest          string            `json:"digest,omitempty"`
	Verdicts        map[string]string `json:"verdicts,omitempty"`
	Findings        []gaterun.Finding `json:"findings,omitempty"`
	Observations    []gaterun.Finding `json:"observations,omitempty"`
	Analysis        map[string]string `json:"analysis,omitempty"`
	EffectiveStatus map[string]string `json:"effective_status,omitempty"`
}

type missionTerm struct {
	Term       string `json:"term"`
	Definition string `json:"definition"`
	Source     string `json:"source"`
}

type missionReadInput struct {
	Ref      string `json:"ref"`
	Resolved string `json:"resolved,omitempty"`
}

type missionSession struct {
	SessionID         string             `json:"session_id"`
	Kind              string             `json:"kind"`
	Mission           string             `json:"mission"`
	LastRejection     string             `json:"last_rejection,omitempty"`
	LastRejectionKind string             `json:"last_rejection_kind,omitempty"`
	ReportPath        string             `json:"report_path"`
	CheckKeys         []string           `json:"check_keys"`
	Relationships     []string           `json:"relationships"`
	ReadRefs          []string           `json:"read_refs"`
	ReadInputs        []missionReadInput `json:"read_inputs"`
	DependsOn         []string           `json:"depends_on"`
	Context           []string           `json:"context,omitempty"`
	ClauseKeys        []string           `json:"clause_keys,omitempty"`
	// ScanRows is the unit-scan session's assigned checklist row set and
	// ScanRowScoped marks a row-scoped delta/repair report shape. Other
	// session kinds leave both empty.

	ScanRows      []string `json:"scan_rows,omitempty"`
	ScanRowScoped bool     `json:"scan_row_scoped,omitempty"`
	// ValidateObjects is the per-object judgment batch for a unit validate
	// check session. Each key is one object this session judges; the
	// report carries the check verdict and findings, not a per-object table.
	ValidateObjects  []validatekeys.Key        `json:"validate_objects,omitempty"`
	Dependencies     []missionDependency       `json:"dependency_results"`
	CarriedResults   []missionDependency       `json:"carried_results"`
	DeferredFindings []gaterun.DeferredFinding `json:"deferred_findings"`
	// BaselineFindings are the failure record's findings this session must
	// dispose (unit validate recovery runs only).
	BaselineFindings []gaterun.Finding `json:"baseline_findings,omitempty"`
	ProtocolRef      string            `json:"protocol_ref"`
	ProtocolScope    string            `json:"protocol_scope"`
	ProtocolInline   []protocolChunk   `json:"protocol_inline"`
	// SharedStandard names the deployed protocol documents that make up the
	// rest of the session's judging standard. The inlined sections are the
	// session-specific part; a reviewer reads the shared documents when an
	// inlined rule refers to text it does not reproduce.
	SharedStandard []string           `json:"shared_standard,omitempty"`
	ReportContract gateReportContract `json:"report_contract"`
}

type gateMission struct {
	SchemaVersion int              `json:"schema_version"`
	RunID         string           `json:"run_id"`
	Gate          string           `json:"gate"`
	TargetKind    string           `json:"target_kind"`
	TargetName    string           `json:"target_name"`
	Target        string           `json:"target"`
	Mode          string           `json:"mode"`
	SpecSource    string           `json:"spec_source"`
	Sessions      []missionSession `json:"sessions"`
	Constraints   []string         `json:"constraints"`
	Glossary      []missionTerm    `json:"glossary"`
	FailurePath   string           `json:"failure_path"`
	Submission    string           `json:"submission_command"`
}

func missionReportPath(runID, sessionID string) string {
	sum := sha256.Sum256([]byte(sessionID))
	return filepath.ToSlash(filepath.Join("meta", "gate_runs", runID, "reports", hex.EncodeToString(sum[:])+".md"))
}

func buildGateMission(root string, run *gaterun.Run, spec *gaterun.SessionSpec, state *gaterun.SessionState) (gateMission, error) {
	if len(run.RequiredFiles) == 0 {
		return gateMission{}, fmt.Errorf("gate run %s has no spec source", run.RunID)
	}
	layout, err := specflowlayout.Resolve(root)
	if err != nil {
		return gateMission{}, err
	}
	protocol := ""
	switch {
	case spec.Kind == gaterun.SessionKindCross:
		// These sessions do not judge by the gate checklist: their judging
		// standard lives in verification_scope.md (the final synthesis also
		// judges severity_policy.md, named per inlined section below).
		protocol = "verification_scope.md"
	case run.Gate == gaterun.GateValidate && run.TargetKind == gaterun.TargetKindRule:
		protocol = "rule_validate_checklist.md"
	case run.Gate == gaterun.GateValidate:
		protocol = "unit_validate_checklist.md"
	case run.Gate == gaterun.GateVerify:
		protocol = "unit_verify_checklist.md"
	default:
		return gateMission{}, fmt.Errorf("unsupported gate %q", run.Gate)
	}
	var sessionObjects []validatekeys.Key
	if spec.Kind == gaterun.SessionKindChecks || run.IsPartial() {
		sessionObjects = append([]validatekeys.Key{}, spec.ValidateObjects...)
	}
	session := missionSession{
		SessionID: spec.SessionID, Kind: spec.Kind, Mission: missionTextFor(spec.Kind),
		ReportPath:       missionReportPath(run.RunID, spec.SessionID),
		CheckKeys:        append([]string{}, spec.CheckKeys...),
		Relationships:    append([]string{}, spec.Relationships...),
		ReadRefs:         append([]string{}, spec.ReadRefs...),
		ReadInputs:       missionInputs(root, run, spec),
		DependsOn:        append([]string{}, spec.DependsOn...),
		Context:          append([]string{}, spec.Context...),
		ScanRows:         append([]string{}, spec.ScanRows...),
		ScanRowScoped:    spec.ScanRowScoped,
		ValidateObjects:  sessionObjects,
		Dependencies:     []missionDependency{},
		CarriedResults:   []missionDependency{},
		DeferredFindings: append([]gaterun.DeferredFinding{}, deferredFindingsForSession(run, spec)...),
		BaselineFindings: gaterun.BaselineFindingsForSession(run, spec),
		ProtocolRef:      specflowlayout.Relative(layout.FrameworkRoot, protocol),
		ProtocolScope:    protocolScopeFor(spec.Kind, spec.CheckKeys),
		ReportContract:   reportContractFor(run, spec),
	}
	if run.JudgesClauses(spec) {
		session.ClauseKeys = run.ClauseKeys()
	}
	if err := os.MkdirAll(filepath.Dir(filepath.Join(root, filepath.FromSlash(session.ReportPath))), 0755); err != nil {
		return gateMission{}, fmt.Errorf("create mission report directory: %w", err)
	}
	// The mission inlines the session-specific protocol sections from the
	// deployed framework documents. Extraction is fail-closed — a section the
	// documents no longer provide aborts the mission instead of degrading it
	// back to a document pointer.
	sections, err := protocolSectionsFor(run.Gate, run.TargetKind, spec.Kind, spec.CheckKeys)
	if err != nil {
		return gateMission{}, err
	}
	session.ProtocolInline, err = inlineProtocol(root, layout.FrameworkRoot, sections)
	if err != nil {
		return gateMission{}, err
	}
	// The standard is split in two: the session-specific sections are inlined
	// above, and the shared judging documents are named so the reviewer can
	// read the text an inlined rule refers to. The session-specific and shared
	// texts together are what the run's standard fingerprint binds. The final
	// synthesis judges by the documents its inlined sections come from, not by
	// the gate's local-check document set.
	if spec.Kind == gaterun.SessionKindCross {
		seen := map[string]bool{}
		for _, section := range sections {
			if seen[section.File] {
				continue
			}
			seen[section.File] = true
			session.SharedStandard = append(session.SharedStandard, specflowlayout.Relative(layout.FrameworkRoot, section.File))
		}
	} else {
		for _, name := range judgments.ProtocolDocuments(run.Gate, run.TargetKind) {
			session.SharedStandard = append(session.SharedStandard, specflowlayout.Relative(layout.FrameworkRoot, name))
		}
	}
	// The scope line advertises the layer resolution section when the session's
	// inlined standard carries it: the validate checklist inlines it, and a
	// session that judges by another document (the final synthesis) does not.
	// Deriving it from the inlined sections keeps the advertised scope aligned
	// with the text the reviewer actually receives.
	for _, section := range sections {
		if section.Heading == "Target-layer applicability" {
			session.ProtocolScope = "Target-layer applicability and " + session.ProtocolScope
			break
		}
	}
	if state.Status == gaterun.SessionRejected {
		if len(state.Attempts) == 0 || strings.TrimSpace(state.Attempts[len(state.Attempts)-1].RejectionReason) == "" {
			return gateMission{}, fmt.Errorf("rejected session %q has no rejection reason", spec.SessionID)
		}
		last := state.Attempts[len(state.Attempts)-1]
		session.LastRejection = last.RejectionReason
		session.LastRejectionKind = last.RejectionKind
	}
	framework := layout.FrameworkRoot
	glossary := []missionTerm{
		{"session", "one independently reviewed batch of coverage keys in a gate run", framework + "/verification_scope.md §Coverage model"},
		{"check_keys", "the checks this session must report, excluding carried checks", framework + "/verification_scope.md §Session record"},
		{"read_refs", "the exact evidence files this session may read", framework + "/verification_scope.md §Session record"},
		{"input surface", "every file a run records as evidence; each cache entry holds the whole-file hash and ordered chunk sequence", framework + "/validation_cache.md §Format"},
	}
	if spec.Kind == gaterun.SessionKindCross {
		glossary = append(glossary,
			missionTerm{"carried judgments", "baseline judgments preserved without re-execution in a delta or repair run", framework + "/verification_scope.md §Delta Runs"},
			missionTerm{"finding disposition", "cross decision to retain, suppress, merge, or evidence-backed regrade each input finding", framework + "/verification_scope.md §Session report contract"},
			missionTerm{"effective status", "cross result for every logical check and cross itself", framework + "/verification_scope.md §Session report contract"},
		)
		if len(crossItemsFor(run)) > 0 {
			glossary = append(glossary, missionTerm{"Cross item finding", "the new retained cross finding that explains one failed fixed cross item", framework + "/verification_scope.md §Session report contract"})
		}
	}
	if len(session.DeferredFindings) > 0 {
		glossary = append(glossary, missionTerm{"deferred finding", "a finding routed from another unit for this verify run to dispose (quality ownership)", framework + "/verification_scope.md §Deferred findings"})
	}
	if len(session.BaselineFindings) > 0 {
		glossary = append(glossary, missionTerm{"baseline finding", "a finding from the failure record this run recovers; dispose each one fixed, not fixed, or superseded", framework + "/verification_scope.md §Delta Runs → Failure recovery"})
	}
	if spec.Kind == gaterun.SessionKindCross {
		// The optional final synthesis consumes every accepted session's
		// compact judgment record, plus the carried baseline judgments below.
		// It disposes findings, not public observations: per-file facts belong
		// to the design sessions that consume them.
		states, serr := gaterun.LoadSessionStates(root, run)
		if serr != nil {
			return gateMission{}, serr
		}
		for _, dep := range states {
			if dep.Status != gaterun.SessionAccepted || dep.SessionID == gaterun.CrossKey || dep.Result == nil {
				continue
			}
			session.Dependencies = append(session.Dependencies, missionJudgmentFor(dep.SessionID, dep.Status, dep.Result))
		}
	}
	for _, dep := range spec.DependsOn {
		state, err := gaterun.LoadSessionState(root, run, dep)
		if err != nil {
			return gateMission{}, err
		}
		if state.Status != gaterun.SessionAccepted && state.Status != gaterun.SessionNotRequired {
			return gateMission{}, fmt.Errorf("session %q is not ready: dependency %q is %s", spec.SessionID, dep, state.Status)
		}
		if state.Status == gaterun.SessionAccepted && state.Result == nil {
			return gateMission{}, fmt.Errorf("dependency %q has no accepted result", dep)
		}
		if spec.Kind != gaterun.SessionKindDesign {
			entry := missionJudgmentFor(dep, state.Status, state.Result)
			session.Dependencies = append(session.Dependencies, entry)
		}
	}
	if spec.Kind == gaterun.SessionKindDesign {
		for _, key := range spec.CheckKeys {
			ck := run.CoverageByKey(key)
			if ck == nil || ck.Kind != gaterun.SessionKindDesign {
				continue
			}
			if stringInList(spec.CheckKeys, gaterun.DesignPublicKey(*ck)) {
				// Co-batched: the reviewer collects the public facts itself.
				continue
			}
			result, err := gaterun.PublicResultForDesignKey(root, run, *ck)
			if err != nil {
				return gateMission{}, err
			}
			if stringInList(run.CarriedKeys, result.SessionID) {
				session.CarriedResults = append(session.CarriedResults, missionPublicRecordFor(result.SessionID, "", &result))
			} else {
				session.Dependencies = append(session.Dependencies, missionPublicRecordFor(result.SessionID, gaterun.SessionAccepted, &result))
			}
		}
	}
	if spec.Kind == gaterun.SessionKindCross {
		for i := range run.CarriedResults {
			session.CarriedResults = append(session.CarriedResults, missionJudgmentFor(run.CarriedResults[i].SessionID, "", &run.CarriedResults[i]))
		}
	}
	constraints := []string{"independent reviewer session that is read-only on repository content, without the author's context", "the read surface is derived deterministically from the assigned keys; judge the same evidence regardless of execution order", "read files, search by pattern, and run read-only commands only (git queries and the framework inspection subcommands the checks instruct: specflowctl deps, specflowctl surfaces, specflowctl validate candidate, specflowctl validate promise-model, specflowctl lint)", "write only your report file at the mission's Report path and run the single submission command shown below; do not modify repository files, run other state-changing commands, or launch sub-agents", "submit your own report: if the submission is rejected for a report defect, correct the report and resubmit; an input/run-state rejection cannot be fixed from the report — return it to the coordinator for replanning; return the submission result (accepted or rejected) instead of leaving the report for the coordinator to submit", "if you cannot complete, return the incomplete-completion line to the coordinator without writing or submitting a report; only a complete report is submitted", "report evidence only from session read_refs; protocol text (inlined or read from the shared standard) is instruction, not evidence", "the main agent verifies the accepted state and does not re-litigate the verdicts"}
	// The over-capacity declaration is the recovery signal for a batch that can
	// be split. A single-key batch is atomic, so the mission does not offer the
	// escape and the session must carry its report (see
	// framework/verification_scope.md §Session capacity).
	if spec.Splittable() {
		constraints = append(constraints, "if this assigned batch exceeds what one session can carry, submit the single line `Session over capacity: <what exceeded>` instead of a partial report — the batch is then split into smaller batches, so never judge only part of it and never guess")
	}
	constraints = append(constraints, "In files: and Finding affects: lists, enclose any field containing a comma or double quote in double quotes and double each embedded double quote (CSV). Keep File: headers and row IDs literal.")
	if run.Gate == gaterun.GateVerify && (spec.Kind == gaterun.SessionKindItem || spec.Kind == gaterun.SessionKindUnit || spec.Kind == gaterun.SessionKindCode) {
		constraints = append(constraints, "if a required test, caller, callee, or dependency file is missing from read_refs, return `Verification could not complete — missing read ref: <repo-relative path>` to the coordinator without writing or submitting a report; do not judge from incomplete context")
	}
	if len(session.BaselineFindings) > 0 {
		disposition := "dispose every baseline finding listed below with a `Baseline finding:` line — `not fixed` means the defect is present in the current content, so the owning check reports FAIL and the finding stays blocking with its baseline grade"
		if run.IsPartial() {
			disposition += "; this partial run judges only the assigned keys, and every other conclusion carries from the baseline"
		} else {
			disposition += "; the full-scope review runs unchanged"
		}
		constraints = append(constraints, disposition)
	}
	schema := 3
	if run.Gate == gaterun.GateVerify {
		schema = 4
	}
	return gateMission{
		SchemaVersion: schema, RunID: run.RunID, Gate: run.Gate,
		TargetKind: run.TargetKind, TargetName: run.TargetName, Target: run.Target, Mode: run.Mode,
		SpecSource:  run.RequiredFiles[0],
		Sessions:    []missionSession{session},
		Constraints: constraints,
		Glossary:    glossary,
		FailurePath: failureLineFor(run.Gate),
		Submission:  fmt.Sprintf("%s gate-submit --run %s --session %s --keys %s --report %s", specflowlayout.Relative(layout.ToolingRoot, "bin/specflowctl"), run.RunID, gateShellArg(spec.SessionID), gateShellArg(gateList(spec.Keys)), session.ReportPath),
	}, nil
}

func writeGatePrompt(w io.Writer, mission gateMission) {
	p := mission.Sessions[0]
	fmt.Fprintf(w, "You are the independent reviewer for %s@%s (%s), session %s of run %s. You are read-only on repository content; the only writes allowed are your report at the Report path and the single submission command below.\n", mission.Gate, mission.TargetName, mission.Target, p.SessionID, mission.RunID)
	fmt.Fprintf(w, "Mission: %s Write the report to the Report path, then submit it yourself with the submission command; if it is rejected for a report defect, correct the report and resubmit; an input/run-state rejection cannot be fixed from the report — return it to the coordinator for replanning. Follow the report contract below.\n", p.Mission)
	fmt.Fprintf(w, "Why now: this session is ready in the %s run; every dependency is accepted or not required.\n", mission.Mode)
	if p.LastRejectionKind == gaterun.RejectionKindInput {
		fmt.Fprintf(w, "Previous submission was rejected for an input/run-state failure: %s. The reviewer cannot fix this from the report; the coordinator must replan the run before re-missioning this session.\n", p.LastRejection)
	} else if p.LastRejection != "" {
		fmt.Fprintf(w, "Previous submission was rejected: %s. Re-evaluate the session, correct the report, and resubmit it.\n", p.LastRejection)
	}

	fmt.Fprintf(w, "Run: %s\nGate: %s\nTarget kind: %s\nTarget name: %s\nTarget layer: %s\nSession: %s\nKind: %s\nChecks: %s\nMode: %s\nReport path: %s\n", mission.RunID, mission.Gate, mission.TargetKind, mission.TargetName, mission.Target, p.SessionID, p.Kind, displayGateList(p.CheckKeys), mission.Mode, p.ReportPath)
	fmt.Fprintf(w, "Spec source: %s\n", mission.SpecSource)
	if p.Kind == gaterun.SessionKindCross {
		fmt.Fprintf(w, "Assigned relationships: %s\n", strings.Join(p.Relationships, ", "))
	}
	sharedStandard := strings.Join(p.SharedStandard, ", ")
	if sharedStandard == "" {
		sharedStandard = p.ProtocolRef
	}
	fmt.Fprintf(w, "Protocol scope: %s. The protocol text below inlines this session's judging sections. The full judging standard is the deployed protocol documents: %s. Read those documents when an inlined rule refers to text it does not reproduce; protocol text is instruction, not evidence.\n", p.ProtocolScope, sharedStandard)
	for _, chunk := range p.ProtocolInline {
		fmt.Fprintf(w, "----- Inlined protocol from %s (%s) -----\n", chunk.Source, chunk.Heading)
		fmt.Fprintln(w, chunk.Content)
		fmt.Fprintf(w, "----- End inlined protocol from %s -----\n", chunk.Source)
	}
	fmt.Fprintln(w, "Read refs:")
	for _, input := range p.ReadInputs {
		fmt.Fprintf(w, "  - %s", input.Ref)
		if input.Resolved != "" && input.Resolved != input.Ref {
			fmt.Fprintf(w, " -> %s", input.Resolved)
		}
		fmt.Fprintln(w)
	}
	if len(p.ClauseKeys) > 0 {
		fmt.Fprintln(w, "Append one line per assigned clause: Clause: <rule/id> PASS|NA|FAIL <concrete evidence or exclusion reason>")
		if mission.Gate == gaterun.GateValidate {
			fmt.Fprintln(w, "For each assigned clause append at least one `Clause basis: <rule/id> = <anchor>` line naming the unit-spec region the judgment relied on: `item:<acceptance item id>`, a promise id, a `##` section heading or `###`/deeper narrative-block heading text, or `whole-unit` when the judgment (including an absence proof) covered the whole spec. Every anchor must resolve.")
		}
		for _, key := range p.ClauseKeys {
			fmt.Fprintf(w, "  - %s\n", key)
		}
	}
	if len(p.ValidateObjects) > 0 && mission.Mode == gaterun.ModeFull {
		ids := make([]string, 0, len(p.ValidateObjects))
		for _, object := range p.ValidateObjects {
			ids = append(ids, object.ID)
		}
		fmt.Fprintln(w, "Object IDs for optional failure attribution:", strings.Join(ids, ", "))
		fmt.Fprintln(w, "If a check fails and all failures can be attributed, append one Failed object: <id> line for each failed object.")
		fmt.Fprintln(w, "For each finding confined to specific assigned objects, also append `Finding objects: <finding_id> = <object_id>[,...]` so later repair re-runs only those objects.")
	}
	if len(p.ValidateObjects) > 0 && (mission.Mode == gaterun.ModeDelta || mission.Mode == gaterun.ModeRepair) {
		fmt.Fprintln(w, "Assigned objects for this delta/repair session (judge these; the rest of the group carries):")
		for _, object := range p.ValidateObjects {
			fmt.Fprintf(w, "  - %s (check %s)\n", object.ID, object.Check)
			fmt.Fprintf(w, "    reads: %s\n", strings.Join(object.Reads, ", "))
		}
		fmt.Fprintln(w, "When all failures can be attributed, append Failed object: <id> for every failed object of that check. Otherwise omit attribution for the entire check.")
		fmt.Fprintln(w, "For each finding confined to specific assigned objects, also append `Finding objects: <finding_id> = <object_id>[,...]` so later repair re-runs only those objects.")
	}
	if len(p.Context) > 0 {
		fmt.Fprintln(w, "Session context (plan-time facts; state these verbatim where the report contract requires):")
		for _, line := range p.Context {
			fmt.Fprintf(w, "  - %s\n", line)
		}
	}
	if len(p.Dependencies) > 0 {
		fmt.Fprintln(w, "Dependency judgments (accepted results this session consumes):")
		for _, dep := range p.Dependencies {
			writeMissionJudgment(w, dep)
		}
	}
	if len(p.CarriedResults) > 0 {
		fmt.Fprintln(w, "Carried judgments:")
		for _, result := range p.CarriedResults {
			writeMissionJudgment(w, result)
		}
	}
	if len(p.DeferredFindings) > 0 {
		fmt.Fprintln(w, "Pending deferred findings (dispose each in cross synthesis):")
		for _, entry := range p.DeferredFindings {
			data, _ := json.MarshalIndent(entry, "    ", "  ")
			fmt.Fprintf(w, "  - %s\n", data)
		}
	}
	if len(p.BaselineFindings) > 0 {
		fmt.Fprintln(w, "Baseline findings (from the failure record this run recovers; dispose each with a `Baseline finding:` line):")
		for _, finding := range p.BaselineFindings {
			fmt.Fprintf(w, "  - %s [%s] %s\n", finding.ID, finding.Severity, finding.Text)
			for _, line := range strings.Split(finding.Detail, "\n") {
				fmt.Fprintf(w, "      %s\n", line)
			}
		}
	}
	fmt.Fprintln(w, "Constraints:")
	for _, constraint := range mission.Constraints {
		fmt.Fprintf(w, "  - %s\n", constraint)
	}
	fmt.Fprintln(w, "Glossary:")
	for _, term := range mission.Glossary {
		fmt.Fprintf(w, "  - %s — %s (%s)\n", term.Term, term.Definition, term.Source)
	}
	fmt.Fprintln(w, "Required report lines and values:")
	for _, v := range p.ReportContract.Verdicts {
		fmt.Fprintf(w, "  - %s: %s; reason required for: %s\n", v.Line, strings.Join(v.Allowed, " | "), strings.Join(v.ReasonRequiredFor, ", "))
	}
	for _, rule := range p.ReportContract.Requirements {
		fmt.Fprintf(w, "  - %s (%s; count %d..%d", rule.ID, rule.When, rule.MinCount, rule.MaxCount)
		if rule.CountBasis != "" {
			fmt.Fprintf(w, " by %s", rule.CountBasis)
		}
		if len(rule.Allowed) > 0 {
			fmt.Fprintf(w, "; allowed %s", strings.Join(rule.Allowed, " | "))
		}
		fmt.Fprintf(w, "): %s\n", rule.Description)
	}
	fmt.Fprintln(w, "Report template (replace placeholders; include conditional lines only when applicable):")
	fmt.Fprintln(w, p.ReportContract.Template)
	fmt.Fprintf(w, "If you cannot complete: %s — return this line to the coordinator and do not write or submit a report; the coordinator resolves the blocker (for a missing read ref, with `specflowctl gate-extend`) and re-missions the session.\n", mission.FailurePath)
	fmt.Fprintln(w, "For a complete report, write it to the Report path, then submit it yourself with:")
	fmt.Fprintln(w, mission.Submission)
	fmt.Fprintln(w, "Return the submission result (accepted or rejected) and, on rejection, the correction you resubmitted. When you cannot complete, return the incomplete line above in place of a submission result. Do not return the report text for the coordinator to submit.")
}

// missionJudgmentFor projects an accepted session result into the compact
// judgment record a mission carries. A nil result (a not-required conditional
// dependency) yields the identity fields only. The verbatim accepted report is
// never part of the projection — a mission carries judgments, not the
// reviewers' narratives; evidence is read from the session's read refs. Public
// observations are excluded: only the design consumer disposes them.
func missionJudgmentFor(sessionID, status string, result *gaterun.SessionResult) missionDependency {
	return missionJudgment(sessionID, status, result, false)
}

// missionPublicRecordFor projects the public record a design session consumes:
// the same compact judgment record plus the observations that session must
// dispose. Findings still carry their own details, so the cross consumer loses
// no finding evidence when it receives judgments only.
func missionPublicRecordFor(sessionID, status string, result *gaterun.SessionResult) missionDependency {
	return missionJudgment(sessionID, status, result, true)
}

func missionJudgment(sessionID, status string, result *gaterun.SessionResult, observations bool) missionDependency {
	entry := missionDependency{SessionID: sessionID, Status: status}
	if result == nil {
		return entry
	}
	entry.Kind = result.Kind
	entry.Digest = result.ReportDigest
	entry.Verdicts = result.Verdicts
	entry.Findings = result.Findings
	if observations {
		entry.Observations = result.Observations
	}
	entry.Analysis = result.Analysis
	entry.EffectiveStatus = result.EffectiveStatus
	return entry
}

// writeMissionJudgment renders one compact judgment record: the session header
// line, its verdicts or effective statuses, analysis fields, and every finding
// with its stored detail block. Map keys are sorted so the mission text is
// deterministic for a given run state.
func writeMissionJudgment(w io.Writer, dep missionDependency) {
	header := dep.SessionID
	if dep.Status != "" {
		header += ": " + dep.Status
	}
	var meta []string
	if dep.Kind != "" {
		meta = append(meta, "kind "+dep.Kind)
	}
	if dep.Digest != "" {
		meta = append(meta, "digest "+dep.Digest)
	}
	if len(meta) > 0 {
		header += " (" + strings.Join(meta, ", ") + ")"
	}
	fmt.Fprintf(w, "  - %s\n", header)
	for _, f := range dep.Observations {
		fmt.Fprintf(w, "  Observation %s [%s]: %s\n%s\n", f.ID, f.Severity, f.Text, f.Detail)
	}
	if len(dep.Verdicts) > 0 {
		fmt.Fprintf(w, "    verdicts: %s\n", joinSortedPairs(dep.Verdicts))
	}
	if len(dep.EffectiveStatus) > 0 {
		fmt.Fprintf(w, "    effective status: %s\n", joinSortedPairs(dep.EffectiveStatus))
	}
	if len(dep.Analysis) > 0 {
		fmt.Fprintln(w, "    analysis:")
		for _, key := range sortedStringKeys(dep.Analysis) {
			fmt.Fprintf(w, "      %s: %s\n", key, dep.Analysis[key])
		}
	}
	if len(dep.Findings) > 0 {
		fmt.Fprintln(w, "    findings:")
		for _, finding := range dep.Findings {
			fmt.Fprintf(w, "      - %s [%s]:\n", finding.ID, finding.Severity)
			fmt.Fprintf(w, "%s\n", indentSessionContext(finding.Detail, "        "))
		}
	}
}

func sortedStringKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func joinSortedPairs(values map[string]string) string {
	keys := sortedStringKeys(values)
	pairs := make([]string, 0, len(keys))
	for _, key := range keys {
		pairs = append(pairs, key+"="+values[key])
	}
	return strings.Join(pairs, ", ")
}

func missionInputs(root string, run *gaterun.Run, spec *gaterun.SessionSpec) []missionReadInput {
	refs := make(map[string]missionReadInput)
	for _, ref := range run.Refs {
		refs[ref.Ref] = missionReadInput{Ref: ref.Ref, Resolved: ref.ResolvedPathAt(root)}
	}
	for _, surface := range run.Surfaces {
		for _, entry := range surface.Entries {
			refs[entry.Path] = missionReadInput{Ref: entry.Path, Resolved: entry.Path}
		}
	}
	out := make([]missionReadInput, 0, len(spec.ReadRefs))
	for _, name := range spec.ReadRefs {
		input, ok := refs[name]
		if !ok {
			input = missionReadInput{Ref: name}
		}
		out = append(out, input)
	}
	return out
}

func failureLineFor(gate string) string {
	switch gate {
	case gaterun.GateValidate:
		return "Validation could not complete — <reason>"
	default:
		return "Verification could not complete — <reason>"
	}
}

func missionTextFor(kind string) string {
	switch kind {
	case gaterun.SessionKindItem:
		return "Judge each acceptance item against the implementation: report its alignment verdict and evidence, and for a mismatch author the finding with its root cause, severity, and repair direction."
	case gaterun.SessionKindUnit:
		return "Scan the whole unit once: report the structural-declaration scan (Step 1) and Step 5 (implementation integrity and code design-surface surplus) with their declaration-class lines, and author a finding for every mismatch you retain. Do not repeat per-item judgments."
	case gaterun.SessionKindCode:
		return "Inspect whole-file public code facts without unit-private rationale."
	case gaterun.SessionKindArchitecture:
		return "Assess the whole unit architecture once (Dimension 8)."
	case gaterun.SessionKindDesign:
		return "Review the named implementation file against the unit spec and report its assessment and findings."
	case gaterun.SessionKindCross:
		return "Check only the assigned relationships using current source and accepted/carried judgments. Do not repeat local checks. Dispose existing findings — retain, suppress, merge, or regrade a finding downward with quoted evidence when its impact claim does not hold at the assigned grade (a P0 finding is never regraded) — and raise severity conservatively on retain or merge; the tooling derives the effective status map from your dispositions and findings. An empty relationship scope means finding disposition only."
	}
	return "Judge only the session's check keys and report evidence for each judgment."
}

func protocolScopeFor(kind string, keys []string) string {
	switch kind {
	case gaterun.SessionKindItem:
		return "Steps 2, 3, 4, 6, 7 for acceptance item(s) " + displayGateList(keys)
	case gaterun.SessionKindUnit:
		return "Steps 1 and 5 over the whole unit"
	case gaterun.SessionKindDesign:
		return "quality assessment of " + displayGateList(keys)
	case gaterun.SessionKindCross:
		return "cross synthesis"
	default:
		return "checks " + displayGateList(keys)
	}
}
