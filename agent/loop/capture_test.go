package loop

// capture_test.go: the always-on model-call capture's split and its wire safety.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/agent/testutil"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/llm"
)

func sectionByName(c core.ModelCapture, name string) (core.CaptureSection, bool) {
	for _, s := range c.Sections {
		if s.Name == name {
			return s, true
		}
	}
	return core.CaptureSection{}, false
}

func TestBuildCaptureSplitsEveryWirePart(t *testing.T) {
	plain := []core.Message{
		core.NewSystem("you are omega"),
		core.NewUser("hello"),
		core.Assistant{
			Content:   "working",
			ToolCalls: []core.ToolCall{{ID: "compress-1", Name: core.CompressToolName, Arguments: map[string]any{"from": 1, "to": 3}}},
		},
		core.NewToolResult("the compact summary", "compress-1", false),
		core.NewUser("attached"),
		core.NewToolResult("[pending: shell.run call_id=c1 is running in the background. Do NOT re-run, re-dispatch, or work around it - the result arrives as a new message. Wait with toolcalls.wait, read it with toolcalls.get, list everything with toolcalls.list.]", "c1", false),
	}
	wire := make([]core.Message, len(plain))
	copy(wire, plain)
	// AttachmentContext replaces the message in place: same index, content plus the block.
	wire[4] = core.User{Content: "attached\n\n[file: notes.txt]"}

	schemas := []llm.ToolSchema{{
		Name:        "shell.run",
		Description: "run a command",
		Parameters:  map[string]any{"type": "object"},
	}}

	c := buildCapture("s1", 2, "test-model", plain, wire, schemas, nil)

	for _, want := range []string{"system", "tools", "history", "compaction", "pending", "attachments"} {
		s, ok := sectionByName(c, want)
		if !ok {
			t.Fatalf("missing section %q in %v", want, sectionNames(c))
		}
		if s.Tokens <= 0 || s.Bytes <= 0 {
			t.Fatalf("section %q = %+v, want a byte and token count", want, s)
		}
	}
	if got, _ := sectionByName(c, "system"); !strings.Contains(got.Text, "you are omega") {
		t.Fatalf("system section lost the prompt: %q", got.Text)
	}
	if got, _ := sectionByName(c, "tools"); !strings.Contains(got.Text, "shell.run") {
		t.Fatalf("tools section lost the feature list: %q", got.Text)
	}
	if got, _ := sectionByName(c, "compaction"); !strings.Contains(got.Text, "the compact summary") {
		t.Fatalf("compaction section lost the residue: %q", got.Text)
	}
	if got, _ := sectionByName(c, "pending"); !strings.Contains(got.Text, "[pending:") {
		t.Fatalf("pending section lost the placeholder: %q", got.Text)
	}
	if got, _ := sectionByName(c, "attachments"); !strings.Contains(got.Text, "[file: notes.txt]") {
		t.Fatalf("attachments section lost the rendered block: %q", got.Text)
	}
	if len(c.Tools) != 1 || c.Tools[0] != "shell.run" {
		t.Fatalf("tools list = %v, want the one offered schema", c.Tools)
	}
	if c.Bytes == 0 || c.Turn != 2 || c.Session != "s1" || c.Model != "test-model" || c.ID == "" {
		t.Fatalf("envelope = %+v, want id, session, turn, model and byte total", c)
	}
}

