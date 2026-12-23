package gaterun

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/judgments"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validationcache"
)

// plannedWrite is one file a gate-submission transition commits. A record write
// is an immutable content-addressed judgment record published create-only; an
// overwrite write restores its previous bytes when the transition rolls back.
type plannedWrite struct {
	path   string
	data   []byte
	perm   os.FileMode
	record *judgments.PreparedRecord
}

// SubmissionPlan holds every validated side effect of one accepted session.
// PrepareAcceptedSubmission derives and validates all records without touching
// disk; Commit publishes them and rolls every file back if one write fails.
type SubmissionPlan struct {
	repoRoot        string
	run             *Run
	preparedRecords map[string]judgments.Binding
	writes          []plannedWrite
}

// PrepareAcceptedSubmission precomputes and validates every pending record,
// public judgment record, shared-task binding, run-state update, and session
// state write for one accepted session. Any validation error — including a
// snapshot or promise-pin drift — returns before the first write, so the
// caller can record the attempt as rejected with no partial store state.
// Snapshot, promise-pin, and run-state failures are wrapped as InputFailure;
// report-content errors (for example a SpecBasisError or a unit-scan finding
// coverage error) stay unwrapped so the caller records them as report
// rejections the reviewer can correct.
func PrepareAcceptedSubmission(repoRoot string, run *Run, spec *SessionSpec, state *SessionState) (*SubmissionPlan, error) {
	if run == nil || spec == nil || state == nil || state.Result == nil {
		return nil, WrapInputFailure(fmt.Errorf("accepted submission is incomplete"))
	}
	preparedRun := *run
	preparedRun.Records = make(map[string]judgments.Binding, len(run.Records)+len(state.Keys))
	for key, binding := range run.Records {
		preparedRun.Records[key] = binding
	}
	plan := &SubmissionPlan{
		repoRoot:        repoRoot,
		run:             run,
		preparedRecords: map[string]judgments.Binding{},
	}
	preparedPublic := map[string]*judgments.Record{}

	if spec.Kind != SessionKindCross {
		for _, key := range state.Keys {
			ck := preparedRun.CoverageByKey(key)
			if ck == nil || ck.Kind != SessionKindCode {
				continue
			}
			var record judgments.Record
			if _, err := emitJudgmentRecordWith(repoRoot, &preparedRun, *ck, state.Result, state.Report, nil, nil, nil, func(built judgments.Record) (judgments.Reference, error) {
				record = built
				return judgments.Reference{}, nil
			}); err != nil {
				return nil, err
			}
			prepared, err := judgments.Prepare(repoRoot, record)
			if err != nil {
				return nil, WrapInputFailure(err)
			}
			storePath, err := judgments.StoredPath(repoRoot, prepared.Reference)
			if err != nil {
				return nil, WrapInputFailure(err)
			}
			if _, statErr := os.Stat(storePath); statErr == nil {
				if _, err := judgments.Load(repoRoot, prepared.Reference); err != nil {
					return nil, WrapInputFailure(err)
				}
			} else if os.IsNotExist(statErr) {
				recordToPublish := prepared
				plan.writes = append(plan.writes, plannedWrite{path: storePath, record: &recordToPublish})
			} else {
				return nil, WrapInputFailure(statErr)
			}

			task, err := readTask(repoRoot, ck.Task)
			if err != nil {
				return nil, WrapInputFailure(err)
			}
			ref := prepared.Reference
			task.Record = &ref
			taskData, err := json.Marshal(task)
			if err != nil {
				return nil, WrapInputFailure(err)
			}
			taskFile, err := taskPath(repoRoot, task.ID)
			if err != nil {
				return nil, WrapInputFailure(err)
			}
			plan.writes = append(plan.writes, plannedWrite{path: taskFile, data: taskData, perm: 0644})

			binding := judgments.Binding{Reference: prepared.Reference, Layer: preparedRun.Target, Source: "executed"}
			preparedRun.Records[key] = binding
			plan.preparedRecords[key] = binding
			recordCopy := record
			preparedPublic[prepared.Reference.ID] = &recordCopy
		}
	}

	if spec.Kind != SessionKindCross {
		for _, key := range spec.Keys {
			ck := preparedRun.CoverageByKey(key)
			if ck == nil {
				return nil, WrapInputFailure(fmt.Errorf("pending session %q carries coverage key %q that is not in the run", spec.SessionID, key))
			}
			var record judgments.Record
			if ck.Kind == SessionKindCode {
				binding, ok := preparedRun.Records[ck.Key]
				if !ok {
					return nil, WrapInputFailure(fmt.Errorf("pending judgment for %s: public judgment %s carries no canonical store binding", key, ck.Key))
				}
				public, ok := preparedPublic[binding.Reference.ID]
				if !ok {
					loaded, err := judgments.Load(repoRoot, binding.Reference)
					if err != nil {
						return nil, WrapInputFailure(err)
					}
					public = loaded
				}
				record = *public
			} else {
				var refs []judgments.Binding
				if ck.Kind == SessionKindDesign {
					if public, ok := preparedRun.Records[DesignPublicKey(*ck)]; ok {
						refs = append(refs, public)
					}
				}
				keyResult := *state.Result
				if ck.Kind == SessionKindChecks {
					// A pending check-group record is one group's judgment: keep
					// only the group's checks and the findings that affect them,
					// so a joined session cannot project a finding onto another
					// group in a later run.
					keyResult = projectChecksResult(&preparedRun, keyResult, preparedRun.ReportKeys(*ck))
				} else {
					keyResult = KeyResult(*ck, state.Result)
				}
				if _, err := emitJudgmentRecordWith(repoRoot, &preparedRun, *ck, &keyResult, state.Report, refs, nil, preparedPublic, func(built judgments.Record) (judgments.Reference, error) {
					record = built
					return judgments.Reference{}, nil
				}); err != nil {
					return nil, fmt.Errorf("pending judgment for %s: %w", key, err)
				}
			}
			pending, err := buildPendingRecord(repoRoot, &preparedRun, spec, *ck, record)
			if err != nil {
				return nil, WrapInputFailure(fmt.Errorf("pending judgment for %s: %w", key, err))
			}
			data, err := json.Marshal(pending)
			if err != nil {
				return nil, WrapInputFailure(fmt.Errorf("pending judgment for %s: %w", key, err))
			}
			pendingPath, err := pendingKeyPath(repoRoot, &preparedRun, key)
			if err != nil {
				return nil, WrapInputFailure(fmt.Errorf("pending judgment for %s: %w", key, err))
			}
			plan.writes = append(plan.writes, plannedWrite{path: pendingPath, data: data, perm: 0644})
		}
	}

	if len(preparedPublic) > 0 {
		data, err := marshalRun(&preparedRun)
		if err != nil {
			return nil, WrapInputFailure(err)
		}
		runPath, err := runStatePath(repoRoot, preparedRun.RunID)
		if err != nil {
			return nil, WrapInputFailure(err)
		}
		plan.writes = append(plan.writes, plannedWrite{path: runPath, data: data, perm: 0644})
	}

	// A focused review may stop before synthesis. Its contradicting evidence
	// must make the prior pass stale even if the coordinator is interrupted.
	if len(run.Focus) > 0 && spec.Kind != SessionKindCross {
		var keys []string
		for _, f := range state.Result.Findings {
			if f.Severity != "P0" && f.Severity != "P1" {
				continue
			}
			if f.SourceKey != "" {
				keys = append(keys, f.SourceKey)
			}
			keys = append(keys, f.AffectedKeys...)
			if f.SourceKey == "" && len(f.AffectedKeys) == 0 {
				keys = append(keys, spec.CheckKeys...)
			}
		}
		if len(keys) > 0 {
			change, content, err := validationcache.PrepareGateInvalidation(repoRoot, run.TargetKind, run.TargetName, run.Gate, run.Target, dedupeSorted(keys))
			if err != nil {
				return nil, WrapInputFailure(err)
			}
			if content != nil {
				plan.writes = append(plan.writes, plannedWrite{path: filepath.Join(repoRoot, filepath.FromSlash(change.Path)), data: content, perm: 0644})
			}
		}
	}
	sessionData, err := marshalSessionState(state)
	if err != nil {
		return nil, WrapInputFailure(err)
	}
	sessionPath, err := sessionStatePath(repoRoot, preparedRun.RunID, state.SessionID)
	if err != nil {
		return nil, WrapInputFailure(err)
	}
	plan.writes = append(plan.writes, plannedWrite{path: sessionPath, data: sessionData, perm: 0644})
	return plan, nil
}

