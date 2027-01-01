package loop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/agent/testutil"

	"github.com/EndoTheDev/omega/core"
)

// Compile-time assertions.
var _ agent.LoopProvider = Loop{}
var _ agent.Plugin = (*Plugin)(nil)

// TestLoopBasic verifies the loop runs a simple one-turn conversation.
func TestLoopBasic(t *testing.T) {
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
			Events:   events,
		})
	}()

	var got []string
	for e := range events {
		switch v := e.(type) {
		case core.AgentStart:
			got = append(got, "agent_start")
		case core.TurnStart:
			got = append(got, "turn_start")
		case core.StreamEvent:
			switch v.Event.(type) {
			case core.ResponseChunk:
				got = append(got, "response_chunk")
			case core.StreamEnd:
				got = append(got, "stream_end")
			}
		case core.AgentEnd:
			got = append(got, "agent_end")
			if v.FinishReason != "stop" {
				t.Errorf("FinishReason = %s, want stop", v.FinishReason)
			}
		}
	}

	want := []string{"agent_start", "turn_start", "response_chunk", "stream_end", "agent_end"}
	if len(got) != len(want) {
		t.Fatalf("event count = %d, want %d (got %v)", len(got), len(want), got)
	}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("event %d = %s, want %s", i, got[i], w)
		}
	}
}

// TestLoopNilProvider verifies the loop handles a nil provider gracefully.
func TestLoopNilProvider(t *testing.T) {
	events := make(chan core.Event, 64)
	go func() {
		defer close(events)
		Loop{}.Run(context.Background(), agent.LoopOptions{
			Provider: nil,
			Messages: []core.Message{core.NewUser("hi")},
			Events:   events,
		})
	}()

	for e := range events {
		if end, ok := e.(core.AgentEnd); ok {
			if end.FinishReason != "error" {
				t.Errorf("FinishReason = %s, want error", end.FinishReason)
			}
			if end.Error != "no provider configured" {
				t.Errorf("Error = %s, want 'no provider configured'", end.Error)
			}
			return
		}
	}
	t.Fatal("expected AgentEnd event")
}

// TestPluginMount verifies the plugin sets ctx.Loop.
func TestPluginMount(t *testing.T) {
	p := NewPlugin()
	if p.Name() != "agent-loop" {
		t.Errorf("Name = %q, want %q", p.Name(), "agent-loop")
	}
	provides := p.Provides()
	if len(provides) != 1 || provides[0] != "loop" {
		t.Errorf("Provides = %v, want [loop]", provides)
	}

	ctx := &core.Context{}
	if _, err := agent.MountAllAPI([]agent.Plugin{p}, ctx, nil, nil); err != nil {
		t.Fatalf("api mount: %v", err)
	}
	if ctx.Services().Resolve("loop") == nil {
		t.Fatal("ctx.Loop not set after Mount")
	}
}

// TestLoopWithToolCalls verifies a two-turn loop with a tool call.
func TestLoopWithToolCalls(t *testing.T) {
	provider := testutil.NewScripts[agent.Provider]("test",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "echo", Arguments: map[string]any{"msg": "hi"}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "done"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)

	tools := map[string]core.Tool{
		"echo": {
			Description: "Echo back",
			Parameters:  map[string]any{"type": "object", "properties": map[string]any{"msg": map[string]any{"type": "string"}}},
			Run: func(_ context.Context, args map[string]any) (string, error) {
				msg, _ := args["msg"].(string)
				return msg, nil
			},
		},
	}

	events := make(chan core.Event, 64)
	go func() {
		defer close(events)
		Loop{}.Run(context.Background(), agent.LoopOptions{
			Provider: provider,
			Messages: []core.Message{core.NewUser("go")},
			Tools:    tools,
			Events:   events,
		})
	}()

	var got []string
	for e := range events {
		switch v := e.(type) {
		case core.AgentEnd:
			got = append(got, "agent_end")
			if v.Turns != 2 {
				t.Errorf("Turns = %d, want 2", v.Turns)
			}
			if v.FinishReason != "stop" {
				t.Errorf("FinishReason = %s, want stop", v.FinishReason)
			}
		}
	}
	if len(got) == 0 {
		t.Fatal("no events received")
	}
}

// TestLoopDeniedTool pins the run-scoped tool deny (agent.WithDeniedTools): a
// provider-merged registry drops the denied name BEFORE the model sees schemas or
// dispatch - a memory tool riding a ToolProvider vanishes for a denied run, and a tool
// the model still cannot help calling errors as an IsError result instead of executing.
func TestLoopDeniedTool(t *testing.T) {
	provider := testutil.NewScripts[agent.Provider]("test",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "memory", Arguments: map[string]any{"action": "add"}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "done"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)

	// memory rides a PROVIDER (the real mount shape): filtering the caller's Tools map.
	providerTools := map[string]core.Tool{
		"memory": {
			Description: "Save a memory",
			Run: func(_ context.Context, _ map[string]any) (string, error) {
				t.Fatal("the denied tool executed")
				return "", nil
			},
		},
	}

	events := make(chan core.Event, 64)
	ctx := agent.WithDeniedTools(context.Background(), "memory")
	go func() {
		defer close(events)
		Loop{}.Run(ctx, agent.LoopOptions{
			Provider: provider,
			Messages: []core.Message{core.NewUser("go")},
			Tools:    map[string]core.Tool{},
			ToolProviders: []core.ToolProvider{
				core.DefaultToolProvider{ToolsMap: providerTools},
			},
			Events: events,
		})
	}()

	sawResult := false
	for e := range events {
		if te, ok := e.(core.ToolResultEvent); ok {
			sawResult = true
			if !te.Message.IsError {
				t.Errorf("denied tool result not an error: %+v", te.Message)
			}
		}
	}
	if !sawResult {
		t.Fatal("no tool result event - the call path never ran")
	}
}

