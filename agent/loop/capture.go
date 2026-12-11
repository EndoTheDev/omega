package loop

// capture.go: the always-on model-call capture. Every provider call hands one
// core.ModelCapture to the spine before the stream starts; the observability capsule
// stores it (live ring + session file) whether or not any panel is open.
//
// The wire is split into parts so a reader can bill each part by itself: the system
// prompt, the tool feature list, the replayed history, the compaction residue, the
// pending-call placeholders and the attachment blocks. The split is structural - a
// compaction is the compress carrier pair or the legacy "[compacted: ...]" system line, a
// placeholder is the background ack row, an attachment block is the text the wire gained
// over the run's own message. Nothing is re-derived from timing or guesses.

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/llm"
)

// captureCharsPerToken mirrors agent/compaction.go's charsPerToken. The capture's
// per-section number is an ESTIMATE by construction (the wire reports one total, not a
// meter per part); the model's own report rides Usage once the stream ends.
const captureCharsPerToken = 4

var captureSeq atomic.Uint64

// buildCapture renders the exact wire into its parts. plain is the run's own message
// slice before AttachmentContext, so the attachment delta is visible.
func buildCapture(sessionID string, turn int, model string, plain, wire []core.Message, schemas []llm.ToolSchema) core.ModelCapture {
	c := core.ModelCapture{
		ID:      fmt.Sprintf("cap-%d-%d", time.Now().UnixNano(), captureSeq.Add(1)),
		At:      core.NowISO(),
		Session: sessionID,
		Turn:    turn,
		Model:   model,
		Tools:   toolNames(schemas),
	}

	var system, history, compaction, pending, attachments strings.Builder
	for i, msg := range wire {
		switch m := msg.(type) {
		case core.System:
			if strings.HasPrefix(m.Content, core.ContextCompactPrefix) {
				writePart(&compaction, "system", m.Content)
			} else {
				writePart(&system, "system", m.Content)
			}
		case core.User:
			base, extra := m.Content, ""
			if i < len(plain) {
				if p, ok := plain[i].(core.User); ok {
					base = p.Content
					extra = strings.TrimPrefix(m.Content, p.Content)
				}
			}
			writePart(&history, "user", base)
			if extra != "" {
				writePart(&attachments, "attachment", extra)
			}
		case core.Assistant:
			if hasCompressCall(m) {
				writePart(&compaction, "assistant", renderAssistant(m))
			} else {
				writePart(&history, "assistant", renderAssistant(m))
			}
		case core.ToolResult:
			switch {
			case strings.HasPrefix(m.ToolCallID, core.CompressToolName+"-"):
				writePart(&compaction, "tool_result", m.Content)
			case strings.HasPrefix(m.Content, "[pending: "):
				writePart(&pending, "pending", m.Content)
			default:
				writePart(&history, "tool_result", m.Content)
			}
		}
	}

	for _, part := range []struct {
		name string
		text string
	}{
		{"system", system.String()},
		{"tools", renderTools(schemas)},
		{"history", history.String()},
		{"compaction", compaction.String()},
		{"pending", pending.String()},
		{"attachments", attachments.String()},
	} {
		if part.text == "" {
			continue
		}
		c.Sections = append(c.Sections, core.CaptureSection{
			Name:   part.name,
			Tokens: len(part.text) / captureCharsPerToken,
			Bytes:  len(part.text),
			Text:   part.text,
		})
		c.Bytes += len(part.text)
	}
	return c
}

// writePart appends one message under a role header. The content itself is verbatim;
// only the header is added.
func writePart(b *strings.Builder, role, text string) {
	if text == "" {
		return
	}
	b.WriteString("\n[")
	b.WriteString(role)
	b.WriteString("]\n")
	b.WriteString(text)
	b.WriteString("\n")
}

// renderAssistant renders what the wire carries for an assistant row: its content and
// its tool calls (arguments as sorted JSON). Thinking is not replayed, so it is not here.
func renderAssistant(m core.Assistant) string {
	var b strings.Builder
	b.WriteString(m.Content)
	for _, call := range m.ToolCalls {
		args, err := json.Marshal(call.Arguments)
		if err != nil {
			args = []byte("{}")
		}
		fmt.Fprintf(&b, "\n[tool_call id=%s name=%s] %s", call.ID, call.Name, args)
	}
	return b.String()
}

// hasCompressCall reports the compact carrier call (agent/sessioncompact.go's law).
func hasCompressCall(m core.Assistant) bool {
	return len(m.ToolCalls) == 1 && m.ToolCalls[0].Name == core.CompressToolName
}

// renderTools renders the feature list the model was offered, one line per tool.
func renderTools(schemas []llm.ToolSchema) string {
	if len(schemas) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d tool(s) offered\n", len(schemas))
	for _, s := range schemas {
		params, err := json.Marshal(s.Parameters)
		if err != nil {
			params = []byte("{}")
		}
		fmt.Fprintf(&b, "\n- %s: %s\n  parameters: %s", s.Name, s.Description, params)
	}
	return b.String()
}

func toolNames(schemas []llm.ToolSchema) []string {
	if len(schemas) == 0 {
		return nil
	}
	names := make([]string, 0, len(schemas))
	for _, s := range schemas {
		names = append(names, s.Name)
	}
	return names
}
