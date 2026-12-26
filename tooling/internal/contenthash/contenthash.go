// Package contenthash provides content-defined chunking (CDC) for
// content-addressed change detection.
//
// A file's normalized text is split into content-defined chunks using a
// rolling buzhash. Each chunk gets a content identifier (CID) — the SHA-256
// of the chunk's bytes. CIDs are content identity, not position: a chunk's
// CID changes if and only if its content changes, regardless of where the
// content sits in the file. Inserting or deleting content only re-aligns
// chunk boundaries near the edit; content far from the edit keeps its CID.
//
// The delta-review model records a file's ordered chunk sequence with line
// positions (ChunkRecord) and aligns it against current content to report
// what changed (DiffChunks) — the reviewer reads that change set.
package contenthash

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/Bingordinary/SpecFlow/specflow/tooling/internal/specpaths"
)

const (
	// WindowSize is the rolling-hash window in bytes.
	WindowSize = 64
	// MinChunk is the smallest chunk allowed before a boundary may fire.
	MinChunk = 512
	// MaxChunk is a defensive ceiling. With the graduated mask below,
	// boundaries are content-driven in practice (probability grows with
	// chunk size), so this almost never fires. It must stay large: a
	// position-based forced cut would desynchronize the chunk sequence
	// after any insertion.
	MaxChunk = 65536
	// prime is an odd 64-bit prime used by the Rabin-style rolling hash.
	prime = 0x100000001b3
)

// boundaryMask returns the mask for the rolling-hash boundary test at a
// given chunk size. The mask grows with size, so the probability of a
// boundary rises as a chunk grows — chunk sizes stay in the KB range
// (roughly 2–4 KB on average, larger for big files) and the
// boundary stays content-driven at every size.
func boundaryMask(size int) uint64 {
	switch {
	case size < 4096:
		return 2047
	case size < 8192:
		return 4095
	case size < 16384:
		return 8191
	case size < 32768:
		return 16383
	default:
		return 32767
	}
}

// primePowers[k] = prime^k mod 2^64.
var primePowers [WindowSize]uint64

// buzhashTable maps each byte to a deterministic pseudo-random value.
// The table is derived from a fixed xorshift64 state so that chunk
// boundaries are stable across platforms and Go versions.
var buzhashTable [256]uint64

func init() {
	state := uint64(0x9E3779B97F4A7C15)
	for i := range buzhashTable {
		state ^= state << 13
		state ^= state >> 7
		state ^= state << 17
		buzhashTable[i] = state
	}
	primePowers[0] = 1
	for i := 1; i < WindowSize; i++ {
		primePowers[i] = primePowers[i-1] * prime
	}
}

// Chunk is one content-defined chunk of a file.
type Chunk struct {
	Start int    // byte offset in the normalized text (inclusive)
	End   int    // byte offset in the normalized text (exclusive)
	CID   string // "sha256:<hex>" — content identity of the chunk
}

// FileChunks is the chunked representation of one normalized text.
type FileChunks struct {
	Text       string
	Chunks     []Chunk
	LineStarts []int // byte offset of each line start (0-based; includes the trailing empty line)
}

// LineCount returns the number of lines in the normalized text.
func (fc FileChunks) LineCount() int {
	if len(fc.LineStarts) == 0 {
		return 0
	}
	return len(fc.LineStarts) - 1
}

