package loop

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/agent/testutil"

	"github.com/EndoTheDev/omega/core"
)

// ------------------------------------------------------------------------ Mock
// implementations for PromptBuilder and CompactionProvider
// ------------------------------------------------------------------------

// mockPromptBuilder implements agent.PromptBuilder, returning a fixed prompt.
type mockPromptBuilder struct {
	prompt     string
	guidelines []string
	called     bool
	lastOpts   core.PromptBuildOptions // the last build request, for fold pins
	guideOpts  core.PromptBuildOptions // the guidelines' request
}

func (m *mockPromptBuilder) BuildPrompt(_ context.Context, opts core.PromptBuildOptions) (string, bool) {
	m.called = true
	m.lastOpts = opts
	return m.prompt, true
}

func (m *mockPromptBuilder) Guidelines(opts core.PromptBuildOptions) []string {
	m.guideOpts = opts
	return m.guidelines
}

// mockCompactionProvider implements agent.CompactionProvider, recording calls.
type mockCompactionProvider struct {
	called    bool
	callCount int
}

func (m *mockCompactionProvider) Compact(_ context.Context, messages []core.Message) ([]core.Message, error) {
	m.called = true
	m.callCount++
	return []core.Message{core.NewSystem("compacted")}, nil
}

// ------------------------------------------------------------------------ Tests
// ------------------------------------------------------------------------