// TestCapturePromptPartsJoinToTheSystemText is the wire-identity pin: the builder's parts
// ride to the capture as one section each, and those sections joined in order are the
// system text the same call sends - byte for byte. The prompt is the string the parts
// build here, never a golden blob.
func TestCapturePromptPartsJoinToTheSystemText(t *testing.T) {
	// A part set with no heading to scan for (memory) beside titled ones: the split comes
	// from the builder's list, so a heading-less part survives it.
	parts := []core.PromptPart{
		{Name: "basic instructions", Order: core.PartBasicInstructions, Text: "You are an AI coding agent with access to tools.\n\n## Guidelines\n- Report what you did concisely.\n"},
		{Name: "memory", Order: core.PartMemory, Text: "\n══════════\nMEMORY (notes) [3% - 40/2,200 chars]\n══════════\nPrefers terse answers.\n"},
		{Name: "user profile", Order: core.PartUserProfile, Text: "\n══════════\nUSER PROFILE (who) [1% - 9/1,375 chars]\n══════════\nLives in BKK.\n"},
		{Name: "skills", Order: core.PartSkills, Text: "\n## Available Skills\n- alpha: does the first thing\n"},
		{Name: "environment", Order: core.PartEnvironment, Text: "\n## Environment\nCWD: /work/os\nOS: linux\nShell: bash\n"},
	}
	var prompt strings.Builder
	for _, p := range parts {
		prompt.WriteString(p.Text)
	}
	systemText := prompt.String()

	wire := []core.Message{core.NewSystem(systemText), core.NewUser("hello")}
	c := buildCapture("s1", 1, "test-model", wire, wire, nil, parts)

	if _, ok := sectionByName(c, "system"); ok {
		t.Fatalf("the whole-prompt block survived a split capture: %v", sectionNames(c))
	}
	got := make([]string, 0, len(parts))
	last := -1 << 30
	for _, s := range c.Sections {
		if s.Order >= orderTools {
			continue
		}
		if s.Order <= last {
			t.Fatalf("sections out of part order: %v", sectionNames(c))
		}
		last = s.Order
		got = append(got, s.Text)
	}
	if len(got) != len(parts) {
		t.Fatalf("captured %d prompt parts, want %d: %v", len(got), len(parts), sectionNames(c))
	}
	for i, p := range parts {
		if s := c.Sections[i]; s.Name != p.Name || s.Order != p.Order {
			t.Fatalf("section %d = %q at %d, want %q at %d", i, s.Name, s.Order, p.Name, p.Order)
		}
	}
	if joined := strings.Join(got, ""); joined != systemText {
		t.Fatalf("the captured parts rejoin to %d bytes, the wire's system text is %d - the split is not byte-identical", len(joined), len(systemText))
	}
}

// TestCaptureKeepsTheWholeBlockWhenPartsDoNotCoverIt pins the floor: a report that does
// not reconstruct the system text never renders a wrong split.
func TestCaptureKeepsTheWholeBlockWhenPartsDoNotCoverIt(t *testing.T) {
	wire := []core.Message{core.NewSystem("the whole prompt"), core.NewUser("hello")}
	parts := []core.PromptPart{{Name: "basic instructions", Order: core.PartBasicInstructions, Text: "a different prompt"}}
	c := buildCapture("s1", 1, "test-model", wire, wire, nil, parts)
	got, ok := sectionByName(c, "system")
	if !ok {
		t.Fatalf("no whole-prompt block: %v", sectionNames(c))
	}
	if !strings.Contains(got.Text, "the whole prompt") {
		t.Fatalf("the fallback block lost the wire's text: %q", got.Text)
	}
}

// TestModelRequestEventNeverSerializesTheWire pins the SSE safety: the run forwards
// every event to the chat stream, and the stream marshals what it forwards. The prompt
// can be megabytes, so the event's payload is json:"-".
func TestModelRequestEventNeverSerializesTheWire(t *testing.T) {
	ev := core.ModelRequestEvent{
		Type: "model_request",
		Capture: core.ModelCapture{
			ID: "cap-1",
			Sections: []core.CaptureSection{{
				Name: "system",
				Text: "TOP-SECRET-PROMPT-TEXT",
			}},
		},
	}
	data, err := json.Marshal(ev)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(data), "TOP-SECRET-PROMPT-TEXT") {
		t.Fatalf("the capture leaked into the serialized event: %s", data)
	}
	if !strings.Contains(string(data), "model_request") {
		t.Fatalf("the event lost its type: %s", data)
	}
}

func sectionNames(c core.ModelCapture) []string {
	out := make([]string, 0, len(c.Sections))
	for _, s := range c.Sections {
		out = append(out, s.Name)
	}
	return out
}

