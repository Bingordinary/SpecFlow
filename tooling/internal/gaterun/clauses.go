package gaterun

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/clauses"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/contenthash"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specpaths"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validationcache"
)

func (r *Run) resetClauses() {
	for k, p := range r.Clauses {
		p.Result = ""
		p.Evidence = ""
		p.Basis = nil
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
			} // Check 5 reports unresolved stable bindings.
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
	owner := "7"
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
	if r.Gate == GateValidate {
		r.carryValidateClauses(root, old, hashes)
		return nil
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

// carryValidateClauses carries each validate Check 7 clause whose rule pins
// and recorded unit-spec basis still hold. A changed or unlocatable basis
// re-runs only that clause; a missing or malformed basis record fails closed
// to every clause of its rule. Any non-main-spec own input or derived surface
// change also fails closed (no recorded clause basis covers it).
func (r *Run) carryValidateClauses(root string, old clauses.Set, hashes map[string]string) {
	if len(r.OwnSpecFiles) == 0 {
		return
	}
	mainPath := r.OwnSpecFiles[0]
	if hashes[mainPath] == "" {
		return
	}
	for _, p := range append(append([]string{}, r.OwnSpecFiles[1:]...), surfaceFiles(r, true)...) {
		h, ok := r.SnapshotHash(root, p)
		if !ok || hashes[p] != strings.TrimPrefix(h, "sha256:") {
			return
		}
	}
	specText, err := contenthash.FileText(filepath.Join(root, filepath.FromSlash(mainPath)))
	if err != nil {
		return
	}
	byRule := map[string][]string{}
	for _, k := range r.Clauses.Keys() {
		rule, _, ok := strings.Cut(k, "/")
		if !ok {
			continue
		}
		byRule[rule] = append(byRule[rule], k)
	}
	for _, keys := range byRule {
		failClosed := false
		for _, k := range keys {
			t := r.Clauses[k]
			p, ok := old[k]
			if !ok {
				continue // a new clause is unset and re-runs
			}
			if !p.Valid() {
				failClosed = true
				break
			}
			if !contenthash.ClauseBasisUsable(p.Basis) {
				failClosed = true
				break
			}
			if !p.Matches(t) || p.Result == "FAIL" {
				continue // changed rule pins and a failed clause re-run
			}
		}
		if failClosed {
			for _, k := range keys {
				t := r.Clauses[k]
				t.Result = ""
				t.Evidence = ""
				t.Basis = nil
				r.Clauses[k] = t
			}
			continue
		}
		for _, k := range keys {
			t := r.Clauses[k]
			p, ok := old[k]
			if !ok || !p.Matches(t) || p.Result == "FAIL" {
				continue
			}
			if len(contenthash.ListMissingDeps(specText, p.Basis)) > 0 {
				continue
			}
			t.Result = p.Result
			t.Evidence = p.Evidence
			t.Basis = append([]string(nil), p.Basis...)
			r.Clauses[k] = t
		}
	}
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
	return r.TargetKind == TargetKindUnit && (s.Kind == SessionKindUnit || s.Kind == SessionKindChecks && stringInSlice(s.CheckKeys, "7"))
}

// The reviewer supplies outcomes and evidence. Only the planner supplies IDs
// and version pins. Never accept a partial assessment as a complete one.
// Unit validate clauses also declare the unit-spec regions their judgment
// relied on; those anchors are resolved now and recorded as dependency pins.
func (r *Run) ClauseReport(root string, s *SessionSpec, text string) (string, clauses.Set, error) {
	if !r.JudgesClauses(s) {
		return text, nil, nil
	}
	requireBasis := r.Gate == GateValidate
	var specText string
	if requireBasis {
		if len(r.OwnSpecFiles) == 0 {
			return "", nil, WrapInputFailure(fmt.Errorf("validate run has no unit main spec for clause basis resolution"))
		}
		data, err := contenthash.FileText(filepath.Join(root, filepath.FromSlash(r.OwnSpecFiles[0])))
		if err != nil {
			return "", nil, WrapInputFailure(fmt.Errorf("read unit spec for clause basis resolution: %w", err))
		}
		specText = data
	}
	type rawClause struct {
		verdict string
		reason  string
	}
	declared := map[string]rawClause{}
	seenClause := map[string]bool{}
	anchors := map[string][]string{}
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		if raw, ok := strings.CutPrefix(line, "Clause: "); ok {
			k, rest, _ := strings.Cut(raw, " ")
			verdict, reason, _ := strings.Cut(rest, " ")
			p, ok := r.Clauses[k]
			if !ok || p.Valid() || seenClause[k] {
				return "", nil, fmt.Errorf("unassigned or duplicate clause %q", k)
			}
			seenClause[k] = true
			declared[k] = rawClause{verdict: verdict, reason: strings.TrimSpace(reason)}
			continue
		}
		if requireBasis {
			if raw, ok := strings.CutPrefix(line, "Clause basis: "); ok {
				k, anchor, found := strings.Cut(raw, "=")
				k = strings.TrimSpace(k)
				anchor = strings.TrimSpace(anchor)
				if !found || k == "" || anchor == "" {
					return "", nil, fmt.Errorf("malformed clause basis line %q — expected `Clause basis: <rule/clause> = <anchor>`", strings.TrimSpace(line))
				}
				p, ok := r.Clauses[k]
				if !ok || p.Valid() {
					return "", nil, fmt.Errorf("unassigned clause basis for %q", k)
				}
				anchors[k] = append(anchors[k], anchor)
				continue
			}
		}
		lines = append(lines, line)
	}
	results := clauses.Set{}
	for k, raw := range declared {
		p, ok := r.Clauses[k]
		if !ok || p.Valid() {
			return "", nil, fmt.Errorf("unassigned or duplicate clause %q", k)
		}
		p.Result = raw.verdict
		p.Evidence = raw.reason
		if !p.Valid() {
			return "", nil, fmt.Errorf("clause %s needs PASS, FAIL or NA and evidence", k)
		}
		if requireBasis {
			if len(anchors[k]) == 0 {
				return "", nil, fmt.Errorf("clause %s requires at least one `Clause basis: %s = <anchor>` line naming the unit-spec region its judgment relied on (or `whole-unit` when the judgment covered the entire spec)", k, k)
			}
			seen := map[string]bool{}
			for _, anchor := range anchors[k] {
				dep, ok := contenthash.ClauseBasisDep(specText, anchor)
				if !ok {
					return "", nil, fmt.Errorf("clause %s basis anchor %q does not resolve in %s — name an existing acceptance item as `item:<id>`, a promise id, a section or narrative-block heading text, or `whole-unit`", k, anchor, r.OwnSpecFiles[0])
				}
				if !seen[dep] {
					seen[dep] = true
					p.Basis = append(p.Basis, dep)
				}
			}
			sort.Strings(p.Basis)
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
		if r.Gate == GateValidate && len(p.Basis) == 0 {
			return nil, fmt.Errorf("clause %s has no recorded unit-spec basis", k)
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
