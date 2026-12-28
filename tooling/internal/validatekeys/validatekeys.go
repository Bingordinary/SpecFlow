// Package validatekeys derives the per-object judgment catalog for unit
// validate. It reads the spec's existing structured fields (acceptance item
// promise/source/affects, promise source/depends_on, section headings) and
// produces stable judgment keys with explicit read sets. It does not judge
// anything and does not write state.
package validatekeys

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/contenthash"
)

// Family classifies a judgment key by the object it judges.
type Family string

const (
	FamilyGraph    Family = "graph"
	FamilyItem     Family = "item"
	FamilyPromise  Family = "promise"
	FamilySection  Family = "section"
	FamilyExternal Family = "external"
	FamilyGlobal   Family = "global"
)

// Key is one independently reusable judgment. Reads is the full set of spec
// or external references the judgment depends on; a snapshot change outside
// this set cannot invalidate the verdict.
type Key struct {
	ID     string   `json:"id"`
	Family Family   `json:"family"`
	Check  string   `json:"check"`
	Reads  []string `json:"reads"`
}

// Section is one heading region of the spec main file.
type Section struct {
	Heading string `json:"heading"`
	Level   int    `json:"level"`
	Start   int    `json:"start"`
	End     int    `json:"end"`
	Direct  bool   `json:"direct"`
	Parent  string `json:"parent,omitempty"`
}

// Item is one acceptance item's parsed declaration subset.
type Item struct {
	ID                    string   `json:"id"`
	Promise               string   `json:"promise,omitempty"`
	Sources               []string `json:"sources,omitempty"`
	Files                 []string `json:"files,omitempty"`
	Rules                 []string `json:"rules,omitempty"`
	VerificationSurface   string   `json:"verification_surface,omitempty"`
	ImplementationSurface string   `json:"implementation_surface,omitempty"`
	EvidenceFiles         []string `json:"evidence_files,omitempty"`
	Start                 int      `json:"start"`
	End                   int      `json:"end"`
}

// Promise is one promise entry's parsed declaration subset.
type Promise struct {
	ID        string   `json:"id"`
	Sources   []string `json:"sources,omitempty"`
	DependsOn []string `json:"depends_on,omitempty"`
	Start     int      `json:"start"`
	End       int      `json:"end"`
}

// Graph is the parsed dependency graph of one unit spec.
type Graph struct {
	Unit           string          `json:"unit"`
	Sections       []Section       `json:"sections"`
	Items          []Item          `json:"items"`
	Promises       []Promise       `json:"promises"`
	Rules          []string        `json:"rules,omitempty"`
	NonBehavior    map[string]bool `json:"non_behavior,omitempty"`
	UnresolvedRefs []string        `json:"unresolved_refs,omitempty"`

	// structureDigest fingerprints the spec's structured declarations (headings,
	// item/promise fields, affects declarations, contract blocks) without prose.
	// Every affectsDigest maps an item id to the content identifier of its
	// affects declaration block. Both are computed from the same content Parse
	// read, so catalog reads can carry them as content-addressed dependencies.
	structureDigest string
	affectsDigest   map[string]string
}

// Catalog is the complete judgment key set for a full run.
type Catalog struct {
	Unit     string `json:"unit"`
	Items    int    `json:"items"`
	Promises int    `json:"promises"`
	Sections int    `json:"sections"`
	Keys     []Key  `json:"keys"`
}