// TestLoopToolless pins the toolless run (agent.WithToolless): the merged registry -
// the caller's map PLUS every tool provider's contribution - is replaced wholesale, so
// a side-effectful tool (delegate.task is the live case: the title turn spawned real
// subagents) is absent from the schema list and the dispatch map, and a model that
// still cannot help calling it errors as an IsError result instead of executing.
func TestLoopToolless(t *testing.T) {
	provider := testutil.NewScripts[agent.Provider]("test",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "delegate.task", Arguments: map[string]any{"goal": "spawn"}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "done"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)

	providerTools := map[string]core.Tool{
		"delegate.task": {
			Description: "Delegate a task",
			Run: func(_ context.Context, _ map[string]any) (string, error) {
				t.Fatal("the toolless run executed a tool")
				return "", nil
			},
		},
	}
	callerTools := map[string]core.Tool{
		"shell": {
			Description: "Run a shell command",
			Run: func(_ context.Context, _ map[string]any) (string, error) {
				t.Fatal("the toolless run executed a tool")
				return "", nil
			},
		},
	}

	events := make(chan core.Event, 64)
	ctx := agent.WithToolless(context.Background())
	go func() {
		defer close(events)
		Loop{}.Run(ctx, agent.LoopOptions{
			Provider: provider,
			Messages: []core.Message{core.NewUser("go")},
			Tools:    callerTools,
			ToolProviders: []core.ToolProvider{
				core.DefaultToolProvider{ToolsMap: providerTools},
			},
			Events: events,
		})
	}()

	sawError := false
	for e := range events {
		if te, ok := e.(core.ToolResultEvent); ok {
			sawError = true
			if !te.Message.IsError {
				t.Errorf("toolless run result not an error: %+v", te.Message)
			}
		}
	}
	if !sawError {
		t.Fatal("no tool result event - the call path never ran")
	}
}

// fixedToolSet is the pinned plugin-shaped tool set both determinism tests mount. Tool
// names are deliberately NOT alphabetical in declaration order, so only the sort can
// make them alphabetical on the wire.
func fixedToolSet() map[string]core.Tool {
	return map[string]core.Tool{
		"shell.run": {
			Description: "Run a shell command",
			Parameters:  map[string]any{"type": "object", "properties": map[string]any{"command": map[string]any{"type": "string"}}},
			Run:         func(_ context.Context, _ map[string]any) (string, error) { return "ok", nil },
		},
		"memory": {
			Description: "Domain tool",
			Actions:     []core.ToolAction{{Name: "add"}, {Name: "remove"}},
			Parameters:  map[string]any{"type": "object", "properties": map[string]any{"action": map[string]any{"type": "string"}}},
			Run:         func(_ context.Context, _ map[string]any) (string, error) { return "ok", nil },
		},
		"files.read": {
			Description: "Read a file",
			Parameters:  map[string]any{"type": "object", "properties": map[string]any{"path": map[string]any{"type": "string"}}},
			Run:         func(_ context.Context, _ map[string]any) (string, error) { return "ok", nil },
		},
		"kanban": {
			Description: "Board ops",
			Run:         func(_ context.Context, _ map[string]any) (string, error) { return "ok", nil },
		},
		"cron": {
			Description: "Scheduled prompts",
			Run:         func(_ context.Context, _ map[string]any) (string, error) { return "ok", nil },
		},
		"delegate.task": {
			Description: "Spawn a subagent",
			Run:         func(_ context.Context, _ map[string]any) (string, error) { return "ok", nil },
		},
		"skills": {
			Description: "Skill inventory",
			Run:         func(_ context.Context, _ map[string]any) (string, error) { return "ok", nil },
		},
	}
}