// CID computes the content identifier of a byte block.
func CID(block []byte) string {
	sum := sha256.Sum256(block)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// FileHashText computes the whole-file CID of normalized text.
func FileHashText(text string) string {
	return CID([]byte(text))
}

// FileText reads a file and returns its normalized content.
func FileText(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return specpaths.NormalizeText(string(data)), nil
}

// rabinRolling is a Rabin-style rolling hash over a fixed-size byte window.
// It maintains h = Σ table[b_{i-k}] · prime^(WindowSize-1-k) mod 2^64, where
// b_i is the most recent byte (weight prime^0) and b_{i-WindowSize+1} is the
// oldest byte in the window (weight prime^(WindowSize-1)).
type rabinRolling struct {
	hash uint64
}

// add feeds one byte into the rolling hash. When hasOut is false the window
// is not full yet and the byte is only accumulated; when true, out is the
// byte leaving the window and the hash rolls forward. The returned value is
// the hash of the last WindowSize bytes (or of all bytes fed so far, before
// the window fills).
func (r *rabinRolling) add(b byte, out byte, hasOut bool) uint64 {
	if !hasOut {
		r.hash = r.hash*prime + buzhashTable[b]
		return r.hash
	}
	// Drop the outgoing byte (weight prime^(WindowSize-1)), shift the rest
	// by one prime power, add the new byte at weight prime^0.
	r.hash = (r.hash-buzhashTable[out]*primePowers[WindowSize-1])*prime + buzhashTable[b]
	return r.hash
}

// ChunkText splits text into content-defined chunks. The text is normalized
// (line endings, trailing newline) before chunking, so the same logical
// content always produces the same chunks regardless of CRLF/LF.
func ChunkText(text string) FileChunks {
	text = specpaths.NormalizeText(text)
	data := []byte(text)
	fc := FileChunks{Text: text, LineStarts: []int{0}}
	for i := 0; i < len(data); i++ {
		if data[i] == '\n' {
			fc.LineStarts = append(fc.LineStarts, i+1)
		}
	}

	start := 0
	roll := rabinRolling{}
	for i := 0; i < len(data); i++ {
		var h uint64
		if i-start < WindowSize {
			h = roll.add(data[i], 0, false)
		} else {
			h = roll.add(data[i], data[i-WindowSize], true)
		}
		size := i - start + 1
		if size >= MinChunk && (h&boundaryMask(size) == 0 || size >= MaxChunk) {
			fc.Chunks = append(fc.Chunks, Chunk{Start: start, End: i + 1, CID: CID(data[start : i+1])})
			start = i + 1
			roll = rabinRolling{}
		}
	}
	if start < len(data) {
		// A trailing chunk containing only the normalized trailing newline
		// of an otherwise empty text has no content — skip it.
		if start < len(data)-1 || data[start] != '\n' {
			fc.Chunks = append(fc.Chunks, Chunk{Start: start, End: len(data), CID: CID(data[start:])})
		}
	}
	return fc
}

// ChunkFile reads a file, normalizes it, and chunks it.
func ChunkFile(path string) (FileChunks, error) {
	text, err := FileText(path)
	if err != nil {
		return FileChunks{}, err
	}
	return ChunkText(text), nil
}

// AcceptanceItemsRegion locates the acceptance_item_set structural region of
// a spec's normalized text: from the exact marker line (a line whose trimmed
// form is exactly `acceptance_item_set:` — a prose mention of the marker
// elsewhere, even at line start, does not start the region) to the next `##`
// heading — the enclosing section's end — or the last real line of the text.
// `###` and deeper headings belong to their `##` section and never terminate
// the region, and the synthetic file-final newline is not a line (see
// framework/validation_cache.md §Structural Region Dependencies). Fenced code
// blocks (``` or ~~~) are content: a marker or heading line inside one does
// not start or end the region. The region is located by structure, not by
// line number, so inserting or deleting content elsewhere only moves the
// region — its content identity is preserved. ok is false when the marker is
// absent.
func AcceptanceItemsRegion(text string) (region string, ok bool) {
	lines := strings.Split(text, "\n")
	startIdx, endIdx, ok := acceptanceItemsRegionBounds(lines)
	if !ok {
		return "", false
	}
	return strings.Join(lines[startIdx:endIdx], "\n"), true
}

// acceptanceItemsRegionBounds locates the acceptance_item_set structural
// region of the split text and returns its line bounds: startIdx is the index
// of the exact marker line, endIdx the index one past the region's last line
// (the next `##` heading outside a fence, or the last real line of the text —
// the synthetic file-final newline is not a line). ok is false when the marker
// is absent.
func acceptanceItemsRegionBounds(lines []string) (startIdx, endIdx int, ok bool) {
	startIdx = -1
	fence := fenceTracker{}
	for i, line := range lines {
		if fence.active {
			fence.advance(line)
			continue
		}
		if strings.TrimSpace(line) == "acceptance_item_set:" {
			startIdx = i
			break
		}
		fence.advance(line)
	}
	if startIdx == -1 {
		return 0, 0, false
	}
	endIdx = len(lines)
	fence = fenceTracker{}
	for i := startIdx + 1; i < len(lines); i++ {
		line := lines[i]
		if fence.active {
			fence.advance(line)
			continue
		}
		if isSectionHeading(line) {
			endIdx = i
			break
		}
		fence.advance(line)
	}
	// Normalized text ends with a newline, so Split yields one artificial
	// trailing empty element. It is not a line: the file-final region must not
	// claim it (the same rule SectionRegions applies).
	if endIdx == len(lines) && len(lines) > 0 && lines[len(lines)-1] == "" {
		endIdx--
	}
	return startIdx, endIdx, true
}

// AcceptanceItemRegion is one acceptance item's structural region: the item's
// `- id:` line (outside a fenced code block) through the line before the next
// item's `- id:` line, or the end of the acceptance item set, with trailing
// blank lines excluded. The id line is part of the region. The region is
// located by id, not by position, so reordering items preserves every item
// region's content identity; renaming an id makes the old region unlocatable.
type AcceptanceItemRegion struct {
	ID    string // the item id with surrounding quotes removed
	Start int    // 1-based line number of the region's first line (inclusive)
	End   int    // 1-based line number of the region's last line (inclusive)
	Text  string // the region content
}

// acceptanceItemID extracts the id from a line whose trimmed form starts with
// `- id:`. ok is false when the line is not an id line or the id is empty.
func acceptanceItemID(line string) (string, bool) {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "- id:") {
		return "", false
	}
	id := strings.TrimSpace(strings.Trim(strings.TrimSpace(strings.TrimPrefix(trimmed, "- id:")), `"'`))
	return id, id != ""
}

// acceptanceItemBoundaries returns the outer region bounds and the line
// indexes (into lines) where acceptance item blocks start, in document order.
// A boundary is a `- id:` line with a non-empty id outside a fenced code
// block — a line inside a fence is content. ok is false when the
// acceptance_item_set marker is absent.
func acceptanceItemBoundaries(lines []string) (startIdx, endIdx int, boundaries []int, ok bool) {
	startIdx, endIdx, ok = acceptanceItemsRegionBounds(lines)
	if !ok {
		return 0, 0, nil, false
	}
	fence := fenceTracker{}
	for i := startIdx + 1; i < endIdx; i++ {
		line := lines[i]
		if fence.active {
			fence.advance(line)
			continue
		}
		if _, isID := acceptanceItemID(line); isID {
			boundaries = append(boundaries, i)
		}
		fence.advance(line)
	}
	return startIdx, endIdx, boundaries, true
}

