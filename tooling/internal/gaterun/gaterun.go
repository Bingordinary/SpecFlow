// Package gaterun fixes the immutable input snapshot and the coverage set of a
// quality-gate run. A promote-consumable gate cache is written by the sequence
//
//	gate-plan → decide session batches → gate-submit (per session) → gate-finalize
//
// gate-plan resolves the run's input surface — the target's spec files, the
// dependency spec objects, and (for verify) the declared code surface
// — adds the agent-declared extra inputs, computes the coverage set (the
// judgment keys that must each receive exactly one verdict) for the run mode,
// and persists the run under meta/gate_runs/ with no sessions. The agent
// chooses how to batch coverage keys into reviewer sessions; gate-mission
// materializes a session's read-only mission, gate-submit validates and
// records each accepted session report mechanically, and gate-finalize
// re-resolves the surface and re-hashes the stored entries. Any divergence (a
// modified, added, or removed input, or a logical reference whose layer
// resolution moved) rejects the write, so the cache's evidence can only
// describe content that was stable for the whole judgment window (see
// framework/validation_cache.md §Write Rules → Tooled writes).
//
// Coverage closure is mechanical: gate-finalize refuses a run whose coverage
// set is not covered by exactly one accepted session per key (plus carried
// baseline judgments for delta/repair). This replaces the anti-skip guarantee
// the former fixed session plan provided.
//
// The run id correlates state only. It is not executor identity and proves
// nothing about the execution shape.
package gaterun

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/clauses"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/judgments"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/localstate"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/repopath"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/rulevalidation"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specpaths"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specvalidation"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validatekeys"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/validationcache"
)

const (
	GateValidate = "validate"
	GateVerify   = "verify"

	TargetKindUnit = "unit"
	TargetKindRule = "rule"

	TargetCandidate = "candidate"
	TargetStable    = "stable"

	// Run modes: full runs the complete coverage set; delta plans the
	// mechanically derived partial scope plus the mechanically forced keys.
	// full and delta are the only entry modes; repair is a derived internal
	// state, never a command-line value — the incremental entry derives it from
	// a failure-record baseline (unit validate and verify) or a salvaged pass
	// cache (verify), and finalize records it as the cache's `basis: repair`.
	ModeFull   = "full"
	ModeDelta  = "delta"
	ModeRepair = "repair"

	// StatusOpen marks a run whose sessions may still be submitted and
	// finalized; StatusConsumed marks a finalized run kept for audit;
	// StatusInvalidated marks an open plan contradicted by a later targeted
	// P0/P1, so it can no longer submit or finalize.
	StatusOpen        = "open"
	StatusConsumed    = "consumed"
	StatusInvalidated = "invalidated"

	// Session statuses. A session is pending (no submission yet), accepted
	// (its report validated and recorded — terminal), rejected (its last
	// submission failed validation; it can be re-submitted), over_capacity
	// (the session declared it cannot carry its assigned batch — terminal: its
	// keys stay uncovered and the coordinator splits that batch), or
	// not_required (terminal; it accepts no submissions).
	SessionPending      = "pending"
	SessionAccepted     = "accepted"
	SessionRejected     = "rejected"
	SessionOverCapacity = "over_capacity"
	SessionNotRequired  = "not_required"

	// Report kinds: a group of validate checks, one or more verify items, a
	// reviewed file, or the final cross synthesis. The values are shared with
	// the protocol-section mapping so a session kind cannot drift from the
	// standard it binds.
	SessionKindChecks       = judgments.ProtocolSessionChecks
	SessionKindItem         = judgments.ProtocolSessionItem
	SessionKindUnit         = judgments.ProtocolSessionUnit
	SessionKindDesign       = judgments.ProtocolSessionDesign
	SessionKindCode         = judgments.ProtocolSessionCode
	SessionKindArchitecture = judgments.ProtocolSessionArchitecture
	SessionKindCross        = judgments.ProtocolSessionCross

	// Lens tags distinguish the two judgment stances the merged `verify` gate
	// carries: `alignment` treats the spec as authority (acceptance items) and
	// `quality` treats the spec as rationale (declared code files). A reviewer
	// session never mixes lenses.
	LensAlignment = "alignment"
	LensQuality   = "quality"

	// ClarityCheck is the unit validate check key of the clarity check
	// (Check 10): read the unit spec and report what is unclear,
	// underspecified, or internally contradictory.
	ClarityCheck = "10"

	// CrossKey is the reserved check key of the cross-check.
	CrossKey = "cross"

	// SourceDerived marks an entry resolved from the gate's protocol input
	// surface; SourceInput marks an entry declared by the agent through the
	// plan's input manifest.
	SourceDerived = "derived"
	SourceInput   = "input"
	// SourceDerivedAffects marks a spec-derived evidence file that exists
	// because the target spec declares it in an acceptance item's
	// affects.evidence_files. Verify item sessions read them as evidence;
	// they never enter a validate read surface and never define work
	// sessions.
	SourceDerivedAffects = "derived_affects"

	// RefPinPromises marks a provider unit main-spec reference whose snapshot
	// identity is the consumed promise contract fingerprints, not the provider
	// file bytes. RefPinNone marks a read-only comparison input (the published
	// stable provider copy on a candidate validate) that carries no snapshot
	// identity at all. An empty PinMode is the ordinary whole-file pin.
	RefPinPromises = "promises"
	RefPinNone     = "none"

	runStateDir     = "meta/gate_runs"
	timestampLayout = "2006-01-02T15:04:05Z"
	mutationLockDir = "meta"
	mutationLock    = ".gate_runs.lock"
	mutationTimeout = 30 * time.Second
)

// SnapshotPromisePin is one consumed provider promise contract in a run
// snapshot: the promise id and its fingerprint in the run's promise scope.
type SnapshotPromisePin struct {
	ID          string `json:"id"`
	Fingerprint string `json:"fingerprint"`
}

// Ref is one snapshot entry resolved by name or by physical path: the logical
// spelling (or physical repo-relative path), the applicable file it resolves
// to ("" when a logical reference resolves to no file), and its snapshot
// identity. An ordinary entry is pinned by the resolved file's whole-file
// hash ("" when the file does not exist). A promise-governed provider ref is
// pinned by PromisePins in PromiseScope instead, and a read-only comparison
// ref (PinMode RefPinNone) carries no snapshot identity.
type Ref struct {
	Ref          string               `json:"ref"`
	Resolved     string               `json:"resolved"`
	Hash         string               `json:"hash"`
	Source       string               `json:"source"`
	PinMode      string               `json:"pin_mode,omitempty"`
	PromiseScope string               `json:"promise_scope,omitempty"`
	PromisePins  []SnapshotPromisePin `json:"promise_pins,omitempty"`
}

// Entry is one file inside a code surface directory.
type Entry struct {
	Path string `json:"path"`
	Hash string `json:"hash"`
}

// Surface is one declared code surface path (a file or a directory expanded
// to its repository-content files at snapshot time; the entries are those
// files).
type Surface struct {
	Path    string  `json:"path"`
	Entries []Entry `json:"entries"`
	Source  string  `json:"source"`
}

// CoverageKey is one unit of judgment in a gate run: the key that must receive
// exactly one verdict, tagged with its lens and the reviewer report kind it
// maps to. A verify item key maps to the item report kind; a reviewed file key
// to the file report kind; a validate group key (including clarity) to the
// checks report kind. The agent decides how to batch coverage keys into
// reviewer sessions; the planner only fixes the set.
type CoverageKey struct {
	Key      string   `json:"key"`
	Lens     string   `json:"lens,omitempty"`
	Kind     string   `json:"kind"`
	File     string   `json:"file,omitempty"`
	Unit     string   `json:"unit,omitempty"`
	Item     string   `json:"item,omitempty"`
	ReadRefs []string `json:"read_refs,omitempty"`
	Source   string   `json:"source,omitempty"`
	Task     string   `json:"task,omitempty"`
}

// SessionSpec is one materialized reviewer session spec: the immutable read
// surface and report contract for a computed key batch. It is rebuilt
// deterministically from the run's coverage set at mission and submit time;
// the session's mutable state (status, attempts, accepted report) lives in its
// own state file under the run directory.
type SessionSpec struct {
	SessionID string `json:"session_id"`
	// Keys is the assigned coverage-key batch this session was materialized
	// for. It is the single source of truth for the session identity: both
	// SessionID and any printed submission command derive from it.
	Keys          []string `json:"keys,omitempty"`
	Kind          string   `json:"kind"`
	CheckKeys     []string `json:"check_keys"`
	DependsOn     []string `json:"depends_on,omitempty"`
	ReadRefs      []string `json:"read_refs,omitempty"`
	Relationships []string `json:"relationships,omitempty"`
	// ValidateObjects is the per-object judgment batch assigned to a unit
	// validate check session. It is empty for verify sessions and for rule
	// validate (rule targets carry no per-object catalog).
	ValidateObjects []validatekeys.Key `json:"validate_objects,omitempty"`
	// ScanRows is the unit-scan session's assigned checklist rows: the full
	// catalog for a full run, or the dead rows a delta/repair re-judges. Empty
	// for every other session kind.
	ScanRows []string `json:"scan_rows,omitempty"`
	// ScanRowScoped marks a row-scoped delta/repair scan report: the session
	// judges only ScanRows instead of the complete catalog, and reports no
	// aggregate summary lines or overall verdict.
	ScanRowScoped bool `json:"scan_row_scoped,omitempty"`
	// Context carries report-kind-specific plan-time facts a mission must
	// state verbatim.
	Context []string `json:"context,omitempty"`
}

// Splittable reports whether the assigned key batch can be reduced into
// smaller sessions of the same lens. A single-key batch is already
// atomic — the unit-level scan, a lone item, or the final cross synthesis — so
// the over-capacity recovery has no smaller batch to produce and does not
// apply to it (see framework/verification_scope.md §Session capacity).
func (s *SessionSpec) Splittable() bool {
	return len(s.Keys) > 1
}

// Finding is one mechanically identified finding. Local finding ids are
// assigned at submit time from the immutable session id and report order.
type Finding struct {
	ID       string `json:"id"`
	Severity string `json:"severity"`
	// Resolution is the report's mechanical disposition label: actionable
	// means the finding can be repaired directly, needs_decision means the
	// user must choose before any repair. Every new finding, including a final
	// synthesis finding, carries the label; empty is legacy data.
	Resolution      string   `json:"resolution,omitempty"`
	Text            string   `json:"text"`
	Detail          string   `json:"detail"`
	SourceKey       string   `json:"source_key,omitempty"`
	AffectedKeys    []string `json:"affected_keys,omitempty"`
	AffectedObjects []string `json:"affected_objects,omitempty"`
	// OwnedBy is the unit whose behavior the finding belongs to, set by the
	// cross synthesis's ownership records. Empty means unassigned: the finding
	// drives this unit's gate. A finding owned by another unit is deferred —
	// recorded and routed to the owner's verify run, not blocking this run (see
	// framework/verification_scope.md §Coverage Model → Deferred findings).
	OwnedBy string `json:"owned_by,omitempty"`
}

// WithSeverity sets a validated P0-P3 grade in either direction, rewriting the
// stored detail's leading [Px] prefix (and a `Severity:` detail line) so the
// human-readable block and the machine severity agree. The canonical value may
// come from the final synthesis's evidence-backed regrade
// (framework/severity_policy.md §9.4); the original reviewer report stays
// unchanged as evidence of the submitted assessment.
func (finding Finding) WithSeverity(severity string) Finding {
	if severity == "" || severity == finding.Severity {
		return finding
	}
	previous := finding.Severity
	finding.Severity = severity
	lines := strings.Split(finding.Detail, "\n")
	lines[0] = strings.Replace(lines[0], "["+previous+"]", "["+severity+"]", 1)
	for i, line := range lines {
		label, value, ok := strings.Cut(strings.TrimSpace(line), ":")
		if ok && strings.EqualFold(label, "Severity") && strings.EqualFold(strings.TrimSpace(value), previous) {
			lines[i] = line[:strings.IndexByte(line, ':')+1] + " " + severity
		}
	}
	finding.Detail = strings.Join(lines, "\n")
	return finding
}

// WithMinimumSeverity raises a validated P0-P3 grade without lowering it.
// The canonical detail follows the grade; the original reviewer report stays
// unchanged as evidence of the submitted assessment.
func (finding Finding) WithMinimumSeverity(minimum string) Finding {
	if minimum == "" || minimum >= finding.Severity {
		return finding
	}
	return finding.WithSeverity(minimum)
}

// FindingOwnership is the cross synthesis's evidence-backed ownership record
// for one terminal retained finding: the recorded ownership statement that
// routes a finding to another unit. A finding without a record is unassigned.
type FindingOwnership struct {
	FindingID    string `json:"finding_id"`
	OwnerUnit    string `json:"owner_unit"`
	EvidencePath string `json:"evidence_path"`
	Reason       string `json:"reason"`
}

// FindingDisposition is the cross result's decision for one input finding.
type FindingDisposition struct {
	FindingID string `json:"finding_id"`
	Action    string `json:"action"` // retained | suppressed | merged
	TargetID  string `json:"target_id,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

// ScanRowResult is one checklist row verdict of a unit-scan session report.
type ScanRowResult struct {
	ID      string   `json:"id"`
	Verdict string   `json:"verdict"`
	Files   []string `json:"files,omitempty"`
}

// SessionResult is the immutable machine-readable interpretation of an
// accepted session report. Later sessions (the final synthesis) and
// gate-finalize consume this structure, never a coordinator-supplied
// restatement of the result.
type SessionResult struct {
	FailedObjects      map[string]string    `json:"failed_objects,omitempty"`
	Clauses            clauses.Set          `json:"rule_clauses,omitempty"`
	SessionID          string               `json:"session_id"`
	Kind               string               `json:"kind"`
	Verdicts           map[string]string    `json:"verdicts,omitempty"`
	Findings           []Finding            `json:"findings,omitempty"`
	EffectiveStatus    map[string]string    `json:"effective_status,omitempty"`
	QualityConclusions map[string]string    `json:"quality_conclusions,omitempty"`
	Dispositions       []FindingDisposition `json:"dispositions,omitempty"`
	// Rows carries a unit-scan session's checklist row results. A full run
	// reports every catalog row; a row-scoped delta reports only the rows its
	// plan assigned. SaveJudgment turns them into the record's row pins.
	Rows []ScanRowResult `json:"rows,omitempty"`
	// BaselineDispositions records the check session's disposition of each
	// injected baseline finding (fixed | not fixed | superseded) with its
	// evidence. Only unit validate check sessions carry them; gate-finalize
	// retains the not-fixed findings and writes the dispositions into the
	// cache's GATE_JUDGMENTS for audit.
	BaselineDispositions    []FindingDisposition `json:"baseline_dispositions,omitempty"`
	Ownerships              []FindingOwnership   `json:"ownerships,omitempty"`
	Analysis                map[string]string    `json:"analysis,omitempty"`
	ReportDigest            string               `json:"report_digest"`
	Observations            []Finding            `json:"observations,omitempty"`
	ObservationDispositions []FindingDisposition `json:"observation_dispositions,omitempty"`
	// SpecBasis records, per design key, the spec anchors the report declared
	// as the rationale its judgment relied on: narrative-block headings and
	// promise entry ids. The design record's spec pins are derived from these
	// anchors (framework/unit_verify_checklist.md §Output Format → Spec basis).
	SpecBasis map[string][]string `json:"spec_basis,omitempty"`
	// CodeBasis records, per verify item key, the code anchors the report
	// declared as the implementation regions its judgment relied on
	// (`path#symbol`). The item record's code pins are derived from these
	// anchors; an item without a resolvable declaration falls back to its
	// whole declared code surface.
	CodeBasis map[string][]string `json:"code_basis,omitempty"`
	// RelationshipConsumed records, per final-synthesis relationship, the
	// local coverage keys the relationship conclusion actually compared. A
	// later verify delta re-checks the relationship only when one of those
	// keys re-ran; a report without the declaration falls back to the
	// relationship's coarse consumed-key classes.
	RelationshipConsumed map[string][]string `json:"relationship_consumed,omitempty"`
}