// TestToolSchemasDeterministicJSON pins the sort in toolSchemas: five serializations of
// the same tool map are byte-identical, and the names arrive in sorted order. Without
// the sort the map's randomized range order rotates the list from call to call, and the
// tools[] block - the wire's largest stable prefix - diverges at its first tool, which
// drops the provider's prompt-cache hit back to the system prompt alone.
func TestToolSchemasDeterministicJSON(t *testing.T) {
	tools := fixedToolSet()

	var first []byte
	var firstNames []string
	for i := 0; i < 5; i++ {
		schemas := toolSchemas(tools)
		if len(schemas) != len(tools) {
			t.Fatalf("call %d: schemas = %d, want %d", i, len(schemas), len(tools))
		}
		names := make([]string, len(schemas))
		for j, s := range schemas {
			names[j] = s.Name
		}
		if !sort.StringsAreSorted(names) {
			t.Fatalf("call %d: tool names not sorted: %v", i, names)
		}
		raw, err := json.Marshal(schemas)
		if err != nil {
			t.Fatalf("call %d: marshal: %v", i, err)
		}
		if i == 0 {
			first, firstNames = raw, names
			continue
		}
		if !bytes.Equal(first, raw) {
			t.Fatalf("call %d: tools[] JSON differs from call 0\n first: %s\n call %d: %s", i, first, i, raw)
		}
		if !reflect.DeepEqual(firstNames, names) {
			t.Fatalf("call %d: order %v != call 0 order %v", i, names, firstNames)
		}
	}
}

// recordingProvider wraps a Provider and records the tools argument of every Stream.
type recordingProvider struct {
	agent.Provider
	toolsJSON [][]byte
	toolsAddr []uintptr
}

func (r *recordingProvider) Stream(ctx context.Context, messages []core.Message, tools []core.ToolSchema) <-chan core.ProviderStreamEvent {
	raw, err := json.Marshal(tools)
	if err != nil {
		panic(err)
	}
	r.toolsJSON = append(r.toolsJSON, raw)
	r.toolsAddr = append(r.toolsAddr, reflect.ValueOf(tools).Pointer())
	return r.Provider.Stream(ctx, messages, tools)
}

// TestLoopToolsBlockStableAcrossTurns pins the HOIST and the sort at the
// real path (agent_loop.go's turn loop -> Provider.Stream):
//
// every turn of a multi-turn run hands the provider byte-identical
//
//	tools[] JSON (the prefix a cache can reuse),
//
// every turn hands it the SAME backing array - the schema list is
//
//	computed once per Run, not re-derived per turn,
//
// a second run over the same tool map produces the same bytes again
//
//	(determinism does not depend on run-time state).
func TestLoopToolsBlockStableAcrossTurns(t *testing.T) {
	tools := fixedToolSet()

	run := func(t *testing.T) *recordingProvider {
		t.Helper()
		inner := testutil.NewScripts[agent.Provider]("test",
			[]core.ProviderStreamEvent{
				core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "shell.run", Arguments: map[string]any{"command": "true"}}},
				core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
			},
			[]core.ProviderStreamEvent{
				core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c2", Name: "cron", Arguments: map[string]any{}}},
				core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
			},
			[]core.ProviderStreamEvent{
				core.ResponseChunk{Type: "response_chunk", Content: "done"},
				core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
			},
		)
		rec := &recordingProvider{Provider: inner}

		events := make(chan core.Event, 64)
		done := make(chan error, 1)
		go func() {
			defer close(events)
			done <- Loop{}.Run(context.Background(), agent.LoopOptions{
				Provider: rec,
				Messages: []core.Message{core.NewUser("go")},
				Tools:    tools,
				Events:   events,
			})
		}()
		for range events {
		}
		if err := <-done; err != nil {
			t.Fatalf("run: %v", err)
		}
		return rec
	}

	first := run(t)
	if len(first.toolsJSON) != 3 {
		t.Fatalf("turns = %d, want 3", len(first.toolsJSON))
	}
	for i, raw := range first.toolsJSON {
		var got []core.ToolSchema
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatalf("turn %d: unmarshal tools[]: %v", i, err)
		}
		names := make([]string, len(got))
		for j, s := range got {
			names[j] = s.Name
		}
		if !sort.StringsAreSorted(names) {
			t.Fatalf("turn %d: wire tool order not sorted: %v", i, names)
		}
	}
	for i := 1; i < len(first.toolsJSON); i++ {
		if !bytes.Equal(first.toolsJSON[0], first.toolsJSON[i]) {
			t.Fatalf("turn %d tools[] differs from turn 0\n turn 0: %s\n turn %d: %s", i, first.toolsJSON[0], i, first.toolsJSON[i])
		}
		if first.toolsAddr[i] != first.toolsAddr[0] {
			t.Fatalf("turn %d tools slice re-allocated (addr %x != %x) - schema list not hoisted out of the turn loop", i, first.toolsAddr[i], first.toolsAddr[0])
		}
	}

	second := run(t)
	if !bytes.Equal(first.toolsJSON[0], second.toolsJSON[0]) {
		t.Fatalf("tools[] differs across runs\n run 1: %s\n run 2: %s", first.toolsJSON[0], second.toolsJSON[0])
	}
}

