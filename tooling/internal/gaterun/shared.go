package gaterun

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/codeanchor"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/contenthash"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/judgments"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/repopath"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specpaths"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specvalidation"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validationcache"
)

func reviewKey(kind, unit, subject string) string {
	if kind == SessionKindUnit {
		return "unit:" + unit
	}
	return kind + ":" + unit + ":" + subject
}

// Resolve contradicted evidence before marking the baseline stale. Current item
// heads remain authoritative even when the unit cache has already gone;
// open runs may also have published newer public evidence independently.
func targetedVerifyReferences(root, unit, target string, keys []string) ([]judgments.Reference, error) {
	baseline, err := validationcache.ReadGateBaseline(root, TargetKindUnit, unit, GateVerify)
	if err != nil {
		return nil, err
	}
	protocol, err := judgments.VerifySessionFingerprint(root, judgments.ProtocolSessionItem)
	if err != nil {
		return nil, err
	}
	refs := map[string]judgments.Reference{}
	collect := func(bindings map[string]judgments.Binding) error {
		for _, key := range keys {
			if binding, ok := bindings[key]; ok {
				record, err := judgments.Load(root, binding.Reference)
				if err != nil {
					return err
				}
				// Item invalidation selects the current spec-context head below.
				// A forked cache may still bind a different stable context.
				if record.Kind != judgments.Item {
					refs[binding.ID] = binding.Reference
				}
			}
		}
		return nil
	}
	if baseline.Exists {
		layer := baseline.Target
		if layer == "" {
			layer = TargetCandidate
		}
		if layer != target {
			return nil, fmt.Errorf("cache target is %q, expected %q", layer, target)
		}
		if strings.TrimSpace(baseline.Judgments) != "" {
			var state JudgmentBaseline
			if err := json.Unmarshal([]byte(baseline.Judgments), &state); err != nil {
				return nil, fmt.Errorf("read judgments for targeted invalidation: %w", err)
			}
			if err := collect(state.Records); err != nil {
				return nil, err
			}
		}
	}
	runs, err := ListRuns(root)
	if err != nil {
		return nil, err
	}
	for _, run := range runs {
		if run.Status == StatusOpen && run.Gate == GateVerify && run.TargetKind == TargetKindUnit && run.TargetName == unit && run.Target == target {
			if err := collect(run.Records); err != nil {
				return nil, err
			}
		}
	}
	for _, key := range keys {
		parts := strings.SplitN(key, ":", 3)
		if len(parts) != 3 || parts[0] != SessionKindItem {
			continue
		}
		layer := target
		if parts[1] != unit {
			continue
		}
		ref, accepted, err := judgments.LatestItem(root, protocol, parts[1], parts[2], layer)
		if err != nil {
			return nil, err
		}
		if accepted {
			refs[ref.ID] = ref
		}
	}
	ids := make([]string, 0, len(refs))
	for id := range refs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var out []judgments.Reference
	for _, id := range ids {
		if _, err := judgments.Load(root, refs[id]); err != nil {
			return nil, err
		}
		out = append(out, refs[id])
	}
	return out, nil
}

// addReviewInputs records a verify run's rule inputs: the main spec's declared
// rule_refs and the active global rules. The run's evidence surface is
// otherwise the spec-declared code surface, resolved by derive; no
// repository-wide name-token closure participates (a code file's evidence is
// the file itself plus cited evidence_files, not every repository file that
// shares a name stem — see framework/shared_judgments.md §Required tasks).
func (d *Derivation) addReviewInputs(run *Run) error {
	root := d.root
	content, err := readSpecContent(root, mainSpecRef(run))
	if err != nil {
		return err
	}
	global, err := specpaths.StableGlobalRuleIDs(root)
	if err != nil {
		return err
	}
	ruleIDs := append(parseRefList(content, "rule_refs", ""), global...)
	for _, id := range dedupeSorted(ruleIDs) {
		addSnapshotRef(root, run, "rule:"+id)
	}
	return nil
}
func addSnapshotRef(root string, run *Run, p string) {
	if _, ok := run.SnapshotHash(root, p); ok {
		return
	}
	run.Refs = append(run.Refs, refreshRef(root, Ref{Ref: p, Source: SourceDerived}))
}

