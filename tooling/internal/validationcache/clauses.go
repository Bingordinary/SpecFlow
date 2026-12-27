package validationcache

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/clauses"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specpaths"
)

// Compare current declarations as well as previously judged terms. Both gates
// must notice newly published globals, including a first publication.
func clauseChanges(root string, cache *cacheFile) (map[string][]string, error) {
	previous := clauses.Recorded(cache.Judgments)
	ids, err := specpaths.GlobalRuleIDs(root)
	if err != nil {
		return nil, err
	}
	rules := map[string]bool{}
	for _, id := range ids {
		rules[id] = true
	}
	// Every current-layer global rule is a formal rule. A recorded global ref
	// without a rule file in either layer cannot be a valid supplemental input:
	// it was either removed or never eligible for a unit gate in the first place.
	for _, file := range cache.Files {
		if id, ok := strings.CutPrefix(file.Path, "rule:"); ok && strings.HasPrefix(id, "g_rule_") && !rules[id] {
			return nil, fmt.Errorf("rule:%s: no global rule file", id)
		}
	}
	// Include the current explicit bindings even when a stored entry was
	// accidentally omitted. Unit declarations own the bound rule set.
	main := specpaths.CandidateUnitSpecFileRef(cache.Unit)
	if cache.Target == "stable" {
		main = specpaths.StableUnitSpecFileRef(cache.Unit)
	}
	for _, file := range cache.Files {
		if file.Path != main {
			continue
		}
		data, err := os.ReadFile(resolvePath(root, main))
		if err != nil {
			return nil, err
		}
		fields := specpaths.ReadFrontmatterStringMap(string(data))
		if raw := fields["rule_refs"]; raw != "" && !strings.EqualFold(raw, "none") {
			for _, id := range specpaths.ParseRefList(raw) {
				rules[id] = true
			}
		}
		break
	}
	for key, pin := range previous {
		id, _, ok := strings.Cut(key, "/")
		if !ok || !rules[id] || !pin.Valid() || cache.Result == "pass" && pin.Result == "FAIL" {
			return nil, fmt.Errorf("invalid clause judgment %s", key)
		}
	}
	changes := map[string][]string{}
	for rule := range rules {
		if err := specpaths.ValidateTargetName("rule", rule); err != nil {
			return nil, err
		}
		now, err := clauses.Load(rule, specpaths.ResolveRuleFile(root, rule))
		if err != nil {
			return nil, fmt.Errorf("rule:%s: %w", rule, err)
		}
		if keys := previous.Changes(rule, now); len(keys) > 0 {
			changes["rule:"+rule] = keys
		}
	}
	return changes, nil
}
func checkClauses(root string, cache *cacheFile) string {
	changes, err := clauseChanges(root, cache)
	if err != nil {
		return err.Error()
	}
	var keys []string
	for _, changed := range changes {
		keys = append(keys, changed...)
	}
	if len(keys) == 0 {
		return ""
	}
	sort.Strings(keys)
	return "newly required evidence rule:" + strings.Join(keys, ", rule:")
}