// AcceptanceItemRegions lists every acceptance item region of the given
// normalized text in document order. A duplicated id yields multiple regions
// in the list; LocateAcceptanceItemRegion fails closed on it.
func AcceptanceItemRegions(text string) []AcceptanceItemRegion {
	lines := strings.Split(text, "\n")
	_, endIdx, boundaries, ok := acceptanceItemBoundaries(lines)
	if !ok {
		return nil
	}
	var regions []AcceptanceItemRegion
	for i, start := range boundaries {
		end := endIdx // exclusive line index
		if i+1 < len(boundaries) {
			end = boundaries[i+1]
		}
		// Trailing blank lines separate items — they are not item content,
		// so reordering or re-spacing items never changes a region's CID.
		for end-1 > start && strings.TrimSpace(lines[end-1]) == "" {
			end--
		}
		id, _ := acceptanceItemID(lines[start])
		regions = append(regions, AcceptanceItemRegion{
			ID:    id,
			Start: start + 1,
			End:   end,
			Text:  strings.Join(lines[start:end], "\n"),
		})
	}
	return regions
}

// LocateAcceptanceItemRegion locates the acceptance item region with the
// given id. ok is false when no item has that id, when more than one item has
// it (the region cannot be located unambiguously), or when the
// acceptance_item_set marker is absent — every failure mode fails closed.
func LocateAcceptanceItemRegion(text, id string) (AcceptanceItemRegion, bool) {
	var found AcceptanceItemRegion
	seen := false
	for _, r := range AcceptanceItemRegions(text) {
		if r.ID != id {
			continue
		}
		if seen {
			return AcceptanceItemRegion{}, false
		}
		found = r
		seen = true
	}
	if !seen {
		return AcceptanceItemRegion{}, false
	}
	return found, true
}

// AcceptanceItemIDs returns the id values of all acceptance items in document
// order, scanning only the acceptance_item_set structural region (the exact
// marker line; fenced code blocks are content). Empty ids are skipped. This
// is the single id-space scan shared by extraction (session generation) and
// item-region location (cache declarations) — the two must never disagree.
func AcceptanceItemIDs(text string) []string {
	regions := AcceptanceItemRegions(text)
	ids := make([]string, 0, len(regions))
	for _, r := range regions {
		ids = append(ids, r.ID)
	}
	return ids
}

// emptyAcceptanceItemIDLine returns the index (into lines) of the first
// `- id:` line with an empty id inside the acceptance item set's outer region
// (lines[startIdx+1:endIdx]) outside a fenced code block. ok is false when no
// such line exists. This is the single empty-id scan shared by the semantic
// set CID and validate's region-locatability check.
func emptyAcceptanceItemIDLine(lines []string, startIdx, endIdx int) (int, bool) {
	fence := fenceTracker{}
	for i := startIdx + 1; i < endIdx; i++ {
		line := lines[i]
		if fence.active {
			fence.advance(line)
			continue
		}
		if strings.HasPrefix(strings.TrimSpace(line), "- id:") {
			if _, valid := acceptanceItemID(line); !valid {
				return i, true
			}
		}
		fence.advance(line)
	}
	return 0, false
}

// EmptyAcceptanceItemIDLine reports the 1-based line number of the first
// `- id:` line with an empty id inside the acceptance item set, outside a
// fenced code block. An empty id cannot be located as an item region and
// makes the whole-set semantic identity uncomputable — both fail closed, so
// mechanical validation rejects the spec. ok is false when the marker is
// absent or every id is non-empty.
func EmptyAcceptanceItemIDLine(text string) (line int, ok bool) {
	lines := strings.Split(text, "\n")
	startIdx, endIdx, _, found := acceptanceItemBoundaries(lines)
	if !found {
		return 0, false
	}
	idx, found := emptyAcceptanceItemIDLine(lines, startIdx, endIdx)
	if !found {
		return 0, false
	}
	return idx + 1, true
}

// AcceptanceItemSetCID computes the semantic content identifier of the whole
// acceptance item set. The set is membership- and content-sensitive but
// order-insensitive: otherwise unchanged item blocks produce the same CID in
// any document order. The normalized representation includes non-blank
// preamble content between the marker and first item plus sorted (id, item
// region CID) members. Missing or empty sets, empty ids, and duplicate ids
// fail closed.
func AcceptanceItemSetCID(text string) (string, error) {
	lines := strings.Split(text, "\n")
	startIdx, endIdx, boundaries, ok := acceptanceItemBoundaries(lines)
	if !ok {
		return "", fmt.Errorf("acceptance_item_set marker not found")
	}

	if idx, found := emptyAcceptanceItemIDLine(lines, startIdx, endIdx); found {
		return "", fmt.Errorf("acceptance item at line %d has an empty id", idx+1)
	}

	if len(boundaries) == 0 {
		return "", fmt.Errorf("acceptance_item_set has no items")
	}

	type member struct {
		ID  string `json:"id"`
		CID string `json:"cid"`
	}
	type fingerprint struct {
		Kind        string   `json:"kind"`
		Version     int      `json:"version"`
		PreambleCID string   `json:"preamble_cid,omitempty"`
		Items       []member `json:"items"`
	}

	regions := AcceptanceItemRegions(text)
	members := make([]member, 0, len(regions))
	seen := make(map[string]bool, len(regions))
	for _, region := range regions {
		if seen[region.ID] {
			return "", fmt.Errorf("acceptance item id %q is duplicated", region.ID)
		}
		seen[region.ID] = true
		members = append(members, member{ID: region.ID, CID: RegionCID(region.Text)})
	}
	sort.Slice(members, func(i, j int) bool { return members[i].ID < members[j].ID })

	preamble := trimBlankLines(lines[startIdx+1 : boundaries[0]])
	value := fingerprint{
		Kind:    "acceptance_item_set",
		Version: 1,
		Items:   members,
	}
	if len(preamble) > 0 {
		value.PreambleCID = RegionCID(strings.Join(preamble, "\n"))
	}
	payload, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("encode acceptance_item_set fingerprint: %w", err)
	}
	return CID(payload), nil
}

