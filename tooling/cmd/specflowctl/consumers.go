package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/clauses"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/gaterun"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/rulerefs"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specpaths"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validationcache"
)

func runConsumers(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("consumers", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repoRoot := fs.String("repo-root", ".", "repository root")
	impact := fs.Bool("impact", false, "list unit gates with changed, missing or unconfirmed clause judgments")
	layer := fs.String("layer", "", "rule layer for impact comparison: candidate or stable (default: active rule)")
	ruleID := fs.String("rule", "", "rule id")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if *layer != "" && (!*impact || *layer != "candidate" && *layer != "stable") {
		return errors.New("--layer requires --impact and must be candidate or stable")
	}
	ruleIDValue, err := requireTargetName("rule", *ruleID)
	if err != nil {
		return err
	}
	if ruleIDValue == "" {
		fmt.Fprintln(stderr, "Usage: specflowctl consumers --rule RULE_ID [--impact [--layer candidate|stable]] [--repo-root PATH]")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Lists all units that reference the given rule in their rule_refs.")
		fmt.Fprintln(stderr, "For global rules (g_rule_*): returns every current-layer unit.")
		fmt.Fprintln(stderr, "For bound rules (b_rule_*): empty output means no consumers.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Flags:")
		fmt.Fprintln(stderr, "  --rule RULE_ID  Rule id to find consumers for (required)")
		fmt.Fprintln(stderr, "  --impact     Show changed clauses and unconfirmed gates")
		fmt.Fprintln(stderr, "  --layer candidate|stable  Compare the selected rule layer (requires --impact)")
		fmt.Fprintln(stderr, "  --repo-root PATH Repository root directory (default: current directory)")
		return errors.New("--rule is required")
	}

	absRoot, err := filepath.Abs(*repoRoot)
	if err != nil {
		return fmt.Errorf("resolve repo root: %w", err)
	}

	consumers, err := rulerefs.FindRuleConsumers(absRoot, ruleIDValue)
	if err != nil {
		return fmt.Errorf("find consumers: %w", err)
	}

	if len(consumers) == 0 {
		fmt.Fprintf(stdout, "No consumers found for rule %q.\n", ruleIDValue)
		return nil
	}

	if *impact {
		rulePath, selected, preview, err := resolveRuleImpact(absRoot, ruleIDValue, *layer)
		if err != nil {
			return err
		}
		if preview {
			fmt.Fprintf(stdout, "Rule impact preview: %s (%s layer; potential impact, not an active rule change)\n", ruleIDValue, selected)
		} else {
			fmt.Fprintf(stdout, "Active rule impact: %s (%s layer)\n", ruleIDValue, selected)
		}
		derivation, err := gaterun.NewDerivation(absRoot)
		if err != nil {
			return err
		}
		terms, err := clauses.Load(ruleIDValue, rulePath)
		if err != nil {
			return err
		}
		count := 0
		for _, unit := range consumers {
			_, candErr := os.Stat(filepath.Join(absRoot, filepath.FromSlash(specpaths.CandidateUnitSpecFileRef(unit))))
			if candErr != nil && !os.IsNotExist(candErr) {
				return candErr
			}
			stable := os.IsNotExist(candErr)
			for _, gate := range []string{"validate", "verify"} {
				b, err := validationcache.ReadGateBaseline(absRoot, "unit", unit, gate)
				if err != nil {
					return err
				}
				prior := clauses.Recorded(b.Judgments)
				keys := prior.Changes(ruleIDValue, terms)
				reason := strings.Join(keys, ", ")
				if reason == "" {
					var check validationcache.CheckResult
					if gate == "verify" {
						if stable {
							check, err = checkStableUnitVerifyCoverage(derivation, absRoot, unit)
						} else {
							check, err = checkUnitVerifyCoverage(derivation, absRoot, unit, "candidate")
						}
					} else if stable {
						check, err = validationcache.CheckValidateStable(absRoot, unit)
					} else {
						check, err = validationcache.CheckValidate(absRoot, unit)
					}
					if err != nil {
						return err
					}
					if !check.Fresh {
						reason = "unconfirmed: " + check.Reason
					}
				}
				if reason != "" {
					count++
					fmt.Fprintf(stdout, "%s@%s: %s\n", gate, unit, reason)
				}
			}
		}
		if preview {
			fmt.Fprintf(stdout, "%d consumers, %d gate(s) may require attention in this preview.\n", len(consumers), count)
		} else {
			fmt.Fprintf(stdout, "%d consumers, %d gate(s) require attention.\n", len(consumers), count)
		}
		return nil
	}
	fmt.Fprintf(stdout, "Consumers of %q (%d):\n", ruleIDValue, len(consumers))
	for _, c := range consumers {
		fmt.Fprintf(stdout, "  - %s\n", c)
	}

	return nil
}

// resolveRuleImpact distinguishes the current-layer rule version used by unit
// gates from an explicitly requested comparison. All rules (bound and global)
// resolve candidate first, stable fallback, so an existing candidate file is
// the active version and an explicit --layer stable comparison is a preview.
func resolveRuleImpact(root, id, requested string) (path, layer string, preview bool, err error) {
	candidate := filepath.Join(root, filepath.FromSlash(specpaths.RuleCandidateFileRef(id)))
	stable := filepath.Join(root, filepath.FromSlash(specpaths.RuleStableFileRef(id)))
	exists := func(p string) (bool, error) {
		_, err := os.Stat(p)
		if os.IsNotExist(err) {
			return false, nil
		}
		return err == nil, err
	}
	hasCandidate, err := exists(candidate)
	if err != nil {
		return "", "", false, err
	}
	hasStable, err := exists(stable)
	if err != nil {
		return "", "", false, err
	}
	active := ""
	if hasCandidate {
		active = "candidate"
	} else if hasStable {
		active = "stable"
	}
	layer = requested
	if layer == "" {
		layer = active
	}
	switch {
	case layer == "candidate" && hasCandidate:
		path = candidate
	case layer == "stable" && hasStable:
		path = stable
	default:
		return "", "", false, fmt.Errorf("rule %s not found in requested layer %q", id, layer)
	}
	return path, layer, layer != active, nil
}
