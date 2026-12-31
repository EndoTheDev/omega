package loop

// A fake tool's 3,000-line result, driven through the loop: under the token limit the chat
// keeps the head and the tail of it, each inside half the character bound.

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/agent"
)

// TestToolResultKeepsTheHeadAndTheTailOfThreeThousandLines: a listing's two facts are its
// first rows and its last rows. The cut keeps both, one half of the bound each, and the
// note says what was kept and what was dropped.
func TestToolResultKeepsTheHeadAndTheTailOfThreeThousandLines(t *testing.T) {
	var b strings.Builder
	for i := 1; i <= 3000; i++ {
		fmt.Fprintf(&b, "row %d: a line the tool listed\n", i)
	}
	output := b.String()
	ctx := agent.WithToolResultTokens(context.Background(), 4000) // the default token limit

	const bound = 2000
	got := runOneToolResult(t, ctx, output, bound)

	head, tail := splitCut(t, got.Content)
	if len(head) > bound/2 {
		t.Errorf("head = %d bytes, want at most half the %d bound", len(head), bound)
	}
	if len(tail) > bound-bound/2 {
		t.Errorf("tail = %d bytes, want at most half the %d bound", len(tail), bound)
	}
	if !strings.HasPrefix(output, head) {
		t.Errorf("the head is not the result's own start: %q", head)
	}
	if !strings.HasSuffix(output, tail) {
		t.Errorf("the tail is not the result's own end: %q", tail)
	}
	if !strings.Contains(head, "row 1:") {
		t.Errorf("head = %q, want the result's first row", head)
	}
	if !strings.Contains(tail, "row 3000:") {
		t.Errorf("tail = %q, want the result's last row", tail)
	}
	for _, want := range []string{
		fmt.Sprintf("kept the first %d bytes", len(head)),
		fmt.Sprintf("the last %d bytes", len(tail)),
		fmt.Sprintf("of %d", len(output)),
		"the middle was dropped",
	} {
		if !strings.Contains(got.Content, want) {
			t.Errorf("result = %q, want the note to contain %q", got.Content, want)
		}
	}
	if got.IsError {
		t.Error("a cut result is not an error")
	}
}