func trimBlankLines(lines []string) []string {
	start := 0
	for start < len(lines) && strings.TrimSpace(lines[start]) == "" {
		start++
	}
	end := len(lines)
	for end > start && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	return lines[start:end]
}

// RegionCID computes the content identifier of a structural region's text.
func RegionCID(regionText string) string {
	return CID([]byte(regionText))
}

// SectionRegion is one section region of a file: the frontmatter region (the
// file head through the line before the first `##` heading) or one `##`
// heading section (the heading line through the line before the next `##`
// heading; `###` and deeper headings belong to their `##` section). The
// heading line itself is part of the region, so renaming a heading changes
// the region's content identity. The artificial trailing newline guaranteed
// by normalization is not a line, so the final region's End never names it.
type SectionRegion struct {
	Heading string // "" for the frontmatter region; the heading text without the `## ` prefix otherwise
	Start   int    // 1-based line number of the region's first line (inclusive)
	End     int    // 1-based line number of the region's last line (inclusive)
	Text    string // the region content
}

// isSectionHeading reports whether a line is a `##` heading (a `##` prefix
// followed by heading text, excluding `###` and deeper headings).
func isSectionHeading(line string) bool {
	t := strings.TrimSpace(line)
	if !strings.HasPrefix(t, "##") || strings.HasPrefix(t, "###") {
		return false
	}
	rest := strings.TrimPrefix(t, "##")
	return rest != "" && (rest[0] == ' ' || rest[0] == '\t')
}

// headingText extracts the heading text of a `##` heading line.
func headingText(line string) string {
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "##"))
}

// MalformedHeadingLines returns the lines that look like a broken `##`
// heading — trimmed text starting with `##` (not `###`) where the rest is
// empty or does not start with whitespace, e.g. `##x` or `##`. Such lines
// are content to the region splitter (SectionRegions never splits on them),
// but they usually mean the author intended a heading and got the format
// wrong. Lines inside fenced code blocks are content and never reported.
func MalformedHeadingLines(text string) []string {
	lines := strings.Split(text, "\n")
	fence := fenceTracker{}
	var malformed []string
	for _, line := range lines {
		if fence.active {
			fence.advance(line)
			continue
		}
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "##") && !strings.HasPrefix(t, "###") {
			rest := strings.TrimPrefix(t, "##")
			if rest == "" || (rest[0] != ' ' && rest[0] != '\t') {
				malformed = append(malformed, t)
			}
		}
		fence.advance(line)
	}
	return malformed
}

// fenceTracker tracks whether a line-by-line scan is inside a fenced code
// block (a ``` or ~~~ fence). Heading lines inside a fenced block are
// content, not structure — SectionRegions must not split on them.
type fenceTracker struct {
	active bool
	char   byte
	length int
}

// advance consumes one line and updates the fence state. Lines inside an
// active fence are skipped until a closing fence; a fence-start line outside
// an active fence opens one.
func (f *fenceTracker) advance(line string) {
	if f.active {
		if isClosingFence(line, f.char, f.length) {
			f.active = false
		}
		return
	}
	c, n, ok := fenceInfo(line)
	if ok {
		f.active = true
		f.char = c
		f.length = n
	}
}

