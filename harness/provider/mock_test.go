package provider

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/agent/loop"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/llm"
)

func newMockProvider(model string) *Provider {
	return NewProvider("mock", model, "", "")
}

func collectStream(ctx context.Context, p *Provider, msgs []core.Message, tools []llm.ToolSchema) (chunks string, finish string, streamErr string) {
	for e := range p.Stream(ctx, msgs, tools) {
		switch e := e.(type) {
		case core.ResponseChunk:
			chunks += e.Content
		case core.StreamEnd:
			finish = e.FinishReason
			streamErr = e.Error
		}
	}
	return chunks, finish, streamErr
}

func TestMockStreamDeterministic(t *testing.T) {
	msgs := []core.Message{core.NewSystem("system line"), core.NewUser("hello mock")}
	ch1, fin1, err1 := collectStream(context.Background(), newMockProvider("mock-model"), msgs, nil)
	ch2, fin2, err2 := collectStream(context.Background(), newMockProvider("mock-model"), msgs, nil)
	if err1 != "" || err2 != "" {
		t.Fatalf("stream errors: %q / %q", err1, err2)
	}
	if fin1 != "stop" || fin2 != "stop" {
		t.Fatalf("finish = %q / %q, want stop / stop", fin1, fin2)
	}
	if ch1 == "" || ch1 != ch2 {
		t.Fatalf("reply = %q vs %q, want identical non-empty deterministic replies", ch1, ch2)
	}
	if !strings.HasPrefix(ch1, "[mock prompt ") {
		t.Fatalf("reply = %q, want the [mock prompt <seed>] shape", ch1)
	}
	ch3, _, _ := collectStream(context.Background(), newMockProvider("mock-model"), []core.Message{core.NewUser("different question")}, nil)
	if ch3 == ch1 {
		t.Fatalf("differing inputs answered identically: %q", ch1)
	}
	base := newMockProvider("mock-model")
	ch4, fin4, _ := collectStream(context.Background(), base, msgs, nil)
	ch5, fin5, _ := collectStream(context.Background(), base.WithThinkingLevel("high").(*Provider), msgs, nil)
	if ch4 != ch2 || fin4 != fin2 || ch5 != ch2 || fin5 != fin2 {
		t.Fatalf("copy discipline broke determinism: %q/%q vs %q/%q", ch4, ch5, ch1, fin1)
	}
}

func TestMockFullAgentTurn(t *testing.T) {
	p := newMockProvider("mock-model")
	ran := 0
	echoText := ""
	tools := map[string]core.Tool{
		"echo": {
			Description: "echo a text argument",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"text": map[string]any{"type": "string"},
				},
				"required": []any{"text"},
			},
			Run: func(_ context.Context, args map[string]any) (string, error) {
				s, ok := args["text"].(string)
				if !ok {
					return "", fmt.Errorf("missing or non-string text")
				}
				ran++
				echoText = s
				return "echo:" + s, nil
			},
		},
	}
	a := agent.NewAgent(p, tools, 0)
	a.SetLoopProvider(loop.Loop{})
	var end core.AgentEnd
	var toolRes core.ToolResult
	for e := range a.RunWithProvider(context.Background(), p, []core.Message{core.NewUser("call echo please")}, tools) {
		switch ev := e.(type) {
		case core.AgentEnd:
			end = ev
		case core.ToolResultEvent:
			toolRes = ev.Message
		}
	}
	if end.FinishReason != "stop" || end.Error != "" {
		t.Fatalf("AgentEnd = %+v, want a clean 2-turn stop", end)
	}
	if end.Turns != 2 {
		t.Fatalf("turns = %d, want 2 (tool call turn + answer turn)", end.Turns)
	}
	if ran != 1 {
		t.Fatalf("tool ran %d times, want exactly 1", ran)
	}
	if !strings.HasPrefix(echoText, "mock-") {
		t.Fatalf("arg filled = %q, want the seeded mock- filler", echoText)
	}
	if toolRes.IsError || strings.TrimSpace(toolRes.Content) != "echo:"+echoText {
		t.Fatalf("tool result = %+v, want the echo output without error", toolRes)
	}
	if !strings.HasPrefix(end.Message.Content, "[mock tool ") {
		t.Fatalf("final message = %q, want the seeded post-tool reply", end.Message.Content)
	}
}

// TestMockToolDirective: a "!tool <name> <json>" line asks for exactly that call, and a line
// naming a tool the request does not offer is ignored - the journey lane's scripted call.
func TestMockToolDirective(t *testing.T) {
	p := newMockProvider("mock-model")
	offered := []llm.ToolSchema{{Name: "shell.run"}, {Name: "verdict.request"}}

	msgs := []core.Message{core.NewUser("!tool shell.run {\"command\":\"echo hi\"}\n!tool verdict.request {\"title\":\"go?\"}")}
	var calls []core.ToolCall
	for e := range p.Stream(context.Background(), msgs, offered) {
		if tc, ok := e.(core.ToolCallEvent); ok {
			calls = append(calls, tc.ToolCall)
		}
	}
	if len(calls) != 2 {
		t.Fatalf("directive calls = %+v, want the two named calls", calls)
	}
	if calls[0].Name != "shell.run" || calls[0].Arguments["command"] != "echo hi" {
		t.Errorf("first call = %+v, want shell.run with the line's arguments", calls[0])
	}
	if calls[1].Name != "verdict.request" || calls[1].Arguments["title"] != "go?" {
		t.Errorf("second call = %+v, want verdict.request with the line's arguments", calls[1])
	}
	if calls[0].ID == calls[1].ID {
		t.Errorf("two calls share the id %q", calls[0].ID)
	}

	// A tool the run does not offer is never called; the line is skipped and the default
	// behavior answers with the first offered tool.
	bad := []core.Message{core.NewUser("!tool no.such.tool {}")}
	var first string
	for e := range p.Stream(context.Background(), bad, offered) {
		if tc, ok := e.(core.ToolCallEvent); ok {
			first = tc.ToolCall.Name
		}
	}
	if first != "shell.run" {
		t.Errorf("unoffered directive produced call %q, want the default first tool", first)
	}
}

func TestMockModelPathsNeverDial(t *testing.T) {
	// The baseURL below is never read by the mock paths - if the mock ever dials, the dead
	// port fails the test.
	p := &Provider{typ: "mock", modelName: "mock-model", baseURL: "http://127.0.0.1:1"}
	models, err := p.ListModels()
	if err != nil {
		t.Fatalf("ListModels: %v", err)
	}
	if len(models) != 1 || models[0] != "mock-model" {
		t.Fatalf("ListModels = %v, want [mock-model]", models)
	}
	info, err := p.ModelInfo()
	if err != nil {
		t.Fatalf("ModelInfo: %v", err)
	}
	_ = info // zero context window = the caller's fallback ladder

	_, cmdErr := (&Plugin{}).handleCommand(p, "/models", "")
	if cmdErr != nil {
		t.Fatalf("/models: %v", cmdErr)
	}
	if _, ok := p.Instance("nope"); ok {
		t.Fatalf("unknown instance answered found")
	}
}