// TestRunContextCancellation covers lines 105-108: Run with a cancelled context.
func TestRunContextCancellation(t *testing.T) {
	provider := testutil.New[agent.Provider]("test",
		core.ResponseChunk{Type: "response_chunk", Content: "hello"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	)

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel before Run starts

	events := make(chan core.Event, 64)
	go func() {
		defer close(events)
		Loop{}.Run(ctx, agent.LoopOptions{
			Provider: provider,
			Messages: []core.Message{core.NewUser("hi")},
			Events:   events,
		})
	}()

	end := drainEvents(t, events)
	if end.FinishReason != "cancelled" {
		t.Errorf("FinishReason = %q, want %q", end.FinishReason, "cancelled")
	}
	if !strings.Contains(end.Error, "context canceled") {
		t.Errorf("Error = %q, want it to contain %q", end.Error, "context canceled")
	}
}

// TestRunToolProvidersMerging covers lines 39-57.
func TestRunToolProvidersMerging(t *testing.T) {
	provider := testutil.NewScripts[agent.Provider]("test",
		// Turn 1: call a tool provided by ToolProviders.
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "merged_tool", Arguments: map[string]any{}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "done"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)

	toolCalled := false
	toolProvider := core.DefaultToolProvider{
		ToolsMap: map[string]core.Tool{
			"merged_tool": {
				Description: "A tool from ToolProviders",
				Parameters:  map[string]any{"type": "object"},
				Run: func(_ context.Context, _ map[string]any) (string, error) {
					toolCalled = true
					return "merged_result", nil
				},
			},
		},
	}

	events := make(chan core.Event, 64)
	go func() {
		defer close(events)
		Loop{}.Run(context.Background(), agent.LoopOptions{
			Provider:      provider,
			Messages:      []core.Message{core.NewUser("go")},
			ToolProviders: []core.ToolProvider{toolProvider},
			Events:        events,
		})
	}()

	end := drainEvents(t, events)
	if end.FinishReason != "stop" {
		t.Errorf("FinishReason = %q, want stop", end.FinishReason)
	}
	if !toolCalled {
		t.Error("merged tool was not called; ToolProviders merging failed")
	}
}

// TestRunPromptBuilder covers lines 69-87.
func TestRunPromptBuilder(t *testing.T) {
	provider := testutil.New[agent.Provider]("test",
		core.ResponseChunk{Type: "response_chunk", Content: "hello"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	)

	pb := &mockPromptBuilder{
		prompt:     "You are a test agent.",
		guidelines: []string{"Be concise.", "Use tools wisely."},
	}

	events := make(chan core.Event, 64)
	go func() {
		defer close(events)
		Loop{}.Run(context.Background(), agent.LoopOptions{
			Provider:      provider,
			Messages:      []core.Message{core.NewUser("hi")},
			PromptBuilder: pb,
			Events:        events,
		})
	}()

	end := drainEvents(t, events)
	if end.FinishReason != "stop" {
		t.Errorf("FinishReason = %q, want stop", end.FinishReason)
	}
	if !pb.called {
		t.Error("PromptBuilder.BuildPrompt was not called")
	}
	// The FakeProvider records the messages passed to Stream in LastMessages.
	if len(provider.LastMessages) == 0 {
		t.Fatal("no messages recorded by provider")
	}
	sysMsg, ok := provider.LastMessages[0].(core.System)
	if !ok {
		t.Fatalf("first message = %T, want core.System", provider.LastMessages[0])
	}
	if !strings.Contains(sysMsg.Content, "You are a test agent.") {
		t.Errorf("system message missing prompt: %q", sysMsg.Content)
	}
	if !strings.Contains(sysMsg.Content, "## Extension Guidelines") {
		t.Errorf("system message missing guidelines header: %q", sysMsg.Content)
	}
	if !strings.Contains(sysMsg.Content, "Be concise.") {
		t.Errorf("system message missing guideline 'Be concise.': %q", sysMsg.Content)
	}
}

// TestRunCompactionProvider covers lines 119-131.
func TestRunCompactionProvider(t *testing.T) {
	provider := testutil.New[agent.Provider]("test",
		core.ResponseChunk{Type: "response_chunk", Content: "hello"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	)

	compactor := &mockCompactionProvider{}

	events := make(chan core.Event, 64)
	go func() {
		defer close(events)
		Loop{}.Run(context.Background(), agent.LoopOptions{
			Provider:           provider,
			Messages:           []core.Message{core.NewUser("hi"), core.NewUser("second"), core.NewUser("third")},
			CompactionProvider: compactor,
			Events:             events,
		})
	}()

	end := drainEvents(t, events)
	if end.FinishReason != "stop" {
		t.Errorf("FinishReason = %q, want stop", end.FinishReason)
	}
	if !compactor.called {
		t.Error("CompactionProvider.Compact was not called")
	}
	if compactor.callCount < 1 {
		t.Errorf("Compact call count = %d, want >= 1", compactor.callCount)
	}
	if len(provider.LastMessages) != 1 {
		t.Errorf("provider received %d messages, want 1 (compacted)", len(provider.LastMessages))
	}
}

// TestRunMaxToolOutputTruncation drives one over-long result through the loop and checks
// the cut the chat keeps: the head and the tail of the result, and a note naming both.
func TestRunMaxToolOutputTruncation(t *testing.T) {
	longOutput := strings.Repeat("a", 100)

	provider := testutil.NewScripts[agent.Provider]("test",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "verbose", Arguments: map[string]any{}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "done"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)

	tools := map[string]core.Tool{
		"verbose": {
			Description: "Returns a long string",
			Parameters:  map[string]any{"type": "object"},
			Run: func(_ context.Context, _ map[string]any) (string, error) {
				return longOutput, nil
			},
		},
	}

	events := make(chan core.Event, 64)
	go func() {
		defer close(events)
		Loop{}.Run(context.Background(), agent.LoopOptions{
			Provider:      provider,
			Messages:      []core.Message{core.NewUser("go")},
			Tools:         tools,
			MaxToolOutput: 10,
			Events:        events,
		})
	}()

	var toolResult *core.ToolResult
	for e := range events {
		if tre, ok := e.(core.ToolResultEvent); ok {
			tr := tre.Message
			toolResult = &tr
		}
	}

	if toolResult == nil {
		t.Fatal("no ToolResultEvent received")
	}
	if !strings.Contains(toolResult.Content, "... [truncated") {
		t.Errorf("tool result = %q, want it to contain truncation suffix", toolResult.Content)
	}
	// The note names every number: the kept head, the kept tail and the real total. A bare
	// total left the model unable to tell a 36-byte tail from a 36 KB one.
	for _, want := range []string{
		fmt.Sprintf("kept the first %d bytes", 5),
		fmt.Sprintf("the last %d bytes", 5),
		fmt.Sprintf("of %d", len(longOutput)),
	} {
		if !strings.Contains(toolResult.Content, want) {
			t.Errorf("tool result = %q, want it to contain %q", toolResult.Content, want)
		}
	}
	if toolResult.IsError {
		t.Error("tool result should not be an error")
	}
}

// TestRunUnknownTool covers line 219.
func TestRunUnknownTool(t *testing.T) {
	provider := testutil.NewScripts[agent.Provider]("test",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "nonexistent", Arguments: map[string]any{}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "done"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)

	events := make(chan core.Event, 64)
	go func() {
		defer close(events)
		Loop{}.Run(context.Background(), agent.LoopOptions{
			Provider: provider,
			Messages: []core.Message{core.NewUser("go")},
			Tools:    map[string]core.Tool{}, // empty tools map, no "nonexistent" tool
			Events:   events,
		})
	}()

	var toolResult *core.ToolResult
	for e := range events {
		if tre, ok := e.(core.ToolResultEvent); ok {
			tr := tre.Message
			toolResult = &tr
		}
	}

	if toolResult == nil {
		t.Fatal("no ToolResultEvent received")
	}
	if !strings.Contains(toolResult.Content, "unknown tool: nonexistent") {
		t.Errorf("tool result = %q, want it to contain 'unknown tool: nonexistent'", toolResult.Content)
	}
	if !toolResult.IsError {
		t.Error("tool result should have IsError=true")
	}
}

// TestRunGatedToolNamesItsModule: a call naming a tool the gate cut answers the module that
// owns the switch, never the "unknown tool" loop-back a typo gets.
func TestRunGatedToolNamesItsModule(t *testing.T) {
	provider := testutil.NewScripts[agent.Provider]("test",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "shell.run", Arguments: map[string]any{"command": "echo hi"}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "done"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)

	events := make(chan core.Event, 64)
	go func() {
		defer close(events)
		Loop{}.Run(context.Background(), agent.LoopOptions{
			Provider:   provider,
			Messages:   []core.Message{core.NewUser("run echo hi")},
			Tools:      map[string]core.Tool{},
			GatedTools: map[string]string{"shell.run": "trust"},
			Events:     events,
		})
	}()

	var toolResult *core.ToolResult
	for e := range events {
		if tre, ok := e.(core.ToolResultEvent); ok {
			tr := tre.Message
			toolResult = &tr
		}
	}
	if toolResult == nil {
		t.Fatal("no ToolResultEvent received")
	}
	if !strings.Contains(toolResult.Content, "the trust module is off") ||
		!strings.Contains(toolResult.Content, "shell.run") {
		t.Fatalf("tool result = %q, want the trust module named", toolResult.Content)
	}
	if !toolResult.IsError {
		t.Error("tool result should have IsError=true")
	}
}

// TestRunThinkingChunk covers lines 153-154: the provider sends ThinkingChunk events.
func TestRunThinkingChunk(t *testing.T) {
	provider := testutil.New[agent.Provider]("test",
		core.ThinkingChunk{Type: "thinking_chunk", Content: "Let me think..."},
		core.ThinkingChunk{Type: "thinking_chunk", Content: " about this."},
		core.ResponseChunk{Type: "response_chunk", Content: "Here is my answer."},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	)

	events := make(chan core.Event, 64)
	go func() {
		defer close(events)
		Loop{}.Run(context.Background(), agent.LoopOptions{
			Provider: provider,
			Messages: []core.Message{core.NewUser("hi")},
			Events:   events,
		})
	}()

	var assistantMsg *core.Assistant
	for e := range events {
		if am, ok := e.(core.AssistantMessageEvent); ok {
			msg := am.Message
			assistantMsg = &msg
		}
	}

	if assistantMsg == nil {
		t.Fatal("no AssistantMessageEvent received")
	}
	if assistantMsg.Thinking == nil {
		t.Fatal("Thinking field is nil, want non-nil")
	}
	expected := "Let me think... about this."
	if *assistantMsg.Thinking != expected {
		t.Errorf("Thinking = %q, want %q", *assistantMsg.Thinking, expected)
	}
	if assistantMsg.Content != "Here is my answer." {
		t.Errorf("Content = %q, want %q", assistantMsg.Content, "Here is my answer.")
	}
}

// TestRunToolProviderSingular covers passing a single ToolProvider via ToolProviders.
func TestRunToolProviderSingular(t *testing.T) {
	provider := testutil.NewScripts[agent.Provider]("test",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "singular_tool", Arguments: map[string]any{}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "done"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)

	toolCalled := false
	toolProvider := core.DefaultToolProvider{
		ToolsMap: map[string]core.Tool{
			"singular_tool": {
				Description: "A tool from singular ToolProvider",
				Parameters:  map[string]any{"type": "object"},
				Run: func(_ context.Context, _ map[string]any) (string, error) {
					toolCalled = true
					return "singular_result", nil
				},
			},
		},
	}

	events := make(chan core.Event, 64)
	go func() {
		defer close(events)
		Loop{}.Run(context.Background(), agent.LoopOptions{
			Provider:      provider,
			Messages:      []core.Message{core.NewUser("go")},
			ToolProviders: []core.ToolProvider{toolProvider},
			Events:        events,
		})
	}()

	end := drainEvents(t, events)
	if end.FinishReason != "stop" {
		t.Errorf("FinishReason = %q, want stop", end.FinishReason)
	}
	if !toolCalled {
		t.Error("singular ToolProvider's tool was not called")
	}
}

// TestRunCompactionError covers lines 121-124.
func TestRunCompactionError(t *testing.T) {
	provider := testutil.New[agent.Provider]("test",
		core.ResponseChunk{Type: "response_chunk", Content: "hello"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	)

	compactor := &errorCompactor{}

	events := make(chan core.Event, 64)
	go func() {
		defer close(events)
		Loop{}.Run(context.Background(), agent.LoopOptions{
			Provider:           provider,
			Messages:           []core.Message{core.NewUser("hi")},
			CompactionProvider: compactor,
			Events:             events,
		})
	}()

	end := drainEvents(t, events)
	if end.FinishReason != "error" {
		t.Errorf("FinishReason = %q, want error", end.FinishReason)
	}
	if !strings.Contains(end.Error, "compaction failed") {
		t.Errorf("Error = %q, want it to contain 'compaction failed'", end.Error)
	}
}

type errorCompactor struct{}

func (errorCompactor) Compact(_ context.Context, _ []core.Message) ([]core.Message, error) {
	return nil, fmt.Errorf("compaction failed")
}

// TestRunOverflowRetryWithCompactor covers lines 174-187.
func TestRunOverflowRetryWithCompactor(t *testing.T) {
	provider := testutil.NewScripts[agent.Provider]("test",
		[]core.ProviderStreamEvent{
			core.StreamEnd{Type: "stream_end", FinishReason: "error", Error: "context length exceeded"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "recovered"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)

	compactor := &mockCompactionProvider{}

	events := make(chan core.Event, 64)
	go func() {
		defer close(events)
		Loop{}.Run(context.Background(), agent.LoopOptions{
			Provider:           provider,
			Messages:           []core.Message{core.NewUser("hi")},
			CompactionProvider: compactor,
			Events:             events,
		})
	}()

	end := drainEvents(t, events)
	if end.FinishReason != "stop" {
		t.Errorf("FinishReason = %q, want stop", end.FinishReason)
	}
	if compactor.callCount < 1 {
		t.Errorf("compactor call count = %d, want >= 1", compactor.callCount)
	}
	if provider.Calls() != 2 {
		t.Errorf("provider calls = %d, want 2", provider.Calls())
	}
}

// TestRunNilToolProviderEntry covers line 43: a nil entry in ToolProviders
// should be skipped without panic.
func TestRunNilToolProviderEntry(t *testing.T) {
	provider := testutil.New[agent.Provider]("test",
		core.ResponseChunk{Type: "response_chunk", Content: "hello"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	)

	events := make(chan core.Event, 64)
	go func() {
		defer close(events)
		Loop{}.Run(context.Background(), agent.LoopOptions{
			Provider: provider,
			Messages: []core.Message{core.NewUser("hi")},
			// Include a nil entry in ToolProviders.
			ToolProviders: []core.ToolProvider{nil, nil},
			Events:        events,
		})
	}()

	end := drainEvents(t, events)
	if end.FinishReason != "stop" {
		t.Errorf("FinishReason = %q, want stop", end.FinishReason)
	}
}

// TestRunNilToolsMap covers lines 32-35: nil Tools map should be initialized
// to an empty map (the loop should not panic).
func TestRunNilToolsMap(t *testing.T) {
	provider := testutil.New[agent.Provider]("test",
		core.ResponseChunk{Type: "response_chunk", Content: "hello"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	)

	events := make(chan core.Event, 64)
	go func() {
		defer close(events)
		Loop{}.Run(context.Background(), agent.LoopOptions{
			Provider: provider,
			Messages: []core.Message{core.NewUser("hi")},
			Tools:    nil, // nil tools map
			Events:   events,
		})
	}()

	end := drainEvents(t, events)
	if end.FinishReason != "stop" {
		t.Errorf("FinishReason = %q, want stop", end.FinishReason)
	}
}