// fenceInfo reports whether a line opens a fenced code block and, if so, the
// fence character and its run length. A fence is at least three backticks or
// tildes; a backtick fence's info string must not contain backticks.
func fenceInfo(line string) (char byte, length int, ok bool) {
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

// isClosingFence reports whether a line closes a fence opened with the given
// character and run length (CommonMark closing semantics): the same character
// in a consecutive run of at least `length` characters, followed by nothing
// but whitespace — a longer run closes a shorter one (e.g. `~~~~` closes
// `~~~`), and the closing run cannot carry trailing content.
func isClosingFence(line string, char byte, length int) bool {
	t := strings.TrimSpace(line)
	n := 0
	for n < len(t) && t[n] == char {
		n++
	}
	if n < length {
		return false
	}
	for i := n; i < len(t); i++ {
		if t[i] != ' ' && t[i] != '\t' {
			return false
		}
	}
	return true
}

// SectionRegions splits normalized text into section regions: one frontmatter
// region (from the file start to the line before the first `##` heading) plus
// one region per `##` heading (from the heading line to the line before the
// next `##` heading, or the last real line of the text — the artificial
// trailing newline is not a line). A text with no `##` heading is
// a single frontmatter region. Regions are located by structure, not by line
// number, so inserting or deleting content elsewhere only moves a region —
// its content identity is preserved. Fenced code blocks (``` or ~~~) are
// content: heading lines inside them do not split regions.
func SectionRegions(text string) []SectionRegion {
	lines := strings.Split(text, "\n")
	// Normalized text ends with a newline, so Split yields one artificial
	// trailing empty element. It is not a line: the file-final region must not
	// claim it (see framework/validation_cache.md §Structural Region
	// Dependencies).
	lineCount := len(lines)
	if lineCount > 0 && lines[lineCount-1] == "" {
		lineCount--
	}
	first := -1
	fence := fenceTracker{}
	for i, line := range lines {
		if fence.active {
			fence.advance(line)
			continue
		}
		if isSectionHeading(line) {
			first = i
			break
		}
		fence.advance(line)
	}
	if first == -1 {
		return []SectionRegion{{Start: 1, End: lineCount, Text: strings.Join(lines[:lineCount], "\n")}}
	}
	regions := []SectionRegion{{Heading: "", Start: 1, End: first, Text: strings.Join(lines[:first], "\n")}}
	fence = fenceTracker{}
	for i := first; i < len(lines); {
		j := i + 1
		for j < len(lines) {
			if !fence.active && isSectionHeading(lines[j]) {
				break
			}
			fence.advance(lines[j])
			j++
		}
		end := j
		if end == len(lines) {
			end = lineCount
		}
		regions = append(regions, SectionRegion{Heading: headingText(lines[i]), Start: i + 1, End: end, Text: strings.Join(lines[i:end], "\n")})
		i = j
	}
	return regions
}

// LocateSectionRegion locates the section region with the given heading text
// (without the `## ` prefix). ok is false when no section has that heading
// or when more than one section has it — duplicated headings fail closed.
func LocateSectionRegion(text, heading string) (SectionRegion, bool) {
	var found SectionRegion
	seen := false
	for _, r := range SectionRegions(text) {
		if r.Heading != heading {
			continue
		}
		if seen {
			return SectionRegion{}, false
		}
		found = r
		seen = true
	}
	if !seen {
		return SectionRegion{}, false
	}
	return found, true
}

// LocateEnclosingSectionRegion resolves a subsection heading (a `###` or
// deeper heading, outside a fence) to the unique `##` section region that
// contains it. ok is false when no subsection has that text, when more than
// one does, or when the match sits in the frontmatter region — the resolver
// never guesses between ambiguous targets, and the caller keeps its
// fail-closed error. It powers declaration normalization: a reviewer that
// cites the subsection it actually read binds to the enclosing `##` region,
// a unique superset of what it read (framework/validation_cache.md
// §Structural Region Dependencies).
func LocateEnclosingSectionRegion(text, heading string) (SectionRegion, bool) {
	lines := strings.Split(text, "\n")
	fence := fenceTracker{}
	match := -1
	count := 0
	for i, line := range lines {
		if fence.active {
			fence.advance(line)
			continue
		}
		if h, ok := subsectionHeadingText(line); ok && h == heading {
			match = i
			count++
		}
		fence.advance(line)
	}
	if count != 1 {
		return SectionRegion{}, false
	}
	for _, r := range SectionRegions(text) {
		if r.Heading == "" {
			continue
		}
		if r.Start <= match+1 && match+1 <= r.End {
			return r, true
		}
	}
	return SectionRegion{}, false
}

// subsectionHeadingText extracts the heading text of a `###` or deeper
// heading line. A malformed deeper heading (no whitespace after the hashes,
// e.g. `###x`) is content, not a heading — the same rule isSectionHeading
// applies at level two.
func subsectionHeadingText(line string) (string, bool) {
	t := strings.TrimSpace(line)
	if !strings.HasPrefix(t, "###") {
		return "", false
	}
	rest := strings.TrimPrefix(t, "###")
	for len(rest) > 0 && rest[0] == '#' {
		rest = rest[1:]
	}
	if rest == "" || (rest[0] != ' ' && rest[0] != '\t') {
		return "", false
	}
	return strings.TrimSpace(rest), true
}

// HasSectionHeading reports whether any section region has the given heading
// text (without the `## ` prefix). Duplicated headings count as present — the
// check is presence, not locatability (LocateSectionRegion is the locatability
// judge and fails closed on duplicates). The empty heading matches the
// frontmatter region. A real `## frontmatter` heading must be detected as
// present even when duplicated, so the reserved spelling cannot silently bind
// to the wrong region.
func HasSectionHeading(text, heading string) bool {
	for _, r := range SectionRegions(text) {
		if r.Heading == heading {
			return true
		}
	}
	return false
}

// IsSectionSplittable reports whether the text carries at least one real `##`
// section heading, i.e. whether section regions can be located at all. A text
// with no `##` heading is a single frontmatter region and cannot be declared
// by section (framework/validation_cache.md §Structural Region Dependencies).
func IsSectionSplittable(text string) bool {
	return len(SectionRegions(text)) >= 2
}

// headingLevel returns the heading level of a heading line (1 for `#` through
// 6 for `######`), or 0 when the line is not a heading: the trimmed line must
// be `#` characters followed by a space or a tab, and markdown has no heading
// deeper than level six.
func headingLevel(line string) int {
	t := strings.TrimSpace(line)
	if !strings.HasPrefix(t, "#") {
		return 0
	}
	n := 0
	for n < len(t) && t[n] == '#' {
		n++
	}
	if n > 6 || n >= len(t) || (t[n] != ' ' && t[n] != '\t') {
		return 0
	}
	return n
}

// narrativeHeadingText extracts the heading text of a heading line at any
// level: every leading `#` character removed, surrounding space trimmed.
func narrativeHeadingText(line string) string {
	return strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "#"))
}

// NarrativeBlock is one addressable narrative block: a heading of level 3 or
// deeper through the line before the next heading of the same or a shallower
// level. A `##` section heading ends every block nested inside it; a deeper
// heading (a `####` inside a `###`) does not. Blocks are located by heading
// text — the format requires heading texts to be unique at every level — so
// moving a block never changes its content identity, while editing it does.
type NarrativeBlock struct {
	Level   int    // the heading's level (3 = `###`, 4 = `####`, …)
	Heading string // the heading text without its `#` prefix
	Start   int    // 1-based line number of the block's first line (the heading)
	End     int    // 1-based line number of the block's last line (inclusive)
	Text    string // the block content, heading line included
}