func prepareCoverageSources(run *Run) {
	for i := range run.Coverage {
		if run.Coverage[i].Source == "" {
			run.Coverage[i].Source = "executed"
		}
	}
}

func sharedStates(root string, run *Run, states []*SessionState) ([]*SessionState, error) {
	covered := map[string]bool{}
	for _, s := range states {
		if s.Status == SessionAccepted {
			for _, k := range s.Keys {
				covered[k] = true
			}
		}
	}
	for i := range run.Coverage {
		ck := &run.Coverage[i]
		if covered[ck.Key] {
			continue
		}
		binding, ok := run.Records[ck.Key]
		if !ok {
			continue
		}
		r, err := judgments.Load(root, binding.Reference)
		if err != nil {
			return nil, err
		}
		if err := judgments.Verify(root, r, binding.Reference, binding.Layer); err != nil {
			return nil, err
		}
		result, err := BoundJudgmentResult(r, *ck, binding.Layer)
		if err != nil {
			return nil, err
		}
		result.SessionID = SessionID([]string{ck.Key})
		result.Kind = ck.Kind
		semanticData, _ := json.Marshal(result)
		states = append(states, &SessionState{SemanticDigest: judgments.Digest(semanticData), SessionID: result.SessionID, Keys: []string{ck.Key}, Status: SessionAccepted, Report: r.Report, Result: &result})
	}
	return states, nil
}

// BoundJudgmentResult projects a single-subject record onto the consuming
// coverage key and layer. Historical relationship and peer keys belong to its
// source run, not to the consumer's coverage set.
func BoundJudgmentResult(record *judgments.Record, ck CoverageKey, layer string) (SessionResult, error) {
	var result SessionResult
	if err := json.Unmarshal(record.Result, &result); err != nil {
		return result, err
	}
	result.Verdicts = map[string]string{ck.Key: record.Verdict}
	for _, status := range result.EffectiveStatus {
		result.EffectiveStatus = map[string]string{ck.Key: status}
		break
	}
	for i := range result.Findings {
		result.Findings[i].SourceKey = ck.Key
		result.Findings[i].AffectedKeys = nil
	}
	return result, nil
}

// snapshotFileHash verifies a whole-file input against the run snapshot and
// current content before pinning it; a missing snapshot pin or mid-run change
// fails closed.
func snapshotFileHash(root string, run *Run, p string) (string, error) {
	h, ok := run.SnapshotHash(root, p)
	if !ok || h == "" {
		if ref, exists := run.SnapshotRef(root, p); exists && (ref.PinMode == RefPinPromises || ref.PinMode == RefPinNone) {
			return "", WrapInputFailure(fmt.Errorf("judgment input %s is not whole-file pinned (pin mode %s)", p, ref.PinMode))
		}
		return "", WrapInputFailure(fmt.Errorf("judgment input %s absent from snapshot", p))
	}
	current := refreshRef(root, Ref{Ref: p})
	if current.Hash != h && !run.ClauseRefCurrent(root, current) {
		return "", WrapInputFailure(fmt.Errorf("judgment input changed: %s", p))
	}
	return h, nil
}

// SaveJudgment persists one conclusion's record.
func SaveJudgment(root string, run *Run, ck CoverageKey, result *SessionResult, report string, refs []judgments.Binding, carriedRows []judgments.RowPin) (judgments.Reference, error) {
	return emitJudgmentRecord(root, run, ck, result, report, refs, carriedRows, func(record judgments.Record) (judgments.Reference, error) {
		return judgments.Save(root, record)
	})
}

