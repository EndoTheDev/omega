package loop

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// truncateToolOutput keeps the head and the tail of an oversized tool result and says so
// in one note. Both ends carry what the model asks for: a listing names its paths at the
// top and its totals at the bottom, and a log carries the command first and the failure
// last. Each side takes at most half of max, so the kept payload never exceeds the bound,
// and the note names both kept counts and the real total - the model has no other way to
// tell a 36-byte tail from a 36 KB one.
//
// Both cuts land on a line end when a whole line fills the window, and on a rune start
// otherwise: a byte cut through a multi-byte rune reaches the model as a replacement
// character in the middle of a filename.
func truncateToolOutput(content string, max int) string {
	if max <= 0 || len(content) <= max {
		return content
	}
	headBudget := max / 2
	tailBudget := max - headBudget
	head := content[:cutHead(content, headBudget)]
	tail := content[cutTail(content, tailBudget):]
	return fmt.Sprintf("%s\n... [truncated: kept the first %d bytes and the last %d bytes of %d - the middle was dropped]%s",
		head, len(head), len(tail), len(content), tail)
}

// cutHead is the byte index the kept head ends at: the longest whole-line prefix that
// fills at least half the window, else the window backed off to a rune start. Half the
// window is the floor, so one long line cannot shrink the head to a few bytes.
func cutHead(content string, budget int) int {
	if nl := strings.LastIndexByte(content[:budget], '\n'); nl >= 0 && nl+1 >= budget/2 {
		return nl + 1
	}
	return runeFloor(content, budget)
}

// cutTail is the byte index the kept tail starts at: the first line start that leaves at
// least half the window of tail, else the window advanced to a rune start.
func cutTail(content string, budget int) int {
	start := len(content) - budget
	if nl := strings.IndexByte(content[start:], '\n'); nl >= 0 && budget-(nl+1) >= budget/2 {
		return start + nl + 1
	}
	return runeCeil(content, start)
}

// runeFloor backs a byte index off to the start of the rune it falls inside.
func runeFloor(content string, at int) int {
	for at > 0 && !utf8.RuneStart(content[at]) {
		at--
	}
	return at
}

// runeCeil advances a byte index to the next rune start, or to the end of the text.
func runeCeil(content string, at int) int {
	for at < len(content) && !utf8.RuneStart(content[at]) {
		at++
	}
	return at
}

// lineCount is how many lines a text holds: every newline opens a line, and a last line
// with no newline of its own still counts.
func lineCount(text string) int {
	if text == "" {
		return 0
	}
	n := strings.Count(text, "\n")
	if !strings.HasSuffix(text, "\n") {
		n++
	}
	return n
}