// Parse reads a unit spec and returns its dependency graph. It fails closed
// on duplicate item/promise ids, duplicate headings, and unresolved source
// anchors: a key catalog built over an ambiguous graph cannot be trusted.
func Parse(unit, content string) (*Graph, error) {
	g := &Graph{
		Unit:          unit,
		Sections:      parseSections(content),
		NonBehavior:   parseNonBehaviorBlocks(content),
		affectsDigest: map[string]string{},
	}
	g.Rules = parseFrontmatterList(content, "rule_refs")
	structure := specStructureFingerprint{Rules: append([]string(nil), g.Rules...)}
	for block := range g.NonBehavior {
		structure.NonBehavior = append(structure.NonBehavior, block)
	}
	sort.Strings(structure.NonBehavior)
	for _, section := range g.Sections {
		structure.Sections = append(structure.Sections, sectionStructure{
			Heading: section.Heading, Level: section.Level, Direct: section.Direct, Parent: section.Parent,
		})
	}

	seenHeadings := map[string]bool{}
	for _, section := range g.Sections {
		if seenHeadings[section.Heading] {
			return nil, fmt.Errorf("duplicate heading %q — a section key cannot be located unambiguously", section.Heading)
		}
		seenHeadings[section.Heading] = true
	}

	for _, region := range contenthash.PromiseRegions(content) {
		p := Promise{ID: region.ID, Start: region.Start, End: region.End}
		p.Sources = fieldList(region.Text, "source")
		p.DependsOn = fieldList(region.Text, "depends_on")
		g.Promises = append(g.Promises, p)
		structure.Promises = append(structure.Promises, promiseStructure{
			ID: p.ID, Sources: p.Sources, DependsOn: p.DependsOn,
			ContractBlock: declarationBlock(region.Text, "contract"),
		})
	}
	if err := uniqueIDs("promise", promiseIDs(g.Promises)); err != nil {
		return nil, err
	}

	for _, region := range contenthash.AcceptanceItemRegions(content) {
		it := Item{ID: region.ID, Start: region.Start, End: region.End}
		it.Promise = fieldScalar(region.Text, "promise")
		it.Sources = fieldList(region.Text, "source")
		it.VerificationSurface = fieldScalar(region.Text, "verification_surface")
		it.ImplementationSurface = fieldScalar(region.Text, "implementation_surface")
		files, evidenceFiles, rules, err := affectsFields(region.Text)
		if err != nil {
			return nil, err
		}
		it.Files, it.EvidenceFiles, it.Rules = files, evidenceFiles, rules
		g.Items = append(g.Items, it)
		affectsBlock := declarationBlock(region.Text, "affects")
		g.affectsDigest[it.ID] = contenthash.RegionCID(affectsBlock)
		structure.Items = append(structure.Items, itemStructure{
			ID: it.ID, Promise: it.Promise, Sources: it.Sources,
			Files: it.Files, Rules: it.Rules,
			VerificationSurface:   it.VerificationSurface,
			ImplementationSurface: it.ImplementationSurface,
			AffectsBlock:          affectsBlock,
		})
	}
	if err := uniqueIDs("acceptance item", itemIDs(g.Items)); err != nil {
		return nil, err
	}
	structure.Layout = specLayout(content, g.Sections)
	encodedStructure, err := json.Marshal(structure)
	if err != nil {
		return nil, fmt.Errorf("encode unit structure fingerprint: %w", err)
	}
	g.structureDigest = contenthash.CID(encodedStructure)

	for _, source := range allSources(g) {
		if !seenHeadings[source] {
			g.UnresolvedRefs = appendUnique(g.UnresolvedRefs, source)
		}
	}
	for heading := range g.NonBehavior {
		if !seenHeadings[heading] {
			g.UnresolvedRefs = appendUnique(g.UnresolvedRefs, heading)
		}
	}
	sort.Strings(g.UnresolvedRefs)
	return g, nil
}

// Catalog derives the spec-derived portion of the full-run key set from the
// parsed graph. The key ids and read refs are deterministic for the same
// graph. The run completes the catalog with one object per derived rule
// reference (gaterun.appendDerivedRuleObjects): a current-layer global rule applies
// by default and never appears in the spec's declared fields.
func parseSections(content string) []Section {
	lines := strings.Split(content, "\n")
	// Normalized text ends with a newline, so Split yields one artificial
	// trailing empty element. It is not a line: a file-final section must not
	// claim it (see framework/validation_cache.md §Structural Region
	// Dependencies).
	lineCount := len(lines)
	if lineCount > 0 && lines[lineCount-1] == "" {
		lineCount--
	}
	var sections []Section
	fence := fenceState{}
	for i, line := range lines {
		if fence.active {
			fence.advance(line)
			continue
		}
		if level, heading, ok := headingLine(line); ok {
			sections = append(sections, Section{Heading: heading, Level: level, Start: i + 1, End: lineCount})
		}
		fence.advance(line)
	}
	for i := range sections {
		for j := i + 1; j < len(sections); j++ {
			if sections[j].Level <= sections[i].Level {
				sections[i].End = sections[j].Start - 1
				break
			}
		}
		for j := i - 1; j >= 0; j-- {
			if sections[j].Level < sections[i].Level {
				sections[i].Parent = sections[j].Heading
				break
			}
		}
	}
	markDirect(lines, sections)
	return sections
}

