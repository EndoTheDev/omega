package loop

// The spill pointer's self-check: it names the file, its size, its line count and the step
// after it.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/agent"
)

// TestToolResultPointerNamesTheLineCountAndTheNextStep: a spilled result's pointer is all
// the model sees, so it must say how many lines the file holds and what to do next - read
// the part it needs by line, and never run the same call again. A pointer that only named
// a path and a size was answered by the model running the same call, which spilled again.
func TestToolResultPointerNamesTheLineCountAndTheNextStep(t *testing.T) {
	dir := t.TempDir()
	var b strings.Builder
	for i := 1; i <= 400; i++ {
		fmt.Fprintf(&b, "row %d: a line of the tool's own output\n", i)
	}
	output := b.String()
	ctx := agent.WithSessionID(context.Background(), "chat-1")
	ctx = agent.WithChatFilesDir(ctx, dir)
	ctx = agent.WithToolResultTokens(ctx, 10) // 10 estimated tokens = 40 chars

	got := runOneToolResult(t, ctx, output, 0)

	if strings.Contains(got.Content, "row 1:") {
		t.Fatalf("a line of the result reached the chat: %q", got.Content)
	}
	for _, want := range []string{
		filepath.Join(dir, "result-1.txt"),
		fmt.Sprintf("%d bytes", len(output)),
		"400 lines",
		"files.read",
		"offset",
		"do not run the same call again",
	} {
		if !strings.Contains(got.Content, want) {
			t.Errorf("pointer = %q, want it to contain %q", got.Content, want)
		}
	}
	saved, err := os.ReadFile(filepath.Join(dir, "result-1.txt"))
	if err != nil {
		t.Fatalf("read the result file: %v", err)
	}
	if string(saved) != output {
		t.Errorf("result file holds %d bytes, want the full %d", len(saved), len(output))
	}
}

// TestToolResultPointerSaysOneLine: a one-line result reads as "1 line", never "1 lines".
func TestToolResultPointerSaysOneLine(t *testing.T) {
	got := toolResultPointer("/tmp/result-1.txt", 40, 1)
	if !strings.Contains(got, "1 line)") {
		t.Fatalf("pointer = %q, want the singular count", got)
	}
}
