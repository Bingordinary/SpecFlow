package gaterun

import (
	"fmt"
	"strings"
)

// Focus is a subset of the execution queue, never a different definition of
// complete coverage. A design key must receive its public facts first.
func (r *Run) FocusKeys() []string {
	var keys []string
	for _, ck := range r.Coverage {
		for _, id := range r.Focus {
			if ck.Kind == SessionKindDesign && id == "code:"+ck.File || id == ck.Key || stringInSlice(r.ReportKeys(ck), id) || ck.Kind == SessionKindCode && id == "design:"+r.TargetName+":"+ck.File {
				keys = append(keys, ck.Key)
				break
			}
		}
	}
	return keys
}

// Failure attribution narrows a repair only when a reviewer explicitly
// identifies the complete set of failed objects for the affected check.
func SplitObjectFailures(spec *SessionSpec, text string) (string, map[string]string, error) {
	var lines []string
	var failed map[string]string
	for _, line := range strings.Split(text, "\n") {
		raw, ok := strings.CutPrefix(line, "Failed object: ")
		if !ok {
			lines = append(lines, line)
			continue
		}
		id := strings.TrimSpace(raw)
		if failed == nil {
			failed = map[string]string{}
		}
		if failed[id] != "" {
			return "", nil, fmt.Errorf("duplicate failed object: %s", id)
		}
		for _, obj := range spec.ValidateObjects {
			if obj.ID == id {
				failed[id] = obj.Check
				break
			}
		}
		if failed[id] == "" {
			return "", nil, fmt.Errorf("unassigned failed object: %s", id)
		}
	}
	return strings.Join(lines, "\n"), failed, nil
}

// objectsBoundToCheck returns the finding's affected objects that belong to
// the named check. A finding with no affected objects, or with affected
// objects that cannot all be mapped to their owning check, is reported as
// unbound for that check so callers fall back to every object of the check.
func objectsBoundToCheck(affected []string, check string, objectCheck map[string]string) ([]string, bool) {
	if len(affected) == 0 {
		return nil, true
	}
	seen := map[string]bool{}
	var out []string
	for _, id := range affected {
		owner, ok := objectCheck[id]
		if !ok {
			return nil, true
		}
		if owner != check || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	if len(out) == 0 {
		return nil, true
	}
	return out, false
}

// ObjectStatus projects the retained finding set and the executed sessions'
// object attribution onto the catalog. A check's failure covers every object
// it judges unless the session attributed failed objects or the retained
// findings bind their own AffectedObjects for that check; an unbound finding
// or a finding with no object bound to the check falls back to every object of
// the check. Retained findings include baseline findings kept as "not fixed"
// by a recovery run.
func (r *Run) ObjectStatus(states []*SessionState, retainedFindings []Finding, status map[string]string) map[string]string {
	if len(r.ValidateObjects) == 0 {
		return nil
	}
	failures := map[string]bool{}
	detailed := map[string]bool{}
	bound := map[string]map[string]bool{}
	unbound := map[string]bool{}
	objectCheck := map[string]string{}
	for _, object := range r.ValidateObjects {
		objectCheck[object.ID] = object.Check
	}
	for _, state := range states {
		if state.Result == nil || state.Status != SessionAccepted {
			continue
		}
		for id, check := range state.Result.FailedObjects {
			failures[id] = true
			detailed[check] = true
		}
	}
	for _, finding := range retainedFindings {
		for _, check := range BaselineFindingKeys(finding) {
			objects, unboundForCheck := objectsBoundToCheck(finding.AffectedObjects, check, objectCheck)
			if unboundForCheck {
				unbound[check] = true
				continue
			}
			if bound[check] == nil {
				bound[check] = map[string]bool{}
			}
			for _, id := range objects {
				bound[check][id] = true
			}
		}
	}
	out := map[string]string{}
	for _, o := range r.ValidateObjects {
		out[o.ID] = "pass"
		if status[o.Check] != "fail" {
			continue
		}
		switch {
		case detailed[o.Check]:
			if failures[o.ID] {
				out[o.ID] = "fail"
			}
		case len(bound[o.Check]) > 0 && !unbound[o.Check]:
			if bound[o.Check][o.ID] {
				out[o.ID] = "fail"
			}
		default:
			out[o.ID] = "fail"
		}
	}
	return out
}