// Commit writes the prepared submission as one transition. If any write fails,
// every file this commit created or overwrote is restored and any created
// directories are removed; the session state is last so a partial failed
// commit never leaves an accepted state.
func (p *SubmissionPlan) Commit() error {
	type appliedWrite struct {
		path          string
		record        bool
		createdRecord bool
		existed       bool
		untouched     bool
		oldData       []byte
		oldPerm       os.FileMode
		createdDirs   []string
	}
	var applied []appliedWrite
	rollback := func() error {
		var errs []error
		for i := len(applied) - 1; i >= 0; i-- {
			entry := applied[i]
			if !entry.untouched {
				if entry.record {
					if entry.createdRecord {
						if err := os.Remove(entry.path); err != nil && !os.IsNotExist(err) {
							errs = append(errs, fmt.Errorf("rollback remove judgment record %s: %w", entry.path, err))
						}
					}
				} else if entry.existed {
					if err := writeFileAtomic(entry.path, entry.oldData, entry.oldPerm); err != nil {
						errs = append(errs, fmt.Errorf("rollback restore %s: %w", entry.path, err))
					}
				} else if err := os.Remove(entry.path); err != nil && !os.IsNotExist(err) {
					errs = append(errs, fmt.Errorf("rollback remove %s: %w", entry.path, err))
				}
			}
			for _, dir := range entry.createdDirs {
				if err := os.Remove(dir); err != nil && !os.IsNotExist(err) {
					errs = append(errs, fmt.Errorf("rollback remove directory %s: %w", dir, err))
				}
			}
		}
		return errors.Join(errs...)
	}
	fail := func(step error) error {
		if rollbackErr := rollback(); rollbackErr != nil {
			return errors.Join(step, rollbackErr)
		}
		return step
	}

	for _, write := range p.writes {
		entry := appliedWrite{path: write.path, createdDirs: missingDirs(filepath.Dir(write.path))}
		if write.record != nil {
			entry.record = true
			created, err := judgments.PublishPrepared(p.repoRoot, *write.record)
			entry.createdRecord = created
			applied = append(applied, entry)
			if err != nil {
				return fail(fmt.Errorf("publish judgment record %s: %w", write.record.Reference.ID, err))
			}
			continue
		}
		info, err := os.Stat(write.path)
		if err == nil {
			if info.IsDir() {
				entry.untouched = true
				applied = append(applied, entry)
				return fail(fmt.Errorf("write %s: target is a directory", write.path))
			}
			entry.existed = true
			entry.oldPerm = info.Mode().Perm()
			entry.oldData, err = os.ReadFile(write.path)
			if err != nil {
				entry.untouched = true
				applied = append(applied, entry)
				return fail(fmt.Errorf("read %s before commit: %w", write.path, err))
			}
		} else if !os.IsNotExist(err) {
			entry.untouched = true
			applied = append(applied, entry)
			return fail(fmt.Errorf("stat %s before commit: %w", write.path, err))
		}
		if err := writeFileAtomic(write.path, write.data, write.perm); err != nil {
			entry.untouched = true
			applied = append(applied, entry)
			return fail(fmt.Errorf("write %s: %w", write.path, err))
		}
		applied = append(applied, entry)
	}
	if p.run != nil {
		if p.run.Records == nil {
			p.run.Records = map[string]judgments.Binding{}
		}
		for key, binding := range p.preparedRecords {
			p.run.Records[key] = binding
		}
	}
	return nil
}

// missingDirs returns the directories from dir upward that do not yet exist,
// deepest first, so a rollback removes only directories this commit created.
func missingDirs(dir string) []string {
	var missing []string
	for current := filepath.Clean(dir); ; {
		if _, err := os.Stat(current); err == nil {
			break
		} else if !os.IsNotExist(err) {
			break
		}
		missing = append(missing, current)
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
		current = parent
	}
	return missing
}
