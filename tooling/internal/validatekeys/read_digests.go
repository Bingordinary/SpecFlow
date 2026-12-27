package validatekeys

import (
	"strings"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/contenthash"
	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specpaths"
)

// RegionReadDigests computes the content identity of every structural region a
// validate object can read by name: main-spec sections, acceptance items, and
// promises, plus the unit's evidence-record sections. The identity is the
// RegionCID of the region's normalized text, so it changes if and only if that
// region's content changes — the planner compares these identities across runs
// instead of inferring region changes from line-range overlaps.
//
// Callers pass the main-spec graph parsed from the same (normalized) main text
// and the evidence sections parsed from the same evidence text. Refs that do
// not resolve to a region are absent from the result; callers treat a missing
// identity as changed (fail closed).
func RegionReadDigests(mainText string, g *Graph, evidenceText string, evidenceSections []EvidenceSection) map[string]string {
	out := map[string]string{}
	if g != nil {
		lines := normalizedLines(mainText)
		for _, section := range g.Sections {
			if text, ok := regionText(lines, section.Start, section.End); ok {
				out[sectionRef(section.Heading)] = contenthash.RegionCID(text)
			}
		}
		for _, item := range g.Items {
			if text, ok := regionText(lines, item.Start, item.End); ok {
				out[itemRef(item.ID)] = contenthash.RegionCID(text)
			}
		}
		for _, promise := range g.Promises {
			if text, ok := regionText(lines, promise.Start, promise.End); ok {
				out[promiseRef(promise.ID)] = contenthash.RegionCID(text)
			}
		}
	}
	if strings.TrimSpace(evidenceText) != "" {
		lines := normalizedLines(evidenceText)
		for _, section := range evidenceSections {
			if text, ok := regionText(lines, section.Start, section.End); ok {
				out[EvidenceSectionRef(section.Item)] = contenthash.RegionCID(text)
			}
		}
	}
	return out
}

// normalizedLines splits normalized text into its real lines. The artificial
// trailing empty element produced by the guaranteed final newline is not a
// line, so it is excluded before any structural line range is resolved.
func normalizedLines(text string) []string {
	lines := strings.Split(specpaths.NormalizeText(text), "\n")
	if n := len(lines); n > 0 && lines[n-1] == "" {
		lines = lines[:n-1]
	}
	return lines
}

// regionText extracts the 1-based inclusive line range [start, end] from the
// normalized text's split lines. An out-of-range or inverted range is not a
// resolvable region.
func regionText(lines []string, start, end int) (string, bool) {
	if start < 1 || end < start || end > len(lines) {
		return "", false
	}
	return strings.Join(lines[start-1:end], "\n"), true
}
