package validationcache

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/contenthash"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specpaths"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specvalidation"
)

// ChangeReportEntry is one cache input file's state relative to the accepted
// cache snapshot, or one provider promise whose contract moved.
type ChangeReportEntry struct {
	Path    string                    `json:"path"`
	Kind    string                    `json:"kind"` // changed | removed | added | inconsistent | promise
	Changes []contenthash.ChangeEntry `json:"changes,omitempty"`
	// Promise names the provider promise for a "promise" entry. The entry says
	// the contract moved; the provider spec is shown for the reviewer's
	// cross-unit read, not because its whole file is the consumer's contract.
	Promise string `json:"promise,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

// ChangeReport is the mechanically detected change set of one gate cache's
// recorded input surface: what changed, disappeared, or was recorded with
// evidence that contradicts itself since the cache was written. It is the sole
// input to the validate delta plan's classification; it decides nothing itself.
type ChangeReport struct {
	Entries []ChangeReportEntry `json:"entries"`
}

// Empty reports whether nothing in the recorded surface changed.
func (r *ChangeReport) Empty() bool { return r == nil || len(r.Entries) == 0 }

// Inconsistent lists recorded files whose entries contradict themselves: the
// whole-file hash says the content changed, yet the entry's own chunk sequence
// still matches the current content exactly, so the change cannot be
// localized. The entry's recorded evidence cannot be trusted as a change
// baseline, so a delta/repair run must refuse it and a full run must not carry
// the standing conclusions mechanically.
func (r *ChangeReport) Inconsistent() []string {
	var out []string
	for _, e := range r.Entries {
		if e.Kind == "inconsistent" {
			out = append(out, e.Path)
		}
	}
	return out
}

// promiseEntryPath names the provider spec in repo-relative form for the
// change report. It falls back to the layer ref when the file cannot be
// resolved, so the entry still tells the plan which provider to read.
func promiseEntryPath(repoRoot, target, provider string) string {
	abs := providerSubjectPath(repoRoot, target, provider)
	if abs == "" {
		return providerSpecRef(target, provider)
	}
	if rel, err := filepath.Rel(repoRoot, filepath.FromSlash(abs)); err == nil {
		return filepath.ToSlash(rel)
	}
	return providerSpecRef(target, provider)
}

// DeriveChangeReport compares one gate cache's recorded file evidence against
// current content. A file whose whole-file hash still matches is unchanged.
// Chunk evidence is required in every entry (the cache format), so a changed
// entry always has comparable evidence and is diffed (ordered, bidirectional).
// An entry whose hash says the content changed while its own chunk sequence
// still matches the current content has recorded evidence that contradicts
// itself: the change cannot be localized, so it is reported inconsistent and
// the caller falls back to the full command. A recorded path that no longer
// resolves or exists is reported removed.
func DeriveChangeReport(repoRoot, targetKind, targetName, command string) (*ChangeReport, error) {
	cachePath, err := cacheFilePath(repoRoot, targetKind, targetName, command+"_result.md")
	if err != nil {
		return nil, err
	}
	cache, err := readCache(cachePath)
	if err != nil {
		return nil, err
	}
	report := &ChangeReport{}
	var changesByRule map[string][]string
	if targetKind == "unit" {
		changesByRule, err = clauseChanges(repoRoot, cache)
		if err != nil {
			return nil, err
		}
	}
	providerSubjects := promiseProviderSubjectPaths(repoRoot, cache)
	if cache.Command == "validate" && len(cache.PromisePins) > 0 {
		scope := specvalidation.PromiseScopeForLayer(cache.Target)
		current, issues := specvalidation.PromiseFingerprintsForScope(repoRoot, scope)
		if len(issues) > 0 {
			return nil, fmt.Errorf("promise graph: %s", strings.Join(issues, "; "))
		}
		for _, pin := range cache.PromisePins {
			fingerprint, ok := current[pin.ID]
			if ok && fingerprint == pin.Fingerprint {
				continue
			}
			reason := "provider promise contract changed"
			if !ok {
				reason = "provider promise is unresolved"
			}
			report.Entries = append(report.Entries, ChangeReportEntry{
				Path:    promiseEntryPath(repoRoot, cache.Target, specvalidation.PromiseProvider(pin.ID)),
				Kind:    "promise",
				Promise: pin.ID,
				Reason:  reason,
			})
		}
	}
	for _, entry := range cache.Files {
		if targetKind == "unit" && strings.HasPrefix(entry.Path, "rule:") {
			if keys := changesByRule[entry.Path]; len(keys) > 0 {
				report.Entries = append(report.Entries, ChangeReportEntry{Path: entry.Path, Kind: "changed", Reason: strings.Join(keys, ", ")})
			}
			continue
		}
		if providerSubjects[resolveEntryPath(repoRoot, entry.Path)] {
			continue
		}
		fullPath := resolveEntryPath(repoRoot, entry.Path)
		if fullPath == "" {
			report.Entries = append(report.Entries, ChangeReportEntry{Path: entry.Path, Kind: "removed"})
			continue
		}
		data, err := os.ReadFile(fullPath)
		if err != nil {
			if os.IsNotExist(err) {
				report.Entries = append(report.Entries, ChangeReportEntry{Path: entry.Path, Kind: "removed"})
				continue
			}
			return nil, fmt.Errorf("read %s: %w", entry.Path, err)
		}
		text := specpaths.NormalizeText(string(data))
		if entry.Hash != "" && normalizeHash(entry.Hash) == normalizeHash(contenthash.FileHashText(text)) {
			continue
		}
		changes := contenthash.DiffChunks(entry.Chunks, text)
		if len(changes) == 0 {
			// The hash says the content changed, yet the entry's own chunk
			// sequence matches the current content exactly. A content-defined
			// chunker is a deterministic function of content, so this can only
			// mean the recorded evidence contradicts itself: the change is
			// known but not localizable. Never claim it is localized.
			report.Entries = append(report.Entries, ChangeReportEntry{Path: entry.Path, Kind: "inconsistent"})
			continue
		}
		report.Entries = append(report.Entries, ChangeReportEntry{Path: entry.Path, Kind: "changed", Changes: changes})
	}
	// A validate cache's current required inputs are discovered from current
	// repository state, not from the recorded cache: a new own evidence record
	// or a newly published stable global rule is part of the change set as an
	// added file, so the delta plan sees it instead of "nothing changed" (the
	// same discovery backs the cache's freshness check).
	if command == "validate" && targetKind == "unit" && (cache.Target == "candidate" || cache.Target == "stable") {
		recorded := map[string]bool{}
		for _, entry := range cache.Files {
			if resolved := resolveEntryPath(repoRoot, entry.Path); resolved != "" {
				recorded[filepath.Clean(resolved)] = true
			}
		}
		required, err := currentRequiredValidateInputs(repoRoot, cache, cache.Target)
		if err != nil {
			return nil, err
		}
		for _, input := range required {
			if recorded[input.Abs] {
				continue
			}
			report.Entries = append(report.Entries, ChangeReportEntry{Path: input.Entry, Kind: "added"})
		}
	}
	return report, nil
}