// systemPromptFor runs one turn with the given builder and returns the system message the
// provider was handed.
func systemPromptFor(t *testing.T, pb agent.PromptBuilder) string {
	t.Helper()
	provider := testutil.New[agent.Provider]("test",
		core.ResponseChunk{Type: "response_chunk", Content: "ok"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	)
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
	drainEvents(t, events)
	if len(provider.LastMessages) == 0 {
		t.Fatal("no messages recorded by the provider")
	}
	sys, ok := provider.LastMessages[0].(core.System)
	if !ok {
		t.Fatalf("first message = %T, want core.System", provider.LastMessages[0])
	}
	return sys.Content
}

// TestPromptReachesTheWireAsBuilt pins the loop's one job on the prompt: the system
// message is the builder's text, byte for byte. The loop appends no block of its own, so
// a builder that states a rule states it once, where it wrote it.
func TestPromptReachesTheWireAsBuilt(t *testing.T) {
	pb := &mockPromptBuilder{prompt: "You are a test agent.\n\n- Shared line.\n- Builder-only line.\n"}

	if sys := systemPromptFor(t, pb); sys != pb.prompt {
		t.Errorf("system prompt = %q, want the builder's text unchanged", sys)
	}
}

// TestToolRunCannotMutateTheEventArguments pins the loop seam's argument copy: delegate and
// web stamp "action" into their own args in place, and the tool-call event carrying that
// same map is marshalled by the SSE encoder on its own goroutine. A tool must only ever see
// a detached copy, so the event's map has to read back exactly as the provider minted it.
func TestToolRunCannotMutateTheEventArguments(t *testing.T) {
	provider := testutil.NewScripts[agent.Provider]("test",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{
				ID:        "c1",
				Name:      "stamp",
				Arguments: map[string]any{"msg": "hi", "nested": map[string]any{"keep": "yes"}},
			}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "done"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)

	var sawMutation bool
	tools := map[string]core.Tool{
		"stamp": {
			Description: "stamps its args in place",
			Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
			Run: func(_ context.Context, args map[string]any) (string, error) {
				args["action"] = "mutated"
				args["msg"] = "clobbered"
				if nested, ok := args["nested"].(map[string]any); ok {
					nested["keep"] = "no"
				}
				sawMutation = true
				return "ok", nil
			},
		},
	}

	events := make(chan core.Event, 64)
	go func() {
		defer close(events)
		Loop{}.Run(context.Background(), agent.LoopOptions{
			Provider: provider,
			Messages: []core.Message{core.NewUser("go")},
			Tools:    tools,
			Events:   events,
		})
	}()

	var streamed []core.ToolCallEvent
	for e := range events {
		if se, ok := e.(core.StreamEvent); ok {
			if tc, ok := se.Event.(core.ToolCallEvent); ok {
				streamed = append(streamed, tc)
			}
		}
	}

	if !sawMutation {
		t.Fatal("the tool never ran - the copy is untested")
	}
	if len(streamed) != 1 {
		t.Fatalf("streamed %d tool-call events, want 1", len(streamed))
	}
	want := map[string]any{"msg": "hi", "nested": map[string]any{"keep": "yes"}}
	if got := streamed[0].ToolCall.Arguments; !reflect.DeepEqual(got, want) {
		t.Errorf("streamed tool-call arguments = %#v, want %#v (the tool mutated the event's map)", got, want)
	}
}

// TestPromptCarriesNoExtensionBlock pins the other half: a builder that names no
// extension line gets no "## Extension Guidelines" heading on the wire. The loop never
// writes one, so an empty block cannot appear.
func TestPromptCarriesNoExtensionBlock(t *testing.T) {
	pb := &mockPromptBuilder{prompt: "You are a test agent.\n"}

	if sys := systemPromptFor(t, pb); strings.Contains(sys, "## Extension Guidelines") {
		t.Errorf("an extension-guidelines block the builder did not write reached the wire:\n%s", sys)
	}
}

// runOneToolResult drives one tool call through the loop and returns the result the chat
// would carry. ctx carries the run seams (session folder, token limit) under test.
func runOneToolResult(t *testing.T, ctx context.Context, output string, maxToolOutput int) core.ToolResult {
	t.Helper()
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
			Description: "Returns the scripted output",
			Parameters:  map[string]any{"type": "object"},
			Run: func(context.Context, map[string]any) (string, error) {
				return output, nil
			},
		},
	}
	events := make(chan core.Event, 64)
	go func() {
		defer close(events)
		Loop{}.Run(ctx, agent.LoopOptions{
			Provider:      provider,
			Messages:      []core.Message{core.NewUser("go")},
			Tools:         tools,
			MaxToolOutput: maxToolOutput,
			Events:        events,
		})
	}()
	for e := range events {
		if tre, ok := e.(core.ToolResultEvent); ok {
			return tre.Message
		}
	}
	t.Fatal("no ToolResultEvent received")
	return core.ToolResult{}
}

