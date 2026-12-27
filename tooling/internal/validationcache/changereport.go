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
	Path string `json:"path"`
	Kind string `json:"kind"` // changed | removed | added | promise
	// Promise names the provider promise for a "promise" entry. The entry says
	// the contract moved; the provider spec is shown for the reviewer's
	// cross-unit read, not because its whole file is the consumer's contract.
	Promise string `json:"promise,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

// ChangeReport is the mechanically detected change set of one gate cache's
// recorded input surface: which recorded files changed, disappeared, or were
// added since the cache was written. It is whole-file evidence only; validate
// delta scope comes from recorded region content identities, not from this
// report.
type ChangeReport struct {
	Entries []ChangeReportEntry `json:"entries"`
}

// Empty reports whether nothing in the recorded surface changed.
func (r *ChangeReport) Empty() bool { return r == nil || len(r.Entries) == 0 }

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

// DeriveChangeReport compares one gate cache's recorded whole-file hashes
// against current content. A file whose hash still matches is unchanged; a
// changed file is reported as changed, and a recorded path that no longer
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
		report.Entries = append(report.Entries, ChangeReportEntry{Path: entry.Path, Kind: "changed"})
	}
	// A validate cache's current required inputs are discovered from current
	// repository state, not from the recorded cache: a new own evidence record
	// or a newly added current-layer global rule is part of the change set as an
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
