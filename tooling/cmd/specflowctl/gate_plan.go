package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/gaterun"
)

// runGatePlan fixes the immutable input snapshot and computes the coverage set
// for a quality-gate run before any executor reads input. The tooling resolves
// the gate's protocol input surface for the target (the target's spec files,
// the dependency spec objects, and — for verify — the declared code
// surface), adds the entries listed in the agent-declared input manifest
// (--inputs-file), computes the coverage set
// for the run mode, prints it, and persists the run state under meta/gate_runs/
// with no sessions. The tooling derives the run's reviewer units from the
// uncovered coverage set; the coordinator joins the units of one lens and kind
// into a session, generates each mission with gate-mission, and records each report with
// gate-submit; gate-finalize writes the cache only when every coverage key
// is covered and the inputs are unchanged. See framework/verification_scope.md
// §Coverage Model and framework/validation_cache.md §Write Rules → Tooled
// writes for the contract.
func runGatePlan(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("gate-plan", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repoRootPtr := fs.String("repo-root", ".", "repository root")
	gatePtr := fs.String("gate", "", "gate name: validate | verify")
	unitPtr := fs.String("unit", "", "unit name")
	ruleIDPtr := fs.String("rule", "", "rule id")
	targetPtr := fs.String("target", "", "layer checked: candidate | stable")
	modePtr := fs.String("mode", "full", "run mode: full | delta")
	formatPtr := fs.String("format", "text", "output format: text | json")
	replaceOpenPtr := fs.Bool("replace-open", false, "replace an open run with missioned but unaccepted sessions, or accepted reviewer sessions without pending records")
	relationshipsPtr := fs.String("relationships", "", "relationships touched by this change: comma-separated names, or none (required for full unit runs)")
	var inputsFile string
	inputsFileSet := false
	fs.Func("inputs-file", "input manifest: a plain text file with one extra read input per line — a path, a directory, or a logical reference (single use)", func(v string) error {
		if inputsFileSet {
			return errors.New("given more than once")
		}
		inputsFileSet = true
		inputsFile = v
		return nil
	})
	preview := fs.Bool("preview", false, "print the read-only scope before evidence discovery (JSON)")
	focus := repeatedString{}
	fs.Var(&focus, "focus", "exact unit judgment to prioritize for a targeted review (repeatable)")
	rerunPtr := repeatedString{}
	fs.Var(&rerunPtr, "rerun", "force the named check/key to execute instead of importing a pending judgment (repeatable; applies to full and delta; an explicit unit-scan key re-judges the whole row catalog)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	gate := strings.TrimSpace(*gatePtr)
	unitName := strings.TrimSpace(*unitPtr)
	ruleID := strings.TrimSpace(*ruleIDPtr)
	target := strings.TrimSpace(*targetPtr)
	mode := strings.TrimSpace(*modePtr)
	if *formatPtr != "text" && *formatPtr != "json" {
		return fmt.Errorf("invalid --format %q: must be text or json", *formatPtr)
	}

	if err := requireGateTarget(gate, unitName, ruleID, target, stderr); err != nil {
		return err
	}
	switch mode {
	case gaterun.ModeFull, gaterun.ModeDelta:
	default:
		writeGatePlanUsage(stderr)
		return fmt.Errorf("invalid --mode %q: must be full or delta (repair is derived, not chosen: a delta plan over a unit validate or verify failure record, or a verify salvaged pass cache, plans the repair)", mode)
	}
	if mode == gaterun.ModeDelta && gate == "validate" && ruleID != "" {
		return fmt.Errorf("rule targets support the full validate run only — run validate@%s", ruleID)
	}

	targetKind := "unit"
	targetName := unitName
	if ruleID != "" {
		targetKind = "rule"
		targetName = ruleID
	}
	var relationships []string
	if targetKind == gaterun.TargetKindUnit {
		if strings.TrimSpace(*relationshipsPtr) == "" {
			if mode == gaterun.ModeFull {
				return errors.New("--relationships is required for full unit runs: declare the relationships touched by this change, or none")
			}
		} else if strings.TrimSpace(*relationshipsPtr) != "none" {
			var err error
			relationships, err = parseGateList(*relationshipsPtr)
			if err != nil {
				return fmt.Errorf("--relationships: %w", err)
			}
			if len(relationships) == 0 {
				return errors.New("--relationships must name relationships or explicitly declare none")
			}
		}
	} else if *relationshipsPtr != "" {
		return errors.New("--relationships applies to unit runs only")
	}

	absRoot := mustAbs(*repoRootPtr)
	var extraInputs []string
	if inputsFileSet {
		loaded, err := loadInputsManifest(absRoot, inputsFile)
		if err != nil {
			return err
		}
		extraInputs = loaded
	}
	if len(focus) > 0 && targetKind != "unit" {
		return errors.New("--focus requires a unit")
	}
	rerunPtr = append(rerunPtr, focus...)
	run, err := gaterun.PlanWithOptions(absRoot, gate, targetKind, targetName, target, mode, extraInputs, rerunPtr, relationships, time.Now().UTC(), gaterun.PlanOptions{
		ReplaceOpen: *replaceOpenPtr, Preview: *preview, Focus: focus,
	})
	if err != nil {
		return err
	}
	if *preview {
		return writeGateJSON(stdout, map[string]any{"mode": run.Mode, "coverage": run.Coverage, "carried": run.CarriedKeys, "clause_keys": run.ClauseKeys(), "scan_rows": run.ScanRows, "objects": run.RerunObjects, "focus": run.Focus, "notices": run.Notices})
	}
	if *formatPtr == "json" {
		view, err := gateRunSnapshot(absRoot, run)
		if err != nil {
			return err
		}
		return writeGateJSON(stdout, view)
	}

	fmt.Fprintf(stdout, "Gate run planned: %s\n", run.RunID)
	fmt.Fprintf(stdout, "Gate: %s@%s · %s · mode %s\n", run.Gate, run.TargetName, run.Target, run.Mode)
	fmt.Fprintf(stdout, "Input snapshot: %d ref(s), %d surface path(s), %d file(s)\n", len(run.Refs), len(run.Surfaces), run.EntryCount())
	fmt.Fprintf(stdout, "Coverage (%d key(s)):\n", len(run.Coverage))
	for _, ck := range run.Coverage {
		line := fmt.Sprintf("  %s", ck.Key)
		if ck.Lens != "" {
			line += " [" + ck.Lens + "]"
		} else {
			line += " [" + ck.Kind + "]"
		}
		if reports := run.ReportKeys(ck); len(reports) > 0 && strings.Join(reports, ",") != ck.Key {
			line += " — reports: " + strings.Join(reports, ", ")
		}
		fmt.Fprintln(stdout, line)
	}
	if len(run.ValidateObjects) > 0 {
		counts := map[string]int{}
		for _, object := range run.ValidateObjects {
			counts[string(object.Family)]++
		}
		fmt.Fprintf(stdout, "Validate objects: %d (item %d, promise %d, section %d, external %d, global %d)\n",
			len(run.ValidateObjects), counts["item"], counts["promise"], counts["section"], counts["external"], counts["global"])
	}
	if len(run.CarriedKeys) > 0 {
		fmt.Fprintf(stdout, "Carried over: %s\n", displayGateList(run.CarriedKeys))
	}
	fmt.Fprintf(stdout, "Relationships to check: %s\n", strings.Join(run.Relationships, ", "))
	if len(run.DeferredFindings) > 0 {
		fmt.Fprintf(stdout, "Pending deferred findings (%d) — the final synthesis must dispose them:\n", len(run.DeferredFindings))
		for _, deferred := range run.DeferredFindings {
			fmt.Fprintf(stdout, "  [%s] %s — from %s run %s: %s\n",
				deferred.Finding.Severity, deferred.Finding.ID, deferred.SourceUnit, deferred.SourceRun, deferred.Finding.Text)
		}
	}
	for _, notice := range run.Notices {
		fmt.Fprintf(stdout, "Notice: %s\n", notice)
	}
	fmt.Fprintf(stdout, "Run state: %s\n", gaterun.StateRelPath(run.RunID))
	fmt.Fprintf(stdout, "Next: run `specflowctl gate-status --run %s`; it reports the remaining reviewer units and the next action. For each unit, generate the mission with `specflowctl gate-mission --run %s --keys <k1,k2,...> --format prompt`; the reviewer writes the report to the mission's Report path and submits it with the mission's `gate-submit` command, and the coordinator verifies the accepted state. Assigned relationships or blocking P0/P1 findings require `gate-mission --run %s --final` before finalization (verify P2/P3-only runs finalize directly).\n", run.RunID, run.RunID, run.RunID)
	return nil
}

// requireGateTarget validates the gate/target combination and prints usage
// on invalid input. Rule targets have validate only (rule verify has been
// removed); unit verify carries the alignment and quality lenses.
func requireGateTarget(gate, unitName, ruleID, target string, stderr io.Writer) error {
	switch gate {
	case "validate", "verify":
	default:
		writeGatePlanUsage(stderr)
		return fmt.Errorf("invalid --gate %q: must be validate or verify", gate)
	}
	if unitName != "" && ruleID != "" {
		writeGatePlanUsage(stderr)
		return errors.New("--unit and --rule are mutually exclusive")
	}
	if unitName == "" && ruleID == "" {
		writeGatePlanUsage(stderr)
		return errors.New("--unit or --rule is required")
	}
	if target != "candidate" && target != "stable" {
		writeGatePlanUsage(stderr)
		return fmt.Errorf("invalid --target %q: must be candidate or stable", target)
	}
	if ruleID != "" && gate != "validate" {
		return fmt.Errorf("rule targets support the validate gate only — got %q", gate)
	}
	return nil
}

func writeGatePlanUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  specflowctl gate-plan --gate validate|verify (--unit NAME | --rule ID) --target candidate|stable [--relationships NAMES|none] [--mode full|delta] [--inputs-file PATH] [--rerun CHECK_KEY]... [--focus KEY]... [--preview] [--replace-open] [--format text|json] [--repo-root PATH]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Fixes the immutable input snapshot and computes the coverage set for a")
	fmt.Fprintln(w, "quality-gate run before any executor reads input. The tooling resolves the")
	fmt.Fprintln(w, "gate's protocol input surface for the target (the target's spec files, the")
	fmt.Fprintln(w, "dependency spec objects, and — for verify — the declared code surface),")
	fmt.Fprintln(w, "records each input's path, current-layer resolution, and content hash, computes")
	fmt.Fprintln(w, "the coverage set for the run mode, prints it, and writes the run state to")
	fmt.Fprintln(w, "meta/gate_runs/{run_id}/ with no sessions (local process state, not committed).")
	fmt.Fprintln(w, "One open run exists per (gate, target, layer); a new plan replaces the previous")
	fmt.Fprintln(w, "run. A plan that would replace a run with missioned but unaccepted sessions,")
	fmt.Fprintln(w, "or accepted reviewer sessions without pending records, is refused unless --replace-open")
	fmt.Fprintln(w, "is passed explicitly; an accepted session's judgments are preserved in the pending")
	fmt.Fprintln(w, "store and imported by the replacement run, while a reused canonical judgment stays")
	fmt.Fprintln(w, "durable in the judgment store and never blocks replacement.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Failure-record needs_decision findings do not block planning or persist a")
	fmt.Fprintln(w, "user-answer state: a full run re-judges current content from scratch, and a")
	fmt.Fprintln(w, "derived repair re-judges affected conclusions (unit validate injects the")
	fmt.Fprintln(w, "record's local P0/P1 findings into re-run check sessions for disposition);")
	fmt.Fprintln(w, "a still-present decision is re-reported. P2/P3 needs_decision findings are")
	fmt.Fprintln(w, "non-blocking advisories.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Every file a run records as evidence — and every path a report cites")
	fmt.Fprintln(w, "(ownership evidence) — must be inside the snapshot. The derived surface")
	fmt.Fprintln(w, "covers the gate's protocol inputs; --inputs-file lists extra evidence that")
	fmt.Fprintln(w, "sessions may read but that never creates coverage keys. The manifest is")
	fmt.Fprintln(w, "a plain text file with one path, directory, or logical reference per line; blank")
	fmt.Fprintln(w, "lines are skipped and entries are used verbatim. It is scratch input, not evidence:")
	fmt.Fprintln(w, "keep it under an ignored local-state path such as meta/plan_inputs/ or outside the")
	fmt.Fprintln(w, "repository — a manifest that is a repository-content file is rejected before the")
	fmt.Fprintln(w, "plan is fixed. A cited path outside the citing session's read refs is rejected by")
	fmt.Fprintln(w, "gate-submit.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Modes: full (the complete coverage set), delta (the incremental entry: the")
	fmt.Fprintln(w, "planner derives the run's substance from the baseline state, never from a")
	fmt.Fprintln(w, "flag. validate: the tool derives the scope from the per-object catalog —")
	fmt.Fprintln(w, "an object re-runs when it is not in the baseline catalog, its read set")
	fmt.Fprintln(w, "changed, or a read ref's region changed; a group is selected when any of")
	fmt.Fprintln(w, "its objects re-runs, but its session receives only the re-run objects and")
	fmt.Fprintln(w, "every other object carries. Every evidence-record `##` section declares a")
	fmt.Fprintln(w, "`Keys:` block with exactly one `item:` key. A clean unit validate failure")
	fmt.Fprintln(w, "record derives a repair: failed objects or unattributed checks re-run,")
	fmt.Fprintln(w, "invalidations and baseline-finding checks are forced, and unchanged pass")
	fmt.Fprintln(w, "checks carry. A moved shared standard, unusable baseline,")
	fmt.Fprintln(w, "unrecorded current input, or an input the plan cannot attribute to the")
	fmt.Fprintln(w, "unit's own spec union covers the full scope, and the plan upgrades to")
	fmt.Fprintln(w, "full when the estimated delta/repair cost is not lower. verify: the re-run")
	fmt.Fprintln(w, "set is derived from each conclusion's judgment-record pins, and a failure")
	fmt.Fprintln(w, "record or a salvaged pass cache upgrades the plan to a repair — failed")
	fmt.Fprintln(w, "judgments and persisted invalidations re-run unconditionally. The derived")
	fmt.Fprintln(w, "mode is printed with the plan and recorded as the cache's basis.")
	fmt.Fprintln(w, "In every partial run the current keys the baseline never declared are")
	fmt.Fprintln(w, "forced. --rerun explicitly forces a check key (validate: 1-10; verify:")
	fmt.Fprintln(w, "acceptance item id, code file path, or the unit:<unit> scan key) to")
	fmt.Fprintln(w, "execute instead of importing a matching pending judgment; a delta plan also")
	fmt.Fprintln(w, "adds it to the partial-run set. Targeted P0/P1 findings are persisted by gate-invalidate")
	fmt.Fprintln(w, "and included in a derived unit validate or verify repair automatically;")
	fmt.Fprintln(w, "they do not rely on --rerun.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "A verify plan's coverage set is the union of the alignment lens (the acceptance")
	fmt.Fprintln(w, "item ids plus one `unit:<unit>` scan of Steps 1 and 5) and the quality lens")
	fmt.Fprintln(w, "(declared code files). A session's keys must all come from one")
	fmt.Fprintln(w, "lens. Verify plans validate the declared code surface: every acceptance item's")
	fmt.Fprintln(w, "implementation_surface must be the exact <pending> design-first placeholder or")
	fmt.Fprintln(w, "a single path resolving to at least one real file (a directory expands to its")
	fmt.Fprintln(w, "repository-content files: the files Git tracks plus untracked files that are")
	fmt.Fprintln(w, "not ignored). Semicolon lists, wildcard patterns, nonexistent paths, and")
	fmt.Fprintln(w, "directories with no repository-content files are rejected with the item id and")
	fmt.Fprintln(w, "the reason. The promise-model checks run first: a spec with no real `promises:`")
	fmt.Fprintln(w, "list, or with a promise not covered by an acceptance item, is rejected before")
	fmt.Fprintln(w, "any run state is written (run `specflowctl validate promise-model --unit NAME --layer")
	fmt.Fprintln(w, "TARGET`, where TARGET matches --target).")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Flags:")
	fmt.Fprintln(w, "  --gate GATE      validate | verify (required)")
	fmt.Fprintln(w, "  --unit NAME      Unit name (mutually exclusive with --rule)")
	fmt.Fprintln(w, "  --rule ID        Rule id (validate only)")
	fmt.Fprintln(w, "  --target T       candidate | stable (required; stable = stable-only target)")
	fmt.Fprintln(w, "  --mode M         full | delta (default: full). Repair is a derived state, not a")
	fmt.Fprintln(w, "                   command-line value: a delta plan over a failure record (unit")
	fmt.Fprintln(w, "                   validate or verify) or a verify salvaged pass cache plans the")
	fmt.Fprintln(w, "                   repair and records `basis: repair`")
	fmt.Fprintln(w, "  --inputs-file PATH  input manifest: one extra read input per line — a path, a")
	fmt.Fprintln(w, "                   directory, or a logical reference (unit:{name} /")
	fmt.Fprintln(w, "                   unit:{name}:evidence / rule:{id}); the file must not be")
	fmt.Fprintln(w, "                   a repository-content file")
	fmt.Fprintln(w, "  --preview        print the derived scope as JSON without creating or replacing a run")
	fmt.Fprintln(w, "  --focus KEY      prioritize this exact unit report key and force re-execution (repeatable)")
	fmt.Fprintln(w, "  --rerun KEY      force the named check/key to execute instead of importing a pending judgment (full or delta); repeatable")
	fmt.Fprintln(w, "  --relationships NAMES|none  required for full unit runs: relationships touched by the current change;")
	fmt.Fprintln(w, "                   optional for delta runs")
	fmt.Fprintln(w, "                   validate: design_constraints, coverage_scope, cross_unit_cohesion")
	fmt.Fprintln(w, "                   verify: contract_consistency, data_definition_drift, state_machine_coherence,")
	fmt.Fprintln(w, "                   error_code_conflict, cross_reference_integrity")
	fmt.Fprintln(w, "  --format F       text | json (default: text)")
	fmt.Fprintln(w, "  --repo-root PATH Repository root path (default: .)")
}
