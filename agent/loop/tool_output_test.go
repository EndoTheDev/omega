package loop

// The tool-output bound's self-check: it keeps the head and the tail.

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

// TestTruncateToolOutputNoteNamesKeptAndTotal: the note must carry BOTH kept counts and
// the real total so the model can size the loss, and each kept end must be exactly the
// bytes the note claims.
func TestTruncateToolOutputNoteNamesKeptAndTotal(t *testing.T) {
	content := strings.Repeat("a", 100)
	got := truncateToolOutput(content, 10)
	head, tail := splitCut(t, got)
	if head != "aaaaa" {
		t.Fatalf("head = %q, want the first 5 bytes", head)
	}
	if tail != "aaaaa" {
		t.Fatalf("tail = %q, want the last 5 bytes", tail)
	}
	if want := "kept the first 5 bytes and the last 5 bytes of 100"; !strings.Contains(got, want) {
		t.Errorf("note = %q, want it to contain %q", got, want)
	}
	if !strings.Contains(got, "the middle was dropped") {
		t.Errorf("note = %q, want it to say the middle was dropped", got)
	}
}

// TestTruncateToolOutputKeepsBothEnds: each side takes at most half the bound, and the
// two ends together never exceed it.
func TestTruncateToolOutputKeepsBothEnds(t *testing.T) {
	// 3000 numbered lines: the first and the last line are the two facts a listing gives.
	var b strings.Builder
	for i := 1; i <= 3000; i++ {
		fmt.Fprintf(&b, "line %d: a file the tool touched\n", i)
	}
	content := b.String()
	const max = 2000
	got := truncateToolOutput(content, max)
	head, tail := splitCut(t, got)
	if len(head) > max/2 || len(tail) > max-max/2 {
		t.Fatalf("kept %d head and %d tail bytes under a %d bound", len(head), len(tail), max)
	}
	if len(head)+len(tail) > max {
		t.Fatalf("kept payload = %d bytes, want at most %d", len(head)+len(tail), max)
	}
	if !strings.HasPrefix(content, head) {
		t.Errorf("the head is not the result's own start: %q", head)
	}
	if !strings.HasSuffix(content, tail) {
		t.Errorf("the tail is not the result's own end: %q", tail)
	}
	if !strings.Contains(head, "line 1:") {
		t.Errorf("head = %q, want the result's first line", head)
	}
	if !strings.Contains(tail, "line 3000:") {
		t.Errorf("tail = %q, want the result's last line", tail)
	}
	if want := fmt.Sprintf("of %d", len(content)); !strings.Contains(got, want) {
		t.Errorf("note = %q, want it to name the total %d", got, len(content))
	}
}

// TestTruncateToolOutputShortContentUntouched: a payload inside the bound rides
// byte-identical - the bound never rewrites a small result.
func TestTruncateToolOutputShortContentUntouched(t *testing.T) {
	for _, max := range []int{0, -1, 10, 1000} {
		if got := truncateToolOutput("short", max); got != "short" {
			t.Errorf("max=%d rewrote a short payload: %q", max, got)
		}
	}
}

// TestTruncateToolOutputRuneBoundary: both cuts land on a rune start instead of splitting
// one. A byte cut in a path reaches the provider as U+FFFD in the middle of a filename.
func TestTruncateToolOutputRuneBoundary(t *testing.T) {
	// Each "→" is 3 bytes: cutting at any byte that is not a rune start must step back.
	content := strings.Repeat("→", 40) // 120 bytes
	for max := 1; max < 60; max++ {
		got := truncateToolOutput(content, max)
		head, tail := splitCut(t, got)
		for _, end := range []struct {
			name string
			body string
		}{{"head", head}, {"tail", tail}} {
			if !utf8.ValidString(end.body) {
				t.Fatalf("max=%d produced an invalid UTF-8 %s: %q", max, end.name, end.body)
			}
			if len(end.body)%3 != 0 {
				t.Fatalf("max=%d kept a partial rune in the %s (%d bytes)", max, end.name, len(end.body))
			}
		}
		if len(head)+len(tail) > max {
			t.Fatalf("max=%d kept %d bytes, want at most %d", max, len(head)+len(tail), max)
		}
	}
}

// TestLineCount: the count the pointer publishes is the file's own line count, with a
// last line that carries no newline of its own still counted.
func TestLineCount(t *testing.T) {
	for _, tt := range []struct {
		name string
		text string
		want int
	}{
		{"empty", "", 0},
		{"one line, no newline", "a", 1},
		{"one line, closed", "a\n", 1},
		{"two lines, no newline", "a\nb", 2},
		{"two lines, closed", "a\nb\n", 2},
		{"a blank line counts", "a\n\nb", 3},
	} {
		if got := lineCount(tt.text); got != tt.want {
			t.Errorf("%s: lineCount = %d, want %d", tt.name, got, tt.want)
		}
	}
}

// splitCut splits a cut result into its kept head and its kept tail around the note.
func splitCut(t *testing.T, got string) (string, string) {
	t.Helper()
	at := strings.Index(got, "\n... [truncated:")
	if at < 0 {
		t.Fatalf("no cut note in %q", got)
	}
	end := strings.Index(got[at:], "]")
	if end < 0 {
		t.Fatalf("the cut note never closes in %q", got)
	}
	return got[:at], got[at+end+1:]
}