// TestToolResultAboveLimitGoesToChatFolder: a result over the run's token limit never
// reaches the chat as text. The chat keeps a pointer naming a file in the chat's own
// folder, and the file holds the full result.
func TestToolResultAboveLimitGoesToChatFolder(t *testing.T) {
	dir := t.TempDir()
	output := "FULL-RESULT " + strings.Repeat("x", 4000)
	ctx := agent.WithSessionID(context.Background(), "chat-1")
	ctx = agent.WithChatFilesDir(ctx, dir)
	ctx = agent.WithToolResultTokens(ctx, 10) // 10 estimated tokens = 40 chars

	got := runOneToolResult(t, ctx, output, 0)

	if strings.Contains(got.Content, "FULL-RESULT") || strings.Contains(got.Content, strings.Repeat("x", 40)) {
		t.Fatalf("tool result reached the chat as text: %q", got.Content)
	}
	wantPath := filepath.Join(dir, "result-1.txt")
	if !strings.Contains(got.Content, wantPath) {
		t.Fatalf("tool result = %q, want the pointer to name %s", got.Content, wantPath)
	}
	if !strings.Contains(got.Content, fmt.Sprintf("(%d bytes, %d line", len(output), 1)) {
		t.Fatalf("tool result = %q, want the pointer to name the size %d and its line count", got.Content, len(output))
	}
	saved, err := os.ReadFile(wantPath)
	if err != nil {
		t.Fatalf("read the result file: %v", err)
	}
	if string(saved) != output {
		t.Errorf("result file holds %d bytes, want the full %d", len(saved), len(output))
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Errorf("chat folder entries = %v err %v, want exactly one result file", entries, err)
	}
}

// TestToolResultBelowLimitUnchanged: under the token limit the result enters the chat
// byte for byte.
func TestToolResultBelowLimitUnchanged(t *testing.T) {
	dir := t.TempDir()
	output := "small result"
	ctx := agent.WithSessionID(context.Background(), "chat-1")
	ctx = agent.WithChatFilesDir(ctx, dir)
	ctx = agent.WithToolResultTokens(ctx, 4000)

	got := runOneToolResult(t, ctx, output, 0)

	if got.Content != output {
		t.Errorf("tool result = %q, want %q unchanged", got.Content, output)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read the chat folder: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("chat folder holds %d files, want none below the limit", len(entries))
	}
}

// TestToolResultWithoutChatFolderKeepsShortenedResult: an unsaved chat has no folder, so a
// large result stays shortened in the chat through the older character truncation.
func TestToolResultWithoutChatFolderKeepsShortenedResult(t *testing.T) {
	output := "FULL-RESULT " + strings.Repeat("x", 4000)
	ctx := agent.WithSessionID(context.Background(), "unpersisted")
	ctx = agent.WithToolResultTokens(ctx, 10)
	ctx = agent.WithChatFilesDir(ctx, "") // no stored chat, no folder

	got := runOneToolResult(t, ctx, output, 100)

	if !strings.Contains(got.Content, "... [truncated") {
		t.Fatalf("tool result = %q, want the old truncation note", got.Content)
	}
	if len(got.Content) >= len(output) {
		t.Errorf("tool result is %d bytes, want it shortened below the %d-byte result", len(got.Content), len(output))
	}
}

// captureLoop records the run context the agent hands the loop, then ends the run.
type captureLoop struct {
	ctx context.Context
}

func (c *captureLoop) Run(ctx context.Context, _ agent.LoopOptions) error {
	c.ctx = ctx
	return nil
}

// fakeChatFiles answers the session id it was asked for and the folder to use.
type fakeChatFiles struct {
	dir string
	id  string
}

func (f *fakeChatFiles) ChatFilesDir(sessionID string) string {
	f.id = sessionID
	return f.dir
}

