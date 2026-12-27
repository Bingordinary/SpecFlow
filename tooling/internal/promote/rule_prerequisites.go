package promote

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/clauses"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specpaths"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validationcache"
)

// RulePrerequisite explains one unpublished or missing rule dependency.
type RulePrerequisite struct {
	RuleID string
	Reason string
}

// RulePrerequisites is a read-only publication check, separate from gate caches.
type RulePrerequisites struct {
	Blockers []RulePrerequisite
}

// CheckUnitRulePrerequisites checks the candidate unit's direct rule_refs and
// every current-layer global rule. It never advances rules or changes gate
// evidence. Scope follows the same current-layer applicability as
// specpaths.ResolveRuleFile; rule validation independently enforces ID/scope
// consistency. A candidate that exists only in the candidate layer, or whose
// clauses differ from its stable sibling, blocks promotion until the rule is
// published; bound rules and global rules use the same comparison.
func CheckUnitRulePrerequisites(repoRoot, unitName string) (RulePrerequisites, error) {
	var report RulePrerequisites
	if err := specpaths.ValidateTargetName("unit", unitName); err != nil {
		return report, err
	}
	unitPath := filepath.Join(repoRoot, filepath.FromSlash(specpaths.CandidateUnitSpecFileRef(unitName)))
	data, err := os.ReadFile(unitPath)
	if err != nil {
		return report, fmt.Errorf("read %s: %w", unitPath, err)
	}
	fm, _, err := specpaths.ParseFrontmatterFields(string(data))
	if err != nil {
		return report, fmt.Errorf("read %s: %w", unitPath, err)
	}

	refs := map[string]bool{}
	if raw := fm["rule_refs"]; raw != "" && !strings.EqualFold(raw, "none") {
		for _, id := range specpaths.ParseRefList(raw) {
			if err := specpaths.ValidateTargetName("rule", id); err != nil {
				return report, fmt.Errorf("%s rule_refs: %w", unitPath, err)
			}
			refs[id] = true
		}
	}
	globalIDs, err := specpaths.GlobalRuleIDs(repoRoot)
	if err != nil {
		return report, fmt.Errorf("list global rules: %w", err)
	}
	for _, id := range globalIDs {
		refs[id] = true
	}
	ids := make([]string, 0, len(refs))
	for id := range refs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		candidateHash, stableHash, err := ruleLayerHashes(repoRoot, id)
		if err != nil {
			return report, err
		}
		reason := ""
		switch {
		case stableHash == "" && candidateHash == "":
			reason = "rule_refs target does not exist in stable or candidate"
		case stableHash == "":
			if strings.HasPrefix(id, "g_rule_") {
				reason = "global rule exists only in candidate layer — promote it first"
			} else {
				reason = "rule_refs target exists only in candidate layer — promote it first"
			}
		case candidateHash != "" && candidateHash != stableHash:
			candidate, err := clauses.Load(id, filepath.Join(repoRoot, specpaths.RuleCandidateFileRef(id)))
			if err != nil {
				return report, err
			}
			stable, err := clauses.Load(id, filepath.Join(repoRoot, specpaths.RuleStableFileRef(id)))
			if err != nil {
				return report, err
			}
			var gates []clauses.Set
			for _, gate := range []string{"validate", "verify"} {
				baseline, err := validationcache.ReadGateBaseline(repoRoot, "unit", unitName, gate)
				if err != nil {
					return report, err
				}
				gates = append(gates, clauses.Recorded(baseline.Judgments))
			}
			if !clauses.Equivalent(id, candidate, stable, gates...) {
				reason = "candidate content differs from stable — promote the rule first"
			}
		}
		if reason != "" {
			report.Blockers = append(report.Blockers, RulePrerequisite{RuleID: id, Reason: reason})
		}
	}
	return report, nil
}

func ruleLayerHashes(repoRoot, ruleID string) (candidate, stable string, err error) {
	candidate, err = optionalRuleHash(filepath.Join(repoRoot, filepath.FromSlash(specpaths.RuleCandidateFileRef(ruleID))))
	if err != nil {
		return "", "", err
	}
	stable, err = optionalRuleHash(filepath.Join(repoRoot, filepath.FromSlash(specpaths.RuleStableFileRef(ruleID))))
	return candidate, stable, err
}

func optionalRuleHash(path string) (string, error) {
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		return "", nil
	} else if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	hash, err := specpaths.FileHash(path)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	return hash, nil
}