// EvidencePin is the whole-file content pin of one evidence file a
// conclusion read but does not own.
type EvidencePin struct {
	Path string `json:"path"`
	Hash string `json:"hash"`
}

// JudgmentBaseline is the cache-embedded semantic state used to materialize
// carried judgments for a delta/repair run.
type JudgmentBaseline struct {
	ObjectStatus  map[string]string            `json:"object_status,omitempty"`
	Clauses       clauses.Set                  `json:"rule_clauses,omitempty"`
	SchemaVersion int                          `json:"schema_version"`
	Records       map[string]judgments.Binding `json:"records,omitempty"`
	LogicalStatus map[string]string            `json:"logical_status"`
	Findings      []Finding                    `json:"findings"`
	// ValidateObjects is the per-object catalog the gate judged. Each key's
	// read set is the dependency surface a delta run compares before carrying
	// the object's judgment. The catalog is the coverage record: a check
	// verdict covers its assigned objects. ObjectStatus narrows repairs when
	// the reviewer can attribute failures to specific objects.
	ValidateObjects []validatekeys.Key `json:"validate_objects,omitempty"`
	// FilePresence records whether every declared `affects.files` path and
	// every cited `affects.evidence_files` path existed when the baseline was
	// judged. Check 6 and Check 9 read file existence, so an add/remove must
	// invalidate their objects even when the unit spec itself did not move.
	FilePresence    map[string]bool `json:"file_presence,omitempty"`
	SynthesisDigest string          `json:"synthesis_digest"`
	Relationships   []string        `json:"relationships"`
	// RelationshipConsumed records, per relationship name, the local keys its
	// conclusion actually compared. It is optional baseline audit state; an
	// absent entry uses the relationship's coarse consumed-key class.
	RelationshipConsumed map[string][]string `json:"relationship_consumed,omitempty"`
	// SynthesisEvidence pins the evidence the final synthesis read but that no
	// individual conclusion owns: the run's supplied evidence inputs. A change
	// to any of them re-runs the synthesis — and with it the unit's
	// relationship conclusions — instead of carrying them silently.
	SynthesisEvidence []EvidencePin `json:"synthesis_evidence,omitempty"`
	// DeferredFindings records the run's findings whose ownership points at
	// another unit. They are audit state, not carry state: routing lives in the
	// deferred-findings ledger, and a later run of this unit must not re-dispose
	// them (see framework/validation_cache.md §Format → Deferred-findings ledger).
	DeferredFindings []Finding `json:"deferred_findings,omitempty"`
	// BaselineDispositions records how the recovering run disposed the failure
	// record's injected findings: audit state for the written cache, not carry
	// state — the not-fixed findings themselves are retained in Findings with
	// their baseline grades, so the next recovery plan re-injects them
	// (framework/verification_scope.md §Delta Runs → Failure recovery).
	BaselineDispositions []FindingDisposition `json:"baseline_dispositions,omitempty"`
}

// DeferredFinding is one pending verify finding routed to this run's unit by
// another unit's verify synthesis. The plan loads it from the deferred-
// findings ledger, the cross synthesis must dispose it, and gate-finalize
// consumes the ledger entry it resolved (see framework/verification_scope.md
// §Coverage Model → Deferred findings).
type DeferredFinding struct {
	SourceUnit   string  `json:"source_unit"`
	SourceRun    string  `json:"source_run"`
	EvidencePath string  `json:"evidence_path"`
	Reason       string  `json:"reason"`
	Finding      Finding `json:"finding"`
}

// Rejection kinds distinguish a defective report the reviewer can fix from an
// input-drift or run-state failure the coordinator must recover by replanning.
const (
	RejectionKindReport = "report"
	RejectionKindInput  = "input"
)

// InputFailure marks a gate failure caused by the repository input surface or
// run state changing, rather than by a reviewer-fixable report defect. The
// reviewer cannot repair it; the coordinator must replan the run.
type InputFailure struct {
	Err error
}

func (e *InputFailure) Error() string {
	if e == nil || e.Err == nil {
		return ""
	}
	return e.Err.Error()
}

func (e *InputFailure) Unwrap() error { return e.Err }

// WrapInputFailure marks err as an input/run-state failure. Existing input
// failures are returned unchanged so the nearest detail stays first.
func WrapInputFailure(err error) error {
	if err == nil {
		return nil
	}
	var failure *InputFailure
	if errors.As(err, &failure) {
		return err
	}
	return &InputFailure{Err: err}
}

// IsInputFailure reports whether err is an input/run-state failure.
func IsInputFailure(err error) bool {
	var failure *InputFailure
	return errors.As(err, &failure)
}

// InputRejected reports whether the session's latest recorded outcome is a
// rejection caused by input drift or run-state change. Such a session cannot be
// fixed by a report correction and must be recovered by replanning the run.
func InputRejected(state *SessionState) bool {
	if state == nil || state.Status != SessionRejected || len(state.Attempts) == 0 {
		return false
	}
	return state.Attempts[len(state.Attempts)-1].RejectionKind == RejectionKindInput
}

// Attempt is one submission of a session report. Every submission is recorded
// — accepted and rejected alike — so retry counts and replacement results are
// traceable.
type Attempt struct {
	Attempt         int    `json:"attempt"`
	SubmittedAt     string `json:"submitted_at"`
	Status          string `json:"status"` // accepted | rejected
	RejectionReason string `json:"rejection_reason,omitempty"`
	RejectionKind   string `json:"rejection_kind,omitempty"`
	ResultDigest    string `json:"result_digest"`
}

// SessionState is the persisted mutable state of one reviewer session: the
// computed coverage key batch and, once accepted, the verbatim report and its
// parsed result. A missing state file means pending.
type SessionState struct {
	SessionID             string            `json:"session_id"`
	Keys                  []string          `json:"keys"`
	Status                string            `json:"status"` // pending | accepted | rejected | over_capacity | not_required
	MissionedAt           string            `json:"missioned_at,omitempty"`
	ImportedFrom          string            `json:"imported_from,omitempty"`
	Attempts              []Attempt         `json:"attempts,omitempty"`
	Report                string            `json:"report,omitempty"`
	SemanticDigest        string            `json:"semantic_digest,omitempty"` // the accepted report, verbatim
	Result                *SessionResult    `json:"session_result,omitempty"`
	ConsumedResultDigests map[string]string `json:"consumed_result_digests,omitempty"`
}

// Run is the persisted plan of one gate run: the immutable input snapshot,
// the coverage set that must be judged, and the run mode. It carries no
// sessions: sessions are created under the tooling's computed key batches.
type Run struct {
	ReviewRules   bool        `json:"review_rules,omitempty"`
	Focus         []string    `json:"focus,omitempty"`
	Clauses       clauses.Set `json:"rule_clauses,omitempty"`
	RunID         string      `json:"run_id"`
	SchemaVersion int         `json:"schema_version,omitempty"`
	// Protocol is the gate-wide judging standard used by shared-task
	// fingerprinting and rule validate (which has no partial run). Verify
	// binds each judgment record to its session class and the final synthesis
	// to the cache's `cross` entry; unit validate records per-group Standards.
	Protocol string `json:"protocol,omitempty"`
	// Standards is the per-session judging standard: unit validate one
	// fingerprint per coverage group plus CrossKey for the final synthesis;
	// verify one fingerprint per session class (the records bind their class,
	// and the cache carries the synthesis class's CrossKey entry). Rule
	// validate has no partial run and keeps the single Protocol value.
	Standards     map[string]string            `json:"standards,omitempty"`
	Records       map[string]judgments.Binding `json:"records,omitempty"`
	Gate          string                       `json:"gate"`
	TargetKind    string                       `json:"target_kind"`
	TargetName    string                       `json:"target_name"`
	Target        string                       `json:"target"`
	CreatedAt     string                       `json:"created_at"`
	Status        string                       `json:"status"`
	Mode          string                       `json:"mode"`
	Refs          []Ref                        `json:"refs"`
	Surfaces      []Surface                    `json:"surfaces"`
	ExtraInputs   []string                     `json:"extra_inputs,omitempty"`
	RequiredFiles []string                     `json:"required_files,omitempty"`
	OwnSpecFiles  []string                     `json:"own_spec_files,omitempty"`
	CarriedKeys   []string                     `json:"carried_keys,omitempty"`
	CarriedLenses map[string]string            `json:"carried_lenses,omitempty"`
	// CarriedRelationshipConsumed snapshots the baseline's recorded
	// `Cross item keys` for standing verify relationships this run carries, so
	// rewriting the baseline without a new synthesis preserves their consumed
	// key declarations. Absent entries keep the relationship's coarse
	// coverage-key class fallback.
	CarriedRelationshipConsumed map[string][]string `json:"carried_relationship_consumed,omitempty"`
	// CarriedSynthesisEvidence snapshots the baseline's final-synthesis
	// supplied-evidence pins when a verify run carries a synthesis conclusion
	// without re-running the synthesis. Rewriting the baseline keeps these pins
	// so a later change to cited evidence still stales the carried conclusion.
	CarriedSynthesisEvidence []EvidencePin `json:"carried_synthesis_evidence,omitempty"`
	// RerunKeys are the caller's explicit force-execution overrides. A full or
	// delta plan never imports a matching pending judgment for these keys; a
	// delta plan additionally places the named object/key in the re-run set.
	RerunKeys []string      `json:"rerun_keys,omitempty"`
	Coverage  []CoverageKey `json:"coverage"`
	// ValidateObjects is the per-object judgment catalog derived from the
	// unit spec's fields. It is the audit/delta decomposition of the validate
	// check groups: each key carries the exact read set its judgment depends
	// on. It is fixed at plan time and never rewritten by a session.
	ValidateObjects []validatekeys.Key `json:"validate_objects,omitempty"`
	// RerunObjects is the delta plan's object-level re-run set. A group
	// session receives only these objects; every other object in the group is
	// carried from the baseline catalog.
	RerunObjects []string `json:"rerun_objects,omitempty"`
	// ScanCatalog is the unit-scan row catalog fixed at plan time: every row
	// the spec's structured content declares. A mission carries it as its
	// assigned row set; a delta's ScanRows is a subset of it. The catalog is
	// plan-time state so mission assembly and submission never re-read the
	// spec, and a spec change after planning is caught by the snapshot
	// comparison rather than silently changing the assigned rows.
	ScanCatalog []string `json:"scan_catalog,omitempty"`
	// ScanRows is the unit-scan delta plan's row-level re-run set: the
	// checklist rows whose own pins no longer hold. The scan session of a
	// partial run receives only these rows; every other row is carried from
	// the baseline record. A full run leaves it empty — the session's
	// SessionSpec carries the complete catalog as its assigned row set.
	ScanRows []string `json:"scan_rows,omitempty"`
	// CarriedScanRows snapshots the baseline unit-scan record's rows at plan
	// time. Finalize merges the re-run rows with this snapshot instead of
	// re-reading the baseline cache, so carried evidence stays fixed even when
	// the baseline cache is later replaced or removed.
	CarriedScanRows []judgments.RowPin `json:"carried_scan_rows,omitempty"`
	Relationships   []string           `json:"relationships"`
	// SynthesisRerun forces the final synthesis when the baseline recorded a
	// synthesis conclusion under a synthesis standard the deployed documents
	// no longer reproduce. It is set by the delta planner, not by a caller.
	SynthesisRerun bool            `json:"synthesis_rerun,omitempty"`
	CarriedResults []SessionResult `json:"carried_results,omitempty"`

	// BaselineFindings are the P0/P1 findings of the failure record this run
	// recovers, loaded at plan time. Every re-run check session receives the
	// findings its check keys own and must dispose each one
	// (fixed | not fixed | superseded); gate-finalize retains the not-fixed
	// findings with their baseline grades. A unit validate failure record
	// derives a repair; an unusable record still plans the full scope (see
	// framework/verification_scope.md §Delta Runs → Failure recovery).
	BaselineFindings []Finding `json:"baseline_findings,omitempty"`

	// DeferredFindings are the pending deferrals this run's unit must dispose,
	// loaded from the deferred-findings ledger at plan time (verify unit runs;
	// gate-finalize writes the ledger for the same gate/kind).
	DeferredFindings []DeferredFinding `json:"deferred_findings,omitempty"`
	// Notices records plan-time disclosures (delta scope derivation, carried
	// checks, conservative degradations) for gate-status and the plan output.
	Notices []string `json:"notices,omitempty"`
}

// IsPartial reports whether this run re-executes a derived subset of the
// coverage set rather than the full set. Both delta and the derived repair are
// partial runs: a repair forces the failed (or invalidated) judgments and
// carries the surviving pass conclusions exactly as a delta carries objects.
// ProtocolForSessionKind returns the deployed judging standard bound to one
// verify session class. A record's protocol is its own class's fingerprint, so
// a Step edit re-runs that class only and a shared-document edit re-runs every
// class (framework/validation_cache.md §Standard binding).
func (r *Run) ProtocolForSessionKind(kind string) string {
	if fingerprint, ok := r.Standards[kind]; ok && fingerprint != "" {
		return fingerprint
	}
	return r.Protocol
}

func (r *Run) IsPartial() bool {
	return r.Mode == ModeDelta || r.Mode == ModeRepair
}

// StateRelPath returns the repo-relative path of a run's state file.
func StateRelPath(runID string) string {
	return path.Join(runStateDir, runID, "run.json")
}

func runStatePath(repoRoot, runID string) (string, error) {
	if err := localstate.ValidateID(runID); err != nil {
		return "", err
	}
	return localstate.Path(repoRoot, runStateDir, runID, "run.json")
}

func runDirectoryPath(repoRoot, runID string) (string, error) {
	if err := localstate.ValidateID(runID); err != nil {
		return "", err
	}
	return localstate.Path(repoRoot, runStateDir, runID)
}