// NarrativeBlocks lists every level-3-or-deeper heading block of the given
// normalized text in document order, nested blocks included (a `####` inside
// a `###` is listed as its own block, and its parent lists the same lines as
// its own tail). Fenced code blocks are content: a heading-like line inside a
// fence neither starts nor ends a block.
func NarrativeBlocks(text string) []NarrativeBlock {
	lines := strings.Split(text, "\n")
	if n := len(lines); n > 0 && lines[n-1] == "" {
		lines = lines[:n]
	}
	var blocks []NarrativeBlock
	fence := fenceTracker{}
	for i := 0; i < len(lines); {
		line := lines[i]
		if fence.active {
			fence.advance(line)
			i++
			continue
		}
		level := headingLevel(line)
		if level < 3 {
			fence.advance(line)
			i++
			continue
		}
		inner := fenceTracker{}
		j := i + 1
		for j < len(lines) {
			l2 := lines[j]
			if inner.active {
				inner.advance(l2)
				j++
				continue
			}
			if h := headingLevel(l2); h > 0 && h <= level {
				break
			}
			inner.advance(l2)
			j++
		}
		end := j
		for end-1 > i && strings.TrimSpace(lines[end-1]) == "" {
			end--
		}
		blocks = append(blocks, NarrativeBlock{
			Level:   level,
			Heading: narrativeHeadingText(line),
			Start:   i + 1,
			End:     end,
			Text:    strings.Join(lines[i:end], "\n"),
		})
		// Keep scanning inside the block: a deeper heading is an addressable
		// block of its own.
		i++
	}
	return blocks
}

// LocateNarrativeBlock locates the level-3-or-deeper block with the given
// heading text. ok is false when no block has that heading or when more than
// one does — the format requires heading texts to be unique at every level, so
// a duplicate is a structural defect and the locator fails closed.
func LocateNarrativeBlock(text, heading string) (NarrativeBlock, bool) {
	var found NarrativeBlock
	seen := false
	for _, b := range NarrativeBlocks(text) {
		if b.Heading != heading {
			continue
		}
		if seen {
			return NarrativeBlock{}, false
		}
		found = b
		seen = true
	}
	if !seen {
		return NarrativeBlock{}, false
	}
	return found, true
}

// PromiseRegions lists every promise entry region of the `## Promises` section
// in document order. A promise region is the promise's `- id:` line through
// the line before the next promise's `- id:` line (or the end of the section),
// with trailing blank lines excluded — the same shape an acceptance item
// region has. Regions are located by id, not by position, so reordering
// promises preserves every region's content identity.
func PromiseRegions(text string) []AcceptanceItemRegion {
	section, ok := LocateSectionRegion(text, "Promises")
	if !ok {
		return nil
	}
	lines := strings.Split(section.Text, "\n")
	if n := len(lines); n > 0 && lines[n-1] == "" {
		lines = lines[:n]
	}
	var boundaries []int
	fence := fenceTracker{}
	for i, line := range lines {
		if fence.active {
			fence.advance(line)
			continue
		}
		if _, isID := acceptanceItemID(line); isID {
			boundaries = append(boundaries, i)
		}
		fence.advance(line)
	}
	var regions []AcceptanceItemRegion
	for i, start := range boundaries {
		end := len(lines)
		if i+1 < len(boundaries) {
			end = boundaries[i+1]
		}
		for end-1 > start && strings.TrimSpace(lines[end-1]) == "" {
			end--
		}
		id, _ := acceptanceItemID(lines[start])
		regions = append(regions, AcceptanceItemRegion{
			ID:    id,
			Start: section.Start + start,
			End:   section.Start + end,
			Text:  strings.Join(lines[start:end], "\n"),
		})
	}
	return regions
}

// LocatePromiseRegion locates the promise entry region with the given id.
// ok is false when no promise has that id or when more than one does — every
// failure mode fails closed.
func LocatePromiseRegion(text, id string) (AcceptanceItemRegion, bool) {
	var found AcceptanceItemRegion
	seen := false
	for _, r := range PromiseRegions(text) {
		if r.ID != id {
			continue
		}
		if seen {
			return AcceptanceItemRegion{}, false
		}
		found = r
		seen = true
	}
	if !seen {
		return AcceptanceItemRegion{}, false
	}
	return found, true
}

// SpecAnchorDep resolves one design report's declared spec anchor to the
// region dependency string that pins it. A promise id pins that promise's
// entry region; a `##` heading text pins the section region; a deeper heading
// text pins its narrative block. ok is false when the anchor resolves to
// nothing — the caller rejects the report instead of under-pinning the
// judgment.
func SpecAnchorDep(text, anchor string) (string, bool) {
	if region, ok := LocatePromiseRegion(text, anchor); ok {
		return "region:promise:" + anchor + ":" + RegionCID(region.Text), true
	}
	if region, ok := LocateSectionRegion(text, anchor); ok {
		return "region:section:" + anchor + ":" + RegionCID(region.Text), true
	}
	if block, ok := LocateNarrativeBlock(text, anchor); ok {
		return "region:subsection:" + anchor + ":" + RegionCID(block.Text), true
	}
	return "", false
}