// emitJudgmentRecord builds one conclusion's judgment record and hands it to
// save. The canonical judgment store and the durable pending store share this
// derivation, so a pending result and a finalized record can never disagree
// about the evidence a key depends on. carriedRows is non-nil only when a
// carried unit-scan record is rewritten without re-running its scan: the
// record's merged row pins are then the authoritative row set, while
// result.Rows holds the original session's assigned rows.
func emitJudgmentRecord(root string, run *Run, ck CoverageKey, result *SessionResult, report string, refs []judgments.Binding, carriedRows []judgments.RowPin, save func(judgments.Record) (judgments.Reference, error)) (judgments.Reference, error) {
	layer := run.Target
	unit := ck.Unit
	kind := ck.Kind
	subject := ck.Unit
	if kind == SessionKindItem {
		kind = judgments.Item
		subject = ck.Item
	}
	if kind == SessionKindUnit {
		kind = judgments.Unit
		subject = ck.Unit
	}
	if kind == SessionKindChecks {
		kind = PendingKindChecks
		subject = ck.Key
	}
	inputs := coverageReadRefs(root, run, ck)
	var owned []string
	if unit != "" {
		record, err := specpaths.UnitEvidenceRecord(root, unit, layer)
		if err != nil {
			return judgments.Reference{}, WrapInputFailure(err)
		}
		if record != nil {
			owned = append(owned, record.Path)
		}
	}
	checksMode := ck.Kind == SessionKindChecks
	checkKeys := map[string]bool{}
	if checksMode {
		for _, key := range run.ReportKeys(ck) {
			checkKeys[key] = true
		}
	}
	copyResult := *result
	copyResult.Findings = nil
	if checksMode {
		// A unit validate group's verdict is its per-check verdict map. The
		// group key is only the coverage/record key; the report's check keys
		// stay the machine-readable verdict keys the finalizer consumes.
		copyResult.Verdicts = map[string]string{}
		for key, verdict := range result.Verdicts {
			if checkKeys[key] {
				copyResult.Verdicts[key] = verdict
			}
		}
		copyResult.EffectiveStatus = map[string]string{}
		for key, status := range result.EffectiveStatus {
			if checkKeys[key] {
				copyResult.EffectiveStatus[key] = status
			}
		}
		copyResult.Analysis = map[string]string{}
		for key, analysis := range result.Analysis {
			if checkKeys[key] {
				copyResult.Analysis[key] = analysis
			}
		}
	} else {
		copyResult.Verdicts = map[string]string{ck.Key: result.Verdicts[ck.Key]}
		copyResult.EffectiveStatus = nil
		if status, ok := result.EffectiveStatus[ck.Key]; ok {
			copyResult.EffectiveStatus = map[string]string{ck.Key: status}
		}
		copyResult.Analysis = nil
		if analysis, ok := result.Analysis[ck.Key]; ok {
			copyResult.Analysis = map[string]string{ck.Key: analysis}
		}
	}
	copyResult.Dispositions = nil
	copyResult.CodeBasis = nil
	if ck.Kind == SessionKindItem {
		if basis, ok := result.CodeBasis[ck.Key]; ok {
			copyResult.CodeBasis = map[string][]string{ck.Key: basis}
		}
	}
	copyResult.ReportDigest = "sha256:" + judgments.Digest([]byte(specpaths.NormalizeText(report)))
	for _, f := range result.Findings {
		if checksMode {
			for key := range checkKeys {
				if findingCoversKey(f, key) {
					copyResult.Findings = append(copyResult.Findings, f)
					break
				}
			}
			continue
		}
		if f.SourceKey == ck.Key {
			copyResult.Findings = append(copyResult.Findings, f)
		}
	}
	// Record dependencies are the conclusion's own object, derived from the
	// spec structure and the run's input surface — never from a report
	// declaration (the declaration layer was removed with the change-review
	// model). A delta re-runs a key when its own object changed, or when the
	// key now requires evidence the record never read; everything else is a
	// carry decision — the mechanical validate boundary, or the verify scope
	// derivation.
	mainSpec := mainSpecRef(run)
	mainSpecText := func() (string, error) {
		if _, err := snapshotFileHash(root, run, mainSpec); err != nil {
			return "", err
		}
		text, err := contenthash.FileText(filepath.Join(root, filepath.FromSlash(mainSpec)))
		if err != nil {
			return "", WrapInputFailure(err)
		}
		return text, nil
	}
	verifySnapshot := func(p string) (string, error) {
		return snapshotFileHash(root, run, p)
	}
	ownPath := func(p string) (string, bool) {
		if suffix, ok := judgments.OwnSuffix(p, unit, layer, owned); ok {
			return suffix, true
		}
		return p, false
	}
	var deps []judgments.Dependency
	addWholeFile := func(p string) error {
		h, err := verifySnapshot(p)
		if err != nil {
			return err
		}
		dep := judgments.Dependency{Path: p, Hash: h}
		dep.Path, dep.Own = ownPath(p)
		deps = append(deps, dep)
		return nil
	}
	addRegion := func(p, dep string) error {
		if _, err := verifySnapshot(p); err != nil {
			return err
		}
		d := judgments.Dependency{Path: p, Deps: []string{dep}}
		d.Path, d.Own = ownPath(p)
		deps = append(deps, d)
		return nil
	}
	// addPromisePins records the provider contracts this conclusion read as
	// promise fingerprints, not whole files. A provider narrative, acceptance
	// item, test, or evidence-record change is not a contract change and must
	// not invalidate the consumer; only a contract change reopens it. The
	// fingerprint is verified against the plan-time run snapshot before it is
	// recorded: a consumed contract that moved mid-run is rejected here, while
	// an unrelated provider edit leaves the pin intact. The caller supplies
	// the exact dependency set: unit declaration rows pin their own edges,
	// an item pins only the promise it verifies, and a validate check group
	// pins the providers its read surface includes.
	loadedScope := ""
	var currentPins map[string]string
	loadPins := func(scope string) (map[string]string, error) {
		if currentPins != nil && loadedScope == scope {
			return currentPins, nil
		}
		current, issues := specvalidation.PromiseFingerprintsForScope(root, scope)
		if len(issues) > 0 {
			return nil, WrapInputFailure(fmt.Errorf("promise graph: %s", strings.Join(issues, "; ")))
		}
		loadedScope = scope
		currentPins = current
		return current, nil
	}
	addPromisePins := func(ids []string) error {
		if len(ids) == 0 {
			_, err := loadPins(specvalidation.PromiseScopeForLayer(run.Target))
			return err
		}
		for _, id := range ids {
			pin, scope, ok := run.SnapshotPromisePinFor(id)
			if !ok {
				return WrapInputFailure(fmt.Errorf("promise dependency %q is absent from the run snapshot", id))
			}
			current, err := loadPins(scope)
			if err != nil {
				return WrapInputFailure(err)
			}
			fingerprint, ok := current[id]
			if !ok {
				return WrapInputFailure(fmt.Errorf("promise dependency %q is unresolved in %s scope", id, scope))
			}
			if fingerprint != pin.Fingerprint {
				return WrapInputFailure(fmt.Errorf("judgment input changed: promise %s", id))
			}
			deps = append(deps, judgments.Dependency{
				Path:        providerSpecRel(root, run.Target, specvalidation.PromiseProvider(id)),
				Promise:     id,
				Fingerprint: pin.Fingerprint,
				Scope:       scope,
			})
		}
		return nil
	}
	var recordRows []judgments.RowPin
	recordVerdict := result.Verdicts[ck.Key]
	if checksMode {
		recordVerdict = "PASS"
		for key := range checkKeys {
			if strings.EqualFold(result.Verdicts[key], "FAIL") {
				recordVerdict = "FAIL"
				break
			}
		}
	}
	switch ck.Kind {
	case SessionKindItem:
		text, err := mainSpecText()
		if err != nil {
			return judgments.Reference{}, err
		}
		region, ok := contenthash.LocateAcceptanceItemRegion(text, ck.Item)
		if !ok {
			return judgments.Reference{}, WrapInputFailure(fmt.Errorf("acceptance item %q region cannot be located in %s — the judgment cannot be pinned", ck.Item, mainSpec))
		}
		if err := addRegion(mainSpec, "region:acceptance_item:"+ck.Item+":"+contenthash.RegionCID(region.Text)); err != nil {
			return judgments.Reference{}, err
		}
		// The item's source blocks are part of its evidence. A narrative
		// block the item declares as its source is pinned separately from the
		// item region, so a source-block edit invalidates the item judgment
		// even when the item text itself is unchanged.
		for _, anchor := range specvalidation.AcceptanceItemSourceAnchors(text, ck.Item) {
			dep, ok := contenthash.NarrativeSourceDep(text, anchor)
			if !ok {
				return judgments.Reference{}, WrapInputFailure(fmt.Errorf("acceptance item %q source %q does not resolve to a Design Narrative block", ck.Item, anchor))
			}
			if err := addRegion(mainSpec, dep); err != nil {
				return judgments.Reference{}, err
			}
		}
		// The item's declared code surface is its own object. When the report
		// declares Code basis anchors (`path#symbol`), pin exactly those
		// symbols; an omitted, malformed, or non-Go anchor falls back to the
		// whole declared code surface so a report cannot under-pin silently.
		surface, err := itemSurfaceFiles(root, run, ck.Item)
		if err != nil {
			return judgments.Reference{}, WrapInputFailure(err)
		}
		surfaceSet := map[string]bool{}
		for _, p := range surface {
			surfaceSet[filepath.ToSlash(filepath.Clean(p))] = true
		}
		basis := result.CodeBasis[ck.Key]
		pinnedCode := false
		if len(basis) > 0 {
			// Validate that every declared anchor belongs to this item's
			// declared code surface before resolving the transitive closure.
			inSurface := true
			for _, raw := range basis {
				pathPart, symbol, cut := strings.Cut(strings.TrimSpace(raw), "#")
				pathPart = filepath.ToSlash(filepath.Clean(pathPart))
				if !cut || symbol == "" || !surfaceSet[pathPart] {
					inSurface = false
					break
				}
			}
			if inSurface {
				closure, err := codeanchor.Resolve(root, surfaceFiles(run, true), basis)
				if err == nil && len(closure) > 0 {
					paths := make([]string, 0, len(closure))
					for p := range closure {
						paths = append(paths, p)
					}
					sort.Strings(paths)
					for _, p := range paths {
						regionDeps := closure[p]
						if _, err := verifySnapshot(p); err != nil {
							// A closure member is a pinned input: drift in it
							// must fail closed, never fall back to a smaller
							// whole-surface pin that omits the helper.
							return judgments.Reference{}, err
						}
						for _, dep := range regionDeps {
							d := judgments.Dependency{Path: p, Deps: []string{dep}}
							d.Path, d.Own = ownPath(p)
							deps = append(deps, d)
						}
					}
					pinnedCode = true
				}
			}
		}
		if !pinnedCode {
			for _, p := range surface {
				if err := addWholeFile(p); err != nil {
					return judgments.Reference{}, err
				}
			}
		}
		// The promise this item verifies is its only contract dependency
		// channel. Pin the providers that promise depends on — not every
		// provider the unit uses — so an unrelated provider contract change
		// does not reopen this item.
		if err := addPromisePins(specvalidation.PromiseDependenciesForItem(text, ck.Item)); err != nil {
			return judgments.Reference{}, err
		}
	case SessionKindUnit:
		// The unit-level alignment scan keeps one aggregate verdict over a
		// row-level checklist bookkeeping: one row per declaration source
		// (promise entry, evidence-record section), one per declared code
		// file's surplus check, one per non-runnable item. Each row pins its
		// own evidence, so a change re-runs exactly the rows that read it
		// (framework/validation_cache.md §Unit-scan row bookkeeping).
		text, err := mainSpecText()
		if err != nil {
			return judgments.Reference{}, err
		}
		// Provider pins belong to the declaration rows that actually consume them.
		if carriedRows != nil {
			// A carried record re-save keeps the record's merged row pins:
			// the scan did not re-run, and result.Rows only records the
			// original session's assigned subset. Rebuilding from that subset
			// would treat carried rows as unjudged.
			recordRows = append([]judgments.RowPin(nil), carriedRows...)
			recordVerdict = aggregateUnitScanRowPins(recordRows)
		} else {
			rows, verdict, err := buildUnitScanRows(root, run, ck, copyResult.Rows, text)
			if err != nil {
				return judgments.Reference{}, WrapInputFailure(err)
			}
			recordRows = rows
			recordVerdict = verdict
		}
		copyResult.Verdicts = map[string]string{ck.Key: recordVerdict}
		if err := checkUnitScanFindingCoverage(recordRows, len(copyResult.Findings), ck.Key); err != nil {
			return judgments.Reference{}, err
		}
	case SessionKindChecks:
		// A unit validate check-group verdict is holistic over the group's
		// objects. Its durable pin is the group's read surface: own spec,
		// evidence record, rules, and extra inputs stay whole-file pins, while
		// provider main specs are pinned by the consumed promise contracts
		// (the same promise_pins semantics as cache freshness). A read-only
		// comparison copy carries no dependency pin.
		for _, p := range coverageReadRefs(root, run, ck) {
			if ref, ok := run.SnapshotRef(root, p); ok {
				switch ref.PinMode {
				case RefPinPromises:
					ids := make([]string, 0, len(ref.PromisePins))
					for _, pin := range ref.PromisePins {
						ids = append(ids, pin.ID)
					}
					if err := addPromisePins(ids); err != nil {
						return judgments.Reference{}, err
					}
					continue
				case RefPinNone:
					continue
				}
			}
			if err := addWholeFile(p); err != nil {
				return judgments.Reference{}, err
			}
		}
	default:
		return judgments.Reference{}, fmt.Errorf("no record inputs are defined for session kind %q", ck.Kind)
	}
	data, err := json.Marshal(copyResult)
	if err != nil {
		return judgments.Reference{}, WrapInputFailure(err)
	}
	normalized, err := judgments.NormalizeInputs(root, unit, layer, inputs)
	if err != nil {
		return judgments.Reference{}, WrapInputFailure(err)
	}
	record := judgments.Record{Version: judgments.RecordVersion, Kind: kind, Unit: unit, Subject: subject, Coverage: []string{ck.Key}, Inputs: normalized, Dependencies: deps, Rows: recordRows, References: refs, Protocol: recordStandard(run, ck), Verdict: recordVerdict, Result: data, Report: report, ReportDigest: judgments.Digest([]byte(report)), SourceRun: run.RunID}
	if kind == judgments.Item {
		record.SpecContext, err = judgments.SpecContext(root, unit, layer)
		if err != nil {
			return judgments.Reference{}, WrapInputFailure(err)
		}
	}
	return save(record)
}

