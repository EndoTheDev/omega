package loop

import "strings"

// The live repetition guard. It watches the answer text only: thinking is the model's
// own scratch space and repeats there on purpose. A model that loops on the answer
// fills the session with the same block until someone stops it, and the stored bytes
// replay on every later turn, so the loop ends the run instead and the cut text stays
// the answer.
//
// The detector is a tail run: the last lines of the window are compared back from the
// end as repeats of one block, line against line. A line matches its twin when the two
// are equal after digit folding (a counter: "attempt 3") or when they differ in one
// small region (a corrupted rebuild). The run fires when it is long enough and covers
// most of the window, so a legal answer keeps its tables and its one real repeat.
const (
	// guardWindow is the span of the answer the guard keeps and examines.
	// guardWindow is the span of the answer the guard keeps, and guardTailSpan the part
	// of it the run must cover: a loop that starts late in a long answer is still a loop.
	guardWindow   = 64 * 1024
	guardTailSpan = 16 * 1024
	// guardCadence is the growth between two examinations.
	guardCadence = 1024
	// guardMinRepeat is the repeats one block needs; guardLongRepeat lowers it for a
	// block that is itself long, since a few copies of a long block already fill the tail.
	// A legal answer whose last lines share every word but their numbers (a log, a
	// numbered list) folds to one block too; the floor keeps a short list whole.
	guardMinRepeat  = 12
	guardLongRepeat = 4
	guardLongBlock  = 512
	// guardMinCover is the share of the tail the run must cover.
	guardMinCover = 0.6
	// guardMinBlock is the shortest block, after folding, that counts as content, and
	// guardMinLetters is the share of it that must be letters: a row of a number table
	// folds to one block too, and it is an answer, not a loop.
	guardMinBlock   = 16
	guardMinLetters = 0.5
	// guardMaxPeriod is the longest block, in units, the guard looks for, and
	// guardMinLines the lines a text needs before its units are lines rather than
	// sentences.
	guardMaxPeriod = 48
	guardMinLines  = 4
	// guardMinFuzzy is the shortest pair that may match on one small difference.
	guardMinFuzzy = 12
)

// repetitionGuard watches one stream of answer text.
type repetitionGuard struct {
	buf      strings.Builder
	checked  int
	fedBytes int
}

// repetitionCut is a hit: the offset into the whole answer where the second block of
// the repeated run starts. The first block stays: it was the model's statement.
type repetitionCut struct {
	cutAt int
}

// newRepetitionGuard returns an armed guard.
func newRepetitionGuard() *repetitionGuard { return &repetitionGuard{} }

// feed hands the guard one chunk of answer text and reports a hit. It examines the
// window on a cadence: a loop is caught within one cadence of its start, and the
// examination at the end of the stream (finish) is the one a last short stretch needs.
func (g *repetitionGuard) feed(text string) (repetitionCut, bool) {
	if g == nil || text == "" {
		return repetitionCut{}, false
	}
	g.buf.WriteString(text)
	g.fedBytes += len(text)
	if g.buf.Len()-g.checked < guardCadence {
		return repetitionCut{}, false
	}
	return g.examine()
}

// finish examines what the stream left under the cadence. The answer is whole at this
// point, so a last hit ends the run the same way; a second call changes nothing.
func (g *repetitionGuard) finish() (repetitionCut, bool) {
	if g == nil || g.buf.Len() <= g.checked {
		return repetitionCut{}, false
	}
	return g.examine()
}

// examine trims the window and runs the detector on it.
func (g *repetitionGuard) examine() (repetitionCut, bool) {
	if g.buf.Len() > guardWindow {
		g.trim()
	}
	g.checked = g.buf.Len()
	// The window holds bytes of a UTF-8 answer. A cut offset lands on a unit start,
	// a boundary the text itself set, so a rune is never split.
	start, ok := runStart(g.buf.String())
	if !ok {
		return repetitionCut{}, false
	}
	return repetitionCut{cutAt: g.fedBytes - g.buf.Len() + start}, true
}

// trim keeps the last guardWindow bytes of the window and drops the head up to the
// first unit start inside it: a window that begins mid-line shifts every unit, and a
// shifted grid finds no run. A line start is the boundary; a window with no line
// break is one paragraph, and its sentence ends (a mark and a space) are its units.
func (g *repetitionGuard) trim() {
	all := g.buf.String()
	head := len(all) - guardWindow
	if nl := strings.IndexByte(all[head:], '\n'); nl >= 0 {
		head += nl + 1
	} else if sp := strings.IndexByte(all[head:], ' '); sp >= 0 {
		head += sp + 1
	}
	g.buf.Reset()
	g.buf.WriteString(all[head:])
}

// splitUnits cuts text into its comparison units, each with the byte offset of its
// start: lines, or sentences when the text carries too few lines (prose that loops
// inside one paragraph). The empty piece a trailing newline leaves is dropped: it is
// the last unit's separator, not a unit.
func splitUnits(text string) ([]string, []int) {
	lines, starts := trimBlank(cutEvery(text, "\n"))
	if len(lines) >= guardMinLines {
		return lines, starts
	}
	sentences, sentStarts := trimBlank(sentences(text))
	if len(sentences) >= guardMinLines {
		return sentences, sentStarts
	}
	return lines, starts
}

