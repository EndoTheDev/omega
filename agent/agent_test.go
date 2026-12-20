package agent

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/llm"
)

// testLoop is a minimal LoopProvider for agent tests.
type testLoop struct{}

func (testLoop) Run(ctx context.Context, opts LoopOptions) error {
	tools := opts.Tools
	if tools == nil {
		tools = map[string]core.Tool{}
	}
	for _, tp := range opts.ToolProviders {
		if tp == nil {
			continue
		}
		for name, t := range tp.Tools() {
			if _, exists := tools[name]; !exists {
				tools[name] = t
			}
		}
	}

	maxTurns := opts.MaxTurns
	if maxTurns <= 0 {
		maxTurns = 100
	}

	messages := opts.Messages
	start := core.AgentStart{Type: "agent_start", ModelName: ""}
	if opts.Provider != nil {
		start.ModelName = opts.Provider.ModelName()
	}
	opts.Events <- start

	turns := 0
	overflowRetries := 0
	for {
		if ctx.Err() != nil {
			opts.Events <- core.AgentEnd{Type: "agent_end", Turns: turns, FinishReason: "cancelled", Error: ctx.Err().Error()}
			return nil
		}
		if turns >= maxTurns {
			opts.Events <- core.AgentEnd{Type: "agent_end", Turns: turns, FinishReason: "max_turns"}
			return nil
		}

		if opts.CompactionProvider != nil {
			compacted, err := opts.CompactionProvider.Compact(ctx, messages)
			if err != nil {
				opts.Events <- core.AgentEnd{Type: "agent_end", Turns: turns, FinishReason: "error", Error: err.Error()}
				return nil
			}
			messages = compacted
		}

		turns++
		opts.Events <- core.TurnStart{Type: "turn_start", Turn: turns}

		var content strings.Builder
		var toolCalls []core.ToolCall
		finishReason := "stop"
		streamErr := ""

		if opts.Provider == nil {
			opts.Events <- core.AgentEnd{Type: "agent_end", Turns: turns, FinishReason: "error", Error: "no provider configured"}
			return nil
		}

		for event := range opts.Provider.Stream(ctx, messages, nil) {
			switch e := event.(type) {
			case core.ResponseChunk:
				content.WriteString(e.Content)
			case core.ToolCallEvent:
				toolCalls = append(toolCalls, e.ToolCall)
			case core.StreamEnd:
				finishReason = e.FinishReason
				streamErr = e.Error
			}
			opts.Events <- core.StreamEvent{Event: event}
		}

		if streamErr != "" {
			if isOverflowError(streamErr) && opts.CompactionProvider != nil && overflowRetries < 1 && content.Len() == 0 {
				overflowRetries++
				compacted, err := opts.CompactionProvider.Compact(ctx, messages)
				if err != nil {
					opts.Events <- core.AgentEnd{Type: "agent_end", Turns: turns, FinishReason: "error", Error: err.Error()}
					return nil
				}
				messages = compacted
				continue
			}
			errMsg := streamErr
			if isOverflowError(streamErr) && opts.CompactionProvider == nil {
				errMsg = "context full — start a new session (/new)"
			}
			opts.Events <- core.AgentEnd{Type: "agent_end", Turns: turns, FinishReason: "error", Error: errMsg}
			return nil
		}

		assistant := core.NewAssistant(content.String())
		assistant.ToolCalls = toolCalls
		messages = append(messages, assistant)
		opts.Events <- core.AssistantMessageEvent{Type: "assistant_message", Message: assistant}

		executed := 0
		for _, call := range toolCalls {
			tool, ok := tools[call.Name]
			if !ok {
				msg := core.NewToolResult("unknown tool: "+call.Name, call.ID, true)
				messages = append(messages, msg)
				opts.Events <- core.ToolResultEvent{Type: "tool_result", Message: msg}
				executed++
				continue
			}
			result, err := tool.Run(ctx, call.Arguments)
			var msg core.ToolResult
			if err != nil {
				msg = core.NewToolResult(err.Error(), call.ID, true)
			} else {
				msg = core.NewToolResult(result, call.ID, false)
			}
			messages = append(messages, msg)
			opts.Events <- core.ToolResultEvent{Type: "tool_result", Message: msg}
			executed++
		}

		opts.Events <- core.TurnEnd{Type: "turn_end", Turn: turns, ToolCalls: executed}

		if len(toolCalls) == 0 {
			opts.Events <- core.AgentEnd{Type: "agent_end", Turns: turns, FinishReason: finishReason, Message: assistant}
			return nil
		}
	}
}

// newTestAgent creates an Agent with the test loop pre-wired.
func newTestAgent(provider Provider, tools map[string]core.Tool, maxTurns int) *Agent {
	a := NewAgent(provider, tools, maxTurns)
	a.SetLoopProvider(testLoop{})
	return a
}

