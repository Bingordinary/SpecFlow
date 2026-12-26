// Package clauses models formal rule terms and the per-gate decisions about them.
package clauses

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specpaths"
	"gopkg.in/yaml.v3"
)

type Term struct {
	ID          string `yaml:"id"`
	When        string `yaml:"applies_when"`
	Requirement string `yaml:"constraint"`
}
type Pin struct {
	Scope      string   `json:"scope"`
	Constraint string   `json:"constraint"`
	Result     string   `json:"result,omitempty"`
	Evidence   string   `json:"evidence,omitempty"`
	Basis      []string `json:"basis,omitempty"`
}
type Set map[string]Pin

var validID = regexp.MustCompile("^[a-z][a-z0-9_]*(\\.[a-z][a-z0-9_]*)*$")

// The final section contains only YAML. Explanatory prose cannot change a pin.
func Parse(rule, text string) (Set, error) {
	parts := strings.Split("\n"+specpaths.NormalizeText(text)+"\n", "\n## Clauses\n")
	if len(parts) != 2 {
		return nil, fmt.Errorf("%s requires exactly one final ## Clauses section", rule)
	}
	var doc struct {
		Terms []Term `yaml:"clauses"`
	}
	dec := yaml.NewDecoder(strings.NewReader(parts[1]))
	dec.KnownFields(true)
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("%s clauses: %w", rule, err)
	}
	if len(doc.Terms) == 0 || dec.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("%s requires one nonempty clauses document", rule)
	}
	out := Set{}
	for _, t := range doc.Terms {
		k := rule + "/" + t.ID
		if !validID.MatchString(t.ID) || strings.TrimSpace(t.When) == "" || strings.TrimSpace(t.Requirement) == "" || out[k].Scope != "" {
			return nil, fmt.Errorf("invalid or duplicate clause %q (requires id, applies_when and constraint)", k)
		}
		out[k] = Pin{Scope: specpaths.HashText([]byte(t.When)), Constraint: specpaths.HashText([]byte(t.Requirement))}
	}
	return out, nil
}
func Load(rule, path string) (Set, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read rule %s: %w", rule, err)
	}
	return Parse(rule, string(data))
}
func Recorded(data string) Set {
	var v struct {
		Clauses Set `json:"rule_clauses"`
	}
	if json.Unmarshal([]byte(data), &v) != nil {
		return nil
	}
	return v.Clauses
}
func (p Pin) Valid() bool {
	return p.Scope != "" && p.Constraint != "" && strings.TrimSpace(p.Evidence) != "" && (p.Result == "PASS" || p.Result == "FAIL" || p.Result == "NA")
}
func (p Pin) Matches(now Pin) bool {
	return p.Valid() && p.Scope == now.Scope && (p.Result == "NA" || p.Constraint == now.Constraint)
}
func (s Set) Keys() []string {
	keys := make([]string, 0, len(s))
	for k := range s {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Changes compares both directions so retired terms cannot leave orphan decisions.
func (s Set) Changes(rule string, now Set) []string {
	var changes []string
	for k, t := range now {
		if !s[k].Matches(t) {
			changes = append(changes, k)
		}
	}
	for k := range s {
		if strings.HasPrefix(k, rule+"/") && now[k].Scope == "" {
			changes = append(changes, k)
		}
	}
	sort.Strings(changes)
	return changes
}

// Equivalent permits publication against a different rule draft only if each
// gate judged the same set of terms and neither consumed a changed requirement.
func Equivalent(rule string, a, b Set, decisions ...Set) bool {
	if len(a) != len(b) {
		return false
	}
	for k, t := range a {
		other, ok := b[k]
		if !ok || t.Scope != other.Scope {
			return false
		}
		if t.Constraint == other.Constraint {
			continue
		}
		if len(decisions) == 0 {
			return false
		}
		for _, s := range decisions {
			if !s[k].Matches(t) || !s[k].Matches(other) {
				return false
			}
		}
	}
	return true
}
