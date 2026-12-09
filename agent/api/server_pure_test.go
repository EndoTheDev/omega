package api

import (
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// selectTools and its request field were deleted: the serve host never
// mounted a tool registry, so the documented restriction was never
// enforced (an unenforced restriction is worse than none).

func TestDecodeMessagesAllRoles(t *testing.T) {
	raw := []json.RawMessage{
		json.RawMessage(`{"role":"system","content":"you are a helper"}`),
		json.RawMessage(`{"role":"user","content":"hello"}`),
		json.RawMessage(`{"role":"assistant","content":"hi there"}`),
		json.RawMessage(`{"role":"tool","content":"result data"}`),
	}
	msgs, err := decodeMessages(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(msgs) != len(raw) {
		t.Fatalf("expected %d messages, got %d", len(raw), len(msgs))
	}
	if _, ok := msgs[0].(core.System); !ok {
		t.Errorf("expected first message to be core.System, got %T", msgs[0])
	}
	if _, ok := msgs[1].(core.User); !ok {
		t.Errorf("expected second message to be core.User, got %T", msgs[1])
	}
	if _, ok := msgs[2].(core.Assistant); !ok {
		t.Errorf("expected third message to be core.Assistant, got %T", msgs[2])
	}
	if _, ok := msgs[3].(core.ToolResult); !ok {
		t.Errorf("expected fourth message to be core.ToolResult, got %T", msgs[3])
	}
}

func TestDecodeMessagesUnknownRole(t *testing.T) {
	raw := []json.RawMessage{
		json.RawMessage(`{"role":"wizard","content":"abracadabra"}`),
	}
	_, err := decodeMessages(raw)
	if err == nil {
		t.Fatal("expected error for unknown role, got nil")
	}
	if !strings.Contains(err.Error(), "wizard") {
		t.Errorf("expected error to contain role name, got %q", err.Error())
	}
}

func TestDecodeMessagesInvalidJSON(t *testing.T) {
	raw := []json.RawMessage{
		json.RawMessage(`{"role":"user","content":"hello"`), // missing closing brace
	}
	_, err := decodeMessages(raw)
	if err == nil {
		t.Fatal("expected error for invalid JSON, got nil")
	}
}

func TestDecodeMessagesEmpty(t *testing.T) {
	msgs, err := decodeMessages(nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(msgs) != 0 {
		t.Errorf("expected empty slice, got %d messages", len(msgs))
	}
}

func TestNewSessionID(t *testing.T) {
	id1, _ := agent.NewSessionID()
	if len(id1) != 32 {
		t.Fatalf("expected 32-char ID, got %d: %q", len(id1), id1)
	}
	id2, _ := agent.NewSessionID()
	if len(id2) != 32 {
		t.Fatalf("expected 32-char ID, got %d: %q", len(id2), id2)
	}
	if id1 == id2 {
		t.Errorf("expected two different IDs, got identical %q", id1)
	}
}

func TestNewSessionIDFormat(t *testing.T) {
	id, _ := agent.NewSessionID()
	if len(id) != 32 {
		t.Fatalf("expected 32-char ID, got %d: %q", len(id), id)
	}
	if _, err := hex.DecodeString(id); err != nil {
		t.Errorf("ID %q is not valid hexadecimal: %v", id, err)
	}
}

// TestSSEStreamEventAllCases exercises every type-switch arm in sseStreamEvent.
func TestSSEStreamEventAllCases(t *testing.T) {
	cases := []struct {
		name    string
		event   core.ProviderStreamEvent
		want    string
		wantErr bool
	}{
		{"ThinkingChunk", core.ThinkingChunk{Type: "thinking", Content: "hmm"}, "thinking_chunk", false},
		{"ResponseChunk", core.ResponseChunk{Type: "response", Content: "hi"}, "response_chunk", false},
		{"ToolCallEvent", core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "t1", Name: "shell"}}, "tool_call", false},
		{"StreamEnd", core.StreamEnd{Type: "stream_end", FinishReason: "stop"}, "stream_end", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, data, err := sseStreamEvent(tc.event)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("event type = %q, want %q", got, tc.want)
			}
			if len(data) == 0 {
				t.Fatalf("expected non-empty data, got empty")
			}
		})
	}
}

// TestEventTypeOfAllCases covers every type-switch arm in eventTypeOf.
func TestEventTypeOfAllCases(t *testing.T) {
	cases := []struct {
		name  string
		event core.Event
		want  string
	}{
		{"AgentStart", core.AgentStart{Type: "agent_start", ModelName: "m"}, "agent_start"},
		{"TurnStart", core.TurnStart{Type: "turn_start", Turn: 1}, "turn_start"},
		{"TurnEnd", core.TurnEnd{Type: "turn_end", Turn: 1, ToolCalls: 0}, "turn_end"},
		{"AgentEnd", core.AgentEnd{Type: "agent_end", Turns: 1, FinishReason: "stop"}, "agent_end"},
		{"AssistantMessageEvent", core.AssistantMessageEvent{Type: "assistant_message", Message: core.NewAssistant("hi")}, "assistant_message"},
		{"ToolResultEvent", core.ToolResultEvent{Type: "tool_result", Message: core.NewToolResult("ok", "t1", false)}, "tool_result"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := eventTypeOf(tc.event)
			if got != tc.want {
				t.Fatalf("eventTypeOf(%T) = %q, want %q", tc.event, got, tc.want)
			}
		})
	}
}

