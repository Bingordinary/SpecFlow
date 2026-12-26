package gaterun

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/contenthash"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/judgments"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/localstate"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specpaths"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specvalidation"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validatekeys"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validationcache"
)

// PendingDirectory is the local-state tree that keeps accepted session
// judgments durable before a gate run finalizes. A pending record never
// satisfies fresh or promote; it is only a carry source for a later plan whose
// snapshot still holds the exact evidence the judgment read.
const PendingDirectory = "meta/pending_judgments"

const pendingSchemaVersion = 1

// PendingRecord is one accepted coverage key's provisional judgment. It is
// keyed by the target, layer, and coverage key; a newer accepted result for the
// same key replaces it. The embedded judgment record carries the same
// dependency pins a canonical record would carry, so the reuse precondition is
// identical to the delta planner's carry precondition.
type PendingRecord struct {
	// Only a focused judgment accepted against this same blocking baseline
	// can count as its required re-execution. Invalidation retires the key.
	ReviewedBaseline string           `json:"reviewed_baseline,omitempty"`
	SchemaVersion    int              `json:"schema_version"`
	Gate             string           `json:"gate"`
	TargetKind       string           `json:"target_kind"`
	TargetName       string           `json:"target_name"`
	Layer            string           `json:"layer"`
	Key              string           `json:"key"`
	SessionID        string           `json:"session_id"`
	SessionKeys      []string         `json:"session_keys"`
	Record           judgments.Record `json:"record"`
	// PublicBinding is the canonical store binding a public code judgment was
	// accepted under. Import verifies that record before reusing it, so an
	// explicitly invalidated public judgment never returns through the pending
	// store. It is nil for every non-public key.
	PublicBinding *judgments.Binding `json:"public_binding,omitempty"`
	// ObjectKeys are the validate object ids the session was assigned for this
	// check group. A check-group verdict is holistic over its assigned object
	// batch, so the import must prove the pending session judged every object
	// the new plan re-runs. Empty for every non-check key.
	ObjectKeys []string `json:"object_keys,omitempty"`
	// FilePresence records whether each `file:` read of those objects existed
	// when the judgment was accepted. File-presence objects change when a file
	// appears or disappears without a spec edit, so the object id alone cannot
	// prove the evidence unchanged.
	FilePresence map[string]bool `json:"file_presence,omitempty"`
	CreatedAt    string          `json:"created_at"`
}

func blockingBaselineDigest(b *validationcache.GateBaseline) string {
	if b == nil || !b.Exists || b.Judgments == "" || (!b.Blocking && len(b.InvalidatedChecks) == 0) {
		return ""
	}
	return judgments.Digest([]byte(b.Judgments))
}

func pendingTargetDir(repoRoot string, run *Run) (string, error) {
	return localstate.Path(repoRoot, PendingDirectory, run.Gate, run.TargetKind, run.TargetName, run.Target)
}

func pendingKeyPath(repoRoot string, run *Run, key string) (string, error) {
	dir, err := pendingTargetDir(repoRoot, run)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(dir, hex.EncodeToString(sum[:])+".json"), nil
}

// buildPendingRecord derives one accepted session key's pending record without
// writing it. It shares derived pins with SaveJudgment through the judgment
// record the submission already prepared, so the pending result and a later
// finalized record can never disagree about the evidence a key depends on.
func buildPendingRecord(repoRoot string, run *Run, spec *SessionSpec, ck CoverageKey, record judgments.Record) (PendingRecord, error) {
	pending := PendingRecord{
		SchemaVersion: pendingSchemaVersion,
		Gate:          run.Gate,
		TargetKind:    run.TargetKind,
		TargetName:    run.TargetName,
		Layer:         run.Target,
		Key:           ck.Key,
		SessionID:     spec.SessionID,
		SessionKeys:   append([]string(nil), spec.Keys...),
		Record:        record,
		CreatedAt:     time.Now().UTC().Format(timestampLayout),
	}
	if stringInSlice(run.FocusKeys(), ck.Key) {
		b, err := validationcache.ReadGateBaseline(repoRoot, run.TargetKind, run.TargetName, run.Gate)
		if err != nil {
			return PendingRecord{}, err
		}
		pending.ReviewedBaseline = blockingBaselineDigest(b)
	}
	if ck.Kind == SessionKindCode {
		binding, ok := run.Records[ck.Key]
		if !ok {
			return PendingRecord{}, fmt.Errorf("public judgment %s carries no canonical store binding", ck.Key)
		}
		pending.PublicBinding = &binding
	}
	if ck.Kind == SessionKindChecks && run.Gate == GateValidate && run.TargetKind == TargetKindUnit {
		objects := pendingAssignedObjects(ck, spec.ValidateObjects)
		if len(objects) > 0 {
			pending.ObjectKeys = make([]string, 0, len(objects))
			pending.FilePresence = map[string]bool{}
			for _, object := range objects {
				pending.ObjectKeys = append(pending.ObjectKeys, object.ID)
				for _, read := range object.Reads {
					if !strings.HasPrefix(read, "file:") {
						continue
					}
					path := strings.TrimPrefix(read, "file:")
					if path == "" {
						continue
					}
					pending.FilePresence[path] = fileExists(filepath.Join(repoRoot, filepath.FromSlash(path)))
				}
			}
			if len(pending.FilePresence) == 0 {
				pending.FilePresence = nil
			}
		}
	}
	return pending, nil
}