func sessionStatePath(repoRoot, runID, sessionID string) (string, error) {
	if err := localstate.ValidateID(runID); err != nil {
		return "", err
	}
	return localstate.Path(repoRoot, runStateDir, runID, "sessions", sessionFileBase(sessionID)+".json")
}

func sessionsDirPath(repoRoot, runID string) (string, error) {
	if err := localstate.ValidateID(runID); err != nil {
		return "", err
	}
	return localstate.Path(repoRoot, runStateDir, runID, "sessions")
}

// sessionFileBase maps the logical session id to a fixed-length filename that
// is valid on every supported filesystem. The original id remains embedded in
// the session state and is validated after loading.
func sessionFileBase(sessionID string) string {
	sum := sha256.Sum256([]byte(sessionID))
	return fmt.Sprintf("%x", sum)
}

// EntryCount reports how many files the snapshot covers (refs with a resolved
// file plus expanded surface entries).
func (r *Run) EntryCount() int {
	n := 0
	for _, ref := range r.Refs {
		if ref.Resolved != "" {
			n++
		}
	}
	for _, surface := range r.Surfaces {
		n += len(surface.Entries)
	}
	return n
}

// CoverageByKey returns the coverage key with the given key, or nil.
func (r *Run) CoverageByKey(key string) *CoverageKey {
	for i := range r.Coverage {
		if r.Coverage[i].Key == key {
			return &r.Coverage[i]
		}
	}
	return nil
}

// validateGateTarget checks the supported gate/kind/target combinations.
func validateGateTarget(gate, targetKind, target string) error {
	switch gate {
	case GateValidate, GateVerify:
	default:
		return fmt.Errorf("invalid gate %q: must be validate or verify", gate)
	}
	switch targetKind {
	case TargetKindUnit:
	case TargetKindRule:
		if gate != GateValidate {
			return fmt.Errorf("rule targets support the validate gate only — got %q", gate)
		}
	default:
		return fmt.Errorf("invalid target kind %q: must be unit or rule", targetKind)
	}
	switch target {
	case TargetCandidate, TargetStable:
	default:
		return fmt.Errorf("invalid target %q: must be candidate or stable", target)
	}
	return nil
}

// validateTargetLayer enforces the file-existence layer boundary: a candidate
// target requires the candidate main file; a stable target is a stable-only
// target (the stable file exists and no candidate file exists).
func validateTargetLayer(repoRoot, targetKind, targetName, target string) error {
	candidate := targetLayerSpecRef(targetKind, targetName, TargetCandidate)
	stable := targetLayerSpecRef(targetKind, targetName, TargetStable)
	hasCandidate := fileExists(filepath.Join(repoRoot, filepath.FromSlash(candidate)))
	hasStable := fileExists(filepath.Join(repoRoot, filepath.FromSlash(stable)))
	if target == TargetCandidate {
		if !hasCandidate {
			return fmt.Errorf("no candidate %s file for %q (%s)", targetKind, targetName, candidate)
		}
		return nil
	}
	if !hasStable {
		return fmt.Errorf("no stable %s file for %q (%s)", targetKind, targetName, stable)
	}
	if hasCandidate {
		return fmt.Errorf("%s %q has a candidate file (%s) — a stable target is a stable-only confirmation; use --target candidate", targetKind, targetName, candidate)
	}
	return nil
}

// PlanOptions controls one gate-plan mutation. The zero value keeps the normal
// replacement policy: a new plan replaces the previous open run for the same
// (gate, target, layer) unless that run has missioned but unaccepted sessions,
// or accepted reviewer sessions without pending records.
type PlanOptions struct {
	Preview bool
	Focus   []string
	// ReplaceOpen explicitly permits replacing an open run with missioned but
	// unaccepted sessions, or accepted reviewer sessions without pending
	// records. Without it, the planner refuses: replacing such a run would
	// discard session work that has no durable accepted result yet. A reused
	// canonical judgment is already durable in the judgment store and never
	// blocks replacement.
	ReplaceOpen bool
}

// Plan resolves the run's input surface, applies the agent-declared extra
// inputs, computes the coverage set, and persists the run with no sessions.
// Any previous run for the same (gate, target kind, target name, layer) is
// replaced under the replacement policy in PlanOptions. The coverage set and
// the input snapshot are fixed here, before any executor reads input.
func Plan(repoRoot, gate, targetKind, targetName, target, mode string, extraInputs, rerunKeys, relationships []string, now time.Time) (*Run, error) {
	return PlanWithOptions(repoRoot, gate, targetKind, targetName, target, mode, extraInputs, rerunKeys, relationships, now, PlanOptions{})
}

// PlanWithOptions is Plan with explicit replacement policy.
func PlanWithOptions(repoRoot, gate, targetKind, targetName, target, mode string, extraInputs, rerunKeys, relationships []string, now time.Time, opts PlanOptions) (*Run, error) {
	// Validate the target name before the mutation lock touches the working
	// tree: an invalid name must fail without creating meta/ or a lock file
	// (tooling/README.md §Target names).
	if err := specpaths.ValidateTargetName(targetKind, targetName); err != nil {
		return nil, err
	}
	if opts.Preview {
		return planUnlocked(repoRoot, gate, targetKind, targetName, target, mode, extraInputs, rerunKeys, relationships, now, opts)
	}
	var planned *Run
	err := WithMutation(repoRoot, func() error {
		var err error
		planned, err = planUnlocked(repoRoot, gate, targetKind, targetName, target, mode, extraInputs, rerunKeys, relationships, now, opts)
		return err
	})
	return planned, err
}

// Extend adds supplementary evidence inputs to an OPEN run in place, under the
// repository mutation lock, without replacing the run. The added entries join
// the run snapshot exactly as plan-time manifest entries do (physical refs,
// logical rule refs, directory surfaces) and join every read surface they
// broaden. The coverage keys and accepted sessions stay fixed: a supplement
// broadens what sessions may read, not what their plan required them to read.
// Uncovered keys re-mission with the extended read refs. An input the run
// already carries is ignored; extending with only such inputs reports no new
// inputs.
func Extend(repoRoot, runID string, extraInputs []string, now time.Time) (*Run, error) {
	if err := localstate.ValidateID(runID); err != nil {
		return nil, err
	}
	var extended *Run
	err := WithMutation(repoRoot, func() error {
		run, err := Load(repoRoot, runID)
		if err != nil {
			return err
		}
		if run.Status != StatusOpen {
			return fmt.Errorf("run %s is %s — only an open run can be extended", runID, run.Status)
		}
		d, err := NewDerivation(repoRoot)
		if err != nil {
			return err
		}
		added, err := d.appendRunInputs(run, extraInputs)
		if err != nil {
			return err
		}
		if len(added) == 0 {
			return fmt.Errorf("no new inputs — every declared path is already part of run %s", runID)
		}
		if err := validateSnapshotPaths(repoRoot, run.Refs, run.Surfaces); err != nil {
			return err
		}
		run.Notices = append(run.Notices, fmt.Sprintf("evidence extended (%s): added %s; accepted sessions remain valid — the supplement broadens available read refs, not the required surface; uncovered keys re-mission with the extended refs", now.UTC().Format(timestampLayout), strings.Join(added, ", ")))
		if err := writeRun(repoRoot, run); err != nil {
			return err
		}
		extended = run
		return nil
	})
	return extended, err
}

// appendRunInputs normalizes and adds agent-declared supplementary evidence
// inputs to a run: physical paths become snapshot refs (SourceInput), logical
// references become logical refs, and directories become SourceInput surfaces
// expanded to their repository-content files. Duplicate and already-present
// inputs are ignored. It returns the canonical spellings actually added.
func (d *Derivation) appendRunInputs(run *Run, inputs []string) ([]string, error) {
	repoRoot := d.root
	seenRefs := map[string]bool{}
	for _, ref := range run.Refs {
		seenRefs[ref.Ref] = true
	}
	seenSurfaces := map[string]bool{}
	for _, surface := range run.Surfaces {
		seenSurfaces[surface.Path] = true
	}
	var added []string
	for _, input := range inputs {
		input = strings.TrimSpace(input)
		if input == "" {
			continue
		}
		canonical := input
		if !isLogicalRef(canonical) {
			var err error
			canonical, err = repopath.Canonical(repoRoot, input)
			if err != nil {
				return nil, fmt.Errorf("input %q: %w", input, err)
			}
			if ref, ok := LogicalRuleRefForPath(canonical); ok {
				// A rule file is carried by its logical reference at every
				// boundary downstream, so a manifest's physical spelling is
				// normalized here — at the one point where inputs enter the
				// snapshot — instead of being rejected (or made
				// undeclarable) by each consumer.
				canonical = ref
			} else if ref, ok := specpaths.LogicalUnitRefForPath(repoRoot, canonical); ok {
				// A unit spec or evidence record is carried by its logical
				// reference for the same reason: the recorded evidence must
				// survive the file's layer move (a promote), or the run's
				// own recorded pins would dangle against a path the move
				// retired.
				canonical = ref
			}
		}
		if !stringInSlice(run.ExtraInputs, canonical) {
			run.ExtraInputs = append(run.ExtraInputs, canonical)
			added = append(added, canonical)
		}
		if isLogicalRef(canonical) {
			if seenRefs[canonical] {
				continue
			}
			seenRefs[canonical] = true
			entry := refreshRef(repoRoot, Ref{Ref: canonical, Source: SourceInput})
			if entry.Resolved == "" {
				// A logical reference is fixed into the snapshot here, so it
				// must resolve at this boundary — the same boundary where a
				// physical input is stat-checked below. An entry that
				// resolves to no file is unreadable by every assigned
				// session, and the only consumer that needs the resolution
				// (finalize's evidence assembly) would reject the finished
				// run: a whole accepted round discarded where a rejected
				// input costs one command, and extend cannot remove the
				// entry once it is in the snapshot.
				return nil, fmt.Errorf("input %q resolves to no file — units and bound rules resolve current-layer (candidate first, stable fallback), global rules stable-only; a unit evidence reference is spelled unit:{name}:evidence", canonical)
			}
			run.Refs = append(run.Refs, entry)
			continue
		}
		abs := filepath.Join(repoRoot, filepath.FromSlash(canonical))
		info, err := os.Stat(abs)
		if err != nil {
			return nil, fmt.Errorf("input %q: %v", input, err)
		}
		if info.IsDir() {
			if seenSurfaces[canonical] {
				continue
			}
			seenSurfaces[canonical] = true
			surface, err := d.resolveSurface(Surface{Path: canonical, Source: SourceInput})
			if err != nil {
				return nil, fmt.Errorf("input %q: %w", input, err)
			}
			run.Surfaces = append(run.Surfaces, surface)
			continue
		}
		if seenRefs[canonical] {
			continue
		}
		seenRefs[canonical] = true
		run.Refs = append(run.Refs, refreshRef(repoRoot, Ref{Ref: canonical, Source: SourceInput}))
	}
	return added, nil
}

// WithMutation serializes one complete gate-run state transition across
// processes. Callers must enter before loading mutable run state and hold the
// lock through the final write or cache publication.
func WithMutation(repoRoot string, fn func() error) error {
	return localstate.WithExclusiveLock(repoRoot, mutationLockDir, mutationLock, mutationTimeout, fn)
}

// TargetedInvalidation is the complete, repository-locked result of recording
// a targeted P0/P1: invalidated immutable evidence, the canonical cache
// transition, and matching open runs that cannot overwrite recovery state.
type TargetedInvalidation struct {
	Cache                  *validationcache.TargetedInvalidation
	InvalidatedRunIDs      []string
	InvalidatedJudgmentIDs []string
}

// InvalidateTargeted records targeted P0/P1 recovery state and invalidates
// every matching open plan under the same mutation lock used by plan, submit,
// and finalize. This ordering closes the race where an older plan could write
// a pass cache after the targeted finding was recorded.
func InvalidateTargeted(repoRoot, gate, targetKind, targetName, target string, checkKeys []string) (*TargetedInvalidation, error) {
	if err := validateGateTarget(gate, targetKind, target); err != nil {
		return nil, err
	}
	if err := specpaths.ValidateTargetName(targetKind, targetName); err != nil {
		return nil, err
	}
	if err := validateTargetLayer(repoRoot, targetKind, targetName, target); err != nil {
		return nil, err
	}
	var keys []string
	for _, raw := range checkKeys {
		key := strings.TrimSpace(raw)
		if key == "" {
			return nil, fmt.Errorf("targeted invalidation check key must not be empty")
		}
		keys = append(keys, key)
	}
	keys = dedupeSorted(keys)
	if len(keys) == 0 {
		return nil, fmt.Errorf("at least one targeted invalidation check key is required")
	}

	result := &TargetedInvalidation{}
	err := WithMutation(repoRoot, func() error {
		if gate == GateVerify {
			items, err := verifyItems(repoRoot, &Run{TargetKind: targetKind, TargetName: targetName, Target: target})
			if err != nil {
				return err
			}
			for i, key := range keys {
				if stringInSlice(items, key) {
					keys[i] = reviewKey(SessionKindItem, targetName, key)
				}
			}
			keys = dedupeSorted(keys)
			refs, err := targetedVerifyReferences(repoRoot, targetName, target, keys)
			if err != nil {
				return err
			}
			reason := fmt.Sprintf("targeted P0/P1: verify@%s (%s), checks: %s", targetName, target, strings.Join(keys, ", "))
			for _, ref := range refs {
				if err := judgments.Invalidate(repoRoot, ref, reason); err != nil {
					return err
				}
				result.InvalidatedJudgmentIDs = append(result.InvalidatedJudgmentIDs, ref.ID)
			}
		}
		ids, err := invalidateOpenRunsFor(repoRoot, gate, targetKind, targetName, target, keys)
		if err != nil {
			return err
		}
		result.InvalidatedRunIDs = ids
		cacheResult, err := validationcache.InvalidateGateCache(repoRoot, targetKind, targetName, gate, target, keys)
		if err != nil {
			return err
		}
		result.Cache = cacheResult
		// Retire only the contradicted pending judgments, including their owning validate groups.
		identity := &Run{TargetKind: targetKind, TargetName: targetName, Target: target, Gate: gate}
		for _, key := range keys {
			if gate == GateValidate && targetKind == TargetKindUnit {
				if group, ok := validateGroupForCheck(key); ok {
					key = group
				}
			}
			path, err := pendingKeyPath(repoRoot, identity, key)
			if err != nil {
				return err
			}
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
		return nil
	})
	return result, err
}

// checkPromisePlanInputs enforces the promise model at gate-plan time. A unit
// without `## Promises` has no declarable contract or verification keys, so no
// gate run can be planned for it.
func checkPromisePlanInputs(repoRoot, gate, targetKind, targetName, target string) error {
	if targetKind != TargetKindUnit {
		return nil
	}
	if gate != GateValidate && gate != GateVerify {
		return nil
	}
	if target == TargetStable {
		candidate := specpaths.CandidateUnitSpecFileRef(targetName)
		if _, err := os.Stat(filepath.Join(repoRoot, filepath.FromSlash(candidate))); err == nil {
			// The layer rule owns the stable-only diagnosis; do not replace it
			// with a promise-model error for a target that cannot be used.
			return nil
		}
	}
	relPath := targetLayerSpecRef(targetKind, targetName, target)
	data, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(relPath)))
	if err != nil {
		if os.IsNotExist(err) {
			// The layer validator owns the missing-target diagnosis; let it
			// report the candidate/stable requirement.
			return nil
		}
		return fmt.Errorf("read promise spec %s: %w", relPath, err)
	}
	content := string(data)
	if !specvalidation.HasPromisesSection(content) {
		return fmt.Errorf("unit %s has no `## Promises` section: a unit spec follows the three-section promise model, so a %s run cannot be planned (see framework/core/promise_model.md)", targetName, gate)
	}
	var issues []string
	for _, check := range specvalidation.CheckPromiseSpec(content, targetName) {
		if check.Status == specvalidation.Fail {
			issues = append(issues, check.Name+": "+check.Details)
		}
	}
	if graph := specvalidation.CheckPromiseGraphScope(repoRoot, specvalidation.PromiseScopeForLayer(target), targetName); graph.Status == specvalidation.Fail {
		issues = append(issues, graph.Name+": "+graph.Details)
	}
	if len(issues) > 0 {
		return fmt.Errorf("promise model invalid for %s: %s — run `specflowctl validate promise-model --unit %s --layer %s` first", relPath, strings.Join(issues, "; "), targetName, target)
	}
	return nil
}

