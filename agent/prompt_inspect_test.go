package agent

import (
	"context"
	"testing"
)

// TestSystemPromptSnapshotRoundTrip pins the snapshot contract: the exact string a run
// records is the exact string a tool reads back, unterminated and unaltered.
func TestSystemPromptSnapshotRoundTrip(t *testing.T) {
	prompt := "You are an AI coding agent.\n\n## Guidelines\n- be terse\n\nbe terse\n"
	ctx := WithSystemPromptSnapshot(context.Background(), prompt)

	got, ok := SystemPromptSnapshot(ctx)
	if !ok {
		t.Fatal("SystemPromptSnapshot = not found, want the recorded prompt")
	}
	if got != prompt {
		t.Fatalf("SystemPromptSnapshot = %q, want %q byte for byte", got, prompt)
	}
}

// TestSystemPromptSnapshotAbsent pins the empty case: a run that built no prompt answers
// false, never an empty string dressed up as a real prompt.
func TestSystemPromptSnapshotAbsent(t *testing.T) {
	if got, ok := SystemPromptSnapshot(context.Background()); ok {
		t.Fatalf("SystemPromptSnapshot = %q, true, want false outside a run", got)
	}
	// An explicitly recorded empty prompt is still a recorded prompt: the loop only
	// records a non-empty one, so a present-but-empty value is the caller's own doing.
	if got, ok := SystemPromptSnapshot(WithSystemPromptSnapshot(context.Background(), "")); !ok || got != "" {
		t.Fatalf("SystemPromptSnapshot = %q/%v, want \"\"/true for a recorded empty prompt", got, ok)
	}
}
