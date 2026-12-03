package api

// Lane B of the phantom-results probe. The probe found every stored yield_result
// carrying its own tool_call_id and content (no mixing), so this test pins the queue
// invariant that makes it impossible: the hub is FIFO per session, each slot holds
// exactly one result, and a payload never leaves the queue it entered.

import (
	"testing"

	"github.com/EndoTheDev/omega/core"
)

// TestWakeHubPayloadIsolation: concurrent arrivals for two homes never
// cross, and each home's results come out byte-exact and in arrival
// order - the shape a shared-buffer or wrong-id-match bug would break.
func TestWakeHubPayloadIsolation(t *testing.T) {
	h := newWakeHub()

	h.enqueue("s1", core.YieldResult{ToolCallID: "c1", ToolName: "shell.run", Content: "grep: /a/one"})
	h.enqueue("s2", core.YieldResult{ToolCallID: "c9", ToolName: "shell.run", Content: "grep: /b/nine"})
	h.enqueue("s1", core.YieldResult{ToolCallID: "c2", ToolName: "files.grep", Content: "grep: /a/two"})

	want := map[string][]core.YieldResult{
		"s1": {
			{ToolCallID: "c1", ToolName: "shell.run", Content: "grep: /a/one"},
			{ToolCallID: "c2", ToolName: "files.grep", Content: "grep: /a/two"},
		},
		"s2": {
			{ToolCallID: "c9", ToolName: "shell.run", Content: "grep: /b/nine"},
		},
	}
	for sessionID, results := range want {
		batch := h.take(sessionID)
		if len(batch) != len(results) {
			t.Fatalf("%s: take = %d results, want %d", sessionID, len(batch), len(results))
		}
		for i, exp := range results {
			got := batch[i]
			if got.ToolCallID != exp.ToolCallID || got.ToolName != exp.ToolName || got.Content != exp.Content {
				t.Fatalf("%s take %d = %+v, want %+v (payloads mixed or reordered)", sessionID, i, got, exp)
			}
		}
		if extra := h.take(sessionID); len(extra) != 0 {
			t.Fatalf("%s drained extra results: %+v", sessionID, extra)
		}
	}
}

// TestWakeHubPushBackKeepsPayload: the lost-slot-race path re-queues a whole batch at
// the FRONT. The re-queued slots must carry the payloads they went in with, in arrival
// order - a re-queue that rebuilt, truncated or reordered them would hand the model a
// different result than the call produced.
func TestWakeHubPushBackKeepsPayload(t *testing.T) {
	h := newWakeHub()
	h.enqueue("s1", core.YieldResult{ToolCallID: "c1", ToolName: "shell.run", Content: "kept whole"})
	h.enqueue("s1", core.YieldResult{ToolCallID: "c2", ToolName: "shell.run", Content: "kept too"})

	batch := h.take("s1")
	if len(batch) != 2 {
		t.Fatalf("take = %d results, want 2", len(batch))
	}
	h.pushBack("s1", batch)
	h.enqueue("s1", core.YieldResult{ToolCallID: "c3", ToolName: "shell.run", Content: "later"})

	again := h.take("s1")
	if len(again) != 3 {
		t.Fatalf("requeued take = %d results, want 3", len(again))
	}
	for i, want := range []string{"c1", "c2", "c3"} {
		if again[i].ToolCallID != want {
			t.Fatalf("requeued result %d = %+v, want %s first", i, again[i], want)
		}
		if again[i].Content == "" {
			t.Fatalf("requeued result %d lost its payload: %+v", i, again[i])
		}
	}
}