// TestRunContextCarriesResultLimitAndChatFolder: the agent's run boundary is what puts the
// token limit and the chat's folder on the loop's context, one lookup per run.
func TestRunContextCarriesResultLimitAndChatFolder(t *testing.T) {
	provider := testutil.New[agent.Provider]("test",
		core.ResponseChunk{Type: "response_chunk", Content: "hello"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	)
	sink := &captureLoop{}
	files := &fakeChatFiles{dir: filepath.Join(t.TempDir(), "chat-9")}
	a := agent.NewAgent(provider, nil, 1)
	a.SetLoopProvider(sink)
	a.SetMaxToolResultTokens(4000)
	a.SetChatFilesResolver(files)

	ctx := agent.WithSessionID(context.Background(), "chat-9")
	for range a.Run(ctx, []core.Message{core.NewUser("hi")}, nil) {
	}
	if sink.ctx == nil {
		t.Fatal("the loop never ran")
	}
	if got := agent.ToolResultTokensFromContext(sink.ctx); got != 4000 {
		t.Errorf("run token limit = %d, want 4000", got)
	}
	if got := agent.ChatFilesDirFromContext(sink.ctx); got != files.dir {
		t.Errorf("run chat folder = %q, want %q", got, files.dir)
	}
	if files.id != "chat-9" {
		t.Errorf("resolver asked for session %q, want chat-9", files.id)
	}
}

// shellProviders is the mounted tool set the mode tests run over: the terminal
// capsule's four shell tools beside skills.read and files.read.
func shellProviders() []core.ToolProvider {
	shell := moduleTools{module: "terminal", tools: map[string]core.Tool{
		"shell.run":  {Description: "run", Run: func(context.Context, map[string]any) (string, error) { return "", nil }},
		"shell.list": {Description: "list", Run: func(context.Context, map[string]any) (string, error) { return "", nil }},
		"shell.read": {Description: "read", Run: func(context.Context, map[string]any) (string, error) { return "", nil }},
		"shell.kill": {Description: "kill", Run: func(context.Context, map[string]any) (string, error) { return "", nil }},
	}}
	return append([]core.ToolProvider{shell}, capsuleProviders()...)
}

// runModeSchemaNames runs one turn in mode and returns the sorted tool names the
// provider was offered plus the prompt builder's fold.
func runModeSchemaNames(t *testing.T, mode string) ([]string, []string) {
	t.Helper()
	provider := testutil.New[agent.Provider]("fake", core.StreamEnd{Type: "stream_end", FinishReason: "stop"})
	pb := &mockPromptBuilder{prompt: "system"}
	infos := []core.ExtensionInfo{{Name: "tools", ToolList: []core.ToolInfo{
		{Name: "shell.run"}, {Name: "shell.list"}, {Name: "shell.read"}, {Name: "shell.kill"},
		{Name: "skills.read"}, {Name: "files.read"},
	}}}
	events := make(chan core.Event, 64)
	go func() {
		defer close(events)
		Loop{}.Run(context.Background(), agent.LoopOptions{
			Provider:       provider,
			Messages:       []core.Message{core.NewUser("hi")},
			ToolProviders:  shellProviders(),
			ExtensionInfos: infos,
			PromptBuilder:  pb,
			Mode:           mode,
			Events:         events,
		})
	}()
	drainEvents(t, events)
	names := make([]string, 0, len(provider.LastTools))
	for _, schema := range provider.LastTools {
		names = append(names, schema.Name)
	}
	sort.Strings(names)
	return names, pb.lastOpts.DisabledTools
}

// TestLoopOneToolModeOffersOnlyShellTools pins the one-tool cut on the FINISHED set: with
// no view tool registered the run offers exactly the shell family (agent.OneToolTools),
// the other tools vanish from the wire, and the same names ride the prompt fold.
func TestLoopOneToolModeOffersOnlyShellTools(t *testing.T) {
	names, fold := runModeSchemaNames(t, agent.ModeOneTool)
	want := append([]string(nil), agent.OneToolTools...)
	sort.Strings(want)
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("one-tool schemas = %v, want exactly %v", names, want)
	}
	folded := map[string]bool{}
	for _, name := range fold {
		folded[name] = true
	}
	for _, cut := range []string{"skills.read", "files.read"} {
		if !folded[cut] {
			t.Errorf("prompt fold = %v, want %s marked disabled", fold, cut)
		}
	}
	for _, kept := range want {
		if folded[kept] {
			t.Errorf("prompt fold = %v, must not fold the kept shell tool %s", fold, kept)
		}
	}
}

// TestLoopOneToolModeOffersShellAndView: with the view tool registered the one-tool cut
// keeps it beside the shell family and folds every other selected tool.
func TestLoopOneToolModeOffersShellAndView(t *testing.T) {
	provider := testutil.New[agent.Provider]("fake", core.StreamEnd{Type: "stream_end", FinishReason: "stop"})
	view := moduleTools{module: "files", tools: map[string]core.Tool{
		agent.ViewToolName: {Description: "view", Run: func(context.Context, map[string]any) (string, error) { return "", nil }},
	}}
	events := make(chan core.Event, 64)
	go func() {
		defer close(events)
		Loop{}.Run(context.Background(), agent.LoopOptions{
			Provider:      provider,
			Messages:      []core.Message{core.NewUser("hi")},
			ToolProviders: append([]core.ToolProvider{view}, shellProviders()...),
			Mode:          agent.ModeOneTool,
			Events:        events,
		})
	}()
	drainEvents(t, events)
	names := make([]string, 0, len(provider.LastTools))
	for _, schema := range provider.LastTools {
		names = append(names, schema.Name)
	}
	sort.Strings(names)
	want := append(append([]string(nil), agent.OneToolTools...), agent.ViewToolName)
	sort.Strings(want)
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("one-tool schemas = %v, want exactly %v", names, want)
	}
}

// TestLoopNormalModeKeepsTheSelectedTools pins that normal mode (and an absent mode)
// leaves the tool list exactly as the deny fold and gate cut left it.
func TestLoopNormalModeKeepsTheSelectedTools(t *testing.T) {
	want := []string{"files.read", "shell.kill", "shell.list", "shell.read", "shell.run", "skills.read"}
	for _, mode := range []string{agent.ModeNormal, ""} {
		names, fold := runModeSchemaNames(t, mode)
		if !reflect.DeepEqual(names, want) {
			t.Errorf("mode %q: schemas = %v, want %v", mode, names, want)
		}
		if len(fold) != 0 {
			t.Errorf("mode %q: prompt fold = %v, want none", mode, fold)
		}
	}
}

// failingSink persists nothing and answers every save with one error.
type failingSink struct{ err error }

func (s *failingSink) AppendTurnMessage(context.Context, core.Message) error {
	return s.err
}

