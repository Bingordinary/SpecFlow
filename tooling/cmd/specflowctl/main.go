package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/buildrelease"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/gaterun"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/install"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/promote"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/reviewrun"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/reviewscope"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specpaths"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/toolingfreshness"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validationcache"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	// One process runs one command: start with empty read caches so a previous
	// command's reads can never serve this one.
	specpaths.ResetFileCache()

	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	if err := toolingfreshness.CheckProcess(args, cwd); err != nil {
		return err
	}

	if len(args) == 0 {
		writeRootUsage(stderr)
		return errors.New("missing command")
	}

	switch args[0] {
	case toolingfreshness.HiddenBuildFingerprintCommand:
		fmt.Fprintln(stdout, toolingfreshness.PrintBuildFingerprint())
		return nil
	case "fork":
		return runFork(args[1:], stdout, stderr)
	case "init":
		return runInit(args[1:], stdout, stderr)
	case "doctor":
		return runDoctor(args[1:], stdout, stderr)
	case "lint":
		return runLint(args[1:], stdout, stderr)
	case "build-release":
		return runBuildRelease(args[1:], stdout, stderr)
	case "tooling-fingerprint":
		return runToolingFingerprint(args[1:], stdout, stderr)
	case "next":
		return runNext(args[1:], stdout, stderr)
	case "promote":
		return runPromote(args[1:], stdout, stderr)
	case "review":
		return runReview(args[1:], stdout, stderr)
	case "rule":
		return runRule(args[1:], stdout, stderr)
	case "validate":
		return runValidate(args[1:], stdout, stderr)
	case "consumers":
		return runConsumers(args[1:], stdout, stderr)
	case "deps":
		return runDeps(args[1:], stdout, stderr)
	case "surfaces":
		return runSurfaces(args[1:], stdout, stderr)
	case "fresh":
		return runFresh(args[1:], stdout, stderr)
	case "resolve":
		return runResolve(args[1:], stdout, stderr)
	case "clean":
		return runClean(args[1:], stdout, stderr)
	case "gate-plan":
		return runGatePlan(args[1:], stdout, stderr)
	case "gate-extend":
		return runGateExtend(args[1:], stdout, stderr)
	case "gate-mission":
		return runGateMission(args[1:], stdout, stderr)
	case "gate-status":
		return runGateStatus(args[1:], stdout, stderr)
	case "gate-submit":
		return runGateSubmit(args[1:], stdout, stderr)
	case "gate-finalize":
		return runGateFinalize(args[1:], stdout, stderr)
	case "gate-invalidate":
		return runGateInvalidate(args[1:], stdout, stderr)
	case "operation":
		return runOperation(args[1:], stdout, stderr)
	case "-h", "--help", "help":
		writeRootUsage(stdout)
		return nil
	default:
		writeRootUsage(stderr)
		return fmt.Errorf("unknown command %q", args[0])
	}
}

// blockedOrFullAdvice renders the promote-rejection guidance for a gate
// cache that is not fresh: a BLOCKED failure record is recovered after the
// findings are resolved (a unit validate through the derived repair, a rule
// validate through the full confirmation run, verify through repair); any
// other non-fresh state needs the full command.
func blockedOrFullAdvice(category validationcache.CheckCategory, command, targetKind, targetName string) string {
	if category == validationcache.CategoryBlocked {
		recovery := validationcache.RecoveryCommand(command, targetKind, targetName)
		if targetKind == "rule" {
			return fmt.Sprintf("Resolve the P0/P1 findings, then run the full `%s` confirmation to recover.", recovery)
		}
		if command == "validate" {
			return fmt.Sprintf("Resolve the P0/P1 findings, then run `%s` to recover (the plan derives the repair, or covers the full scope when the repair cannot be derived).", recovery)
		}
		return fmt.Sprintf("Resolve the P0/P1 findings, then run `%s` to recover.", recovery)
	}
	if category == validationcache.CategoryInvalid {
		return fmt.Sprintf("The cache lacks the promise-pin format marker or its promise_pins block — run the full `%s@%s` command (a partial run cannot carry its judgments).", command, targetName)
	}
	return fmt.Sprintf("Run `%s@%s` first, then retry promote.", command, targetName)
}

