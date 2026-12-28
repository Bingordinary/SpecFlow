package specvalidation

import (
	"fmt"
	"strings"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/contenthash"
)

type acceptanceItemFields struct {
	id                    string
	fields                map[string]string
	duplicateFields       []string
	implementationSurface string
	affectsFiles          []string
	affectsEvidenceFiles  []string
	affectsRules          []string
	affectsProblems       []string
	source                []string
	sourceProblems        []string
}

// affectsSubfields is the closed set of `affects:` mapping keys the framework
// defines (framework/spec_writing_guide.md §7). A key outside this set is a
// declaration the parser cannot attribute to a known field, so it is reported
// rather than silently dropped.
var affectsSubfields = map[string]bool{
	"files":          true,
	"evidence_files": true,
	"rules":          true,
}

// parseAcceptanceItems is the single semantic parser for acceptance-item
// fields. contenthash owns the structural boundary rules (exact marker,
// headings, item ids, and fences); this package only reads fields inside each
// located item. Public extractors therefore cannot disagree about which item
// set they are reading.
//
// Item fields are read relative to the item's own nesting: the region starts
// at the `- id:` line and its fields sit two columns deeper. Inside the
// `affects:` mapping, a block-sequence entry may sit at its field's own column
// or deeper — both are legal YAML — so entries are matched by the item-relative
// column rather than a fixed offset. No document-absolute column is assumed, so
// a consistently nested item block reads the same however far the list is
// indented. A YAML comment carries no content and never terminates a block
// mapping, so a comment line is skipped at every level. A line the parser
// cannot attribute to a known field is recorded in affectsProblems instead of
// being treated as an absent declaration.
func parseAcceptanceItems(content string) []acceptanceItemFields {
	regions := contenthash.AcceptanceItemRegions(content)
	items := make([]acceptanceItemFields, 0, len(regions))
	for _, region := range regions {
		item := acceptanceItemFields{id: region.ID, fields: map[string]string{"id": region.ID}}
		fieldIndent := leadingSpaces(region.Text) + 2
		inAffects := false
		inSource := false
		listField := ""
		blockField := ""
		fence := acceptanceFence{}
		for _, line := range strings.Split(region.Text, "\n") {
			if fence.active {
				fence.advance(line)
				continue
			}
			if fence.advance(line) {
				continue
			}

			trimmed := strings.TrimSpace(line)
			indent := leadingSpaces(line)
			if blockField != "" {
				if indent > fieldIndent {
					if trimmed != "" {
						item.fields[blockField] += trimmed + "\n"
					}
					continue
				}
				if trimmed == "" {
					continue
				}
				blockField = ""
			}
			// A YAML comment carries no field content and never terminates a
			// block mapping: skip it without changing the field, affects, or
			// block-scalar state. A comment inside a block scalar is content
			// and was already consumed by the blockField branch above, so this
			// guard only sees comments outside one.
			if strings.HasPrefix(trimmed, "#") {
				continue
			}
			switch {
			case indent == fieldIndent && trimmed != "":
				inAffects = false
				inSource = false
				listField = ""
				key, raw, ok := strings.Cut(trimmed, ":")
				if !ok {
					continue
				}
				key = strings.TrimSpace(key)
				if _, exists := item.fields[key]; exists {
					item.duplicateFields = append(item.duplicateFields, key)
				}
				value := acceptanceScalar(raw)
				item.fields[key] = value
				if raw = strings.TrimSpace(raw); strings.HasPrefix(raw, "|") || strings.HasPrefix(raw, ">") {
					if isAcceptanceBlockScalar(value) {
						blockField = key
						item.fields[key] = ""
					}
				}
				switch {
				case key == "affects" && value == "":
					inAffects = true
				case key == "source":
					if value == "" {
						inSource = true
						listField = "source"
					} else {
						for _, entry := range parseInlineRefList(value) {
							entry = strings.TrimSpace(strings.Trim(entry, `"'`))
							if entry != "" {
								item.source = append(item.source, entry)
							}
						}
					}
				}
			case inSource && indent >= fieldIndent+2 && strings.HasPrefix(trimmed, "- "):
				value := strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
				value = strings.Trim(value, `"'`)
				if value == "" {
					item.sourceProblems = append(item.sourceProblems, "source contains an empty list entry")
					continue
				}
				item.source = append(item.source, value)
			case inSource && indent > fieldIndent && trimmed != "":
				item.sourceProblems = append(item.sourceProblems, fmt.Sprintf("line %q inside source is not a list entry", trimmed))
			case inAffects && indent >= fieldIndent+2 && strings.HasPrefix(trimmed, "- "):
				value := strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
				if listField == "" {
					item.affectsProblems = append(item.affectsProblems, fmt.Sprintf("block-sequence entry %q is not under a recognised affects field", value))
					continue
				}
				if value != "" {
					appendAffects(&item, listField, strings.Trim(value, `"'`))
				}
			case inAffects && indent == fieldIndent+2 && strings.Contains(trimmed, ":"):
				key, value, _ := strings.Cut(trimmed, ":")
				key = strings.TrimSpace(key)
				listField = key
				if key == "appendices" {
					item.affectsProblems = append(item.affectsProblems, "affects.appendices is removed; declare the supported behavior in the main spec Design Narrative and acceptance items")
				} else if !affectsSubfields[key] {
					item.affectsProblems = append(item.affectsProblems, fmt.Sprintf("unknown affects field %q", key))
				}
				for _, entry := range parseInlineRefList(strings.TrimSpace(value)) {
					appendAffects(&item, key, entry)
				}
			case inAffects && indent > fieldIndent && trimmed != "":
				item.affectsProblems = append(item.affectsProblems, fmt.Sprintf("line %q inside the affects mapping is not a recognised affects field", trimmed))
			}
		}
		item.implementationSurface = strings.TrimSpace(item.fields["implementation_surface"])
		items = append(items, item)
	}
	return items
}