// markDirect records whether a heading block carries content of its own, as
// opposed to being a container whose body is only deeper headings. The rule
// that every narrative block must be sourced applies only to direct-content
// blocks: a container adds no behavior of its own.
func markDirect(lines []string, sections []Section) {
	for i := range sections {
		s := &sections[i]
		var descendants [][2]int
		for j := i + 1; j < len(sections); j++ {
			c := sections[j]
			if c.Start > s.End {
				break
			}
			if c.Level > s.Level {
				descendants = append(descendants, [2]int{c.Start, c.End})
			}
		}
		for ln := s.Start + 1; ln <= s.End; ln++ {
			if strings.TrimSpace(lines[ln-1]) == "" {
				continue
			}
			inDescendant := false
			for _, r := range descendants {
				if ln >= r[0] && ln <= r[1] {
					inDescendant = true
					break
				}
			}
			if !inDescendant {
				s.Direct = true
				break
			}
		}
	}
}

func headingLine(line string) (int, string, bool) {
	trimmed := strings.TrimSpace(line)
	n := 0
	for n < len(trimmed) && trimmed[n] == '#' {
		n++
	}
	if n < 2 || n > 6 || n >= len(trimmed) || (trimmed[n] != ' ' && trimmed[n] != '\t') {
		return 0, "", false
	}
	heading := strings.TrimSpace(trimmed[n:])
	if heading == "" {
		return 0, "", false
	}
	return n, heading, true
}

type fenceState struct {
	active bool
	char   byte
	length int
}

func (f *fenceState) advance(line string) {
	if f.active {
		if isClosingFence(line, f.char, f.length) {
			f.active = false
		}
		return
	}
	if c, n, ok := fenceInfo(line); ok {
		f.active = true
		f.char = c
		f.length = n
	}
}