func runPromote(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("promote", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repoRootPtr := fs.String("repo-root", ".", "repository root")
	unitPtr := fs.String("unit", "", "unit name")
	ruleIDPtr := fs.String("rule", "", "rule id")
	dropEvidence := fs.Bool("drop-evidence", false, "declare that the candidate dropped the stable evidence record (required before promote deletes it)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	unitName, err := requireTargetName("unit", *unitPtr)
	if err != nil {
		return err
	}
	ruleID, err := requireTargetName("rule", *ruleIDPtr)
	if err != nil {
		return err
	}

	if unitName == "" && ruleID == "" {
		fmt.Fprintln(stderr, "Usage: specflowctl promote (--unit <name> | --rule <id>) [--repo-root PATH]")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Validates the candidate spec/rule and archives it to stable.")
		fmt.Fprintln(stderr, "Agent should run validate and verify before calling this.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Flags:")
		fmt.Fprintln(stderr, "  --unit NAME      Unit name to promote")
		fmt.Fprintln(stderr, "  --rule ID        Rule id to promote")
		fmt.Fprintln(stderr, "  --drop-evidence  Declare that the candidate dropped the stable evidence record (required before promote deletes it)")
		fmt.Fprintln(stderr, "  --repo-root PATH Repository root path (default: .)")
		return errors.New("missing --unit or --rule flag")
	}

	if unitName != "" && ruleID != "" {
		return errors.New("--unit and --rule are mutually exclusive")
	}
	if ruleID != "" && *dropEvidence {
		return errors.New("--drop-evidence applies only to --unit promote")
	}

	absRoot, err := filepath.Abs(*repoRootPtr)
	if err != nil {
		return fmt.Errorf("resolve repo root: %w", err)
	}

	if ruleID != "" {
		return runRulePromote(absRoot, ruleID, stdout, stderr)
	}

	// Unit promote path
	rulePrerequisites, err := promote.CheckUnitRulePrerequisites(absRoot, unitName)
	if err != nil {
		fmt.Fprintf(stdout, "Rule prerequisite check: FAIL — %v\n", err)
		return fmt.Errorf("rule prerequisite check: %w", err)
	}
	writeRulePrerequisites(stdout, rulePrerequisites)
	fmt.Fprintln(stdout)
	if len(rulePrerequisites.Blockers) > 0 {
		return errors.New("rule publication prerequisites not satisfied")
	}

	// Check validate cache freshness
	validateResult, err := validationcache.CheckValidate(absRoot, unitName)
	if err != nil {
		return fmt.Errorf("validate cache error: %w", err)
	}
	if !validateResult.Fresh {
		fmt.Fprintf(stdout, "Validate cache check: FAIL — %s\n", validateResult.Reason)
		fmt.Fprintln(stdout, "")
		fmt.Fprintf(stdout, "%s\n", blockedOrFullAdvice(validateResult.Category, "validate", "unit", unitName))
		return errors.New("validate cache check failed")
	}
	fmt.Fprintf(stdout, "Validate cache: %s\n", validateResult.Reason)
	fmt.Fprintln(stdout, "")

	// Merged verify cache: one cache covering both lenses. It must exist,
	// be full mode, not block, be dependency-fresh, and cover every
	// alignment key and every quality key of the current target.
	derivation, err := gaterun.NewDerivation(absRoot)
	if err != nil {
		return fmt.Errorf("verify cache error: %w", err)
	}
	verifyResult, err := checkUnitVerifyMerged(derivation, absRoot, unitName, "candidate")
	if err != nil {
		return fmt.Errorf("verify cache error: %w", err)
	}
	if !verifyResult.Fresh {
		fmt.Fprintf(stdout, "Verify cache check: FAIL — %s\n", verifyResult.Reason)
		fmt.Fprintln(stdout, "")
		fmt.Fprintf(stdout, "%s\n", blockedOrFullAdvice(verifyResult.Category, "verify", "unit", unitName))
		return errors.New("verify cache check failed")
	}
	fmt.Fprintf(stdout, "Verify cache: %s\n", verifyResult.Reason)
	fmt.Fprintln(stdout, "")

	// Check the evidence record is included in validate cache
	evidenceResult, err := validationcache.CheckEvidenceInCache(absRoot, unitName)
	if err != nil {
		return fmt.Errorf("evidence cache check error: %w", err)
	}
	if !evidenceResult.Fresh {
		fmt.Fprintf(stdout, "Evidence cache check: FAIL — %s\n", evidenceResult.Reason)
		fmt.Fprintln(stdout, "")
		fmt.Fprintf(stdout, "The evidence record was not validated. Run `validate@%s` first.\n", unitName)
		return errors.New("evidence validation check failed")
	}
	fmt.Fprintf(stdout, "Evidence cache: %s\n", evidenceResult.Reason)
	fmt.Fprintln(stdout, "")

	result := promote.Promote(absRoot, unitName, *dropEvidence)
	_, err = fmt.Fprint(stdout, promote.FormatResult(result))
	if err != nil {
		return err
	}
	if !result.Passed {
		return errors.New("promote failed")
	}
	writePromiseImpact(stdout, absRoot, result.ReplacedPromises)
	if err := writeStaleImpactAfterPromote(stdout, absRoot, unitName); err != nil {
		fmt.Fprintf(stderr, "Warning: impact sweep failed: %v\n", err)
	}
	sweepAfterLifecycle(absRoot, stderr)

	return nil
}

func runRulePromote(absRoot, ruleID string, stdout, stderr io.Writer) error {
	// Check validate cache freshness only (rule targets have no verify — see framework/verification_scope.md)
	validateResult, err := validationcache.CheckRuleValidate(absRoot, ruleID)
	if err != nil {
		return fmt.Errorf("validate cache error: %w", err)
	}
	if !validateResult.Fresh {
		fmt.Fprintf(stdout, "Validate cache check: FAIL — %s\n", validateResult.Reason)
		fmt.Fprintln(stdout, "")
		fmt.Fprintf(stdout, "%s\n", blockedOrFullAdvice(validateResult.Category, "validate", "rule", ruleID))
		return errors.New("validate cache check failed")
	}
	fmt.Fprintf(stdout, "Validate cache: %s\n", validateResult.Reason)
	fmt.Fprintln(stdout, "")

	result := promote.PromoteRule(absRoot, ruleID)
	_, err = fmt.Fprint(stdout, promote.FormatRuleResult(result))
	if err != nil {
		return err
	}
	if !result.Passed {
		return errors.New("promote failed")
	}
	if err := writeStaleImpactAfterPromote(stdout, absRoot, ""); err != nil {
		fmt.Fprintf(stderr, "Warning: impact sweep failed: %v\n", err)
	}
	sweepAfterLifecycle(absRoot, stderr)

	return nil
}

// sweepAfterLifecycle reclaims state orphaned by a successful promote: local
// run state and the durable per-target records of any retired target.
// Cleanup is best-effort: the primary transition already committed, so
// a failure is reported and never fails the command.
func sweepAfterLifecycle(absRoot string, stderr io.Writer) {
	err := gaterun.WithMutation(absRoot, func() error {
		_, err := gaterun.SweepOrphanedState(absRoot)
		return err
	})
	if err != nil {
		fmt.Fprintf(stderr, "Warning: orphaned-state cleanup failed: %v\n", err)
	}
}

func runInit(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repoRoot := fs.String("repo-root", ".", "repository root")
	force := fs.Bool("force", false, "overwrite framework files")
	verify := fs.Bool("verify", false, "check project initialization state only (no copy)")
	hooksOnly := fs.Bool("hooks-only", false, "install platform hooks without framework files")
	if err := fs.Parse(args); err != nil {
		return err
	}

	absRoot := mustAbs(*repoRoot)

	if *verify {
		if *hooksOnly {
			return errors.New("--verify and --hooks-only cannot be used together")
		}
		result, err := install.CheckProjectInit(absRoot)
		if err != nil {
			return err
		}
		if len(result.Failures) == 0 {
			fmt.Fprintln(stdout, "Project initialization is complete.")
			return nil
		}
		for _, failure := range result.Failures {
			fmt.Fprintln(stdout, failure)
		}
		return fmt.Errorf("project initialization check failed: %d missing file(s)", len(result.Failures))
	}

	if !*hooksOnly {
		result, err := install.Init(absRoot, *force)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "specFlow init completed. copied=%d skipped=%d\n", result.Copied, result.Skipped)
	}

	// Always install platform hooks for session injection.
	hooksResult, err := install.InstallHooks(absRoot)
	if err != nil {
		return fmt.Errorf("install hooks: %w", err)
	}
	if hooksResult.Copied > 0 {
		fmt.Fprintf(stdout, "hooks installed: copied=%d\n", hooksResult.Copied)
	}

	return nil
}

func runDoctor(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repoRoot := fs.String("repo-root", ".", "repository root")
	if err := fs.Parse(args); err != nil {
		return err
	}

	absRoot := mustAbs(*repoRoot)

	frameworkResult, err := install.Doctor(absRoot)
	if err != nil {
		return err
	}
	projectResult, err := install.CheckProjectInit(absRoot)
	if err != nil {
		return err
	}

	allFailures := append(frameworkResult.Failures, projectResult.Failures...)

	for _, warning := range frameworkResult.Warnings {
		fmt.Fprintln(stdout, warning)
	}
	if len(allFailures) == 0 {
		fmt.Fprintln(stdout, "specFlow doctor passed")
		return nil
	}
	for _, failure := range allFailures {
		fmt.Fprintln(stdout, failure)
	}
	return fmt.Errorf("specFlow doctor failed: %d issue(s)", len(allFailures))
}

func runBuildRelease(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("build-release", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repoRoot := fs.String("repo-root", ".", "repository root")
	if err := fs.Parse(args); err != nil {
		return err
	}

	result, err := buildrelease.BuildAll(mustAbs(*repoRoot), nil)
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, "Built release binaries:")
	for _, target := range result.Targets {
		fmt.Fprintf(stdout, "- %s\n", target)
	}
	return nil
}

func runReview(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		writeReviewUsage(stderr)
		return errors.New("missing review subcommand")
	}

	switch args[0] {
	case "collect-default-scope":
		return runReviewCollectDefaultScope(args[1:], stdout, stderr)
	case "run-init":
		return runReviewRunInit(args[1:], stdout, stderr)
	case "run-validate":
		return runReviewRunValidate(args[1:], stdout, stderr)
	case "run-refresh":
		return runReviewRunRefresh(args[1:], stdout, stderr)
	case "run-touch":
		return runReviewRunTouch(args[1:], stdout, stderr)
	case "findings-check":
		return runReviewFindingsCheck(args[1:], stdout, stderr)
	case "-h", "--help", "help":
		writeReviewUsage(stdout)
		return nil
	default:
		writeReviewUsage(stderr)
		return fmt.Errorf("unknown review subcommand %q", args[0])
	}
}

