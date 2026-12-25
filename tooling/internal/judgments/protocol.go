package judgments

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specflowlayout"
)

// standardKey identifies one gate's judging standard: the gate and the target
// kind whose reviewer reads that standard.
type standardKey struct{ gate, targetKind string }

// protocolStandards maps each gate to the framework documents whose judging
// text its reviewer reads as the standard of judgment. A recorded conclusion is
// reusable only while the standard it was judged under is unchanged, so every
// gate that records a conclusion binds it to the digest of its own standard:
// changing the validate checklist must not invalidate verify conclusions, and
// the two validate targets must not invalidate each other.
//
// spec_writing_guide.md belongs to every set because every gate that judges a
// spec judges it by that guide: unit validate Check 10 applies its §9 Reader
// Contract, Check 2 its §9 decision closure, Check 5 its §15.2 external-visibility
// boundary and §Acceptance Item Granularity, Check 7 its §14 Truth Ownership and
// §15.2 cross-unit; rule validate Checks 2-3 apply its §6 and §10; verify Step 2
// and Step 7 apply its §4 and §14. Omitting it would let a guide edit reuse a
// conclusion the current standard no longer supports (framework/spec_flow_review.md §2.17).
//
// framework/validation_cache.md is deliberately absent from every standard:
// no mission assembles a prompt from it. That omission is the only one, and it
// is justified here rather than assumed.
var protocolStandards = map[standardKey][]string{
	{gate: "verify", targetKind: "unit"}: {
		"unit_verify_checklist.md",
		"shared_judgments.md",
		"verification_scope.md",
		"severity_policy.md",
		"spec_writing_guide.md",
	},
	{gate: "validate", targetKind: "unit"}: {
		"unit_validate_checklist.md",
		"verification_scope.md",
		"severity_policy.md",
		"spec_writing_guide.md",
		"core/promise_model.md",
	},
	{gate: "validate", targetKind: "rule"}: {
		"rule_validate_checklist.md",
		"verification_scope.md",
		"severity_policy.md",
		"spec_writing_guide.md",
	},
}

// ProtocolDocuments returns the judging documents a gate/target standard
// deploys, in fingerprint order. An unknown pair returns nil.
func ProtocolDocuments(gate, targetKind string) []string {
	documents, ok := protocolStandards[standardKey{gate: gate, targetKind: targetKind}]
	if !ok {
		return nil
	}
	return append([]string(nil), documents...)
}

// Protocol fingerprints the judging standard one gate deploys in this project:
// the judging text of that gate's protocol documents, excluding the sections
// explicitly classified as non-judging. It errors on an unknown gate/target
// pair instead of guessing a standard.
func Protocol(root, gate, targetKind string) (string, error) {
	documents, known := protocolStandards[standardKey{gate: gate, targetKind: targetKind}]
	if !known {
		return "", fmt.Errorf("no judging standard is defined for gate %q on a %s target", gate, targetKind)
	}
	layout, err := specflowlayout.Resolve(root)
	if err != nil {
		// A root with no SpecFlow layout is not a deployed project: there is
		// no judging standard to bind, and the version-only digest keeps
		// non-project tooling deterministic. Once a layout resolves, a
		// missing judging document is a broken install and fails closed.
		return Digest([]byte(ProtocolVersion)), nil
	}
	content := []byte(ProtocolVersion)
	for _, name := range documents {
		content = append(content, []byte("\n"+name+"\n")...)
		path := filepath.Join(root, filepath.FromSlash(layout.FrameworkRoot), name)
		data, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("read judging document %s: %w", name, err)
		}
		criteria, err := protocolJudgingText(string(data), name)
		if err != nil {
			return "", err
		}
		content = append(content, criteria...)
	}
	return Digest(content), nil
}

// MustProtocol is Protocol for callers that cannot propagate an error. It
// panics when the gate has no standard or a protocol document fails its
// explicit section classification.
func MustProtocol(root, gate, targetKind string) string {
	protocol, err := Protocol(root, gate, targetKind)
	if err != nil {
		panic(err)
	}
	return protocol
}

// MustVerifySessionFingerprint is VerifySessionFingerprint for callers that
// cannot propagate an error.
func MustVerifySessionFingerprint(root, kind string) string {
	fingerprint, err := VerifySessionFingerprint(root, kind)
	if err != nil {
		panic(err)
	}
	return fingerprint
}

