package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/gaterun"
)

// runGateStatus reports coverage-run progress. Without --run it lists every
// open run; with --run it reports one run's coverage progress, session states,
// attempts, latest rejection reasons, and the next action. It reads run state
// only and is the recovery point after an interrupted run. In the unscoped
// listing a run whose state cannot be read (a bound record that no longer
// resolves, a damaged session file) degrades to a stale entry so one
// poisoned run cannot hide the others; --run stays strict.
func runGateStatus(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("gate-status", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repoRootPtr := fs.String("repo-root", ".", "repository root")
	runIDPtr := fs.String("run", "", "gate run id (omit to list open runs)")
	gatePtr := fs.String("gate", "", "filter: gate name")
	unitPtr := fs.String("unit", "", "filter: unit name")
	ruleIDPtr := fs.String("rule", "", "filter: rule id")
	formatPtr := fs.String("format", "text", "output format: text | json")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *formatPtr != "text" && *formatPtr != "json" {
		return fmt.Errorf("invalid --format %q: must be text or json", *formatPtr)
	}

	absRoot := mustAbs(*repoRootPtr)
	runID := strings.TrimSpace(*runIDPtr)
	if runID != "" {
		run, err := gaterun.Load(absRoot, runID)
		if err != nil {
			return err
		}
		if *formatPtr == "json" {
			view, err := gateRunSnapshot(absRoot, run)
			if err != nil {
				return err
			}
			return writeGateJSON(stdout, view)
		}
		return writeRunStatus(stdout, absRoot, run)
	}

	gate := strings.TrimSpace(*gatePtr)
	unitName, err := requireTargetName("unit", *unitPtr)
	if err != nil {
		return err
	}
	ruleID, err := requireTargetName("rule", *ruleIDPtr)
	if err != nil {
		return err
	}
	if unitName != "" && ruleID != "" {
		return errors.New("--unit and --rule are mutually exclusive")
	}
	runs, err := gaterun.ListRuns(absRoot)
	if err != nil {
		return err
	}
	if *formatPtr == "json" {
		views := []gateRunView{}
		for _, run := range runs {
			if run.Status != gaterun.StatusOpen || (gate != "" && run.Gate != gate) || (unitName != "" && !(run.TargetKind == gaterun.TargetKindUnit && run.TargetName == unitName)) || (ruleID != "" && !(run.TargetKind == gaterun.TargetKindRule && run.TargetName == ruleID)) {
				continue
			}
			view, err := gateRunSnapshot(absRoot, run)
			if err != nil {
				views = append(views, staleRunView(run, err))
				continue
			}
			views = append(views, view)
		}
		return writeGateJSON(stdout, views)
	}
	var listed int
	for _, run := range runs {
		if run.Status != gaterun.StatusOpen {
			continue
		}
		if gate != "" && run.Gate != gate {
			continue
		}
		if unitName != "" && !(run.TargetKind == gaterun.TargetKindUnit && run.TargetName == unitName) {
			continue
		}
		if ruleID != "" && !(run.TargetKind == gaterun.TargetKindRule && run.TargetName == ruleID) {
			continue
		}
		states, err := gaterun.LoadSessionStates(absRoot, run)
		if err != nil {
			fmt.Fprintf(stdout, "stale run state: %s — %v\n", run.RunID, err)
			listed++
			continue
		}
		accepted, pending, rejected, overCapacity := sessionCounts(states)
		_, uncovered, err := gaterun.CoverageProgress(run, states)
		if err != nil {
			fmt.Fprintf(stdout, "stale run state: %s — %v\n", run.RunID, err)
			listed++
			continue
		}
		fmt.Fprintf(stdout, "%s · %s@%s · %s · mode %s · coverage %d/%d covered · %d session(s) (%d accepted, %d pending, %d rejected, %d over capacity) · created %s\n",
			run.RunID, run.Gate, run.TargetName, run.Target, run.Mode, len(run.Coverage)-len(uncovered), len(run.Coverage), len(states), accepted, pending, rejected, overCapacity, run.CreatedAt)
		listed++
	}
	if listed == 0 {
		fmt.Fprintln(stdout, "No open gate runs.")
	} else {
		fmt.Fprintln(stdout, "")
		fmt.Fprintln(stdout, "Run `specflowctl gate-status --run <run_id>` for coverage detail and the next action.")
	}
	return nil
}

// staleRunView degrades one unreadable open run to a stub entry instead of
// failing the whole unscoped listing: a run state whose bound records no
// longer resolve is audit debris, and the recovery point must stay able to
// see the runs that do work.
func staleRunView(run *gaterun.Run, err error) gateRunView {
	return gateRunView{
		SchemaVersion: 3, RunID: run.RunID, Gate: run.Gate,
		TargetKind: run.TargetKind, TargetName: run.TargetName, Target: run.Target,
		Mode: run.Mode, Status: run.Status,
		Coverage: []gateCoverageView{}, Sessions: []gateSessionView{}, UncoveredKeys: []string{},
		NextAction:        "none",
		ReviewerBatches:   [][]string{},
		SplitRequiredKeys: []string{},
		CarriedKeys:       []string{},
		Relationships:     []string{},
		DeferredFindings:  []gaterun.DeferredFinding{},
		Notices:           []string{"stale run state: " + err.Error()},
	}
}

// writeRunStatus prints one run's coverage detail and the next action.
func writeRunStatus(stdout io.Writer, absRoot string, run *gaterun.Run) error {
	states, err := gaterun.LoadSessionStates(absRoot, run)
	if err != nil {
		return err
	}
	covered, uncovered, err := gaterun.CoverageProgress(run, states)
	if err != nil {
		return err
	}
	accepted, pending, rejected, overCapacity := sessionCounts(states)
	fmt.Fprintf(stdout, "Run: %s · %s@%s · %s\n", run.RunID, run.Gate, run.TargetName, run.Target)
	fmt.Fprintf(stdout, "Mode: %s · status: %s · created: %s\n", run.Mode, run.Status, run.CreatedAt)
	fmt.Fprintf(stdout, "Input snapshot: %d ref(s), %d surface path(s), %d file(s)\n", len(run.Refs), len(run.Surfaces), run.EntryCount())
	if len(run.CarriedKeys) > 0 {
		fmt.Fprintf(stdout, "Carried over: %s\n", displayGateList(run.CarriedKeys))
	}
	fmt.Fprintf(stdout, "Relationships to check: %s\n", strings.Join(run.Relationships, ", "))
	for _, notice := range run.Notices {
		fmt.Fprintf(stdout, "Notice: %s\n", notice)
	}
	fmt.Fprintf(stdout, "Coverage: %d/%d covered\n", len(run.Coverage)-len(uncovered), len(run.Coverage))
	for _, ck := range run.Coverage {
		fmt.Fprintln(stdout, fmtCoverageRow(run, ck, covered[ck.Key]))
	}
	fmt.Fprintf(stdout, "Sessions (%d accepted, %d pending, %d rejected, %d over capacity):\n", accepted, pending, rejected, overCapacity)
	for _, state := range states {
		line := fmt.Sprintf("  %s | %s — keys: %s", state.Status, state.SessionID, displayGateList(state.Keys))
		if state.ImportedFrom != "" {
			line += " — imported from " + state.ImportedFrom
		}
		if state.MissionedAt != "" && state.Status != gaterun.SessionAccepted && state.Status != gaterun.SessionOverCapacity && state.Status != gaterun.SessionNotRequired {
			line += " — missioned at " + state.MissionedAt
		}
		if n := len(state.Attempts); n > 0 {
			last := state.Attempts[n-1]
			line += fmt.Sprintf(" — attempt %d %s", last.Attempt, last.Status)
			if last.RejectionReason != "" {
				line += " — last rejection: " + last.RejectionReason
			}
			if last.RejectionKind == gaterun.RejectionKindInput {
				line += " — input/run-state failure: the coordinator must replan"
			}
			if last.ResultDigest != "" {
				line += " — digest " + last.ResultDigest
			}
		}
		fmt.Fprintln(stdout, line)
	}
	if run.Status != gaterun.StatusOpen {
		if run.Status == gaterun.StatusInvalidated {
			fmt.Fprintln(stdout, "This run was invalidated by a targeted P0/P1 — plan a new run; this state is audit-only.")
		} else {
			fmt.Fprintln(stdout, "This run is consumed (finalized) — the report is audit-only.")
		}
		return nil
	}
	fmt.Fprintf(stdout, "Next: %s\n", gateNextStep(run, states, uncovered))
	return nil
}

// gateNextStep renders the next concrete action for an open run.
func gateNextStep(run *gaterun.Run, states []*gaterun.SessionState, uncovered []string) string {
	switch gateNextAction(run, states, uncovered) {
	case "replan":
		return fmt.Sprintf("replan the run — the last rejection was an input/run-state failure and the rejected session cannot be re-missioned; plan a new run from the current input surface with `specflowctl gate-plan` for %s@%s and `--replace-open`", run.Gate, run.TargetName)
	case "checkpoint":
		return "focused judgments saved. Other keys remain uncovered. Stop here and report the outstanding keys."
	case "execute":
		// One command per computed reviewer unit: a unit shares one lens, with
		// the verify quality code+design co-batch as the kind exception. Keys
		// whose assigned unit a session declared over capacity are not
		// re-missioned — printing that same unit again would re-create the
		// assignment the session refused — so they are named for a split
		// instead, and the remaining keys keep their computed unit. The hint
		// names only commands that run.
		batches, splitKeys := nextStepBatches(run, states, uncovered)
		hint := ""
		if len(batches) > 0 {
			commands := make([]string, 0, len(batches))
			for _, batch := range batches {
				commands = append(commands, fmt.Sprintf("`specflowctl gate-mission --run %s --keys %s --format prompt`", run.RunID, gateShellArg(gateList(batch))))
			}
			hint = fmt.Sprintf("batch these uncovered keys into sessions: %s (the commands of one lens and kind may be joined into a single session — joining never widens the read surface); each reviewer writes its report and submits it with the mission's `gate-submit` command, and the coordinator verifies the accepted state with `specflowctl gate-status --run %s`", strings.Join(commands, "; "), run.RunID)
		}
		if len(splitKeys) > 0 {
			split := fmt.Sprintf("split these keys into smaller sessions of the same lens and mission each — a session declared its assigned batch over capacity: %s", displayGateList(splitKeys))
			if hint != "" {
				return hint + " · " + split
			}
			return split
		}
		return hint
	case "synthesize":
		return fmt.Sprintf("relationships to check or findings to dispose — generate the final synthesis: `specflowctl gate-mission --run %s --final --format prompt`; the reviewer writes the report and submits it", run.RunID)
	case "none":
		return "none — this run is audit-only"
	}
	return fmt.Sprintf("all coverage keys are covered — `specflowctl gate-finalize --run %s`", run.RunID)
}

// nextStepBatches divides the uncovered coverage keys into the run's computed
// reviewer units and separates the keys whose assigned unit a session already
// declared over capacity. The units are joined, not obeyed — the coordinator
// joins the units of one lens and kind into a session — and the refused keys
// must be split into smaller sessions of the same lens rather than
// re-missioned as their unit. The text next-step hint and the JSON status both
// expose this one computation, so neither format names a batch the tool rejects
// for mixing report kinds or lenses. The returned slices are never nil, so an
// empty result serializes as `[]`.
func nextStepBatches(run *gaterun.Run, states []*gaterun.SessionState, uncovered []string) (batches [][]string, splitKeys []string) {
	uncovered = focusedUncovered(run, uncovered)
	splitKeys = overCapacityKeys(run, states, uncovered)
	if splitKeys == nil {
		splitKeys = []string{}
	}
	refused := make(map[string]bool, len(splitKeys))
	for _, key := range splitKeys {
		refused[key] = true
	}
	// An input-rejected session's keys require the coordinator to replan the
	// run; they are never offered to gate-mission again.
	for _, state := range states {
		if !gaterun.InputRejected(state) {
			continue
		}
		for _, key := range state.Keys {
			refused[key] = true
		}
	}
	remaining := make([]string, 0, len(uncovered))
	for _, key := range uncovered {
		if !refused[key] {
			remaining = append(remaining, key)
		}
	}
	batches = gaterun.PartitionBatches(run, remaining)
	if batches == nil {
		batches = [][]string{}
	}
	return batches, splitKeys
}

// overCapacityKeys returns the uncovered keys whose assigned unit a session
// already declared it cannot carry, in the run's coverage order. Those keys
// must be split into smaller batches: re-printing their unit would
// re-create the assignment the session refused.
func overCapacityKeys(run *gaterun.Run, states []*gaterun.SessionState, uncovered []string) []string {
	refused := map[string]bool{}
	for _, state := range states {
		if state.Status != gaterun.SessionOverCapacity {
			continue
		}
		for _, key := range state.Keys {
			refused[key] = true
		}
	}
	if len(refused) == 0 {
		return nil
	}
	var out []string
	for _, key := range uncovered {
		if refused[key] {
			out = append(out, key)
		}
	}
	return out
}

func focusedUncovered(run *gaterun.Run, uncovered []string) []string {
	if len(run.Focus) == 0 {
		return uncovered
	}
	focus := run.FocusKeys()
	var selected []string
	for _, key := range uncovered {
		if stringInList(focus, key) {
			selected = append(selected, key)
		}
	}
	return selected
}

// gateNextAction is shared by JSON status and every text next-step hint.
func gateNextAction(run *gaterun.Run, states []*gaterun.SessionState, uncovered []string) string {
	if run.Status != gaterun.StatusOpen {
		return "none"
	}
	for _, state := range states {
		if gaterun.InputRejected(state) {
			return "replan"
		}
	}
	if len(uncovered) > 0 {
		if len(focusedUncovered(run, uncovered)) == 0 {
			return "checkpoint"
		}
		return "execute"
	}
	if gateRequiresSynthesis(run, states) {
		for _, state := range states {
			if state.SessionID == gaterun.CrossKey && state.Status == gaterun.SessionAccepted {
				return "finalize"
			}
		}
		return "synthesize"
	}
	return "finalize"
}

// gateRequiresSynthesis reports whether the run still needs an accepted final
// synthesis before finalizing, mirroring gate-finalize's requirement
// (tooling/cmd/specflowctl/gate_finalize.go requiresFinalSynthesis). Any
// assigned relationship requires one. A validate run (full or delta)
// additionally requires one for blocking P0/P1 findings only — its P2/P3
// advisories are non-blocking. Verify requires one for any finding, or when a
// moved final-synthesis standard forces it. Rule runs never synthesize.
func gateRequiresSynthesis(run *gaterun.Run, states []*gaterun.SessionState) bool {
	if run.TargetKind == gaterun.TargetKindRule {
		return false
	}
	if run.SynthesisRerun {
		return true
	}
	if len(run.Relationships) > 0 {
		return true
	}
	if run.Gate == gaterun.GateValidate {
		return statesHaveBlockingFindings(run, states)
	}
	return runHasFindings(run, states)
}

// runHasFindings reports whether any accepted non-final session produced a
// finding, the run carries a baseline finding in its carried results, or the
// run has pending deferrals.
func runHasFindings(run *gaterun.Run, states []*gaterun.SessionState) bool {
	for i := range run.CarriedResults {
		if len(resultFindings(&run.CarriedResults[i])) > 0 {
			return true
		}
	}
	if len(run.DeferredFindings) > 0 {
		return true
	}
	for _, state := range states {
		if state.Status != gaterun.SessionAccepted || state.Result == nil {
			continue
		}
		if state.SessionID == gaterun.CrossKey {
			continue
		}
		if len(state.Result.Findings) > 0 {
			return true
		}
	}
	return false
}

// runHasBlockingFindings reports whether the run carries a blocking P0/P1
// finding (or a pending deferral). A validate run's P2/P3 advisories do not
// require a final synthesis (framework/severity_policy.md §11).
func statesHaveBlockingFindings(run *gaterun.Run, states []*gaterun.SessionState) bool {
	blocking := func(findings []gaterun.Finding) bool {
		for _, finding := range findings {
			if finding.Severity == "P0" || finding.Severity == "P1" {
				return true
			}
		}
		return false
	}
	for i := range run.CarriedResults {
		if blocking(resultFindings(&run.CarriedResults[i])) {
			return true
		}
	}
	if len(run.DeferredFindings) > 0 {
		return true
	}
	for _, state := range states {
		if state.Status != gaterun.SessionAccepted || state.Result == nil {
			continue
		}
		if state.SessionID == gaterun.CrossKey {
			continue
		}
		if blocking(state.Result.Findings) {
			return true
		}
	}
	return false
}