func planUnlocked(repoRoot, gate, targetKind, targetName, target, mode string, extraInputs, rerunKeys, relationships []string, now time.Time, opts PlanOptions) (*Run, error) {
	// Check the candidate before deriving delta work or replacing any open run.
	if gate == GateValidate && target == TargetCandidate {
		if err := validateTargetLayer(repoRoot, targetKind, targetName, target); err != nil {
			return nil, err
		}
		var failures []string
		switch targetKind {
		case TargetKindUnit:
			failures = specvalidation.ValidateCandidate(repoRoot, targetName).Failures()
		case TargetKindRule:
			failures = rulevalidation.ValidateRule(repoRoot, targetName).Failures()
		}
		if len(failures) > 0 {
			return nil, fmt.Errorf("candidate precheck failed for %s: %s", targetName, strings.Join(failures, "; "))
		}
	} else if err := checkPromisePlanInputs(repoRoot, gate, targetKind, targetName, target); err != nil {
		return nil, err
	}
	// The plan's reads all precede its writes, so one derivation resolves the
	// run and builds the coverage plan with shared expansions and audit.
	derivation, err := NewDerivation(repoRoot)
	if err != nil {
		return nil, err
	}
	run, err := derivation.resolveRun(gate, targetKind, targetName, target, mode, extraInputs, rerunKeys)
	if err != nil {
		return nil, err
	}
	if err := run.planClauses(repoRoot); err != nil {
		return nil, err
	}
	run.Focus = opts.Focus
	run.Relationships = dedupeSorted(relationships)
	if err := validateRelationships(run); err != nil {
		return nil, err
	}
	coverage, carried, required, notices, err := derivation.buildCoveragePlan(run)
	if err != nil {
		return nil, err
	}
	if err := validateRelationships(run); err != nil {
		return nil, err
	}
	if run.Gate == GateVerify && len(run.ScanRows) == 0 {
		for _, ck := range coverage {
			if ck.Kind == SessionKindUnit {
				run.resetClauses()
				break
			}
		}
	}
	if run.Mode == ModeFull {
		run.resetClauses()
	}
	run.Coverage = coverage
	for _, f := range run.Focus {
		found := false
		for _, ck := range coverage {
			if stringInSlice(run.ReportKeys(ck), f) {
				found = true
			}
		}
		if !found {
			return nil, fmt.Errorf("--focus requires an exact current report key, got %q", f)
		}
	}
	run.CarriedKeys = carried
	if err := validateFullRerunKeys(run); err != nil {
		return nil, err
	}
	if len(carried) > 0 {
		carriedResults, cerr := loadCarriedResults(repoRoot, run, carried)
		if cerr != nil {
			return nil, cerr
		}
		run.CarriedResults = carriedResults
		lenses, cerr := capturedCarriedLenses(repoRoot, run, carried)
		if cerr != nil {
			return nil, cerr
		}
		run.CarriedLenses = lenses
		if gate == GateVerify {
			baseline, err := validationcache.ReadGateBaseline(repoRoot, targetKind, targetName, gate)
			if err != nil {
				return nil, err
			}
			state, err := validatedJudgmentState(baseline)
			if err != nil {
				return nil, err
			}
			if len(state.SynthesisEvidence) > 0 {
				run.CarriedSynthesisEvidence = append([]EvidencePin(nil), state.SynthesisEvidence...)
			}
			for _, key := range carried {
				if ref, ok := state.Records[key]; ok {
					ref.Source = "carried"
					ref.Layer = target
					run.Records[key] = ref
				}
				if IsRelationshipKey(key) {
					name := relationshipName(key)
					if consumed := state.RelationshipConsumed[name]; len(consumed) > 0 {
						if run.CarriedRelationshipConsumed == nil {
							run.CarriedRelationshipConsumed = map[string][]string{}
						}
						run.CarriedRelationshipConsumed[name] = append([]string(nil), consumed...)
					}
				}
			}
		}
	}
	run.RequiredFiles = required
	run.Notices = notices

	// A verify run consumes the unit's pending deferrals: findings another
	// unit's verify synthesis routed here by recorded ownership. Loading
	// them at plan time makes them part of the run's immutable input — the
	// final synthesis must dispose every one of them, exactly like a carried
	// judgment.
	if gate == GateVerify && targetKind == TargetKindUnit {
		deferred, derr := loadDeferredFindings(repoRoot, targetName)
		if derr != nil {
			return nil, derr
		}
		run.DeferredFindings = deferred
	}
	if opts.Preview {
		return run, nil
	}
	replaceNotices, err := removeRunsFor(repoRoot, gate, targetKind, targetName, target, opts.ReplaceOpen)
	if err != nil {
		return nil, err
	}
	run.Notices = append(run.Notices, replaceNotices...)

	runID, err := newRunID(now)
	if err != nil {
		return nil, err
	}
	if err := localstate.ValidateID(runID); err != nil {
		return nil, fmt.Errorf("generated run id: %w", err)
	}
	run.RunID = runID
	run.CreatedAt = now.UTC().Format(timestampLayout)
	if gate == GateVerify && targetKind == TargetKindUnit {
		run.Notices = append(run.Notices, "evidence discovery: the alignment sessions (item sessions and the unit-level scan) read the spec-declared surface (implementation_surface, affects.files, cited affects.evidence_files, rules); the coordinator supplies related tests, callers, callees and dependencies through `--inputs-file`, and a reviewer that needs another file reports a missing read ref so the run can be extended with `specflowctl gate-extend --run "+run.RunID+" --paths <path>` — extending keeps every accepted session, while a new gate-plan would replace the run")
		if notice := stubScanNotice(repoRoot, run); notice != "" {
			run.Notices = append(run.Notices, notice)
		}
	}
	// The unit-scan catalog is plan-time state: the mission carries it as the
	// assigned row set, and submission validates against it. Deriving it here,
	// once, keeps mission assembly from re-reading the spec and makes a spec
	// change after planning a snapshot divergence instead of a silent catalog
	// change.
	if gate == GateVerify && targetKind == TargetKindUnit {
		if cerr := refreshScanCatalog(repoRoot, run); cerr != nil {
			return nil, cerr
		}
	}
	// The plan is published in one write, after every in-memory derivation —
	// including a verify run's shared public tasks — has completed. A visible
	// run state whose code coverage keys carry no task is a plan no submission
	// can ever complete, so it must never be representable on disk: an
	// interruption here leaves no run state at all, and any shared task files
	// already written are reclaimed by the sweep (issue #80).
	if gate == GateVerify {
		if err := prepareSharedChecks(repoRoot, run); err != nil {
			return nil, err
		}
	}
	// Accepted judgments from a replaced run are durable independently of that
	// run. Import every key whose evidence pins still hold as an accepted
	// single-key session before the plan is published, so a replan resumes
	// from the judgments it already paid for instead of re-running them. A
	// failure-record or invalidated baseline still must execute its failed and
	// invalidated judgments; ImportPending skips any key/group that intersects
	// that mandatory set while reusing the unaffected groups.
	importedStates, importNotices, ierr := ImportPending(repoRoot, run)
	if ierr != nil {
		return nil, ierr
	}
	for _, state := range importedStates {
		if err := SaveSessionState(repoRoot, run, state); err != nil {
			return nil, err
		}
	}
	run.Notices = append(run.Notices, importNotices...)
	if err := writeRun(repoRoot, run); err != nil {
		return nil, err
	}
	// Every new plan is a cleanup point: runs of targets that no longer exist,
	// shared task files no surviving run references, and the durable
	// per-target records of retired targets are discarded. The sweep is
	// best-effort — a plan is not failed by leftover state.
	if _, err := SweepOrphanedState(repoRoot); err != nil {
		run.Notices = append(run.Notices, "orphaned-state cleanup failed: "+err.Error())
		if werr := writeRun(repoRoot, run); werr != nil {
			return nil, werr
		}
	}
	return run, nil
}

// resolveRun validates the run request and resolves its input surface: the
// gate's derived refs and surfaces plus the agent-declared extra inputs. It
// performs no session planning and writes no state, so Plan and the delta
// scope preview share exactly the same input resolution.
// validateFullRerunKeys fails closed on an explicit force-execution key that
// is not part of the full plan's coverage. A delta plan already validates its
// rerun keys against the derived re-run surface; a full plan must reject a typo
// too, otherwise the requested fresh execution would be silently ignored and a
// matching pending judgment could still be imported.
func validateFullRerunKeys(run *Run) error {
	if run.Mode != ModeFull || len(run.RerunKeys) == 0 {
		return nil
	}
	switch classifyRun(run) {
	case classUnitValidate:
		for _, raw := range run.RerunKeys {
			found := false
			for _, group := range unitValidateGroups() {
				if stringInSlice(group.Checks, raw) {
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("--rerun check key %q is not a unit validate check", raw)
			}
		}
	case classRuleValidate:
		for _, raw := range run.RerunKeys {
			if !stringInSlice(RuleValidateChecks(), raw) {
				return fmt.Errorf("--rerun check key %q is not a rule validate check", raw)
			}
		}
	case classUnitVerify:
		currentSet := map[string]bool{}
		for _, ck := range run.Coverage {
			currentSet[ck.Key] = true
		}
		for _, raw := range run.RerunKeys {
			if _, ok := normalizeGateKey(run, raw, currentSet); !ok {
				return fmt.Errorf("--rerun key %q is not in the current coverage surface", raw)
			}
		}
	}
	return nil
}

func (d *Derivation) resolveRun(gate, targetKind, targetName, target, mode string, extraInputs, rerunKeys []string) (*Run, error) {
	repoRoot := d.root
	if err := validateGateTarget(gate, targetKind, target); err != nil {
		return nil, err
	}
	if err := specpaths.ValidateTargetName(targetKind, targetName); err != nil {
		return nil, err
	}
	if err := validateTargetLayer(repoRoot, targetKind, targetName, target); err != nil {
		return nil, err
	}
	switch mode {
	case ModeFull, ModeDelta:
	default:
		return nil, fmt.Errorf("invalid mode %q: must be full or delta", mode)
	}
	refs, surfaces, err := d.derive(gate, targetKind, targetName, target)
	if err != nil {
		return nil, err
	}
	protocol, err := judgments.Protocol(repoRoot, gate, targetKind)
	if err != nil {
		return nil, err
	}
	var standards map[string]string
	switch {
	case gate == GateValidate && targetKind == TargetKindUnit:
		standards, err = ValidateUnitStandards(repoRoot)
		if err != nil {
			return nil, err
		}
	case gate == GateVerify && targetKind == TargetKindUnit:
		// Verify binds its judging standard per session class: a Step or
		// Quality Lens edit re-runs exactly the classes that apply it, while a
		// shared-document edit re-runs every class
		// (framework/validation_cache.md §Standard binding).
		standards = map[string]string{}
		for _, kind := range judgments.VerifySessionKinds {
			fingerprint, ferr := judgments.VerifySessionFingerprint(repoRoot, kind)
			if ferr != nil {
				return nil, ferr
			}
			standards[kind] = fingerprint
		}
	}
	run := &Run{
		SchemaVersion: 2,
		Protocol:      protocol,
		Standards:     standards,
		Records:       map[string]judgments.Binding{},
		Gate:          gate,
		TargetKind:    targetKind,
		TargetName:    targetName,
		Target:        target,
		Status:        StatusOpen,
		Mode:          mode,
		RerunKeys:     dedupeSorted(rerunKeys),
		Refs:          refs,
		Surfaces:      surfaces,
	}
	run.OwnSpecFiles = []string{mainSpecRef(run)}
	if targetKind == TargetKindUnit {
		evidenceFiles, err := unitEvidenceRecordPath(repoRoot, targetName, target)
		if err != nil {
			return nil, err
		}
		run.OwnSpecFiles = append(run.OwnSpecFiles, evidenceFiles...)
	}
	// Mark the formal rule references before supplemental inputs join the run.
	if gate == GateVerify {
		if err := d.addReviewInputs(run); err != nil {
			return nil, err
		}
	}
	if _, err := d.appendRunInputs(run, extraInputs); err != nil {
		return nil, err
	}
	// The per-object validate catalog is derived from the spec graph, the
	// formal rule references and the embedded check contract. Supplemental
	// rules are readable context and cannot add catalog objects. An unparseable graph or an unresolved
	// source anchor fails the plan before any run state is written: a catalog
	// built over an ambiguous graph would carry the wrong read sets.
	if gate == GateValidate && targetKind == TargetKindUnit {
		mainSpec := run.OwnSpecFiles[0]
		data, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(mainSpec)))
		if err != nil {
			return nil, fmt.Errorf("read validate spec %s: %w", mainSpec, err)
		}
		graph, err := validatekeys.Parse(targetName, string(data))
		if err != nil {
			return nil, fmt.Errorf("derive validate key catalog: %w", err)
		}
		if len(graph.UnresolvedRefs) > 0 {
			return nil, fmt.Errorf("validate key catalog has unresolved refs: %s", strings.Join(graph.UnresolvedRefs, ", "))
		}
		contract, err := validatekeys.DefaultContract()
		if err != nil {
			return nil, fmt.Errorf("load validate check contract: %w", err)
		}
		ruleIDs, err := specpaths.StableGlobalRuleIDs(repoRoot)
		if err != nil {
			return nil, fmt.Errorf("list stable global rules: %w", err)
		}
		var evidenceBase string
		var evidenceSections []validatekeys.EvidenceSection
		for _, path := range run.OwnSpecFiles {
			clean := filepath.ToSlash(path)
			if !strings.Contains(clean, "/evidence/") {
				continue
			}
			base := strings.TrimSuffix(filepath.Base(clean), ".md")
			if base == "" {
				continue
			}
			evidenceBase = base
			data, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(path)))
			if err != nil {
				return nil, fmt.Errorf("read evidence record %s: %w", path, err)
			}
			sections, err := validatekeys.ParseEvidenceRecord(base, string(data), graph)
			if err != nil {
				return nil, fmt.Errorf("evidence record: %w", err)
			}
			evidenceSections = sections
		}
		catalog := validatekeys.BuildCatalog(graph, validatekeys.CatalogInput{
			Unit:             targetName,
			Rules:            ruleIDs,
			EvidenceBase:     evidenceBase,
			EvidenceSections: evidenceSections,
		}, contract)
		run.ValidateObjects = catalog.Keys
	}
	// The derived refs and surfaces are validated inside derive; extra inputs
	// are appended afterwards, so re-validate the complete set. A logical
	// reference whose resolution escapes the repository must be rejected here,
	// before any run state is written (see framework/verification_scope.md
	// §Coverage Model → Input roles).
	if err := validateSnapshotPaths(repoRoot, run.Refs, run.Surfaces); err != nil {
		return nil, err
	}
	sortRefs(run.Refs)
	sortSurfaces(run.Surfaces)
	sort.Strings(run.ExtraInputs)
	return run, nil
}