func fenceInfo(line string) (byte, int, bool) {
	t := strings.TrimSpace(line)
	if t == "" {
		return 0, 0, false
	}
	c := t[0]
	if c != '`' && c != '~' {
		return 0, 0, false
	}
	n := 0
	for n < len(t) && t[n] == c {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	if c == '`' && strings.ContainsRune(t[n:], '`') {
		return 0, 0, false
	}
	return c, n, true
}

func isClosingFence(line string, char byte, length int) bool {
	t := strings.TrimSpace(line)
	n := 0
	for n < len(t) && t[n] == char {
		n++
	}
	if n < length {
		return false
	}
	return strings.TrimSpace(t[n:]) == ""
}

func parseNonBehaviorBlocks(content string) map[string]bool {
	out := map[string]bool{}
	for _, entry := range parseFrontmatterList(content, "non_behavior_blocks") {
		out[entry] = true
	}
	return out
}

func parseFrontmatterList(content, field string) []string {
	lines := strings.Split(content, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return nil
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		return nil
	}
	for i := 1; i < end; i++ {
		line := lines[i]
		key, raw, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(key) != field {
			continue
		}
		value := strings.TrimSpace(raw)
		if value == "" {
			var out []string
			base := leadingSpaces(line)
			for j := i + 1; j < end; j++ {
				if strings.TrimSpace(lines[j]) == "" {
					continue
				}
				if leadingSpaces(lines[j]) <= base {
					break
				}
				if entry, ok := strings.CutPrefix(strings.TrimSpace(lines[j]), "- "); ok {
					out = append(out, strings.Trim(strings.TrimSpace(entry), `"'`))
				}
			}
			return out
		}
		if strings.EqualFold(value, "none") {
			return nil
		}
		return parseInlineList(value)
	}
	return nil
}

func fieldList(region, field string) []string {
	for i, line := range strings.Split(region, "\n") {
		key, raw, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(key) != field {
			continue
		}
		value := strings.TrimSpace(raw)
		if value == "" {
			var out []string
			base := leadingSpaces(line)
			for _, next := range strings.Split(region, "\n")[i+1:] {
				if strings.TrimSpace(next) == "" {
					continue
				}
				if leadingSpaces(next) <= base {
					break
				}
				if entry, ok := strings.CutPrefix(strings.TrimSpace(next), "- "); ok {
					out = append(out, strings.Trim(strings.TrimSpace(entry), `"'`))
				}
			}
			return out
		}
		return parseInlineList(value)
	}
	return nil
}

func fieldScalar(region, field string) string {
	for _, line := range strings.Split(region, "\n") {
		key, raw, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(key) != field {
			continue
		}
		return strings.Trim(strings.TrimSpace(raw), `"'`)
	}
	return ""
}

type specStructureFingerprint struct {
	Rules       []string           `json:"rules,omitempty"`
	NonBehavior []string           `json:"non_behavior,omitempty"`
	Sections    []sectionStructure `json:"sections"`
	Items       []itemStructure    `json:"items"`
	Promises    []promiseStructure `json:"promises"`
	// Layout records the document's structural line shape and placement
	// (headings, field keys, list entries, fences, prose lines, and empty
	// regions) without prose wording, so a prose-only edit that changes
	// region semantics — for example a paragraph added after the
	// acceptance item set — moves the fingerprint while wording edits do
	// not.
	Layout []string `json:"layout,omitempty"`
}

// specLayout captures the document's structural line shape without prose
// wording: headings and malformed heading-like lines keep their text, YAML
// field keys keep their indentation and key name, list entries keep their
// shape, fences stay as delimiter tokens, frontmatter/title lines before the
// first section stay raw, and ordinary prose lines become constant tokens.
// Adding, removing, or reordering structural lines changes the layout while a
// wording edit inside an existing prose line leaves it stable.
func specLayout(content string, sections []Section) []string {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	firstSection := len(lines)
	for _, section := range sections {
		if section.Start > 0 && section.Start-1 < firstSection {
			firstSection = section.Start - 1
		}
	}
	var out []string
	fenced := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if i < firstSection {
			out = append(out, "raw:"+trimmed)
			continue
		}
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			out = append(out, "fence")
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			out = append(out, "raw:"+trimmed)
			continue
		}
		lead := leadingSpaces(line)
		if strings.HasPrefix(trimmed, "**") && strings.HasSuffix(trimmed, "**") && len(trimmed) > 4 {
			out = append(out, fmt.Sprintf("title:%d", lead))
			continue
		}
		if head, rest, ok := cutYAMLKey(trimmed); ok {
			token := fmt.Sprintf("key:%d:%s", lead, head)
			if shape := yamlValueShape(strings.TrimSpace(rest)); shape != "" {
				token += ":" + shape
			}
			out = append(out, token)
			continue
		}
		if strings.HasPrefix(trimmed, "- ") {
			rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
			token := fmt.Sprintf("list:%d", lead)
			if head, val, ok := cutYAMLKey(rest); ok {
				token += ":" + head
				if shape := yamlValueShape(strings.TrimSpace(val)); shape != "" {
					token += ":" + shape
				}
			}
			out = append(out, token)
			continue
		}
		out = append(out, "prose")
	}
	return out
}

func cutYAMLKey(line string) (key, rest string, ok bool) {
	idx := strings.Index(line, ":")
	if idx <= 0 {
		return "", "", false
	}
	key = strings.TrimSpace(line[:idx])
	if !validYAMLKeyName(key) {
		return "", "", false
	}
	return key, line[idx+1:], true
}

func validYAMLKeyName(key string) bool {
	if key == "" {
		return false
	}
	for i, r := range key {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '_' || i > 0 && r >= '0' && r <= '9' || i > 0 && (r == '-' || r == '.') {
			continue
		}
		return false
	}
	return true
}

func yamlValueShape(value string) string {
	if value == "" {
		return ""
	}
	switch value[0] {
	case '|', '>', '[':
		return string(value[0])
	case '{':
		return "{"
	default:
		return ""
	}
}

type sectionStructure struct {
	Heading string `json:"heading"`
	Level   int    `json:"level"`
	Direct  bool   `json:"direct,omitempty"`
	Parent  string `json:"parent,omitempty"`
}

type itemStructure struct {
	ID                    string   `json:"id"`
	Promise               string   `json:"promise,omitempty"`
	Sources               []string `json:"sources,omitempty"`
	Files                 []string `json:"files,omitempty"`
	Rules                 []string `json:"rules,omitempty"`
	VerificationSurface   string   `json:"verification_surface,omitempty"`
	ImplementationSurface string   `json:"implementation_surface,omitempty"`
	AffectsBlock          string   `json:"affects_block,omitempty"`
}

type promiseStructure struct {
	ID            string   `json:"id"`
	Sources       []string `json:"sources,omitempty"`
	DependsOn     []string `json:"depends_on,omitempty"`
	ContractBlock string   `json:"contract_block,omitempty"`
}