// isOverflowError is duplicated from the real loop (agent/loop/)
// because the agent test package can't import the extension.
func isOverflowError(err string) bool {
	lower := strings.ToLower(err)
	for _, phrase := range []string{"context length", "context_length", "too long", "token limit", "maximum context"} {
		if strings.Contains(lower, phrase) {
			return true
		}
	}
	return false
}

func collect(t *testing.T, events <-chan core.Event) []core.Event {
	t.Helper()
	var out []core.Event
	for e := range events {
		out = append(out, e)
	}
	return out
}

func eventTypes(events []core.Event) []string {
	out := make([]string, 0, len(events))
	for _, e := range events {
		switch e.(type) {
		case core.AgentStart:
			out = append(out, "agent_start")
		case core.TurnStart:
			out = append(out, "turn_start")
		case core.TurnEnd:
			out = append(out, "turn_end")
		case core.AgentEnd:
			out = append(out, "agent_end")
		case core.StreamEvent:
			out = append(out, "stream")
		}
	}
	return out
}

func lastAgentEnd(events []core.Event) core.AgentEnd {
	var end core.AgentEnd
	for _, e := range events {
		if v, ok := e.(core.AgentEnd); ok {
			end = v
		}
	}
	return end
}

func TestRunSingleTurn(t *testing.T) {
	provider := NewFakeProvider("fake",
		core.ResponseChunk{Type: "response_chunk", Content: "hello"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	)
	agent := newTestAgent(provider, nil, 0)
	events := collect(t, agent.Run(context.Background(), []core.Message{core.NewUser("hi")}, nil))

	types := eventTypes(events)
	want := []string{"agent_start", "turn_start", "stream", "stream", "turn_end", "agent_end"}
	if strings.Join(types, ",") != strings.Join(want, ",") {
		t.Fatalf("event order = %v, want %v", types, want)
	}

	end := lastAgentEnd(events)
	if end.Turns != 1 || end.FinishReason != "stop" {
		t.Fatalf("AgentEnd = %+v, want 1 turn / stop", end)
	}
}

func TestRunMultiTurnToolLoop(t *testing.T) {
	provider := NewFakeProviderScripts("fake",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "echo", Arguments: map[string]any{"text": "x"}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "done"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)
	tools := map[string]core.Tool{
		"echo": {
			Description: "echo text",
			Parameters:  map[string]any{"type": "object"},
			Run: func(_ context.Context, args map[string]any) (string, error) {
				return args["text"].(string), nil
			},
		},
	}
	agent := newTestAgent(provider, tools, 0)
	events := collect(t, agent.Run(context.Background(), []core.Message{core.NewUser("go")}, nil))

	types := eventTypes(events)
	want := []string{"agent_start", "turn_start", "stream", "stream", "turn_end", "turn_start", "stream", "stream", "turn_end", "agent_end"}
	if strings.Join(types, ",") != strings.Join(want, ",") {
		t.Fatalf("event order = %v, want %v", types, want)
	}

	end := lastAgentEnd(events)
	if end.Turns != 2 || end.FinishReason != "stop" {
		t.Fatalf("AgentEnd = %+v, want 2 turns / stop", end)
	}
}

// sessionRecordingAgent records the session id its run context carries.
type sessionRecordingAgent struct {
	session string
	tools   map[string]core.Tool
}

// TestRunWithProviderAttributesTheSinkSession pins the session attribution default: a
// run persisting through a store turn sink carries that session id in its run context
// even when the host never wrapped WithSessionID (cron fires, `omega run --session`),
// so every run-attributed record - the approval gate's evidence ledger first - names
// the session.
func TestRunWithProviderAttributesTheSinkSession(t *testing.T) {
	newProvider := func() *FakeProvider {
		return NewFakeProviderScripts("fake",
			[]core.ProviderStreamEvent{
				core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "rec", Arguments: map[string]any{"text": "x"}}},
				core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
			},
			[]core.ProviderStreamEvent{
				core.ResponseChunk{Type: "response_chunk", Content: "done"},
				core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
			},
		)
	}
	rec := func() *sessionRecordingAgent {
		r := &sessionRecordingAgent{}
		r.tools = map[string]core.Tool{
			"rec": {
				Description: "record the run's session attribution",
				Parameters:  map[string]any{"type": "object"},
				Run: func(ctx context.Context, args map[string]any) (string, error) {
					r.session = SessionIDFromContext(ctx)
					return args["text"].(string), nil
				},
			},
		}
		return r
	}

	rec1 := rec()
	ag := newTestAgent(newProvider(), rec1.tools, 0)
	ctx := WithTurnSink(context.Background(), NewStoreTurnSink(fakeStore{}, "cron-sess-42", ""))
	collect(t, ag.Run(ctx, []core.Message{core.NewUser("go")}, nil))
	if rec1.session != "cron-sess-42" {
		t.Fatalf("run context session = %q, want the sink's session id cron-sess-42", rec1.session)
	}

	rec2 := rec()
	ag2 := newTestAgent(newProvider(), rec2.tools, 0)
	ctx2 := WithSessionID(WithTurnSink(context.Background(), NewStoreTurnSink(fakeStore{}, "sink-sess-43", "")), "host-sess-44")
	collect(t, ag2.Run(ctx2, []core.Message{core.NewUser("go")}, nil))
	if rec2.session != "host-sess-44" {
		t.Fatalf("run context session = %q, want the host-wrapped host-sess-44", rec2.session)
	}

	rec3 := rec()
	ag3 := newTestAgent(newProvider(), rec3.tools, 0)
	collect(t, ag3.Run(context.Background(), []core.Message{core.NewUser("go")}, nil))
	if rec3.session != "" {
		t.Fatalf("run context session = %q, want empty for a sessionless run", rec3.session)
	}
}

