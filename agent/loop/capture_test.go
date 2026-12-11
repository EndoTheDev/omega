package loop

// capture_test.go: the always-on model-call capture's split and its wire safety.

import (
	"encoding/json"
	"strings"
	"testing"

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

	c := buildCapture("s1", 2, "test-model", plain, wire, schemas)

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