// acceptanceScalar reads the scalar notation used by acceptance fields,
// preserving quoted '#' characters while excluding an unquoted inline comment.
func acceptanceScalar(raw string) string {
	value := strings.TrimSpace(raw)
	var quote byte
	for i := 0; i < len(value); i++ {
		ch := value[i]
		if quote != 0 {
			if quote == '"' && ch == '\\' {
				i++
			} else if ch == quote {
				if quote == '\'' && i+1 < len(value) && value[i+1] == '\'' {
					i++
				} else {
					quote = 0
				}
			}
		} else if i == 0 && (ch == '\'' || ch == '"') {
			quote = ch
		} else if ch == '#' && (i == 0 || value[i-1] == ' ' || value[i-1] == '\t') {
			value = strings.TrimSpace(value[:i])
			break
		}
	}
	if len(value) >= 2 && ((value[0] == '"' && value[len(value)-1] == '"') || (value[0] == '\'' && value[len(value)-1] == '\'')) {
		return value[1 : len(value)-1]
	}
	if value == "~" || strings.EqualFold(value, "null") {
		return ""
	}
	return value
}

func isAcceptanceBlockScalar(value string) bool {
	if value == "" || (value[0] != '|' && value[0] != '>') {
		return false
	}
	for _, ch := range value[1:] {
		if ch != '+' && ch != '-' && (ch < '1' || ch > '9') {
			return false
		}
	}
	return true
}

func appendAffects(item *acceptanceItemFields, key, value string) {
	if value == "" || value == "none" {
		return
	}
	switch key {
	case "files":
		item.affectsFiles = append(item.affectsFiles, value)
	case "evidence_files":
		item.affectsEvidenceFiles = append(item.affectsEvidenceFiles, value)
	case "rules":
		item.affectsRules = append(item.affectsRules, value)
	}
}

// ExtractAffectsRules returns acceptance-item rule references.
func ExtractAffectsRules(content string) []string {
	var refs []string
	for _, item := range parseAcceptanceItems(content) {
		refs = append(refs, item.affectsRules...)
	}
	return refs
}

func leadingSpaces(line string) int {
	count := 0
	for count < len(line) && line[count] == ' ' {
		count++
	}
	return count
}