// ClauseBasisDep resolves one Check 8 clause report's declared unit-spec
// basis anchor to the dependency pin that records it. `whole-unit` pins the
// complete normalized unit spec (an explicit whole-spec dependency); `item:`
// names an acceptance item region; `promise:` names a promise entry; every
// other anchor uses the spec-anchor vocabulary (a promise id, a `##` section
// heading, or a `###`/deeper narrative block heading). ok is false when the
// anchor resolves to no unique unit-spec region.
func ClauseBasisDep(text, anchor string) (string, bool) {
	anchor = strings.TrimSpace(anchor)
	switch {
	case anchor == "whole-unit":
		return "region:unit:" + RegionCID(text), true
	case strings.HasPrefix(anchor, "item:"):
		id := strings.TrimSpace(strings.TrimPrefix(anchor, "item:"))
		if id == "" {
			return "", false
		}
		region, ok := LocateAcceptanceItemRegion(text, id)
		if !ok {
			return "", false
		}
		return "region:acceptance_item:" + id + ":" + RegionCID(region.Text), true
	case strings.HasPrefix(anchor, "promise:"):
		id := strings.TrimSpace(strings.TrimPrefix(anchor, "promise:"))
		if id == "" {
			return "", false
		}
		region, ok := LocatePromiseRegion(text, id)
		if !ok {
			return "", false
		}
		return "region:promise:" + id + ":" + RegionCID(region.Text), true
	}
	return SpecAnchorDep(text, anchor)
}

// ClauseBasisUsable reports whether a recorded clause basis is a non-empty
// list of well-formed, known region dependency pins. It checks record shape
// only: a well-formed pin whose region changed or no longer resolves is a
// changed dependency, not an unusable record. Missing or malformed basis
// records fail closed in the planner.
func ClauseBasisUsable(basis []string) bool {
	if len(basis) == 0 {
		return false
	}
	for _, dep := range basis {
		if !regionDepUsable(dep) {
			return false
		}
	}
	return true
}

func regionDepUsable(dep string) bool {
	rest, ok := strings.CutPrefix(dep, "region:")
	if !ok {
		return false
	}
	name, payload, ok := strings.Cut(rest, ":")
	if !ok || payload == "" {
		return false
	}
	switch name {
	case "unit", "acceptance_items":
		return validRegionCID(payload)
	case "acceptance_item", "section", "subsection", "promise":
		idx := strings.LastIndex(payload, ":sha256:")
		if idx <= 0 {
			return false
		}
		return validRegionCID(payload[idx+1:])
	}
	return false
}

func validRegionCID(cid string) bool {
	hexPart, ok := strings.CutPrefix(cid, "sha256:")
	if !ok || len(hexPart) != 64 {
		return false
	}
	_, err := hex.DecodeString(hexPart)
	return err == nil
}

// NarrativeSourceDep resolves a promise or acceptance-item source anchor to
// the region dependency string that pins the narrative block it projects. A
// source anchor is a `###` or deeper heading inside `## Design Narrative`; a
// `##` section, a promise id, or a heading outside the Design Narrative does
// not resolve. Keeping this resolver separate from SpecAnchorDep lets source
// declarations stay narrower than a design report's basis pins: a source
// names the block a contract projects, not any block a reviewer happened to
// read for context.
func NarrativeSourceDep(text, anchor string) (string, bool) {
	block, ok := narrativeSourceBlock(text, anchor)
	if !ok {
		return "", false
	}
	return "region:subsection:" + anchor + ":" + RegionCID(block.Text), true
}

// NarrativeSourceCID returns the content identity of the Design Narrative
// block a source anchor names. It uses the same resolution rule as
// NarrativeSourceDep: a `###` or deeper heading inside `## Design Narrative`.
func NarrativeSourceCID(text, anchor string) (string, bool) {
	block, ok := narrativeSourceBlock(text, anchor)
	if !ok {
		return "", false
	}
	return RegionCID(block.Text), true
}

func narrativeSourceBlock(text, anchor string) (NarrativeBlock, bool) {
	block, ok := LocateNarrativeBlock(text, anchor)
	if !ok {
		return NarrativeBlock{}, false
	}
	section, ok := LocateEnclosingSectionRegion(text, anchor)
	if !ok || section.Heading != "Design Narrative" {
		return NarrativeBlock{}, false
	}
	return block, true
}

// DuplicateHeadings returns the heading texts that appear more than once in
// the given normalized text — at any heading level, outside fenced code
// blocks, in first-appearance order. Design records pin narrative blocks by
// heading text and promise entries by id, so a duplicated heading text cannot
// be located unambiguously (framework/spec_writing_guide.md §13).
func DuplicateHeadings(text string) []string {
	lines := strings.Split(text, "\n")
	fence := fenceTracker{}
	seen := map[string]int{}
	var order []string
	for _, line := range lines {
		if fence.active {
			fence.advance(line)
			continue
		}
		if level := headingLevel(line); level > 0 {
			h := narrativeHeadingText(line)
			if seen[h] == 0 {
				order = append(order, h)
			}
			seen[h]++
		}
		fence.advance(line)
	}
	var dups []string
	for _, h := range order {
		if seen[h] > 1 {
			dups = append(dups, h)
		}
	}
	return dups
}

// NarrativeStrayProseLines returns the 1-based line numbers of the non-blank
// content lines that sit directly inside the `## Design Narrative` section but
// outside every level-3-or-deeper block — prose no design-block anchor can
// address. ok is false when the section is absent; another check reports a
// missing section.
func NarrativeStrayProseLines(text string) (lines []int, ok bool) {
	section, ok := LocateSectionRegion(text, "Design Narrative")
	if !ok {
		return nil, false
	}
	body := strings.Split(section.Text, "\n")
	if n := len(body); n > 0 && body[n-1] == "" {
		body = body[:n]
	}
	fence := fenceTracker{}
	level := 0
	// body[0] is the section's own `## Design Narrative` heading; the scan
	// starts after it so the section heading itself is not a boundary.
	for i := 1; i < len(body); i++ {
		line := body[i]
		if fence.active {
			fence.advance(line)
			continue
		}
		if h := headingLevel(line); h > 0 {
			if h <= 2 {
				break
			}
			level = h
			fence.advance(line)
			continue
		}
		if level == 0 && strings.TrimSpace(line) != "" {
			lines = append(lines, section.Start+i)
		}
		fence.advance(line)
	}
	return lines, true
}