// trimBlank drops the blank units at both ends of a split: a separator the text
// ends with leaves a unit that folds to nothing, and it shifts the block grid.
func trimBlank(units []string, starts []int) ([]string, []int) {
	for len(units) > 0 && strings.TrimSpace(units[0]) == "" {
		units, starts = units[1:], starts[1:]
	}
	for len(units) > 0 && strings.TrimSpace(units[len(units)-1]) == "" {
		units, starts = units[:len(units)-1], starts[:len(starts)-1]
	}
	return units, starts
}

// cutEvery splits text after each separator and drops the empty piece a trailing
// separator leaves. The offsets are the start of each unit.
func cutEvery(text, sep string) ([]string, []int) {
	parts := strings.Split(text, sep)
	if len(parts) > 1 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	units := make([]string, len(parts))
	starts := make([]int, len(parts))
	at := 0
	for i, part := range parts {
		units[i] = part
		starts[i] = at
		at += len(part) + len(sep)
	}
	return units, starts
}

// sentences cuts prose after each sentence end that a space follows. The end mark
// stays with its sentence.
func sentences(text string) ([]string, []int) {
	units := make([]string, 0, 32)
	starts := make([]int, 0, 32)
	start := 0
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c != '.' && c != '!' && c != '?' {
			continue
		}
		if i+1 < len(text) && (text[i+1] == ' ' || text[i+1] == '\n') {
			units = append(units, text[start:i+1])
			starts = append(starts, start)
			start = i + 1
		}
	}
	units = append(units, text[start:])
	starts = append(starts, start)
	return units, starts
}

// runStart finds the block run that covers the most of the window and returns the
// byte offset of its second block. A block of period p matches when each of its
// units matches the unit p places on. The shorter block wins a tie: a run of a
// two-line block is also a run of its four-line double, and the two-line block is the
// loop's own unit.
func runStart(window string) (int, bool) {
	units, starts := splitUnits(window)
	n := len(units)
	folded := make([]string, n)
	for i, u := range units {
		folded[i] = foldDigits(u)
	}
	bestStart, bestCover, bestPeriod := -1, 0, 0
	run := 0
	for p := 1; p <= min(guardMaxPeriod, n/guardLongRepeat); p++ {
		if !blockCounts(folded, n-p, p) {
			continue
		}
		// The last block starts at n-p; each step back compares it with the block one
		// place earlier, which exists only while its own start stays in the window.
		r := 1
		for start := n - 2*p; start >= 0 && blockMatches(folded, start, p); start -= p {
			r++
		}
		// One block is a statement, not a run: the candidate needs the count that fires.
		if r < guardLongRepeat {
			continue
		}
		if cover := r * p; cover > bestCover {
			bestStart, bestCover, bestPeriod = starts[n-(r-1)*p], cover, p
			run = r
		}
	}
	if bestStart < 0 || !runFires(run, units, n, bestPeriod) {
		return 0, false
	}
	// The run must cover most of the tail: the last guardTailSpan bytes of the window,
	// or the whole window when the answer is shorter. A loop that just started under a
	// long answer waits until it fills that tail; the span is measured from where the
	// first block starts, since a counter makes its units differ in length.
	runFrom := starts[n-run*bestPeriod]
	tail := min(len(window), guardTailSpan)
	if float64(len(window)-runFrom) < guardMinCover*float64(tail) {
		return 0, false
	}
	return bestStart, true
}

// runFires is the repeat law: many repeats of a short block, or fewer of a long one.
// period is the block in units; its bytes are summed over the last block's units.
func runFires(run int, units []string, n, period int) bool {
	if run >= guardMinRepeat {
		return true
	}
	if run < guardLongRepeat {
		return false
	}
	block := 0
	for i := n - period; i < n; i++ {
		block += len(units[i]) + 1
	}
	return block >= guardLongBlock
}

// blockCounts reports whether the p units ending at end are a block worth counting:
// long enough after folding, and at least half of it letters.
func blockCounts(folded []string, end, p int) bool {
	chars, letters := 0, 0
	for i := end; i < end+p; i++ {
		chars += len(folded[i])
		for j := 0; j < len(folded[i]); j++ {
			c := folded[i][j]
			if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
				letters++
			}
		}
	}
	if chars < guardMinBlock {
		return false
	}
	return float64(letters) >= guardMinLetters*float64(chars)
}

// blockMatches reports whether the p units at start match the last p units.
func blockMatches(folded []string, start, p int) bool {
	n := len(folded)
	for i := 0; i < p; i++ {
		if !unitMatch(folded[start+i], folded[n-p+i]) {
			return false
		}
	}
	return true
}

// unitMatch compares two folded units: equal, or one small difference.
func unitMatch(a, b string) bool {
	if a == b {
		return true
	}
	if len(a) < guardMinFuzzy || len(b) < guardMinFuzzy {
		return false
	}
	prefix := 0
	for prefix < len(a) && prefix < len(b) && a[prefix] == b[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(a)-prefix && suffix < len(b)-prefix && a[len(a)-1-suffix] == b[len(b)-1-suffix] {
		suffix++
	}
	longer := max(len(a), len(b))
	return prefix+suffix >= longer*9/10
}

// foldDigits replaces every run of digits with one mark, so a counter reads as the
// same word, and trims the unit's outer whitespace.
func foldDigits(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	digits := false
	for i := 0; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' {
			if !digits {
				b.WriteByte('#')
			}
			digits = true
			continue
		}
		digits = false
		b.WriteByte(s[i])
	}
	return b.String()
}
