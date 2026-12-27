package specpaths

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// targetNamePattern is the single naming contract for unit names and rule ids
// (tooling/README.md §Target names). Target names are external input used to
// construct repository paths, so every CLI entry that accepts one validates it
// before construction; the gate-run planner, the validation-cache paths, and
// the operation-scope target use this same predicate.
var targetNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

// ValidateTargetName rejects a unit name or rule id that is not a plain
// identifier. This is the boundary that keeps external names out of path
// construction: a name containing a separator, a traversal segment, or
// whitespace is rejected before it can reach CandidateUnitSpecFileRef /
// cacheFilePath and therefore cannot escape its governed directory.
func ValidateTargetName(kind, name string) error {
	switch kind {
	case "unit":
		if !targetNamePattern.MatchString(name) {
			return fmt.Errorf("unit name %q is invalid: expected letters, digits, '_' or '-' starting with a letter or digit", name)
		}
	case "rule":
		if !targetNamePattern.MatchString(name) {
			return fmt.Errorf("rule id %q is invalid: expected letters, digits, '_' or '-' starting with a letter or digit", name)
		}
	default:
		return fmt.Errorf("invalid target kind %q: expected 'unit' or 'rule'", kind)
	}
	return nil
}

// SpecRootDir is the root of the spec tree: unit specs, rule specs, and the
// meta records that describe them. It is the single owner of the tree's
// location — IsSpecDocumentPath judges paths against it and the unit/rule
// path constants below are composed from it, so the location has one spelling.
const SpecRootDir = "docs/specs"

const (
	ModulesRootDir       = SpecRootDir + "/units"
	CandidateDir         = ModulesRootDir + "/candidate"
	StableDir            = ModulesRootDir + "/stable"
	CandidateEvidenceDir = CandidateDir + "/evidence"
	StableEvidenceDir    = StableDir + "/evidence"

	RuleModulesRootDir = SpecRootDir + "/rules"
	RuleCandidateDir   = RuleModulesRootDir + "/candidate"
	RuleStableDir      = RuleModulesRootDir + "/stable"
)

// IsSpecDocumentPath reports whether a canonical repository-relative path lies
// inside the spec tree. Every path under the tree is a spec document — a unit
// or rule spec, an evidence record, or a meta record — and a spec document is
// a reference object, never an implementation code file: a unit's
// implementation surface and affects.files take code paths, and spec documents
// are referenced through affects.evidence_files
// (framework/spec_writing_guide.md §7, §12).
func IsSpecDocumentPath(canonical string) bool {
	return canonical == SpecRootDir || strings.HasPrefix(canonical, SpecRootDir+"/")
}

// CandidateUnitSpecFileRef returns the candidate-layer path of a unit main
// spec. The layer is fully encoded by the path; spec files no longer declare
// a `layer` frontmatter field.
func CandidateUnitSpecFileRef(unit string) string {
	return fmt.Sprintf("%s/unit_%s.md", CandidateDir, unit)
}

// StableUnitSpecFileRef returns the stable-layer path of a unit main spec.
func StableUnitSpecFileRef(unit string) string {
	return fmt.Sprintf("%s/unit_%s.md", StableDir, unit)
}

// RuleCandidateFileRef returns the candidate-layer path of a rule file.
func RuleCandidateFileRef(ruleID string) string {
	return fmt.Sprintf("%s/%s.md", RuleCandidateDir, ruleID)
}

// RuleStableFileRef returns the stable-layer path of a rule file.
func RuleStableFileRef(ruleID string) string {
	return fmt.Sprintf("%s/%s.md", RuleStableDir, ruleID)
}

// ResolveUnitFile resolves a unit logical reference to the current-layer main
// spec file (candidate first, stable fallback). It returns "" when the unit
// exists in no layer. Cache dependency entries for cross-unit references use
// logical references (`unit:<name>`), so a promote of the referenced unit
// does not stale caches that depended on its (unchanged) content.
func ResolveUnitFile(repoRoot, unit string) string {
	for _, ref := range []string{CandidateUnitSpecFileRef(unit), StableUnitSpecFileRef(unit)} {
		p := filepath.Join(repoRoot, filepath.FromSlash(ref))
		if _, err := os.Stat(p); err == nil {
			return filepath.ToSlash(p)
		}
	}
	return ""
}

// LogicalUnitRefForPath maps a unit spec file's physical path to the logical
// reference that carries it: docs/specs/units/<layer>/unit_<name>.md is
// carried as unit:<name>, and
// docs/specs/units/<layer>/evidence/unit_<unit>.md as unit:<unit>:evidence.
// It returns ok=false for any other path or an invalid target name, so callers
// keep a spelling they cannot map instead of guessing a reference.
func LogicalUnitRefForPath(root, p string) (string, bool) {
	p = filepath.ToSlash(strings.TrimSpace(p))
	for _, layerDir := range []string{CandidateDir, StableDir} {
		rest, ok := strings.CutPrefix(p, layerDir+"/")
		if !ok {
			continue
		}
		if name, ok := strings.CutPrefix(rest, "unit_"); ok && strings.HasSuffix(name, ".md") && !strings.Contains(name, "/") {
			name = strings.TrimSuffix(name, ".md")
			if ValidateTargetName("unit", name) != nil {
				return "", false
			}
			return "unit:" + name, true
		}
		rest, ok = strings.CutPrefix(rest, "evidence/")
		if !ok || strings.Contains(rest, "/") || !strings.HasSuffix(rest, ".md") {
			return "", false
		}
		base := strings.TrimSuffix(rest, ".md")
		name, ok := strings.CutPrefix(base, "unit_")
		if !ok || name == "" || ValidateTargetName("unit", name) != nil {
			return "", false
		}
		return "unit:" + name + ":evidence", true
	}
	return "", false
}

// ResolveRuleFile resolves a rule logical reference to its current-layer file
// (candidate first, stable fallback) for both bound and global rules. A
// candidate global rule shadows its stable sibling just like a bound rule, so
// promoting identical content from candidate to stable does not stale a cache
// whose recorded dependency content is unchanged. It returns "" when no rule
// file exists in either layer.
func ResolveRuleFile(repoRoot, ruleID string) string {
	for _, ref := range []string{RuleCandidateFileRef(ruleID), RuleStableFileRef(ruleID)} {
		p := filepath.Join(repoRoot, filepath.FromSlash(ref))
		if _, err := os.Stat(p); err == nil {
			return filepath.ToSlash(p)
		}
	}
	return ""
}

// GlobalRuleIDs lists the current-layer global rule (g_rule_*) ids across the
// candidate and stable layers. A global rule applies to every current-layer
// unit by default and is never declared in a unit's rule_refs. This is the
// single definition of the default global-rule set used by planning,
// freshness, and diagnostics; resolution between a candidate and its stable
// sibling follows ResolveRuleFile.
func GlobalRuleIDs(repoRoot string) ([]string, error) {
	seen := map[string]bool{}
	for _, dir := range []string{RuleCandidateDir, RuleStableDir} {
		entries, err := os.ReadDir(filepath.Join(repoRoot, filepath.FromSlash(dir)))
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, "g_rule_") && strings.HasSuffix(name, ".md") {
				seen[strings.TrimSuffix(name, ".md")] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	sort.Strings(out)
	return out, nil
}