// acceptanceFence mirrors the CommonMark fence rules used by contenthash.
// It is kept private because it is an implementation detail of field parsing.
type acceptanceFence struct {
	active bool
	char   byte
	length int
}

// advance consumes line and reports whether it is an opening fence. Closing
// fences are consumed while active and always return false.
func (f *acceptanceFence) advance(line string) bool {
	if f.active {
		if acceptanceFenceCloses(line, f.char, f.length) {
			f.active = false
		}
		return false
	}
	char, length, ok := acceptanceFenceInfo(line)
	if !ok {
		return false
	}
	f.active = true
	f.char = char
	f.length = length
	return true
}

func acceptanceFenceInfo(line string) (byte, int, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || (trimmed[0] != '`' && trimmed[0] != '~') {
		return 0, 0, false
	}
	char := trimmed[0]
	length := 0
	for length < len(trimmed) && trimmed[length] == char {
		length++
	}
	if length < 3 || (char == '`' && strings.ContainsRune(trimmed[length:], '`')) {
		return 0, 0, false
	}
	return char, length, true
}

func acceptanceFenceCloses(line string, char byte, length int) bool {
	trimmed := strings.TrimSpace(line)
	count := 0
	for count < len(trimmed) && trimmed[count] == char {
		count++
	}
	return count >= length && strings.TrimSpace(trimmed[count:]) == ""
}

// ExtractAffectsFiles returns the file paths declared in the affects.files
// blocks of structurally located acceptance items, in document order.
func ExtractAffectsFiles(content string) []string {
	var files []string
	for _, item := range parseAcceptanceItems(content) {
		files = append(files, item.affectsFiles...)
	}
	return files
}

// ExtractAffectsEvidenceFiles returns the file paths declared in the
// affects.evidence_files blocks of structurally located acceptance items, in
// document order. Evidence files are read-only verification evidence: they
// back the item's judgment but are never part of the unit's implementation
// surface or verify coverage keys (framework/spec_writing_guide.md §7).
func ExtractAffectsEvidenceFiles(content string) []string {
	var files []string
	for _, item := range parseAcceptanceItems(content) {
		files = append(files, item.affectsEvidenceFiles...)
	}
	return files
}

// ExtractAcceptanceItemIDs returns the id values of all acceptance items,
// in document order. Empty values are skipped. The scan is the same
// structural one item-region location uses (contenthash.AcceptanceItemIDs):
// only the exact acceptance_item_set marker line outside a code fence starts
// the set, the set ends at the next top-level heading outside a fence, and a
// fenced `- id:` example is content, not an item — session generation and
// cache-declaration location must share one id space.
func ExtractAcceptanceItemIDs(content string) []string {
	items := parseAcceptanceItems(content)
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.id)
	}
	return ids
}

// ExtractImplementationSurfaces returns the implementation_surface values of
// all structurally located acceptance items, in document order. Empty values
// are skipped; the <pending> placeholder is returned as-is (the caller
// decides how to treat it).
func ExtractImplementationSurfaces(content string) []string {
	var surfaces []string
	for _, item := range parseAcceptanceItems(content) {
		if item.implementationSurface != "" {
			surfaces = append(surfaces, item.implementationSurface)
		}
	}
	return surfaces
}

// ItemCodeSurfaces returns, per acceptance-item id, the code surface that item
// declares: its implementation_surface value followed by its affects.files
// values, in document order, de-duplicated on the declared spelling. The
// values are the raw declared spellings (a file or a directory), resolved
// against the repository by the caller. Empty and <pending> values are
// skipped. An item that declares no code surface gets no entry.
func ItemCodeSurfaces(content string) map[string][]string {
	out := map[string][]string{}
	for _, item := range parseAcceptanceItems(content) {
		var vals []string
		seen := map[string]bool{}
		add := func(v string) {
			v = strings.TrimSpace(v)
			if v == "" || v == "<pending>" || seen[v] {
				return
			}
			seen[v] = true
			vals = append(vals, v)
		}
		add(item.implementationSurface)
		for _, f := range item.affectsFiles {
			add(f)
		}
		if len(vals) > 0 {
			out[item.id] = vals
		}
	}
	return out
}