// itemSurfaceFiles resolves one acceptance item's declared code surface to the
// repository files the run's snapshot expanded it to. The declared spellings
// are the item's implementation_surface and affects.files values
// (framework/validation_cache.md §Structural Region Dependencies); each is
// canonicalized and matched against the run's surfaces, where a directory was
// expanded to its files at ingestion.
func itemSurfaceFiles(root string, run *Run, item string) ([]string, error) {
	content, err := readSpecContent(root, mainSpecRef(run))
	if err != nil {
		return nil, err
	}
	declared := specvalidation.ItemCodeSurfaces(content)[item]
	if len(declared) == 0 {
		return nil, nil
	}
	byPath := map[string][]string{}
	for _, s := range run.Surfaces {
		files := make([]string, 0, len(s.Entries))
		for _, e := range s.Entries {
			files = append(files, e.Path)
		}
		byPath[s.Path] = files
	}
	seen := map[string]bool{}
	var out []string
	for _, d := range declared {
		p, err := repopath.Canonical(root, d)
		if err != nil {
			return nil, err
		}
		for _, f := range byPath[p] {
			if seen[f] {
				continue
			}
			seen[f] = true
			out = append(out, f)
		}
	}
	sort.Strings(out)
	return out, nil
}

// KeyResult projects a multi-key session result onto one coverage key. It is
// the same projection the finalized judgment path uses: the key's verdict,
// effective status, findings whose source or affected set includes the key, and
// the key-specific analysis.
func KeyResult(ck CoverageKey, original *SessionResult) SessionResult {
	result := *original
	verdict := original.Verdicts[ck.Key]
	status, ok := original.EffectiveStatus[ck.Key]
	if !ok {
		status = statusForVerdict(verdict)
	}
	result.Verdicts = map[string]string{ck.Key: verdict}
	result.EffectiveStatus = map[string]string{ck.Key: status}
	result.Findings = nil
	for _, finding := range original.Findings {
		if findingCoversKey(finding, ck.Key) {
			finding.SourceKey = ck.Key
			finding.AffectedKeys = nil
			result.Findings = append(result.Findings, finding)
		}
	}
	if analysis, ok := original.Analysis[ck.Key]; ok {
		result.Analysis = map[string]string{ck.Key: analysis}
	} else {
		result.Analysis = nil
	}
	result.Dispositions = nil
	return result
}