// LoadPending reads one key's pending judgment. A missing record is (nil,false,nil).
func LoadPending(repoRoot string, run *Run, key string) (*PendingRecord, bool, error) {
	path, err := pendingKeyPath(repoRoot, run, key)
	if err != nil {
		return nil, false, err
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var pending PendingRecord
	if err := json.Unmarshal(data, &pending); err != nil {
		return nil, false, fmt.Errorf("read pending judgment %s: %w", path, err)
	}
	if pending.SchemaVersion != pendingSchemaVersion || pending.Gate != run.Gate || pending.TargetKind != run.TargetKind ||
		pending.TargetName != run.TargetName || pending.Layer != run.Target || pending.Key != key {
		return nil, false, fmt.Errorf("pending judgment %s does not match this target", path)
	}
	return &pending, true, nil
}

// ListPending returns every readable pending record for this target. An
// unreadable or mismatched file is skipped: it can only be stale local state,
// and the key simply re-runs.
func ListPending(repoRoot string, run *Run) ([]*PendingRecord, error) {
	dir, err := pendingTargetDir(repoRoot, run)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []*PendingRecord
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		var pending PendingRecord
		if err := json.Unmarshal(data, &pending); err != nil {
			continue
		}
		if pending.SchemaVersion != pendingSchemaVersion || pending.Gate != run.Gate || pending.TargetKind != run.TargetKind ||
			pending.TargetName != run.TargetName || pending.Layer != run.Target {
			continue
		}
		out = append(out, &pending)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

// DeletePendingForRun removes the target's pending records after a finalize
// publishes the durable cache or failure record. The cache is now the baseline;
// no pending result can add information to it.
func DeletePendingForRun(repoRoot string, run *Run) error {
	dir, err := pendingTargetDir(repoRoot, run)
	if err != nil {
		return err
	}
	return os.RemoveAll(dir)
}

// DeletePendingTarget removes one target's pending tree. It is the cleanup
// entry for a retired target and the `clean` sweep.
func DeletePendingTarget(repoRoot, gate, targetKind, targetName, layer string) error {
	dir, err := localstate.Path(repoRoot, PendingDirectory, gate, targetKind, targetName, layer)
	if err != nil {
		return err
	}
	return os.RemoveAll(dir)
}

// ImportPending turns every pending result whose evidence pins still hold into
// an accepted session state for the new run. A key is imported independently:
// a changed group re-runs while an unchanged group carries. A key the plan
// explicitly forces with --rerun is never imported: the user asked for a fresh
// execution, and a pending result is exactly what that override must replace.
// Over a failure-record or invalidated baseline, a key/group intersecting the
// baseline's mandatory execution set (failed local judgments, mapped
// invalidations, finding-bound checks) is skipped as well, while unaffected
// required keys/groups still import.
// A unit validate check-group record must cover every group check the new run
// does not carry; a partial delta record re-runs its group instead of closing
// the whole-group coverage key without verdicts. The returned states must be
// written under the new run id by the planner.
func ImportPending(repoRoot string, run *Run) ([]*SessionState, []string, error) {
	mandatory, rejectReason, ok := pendingMustExecuteKeys(repoRoot, run)
	if !ok {
		return nil, []string{rejectReason}, nil
	}
	pending, err := ListPending(repoRoot, run)
	if err != nil {
		return nil, nil, err
	}
	if len(pending) == 0 {
		return nil, nil, nil
	}
	var baseline string
	if len(mandatory) > 0 {
		b, err := validationcache.ReadGateBaseline(repoRoot, run.TargetKind, run.TargetName, run.Gate)
		if err != nil {
			return nil, nil, err
		}
		baseline = blockingBaselineDigest(b)
	}
	byKey := map[string]*PendingRecord{}
	for _, record := range pending {
		byKey[record.Key] = record
	}

	// Code keys publish the canonical public record a design key consumes. They
	// are imported first so a design import can prove its public dependency.
	order := make([]CoverageKey, 0, len(run.Coverage))
	for _, ck := range run.Coverage {
		if ck.Kind == SessionKindCode {
			order = append(order, ck)
		}
	}
	for _, ck := range run.Coverage {
		if ck.Kind != SessionKindCode {
			order = append(order, ck)
		}
	}

	imported := map[string]*SessionState{}
	var states []*SessionState
	codeRefs := map[string]judgments.Reference{}
	skipped := 0
	skipReasons := map[string]int{}
	var forced []string
	for _, ck := range order {
		if stringInSlice(run.CarriedKeys, ck.Key) {
			continue
		}
		record, ok := byKey[ck.Key]
		if !ok {
			continue
		}
		if explicitRerunKey(run, ck) {
			forced = append(forced, ck.Key)
			continue
		}
		if pendingKeyMustExecute(run, ck, mandatory) && (baseline == "" || record.ReviewedBaseline != baseline) {
			skipped++
			skipReasons["the failure baseline requires this judgment to execute"]++
			continue
		}
		if err := pendingImportable(repoRoot, run, ck, record, imported, codeRefs); err != nil {
			skipped++
			skipReasons[err.Error()]++
			continue
		}
		state, err := pendingSessionState(run, ck, record, imported)
		if err != nil {
			skipped++
			skipReasons[err.Error()]++
			continue
		}
		imported[ck.Key] = state
		states = append(states, state)
		if ck.Kind == SessionKindCode {
			ref, err := judgments.Save(repoRoot, record.Record)
			if err != nil {
				return nil, nil, fmt.Errorf("publish imported public judgment %s: %w", ck.Key, err)
			}
			codeRefs[ck.Key] = ref
			run.Records[ck.Key] = judgments.Binding{Reference: ref, Layer: run.Target, Source: "imported"}
		}
	}
	bySource := map[string][]string{}
	for _, state := range states {
		source, _, _ := strings.Cut(state.ImportedFrom, "/")
		bySource[source] = append(bySource[source], strings.Join(state.Keys, ","))
	}
	sources := make([]string, 0, len(bySource))
	for source := range bySource {
		sources = append(sources, source)
	}
	sort.Strings(sources)
	var notices []string
	for _, source := range sources {
		keys := bySource[source]
		sort.Strings(keys)
		notices = append(notices, fmt.Sprintf("imported %d pending judgment(s) from %s: %s", len(keys), source, strings.Join(keys, ", ")))
	}
	if skipped > 0 {
		reasons := make([]string, 0, len(skipReasons))
		for reason, count := range skipReasons {
			reasons = append(reasons, fmt.Sprintf("%dx %s", count, reason))
		}
		sort.Strings(reasons)
		notices = append(notices, fmt.Sprintf("%d pending judgment(s) did not match the new snapshot and will be re-run: %s", skipped, strings.Join(reasons, "; ")))
	}
	if len(forced) > 0 {
		sort.Strings(forced)
		notices = append(notices, fmt.Sprintf("explicit --rerun coverage key(s) will re-run instead of importing pending judgments: %s", strings.Join(forced, ", ")))
	}
	return states, notices, nil
}

// pendingMustExecuteKeys derives the judgments a failure-record or invalidated
// baseline requires the new plan to execute rather than import: every failed
// local judgment, every mapped persisted invalidation, and every check or
// relationship a baseline P0/P1 finding binds to. A clean pass baseline has no
// mandatory set. A failure baseline whose structured state cannot be read or
// whose failed/invalidated/finding key does not map to the current surface
// fails closed and imports nothing.
func pendingMustExecuteKeys(repoRoot string, run *Run) (map[string]bool, string, bool) {
	before, err := validationcache.ReadGateBaseline(repoRoot, run.TargetKind, run.TargetName, run.Gate)
	if err != nil || !before.Exists {
		return nil, "", true
	}
	failure := before.Blocking || before.Result == "fail"
	if !failure && len(before.InvalidatedChecks) == 0 {
		return nil, "", true
	}
	state, err := validatedJudgmentState(before)
	if err != nil {
		return nil, "pending judgments not imported: the failure baseline has no usable judgment state", false
	}
	d, err := NewDerivation(repoRoot)
	if err != nil {
		return nil, "pending judgments not imported: the current surface cannot be derived: " + err.Error(), false
	}
	current, err := d.currentGateKeys(run)
	if err != nil {
		return nil, "pending judgments not imported: the current surface cannot be derived: " + err.Error(), false
	}
	currentSet := map[string]bool{}
	for _, key := range current {
		currentSet[key] = true
	}
	for _, ck := range run.Coverage {
		currentSet[ck.Key] = true
		for _, key := range run.ReportKeys(ck) {
			currentSet[key] = true
		}
	}
	if classifyRun(run) == classUnitValidate {
		for _, group := range unitValidateGroups() {
			currentSet[group.ID] = true
			for _, check := range group.Checks {
				currentSet[check] = true
			}
		}
	}
	mandatory := map[string]bool{}
	add := func(raw string) bool {
		if raw == "" || raw == CrossKey || IsRelationshipKey(raw) {
			return true
		}
		if currentSet[raw] {
			mandatory[raw] = true
			return true
		}
		if key, ok := normalizeGateKey(run, raw, currentSet); ok {
			mandatory[key] = true
			return true
		}
		return false
	}
	for key, status := range state.LogicalStatus {
		if status != "fail" {
			continue
		}
		if !add(key) {
			return nil, fmt.Sprintf("pending judgments not imported: failed judgment %q does not map to the current surface", key), false
		}
	}
	for _, raw := range before.InvalidatedChecks {
		if !add(raw) {
			return nil, fmt.Sprintf("pending judgments not imported: invalidated judgment %q does not map to the current surface", raw), false
		}
	}
	for _, finding := range state.Findings {
		if finding.Severity != "P0" && finding.Severity != "P1" {
			continue
		}
		for _, key := range BaselineFindingKeys(finding) {
			if !add(key) {
				return nil, fmt.Sprintf("pending judgments not imported: baseline finding %q binds %q, which does not map to the current surface", finding.ID, key), false
			}
		}
	}
	return mandatory, "", true
}

// pendingKeyMustExecute reports whether a pending coverage key must not stand
// in for execution under the failure baseline. A unit validate check-group key
// is a whole-group judgment: if any check the new plan requires from that group
// is mandatory, the whole group re-runs. Every other gate judges its coverage
// key directly.
func pendingKeyMustExecute(run *Run, ck CoverageKey, mandatory map[string]bool) bool {
	if len(mandatory) == 0 {
		return false
	}
	if mandatory[ck.Key] {
		return true
	}
	for _, key := range run.ReportKeys(ck) {
		if stringInSlice(run.CarriedKeys, key) {
			continue
		}
		if mandatory[key] {
			return true
		}
	}
	return false
}

// explicitRerunKey reports whether the plan explicitly forces this coverage
// key to execute. --rerun is the user's force-execution override, so a pending
// judgment must not stand in for it. Verify names the coverage key directly
// (possibly through a short item/file spelling); unit validate names a check,
// which forces every object of that check and therefore its whole group.
func explicitRerunKey(run *Run, ck CoverageKey) bool {
	currentSet := map[string]bool{}
	for _, entry := range run.Coverage {
		currentSet[entry.Key] = true
	}
	for _, raw := range run.RerunKeys {
		key := raw
		if run.Gate == GateVerify && run.TargetKind == TargetKindUnit {
			if normalized, ok := normalizeGateKey(run, raw, currentSet); ok {
				key = normalized
			}
		}
		if key == ck.Key {
			return true
		}
		if ck.Kind == SessionKindChecks && classifyRun(run) == classUnitValidate && stringInSlice(groupChecks(ck.Key), key) {
			return true
		}
	}
	return false
}

// pendingAssignedObjects selects the objects one check-group session was
// assigned within its coverage key. A joined session carries the union of its
// groups' objects; each pending record must keep only its own group's batch.
func pendingAssignedObjects(ck CoverageKey, objects []validatekeys.Key) []validatekeys.Key {
	var out []validatekeys.Key
	for _, object := range objects {
		if validateObjectGroup(object) == ck.Key {
			out = append(out, object)
		}
	}
	return out
}

// pendingRequiredObjects lists the objects the new plan requires a pending
// check-group judgment to have judged: every group object for a full plan, and
// the object batch the partial plan re-runs for a delta/repair plan.
func pendingRequiredObjects(run *Run, ck CoverageKey) []validatekeys.Key {
	partial := run.IsPartial()
	rerun := map[string]bool{}
	if partial {
		for _, key := range run.RerunObjects {
			rerun[key] = true
		}
	}
	var out []validatekeys.Key
	for _, object := range run.ValidateObjects {
		if validateObjectGroup(object) != ck.Key {
			continue
		}
		if partial && !rerun[object.ID] {
			continue
		}
		out = append(out, object)
	}
	return out
}

// pendingObjectsImportable proves the pending check-group judgment covers the
// new plan's object batch and that every file-presence object it must cover
// still has the recorded existence. A pending record without object scope is
// stale by construction and re-runs.
func pendingObjectsImportable(repoRoot string, required []validatekeys.Key, pending *PendingRecord) error {
	if len(required) == 0 {
		return nil
	}
	known := map[string]bool{}
	for _, id := range pending.ObjectKeys {
		known[id] = true
	}
	for _, object := range required {
		if !known[object.ID] {
			return fmt.Errorf("pending check-group judgment does not cover object %q", object.ID)
		}
	}
	for _, object := range required {
		for _, read := range object.Reads {
			if !strings.HasPrefix(read, "file:") {
				continue
			}
			path := strings.TrimPrefix(read, "file:")
			if path == "" {
				continue
			}
			want := fileExists(filepath.Join(repoRoot, filepath.FromSlash(path)))
			got, ok := pending.FilePresence[path]
			if !ok || got != want {
				return fmt.Errorf("file presence changed for %s", path)
			}
		}
	}
	return nil
}

// pendingUnitScanRowsMatch proves the pending session judged exactly the row
// set this plan assigns. The record's merged row pins are always the full
// catalog because buildUnitScanRows merges carried rows into them, so they
// cannot prove the session's own scope; the result's Rows is the set the
// reviewer actually judged. A row-scoped report must not stand in for a full
// scan, and a full report must not be narrowed into a row-scoped run: either
// mismatch would let coverage close now and make gate-finalize reject the
// imported result after no session can repair it.
func pendingUnitScanRowsMatch(run *Run, catalog []UnitScanRow, judged []ScanRowResult) error {
	want := map[string]bool{}
	if len(run.ScanRows) > 0 {
		for _, id := range run.ScanRows {
			want[id] = true
		}
	} else {
		for _, row := range catalog {
			want[row.ID] = true
		}
	}
	got := map[string]bool{}
	for _, row := range judged {
		got[row.ID] = true
	}
	if len(got) != len(judged) {
		return fmt.Errorf("pending unit-scan judgment declares a row more than once")
	}
	var missing, foreign []string
	for id := range want {
		if !got[id] {
			missing = append(missing, id)
		}
	}
	for id := range got {
		if !want[id] {
			foreign = append(foreign, id)
		}
	}
	if len(missing) == 0 && len(foreign) == 0 {
		return nil
	}
	sort.Strings(missing)
	sort.Strings(foreign)
	var parts []string
	if len(missing) > 0 {
		parts = append(parts, "not judged: "+strings.Join(missing, ", "))
	}
	if len(foreign) > 0 {
		parts = append(parts, "outside this plan's assigned rows: "+strings.Join(foreign, ", "))
	}
	return fmt.Errorf("pending unit-scan judgment row set does not match this plan's assigned rows (%s)", strings.Join(parts, "; "))
}

// projectChecksResult narrows a check-group result to the checks the pending
// record may carry. A joined session's result or a prior run's wider group
// judgment can contain checks the new plan carries from the baseline; keeping
// them would let stale verdicts or findings override the carried status. A
// finding that survives keeps only its in-scope affected keys; one that affects
// no in-scope check is dropped.
func projectChecksResult(run *Run, result SessionResult, allowed []string) SessionResult {
	allow := map[string]bool{}
	for _, key := range allowed {
		if !stringInSlice(run.CarriedKeys, key) {
			allow[key] = true
		}
	}
	verdicts := map[string]string{}
	for key, verdict := range result.Verdicts {
		if allow[key] {
			verdicts[key] = verdict
		}
	}
	projected := map[string]string{}
	for id, check := range result.FailedObjects {
		if allow[check] {
			projected[id] = check
		}
	}
	result.FailedObjects = projected
	if !allow["8"] {
		result.Clauses = nil
	}
	result.Verdicts = verdicts
	status := map[string]string{}
	for key, verdict := range verdicts {
		status[key] = statusForVerdict(verdict)
	}
	result.EffectiveStatus = status
	analysis := map[string]string{}
	for key, value := range result.Analysis {
		if allow[key] {
			analysis[key] = value
		}
	}
	if len(analysis) == 0 {
		result.Analysis = nil
	} else {
		result.Analysis = analysis
	}
	var findings []Finding
	for _, finding := range result.Findings {
		keys := map[string]bool{}
		if finding.SourceKey != "" {
			keys[finding.SourceKey] = true
		}
		for _, key := range finding.AffectedKeys {
			keys[key] = true
		}
		kept := map[string]bool{}
		for key := range keys {
			if allow[key] {
				kept[key] = true
			}
		}
		if len(kept) == 0 {
			continue
		}
		if !allow[finding.SourceKey] {
			rest := make([]string, 0, len(kept))
			for key := range kept {
				if key != finding.SourceKey {
					rest = append(rest, key)
				}
			}
			sort.Strings(rest)
			if len(rest) > 0 {
				finding.SourceKey = rest[0]
			}
		}
		delete(kept, finding.SourceKey)
		finding.AffectedKeys = sortedStrings(kept)
		findings = append(findings, finding)
	}
	result.Findings = findings
	return result
}

func sortedStrings(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for value := range set {
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func pendingImportable(repoRoot string, run *Run, ck CoverageKey, pending *PendingRecord, imported map[string]*SessionState, codeRefs map[string]judgments.Reference) error {
	if ck.Kind == SessionKindUnit || ck.Kind == SessionKindChecks && ck.Key == "external" {
		var result SessionResult
		if err := json.Unmarshal(pending.Record.Result, &result); err != nil {
			return err
		}
		if len(result.Clauses) != len(run.ClauseKeys()) {
			return fmt.Errorf("clause coverage changed")
		}
		var specText string
		if run.Gate == GateValidate {
			if len(run.OwnSpecFiles) == 0 {
				return fmt.Errorf("clause basis has no unit main spec")
			}
			data, err := contenthash.FileText(filepath.Join(repoRoot, filepath.FromSlash(run.OwnSpecFiles[0])))
			if err != nil {
				return fmt.Errorf("clause basis input unreadable: %w", err)
			}
			specText = data
		}
		for _, k := range run.ClauseKeys() {
			if !result.Clauses[k].Matches(run.Clauses[k]) || result.Clauses[k].Constraint != run.Clauses[k].Constraint {
				return fmt.Errorf("clause changed: %s", k)
			}
			if run.Gate == GateValidate {
				if !contenthash.ClauseBasisUsable(result.Clauses[k].Basis) || len(contenthash.ListMissingDeps(specText, result.Clauses[k].Basis)) > 0 {
					return fmt.Errorf("clause basis changed or missing: %s", k)
				}
			}
		}
	}
	if pending.Record.Protocol != recordStandard(run, ck) {
		return fmt.Errorf("judging standard changed")
	}
	if len(pending.Record.Coverage) != 1 || pending.Record.Coverage[0] != ck.Key {
		return fmt.Errorf("pending record covers a different key")
	}
	if ck.Kind == SessionKindCode {
		// A public judgment is a canonical store record. Reuse it only while
		// that record still verifies: an explicit gate-invalidate --judgment
		// marker must not be bypassed by a pending copy.
		if pending.PublicBinding == nil {
			return fmt.Errorf("public judgment carries no canonical store binding")
		}
		if err := judgments.Verify(repoRoot, &pending.Record, pending.PublicBinding.Reference, run.Target); err != nil {
			return fmt.Errorf("public judgment is no longer reusable: %w", err)
		}
	}
	if ck.Kind == SessionKindChecks {
		// A validate check-group coverage key is a whole-group judgment. A
		// delta session may judge only the objects that re-ran, so its pending
		// result can be a proper subset of the group's checks and objects.
		// Import it only when it covers every check and object the new run must
		// execute; a check the new run carries gets its status from the carried
		// baseline, but a required check or object with no verdict must re-run
		// instead of being defaulted to pass by the synthesis closure.
		var result SessionResult
		if err := json.Unmarshal(pending.Record.Result, &result); err != nil {
			return fmt.Errorf("decode pending check-group result: %w", err)
		}
		for _, key := range run.ReportKeys(ck) {
			if stringInSlice(run.CarriedKeys, key) {
				continue
			}
			if strings.TrimSpace(result.Verdicts[key]) == "" {
				return fmt.Errorf("pending check-group judgment does not cover check %q", key)
			}
		}
		if err := pendingObjectsImportable(repoRoot, pendingRequiredObjects(run, ck), pending); err != nil {
			return err
		}
	}
	unit := ck.Unit
	for _, dep := range pending.Record.Dependencies {
		if strings.HasPrefix(dep.Path, "rule:") && run.TargetKind == TargetKindUnit {
			continue
		}
		if dep.Promise != "" {
			scope := dep.Scope
			if scope == "" {
				scope = specvalidation.PromiseScopeForLayer(run.Target)
			}
			current, issues := specvalidation.PromiseFingerprintsForScope(repoRoot, scope)
			if len(issues) > 0 {
				return fmt.Errorf("promise graph: %s", strings.Join(issues, "; "))
			}
			if current[dep.Promise] != dep.Fingerprint {
				return fmt.Errorf("promise %s changed", dep.Promise)
			}
			continue
		}
		hashRef := dep.Path
		if !isLogicalRef(dep.Path) {
			canonical, err := judgments.ResolveInputPath(repoRoot, dep, unit, run.Target)
			if err != nil {
				return err
			}
			hashRef = canonical
		}
		hash, ok := run.SnapshotHash(repoRoot, hashRef)
		if !ok || hash == "" {
			return fmt.Errorf("input %s is absent from the new snapshot", dep.Path)
		}
		if dep.Hash != "" && hash != dep.Hash {
			return fmt.Errorf("input %s changed", dep.Path)
		}
		if len(dep.Deps) > 0 {
			physical, err := judgments.ResolveInputPath(repoRoot, dep, unit, run.Target)
			if err != nil {
				return err
			}
			data, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(physical)))
			if err != nil {
				return fmt.Errorf("read input %s: %w", physical, err)
			}
			if !contenthash.DepsPresent(specpaths.NormalizeText(string(data)), dep.Deps) {
				return fmt.Errorf("input %s dependency changed", physical)
			}
		}
	}
	// The pending record must also have read every input the key currently
	// requires. Checking only its own old pins would let a judgment made over a
	// smaller surface stand in for one the new plan requires (for example, a
	// directory implementation_surface that gained a file).
	missing, newlyRequired, err := judgments.NewlyRequiredEvidence(repoRoot, unit, run.Target, pending.Record, pendingRequiredInputs(repoRoot, run, ck))
	if err != nil {
		return err
	}
	if newlyRequired {
		return fmt.Errorf("the key now requires evidence the pending judgment never read: %s", missing)
	}
	if ck.Kind == SessionKindUnit {
		// A unit-scan conclusion carries row bookkeeping. Every row's own
		// evidence pins must still hold: the record-level dependency loop above
		// does not cover the rows.
		dead, err := judgments.DeadUnitScanRows(repoRoot, &pending.Record, run.Target)
		if err != nil {
			return fmt.Errorf("pending unit-scan judgment: %w", err)
		}
		if len(dead) > 0 {
			return fmt.Errorf("pending unit-scan judgment has stale row(s): %s", strings.Join(dead, ", "))
		}
		// A row-scoped delta report covers only its assigned subset and cannot
		// stand in for the complete scan a new run requires; import only a
		// report whose judged row set is exactly the row set this plan assigns.
		// The record's merged row pins are always the full catalog (carried rows
		// included), so the session's own scope must come from Result.Rows.
		catalog, err := UnitScanRowCatalog(repoRoot, run)
		if err != nil {
			return err
		}
		if len(pending.Record.Rows) != len(catalog) {
			return fmt.Errorf("unit-scan row set is incomplete")
		}
		seen := map[string]bool{}
		for _, row := range pending.Record.Rows {
			seen[row.ID] = true
		}
		for _, row := range catalog {
			if !seen[row.ID] {
				return fmt.Errorf("unit-scan row set is incomplete")
			}
		}
		var judged SessionResult
		if err := json.Unmarshal(pending.Record.Result, &judged); err != nil {
			return fmt.Errorf("decode pending unit-scan result: %w", err)
		}
		if err := pendingUnitScanRowsMatch(run, catalog, judged.Rows); err != nil {
			return err
		}
	}
	if ck.Kind == SessionKindDesign {
		publicKey := DesignPublicKey(ck)
		if _, ok := imported[publicKey]; !ok {
			return fmt.Errorf("public code judgment %s is not importable", publicKey)
		}
		for _, ref := range pending.Record.References {
			canonical, ok := codeRefs[publicKey]
			if !ok || canonical.ID != ref.Reference.ID {
				return fmt.Errorf("public code judgment changed")
			}
		}
	}
	return nil
}

// pendingRequiredInputs returns the evidence a pending key must have read under
// the new plan. A verify run's manifest-supplied inputs are background
// evidence: a newly supplied file re-runs nothing, so those entries are
// excluded from the required set. Validate treats a newly declared input as a
// coverage change (delta.go covers the full scope), so its group read set keeps
// them.
func pendingRequiredInputs(repoRoot string, run *Run, ck CoverageKey) []string {
	if run.Gate != GateVerify || run.TargetKind != TargetKindUnit {
		return coverageReadRefs(repoRoot, run, ck)
	}
	return coverageReadRefsFor(repoRoot, run, ck, false)
}

func pendingSessionState(run *Run, ck CoverageKey, pending *PendingRecord, imported map[string]*SessionState) (*SessionState, error) {
	var result SessionResult
	if err := json.Unmarshal(pending.Record.Result, &result); err != nil {
		return nil, fmt.Errorf("decode pending result: %w", err)
	}
	if ck.Kind == SessionKindChecks {
		// The imported state is a single coverage key's judgment over the
		// checks the new plan still requires. A check that carries from the
		// baseline and a finding that affects only carried checks must not
		// travel, or the carried status would be overwritten and the final
		// synthesis would be forced to dispose stale evidence.
		result = projectChecksResult(run, result, run.ReportKeys(ck))
		result.BaselineDispositions = nil
	}
	sessionID := SessionID([]string{ck.Key})
	result.SessionID = sessionID
	result.Kind = ck.Kind
	data, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	state := &SessionState{
		SessionID:      sessionID,
		Keys:           []string{ck.Key},
		Status:         SessionAccepted,
		Report:         pending.Record.Report,
		Result:         &result,
		SemanticDigest: judgments.Digest(data),
		ImportedFrom:   pending.Record.SourceRun + "/" + pending.SessionID,
		Attempts: []Attempt{{
			Attempt:      1,
			SubmittedAt:  time.Now().UTC().Format(timestampLayout),
			Status:       SessionAccepted,
			ResultDigest: pending.Record.ReportDigest,
		}},
	}
	if ck.Kind == SessionKindDesign {
		publicKey := DesignPublicKey(ck)
		if public, ok := imported[publicKey]; ok {
			if public.Result == nil {
				return nil, fmt.Errorf("public code judgment %s has no result", publicKey)
			}
			// The design session consumes the public session's report digest:
			// finalize re-derives exactly this value from the dependency
			// state's Result.ReportDigest (gate_submit.go
			// consumedResultDigests), never its semantic digest.
			state.ConsumedResultDigests = map[string]string{publicKey: public.Result.ReportDigest}
		}
	}
	return state, nil
}