// TestRunEndsOnAFailedSave: a save the store cannot take ends the run with an error the
// chat can show, before the provider is asked for a second turn.
func TestRunEndsOnAFailedSave(t *testing.T) {
	boom := errors.New("disk I/O error")
	ctx := agent.WithTurnSink(context.Background(), &failingSink{err: boom})
	prov := testutil.NewScripts[agent.Provider]("test", []core.ProviderStreamEvent{
		core.ResponseChunk{Type: "response_chunk", Content: "one"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	}, []core.ProviderStreamEvent{
		core.ResponseChunk{Type: "response_chunk", Content: "two"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	})
	events := make(chan core.Event, 64)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = Loop{}.Run(ctx, agent.LoopOptions{
			Provider: prov,
			Messages: []core.Message{core.NewUser("hi")},
			Events:   events,
		})
		close(events)
	}()
	var ends []core.AgentEnd
	for e := range events {
		if end, ok := e.(core.AgentEnd); ok {
			ends = append(ends, end)
		}
	}
	<-done
	if len(ends) != 1 {
		t.Fatalf("agent_end count = %d, want 1: %+v", len(ends), ends)
	}
	if ends[0].FinishReason != "error" {
		t.Fatalf("finish reason = %q, want error", ends[0].FinishReason)
	}
	if !strings.Contains(ends[0].Error, "disk I/O error") {
		t.Fatalf("error does not name the cause: %q", ends[0].Error)
	}
	if got := prov.Calls(); got != 1 {
		t.Fatalf("provider calls = %d, want 1: the run must end before a second turn", got)
	}
}

// TestRunEndsOnAFailedInputSave: the run's own input is the first save. When the store
// cannot take it, the run ends before the provider is asked for anything.
func TestRunEndsOnAFailedInputSave(t *testing.T) {
	ctx := agent.WithTurnSink(context.Background(), &failingSink{err: errors.New("disk I/O error")})
	ctx = agent.WithPersistInput(ctx, []core.Message{core.NewUser("hi")})
	prov := testutil.NewScripts[agent.Provider]("test", []core.ProviderStreamEvent{
		core.ResponseChunk{Type: "response_chunk", Content: "never"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	})
	events := runLoopEvents(t, ctx, agent.LoopOptions{Provider: prov, Messages: []core.Message{core.NewUser("hi")}, Events: nil})
	ends := agentEnds(events)
	if len(ends) != 1 {
		t.Fatalf("agent_end count = %d, want 1: %+v", len(ends), ends)
	}
	if ends[0].FinishReason != "error" || !strings.Contains(ends[0].Error, "user input") {
		t.Fatalf("end = %+v, want one error that names the input save", ends[0])
	}
	if prov.Calls() != 0 {
		t.Fatalf("provider calls = %d, want 0: the run must end before the first turn", prov.Calls())
	}
}

// TestRunEndsOnAFailedSteerSave: a steer the store cannot take ends the run, and the
// model is never shown that steer.
func TestRunEndsOnAFailedSteerSave(t *testing.T) {
	prov := testutil.NewScripts[agent.Provider]("test",
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "one"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "never"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)
	batches := [][]agent.SteerDelivery{
		nil,
		{{ID: "q1", Message: core.NewUser("a steer the store cannot take")}},
	}
	feed := &steerFeedOf{batches: batches}
	// The sink takes the saves of the first turn and fails the next one, which is the steer:
	// the assistant of turn one is the run's last save before the boundary.
	sink := &nthFailingSink{n: 2, err: errors.New("disk I/O error")}
	events := runLoopEvents(t, agent.WithTurnSink(context.Background(), sink), agent.LoopOptions{
		Provider: prov,
		Messages: []core.Message{core.NewUser("go")},
		Steer:    feed.feed,
	})
	ends := agentEnds(events)
	if len(ends) != 1 {
		t.Fatalf("agent_end count = %d, want 1: %+v", len(ends), ends)
	}
	if ends[0].FinishReason != "error" || !strings.Contains(ends[0].Error, "steer") {
		t.Fatalf("end = %+v, want one error that names the steer save", ends[0])
	}
	if prov.Calls() != 1 {
		t.Fatalf("provider calls = %d, want 1: the run must end before the steer is answered", prov.Calls())
	}
}

// nthFailingSink takes the first n-1 saves and fails the nth with its error. Every save
// after that is refused too, since a run that met a failed save has no next save to take.
type nthFailingSink struct {
	n   int
	err error
}

func (s *nthFailingSink) AppendTurnMessage(_ context.Context, msg core.Message) error {
	s.n--
	if s.n <= 0 {
		return s.err
	}
	return nil
}

// agentEnds collects every end event a run sent.
func agentEnds(events []core.Event) []core.AgentEnd {
	var ends []core.AgentEnd
	for _, e := range events {
		if end, ok := e.(core.AgentEnd); ok {
			ends = append(ends, end)
		}
	}
	return ends
}

// TestRunGoesOnWhenTheSinkIsBusy: a lock refusal is not damage, so the save is logged
// and the run takes its next turn.
func TestRunGoesOnWhenTheSinkIsBusy(t *testing.T) {
	busy := &busyClassifyingSink{failingSink{err: errors.New("database is locked (5)")}}
	ctx := agent.WithTurnSink(context.Background(), busy)
	prov := testutil.NewScripts[agent.Provider]("test", []core.ProviderStreamEvent{
		core.ResponseChunk{Type: "response_chunk", Content: "one"},
		core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "nop"}},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	}, []core.ProviderStreamEvent{
		core.ResponseChunk{Type: "response_chunk", Content: "two"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	})
	tool := core.Tool{Description: "test no-op", Run: func(context.Context, map[string]any) (string, error) { return "ok", nil }}
	events := make(chan core.Event, 64)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = Loop{}.Run(ctx, agent.LoopOptions{
			Provider: prov,
			Messages: []core.Message{core.NewUser("hi")},
			Tools:    map[string]core.Tool{"nop": tool},
			Events:   events,
		})
		close(events)
	}()
	var ends []core.AgentEnd
	for e := range events {
		if x, ok := e.(core.AgentEnd); ok {
			ends = append(ends, x)
		}
	}
	<-done
	if len(ends) != 1 {
		t.Fatalf("agent_end count = %d, want 1: %+v", len(ends), ends)
	}
	if ends[0].FinishReason != "stop" {
		t.Fatalf("finish reason = %q, want stop: a lock refusal must not end the run", ends[0].FinishReason)
	}
	if got := prov.Calls(); got < 2 {
		t.Fatalf("provider calls = %d, want at least 2: the run must go on past a lock refusal", got)
	}
}