// ExtractSection returns the text of the section opened by the heading whose
// level and slug match: the title text itself, or the text before the first
// " — " separator. The section spans from its heading line to the next
// heading of the same or a higher level; headings inside fenced code blocks
// never open or close a section. It errors when the heading matches zero or
// more than one section — a renamed document heading must fail loudly, not
// silently return the wrong text.
func ExtractSection(text string, level int, name string) (string, error) {
	lines := strings.Split(text, "\n")
	sections := documentSections(lines)
	match := -1
	for i, s := range sections {
		if s.level != level || sectionSlug(s.text) != name {
			continue
		}
		if match >= 0 {
			return "", fmt.Errorf("section %q (heading level %d) matches more than one heading", name, level)
		}
		match = i
	}
	if match < 0 {
		return "", fmt.Errorf("section %q (heading level %d) not found", name, level)
	}
	return strings.TrimRight(strings.Join(lines[sections[match].line:sections[match].end], "\n"), "\n"), nil
}

// SectionSlug reduces a heading title to its match key: the text before the
// first " — " separator, or the full title when no em dash follows. A slug
// comparison keeps callers stable against description edits in the documents
// ("Check 2 — <any description>" keeps matching "Check 2").
func SectionSlug(title string) string {
	return sectionSlug(title)
}

// sectionSlug reduces a heading title to its match key: the text before the
// first " — " separator, or the full title when no em dash follows. A slug
// comparison keeps callers stable against description edits in the documents
// ("Check 2 — <any description>" keeps matching "Check 2").
func sectionSlug(title string) string {
	if idx := strings.Index(title, " — "); idx >= 0 {
		return strings.TrimSpace(title[:idx])
	}
	return strings.TrimSpace(title)
}

// HeadingTitle reports whether the line is a markdown heading and returns its
// level and title text.
func HeadingTitle(line string) (int, string, bool) {
	return heading(line)
}

type documentSection struct {
	line  int
	end   int
	level int
	text  string
}

// withoutSections removes the named heading subtrees from a document. Names
// are heading slugs (`Check 5`, `Final synthesis`), so a description edit
// after the em dash does not stop the section from resolving. A name that does
// not resolve fails closed: silently keeping it would leave a group-specific
// section in the shared standard.
func withoutSections(text string, refs []ProtocolSection) (string, error) {
	lines := strings.Split(text, "\n")
	sections := documentSections(lines)
	skip := make([]bool, len(lines))
	seen := map[string]bool{}
	for _, ref := range refs {
		key := fmt.Sprintf("%d:%s", ref.Level, ref.Heading)
		if seen[key] {
			return "", fmt.Errorf("section %q (heading level %d) is listed twice", ref.Heading, ref.Level)
		}
		seen[key] = true
		match := -1
		for i, s := range sections {
			if s.level != ref.Level || sectionSlug(s.text) != ref.Heading {
				continue
			}
			if match >= 0 {
				return "", fmt.Errorf("section %q (heading level %d) matches more than one heading", ref.Heading, ref.Level)
			}
			match = i
		}
		if match < 0 {
			return "", fmt.Errorf("section %q (heading level %d) not found", ref.Heading, ref.Level)
		}
		for i := sections[match].line; i < sections[match].end; i++ {
			skip[i] = true
		}
	}
	return joinUnskipped(lines, skip, "section")
}

func joinUnskipped(lines []string, skip []bool, label string) (string, error) {
	var kept []string
	for i, line := range lines {
		if !skip[i] {
			kept = append(kept, line)
		}
	}
	criteria := strings.Join(kept, "\n")
	if strings.TrimSpace(criteria) == "" {
		return "", fmt.Errorf("every line is inside a %s", label)
	}
	return criteria, nil
}

// documentSections maps each heading to its subtree: the heading line and every
// line up to the next heading of the same or a higher level. Headings inside
// fenced code blocks are not headings.
func documentSections(lines []string) []documentSection {
	var sections []documentSection
	fenced := false
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		level, text, ok := heading(line)
		if !ok {
			continue
		}
		sections = append(sections, documentSection{line: i, level: level, text: text})
	}
	for i := range sections {
		sections[i].end = len(lines)
		for j := i + 1; j < len(sections); j++ {
			if sections[j].level <= sections[i].level {
				sections[i].end = sections[j].line
				break
			}
		}
	}
	return sections
}

func heading(line string) (int, string, bool) {
	if line == "" || line[0] != '#' {
		return 0, "", false
	}
	level := 0
	for level < len(line) && line[level] == '#' {
		level++
	}
	if level > 6 || level == len(line) || line[level] != ' ' {
		return 0, "", false
	}
	text := strings.TrimSpace(line[level:])
	if text == "" {
		return 0, "", false
	}
	return level, text, true
}
