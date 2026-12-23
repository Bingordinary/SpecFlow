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

func (r *Run) ObjectStatus(states []*SessionState, status map[string]string) map[string]string {
	if len(r.ValidateObjects) == 0 {
		return nil
	}
	failures := map[string]bool{}
	detailed := map[string]bool{}
	for _, state := range states {
		if state.Result == nil || state.Status != SessionAccepted {
			continue
		}
		for id, check := range state.Result.FailedObjects {
			failures[id] = true
			detailed[check] = true
		}
	}
	out := map[string]string{}
	for _, o := range r.ValidateObjects {
		out[o.ID] = "pass"
		if status[o.Check] == "fail" && (!detailed[o.Check] || failures[o.ID]) {
			out[o.ID] = "fail"
		}
	}
	return out
}