// TestRunEndsOnceOnAFailedToolResultSave: a tool result the store cannot take ends the
// run once. The end comes before a second turn, and no second end follows it.
func TestRunEndsOnceOnAFailedToolResultSave(t *testing.T) {
	sink := &toolResultFailingSink{err: errors.New("disk I/O error")}
	ctx := agent.WithTurnSink(context.Background(), sink)
	prov := testutil.NewScripts[agent.Provider]("test", []core.ProviderStreamEvent{
		core.ResponseChunk{Type: "response_chunk", Content: "one"},
		core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "nop"}},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	}, []core.ProviderStreamEvent{
		core.ResponseChunk{Type: "response_chunk", Content: "two"},
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	})
	tool := core.Tool{Description: "test no-op", Run: func(context.Context, map[string]any) (string, error) { return "ok", nil }}
	events := make(chan core.Event, 64)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = Loop{}.Run(ctx, agent.LoopOptions{
			Provider: prov,
			Messages: []core.Message{core.NewUser("hi")},
			Tools:    map[string]core.Tool{"nop": tool},
			Events:   events,
		})
		close(events)
	}()
	var ends []core.AgentEnd
	for e := range events {
		if end, ok := e.(core.AgentEnd); ok {
			ends = append(ends, end)
		}
	}
	<-done
	if len(ends) != 1 {
		t.Fatalf("agent_end count = %d, want 1: %+v", len(ends), ends)
	}
	if ends[0].FinishReason != "error" {
		t.Fatalf("finish reason = %q, want error", ends[0].FinishReason)
	}
	if !strings.Contains(ends[0].Error, "tool result") {
		t.Fatalf("error does not name the failed save: %q", ends[0].Error)
	}
	if got := prov.Calls(); got != 1 {
		t.Fatalf("provider calls = %d, want 1: the run must end before a second turn", got)
	}
}

// TestBusyAnswerIsFoundThroughWrappedSinks: a run's sink can be wrapped more than once,
// as a wake run's is. The busy answer is found through every wrapper, and a locked store
// behind them never ends the run.
func TestBusyAnswerIsFoundThroughWrappedSinks(t *testing.T) {
	busy := &busyClassifyingSink{failingSink{err: errors.New("database is locked (5)")}}
	outer := &wrappingSink{TurnSink: busy}
	stacked := &wrappingSink{TurnSink: outer}
	if !busySave(stacked, busy.err) {
		t.Fatal("the busy answer was not found through two wrappers")
	}
	plain := &wrappingSink{TurnSink: &failingSink{err: errors.New("disk I/O error")}}
	if busySave(plain, errors.New("disk I/O error")) {
		t.Fatal("a failed save with no busy answer behind two wrappers read as busy")
	}
}

// wrappingSink wraps one sink and hands it over, the way a run's real wrappers do.
type wrappingSink struct {
	agent.TurnSink
}

func (w *wrappingSink) InnerTurnSink() agent.TurnSink { return w.TurnSink }

// toolResultFailingSink fails every tool result save with its error and takes every other
// message. A steer result is a tool result too, and the tests that use this fake send none.
type toolResultFailingSink struct {
	err error
}

func (s *toolResultFailingSink) AppendTurnMessage(_ context.Context, msg core.Message) error {
	if _, ok := msg.(core.ToolResult); ok {
		return s.err
	}
	return nil
}

// busyClassifyingSink fails every save and says the failure is a lock refusal.
type busyClassifyingSink struct{ failingSink }

func (s *busyClassifyingSink) IsBusySaveError(error) bool { return true }