// TestAccumulateAssistantSegments verifies the segment boundary.
func TestAccumulateAssistantSegments(t *testing.T) {
	s, _ := newTestServerWithStore(t)
	var recs []assistantRecord
	var rec assistantRecord
	req := chatRequest{SessionID: "seg1"}
	feed := func(ev core.Event) { s.accumulateAssistant(&recs, &rec, ev, req) }

	call := core.ToolCall{ID: "c1", Name: "shell.run"}
	feed(core.StreamEvent{Event: core.ResponseChunk{Content: "preamble "}})
	feed(core.StreamEvent{Event: core.ToolCallEvent{ToolCall: call}})
	feed(core.ToolResultEvent{Message: core.NewToolResult("out", "c1", false)})
	feed(core.StreamEvent{Event: core.ResponseChunk{Content: "final answer"}})

	if len(recs) != 1 {
		t.Fatalf("len(recs) = %d, want 1 (final segment stays in rec)", len(recs))
	}
	feed(core.StreamEvent{Event: core.StreamEnd{FinishReason: "stop"}})
	if rec.content != "final answer" {
		t.Fatalf("rec.content = %q, want 'final answer'", rec.content)
	}
	if len(rec.toolCalls) != 0 || len(rec.results) != 0 {
		t.Fatalf("second segment carries calls/results: %d/%d", len(rec.toolCalls), len(rec.results))
	}
	r1 := recs[0]
	if r1.content != "preamble " {
		t.Fatalf("first segment content = %q", r1.content)
	}
	if len(r1.toolCalls) != 1 || r1.toolCalls[0].ID != "c1" {
		t.Fatalf("first segment tool calls = %+v", r1.toolCalls)
	}
	if len(r1.results) != 1 || r1.results[0].Content != "out" {
		t.Fatalf("first segment results = %+v", r1.results)
	}
}

// TestAccumulateAssistantNoSegmentWithoutResults: thinking and plain responses.
func TestAccumulateAssistantNoSegmentWithoutResults(t *testing.T) {
	s, _ := newTestServerWithStore(t)
	var recs []assistantRecord
	var rec assistantRecord
	req := chatRequest{SessionID: "seg2"}
	feed := func(ev core.Event) { s.accumulateAssistant(&recs, &rec, ev, req) }

	feed(core.StreamEvent{Event: core.ThinkingChunk{Content: "hmm"}})
	feed(core.StreamEvent{Event: core.ResponseChunk{Content: "one"}})
	feed(core.StreamEvent{Event: core.ResponseChunk{Content: " two"}})

	if len(recs) != 0 {
		t.Fatalf("len(recs) = %d, want 0 (no tool phase, no split)", len(recs))
	}
	if rec.content != "one two" || rec.thinking != "hmm" {
		t.Fatalf("rec = %+v", rec)
	}
}

// runMeter math: the last-run block is completion tokens and chunk count.
func TestRunMeterStats(t *testing.T) {
	m := &runMeter{started: time.Unix(1000, 0), lastChunk: time.Unix(1002, 0), chunks: 12}
	got := m.stats(streamUsage{prompt: 5, completion: 60})
	if got == nil || got.TokensPerSecond != 30 || got.ChunksPerSecond != 6 {
		t.Fatalf("stats = %+v, want 30 tok/s 6 ch/s", got)
	}

	// Shorter than the 0.2s floor: no honest average, so the rates stay zero - the run's
	// own usage still rides, because the session row renders it.
	m = &runMeter{started: time.Unix(1000, 0), lastChunk: time.Unix(1000, 100000000), chunks: 3}
	if got := m.stats(streamUsage{prompt: 5, completion: 40}); got == nil ||
		got.PromptTokens != 5 || got.CompletionTokens != 40 ||
		got.TokensPerSecond != 0 || got.ChunksPerSecond != 0 {
		t.Fatalf("sub-floor stats = %+v, want the run's usage and zero rates", got)
	}

	m = &runMeter{started: time.Unix(1000, 0), lastChunk: time.Unix(1010, 0), chunks: 12}
	if got := m.stats(streamUsage{}); got != nil {
		t.Fatalf("no-usage stats = %+v, want nil", got)
	}

	// No chunks (an error run that never streamed): the usage still rides, rates stay zero.
	m = &runMeter{started: time.Unix(1000, 0)}
	if got := m.stats(streamUsage{prompt: 5, completion: 40}); got == nil ||
		got.PromptTokens != 5 || got.CompletionTokens != 40 || got.TokensPerSecond != 0 {
		t.Fatalf("no-chunk stats = %+v, want the run's usage and zero rates", got)
	}

	// Rounding: 10 tokens over 3 chunks in 0.3s -> 33 tok/s, 10 ch/s.
	m = &runMeter{started: time.Unix(1000, 0), lastChunk: time.Unix(1000, 300000000), chunks: 3}
	got = m.stats(streamUsage{completion: 10})
	if got == nil || got.TokensPerSecond != 33 || got.ChunksPerSecond != 10 {
		t.Fatalf("rounded stats = %+v, want 33/10", got)
	}
}

// tick counts only streamed chunks (thinking AND response).
func TestRunMeterTick(t *testing.T) {
	m := newRunMeter()
	if m.started.IsZero() {
		t.Fatalf("meter did not start its clock")
	}
	m.tick(core.StreamEvent{Event: core.ThinkingChunk{Content: "hi"}})
	m.tick(core.TurnStart{}) // not a chunk
	m.tick(core.StreamEvent{Event: core.ResponseChunk{Content: "ab"}})
	m.tick(core.ToolResultEvent{}) // not a chunk
	m.tick(core.StreamEvent{Event: core.StreamEnd{}})
	if m.chunks != 2 {
		t.Fatalf("chunks = %d, want 2", m.chunks)
	}
	if m.lastChunk.IsZero() {
		t.Fatalf("lastChunk not stamped")
	}
}
