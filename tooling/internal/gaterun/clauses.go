package gaterun

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/clauses"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specpaths"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validationcache"
)

func (r *Run) resetClauses() {
	for k, p := range r.Clauses {
		p.Result = ""
		p.Evidence = ""
		r.Clauses[k] = p
	}
}

// An absence judgment covers the entire unit declaration and, for verify,
// the declared implementation. Supplemental reading is not an ownership claim.
func (r *Run) planClauses(root string) error {
	if r.TargetKind != TargetKindUnit {
		return nil
	}
	r.Clauses = clauses.Set{}
	for _, ref := range r.Refs {
		id, ok := strings.CutPrefix(ref.Ref, "rule:")
		if !ok || ref.Source != SourceDerived {
			continue
		}
		if ref.Resolved == "" {
			if r.Gate == GateValidate && r.Target == TargetStable {
				continue
			} // Check 6 reports unresolved stable bindings.
			return fmt.Errorf("unresolved rule:%s", id)
		}
		terms, err := clauses.Load(id, filepath.Join(root, filepath.FromSlash(ref.Resolved)))
		if err != nil {
			return err
		}
		for k, t := range terms {
			r.Clauses[k] = t
		}
	}
	if len(r.Clauses) == 0 || r.Mode == ModeFull {
		return nil
	}
	before, err := validationcache.ReadGateBaseline(root, r.TargetKind, r.TargetName, r.Gate)
	if err != nil {
		return err
	}
	if !before.Exists || before.Target != r.Target {
		return nil
	}
	owner := "8"
	if r.Gate == GateVerify {
		owner = "unit:" + r.TargetName
	}
	if r.Gate == GateValidate && before.Standards["external"] != r.Standards["external"] {
		return nil
	}
	if stringInSlice(r.RerunKeys, owner) || stringInSlice(before.InvalidatedChecks, owner) {
		return nil
	}
	old := clauses.Recorded(before.Judgments)
	hashes := map[string]string{}
	for _, e := range before.Entries {
		hashes[e.Path] = strings.TrimPrefix(e.Hash, "sha256:")
	}
	for _, p := range append(append([]string{}, r.OwnSpecFiles...), surfaceFiles(r, true)...) {
		h, ok := r.SnapshotHash(root, p)
		if !ok || hashes[p] != strings.TrimPrefix(h, "sha256:") {
			return nil
		}
	}
	for k, t := range r.Clauses {
		p := old[k]
		if p.Matches(t) && p.Result != "FAIL" {
			t.Result = p.Result
			t.Evidence = p.Evidence
			r.Clauses[k] = t
		}
	}
	return nil
}
func (r *Run) ClauseKeys() []string {
	var out []string
	for _, k := range r.Clauses.Keys() {
		if !r.Clauses[k].Valid() {
			out = append(out, k)
		}
	}
	return out
}
func (r *Run) JudgesClauses(s *SessionSpec) bool {
	return r.TargetKind == TargetKindUnit && (s.Kind == SessionKindUnit || s.Kind == SessionKindChecks && stringInSlice(s.CheckKeys, "8"))
}

// The reviewer supplies outcomes and evidence. Only the planner supplies IDs
// and version pins. Never accept a partial assessment as a complete one.
func (r *Run) ClauseReport(s *SessionSpec, text string) (string, clauses.Set, error) {
	if !r.JudgesClauses(s) {
		return text, nil, nil
	}
	var lines []string
	results := clauses.Set{}
	for _, line := range strings.Split(text, "\n") {
		raw, ok := strings.CutPrefix(line, "Clause: ")
		if !ok {
			lines = append(lines, line)
			continue
		}
		k, rest, _ := strings.Cut(raw, " ")
		verdict, reason, _ := strings.Cut(rest, " ")
		p, ok := r.Clauses[k]
		if !ok || p.Valid() || results[k].Valid() {
			return "", nil, fmt.Errorf("unassigned or duplicate clause %q", k)
		}
		p.Result = verdict
		p.Evidence = strings.TrimSpace(reason)
		if !p.Valid() {
			return "", nil, fmt.Errorf("clause %s needs PASS, FAIL or NA and evidence", k)
		}
		results[k] = p
	}
	for _, k := range r.ClauseKeys() {
		if !results[k].Valid() {
			return "", nil, fmt.Errorf("missing clause assessment: %s", k)
		}
	}
	return strings.Join(lines, "\n"), results, nil
}
func (r *Run) CompletedClauses(states []*SessionState, pass bool) (clauses.Set, error) {
	merged := clauses.Set{}
	for k, p := range r.Clauses {
		merged[k] = p
	}
	for _, state := range states {
		if state.Status != SessionAccepted || state.Result == nil {
			continue
		}
		for k, p := range state.Result.Clauses {
			t, ok := merged[k]
			if !ok || t.Valid() || !p.Valid() || t.Scope != p.Scope || t.Constraint != p.Constraint {
				return nil, fmt.Errorf("invalid or duplicate clause judgment %s", k)
			}
			merged[k] = p
		}
	}
	for k, p := range merged {
		if !p.Valid() || pass && p.Result == "FAIL" {
			return nil, fmt.Errorf("unresolved clause %s", k)
		}
	}
	return merged, nil
}

func (r *Run) ClauseRefCurrent(root string, ref Ref) bool {
	rule, ok := strings.CutPrefix(ref.Ref, "rule:")
	if !ok || r.TargetKind != TargetKindUnit {
		return false
	}
	current, err := clauses.Load(rule, specpaths.ResolveRuleFile(root, rule))
	if err != nil {
		return false
	}
	count := 0
	for k, p := range r.Clauses {
		if !strings.HasPrefix(k, rule+"/") {
			continue
		}
		count++
		t := current[k]
		if p.Scope != t.Scope || p.Constraint != t.Constraint && p.Result != "NA" {
			return false
		}
	}
	return count > 0 && count == len(current)
}