func runReviewCollectDefaultScope(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("review collect-default-scope", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repoRoot := fs.String("repo-root", ".", "repository root")
	flow := fs.String("flow", "", "review flow")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := requireReviewFlow(*flow, stderr); err != nil {
		return err
	}
	return writeReviewScope(stdout, mustAbs(*repoRoot), *flow)
}

func runReviewRunInit(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("review run-init", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repoRoot := fs.String("repo-root", ".", "repository root")
	flow := fs.String("flow", "", "review flow")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := requireReviewFlow(*flow, stderr); err != nil {
		return err
	}
	result, err := reviewrun.Init(mustAbs(*repoRoot), *flow, time.Now().UTC())
	if err != nil {
		return err
	}
	if result.Created {
		fmt.Fprintf(stdout, "Review run-state created: %s\n", result.File)
		if len(result.DeletedFiles) > 0 {
			fmt.Fprintf(stdout, "Deleted run-state files (%d):\n", len(result.DeletedFiles))
			for _, deleted := range result.DeletedFiles {
				fmt.Fprintf(stdout, "- %s | reason=%s\n", deleted.File, deleted.Reason)
			}
		}
		return nil
	}
	fmt.Fprintf(stdout, "Review run-state reused: %s\n", result.File)
	return nil
}

func runReviewRunValidate(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("review run-validate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repoRoot := fs.String("repo-root", ".", "repository root")
	flow := fs.String("flow", "", "review flow")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := requireReviewFlow(*flow, stderr); err != nil {
		return err
	}
	absRepoRoot := mustAbs(*repoRoot)
	file, err := reviewrun.FixedRunStateFile(absRepoRoot, *flow)
	if err != nil {
		return err
	}
	result := reviewrun.ValidateFile(absRepoRoot, *flow, file, time.Now().UTC())
	if result.Valid {
		fmt.Fprintf(stdout, "Review run-state is valid: %s\n", result.File)
		return nil
	}
	fmt.Fprintf(stdout, "Review run-state is invalid: %s\n", result.File)
	for _, diagnostic := range result.Diagnostics {
		fmt.Fprintf(stdout, "- %s\n", diagnostic)
	}
	return errors.New("review run-state validation failed")
}

func runReviewRunRefresh(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("review run-refresh", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repoRoot := fs.String("repo-root", ".", "repository root")
	flow := fs.String("flow", "", "review flow")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := requireReviewFlow(*flow, stderr); err != nil {
		return err
	}
	absRepoRoot := mustAbs(*repoRoot)
	file, err := reviewrun.FixedRunStateFile(absRepoRoot, *flow)
	if err != nil {
		return err
	}
	result, err := reviewrun.Refresh(absRepoRoot, *flow, file, time.Now().UTC())
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Review run-state refreshed: %s\n", result.File)
	fmt.Fprintf(stdout, "last_updated_at: %s\n", result.LastUpdatedAtUTC)
	writeList(stdout, "Changed fingerprint slices", result.ChangedSlices)
	writeList(stdout, "Stale slices", result.StaleSlices)
	writeList(stdout, "Missing inputs", result.MissingInputs)
	return nil
}

func runReviewRunTouch(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("review run-touch", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repoRoot := fs.String("repo-root", ".", "repository root")
	flow := fs.String("flow", "", "review flow")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := requireReviewFlow(*flow, stderr); err != nil {
		return err
	}
	absRepoRoot := mustAbs(*repoRoot)
	file, err := reviewrun.FixedRunStateFile(absRepoRoot, *flow)
	if err != nil {
		return err
	}
	result, err := reviewrun.Touch(absRepoRoot, *flow, file, time.Now().UTC())
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Review run-state touched: %s\n", result.File)
	fmt.Fprintf(stdout, "last_updated_at: %s\n", result.LastUpdatedAtUTC)
	return nil
}

func runReviewFindingsCheck(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("review findings-check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repoRoot := fs.String("repo-root", ".", "repository root")
	file := fs.String("file", "", "review output file containing a ## Findings section")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*file) == "" {
		return errors.New("file is required")
	}
	if len(fs.Args()) != 0 {
		return fmt.Errorf("unexpected arguments: %v", fs.Args())
	}
	absFile := *file
	if !filepath.IsAbs(absFile) {
		absFile = filepath.Join(mustAbs(*repoRoot), filepath.FromSlash(absFile))
	}
	result := reviewrun.CheckFindingsFile(absFile)
	if !result.Valid {
		fmt.Fprintf(stdout, "Review findings are invalid: %s\n", result.File)
		for _, diagnostic := range result.Diagnostics {
			fmt.Fprintf(stdout, "- %s\n", diagnostic)
		}
		return errors.New("review findings check failed")
	}
	fmt.Fprintf(stdout, "Findings checked: %s\n", result.File)
	if len(result.Findings) == 0 {
		fmt.Fprintln(stdout, "findings: none")
	} else {
		for _, finding := range result.Findings {
			fmt.Fprintf(stdout, "%s: %s -> blocking: %s\n", finding.ID, finding.Severity, finding.Blocking)
		}
	}
	if len(result.BlockingFindings) == 0 {
		fmt.Fprintln(stdout, "blocking_findings: none")
	} else {
		fmt.Fprintf(stdout, "blocking_findings: %s\n", strings.Join(result.BlockingFindings, ", "))
	}
	if result.AnyBlocking {
		fmt.Fprintln(stdout, "any_blocking: yes")
	} else {
		fmt.Fprintln(stdout, "any_blocking: no")
	}
	return nil
}
func runRule(args []string, stdout, stderr io.Writer) error {
	fmt.Fprintf(stderr, "'rule' subcommands are no longer supported in this version of specFlow\n")
	return errors.New("removed command")
}
func writeRootUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  specflowctl <command> [subcommand] [flags]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Commands:")
	fmt.Fprintln(w, "  fork       Fork a stable spec/rule (and evidence record) to candidate layer")
	fmt.Fprintln(w, "  init       Install specFlow framework files and platform hooks")
	fmt.Fprintln(w, "  doctor     Check installed specFlow structure")
	fmt.Fprintln(w, "  lint       Read-only mechanical code-hygiene diagnostics (formatting, whitespace)")
	fmt.Fprintln(w, "  build-release Build platform binaries into <tooling-root>/bin")
	fmt.Fprintln(w, "  tooling-fingerprint Print the live tooling source fingerprint")
	fmt.Fprintln(w, "  next       Discover unit files, specs, rules, and dependencies")
	fmt.Fprintln(w, "  promote    Validate candidate spec and archive to stable")
	fmt.Fprintln(w, "  review     Collect governance review scope, validate findings, or maintain run-state files")
	fmt.Fprintln(w, "  consumers  List units that reference a given rule")
	fmt.Fprintln(w, "  deps       Report the structural dependency order of units")
	fmt.Fprintln(w, "  surfaces   Display code-surface associations, shared files, and per-unit judgments")
	fmt.Fprintln(w, "  fresh      Report cache freshness for all candidates or a single target")
	fmt.Fprintln(w, "  resolve    Classify a target text as unit, rule, ambiguous, or not found (read-only)")
	fmt.Fprintln(w, "  clean      Remove disposable local state (orphaned and terminal runs, unreferenced shared tasks, plan inputs, strays, closed operations)")
	fmt.Fprintln(w, "  gate-plan  Fix the gate run's snapshot and compute its coverage set; --format json exposes progress")
	fmt.Fprintln(w, "  gate-extend Add supplementary evidence inputs to an open gate run in place (keeps accepted sessions)")
	fmt.Fprintln(w, "  gate-mission Generate a reviewer session mission for a computed key batch (--keys K1,K2 or --final)")
	fmt.Fprintln(w, "  gate-status Report coverage progress and uncovered keys (--format text|json)")
	fmt.Fprintln(w, "  gate-submit Record one session report after mechanical validation (accepted or rejected)")
	fmt.Fprintln(w, "  gate-finalize Write the gate cache from the accepted session reports, then self-check it")
	fmt.Fprintln(w, "  gate-invalidate Persist a targeted P0/P1 and invalidate any matching open gate run")
	fmt.Fprintln(w, "  operation  Declare and verify a bounded change scope (open/check/close/update/status)")
	fmt.Fprintln(w, "  validate   Validate candidate spec/rule structure or file write permissions")
}

func writeReviewUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  specflowctl review collect-default-scope --flow spec_flow_review|spec_flow_design_review [--repo-root PATH]")
	fmt.Fprintln(w, "  specflowctl review run-init --flow spec_flow_review|spec_flow_design_review [--repo-root PATH]")
	fmt.Fprintln(w, "  specflowctl review run-validate --flow spec_flow_review|spec_flow_design_review [--repo-root PATH]")
	fmt.Fprintln(w, "  specflowctl review run-refresh --flow spec_flow_review|spec_flow_design_review [--repo-root PATH]")
	fmt.Fprintln(w, "  specflowctl review run-touch --flow spec_flow_review|spec_flow_design_review [--repo-root PATH]")
	fmt.Fprintln(w, "  specflowctl review findings-check --file PATH [--repo-root PATH]")
}
func writeReviewScope(stdout io.Writer, repoRoot, flow string) error {
	var scope reviewscope.SpecFlowScope
	var err error
	switch flow {
	case reviewrun.FlowSpecFlowReview:
		scope, err = reviewscope.CollectDefaultSpecFlowScope(repoRoot)
	case reviewrun.FlowSpecFlowDesignReview:
		scope, err = reviewscope.CollectDefaultSpecFlowDesignScope(repoRoot)
	default:
		return fmt.Errorf("unsupported review flow %q", flow)
	}
	if err != nil {
		return err
	}

	fmt.Fprintf(stdout, "Review flow: %s\n", flow)
	fmt.Fprintf(stdout, "Review profile: %s\n", scope.Profile)
	fmt.Fprintf(stdout, "Review layout: %s\n", scope.Layout)
	fmt.Fprintf(stdout, "Framework root: %s\n", scope.FrameworkRoot)
	fmt.Fprintf(stdout, "Template root: %s\n", scope.TemplateRoot)
	fmt.Fprintf(stdout, "Tooling root: %s\n", scope.ToolingRoot)
	writeList(stdout, "Framework guideline files", scope.FrameworkGuidelineFiles)
	writeList(stdout, "Command files", scope.CommandFiles)
	writeList(stdout, "Candidate intent files", scope.CandidateIntentFiles)
	writeList(stdout, "Guide files", scope.GuideFiles)
	writeList(stdout, "Rule-governance minimum files", scope.RuleGovernanceFiles)
	writeList(stdout, "Template governance files", scope.TemplateGovernanceFiles)
	writeList(stdout, "Template entry files", scope.TemplateEntryFiles)
	writeList(stdout, "Project entry files", scope.ProjectEntryFiles)
	writeList(stdout, "Source repo entry example files", scope.SourceRepoEntryExampleFiles)
	writeList(stdout, "Agent operability files", scope.AgentOperabilityFiles)
	writeList(stdout, "Tooling contract files", scope.ToolingContractFiles)
	writeList(stdout, "Tooling source files", scope.ToolingSourceFiles)
	if len(scope.ToolingScriptFiles) > 0 {
		writeList(stdout, "Tooling script files", scope.ToolingScriptFiles)
	}
	if len(scope.ToolingRuntimeFiles) > 0 {
		writeList(stdout, "Tooling runtime files", scope.ToolingRuntimeFiles)
	}
	return nil
}

func requireReviewFlow(flow string, stderr io.Writer) error {
	flow = strings.TrimSpace(flow)
	if flow == "" {
		writeReviewUsage(stderr)
		return errors.New("flow is required")
	}
	for _, supported := range reviewrun.ConfiguredFlows() {
		if flow == supported {
			return nil
		}
	}
	return fmt.Errorf("unsupported review flow %q", flow)
}

func writeList(w io.Writer, title string, items []string) {
	fmt.Fprintf(w, "%s (%d):\n", title, len(items))
	if len(items) == 0 {
		fmt.Fprintln(w, "- none")
		return
	}
	for _, item := range items {
		fmt.Fprintf(w, "- %s\n", item)
	}
}

func mustAbs(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	return abs
}

func noneIfEmpty(value string) string {
	if strings.TrimSpace(value) == "" {
		return "none"
	}
	return value
}