func stringInSlice(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// Load reads a run state by id. A malformed or missing run is an error — the
// caller fails closed.
func Load(repoRoot, runID string) (*Run, error) {
	runID = strings.TrimSpace(runID)
	if err := localstate.ValidateID(runID); err != nil {
		return nil, err
	}
	statePath, err := runStatePath(repoRoot, runID)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(statePath)
	if err != nil {
		return nil, fmt.Errorf("cannot read gate run %s: %w", runID, err)
	}
	run := &Run{}
	if err := json.Unmarshal(data, run); err != nil {
		return nil, fmt.Errorf("cannot parse gate run %s: %w", runID, err)
	}
	if err := localstate.BindID(runID, run.RunID); err != nil {
		return nil, fmt.Errorf("gate run %s has invalid identity: %w", runID, err)
	}
	if run.RunID == "" || run.Gate == "" || run.TargetKind == "" || run.TargetName == "" || run.Target == "" || run.Status == "" || run.Mode == "" {
		return nil, fmt.Errorf("gate run %s is missing required fields", runID)
	}
	if run.Records == nil {
		run.Records = map[string]judgments.Binding{}
	}
	switch run.Status {
	case StatusOpen, StatusConsumed, StatusInvalidated:
	default:
		return nil, fmt.Errorf("gate run %s has invalid status %q", runID, run.Status)
	}
	if err := validateGateTarget(run.Gate, run.TargetKind, run.Target); err != nil {
		return nil, fmt.Errorf("gate run %s: %w", runID, err)
	}
	if err := validateRelationships(run); err != nil {
		return nil, err
	}
	if err := validateCoverage(run, run.Coverage); err != nil {
		return nil, fmt.Errorf("gate run %s has an invalid coverage set: %w", runID, err)
	}
	if err := validatePlannedVerify(run); err != nil {
		return nil, fmt.Errorf("gate run %s has an invalid coverage set: %w", runID, err)
	}
	if run.Gate == GateVerify && run.SchemaVersion != 2 {
		return nil, fmt.Errorf("verify run does not carry the current protocol; replan a full verify")
	}
	return run, nil
}

// ListRuns reads every run state under meta/gate_runs, newest first. Entries
// that cannot be loaded are skipped — a status listing never fails on a
// stray file.
func ListRuns(repoRoot string) ([]*Run, error) {
	dir := filepath.Join(repoRoot, filepath.FromSlash(runStateDir))
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read gate run directory: %w", err)
	}
	var runs []*Run
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		run, err := Load(repoRoot, entry.Name())
		if err != nil {
			continue
		}
		runs = append(runs, run)
	}
	sort.Slice(runs, func(i, j int) bool { return runs[i].RunID > runs[j].RunID })
	return runs, nil
}

// LoadSessionState reads one session's state. A missing state file means the
// session is still pending.
func LoadSessionState(repoRoot string, run *Run, sessionID string) (*SessionState, error) {
	state, err := readSessionStateFile(repoRoot, run, sessionID)
	if err != nil {
		return nil, WrapInputFailure(err)
	}
	if state != nil {
		return state, nil
	}
	states, err := sharedStates(repoRoot, run, nil)
	if err != nil {
		return nil, WrapInputFailure(err)
	}
	for _, s := range states {
		if s.SessionID == sessionID {
			return s, nil
		}
	}
	return &SessionState{SessionID: sessionID, Status: SessionPending}, nil
}

// LoadSessionStateRecord reads one session's persisted state record without
// projecting shared bindings. A missing record yields a pending state.
func LoadSessionStateRecord(repoRoot string, run *Run, sessionID string) (*SessionState, error) {
	state, err := readSessionStateFile(repoRoot, run, sessionID)
	if err != nil {
		return nil, WrapInputFailure(err)
	}
	if state != nil {
		return state, nil
	}
	return &SessionState{SessionID: sessionID, Status: SessionPending}, nil
}

// readSessionStateFile reads the session's own state file, or nil when the
// session has none. LoadSessionState additionally projects accepted shared
// records, which reads the whole coverage set; callers that only need the
// recorded assignment lifecycle use this instead.
func readSessionStateFile(repoRoot string, run *Run, sessionID string) (*SessionState, error) {
	statePath, err := sessionStatePath(repoRoot, run.RunID, sessionID)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(statePath)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("cannot read session %q state: %w", sessionID, err)
	}
	state := &SessionState{}
	if err := json.Unmarshal(data, state); err != nil {
		return nil, fmt.Errorf("cannot parse session %q state: %w", sessionID, err)
	}
	if state.SessionID != sessionID || state.Status == "" {
		return nil, fmt.Errorf("session %q state is missing required fields", sessionID)
	}
	return state, nil
}

// LoadSessionStates reads every session state under the run directory and
// projects reused canonical judgments into synthetic accepted states. A
// missing directory means no session has been created. Entries that cannot be
// loaded are an error — a corrupt session state must not silently drop a
// judgment.
func LoadSessionStates(repoRoot string, run *Run) ([]*SessionState, error) {
	states, err := LoadSessionStateFiles(repoRoot, run)
	if err != nil {
		return nil, WrapInputFailure(err)
	}
	states, err = sharedStates(repoRoot, run, states)
	if err != nil {
		return nil, WrapInputFailure(err)
	}
	return states, nil
}

// LoadSessionStateFiles reads only the session lifecycle states persisted
// under the run's sessions directory. It omits the synthetic accepted states
// LoadSessionStates projects from reused canonical judgments: those records are
// already durable in the judgment store, so a caller deciding whether replacing
// the run would discard unrecoverable work must see recorded sessions only.
func LoadSessionStateFiles(repoRoot string, run *Run) ([]*SessionState, error) {
	dir, err := sessionsDirPath(repoRoot, run.RunID)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read sessions directory: %w", err)
	}
	var states []*SessionState
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, rerr := os.ReadFile(filepath.Join(dir, entry.Name()))
		if rerr != nil {
			return nil, fmt.Errorf("cannot read session state %s: %w", entry.Name(), rerr)
		}
		state := &SessionState{}
		if uerr := json.Unmarshal(data, state); uerr != nil {
			return nil, fmt.Errorf("cannot parse session state %s: %w", entry.Name(), uerr)
		}
		if state.SessionID == "" || state.Status == "" {
			return nil, fmt.Errorf("session state %s is missing required fields", entry.Name())
		}
		states = append(states, state)
	}
	sort.Slice(states, func(i, j int) bool { return states[i].SessionID < states[j].SessionID })
	return states, nil
}

// sessionStatesIntact reports whether every session state file LoadSessionStates
// would read is readable, parsable, and carries its required fields. The check
// separates repairable session-progress damage from permanent evidence
// failure: an unusable session state file can be removed to reopen its session
// (a missing session state means the session is still pending), while a dead
// evidence binding has no repair inside the run. The orphan sweep reclaims
// only the permanent class (see unresumableEvidence in cleanup.go).
func sessionStatesIntact(repoRoot string, run *Run) bool {
	dir, err := sessionsDirPath(repoRoot, run.RunID)
	if err != nil {
		return false
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return true
	}
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return false
		}
		state := &SessionState{}
		if err := json.Unmarshal(data, state); err != nil {
			return false
		}
		if state.SessionID == "" || state.Status == "" {
			return false
		}
	}
	return true
}

// marshalSessionState encodes one session's state exactly as SaveSessionState
// persists it.
func marshalSessionState(state *SessionState) ([]byte, error) {
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode session %s state: %w", state.SessionID, err)
	}
	return append(data, '\n'), nil
}

// SaveSessionState persists one session's state atomically. Session state
// files are independent, so concurrent submissions of different sessions never
// contend.
func SaveSessionState(repoRoot string, run *Run, state *SessionState) error {
	data, err := marshalSessionState(state)
	if err != nil {
		return err
	}
	statePath, err := sessionStatePath(repoRoot, run.RunID, state.SessionID)
	if err != nil {
		return err
	}
	if err := writeFileAtomic(statePath, data, 0644); err != nil {
		return fmt.Errorf("write session %s state: %w", state.SessionID, err)
	}
	return nil
}

// Compare re-resolves the derived input surface and re-hashes the stored
// entries, returning one line per divergence (sorted). An empty result means
// the snapshot is unchanged. An input surface that no longer resolves at all
// (a removed main spec, an unreadable input) is reported as a divergence —
// the snapshot cannot be verified, so the run must not be finalized.
func Compare(repoRoot string, run *Run) ([]string, error) {
	drift, err := CompareDetailed(repoRoot, run)
	if err != nil {
		return nil, err
	}
	return drift.Divergences, nil
}

// SnapshotDrift is the structured result of the input-snapshot comparison:
// every divergence line plus the classification the finalize salvage needs.
type SnapshotDrift struct {
	// Drifted lists the canonical declarations (logical refs and snapshot
	// paths) whose recorded content is no longer current: a modified hash, a
	// moved layer resolution, a recorded file that disappeared, or a provider
	// contract pin whose consumed promise moved. These are the declarations the
	// coverage read sets intersect to compute which judgments a finalize
	// salvage must invalidate.
	Drifted []string
	// ChangedPromises lists the consumed provider promise ids whose contract
	// fingerprints changed since gate-plan. They let salvage attribute a
	// provider change to the checks/objects that actually read that promise.
	ChangedPromises []string
	// Divergences lists every divergence line (sorted), structural ones
	// included.
	Divergences []string
	// Structural reports whether any divergence changed the surface shape
	// itself — a ref or surface that appeared or disappeared, a new file
	// inside a declared surface, a moved review protocol, an unresolvable
	// surface. A structurally diverged run cannot be salvaged: the cache's
	// entry set IS the input surface, so the entry set itself is no longer
	// representable at the recorded snapshot.
	Structural bool
}

// DriftedSet returns the drifted declarations as a set keyed by their
// canonical spelling.
func (d SnapshotDrift) DriftedSet() map[string]bool {
	set := make(map[string]bool, len(d.Drifted))
	for _, decl := range d.Drifted {
		set[decl] = true
	}
	return set
}

// ChangedPromiseSet returns the moved provider promise ids as a set.
func (d SnapshotDrift) ChangedPromiseSet() map[string]bool {
	set := make(map[string]bool, len(d.ChangedPromises))
	for _, id := range d.ChangedPromises {
		set[id] = true
	}
	return set
}

// CompareDetailed is Compare with structured classification: content drift
// (which declarations changed) is separated from structural divergence
// (which discards the run — see SnapshotDrift.Structural).
func CompareDetailed(repoRoot string, run *Run) (SnapshotDrift, error) {
	drift := SnapshotDrift{}
	if run.Status != StatusOpen {
		return drift, fmt.Errorf("gate run %s is %s — only an open run can be finalized; plan a new run", run.RunID, run.Status)
	}
	derivation, err := NewDerivation(repoRoot)
	if err != nil {
		return drift, err
	}
	refs, surfaces, err := derivation.derive(run.Gate, run.TargetKind, run.TargetName, run.Target)
	if err != nil {
		drift.Divergences = []string{fmt.Sprintf("input surface no longer resolvable: %v", err)}
		drift.Structural = true
		return drift, nil
	}
	if run.Gate == GateVerify {
		current, err := derivation.resolveRun(run.Gate, run.TargetKind, run.TargetName, run.Target, ModeFull, run.ExtraInputs, nil)
		if err != nil {
			drift.Divergences = []string{err.Error()}
			drift.Structural = true
			return drift, nil
		}
		if !maps.Equal(current.Standards, run.Standards) || current.Protocol != run.Protocol {
			drift.Divergences = []string{"review protocol changed"}
			drift.Structural = true
			return drift, nil
		}
		var derived []Ref
		for _, ref := range current.Refs {
			if ref.Source != SourceInput {
				derived = append(derived, ref)
			}
		}
		refs = derived
	}
	// The derived part is re-derived; the agent-declared part (the input
	// manifest entries) is re-resolved from the stored entries. The two parts are compared
	// separately so a replaced or missing entry on either side is reported.
	var derivedStoredRefs, inputStoredRefs, inputCurrentRefs []Ref
	for _, ref := range run.Refs {
		if ref.Source == SourceInput {
			inputStoredRefs = append(inputStoredRefs, ref)
			if !isLogicalRef(ref.Ref) {
				if _, err := repopath.Canonical(repoRoot, ref.Ref); err != nil {
					return drift, fmt.Errorf("input %q is no longer project-contained: %w", ref.Ref, err)
				}
			}
			inputCurrentRefs = append(inputCurrentRefs, refreshRef(repoRoot, ref))
		} else {
			derivedStoredRefs = append(derivedStoredRefs, ref)
		}
	}
	var derivedStoredSurfaces, inputStoredSurfaces, inputCurrentSurfaces []Surface
	for _, surface := range run.Surfaces {
		if surface.Source == SourceInput {
			inputStoredSurfaces = append(inputStoredSurfaces, surface)
			current, err := derivation.resolveSurface(surface)
			if err != nil {
				return drift, fmt.Errorf("input surface %q is no longer project-contained: %w", surface.Path, err)
			}
			inputCurrentSurfaces = append(inputCurrentSurfaces, current)
		} else {
			derivedStoredSurfaces = append(derivedStoredSurfaces, surface)
		}
	}
	for _, pair := range [][2][]Ref{{derivedStoredRefs, refs}, {inputStoredRefs, inputCurrentRefs}} {
		for _, old := range pair[0] {
			if run.ClauseRefCurrent(repoRoot, old) {
				for i, current := range pair[1] {
					if current.Ref == old.Ref {
						pair[1][i].Hash = old.Hash
					}
				}
			}
		}
	}
	refLines, refDrift, refPromises, refStructural := diffRefs(derivedStoredRefs, refs)
	inputLines, inputDrift, inputPromises, inputStructural := diffRefs(inputStoredRefs, inputCurrentRefs)
	surfaceLines, surfaceDrift, surfaceStructural := diffSurfaces(derivedStoredSurfaces, surfaces)
	inputSurfaceLines, inputSurfaceDrift, inputSurfaceStructural := diffSurfaces(inputStoredSurfaces, inputCurrentSurfaces)
	drift.Divergences = append(drift.Divergences, refLines...)
	drift.Divergences = append(drift.Divergences, inputLines...)
	drift.Divergences = append(drift.Divergences, surfaceLines...)
	drift.Divergences = append(drift.Divergences, inputSurfaceLines...)
	drift.Drifted = append(drift.Drifted, refDrift...)
	drift.Drifted = append(drift.Drifted, inputDrift...)
	drift.Drifted = append(drift.Drifted, surfaceDrift...)
	drift.Drifted = append(drift.Drifted, inputSurfaceDrift...)
	drift.ChangedPromises = append(drift.ChangedPromises, refPromises...)
	drift.ChangedPromises = append(drift.ChangedPromises, inputPromises...)
	drift.Structural = refStructural || inputStructural || surfaceStructural || inputSurfaceStructural
	sort.Strings(drift.Divergences)
	sort.Strings(drift.Drifted)
	sort.Strings(drift.ChangedPromises)
	drift.ChangedPromises = dedupeStrings(drift.ChangedPromises)
	return drift, nil
}