// ListMissingDeps reports which declared dependencies no longer hold for the
// given normalized text. Chunk CIDs are matched against the text's current
// content-defined chunk set; structural region dependencies
// (`region:acceptance_items:<cid>` whole set, `region:acceptance_item:<id>:<cid>`
// one item, `region:promise:<id>:<cid>` one promise) and section region
// dependencies (`region:section:<heading>:<cid>` a `##` section,
// `region:subsection:<heading>:<cid>` a level-3-or-deeper narrative block) are
// re-located by structure and compared by content identity. An unknown region
// type fails closed (reported missing). Missing dependencies are returned in
// declaration order.
func ListMissingDeps(text string, deps []string) []string {
	fc := ChunkText(text)
	present := make(map[string]bool, len(fc.Chunks))
	for _, c := range fc.Chunks {
		present[stripCIDPrefix(c.CID)] = true
	}
	var missing []string
	for _, dep := range deps {
		if strings.HasPrefix(dep, "region:") {
			rest := strings.TrimPrefix(dep, "region:")
			name, payload, found := strings.Cut(rest, ":")
			if !found {
				missing = append(missing, dep)
				continue
			}
			switch name {
			case "acceptance_items":
				cid, err := AcceptanceItemSetCID(text)
				if err != nil || stripCIDPrefix(payload) != stripCIDPrefix(cid) {
					missing = append(missing, dep)
				}
			case "unit":
				if stripCIDPrefix(payload) != stripCIDPrefix(RegionCID(text)) {
					missing = append(missing, dep)
				}
			case "acceptance_item":
				idx := strings.LastIndex(payload, ":sha256:")
				if idx < 0 {
					missing = append(missing, dep)
					continue
				}
				id, cid := payload[:idx], payload[idx+1:]
				region, ok := LocateAcceptanceItemRegion(text, id)
				if !ok || stripCIDPrefix(cid) != stripCIDPrefix(RegionCID(region.Text)) {
					missing = append(missing, dep)
				}
			case "section":
				idx := strings.LastIndex(payload, ":sha256:")
				if idx < 0 {
					missing = append(missing, dep)
					continue
				}
				heading, cid := payload[:idx], payload[idx+1:]
				region, ok := LocateSectionRegion(text, heading)
				if !ok || stripCIDPrefix(cid) != stripCIDPrefix(RegionCID(region.Text)) {
					missing = append(missing, dep)
				}
			case "subsection":
				idx := strings.LastIndex(payload, ":sha256:")
				if idx < 0 {
					missing = append(missing, dep)
					continue
				}
				heading, cid := payload[:idx], payload[idx+1:]
				block, ok := LocateNarrativeBlock(text, heading)
				if !ok || stripCIDPrefix(cid) != stripCIDPrefix(RegionCID(block.Text)) {
					missing = append(missing, dep)
				}
			case "promise":
				idx := strings.LastIndex(payload, ":sha256:")
				if idx < 0 {
					missing = append(missing, dep)
					continue
				}
				id, cid := payload[:idx], payload[idx+1:]
				region, ok := LocatePromiseRegion(text, id)
				if !ok || stripCIDPrefix(cid) != stripCIDPrefix(RegionCID(region.Text)) {
					missing = append(missing, dep)
				}
			case "code_symbol":
				idx := strings.LastIndex(payload, ":sha256:")
				if idx < 0 {
					missing = append(missing, dep)
					continue
				}
				symbol, cid := payload[:idx], payload[idx+1:]
				got, ok := CodeSymbolDep(text, symbol)
				if !ok || stripCIDPrefix(cid) != stripCIDPrefix(strings.TrimPrefix(got, "region:code_symbol:"+symbol+":")) {
					missing = append(missing, dep)
				}
			case "code_structure":
				got, ok := CodeStructureDep(text)
				if !ok || stripCIDPrefix(payload) != stripCIDPrefix(strings.TrimPrefix(got, "region:code_structure:")) {
					missing = append(missing, dep)
				}
			default:
				missing = append(missing, dep)
			}
			continue
		}
		if !present[stripCIDPrefix(dep)] {
			missing = append(missing, dep)
		}
	}
	return missing
}

// DepsPresent reports whether every declared dependency still holds for the
// given normalized text. Chunk CIDs are matched against the text's current
// content-defined chunk set; structural region dependencies
// (`region:<type>:<cid>` / `region:acceptance_item:<id>:<cid>` /
// `region:promise:<id>:<cid>`) are re-located by structure and compared by
// content identity, so edits outside the region do not invalidate them. An
// unknown region type fails closed. An empty deps list reports true.
func DepsPresent(text string, deps []string) bool {
	return len(ListMissingDeps(text, deps)) == 0
}

// stripCIDPrefix removes any algorithm prefix (e.g. "sha256:") from a stored
// or computed CID so it compares on the value alone.
func stripCIDPrefix(cid string) string {
	if idx := strings.LastIndex(cid, ":"); idx >= 0 {
		return cid[idx+1:]
	}
	return cid
}