func findingCoversKey(finding Finding, key string) bool {
	if finding.SourceKey == key {
		return true
	}
	for _, affected := range finding.AffectedKeys {
		if affected == key {
			return true
		}
	}
	return false
}

func statusForVerdict(verdict string) string {
	switch verdict {
	case "FAIL", "MISMATCH":
		return "fail"
	default:
		return "pass"
	}
}

// PendingKindChecks names the pending record kind for a unit validate check
// group. It is not a canonical judgment kind: validate groups publish a cache,
// not judgment records.
const PendingKindChecks = "checks"

// recordStandard returns the judging standard bound to one coverage key's
// report kind. Unit validate binds one fingerprint per coverage group; verify
// binds one per session class; rule validate uses the single run protocol.
func recordStandard(run *Run, ck CoverageKey) string {
	if run.Gate == GateValidate && run.TargetKind == TargetKindUnit && ck.Kind == SessionKindChecks {
		if standard := run.Standards[ck.Key]; standard != "" {
			return standard
		}
		return run.Protocol
	}
	return run.ProtocolForSessionKind(ck.Kind)
}

func RecordForKey(run *Run, key string) (judgments.Binding, bool) {
	binding, ok := run.Records[key]
	return binding, ok
}

func Persist(root string, run *Run) error { return writeRun(root, run) }