func TestRunMaxTurnsCap(t *testing.T) {
	provider := NewFakeProviderScripts("fake",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "echo", Arguments: map[string]any{"text": "x"}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
	)
	tools := map[string]core.Tool{
		"echo": {
			Run: func(_ context.Context, _ map[string]any) (string, error) { return "x", nil },
		},
	}
	agent := newTestAgent(provider, tools, 2)
	events := collect(t, agent.Run(context.Background(), []core.Message{core.NewUser("go")}, nil))

	end := lastAgentEnd(events)
	if end.Turns != 2 || end.FinishReason != "max_turns" {
		t.Fatalf("AgentEnd = %+v, want 2 turns / max_turns", end)
	}
}

// TestSetMaxTurnsGoesLive: the loop re-reads the cap per Run, so a live SetMaxTurns.
func TestSetMaxTurnsGoesLive(t *testing.T) {
	provider := NewFakeProviderScripts("fake",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "echo", Arguments: map[string]any{"text": "x"}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
	)
	tools := map[string]core.Tool{
		"echo": {
			Run: func(_ context.Context, _ map[string]any) (string, error) { return "x", nil },
		},
	}
	agent := newTestAgent(provider, tools, 0) // boot cap: unset (the default)
	agent.SetMaxTurns(2)                      // the hot-apply's flip
	events := collect(t, agent.Run(context.Background(), []core.Message{core.NewUser("go")}, nil))

	end := lastAgentEnd(events)
	if end.Turns != 2 || end.FinishReason != "max_turns" {
		t.Fatalf("AgentEnd = %+v, want the flipped cap (2 turns / max_turns)", end)
	}
}

func TestRunContextCancellation(t *testing.T) {
	provider := NewFakeProvider("fake",
		core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "echo", Arguments: map[string]any{"text": "x"}}},
		core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
	)
	tools := map[string]core.Tool{
		"echo": {
			Run: func(_ context.Context, _ map[string]any) (string, error) { return "x", nil },
		},
	}
	agent := newTestAgent(provider, tools, 0)
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancelled before the loop starts

	events := collect(t, agent.Run(ctx, []core.Message{core.NewUser("go")}, nil))

	end := lastAgentEnd(events)
	if end.FinishReason != "cancelled" || end.Error == "" {
		t.Fatalf("AgentEnd = %+v, want cancelled with error", end)
	}
}