// declarationBlock returns one YAML field declaration and its indented
// subtree, normalized only by trimming trailing spaces on each line. It is
// used for content-addressed structure/affects fingerprints so a declaration
// change moves the fingerprint without reading item or promise prose.
func declarationBlock(region, field string) string {
	lines := strings.Split(strings.ReplaceAll(region, "\r\n", "\n"), "\n")
	start := -1
	base := 0
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, field+":") {
			start = i
			base = leadingSpaces(line)
			break
		}
	}
	if start < 0 {
		return ""
	}
	out := []string{strings.TrimRight(lines[start], " \t")}
	for i := start + 1; i < len(lines); i++ {
		line := lines[i]
		if strings.TrimSpace(line) == "" {
			j := i + 1
			for j < len(lines) && strings.TrimSpace(lines[j]) == "" {
				j++
			}
			if j < len(lines) && leadingSpaces(lines[j]) > base {
				out = append(out, "")
				continue
			}
			break
		}
		if leadingSpaces(line) <= base {
			break
		}
		out = append(out, strings.TrimRight(line, " \t"))
	}
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	return strings.Join(out, "\n")
}

func affectsFields(region string) (files, evidenceFiles, rules []string, err error) {
	inAffects := false
	base := 0
	list := ""
	appendValues := func(name string, values []string) {
		switch name {
		case "files":
			files = append(files, values...)
		case "evidence_files":
			evidenceFiles = append(evidenceFiles, values...)
		case "rules":
			rules = append(rules, values...)
		}
	}
	for _, line := range strings.Split(region, "\n") {
		trimmed := strings.TrimSpace(line)
		if !inAffects {
			if trimmed == "affects:" {
				inAffects = true
				base = leadingSpaces(line)
			}
			continue
		}
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := leadingSpaces(line)
		if indent <= base {
			inAffects = false
			continue
		}
		if entry, ok := strings.CutPrefix(trimmed, "- "); ok {
			value := strings.Trim(strings.TrimSpace(entry), `"'`)
			appendValues(list, []string{value})
			continue
		}
		key, raw, ok := strings.Cut(trimmed, ":")
		if ok {
			name := strings.TrimSpace(key)
			if name == "appendices" {
				return nil, nil, nil, fmt.Errorf("affects.appendices is removed; declare the supported behavior in the main spec Design Narrative and acceptance items")
			}
			value := strings.TrimSpace(raw)
			if value == "" {
				list = name
				continue
			}
			list = ""
			if strings.HasPrefix(value, "[") {
				appendValues(name, parseInlineList(value))
			}
		}
	}
	return files, evidenceFiles, rules, nil
}

func parseInlineList(value string) []string {
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, "[") || !strings.HasSuffix(value, "]") {
		if value == "" {
			return nil
		}
		return []string{strings.Trim(value, `"'`)}
	}
	inner := strings.TrimSpace(value[1 : len(value)-1])
	if inner == "" {
		return nil
	}
	parts := strings.Split(inner, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.Trim(strings.TrimSpace(part), `"'`)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func leadingSpaces(line string) int {
	n := 0
	for n < len(line) && (line[n] == ' ' || line[n] == '\t') {
		n++
	}
	return n
}

func uniqueIDs(kind string, ids []string) error {
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			return fmt.Errorf("duplicate %s id %q", kind, id)
		}
		seen[id] = true
	}
	return nil
}

func allSources(g *Graph) []string {
	var out []string
	for _, p := range g.Promises {
		out = append(out, p.Sources...)
	}
	for _, it := range g.Items {
		out = append(out, it.Sources...)
	}
	return out
}

func itemIDs(items []Item) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.ID)
	}
	return out
}

func promiseIDs(promises []Promise) []string {
	out := make([]string, 0, len(promises))
	for _, p := range promises {
		out = append(out, p.ID)
	}
	return out
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func appendUnique(values []string, value string) []string {
	if !contains(values, value) {
		return append(values, value)
	}
	return values
}

func itemRef(id string) string         { return "item:" + id }
func promiseRef(id string) string      { return "promise:" + id }
func sectionRef(heading string) string { return "section:" + heading }
func fileRef(path string) string       { return "file:" + path }
func ruleRef(id string) string         { return "rule:" + id }
func providerRef(id string) string     { return "provider:" + id }
func unitRef(unit string) string       { return "unit:" + unit }