func IsItemKind(kind string) bool { return kind == SessionKindItem }

// IsAlignmentKind reports whether a session kind judges under the alignment
// lens: acceptance items (Step 2 and Step 7) and the unit-level scan
// (Steps 1 and 5). Both carry an alignment verdict line.
func IsAlignmentKind(kind string) bool {
	return kind == SessionKindItem || kind == SessionKindUnit
}

func ExpectedCheckFor(root string, run *Run, ck CoverageKey) validationcache.ExpectedCheck {
	layer := run.Target
	kind := ck.Kind
	subject := ck.Unit
	if kind == SessionKindItem {
		subject = ck.Item
		kind = judgments.Item
	}
	if kind == SessionKindUnit {
		subject = ck.Unit
		kind = judgments.Unit
	}
	return validationcache.ExpectedCheck{Key: ck.Key, Lens: ck.Lens, Kind: kind, Unit: ck.Unit, Layer: layer, Subject: subject, Inputs: coverageReadRefs(root, run, ck)}
}

// ExpectedChecks derives one unit's expected verify checks through a fresh
// derivation. Callers that derive several units in one invocation should
// hold one Derivation and call Derivation.ExpectedChecks instead, so the
// repo-wide audit and the directory expansions are shared.
func ExpectedChecks(root, unit, target string) ([]validationcache.ExpectedCheck, error) {
	d, err := NewDerivation(root)
	if err != nil {
		return nil, err
	}
	return d.ExpectedChecks(unit, target)
}

// ExpectedChecks derives one unit's expected verify checks through this
// derivation: the shared expansions and the once-computed surface audit
// back the run resolution and the coverage computation.
func (d *Derivation) ExpectedChecks(unit, target string) ([]validationcache.ExpectedCheck, error) {
	run, err := d.resolveRun(GateVerify, TargetKindUnit, unit, target, ModeFull, nil, nil)
	if err != nil {
		return nil, err
	}
	keys, err := d.computeCoverage(run)
	if err != nil {
		return nil, err
	}
	var out []validationcache.ExpectedCheck
	for _, ck := range keys {
		out = append(out, ExpectedCheckFor(d.root, run, ck))
	}
	return out, nil
}