func TestRunNoSystemPromptWithoutExtensions(t *testing.T) {
	provider := NewFakeProvider("fake",
		core.ResponseChunk{Type: "response_chunk", Content: "ok"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	)
	agent := newTestAgent(provider, nil, 0)
	collect(t, agent.Run(context.Background(), []core.Message{core.NewUser("hi")}, nil))

	if len(provider.LastMessages) != 1 {
		t.Fatalf("messages = %d, want 1 (user only, no system prompt)", len(provider.LastMessages))
	}
	if _, ok := provider.LastMessages[0].(core.User); !ok {
		t.Fatalf("first message = %#v, want user", provider.LastMessages[0])
	}
}

func TestRunUnknownTool(t *testing.T) {
	provider := NewFakeProviderScripts("fake",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "nope", Arguments: map[string]any{}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "ok"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)
	agent := newTestAgent(provider, nil, 0)
	events := collect(t, agent.Run(context.Background(), []core.Message{core.NewUser("go")}, nil))

	end := lastAgentEnd(events)
	if end.Turns != 2 || end.FinishReason != "stop" {
		t.Fatalf("AgentEnd = %+v, want 2 turns / stop (unknown tool handled as error result)", end)
	}
}

func TestRunExtensionToolInLoop(t *testing.T) {
	provider := NewFakeProviderScripts("fake",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "echo_tool", Arguments: map[string]any{"text": "hello"}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "done"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)

	// Use a core.ToolProvider to supply the extension tool.
	extTools := core.DefaultToolProvider{ToolsMap: map[string]core.Tool{
		"echo_tool": {
			Run: func(_ context.Context, args map[string]any) (string, error) {
				text, _ := args["text"].(string)
				return "echo: " + text, nil
			},
		},
	}}

	agent := newTestAgent(provider, nil, 0)
	agent.SetToolProviders([]core.ToolProvider{extTools})

	events := collect(t, agent.Run(context.Background(), []core.Message{core.NewUser("go")}, nil))

	// Extension tool result must reach the provider as a ToolResult message.
	var found bool
	for _, m := range provider.LastMessages {
		if tr, ok := m.(core.ToolResult); ok && tr.ToolCallID == "c1" && strings.Contains(tr.Content, "echo: hello") && !tr.IsError {
			found = true
		}
	}
	if !found {
		t.Fatalf("extension tool result not fed back: %#v", provider.LastMessages)
	}

	end := lastAgentEnd(events)
	if end.Turns != 2 || end.FinishReason != "stop" {
		t.Fatalf("AgentEnd = %+v, want 2 turns / stop", end)
	}
}

func TestRunExtensionToolWinsNoConflictWithBuiltIn(t *testing.T) {
	provider := NewFakeProviderScripts("fake",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "echo_tool", Arguments: map[string]any{"text": "x"}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "done"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)

	// Built-in "echo_tool" should shadow the extension "echo_tool".
	builtIn := map[string]core.Tool{
		"echo_tool": {
			Run: func(_ context.Context, args map[string]any) (string, error) {
				return "built-in", nil
			},
		},
	}

	extTools := core.DefaultToolProvider{ToolsMap: map[string]core.Tool{
		"echo_tool": {
			Run: func(_ context.Context, args map[string]any) (string, error) {
				return "extension", nil
			},
		},
	}}

	agent := newTestAgent(provider, builtIn, 0)
	agent.SetToolProviders([]core.ToolProvider{extTools})

	collect(t, agent.Run(context.Background(), []core.Message{core.NewUser("go")}, nil))

	var found bool
	for _, m := range provider.LastMessages {
		if tr, ok := m.(core.ToolResult); ok && tr.ToolCallID == "c1" && tr.Content == "built-in" {
			found = true
		}
	}
	if !found {
		t.Fatalf("built-in tool should win on name conflict: %#v", provider.LastMessages)
	}
}

func TestRunEventStreamCompletes(t *testing.T) {
	provider := NewFakeProvider("fake",
		core.ResponseChunk{Type: "response_chunk", Content: "hello"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	)

	agent := newTestAgent(provider, nil, 0)

	collect(t, agent.Run(context.Background(), []core.Message{core.NewUser("hi")}, nil))
}

func TestRunNoExtensionsCompletes(t *testing.T) {
	provider := NewFakeProvider("fake",
		core.ResponseChunk{Type: "response_chunk", Content: "hello"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	)
	agent := newTestAgent(provider, nil, 0)

	events := collect(t, agent.Run(context.Background(), []core.Message{core.NewUser("hi")}, nil))
	if len(events) == 0 {
		t.Fatal("expected events with no extensions")
	}
}

func TestRunToolExecutionLifecycle(t *testing.T) {
	provider := NewFakeProviderScripts("fake",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "echo", Arguments: map[string]any{"text": "x"}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "done"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)
	tools := map[string]core.Tool{
		"echo": {
			Run: func(_ context.Context, args map[string]any) (string, error) {
				return args["text"].(string), nil
			},
		},
	}
	agent := newTestAgent(provider, tools, 0)
	events := collect(t, agent.Run(context.Background(), []core.Message{core.NewUser("go")}, nil))

	// The tool result must be appended to the history fed to the second turn.
	var found bool
	for _, m := range provider.LastMessages {
		if tr, ok := m.(core.ToolResult); ok && tr.ToolCallID == "c1" && tr.Content == "x" && !tr.IsError {
			found = true
		}
	}
	if !found {
		t.Fatalf("tool result not appended to history: %#v", provider.LastMessages)
	}

	end := lastAgentEnd(events)
	if end.Turns != 2 || end.FinishReason != "stop" {
		t.Fatalf("AgentEnd = %+v, want 2 turns / stop", end)
	}
}

func TestRunToolErrorHandling(t *testing.T) {
	provider := NewFakeProviderScripts("fake",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "boom", Arguments: map[string]any{}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "ok"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)
	tools := map[string]core.Tool{
		"boom": {
			Run: func(_ context.Context, _ map[string]any) (string, error) {
				return "", errors.New("kaboom")
			},
		},
	}
	agent := newTestAgent(provider, tools, 0)
	events := collect(t, agent.Run(context.Background(), []core.Message{core.NewUser("go")}, nil))

	// The error result must be fed back to the model as a tool result.
	var found bool
	for _, m := range provider.LastMessages {
		if tr, ok := m.(core.ToolResult); ok && tr.ToolCallID == "c1" && tr.Content == "kaboom" && tr.IsError {
			found = true
		}
	}
	if !found {
		t.Fatalf("error result not fed back to model: %#v", provider.LastMessages)
	}

	end := lastAgentEnd(events)
	if end.Turns != 2 || end.FinishReason != "stop" {
		t.Fatalf("AgentEnd = %+v, want 2 turns / stop", end)
	}
}

func TestRunConcurrentPromptRejection(t *testing.T) {
	provider := NewFakeProvider("fake",
		core.ResponseChunk{Type: "response_chunk", Content: "first"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	)
	agent := newTestAgent(provider, nil, 0)

	first := agent.Run(context.Background(), []core.Message{core.NewUser("go")}, nil)
	if first == nil {
		t.Fatal("first Run() returned nil, want a live channel")
	}

	// Second Run while the first is active must spawn too - a nil here used to hang a
	// server goroutine ranging over the channel.
	second := agent.Run(context.Background(), []core.Message{core.NewUser("again")}, nil)
	if second == nil {
		t.Fatal("second Run() returned nil, want a live channel")
	}

	collect(t, first)
	collect(t, second)
}

func TestRunErrorBodyPassthrough(t *testing.T) {
	provider := NewFakeProvider("fake",
		core.StreamEnd{Type: "stream_end", FinishReason: "error", Error: "upstream exploded"},
	)
	agent := newTestAgent(provider, nil, 0)
	events := collect(t, agent.Run(context.Background(), []core.Message{core.NewUser("hi")}, nil))

	end := lastAgentEnd(events)
	if end.FinishReason != "error" || end.Error != "upstream exploded" {
		t.Fatalf("AgentEnd = %+v, want error / upstream exploded", end)
	}
}

// compactionConfig returns a config with a small budget so tests can trigger.
func compactionConfig() *CompactionConfig {
	return &CompactionConfig{
		Enabled:       true,
		Threshold:     0.5,
		ContextWindow: 100, // budget = 50 tokens
		KeepLast:      1,
	}
}

// bigHistory returns 20 user messages of 20 chars.
func bigHistory() []core.Message {
	history := make([]core.Message, 0, 20)
	for i := 0; i < 20; i++ {
		history = append(history, core.NewUser("message number "+fmt.Sprint(i)))
	}
	return history
}

func hasCompactedSystem(history []core.Message) bool {
	for _, m := range history {
		if s, ok := m.(core.System); ok && strings.Contains(s.Content, "[compacted:") {
			return true
		}
	}
	return false
}

func TestRunCompactionTriggersAtThreshold(t *testing.T) {
	provider := NewFakeProvider("fake",
		core.ResponseChunk{Type: "response_chunk", Content: "ok"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	)
	agent := newTestAgent(provider, nil, 0)
	agent.SetCompactionProvider(mockCompactionProvider{Provider: provider, Config: compactionConfig()})
	collect(t, agent.Run(context.Background(), bigHistory(), nil))

	if !hasCompactedSystem(provider.LastMessages) {
		t.Fatalf("expected compacted system message in history fed to provider: %#v", provider.LastMessages)
	}
}

func TestRunCompactionNotTriggeredBelowThreshold(t *testing.T) {
	provider := NewFakeProvider("fake",
		core.ResponseChunk{Type: "response_chunk", Content: "ok"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	)
	agent := newTestAgent(provider, nil, 0)
	agent.SetCompactionProvider(mockCompactionProvider{Provider: provider, Config: compactionConfig()})
	history := []core.Message{core.NewUser("hi"), core.NewUser("there")} // ~10 tokens < 50
	collect(t, agent.Run(context.Background(), history, nil))

	if hasCompactedSystem(provider.LastMessages) {
		t.Fatalf("unexpected compacted system message: %#v", provider.LastMessages)
	}
}

func TestRunCompactionDisabled(t *testing.T) {
	provider := NewFakeProvider("fake",
		core.ResponseChunk{Type: "response_chunk", Content: "ok"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	)
	agent := newTestAgent(provider, nil, 0)
	cfg := compactionConfig()
	cfg.Enabled = false
	agent.SetCompactionProvider(mockCompactionProvider{Provider: provider, Config: cfg})
	collect(t, agent.Run(context.Background(), bigHistory(), nil))

	if hasCompactedSystem(provider.LastMessages) {
		t.Fatalf("unexpected compacted system message with compaction disabled: %#v", provider.LastMessages)
	}
}

func TestRunCompactionErrorPropagates(t *testing.T) {
	provider := NewFakeProviderScripts("fake",
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "ok"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
		[]core.ProviderStreamEvent{
			core.StreamEnd{Type: "stream_end", FinishReason: "error", Error: "summarize boom"},
		},
	)
	agent := newTestAgent(provider, nil, 0)
	agent.SetCompactionProvider(mockCompactionProvider{Provider: provider, Config: compactionConfig()})
	events := collect(t, agent.Run(context.Background(), bigHistory(), nil))

	end := lastAgentEnd(events)
	if end.FinishReason != "error" || !strings.Contains(end.Error, "summarize boom") {
		t.Fatalf("AgentEnd = %+v, want error / summarize boom", end)
	}
}

func TestRunOverflowTriggersRetry(t *testing.T) {
	provider := NewFakeProviderScripts("fake",
		[]core.ProviderStreamEvent{
			core.StreamEnd{Type: "stream_end", FinishReason: "error", Error: "maximum context length exceeded"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "ok"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)
	agent := newTestAgent(provider, nil, 0)
	agent.SetCompactionProvider(mockCompactionProvider{Provider: provider, Config: compactionConfig()})
	history := []core.Message{core.NewUser("hi"), core.NewUser("there")} // below budget
	events := collect(t, agent.Run(context.Background(), history, nil))

	if provider.Calls() != 2 {
		t.Fatalf("provider calls = %d, want 2 (overflow + retry)", provider.Calls())
	}
	end := lastAgentEnd(events)
	if end.FinishReason != "stop" {
		t.Fatalf("AgentEnd = %+v, want stop after retry", end)
	}
}

func TestRunOverflowNoRetryWhenCompactionDisabled(t *testing.T) {
	provider := NewFakeProvider("fake",
		core.StreamEnd{Type: "stream_end", FinishReason: "error", Error: "maximum context length exceeded"},
	)
	agent := newTestAgent(provider, nil, 0) // no compaction set
	history := []core.Message{core.NewUser("hi"), core.NewUser("there")}
	events := collect(t, agent.Run(context.Background(), history, nil))

	if provider.Calls() != 1 {
		t.Fatalf("provider calls = %d, want 1 (no retry)", provider.Calls())
	}
	end := lastAgentEnd(events)
	if end.FinishReason != "error" {
		t.Fatalf("AgentEnd = %+v, want error", end)
	}
	if end.Error != "context full — start a new session (/new)" {
		t.Fatalf("AgentEnd error = %q, want friendly overflow message", end.Error)
	}
}

func TestRunOverflowNonOverflowErrorNoRetry(t *testing.T) {
	provider := NewFakeProvider("fake",
		core.StreamEnd{Type: "stream_end", FinishReason: "error", Error: "upstream exploded"},
	)
	agent := newTestAgent(provider, nil, 0)
	agent.SetCompactionProvider(mockCompactionProvider{Provider: provider, Config: compactionConfig()})
	history := []core.Message{core.NewUser("hi"), core.NewUser("there")}
	events := collect(t, agent.Run(context.Background(), history, nil))

	if provider.Calls() != 1 {
		t.Fatalf("provider calls = %d, want 1 (non-overflow error, no retry)", provider.Calls())
	}
	end := lastAgentEnd(events)
	if end.FinishReason != "error" || end.Error != "upstream exploded" {
		t.Fatalf("AgentEnd = %+v, want error / upstream exploded", end)
	}
}

func TestRunOverflowRetryCap(t *testing.T) {
	// Two overflow scripts then success; the retry cap (1) must surface the second.
	provider := NewFakeProviderScripts("fake",
		[]core.ProviderStreamEvent{
			core.StreamEnd{Type: "stream_end", FinishReason: "error", Error: "maximum context length exceeded"},
		},
		[]core.ProviderStreamEvent{
			core.StreamEnd{Type: "stream_end", FinishReason: "error", Error: "maximum context length exceeded"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "ok"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)
	agent := newTestAgent(provider, nil, 0)
	agent.SetCompactionProvider(mockCompactionProvider{Provider: provider, Config: compactionConfig()})
	history := []core.Message{core.NewUser("hi"), core.NewUser("there")}
	events := collect(t, agent.Run(context.Background(), history, nil))

	if provider.Calls() != 2 {
		t.Fatalf("provider calls = %d, want 2 (retry cap reached)", provider.Calls())
	}
	end := lastAgentEnd(events)
	if end.FinishReason != "error" || !strings.Contains(end.Error, "context length") {
		t.Fatalf("AgentEnd = %+v, want error surfaced after retry cap", end)
	}
}

// TestRunOverflowNoRetryAfterContent verifies that an overflow error
// after response chunks were already streamed does not retry - the
// user saw the partial output and retrying would duplicate it.
func TestRunOverflowNoRetryAfterContent(t *testing.T) {
	provider := NewFakeProviderScripts("fake",
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "partial "},
			core.ResponseChunk{Type: "response_chunk", Content: "response"},
			core.StreamEnd{Type: "stream_end", FinishReason: "error", Error: "context length exceeded"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "should not appear"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)
	agent := newTestAgent(provider, nil, 0)
	agent.SetCompactionProvider(mockCompactionProvider{Provider: provider, Config: compactionConfig()})
	history := []core.Message{core.NewUser("hi")}
	events := collect(t, agent.Run(context.Background(), history, nil))

	if provider.Calls() != 1 {
		t.Fatalf("provider calls = %d, want 1 (no retry after content emitted)", provider.Calls())
	}
	end := lastAgentEnd(events)
	if end.FinishReason != "error" {
		t.Fatalf("AgentEnd finish = %q, want error", end.FinishReason)
	}
}

// modelRecorder is an Provider stub whose WithModel copies share one recording sink.
type modelRecorder struct {
	sink      *modelRecord
	modelName string
	delay     time.Duration
}

// modelRecord accumulates model names across concurrent Stream calls.
type modelRecord struct {
	mu     sync.Mutex
	models []string
}

func (r *modelRecord) add(model string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.models = append(r.models, model)
}

func (r *modelRecord) snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.models...)
}

func (p *modelRecorder) Stream(_ context.Context, _ []core.Message, _ []llm.ToolSchema) <-chan core.ProviderStreamEvent {
	if p.delay > 0 {
		time.Sleep(p.delay)
	}
	p.sink.add(p.modelName)
	events := make(chan core.ProviderStreamEvent, 2)
	events <- core.ResponseChunk{Type: "response_chunk", Content: "ok"}
	events <- core.StreamEnd{Type: "stream_end", FinishReason: "stop"}
	close(events)
	return events
}

func (p *modelRecorder) ModelName() string       { return p.modelName }
func (p *modelRecorder) SetThinkingLevel(string) {}
func (p *modelRecorder) WithThinkingLevel(string) Provider {
	return p
}
func (p *modelRecorder) ListModels() ([]string, error)     { return nil, nil }
func (p *modelRecorder) ModelInfo() (llm.ModelInfo, error) { return llm.ModelInfo{}, nil }

func (p *modelRecorder) WithModel(model string) Provider {
	cp := *p
	cp.modelName = model
	return &cp
}

// TestConcurrentRunsServeTheirOwnModel pins the concurrency contract.
func TestConcurrentRunsServeTheirOwnModel(t *testing.T) {
	sink := &modelRecord{}
	base := &modelRecorder{sink: sink, modelName: "base-model", delay: 20 * time.Millisecond}
	a := newTestAgent(base, nil, 2)

	ctx := context.Background()
	messages := []core.Message{core.NewUser("hi")}
	first := a.RunWithProvider(ctx, a.Provider().WithModel("model-a"), messages, nil)
	second := a.RunWithProvider(ctx, a.Provider().WithModel("model-b"), messages, nil)
	if first == nil || second == nil {
		t.Fatalf("concurrent runs must each get a non-nil event channel")
	}
	collect(t, first)
	collect(t, second)

	got := sink.snapshot()
	sort.Strings(got)
	want := []string{"model-a", "model-b"}
	if len(got) != 2 {
		t.Fatalf("streams served = %v, want exactly %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("streams served = %v, want %v (each run must serve its own model)", got, want)
		}
	}
}

// TestRunNonNilWhileRunActive pins the regression: Run used to return nil when a run
// was active, and a server goroutine ranging over the nil channel hung forever.
func TestRunNonNilWhileRunActive(t *testing.T) {
	sink := &modelRecord{}
	p := &modelRecorder{sink: sink, modelName: "m", delay: 50 * time.Millisecond}
	a := newTestAgent(p, nil, 2)

	ctx := context.Background()
	first := a.Run(ctx, []core.Message{core.NewUser("one")}, nil)
	second := a.Run(ctx, []core.Message{core.NewUser("two")}, nil)
	if first == nil || second == nil {
		t.Fatalf("Run must always return a non-nil channel")
	}
	collect(t, first)
	collect(t, second)

	if got := len(sink.snapshot()); got != 2 {
		t.Fatalf("provider calls = %d, want 2", got)
	}
}

// modeCaptureLoop records the mode, acting mode and tool list a run was offered.
type modeCaptureLoop struct {
	mode      string
	acting    string
	tools     map[string]core.Tool
	agentName string
}

func (l *modeCaptureLoop) Run(_ context.Context, opts LoopOptions) error {
	l.mode = opts.Mode
	l.acting = opts.ActingMode
	l.tools = opts.Tools
	l.agentName = opts.AgentName
	opts.Events <- core.AgentStart{Type: "agent_start"}
	opts.Events <- core.AgentEnd{Type: "agent_end", FinishReason: "stop"}
	return nil
}

// sessionModeStore answers SessionMode from a fixed mode table; the rest of the store
// interface is unused by the mode read.
type sessionModeStore struct {
	StoreProvider
	modes map[string]string
}

func (s sessionModeStore) SessionMode(_ context.Context, id string) (string, error) {
	return s.modes[id], nil
}

// TestRunModeFollowsTheAgentAndItsSession pins the mode contract on the agent: a run
// with no session uses the agent's current mode, a run against a session uses the mode
// that chat recorded at creation, and changing the agent's mode never rewrites an
// existing chat's mode.
func TestRunModeFollowsTheAgentAndItsSession(t *testing.T) {
	provider := NewFakeProvider("fake")
	store := sessionModeStore{modes: map[string]string{"s-old": ModeOneTool, "s-new": ModeNormal}}
	ag := NewAgent(provider, nil, 0)
	loop := &modeCaptureLoop{}
	ag.SetLoopProvider(loop)
	ag.SetSessionStore(store)
	ag.SetMode(ModeNormal)

	collect(t, ag.Run(context.Background(), []core.Message{core.NewUser("hi")}, nil))
	if loop.mode != ModeNormal {
		t.Fatalf("one-shot run mode = %q, want the agent's normal", loop.mode)
	}
	oldCtx := WithSessionID(context.Background(), "s-old")
	collect(t, ag.Run(oldCtx, []core.Message{core.NewUser("hi")}, nil))
	if loop.mode != ModeOneTool {
		t.Fatalf("old chat run mode = %q, want its recorded one-tool", loop.mode)
	}
	newCtx := WithSessionID(context.Background(), "s-new")
	collect(t, ag.Run(newCtx, []core.Message{core.NewUser("hi")}, nil))
	if loop.mode != ModeNormal {
		t.Fatalf("new chat run mode = %q, want its recorded normal", loop.mode)
	}

	// Changing the agent's mode leaves both chats on their recorded modes; a
	// sessionless run follows the new agent mode.
	ag.SetMode(ModeOneTool)
	collect(t, ag.Run(oldCtx, []core.Message{core.NewUser("hi")}, nil))
	if loop.mode != ModeOneTool {
		t.Fatalf("old chat after agent flip = %q, want one-tool", loop.mode)
	}
	collect(t, ag.Run(newCtx, []core.Message{core.NewUser("hi")}, nil))
	if loop.mode != ModeNormal {
		t.Fatalf("new chat after agent flip = %q, want its recorded normal", loop.mode)
	}
	collect(t, ag.Run(context.Background(), []core.Message{core.NewUser("hi")}, nil))
	if loop.mode != ModeOneTool {
		t.Fatalf("one-shot after agent flip = %q, want one-tool", loop.mode)
	}
}

// TestNewFromContextCarriesTheAgentMode pins the mode ride: the host stamps the mode on
// the Context so a serving channel's own agent runs in the same mode as the host agent.
func TestNewFromContextCarriesTheAgentMode(t *testing.T) {
	one := NewFromContext(&Context{AgentMode: ModeOneTool}, AgentOptions{})
	if one.Mode() != ModeOneTool {
		t.Errorf("Context AgentMode one-tool -> agent mode %q, want one-tool", one.Mode())
	}
	absent := NewFromContext(&Context{}, AgentOptions{})
	if absent.Mode() != ModeNormal {
		t.Errorf("absent Context AgentMode -> agent mode %q, want normal", absent.Mode())
	}
}

// TestNewFromContextCarriesTheAgentName pins the name ride: the host stamps the secondary
// agent home's folder name on the Context, the agent carries it, and the run hands it to
// the loop so the prompt can open with it. An empty name stays empty for the main agent.
func TestNewFromContextCarriesTheAgentName(t *testing.T) {
	scout := NewFromContext(&Context{AgentName: "scout"}, AgentOptions{})
	if scout.AgentName() != "scout" {
		t.Errorf("Context AgentName -> agent name %q, want scout", scout.AgentName())
	}
	mainAg := NewFromContext(&Context{}, AgentOptions{})
	if mainAg.AgentName() != "" {
		t.Errorf("absent Context AgentName -> agent name %q, want empty", mainAg.AgentName())
	}

	loop := &modeCaptureLoop{}
	scout.SetLoopProvider(loop)
	collect(t, scout.RunWithProvider(context.Background(), NewFakeProvider("fake"),
		[]core.Message{core.NewUser("hi")}, nil))
	if loop.agentName != "scout" {
		t.Errorf("run handed the loop agent name %q, want scout", loop.agentName)
	}
	mainLoop := &modeCaptureLoop{}
	mainAg.SetLoopProvider(mainLoop)
	collect(t, mainAg.RunWithProvider(context.Background(), NewFakeProvider("fake"),
		[]core.Message{core.NewUser("hi")}, nil))
	if mainLoop.agentName != "" {
		t.Errorf("main run handed the loop agent name %q, want empty", mainLoop.agentName)
	}
}