// TestTheAnswerRidesTheResponseEventNeverTheWire pins the capture's answer half: the text
// the model streamed reaches the response event, and the request handed to the provider
// carries no byte of it. The assistant row that carries it later is the loop's own.
func TestTheAnswerRidesTheResponseEventNeverTheWire(t *testing.T) {
	provider := testutil.New[agent.Provider]("test",
		core.ResponseChunk{Type: "response_chunk", Content: "the "},
		core.ResponseChunk{Type: "response_chunk", Content: "answer"},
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

	var answers []string
	for e := range events {
		if ev, ok := e.(core.ModelResponseEvent); ok {
			answers = append(answers, ev.Answer)
		}
	}
	if len(answers) != 1 || answers[0] != "the answer" {
		t.Fatalf("response answers = %q, want the streamed text once", answers)
	}
	wire, err := json.Marshal(provider.LastMessages)
	if err != nil {
		t.Fatalf("marshal wire: %v", err)
	}
	if strings.Contains(string(wire), "the answer") {
		t.Fatalf("the answer entered the wire: %s", wire)
	}
	// The run forwards every event to the chat SSE, which marshals what it forwards: the
	// answer rides json:"-" so the chat stream is not handed the text twice.
	data, err := json.Marshal(core.ModelResponseEvent{Type: "model_response", Answer: "the answer"})
	if err != nil {
		t.Fatalf("marshal event: %v", err)
	}
	if strings.Contains(string(data), "the answer") {
		t.Fatalf("the answer leaked into the serialized event: %s", data)
	}
}

// TestTheCacheFigureRidesTheResponseEvent pins the cache carry: a stream end that reports
// cached prompt tokens puts them on the response event, and a stream end without a figure
// sends none - nil, never a zero, and no key on the wire.
func TestTheCacheFigureRidesTheResponseEvent(t *testing.T) {
	intp := func(v int) *int { return &v }
	run := func(end core.StreamEnd) core.ModelResponseEvent {
		provider := testutil.New[agent.Provider]("test",
			core.ResponseChunk{Type: "response_chunk", Content: "hi"},
			end,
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
		var got core.ModelResponseEvent
		for e := range events {
			if ev, ok := e.(core.ModelResponseEvent); ok {
				got = ev
			}
		}
		return got
	}

	with := run(core.StreamEnd{Type: "stream_end", FinishReason: "stop", PromptEvalCount: intp(1000), EvalCount: intp(20), CachedCount: intp(600)})
	if with.CachedTokens == nil || *with.CachedTokens != 600 {
		t.Fatalf("cached tokens = %v, want 600 on the response event", with.CachedTokens)
	}
	data, err := json.Marshal(with)
	if err != nil {
		t.Fatalf("marshal event: %v", err)
	}
	if !strings.Contains(string(data), `"cached_tokens":600`) {
		t.Fatalf("the response event lost the cache figure: %s", data)
	}

	without := run(core.StreamEnd{Type: "stream_end", FinishReason: "stop", PromptEvalCount: intp(1000), EvalCount: intp(20)})
	if without.CachedTokens != nil {
		t.Fatalf("cached tokens = %d, want nil when the provider sends no figure", *without.CachedTokens)
	}
	data, err = json.Marshal(without)
	if err != nil {
		t.Fatalf("marshal event: %v", err)
	}
	if strings.Contains(string(data), "cached_tokens") {
		t.Fatalf("a call without a cache figure sent the key: %s", data)
	}
}

// TestTheAnswerOfACallThatAsksForAToolIsTheCall pins the replay's middle steps: a call that
// answered with a tool call and no prose still leaves an answer, rendered exactly as the
// NEXT call's history renders that same assistant row - so one step of the replay reads as
// the record it was cut from.
func TestTheAnswerOfACallThatAsksForAToolIsTheCall(t *testing.T) {
	provider := testutil.NewScripts[agent.Provider]("test",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "missing.tool", Arguments: map[string]any{"command": "ls"}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_calls"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "done"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)
	events := make(chan core.Event, 128)
	go func() {
		defer close(events)
		Loop{}.Run(context.Background(), agent.LoopOptions{
			Provider: provider,
			Messages: []core.Message{core.NewUser("run it")},
			Events:   events,
		})
	}()

	var answers []string
	for e := range events {
		if ev, ok := e.(core.ModelResponseEvent); ok {
			answers = append(answers, ev.Answer)
		}
	}
	want := "\n[tool_call id=c1 name=missing.tool] {\"command\":\"ls\"}"
	if len(answers) != 2 || answers[0] != want || answers[1] != "done" {
		t.Fatalf("answers = %q, want the tool call then the closing text", answers)
	}

	// The wire equality: the assistant row the next call is handed renders byte-identically
	// to the answer the capture recorded. The answer never feeds the wire; both read the
	// turn's own content and calls.
	var assistant core.Assistant
	for _, m := range provider.LastMessages {
		if a, ok := m.(core.Assistant); ok {
			assistant = a
		}
	}
	if got := renderAssistant(assistant); got != want {
		t.Fatalf("the wire carried %q, the capture recorded %q", got, answers[0])
	}
}