// Consume concludes a finalized run: the cache is already published when
// Consume returns, so the run's state — and with it the input snapshot and
// the session transcripts — has no reader left. The terminal command removes
// its own artifacts; nothing downstream ever reads a consumed run.
func Consume(repoRoot string, run *Run) error {
	run.Status = StatusConsumed
	if err := writeRun(repoRoot, run); err != nil {
		return err
	}
	return Delete(repoRoot, run)
}

func invalidateOpenRunsFor(repoRoot, gate, targetKind, targetName, target string, checkKeys []string) ([]string, error) {
	runs, err := ListRuns(repoRoot)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, run := range runs {
		if run.Status != StatusOpen || run.Gate != gate || run.TargetKind != targetKind || run.TargetName != targetName || run.Target != target {
			continue
		}
		// The replaced run is a terminal state: the targeted P0/P1 has
		// contradicted its evidence, no submission or finalize can proceed on
		// it, and the recovery path is a fresh plan — so the invalidation
		// removes the state instead of preserving a dead run for audit.
		if err := Delete(repoRoot, run); err != nil {
			return nil, err
		}
		ids = append(ids, run.RunID)
	}
	sort.Strings(ids)
	return ids, nil
}

// Delete removes a run's state directory (a rejected finalize has no usable
// state left).
func Delete(repoRoot string, run *Run) error {
	runDir, err := runDirectoryPath(repoRoot, run.RunID)
	if err != nil {
		return err
	}
	err = os.RemoveAll(runDir)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// AllowsDeclaration reports whether a cache files entry path (a physical repo
// path or a logical reference) belongs to the run's input snapshot.
func (r *Run) AllowsDeclaration(repoRoot, declared string) bool {
	_, ok := r.SnapshotHash(repoRoot, declared)
	return ok
}

// SnapshotRef returns the snapshot entry for one declaration: a logical
// reference matches by name, a physical path by canonical path. Promise-
// governed and read-only-comparison entries are included with their role.
func (r *Run) SnapshotRef(repoRoot, declared string) (Ref, bool) {
	canonical := canonicalPath(repoRoot, declared)
	if isLogicalRef(canonical) {
		for _, ref := range r.Refs {
			if isLogicalRef(ref.Ref) && ref.Ref == canonical {
				return ref, true
			}
		}
		return Ref{}, false
	}
	for _, ref := range r.Refs {
		if !isLogicalRef(ref.Ref) && ref.Ref == canonical {
			return ref, true
		}
	}
	return Ref{}, false
}

// SnapshotPromisePinFor returns the plan-time snapshot pin for one consumed
// provider promise id, together with the promise scope it was recorded in.
func (r *Run) SnapshotPromisePinFor(promiseID string) (SnapshotPromisePin, string, bool) {
	for _, ref := range r.Refs {
		if ref.PinMode != RefPinPromises {
			continue
		}
		for _, pin := range ref.PromisePins {
			if pin.ID != promiseID {
				continue
			}
			scope := ref.PromiseScope
			if scope == "" {
				scope = specvalidation.PromiseScopeForLayer(r.Target)
			}
			return pin, scope, true
		}
	}
	return SnapshotPromisePin{}, "", false
}

// SnapshotPromisePins returns every plan-time provider promise pin in the run
// snapshot, sorted by id.
func (r *Run) SnapshotPromisePins() []SnapshotPromisePin {
	seen := map[string]bool{}
	var out []SnapshotPromisePin
	for _, ref := range r.Refs {
		if ref.PinMode != RefPinPromises {
			continue
		}
		for _, pin := range ref.PromisePins {
			if seen[pin.ID] {
				continue
			}
			seen[pin.ID] = true
			out = append(out, pin)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// SnapshotHash returns the plan-time whole-file hash for one declaration.
// It is the evidence-assembly boundary: callers that read a file later must
// prove that the bytes they used still have this identity before publishing
// evidence derived from them. A promise-governed or read-only-comparison
// entry has no whole-file identity: it is reported as present with an empty
// hash, and callers that require a whole-file pin must reject it.
func (r *Run) SnapshotHash(repoRoot, declared string) (string, bool) {
	if ref, ok := r.SnapshotRef(repoRoot, declared); ok {
		if ref.PinMode == RefPinPromises || ref.PinMode == RefPinNone {
			return "", true
		}
		return ref.Hash, true
	}
	canonical := canonicalPath(repoRoot, declared)
	if isLogicalRef(canonical) {
		return "", false
	}
	for _, surface := range r.Surfaces {
		for _, entry := range surface.Entries {
			if entry.Path == canonical {
				return entry.Hash, true
			}
		}
	}
	return "", false
}

// SessionAllowsDeclaration reports whether a path belongs to one session's
// declared read surface. Run-wide snapshot membership is insufficient: a
// session may not borrow evidence that was assigned only to another session.
func (r *Run) SessionAllowsDeclaration(repoRoot string, session *SessionSpec, declared string) bool {
	canonical := canonicalPath(repoRoot, declared)
	for _, allowed := range session.ReadRefs {
		if isLogicalRef(allowed) {
			if isLogicalRef(canonical) && allowed == canonical {
				return true
			}
			continue
		}
		if canonicalPath(repoRoot, allowed) == canonical {
			return true
		}
	}
	return false
}

// ------------------------------------------------------------
// Surface derivation
// ------------------------------------------------------------

// derive resolves the gate's protocol input surface for one target.
func (d *Derivation) derive(gate, targetKind, targetName, target string) ([]Ref, []Surface, error) {
	repoRoot := d.root
	var refs []Ref
	var surfaces []Surface
	var err error
	switch targetKind {
	case TargetKindUnit:
		switch gate {
		case GateValidate:
			refs, err = deriveUnitValidate(repoRoot, targetName, target)
		case GateVerify:
			refs, surfaces, err = d.deriveUnitCodeGate(targetName, target)
		}
	case TargetKindRule:
		refs, err = deriveRuleValidate(repoRoot, targetName, target)
	}
	if err != nil {
		return nil, nil, err
	}
	if refs == nil && surfaces == nil {
		return nil, nil, fmt.Errorf("unsupported gate %q for %s target", gate, targetKind)
	}
	if err := validateSnapshotPaths(repoRoot, refs, surfaces); err != nil {
		return nil, nil, err
	}
	return refs, surfaces, nil
}

// providerPromisePins maps each provider unit named by content's promise
// depends_on edges to the consumed promise contracts and their fingerprints in
// the run's target promise scope. Provider evidence records are not pinned:
// they are explanatory support truth, not contract.
func providerPromisePins(repoRoot, content, target, self string) (map[string][]SnapshotPromisePin, error) {
	deps := specvalidation.PromiseDependencyIDs(content)
	if len(deps) == 0 {
		return map[string][]SnapshotPromisePin{}, nil
	}
	scope := specvalidation.PromiseScopeForLayer(target)
	current, issues := specvalidation.PromiseFingerprintsForScope(repoRoot, scope)
	if len(issues) > 0 {
		return nil, fmt.Errorf("promise graph: %s", strings.Join(issues, "; "))
	}
	byProvider := map[string][]SnapshotPromisePin{}
	for _, dep := range deps {
		provider := specvalidation.PromiseProvider(dep)
		if provider == "" {
			return nil, fmt.Errorf("promise dependency %q has no provider unit", dep)
		}
		if provider == self {
			continue
		}
		fingerprint, ok := current[dep]
		if !ok {
			return nil, fmt.Errorf("promise dependency %q is unresolved in %s scope", dep, scope)
		}
		byProvider[provider] = append(byProvider[provider], SnapshotPromisePin{ID: dep, Fingerprint: fingerprint})
	}
	for provider := range byProvider {
		pins := byProvider[provider]
		sort.Slice(pins, func(i, j int) bool { return pins[i].ID < pins[j].ID })
		byProvider[provider] = pins
	}
	return byProvider, nil
}

// appendUnitProviderRefs adds a provider unit's main spec to a gate read
// surface. The provider set is derived from promise depends_on by
// specvalidation.PromiseProviderUnits. The ref remains readable by sessions,
// but its snapshot identity is the consumed promise contracts (pins), not the
// provider file bytes: a narrative, acceptance-item, or unconsumed-promise edit
// is not a consumer input change.
//
// The reference is layer-scoped: a candidate run resolves the provider in the
// current layer (candidate preferred, stable fallback) as a logical ref, while
// a stable run reads the published stable provider as a physical ref. A stable
// confirmation must read stable truth — a candidate draft of the provider must
// not enter it — and the run then records the same layer's fingerprints (see
// `framework/core/promise_model.md` §Layer resolution).
func appendUnitProviderRefs(repoRoot string, refs []Ref, unit string, pins []SnapshotPromisePin, target string) ([]Ref, error) {
	scope := specvalidation.PromiseScopeForLayer(target)
	pinCopy := append([]SnapshotPromisePin(nil), pins...)
	if target == TargetStable {
		rel := canonicalPath(repoRoot, specpaths.StableUnitSpecFileRef(unit))
		if !fileExists(filepath.Join(repoRoot, filepath.FromSlash(rel))) {
			return nil, fmt.Errorf("provider unit %q stable spec %s does not exist", unit, rel)
		}
		return append(refs, Ref{
			Ref: rel, Resolved: rel, Source: SourceDerived,
			PinMode: RefPinPromises, PromiseScope: scope, PromisePins: pinCopy,
		}), nil
	}
	key := "unit:" + unit
	resolved := resolveLogical(repoRoot, key)
	if resolved == "" {
		return nil, fmt.Errorf("provider unit %q logical reference resolves to no file", unit)
	}
	return append(refs, Ref{
		Ref: key, Resolved: resolved, Source: SourceDerived,
		PinMode: RefPinPromises, PromiseScope: scope, PromisePins: pinCopy,
	}), nil
}

// comparisonRef is a read-only comparison input: session read refs may name
// it, but it carries no snapshot identity and never makes a run drift.
func comparisonRef(repoRoot, rel string) Ref {
	canonical := canonicalPath(repoRoot, rel)
	return Ref{Ref: canonical, Resolved: canonical, Source: SourceDerived, PinMode: RefPinNone}
}

// deriveUnitValidate resolves a validate unit run's inputs: the unit's own
// spec files in the target layer, the provider units named by its promises'
// depends_on edges (current layer for a candidate, stable layer for a stable
// confirmation), and the bound and global rules. A candidate validate also
// adds the provider's published stable main spec as comparison evidence when
// the provider has a candidate; that copy is read-only evidence, not a
// dependency pin. affects.files are verify inputs and never join this
// surface. Cross-unit edges are one-way: a unit reads the providers it
// declares, never unrelated peers — Check 7 reads only the declared
// dependencies' promises, and Check 9 is the mechanical `specflowctl surfaces`
// audit, which reads the repository directly and needs no peer spec read refs.
func deriveUnitValidate(repoRoot, unitName, target string) ([]Ref, error) {
	unitMain := targetLayerSpecRef(TargetKindUnit, unitName, target)
	content, err := readSpecContent(repoRoot, unitMain)
	if err != nil {
		return nil, err
	}
	var refs []Ref
	refs = append(refs, physicalRef(repoRoot, unitMain, SourceDerived))
	evidenceFiles, err := unitEvidenceRecordPath(repoRoot, unitName, target)
	if err != nil {
		return nil, err
	}
	for _, evidenceFile := range evidenceFiles {
		refs = append(refs, physicalRef(repoRoot, evidenceFile, SourceDerived))
	}
	providerPins, err := providerPromisePins(repoRoot, content, target, unitName)
	if err != nil {
		return nil, err
	}
	for _, provider := range specvalidation.PromiseProviderUnits(content) {
		if provider == unitName {
			continue
		}
		refs, err = appendUnitProviderRefs(repoRoot, refs, provider, providerPins[provider], target)
		if err != nil {
			return nil, err
		}
		// A candidate validate compares the provider's current contract with
		// the contract it published. When the provider has a candidate, the
		// logical ref above resolves that candidate, so add the published
		// stable main spec as read-only comparison evidence. It is not a
		// promise dependency pin: the current-layer contract pin above stays
		// the dependency, and a provider narrative edit must not drift the
		// consumer. See framework/unit_validate_checklist.md Check 7.
		if target != TargetStable && fileExists(filepath.Join(repoRoot, filepath.FromSlash(specpaths.CandidateUnitSpecFileRef(provider)))) {
			stable := specpaths.StableUnitSpecFileRef(provider)
			if fileExists(filepath.Join(repoRoot, filepath.FromSlash(stable))) {
				refs = append(refs, comparisonRef(repoRoot, stable))
			}
		}
	}
	globalIDs, err := specpaths.StableGlobalRuleIDs(repoRoot)
	if err != nil {
		return nil, err
	}
	ruleIDs := append(parseRefList(content, "rule_refs", ""), globalIDs...)
	for _, ruleID := range dedupeSorted(ruleIDs) {
		refs = append(refs, logicalRuleRef(repoRoot, ruleID, SourceDerived))
	}
	sortRefs(refs)
	return refs, nil
}

// specAffectsRefs resolves spec-declared affects.evidence_files paths into
// SourceDerivedAffects refs. They are part of a verify run's read surface —
// item sessions read them as evidence — but they never define the code
// surface or a coverage key, and they never enter a validate read surface. A
// path that does not resolve is skipped here; validate Check 3 and verify
// planning fail closed on their own rules.
func specAffectsRefs(repoRoot string, paths []string) ([]Ref, error) {
	var refs []Ref
	for _, affected := range dedupeStrings(paths) {
		if strings.TrimSpace(affected) == "" || strings.TrimSpace(affected) == "<pending>" {
			continue
		}
		raw := affected
		canonical, err := repopath.Canonical(repoRoot, affected)
		if err != nil {
			return nil, fmt.Errorf("affects path %q: %w", raw, err)
		}
		if fileExists(filepath.Join(repoRoot, filepath.FromSlash(canonical))) {
			refs = append(refs, physicalRef(repoRoot, canonical, SourceDerivedAffects))
		}
	}
	return refs, nil
}

// deriveUnitCodeGate resolves a verify unit run's inputs: the unit's
// own spec files in the target layer plus the declared code surface
// (implementation_surface directories expanded to their repository-content
// files + affects.files). It fails closed before any run state is written on
// an unresolvable declared surface. The promise-model checks already guarantee
// at least one acceptance item (coverage requires every promise to be covered),
// so it never has to reject an item-less spec here.
func (d *Derivation) deriveUnitCodeGate(unitName, target string) ([]Ref, []Surface, error) {
	repoRoot := d.root
	unitMain := targetLayerSpecRef(TargetKindUnit, unitName, target)
	content, err := readSpecContent(repoRoot, unitMain)
	if err != nil {
		return nil, nil, err
	}
	var refs []Ref
	refs = append(refs, physicalRef(repoRoot, unitMain, SourceDerived))
	evidenceFiles, err := unitEvidenceRecordPath(repoRoot, unitName, target)
	if err != nil {
		return nil, nil, err
	}
	for _, evidenceFile := range evidenceFiles {
		refs = append(refs, physicalRef(repoRoot, evidenceFile, SourceDerived))
	}
	providerPins, err := providerPromisePins(repoRoot, content, target, unitName)
	if err != nil {
		return nil, nil, err
	}
	for _, provider := range specvalidation.PromiseProviderUnits(content) {
		if provider == unitName {
			continue
		}
		refs, err = appendUnitProviderRefs(repoRoot, refs, provider, providerPins[provider], target)
		if err != nil {
			return nil, nil, err
		}
	}
	surfaces, err := d.codeSurfaces(content)
	if err != nil {
		return nil, nil, err
	}
	// A cited evidence file is the item judgment's proof: an unresolvable
	// declaration fail-closes here instead of producing a judgment that
	// cannot read its evidence.
	if problems := specvalidation.CheckEvidenceFiles(repoRoot, content); len(problems) > 0 {
		return nil, nil, fmt.Errorf("declared affects.evidence_files cannot resolve to a file — fix the acceptance items before planning a verify run: %s", specvalidation.FormatSurfaceProblems(problems))
	}
	evidenceRefs, err := specAffectsRefs(repoRoot, specvalidation.ExtractAffectsEvidenceFiles(content))
	if err != nil {
		return nil, nil, err
	}
	refs = append(refs, evidenceRefs...)
	sortRefs(refs)
	sortSurfaces(surfaces)
	return refs, surfaces, nil
}

// deriveRuleValidate resolves a validate rule run's inputs: the rule file and,
// for a candidate, its published stable sibling. Rule checks read the rule
// file only; Check 4's promotion-owner test is a live existence fact, and the
// consumer set is derived from current-layer unit rule_refs as a name set at
// mission time, never as input-surface content. Recording consumer file bytes
// would invert the one-way dependency (units reference rules, not the reverse)
// and let an unrelated unit edit stale every rule cache.
func deriveRuleValidate(repoRoot, ruleID, target string) ([]Ref, error) {
	var refs []Ref
	if target == TargetCandidate {
		refs = append(refs, physicalRef(repoRoot, specpaths.RuleCandidateFileRef(ruleID), SourceDerived))
		stable := specpaths.RuleStableFileRef(ruleID)
		if fileExists(filepath.Join(repoRoot, filepath.FromSlash(stable))) {
			refs = append(refs, physicalRef(repoRoot, stable, SourceDerived))
		}
	} else {
		refs = append(refs, physicalRef(repoRoot, specpaths.RuleStableFileRef(ruleID), SourceDerived))
	}
	sortRefs(refs)
	return refs, nil
}

// codeSurfaces resolves the spec's declared code surface: implementation
// surface paths (directories expand to their repository-content files) and
// affects.files. A missing affects.files path is recorded with no entries — a
// later appearance is a divergence. A declared implementation_surface gets no
// such tolerance: the fail-closed check below rejects an unresolvable value,
// so the no-entries divergence semantics apply to affects.files only. Both
// fields declare implementation code, so both reject a spec-document value
// before anything expands; the affects.files role check leaves the existence
// tolerance above untouched. An all-<pending> spec that resolves no code file
// has no verifiable object either: every item judgment is already a mechanical
// MISMATCH and the quality lens has nothing to read, so the plan is rejected
// here rather than executed for a predetermined result.
func (d *Derivation) codeSurfaces(specContent string) ([]Surface, error) {
	repoRoot := d.root
	// Fail closed before expanding anything: a non-<pending>
	// implementation_surface that yields no file — an unresolvable path, or a
	// directory with no repository-content files — would expand to zero
	// entries, producing a plan (and later a pass cache) with no code evidence
	// at all. A value inside the spec tree is rejected on the same footing: a
	// spec document is a reference object, not a code surface. The same check
	// runs in mechanical validate Check 3.
	if problems := specvalidation.CheckImplementationSurfaces(repoRoot, specContent); len(problems) > 0 {
		return nil, fmt.Errorf("declared implementation_surface is not a usable code surface — fix the acceptance items before planning a verify run: %s", specvalidation.FormatSurfaceProblems(problems))
	}
	// affects.files declares implementation code too, so a spec document is not
	// a usable value there either — otherwise the document enters the quality
	// lens as a code surface and promote rewrites the very path its cache
	// recorded. Only the field-role rule applies here: a missing affects.files
	// path stays tolerated as a divergence (see the note on codeSurfaces).
	if problems := specvalidation.CheckAffectsFilesSpecDocuments(repoRoot, specContent); len(problems) > 0 {
		return nil, fmt.Errorf("declared affects.files is not a usable code surface — fix the acceptance items before planning a verify run: %s", specvalidation.FormatSurfaceProblems(problems))
	}
	// An item-less spec is already rejected by the promise model. The other
	// degenerate plan is a spec whose items all still carry the design-first
	// placeholder: without any resolved code file, every coverage key is either
	// a predetermined MISMATCH (the item keys) or absent (the quality keys).
	itemIDs := specvalidation.ExtractAcceptanceItemIDs(specContent)
	surfaceValues := specvalidation.ExtractImplementationSurfaces(specContent)
	allPending := len(itemIDs) > 0 && len(surfaceValues) == len(itemIDs)
	for _, value := range surfaceValues {
		if strings.TrimSpace(value) != specvalidation.SurfacePending {
			allPending = false
			break
		}
	}
	var paths []string
	paths = append(paths, surfaceValues...)
	paths = append(paths, specvalidation.ExtractAffectsFiles(specContent)...)
	var surfaces []Surface
	seen := map[string]bool{}
	for _, p := range paths {
		if strings.TrimSpace(p) == "" || strings.TrimSpace(p) == "<pending>" {
			continue
		}
		raw := p
		var err error
		p, err = repopath.Canonical(repoRoot, p)
		if err != nil {
			return nil, fmt.Errorf("declared code surface %q: %w", raw, err)
		}
		if seen[p] {
			continue
		}
		seen[p] = true
		surface, err := d.resolveSurface(Surface{Path: p, Source: SourceDerived})
		if err != nil {
			return nil, err
		}
		surfaces = append(surfaces, surface)
	}
	if allPending {
		hasCodeFile := false
		for _, surface := range surfaces {
			if len(surface.Entries) > 0 {
				hasCodeFile = true
				break
			}
		}
		if !hasCodeFile {
			return nil, fmt.Errorf("verify plan has no verifiable object: all %d acceptance items still declare implementation_surface: %s, and no declared code file resolves — backfill each item with its real code path before planning a verify run (framework/spec_writing_guide.md §7); a partially backfilled spec still plans, and verify Step 6 judges each remaining %s item as MISMATCH", len(itemIDs), specvalidation.SurfacePending, specvalidation.SurfacePending)
		}
	}
	return surfaces, nil
}

// resolveSurface fills a surface's entries from the current repository
// content: a directory expands to the files Git tracks or leaves untracked and
// unignored, a file becomes a single entry, and a missing path keeps no
// entries. A path that exists but cannot be expanded is an error — no entry
// can be recorded for it, so the caller must not proceed with a partial
// surface.
func (d *Derivation) resolveSurface(surface Surface) (Surface, error) {
	repoRoot := d.root
	canonical, err := repopath.Canonical(repoRoot, surface.Path)
	if err != nil {
		return Surface{}, err
	}
	surface.Path = canonical
	abs := filepath.Join(repoRoot, filepath.FromSlash(surface.Path))
	info, err := os.Stat(abs)
	if err != nil {
		surface.Entries = nil
		return surface, nil
	}
	if info.IsDir() {
		files, err := d.expander.Expand(surface.Path)
		if err != nil {
			return Surface{}, fmt.Errorf("declared code surface %q: %w", surface.Path, err)
		}
		var entries []Entry
		for _, f := range files {
			entries = append(entries, Entry{Path: f.Path, Hash: f.Hash})
		}
		surface.Entries = entries
		return surface, nil
	}
	hash, err := specpaths.FileHash(abs)
	if err != nil {
		return Surface{}, fmt.Errorf("declared code surface %q: %w", surface.Path, err)
	}
	surface.Entries = []Entry{{Path: surface.Path, Hash: hash}}
	return surface, nil
}

// unitEvidenceRecordPath lists the unit's evidence record in one layer: a
// one-element slice when the record exists, nil when it does not.
func unitEvidenceRecordPath(repoRoot, unitName, layer string) ([]string, error) {
	record, err := specpaths.UnitEvidenceRecord(repoRoot, unitName, layer)
	if err != nil {
		return nil, err
	}
	if record == nil {
		return nil, nil
	}
	return []string{record.Path}, nil
}

// ------------------------------------------------------------
// Entry construction and refresh
// ------------------------------------------------------------

// physicalRef builds a physical snapshot ref: the path is canonicalized, the
// resolved value is the path itself, and the hash is the file's current
// whole-file hash ("" when the file does not exist).
func physicalRef(repoRoot, rel, source string) Ref {
	rel = canonicalPath(repoRoot, rel)
	ref := Ref{Ref: rel, Resolved: rel, Source: source}
	if hash, err := specpaths.FileHash(filepath.Join(repoRoot, filepath.FromSlash(rel))); err == nil {
		ref.Hash = hash
	}
	return ref
}

// logicalEvidenceRef maps the own evidence-record path to the logical
// reference form the cache records for it. The main spec has no logical
// self-reference and returns "".
func logicalEvidenceRef(run *Run, path string) string {
	clean := filepath.ToSlash(path)
	if !strings.Contains(clean, "/evidence/") {
		return ""
	}
	return "unit:" + run.TargetName + ":evidence"
}

func logicalUnitRef(repoRoot, unitName, source string) Ref {
	return refreshRef(repoRoot, Ref{Ref: "unit:" + unitName, Source: source})
}

// logicalRuleRef builds a rule logical ref (`rule:{id}`).
func logicalRuleRef(repoRoot, ruleID, source string) Ref {
	return refreshRef(repoRoot, Ref{Ref: "rule:" + ruleID, Source: source})
}

// LogicalRuleRefForPath maps a rule file's physical path to the logical
// reference that carries it: docs/specs/rules/<layer>/<id>.md is carried as
// rule:<id>. Rule dependencies resolve by name everywhere downstream
// (freshness and promote re-bind by name, not by path), and the declaration
// boundary rejects a rule file's physical path — so a physical spelling that
// entered a run's snapshot would be readable by sessions yet undeclarable, a
// state no report can satisfy. The physical layer is dropped on purpose: the
// logical reference resolves by its documented applicability (global rules
// stable-only, bound rules current-layer), exactly like the same rule
// spelled logically in the input manifest.
func LogicalRuleRefForPath(p string) (string, bool) {
	rest, ok := strings.CutPrefix(p, specpaths.RuleModulesRootDir+"/")
	if !ok || !strings.HasSuffix(p, ".md") {
		return "", false
	}
	layer, file, ok := strings.Cut(rest, "/")
	if !ok || strings.Contains(file, "/") || (layer != TargetCandidate && layer != TargetStable) {
		return "", false
	}
	id := strings.TrimSuffix(file, ".md")
	if id == "" {
		return "", false
	}
	return "rule:" + id, true
}

// refreshRef re-resolves a ref against the current filesystem: logical unit
// and bound-rule references resolve current-layer, logical global-rule
// references resolve stable-only, and physical references resolve to their own
// path. Returns the ref with Resolved and its snapshot identity updated; Source
// and PinMode are preserved. A promise-governed ref refreshes the fingerprints
// of its pinned promise ids; a read-only comparison ref carries no identity.
func refreshRef(repoRoot string, ref Ref) Ref {
	if isLogicalRef(ref.Ref) {
		ref.Resolved = resolveLogical(repoRoot, ref.Ref)
	} else {
		ref.Ref = canonicalPath(repoRoot, ref.Ref)
		ref.Resolved = ref.Ref
	}
	ref.Hash = ""
	switch ref.PinMode {
	case RefPinPromises:
		scope := ref.PromiseScope
		if scope == "" {
			scope = specvalidation.PromiseScopeAll
		}
		current, issues := specvalidation.PromiseFingerprintsForScope(repoRoot, scope)
		if len(issues) == 0 {
			for i, pin := range ref.PromisePins {
				if fp, ok := current[pin.ID]; ok {
					ref.PromisePins[i].Fingerprint = fp
				} else {
					ref.PromisePins[i].Fingerprint = ""
				}
			}
		}
	case RefPinNone:
		ref.PromisePins = nil
	default:
		if ref.Resolved != "" {
			if hash, err := specpaths.FileHash(filepath.Join(repoRoot, filepath.FromSlash(ref.Resolved))); err == nil {
				ref.Hash = hash
			}
		}
	}
	return ref
}

// ResolvedPathAt returns the ref's current display/resolution path: a logical
// reference resolves against the current workspace (current-layer unit and
// bound-rule semantics, stable-only global rules), while a physical reference
// keeps its recorded path. Mission rendering uses this so a layer move that the
// snapshot correctly treats as non-drift does not leave read inputs pointing at
// the retired layer path.
func (ref Ref) ResolvedPathAt(repoRoot string) string {
	if isLogicalRef(ref.Ref) {
		if resolved := resolveLogical(repoRoot, ref.Ref); resolved != "" {
			return resolved
		}
	}
	return ref.Resolved
}

// resolveLogical resolves a logical reference to its applicable repo-relative
// path, or "" when it resolves to no file. Units and bound rules use
// current-layer semantics; global rules use stable-only semantics. The
// semantics mirror the cache freshness resolution.
func resolveLogical(repoRoot, ref string) string {
	var abs string
	if rest, found := strings.CutPrefix(ref, "unit:"); found {
		if unit, isEvidence := strings.CutSuffix(rest, ":evidence"); isEvidence {
			abs = specpaths.ResolveEvidenceRecord(repoRoot, unit)
		} else {
			abs = specpaths.ResolveUnitFile(repoRoot, rest)
		}
	} else if rest, found := strings.CutPrefix(ref, "rule:"); found {
		abs = specpaths.ResolveRuleFile(repoRoot, rest)
	}
	if abs == "" {
		return ""
	}
	rel, err := filepath.Rel(repoRoot, abs)
	if err != nil {
		return ""
	}
	return filepath.ToSlash(rel)
}

// ------------------------------------------------------------
// Diff
// ------------------------------------------------------------

// diffRefs compares stored snapshot refs against their re-resolved current
// state. It returns the divergence lines, the drifted declarations (content
// drift a salvage can attribute to coverage keys), the moved provider promise
// ids, and whether the surface shape changed (structural). A read-only
// comparison ref (PinMode RefPinNone) is ignored: it carries no snapshot
// identity. A promise-governed provider ref compares its consumed promise
// fingerprints, not the provider file bytes; a layer move with the same
// contracts is not a divergence, while a consumed promise advancing or
// disappearing on the ref is a structural divergence (the pin-set shape changed
// and salvage cannot supply a plan-time fingerprint for an unpinned contract).
func diffRefs(stored, current []Ref) ([]string, []string, []string, bool) {
	currentByRef := make(map[string]Ref, len(current))
	for _, ref := range current {
		if ref.PinMode == RefPinNone {
			continue
		}
		currentByRef[ref.Ref] = ref
	}
	storedByRef := make(map[string]Ref, len(stored))
	var out, drifted, changedPromises []string
	structural := false
	for _, ref := range stored {
		if ref.PinMode == RefPinNone {
			continue
		}
		storedByRef[ref.Ref] = ref
		now, ok := currentByRef[ref.Ref]
		if !ok {
			out = append(out, fmt.Sprintf("input removed: %s", ref.Ref))
			structural = true
			continue
		}
		if ref.PinMode == RefPinPromises || now.PinMode == RefPinPromises {
			if ref.PinMode != now.PinMode {
				out = append(out, fmt.Sprintf("input role changed: %s", ref.Ref))
				structural = true
				continue
			}
			storedPins := map[string]string{}
			for _, pin := range ref.PromisePins {
				storedPins[pin.ID] = pin.Fingerprint
			}
			nowPins := map[string]string{}
			for _, pin := range now.PromisePins {
				nowPins[pin.ID] = pin.Fingerprint
			}
			if !maps.Equal(storedPins, nowPins) {
				union := map[string]bool{}
				for id := range storedPins {
					union[id] = true
				}
				for id := range nowPins {
					union[id] = true
				}
				var ids []string
				for id := range union {
					ids = append(ids, id)
				}
				sort.Strings(ids)
				promiseDrift := false
				for _, id := range ids {
					was, had := storedPins[id]
					nowFP, has := nowPins[id]
					switch {
					case had && has && was == nowFP:
						continue
					case !had:
						out = append(out, fmt.Sprintf("provider promise added: %s", id))
						structural = true
					case !has:
						out = append(out, fmt.Sprintf("provider promise removed: %s", id))
						structural = true
					default:
						out = append(out, fmt.Sprintf("provider promise contract changed: %s", id))
						changedPromises = append(changedPromises, id)
						promiseDrift = true
					}
				}
				if promiseDrift {
					drifted = append(drifted, ref.Ref)
				}
				continue
			}
			continue
		}
		if now.Resolved != ref.Resolved {
			out = append(out, fmt.Sprintf("layer resolution changed: %s (%s → %s)", ref.Ref, orNone(ref.Resolved), orNone(now.Resolved)))
			drifted = append(drifted, ref.Ref)
			continue
		}
		if now.Hash != ref.Hash {
			out = append(out, fmt.Sprintf("modified: %s", ref.Ref))
			drifted = append(drifted, ref.Ref)
		}
	}
	for _, ref := range current {
		if ref.PinMode == RefPinNone {
			continue
		}
		if _, ok := storedByRef[ref.Ref]; !ok {
			out = append(out, fmt.Sprintf("input added: %s", ref.Ref))
			structural = true
		}
	}
	return out, drifted, dedupeStrings(changedPromises), structural
}

func diffSurfaces(stored, current []Surface) ([]string, []string, bool) {
	currentByPath := make(map[string]Surface, len(current))
	for _, surface := range current {
		currentByPath[surface.Path] = surface
	}
	storedByPath := make(map[string]Surface, len(stored))
	var out, drifted []string
	structural := false
	for _, surface := range stored {
		storedByPath[surface.Path] = surface
		now, ok := currentByPath[surface.Path]
		if !ok {
			out = append(out, fmt.Sprintf("input surface removed: %s", surface.Path))
			structural = true
			continue
		}
		lines, entriesDrifted, entriesStructural := diffSurfaceEntries(surface, now)
		out = append(out, lines...)
		drifted = append(drifted, entriesDrifted...)
		structural = structural || entriesStructural
	}
	for _, surface := range current {
		if _, ok := storedByPath[surface.Path]; !ok {
			out = append(out, fmt.Sprintf("input surface added: %s", surface.Path))
			structural = true
		}
	}
	return out, drifted, structural
}

func diffSurfaceEntries(stored, current Surface) ([]string, []string, bool) {
	currentByPath := make(map[string]Entry, len(current.Entries))
	for _, entry := range current.Entries {
		currentByPath[entry.Path] = entry
	}
	storedByPath := make(map[string]Entry, len(stored.Entries))
	var out, drifted []string
	structural := false
	for _, entry := range stored.Entries {
		storedByPath[entry.Path] = entry
		now, ok := currentByPath[entry.Path]
		if !ok {
			out = append(out, fmt.Sprintf("removed: %s", entry.Path))
			drifted = append(drifted, entry.Path)
			continue
		}
		if now.Hash != entry.Hash {
			out = append(out, fmt.Sprintf("modified: %s", entry.Path))
			drifted = append(drifted, entry.Path)
		}
	}
	for _, entry := range current.Entries {
		if _, ok := storedByPath[entry.Path]; !ok {
			out = append(out, fmt.Sprintf("added: %s", entry.Path))
			structural = true
		}
	}
	return out, drifted, structural
}

// ------------------------------------------------------------
// Parsing and path helpers
// ------------------------------------------------------------

// parseRefList reads a frontmatter ref list (rule_refs), drops
// the given self name, dedupes, and sorts.
func parseRefList(content, field, self string) []string {
	fm := specpaths.ReadFrontmatterStringMap(content)
	raw := strings.TrimSpace(fm[field])
	if raw == "" || strings.EqualFold(raw, "none") {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, ref := range specpaths.ParseRefList(raw) {
		if ref == "" || ref == self || seen[ref] {
			continue
		}
		seen[ref] = true
		out = append(out, ref)
	}
	sort.Strings(out)
	return out
}

func readSpecContent(repoRoot, rel string) (string, error) {
	data, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(rel)))
	if err != nil {
		return "", fmt.Errorf("read %s: %w", rel, err)
	}
	return string(data), nil
}

func isLogicalRef(ref string) bool {
	return strings.HasPrefix(ref, "unit:") || strings.HasPrefix(ref, "rule:")
}

// validateSnapshotPaths proves that every physical path retained in a
// derived snapshot is project-contained. Logical references are validated by
// their resolved physical path when one exists.
func validateSnapshotPaths(repoRoot string, refs []Ref, surfaces []Surface) error {
	for _, ref := range refs {
		if !isLogicalRef(ref.Ref) {
			if _, err := repopath.Canonical(repoRoot, ref.Ref); err != nil {
				return fmt.Errorf("snapshot path %q: %w", ref.Ref, err)
			}
		}
		if ref.Resolved != "" {
			if _, err := repopath.Canonical(repoRoot, ref.Resolved); err != nil {
				return fmt.Errorf("resolved snapshot path %q: %w", ref.Resolved, err)
			}
		}
	}
	for _, surface := range surfaces {
		if _, err := repopath.Canonical(repoRoot, surface.Path); err != nil {
			return fmt.Errorf("snapshot surface %q: %w", surface.Path, err)
		}
		for _, entry := range surface.Entries {
			if _, err := repopath.Canonical(repoRoot, entry.Path); err != nil {
				return fmt.Errorf("snapshot entry %q: %w", entry.Path, err)
			}
		}
	}
	return nil
}

// canonicalPath converts a declared path to the canonical repo-relative
// slash form used throughout the snapshot: absolute paths become relative to
// the repo root, relative paths are cleaned.
// CanonicalDeclPath normalizes a report-declared path to the canonical
// repo-relative spelling the run snapshot uses, so `/`-relative spellings,
// `./` prefixes, absolute paths, and platform separators are equivalent when
// a report declaration is recorded (see framework/validation_cache.md §Format
// and §Dependency Declaration). Membership is still enforced separately
// against the session's read refs.
func CanonicalDeclPath(repoRoot, p string) string {
	return canonicalPath(repoRoot, p)
}

func canonicalPath(repoRoot, p string) string {
	p = strings.TrimSpace(p)
	p = strings.Trim(p, `"'`)
	if p == "" {
		return ""
	}
	if filepath.IsAbs(p) {
		if rel, err := filepath.Rel(repoRoot, p); err == nil {
			return filepath.ToSlash(rel)
		}
		return filepath.ToSlash(p)
	}
	return path.Clean(filepath.ToSlash(p))
}

func fileExists(abs string) bool {
	info, err := os.Stat(abs)
	return err == nil && !info.IsDir()
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

func dedupeStrings(values []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func dedupeSorted(values []string) []string {
	out := dedupeStrings(values)
	sort.Strings(out)
	return out
}

func sortRefs(refs []Ref) {
	sort.Slice(refs, func(i, j int) bool { return refs[i].Ref < refs[j].Ref })
}

func sortSurfaces(surfaces []Surface) {
	sort.Slice(surfaces, func(i, j int) bool { return surfaces[i].Path < surfaces[j].Path })
}

// ------------------------------------------------------------
// Run state persistence
// ------------------------------------------------------------

func newRunID(now time.Time) (string, error) {
	var b [3]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate run id: %w", err)
	}
	return fmt.Sprintf("%s-%x", now.UTC().Format("20060102-150405"), b), nil
}

func marshalRun(run *Run) ([]byte, error) {
	if err := localstate.ValidateID(run.RunID); err != nil {
		return nil, fmt.Errorf("write gate run: %w", err)
	}
	data, err := json.MarshalIndent(run, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode gate run %s: %w", run.RunID, err)
	}
	return append(data, '\n'), nil
}

func writeRun(repoRoot string, run *Run) error {
	data, err := marshalRun(run)
	if err != nil {
		return err
	}
	statePath, err := runStatePath(repoRoot, run.RunID)
	if err != nil {
		return err
	}
	if err := writeFileAtomic(statePath, data, 0644); err != nil {
		return fmt.Errorf("write gate run %s: %w", run.RunID, err)
	}
	return nil
}

// writeFileAtomic writes a file through a temp file + rename so a reader
// never observes a half-written state.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

// removeRunsFor deletes every existing run state for the same
// (gate, target kind, target name, layer) — at most one run exists per
// tuple. A run with missioned, non-terminal sessions, or accepted reviewer
// sessions without pending records, is protected unless the caller explicitly
// allows replacement: those sessions may still be running, and their reports
// have not reached the durable pending store yet.
func removeRunsFor(repoRoot, gate, targetKind, targetName, target string, replaceOpen bool) ([]string, error) {
	dir := filepath.Join(repoRoot, filepath.FromSlash(runStateDir))
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read gate run directory: %w", err)
	}
	var notices []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		existing, loadErr := Load(repoRoot, entry.Name())
		if loadErr != nil {
			continue
		}
		if existing.Gate != gate || existing.TargetKind != targetKind || existing.TargetName != targetName || existing.Target != target {
			continue
		}
		states, stateErr := LoadSessionStateFiles(repoRoot, existing)
		if stateErr != nil {
			// A run whose recorded session states cannot be read cannot resume;
			// replacing it is the recovery path, not a loss of runnable work.
			notices = append(notices, fmt.Sprintf("replaced unresumable open run %s: %v", existing.RunID, stateErr))
		} else {
			var missioned []string
			acceptedKeys := map[string]bool{}
			acceptedCross := false
			for _, state := range states {
				if state.Status == SessionAccepted {
					for _, key := range state.Keys {
						// The final synthesis is a derived conclusion over the
						// local judgments, not a coverage key: it has no pending
						// record and a replacement plan re-derives it when one
						// is required. It therefore never protects the run.
						if key == CrossKey {
							acceptedCross = true
						} else {
							acceptedKeys[key] = true
						}
					}
				}
				if state.MissionedAt == "" {
					continue
				}
				switch state.Status {
				case SessionAccepted, SessionOverCapacity, SessionNotRequired:
					continue
				}
				missioned = append(missioned, state.SessionID)
			}
			if len(missioned) > 0 && !replaceOpen {
				sort.Strings(missioned)
				return nil, fmt.Errorf("gate-plan refused to replace open run %s: session(s) %s were missioned but are not accepted — finish their submissions, or pass --replace-open to discard them explicitly", existing.RunID, strings.Join(missioned, ", "))
			}
			if len(missioned) > 0 {
				sort.Strings(missioned)
				notices = append(notices, fmt.Sprintf("replaced open run %s; discarded missioned but unaccepted session(s): %s", existing.RunID, strings.Join(missioned, ", ")))
			}
			if len(acceptedKeys) > 0 && !replaceOpen {
				pending, perr := ListPending(repoRoot, existing)
				if perr != nil {
					return nil, fmt.Errorf("gate-plan refused to replace open run %s: read its pending judgments: %w", existing.RunID, perr)
				}
				pendingKeys := map[string]bool{}
				for _, record := range pending {
					pendingKeys[record.Key] = true
				}
				var missing []string
				for key := range acceptedKeys {
					if !pendingKeys[key] {
						missing = append(missing, key)
					}
				}
				if len(missing) > 0 {
					sort.Strings(missing)
					return nil, fmt.Errorf("gate-plan refused to replace open run %s: accepted session key(s) %s have no pending record — finalize the run first, or pass --replace-open to discard them explicitly", existing.RunID, strings.Join(missing, ", "))
				}
			}
			if acceptedCross {
				notices = append(notices, fmt.Sprintf("replaced open run %s; its accepted final synthesis is a derived conclusion and this plan re-derives it when required", existing.RunID))
			}
		}
		if err := Delete(repoRoot, existing); err != nil {
			return nil, fmt.Errorf("replace previous gate run %s: %w", existing.RunID, err)
		}
	}
	return notices, nil
}
