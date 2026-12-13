package provider

// The mock provider answers every request with a deterministic, network-free response.
// Determinism contract: the seed is a hash over the identity-bearing fields of the
// request (role, content, tool-call names and arguments) and the behavior rules never
// consult clocks, randomness, or env. One behavior rule drives the whole thing - the
// mock calls the FIRST announced tool exactly once per fresh user prompt, and after it
// consumes the tool result it answers with text.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/EndoTheDev/omega/core"
)

// mockModelEntries serves the model list without network: the mock
// answers with exactly the configured model name.
func mockModelEntries(modelName string) []core.ModelEntry {
	return []core.ModelEntry{{Name: modelName}}
}

// mockSeed derives the stable seed from the wire-ready messages. Only
// identity-bearing fields feed it - roles, content, tool-call names
// and arguments - so transport noise (timestamps, timings, call ids,
// tree pointers) cannot perturb a request that means the same thing.
func mockSeed(messages []map[string]any) string {
	var sb strings.Builder
	for _, m := range messages {
		fmt.Fprint(&sb, m["role"], "|")
		if c, ok := m["content"].(string); ok {
			fmt.Fprint(&sb, c, "|")
		}
		if calls, ok := m["tool_calls"].([]map[string]any); ok {
			for _, c := range calls {
				fn, _ := c["function"].(map[string]any)
				fmt.Fprint(&sb, fn["name"], "|")
				b, _ := json.Marshal(fn["arguments"])
				fmt.Fprint(&sb, string(b), "|")
			}
		}
		sb.WriteString("\n")
	}
	sum := sha256.Sum256([]byte(sb.String()))
	return hex.EncodeToString(sum[:])[:12]
}

func (p *Provider) streamMock(ctx context.Context, events chan<- core.ProviderStreamEvent, messages, tools []map[string]any) core.StreamEnd {
	seed := mockSeed(messages)
	var lastRole string
	if n := len(messages); n > 0 {
		lastRole, _ = messages[n-1]["role"].(string)
	}
	user := ""
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i]["role"] == "user" {
			user, _ = messages[i]["content"].(string)
			break
		}
	}
	if lastRole != "tool" {
		// A journey scripts one exact call with a "!tool <name> <json>" line. Nothing about the
		// answer changes otherwise: the line is the request, so the stream stays deterministic
		// and offline, and a tool the run does not offer is never called.
		if calls := mockDirectives(user, tools); len(calls) > 0 {
			for _, call := range calls {
				sendEvent(ctx, events, core.ToolCallEvent{Type: "tool_call", ToolCall: call})
			}
			return core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"}
		}
	}
	if lastRole != "tool" && len(tools) > 0 {
		call := mockToolCall(tools[0], seed, messages)
		sendEvent(ctx, events, core.ToolCallEvent{Type: "tool_call", ToolCall: call})
		return core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"}
	}
	for _, chunk := range mockChunks(mockReply(seed, user, lastRole == "tool")) {
		sendEvent(ctx, events, core.ResponseChunk{Type: "response_chunk", Content: chunk})
	}
	return core.StreamEnd{Type: "stream_end", FinishReason: "stop"}
}

// mockDirectives turns the user's "!tool <name> <json>" markers into calls, in line order. A
// marker is looked for anywhere in its line (the day stamp prefixes the first message of the
// day, and a journey's line may carry it); a marker naming a tool this request does not
// offer, or carrying unparsable arguments, is skipped: the mock never invents a tool the run
// cannot call.
func mockDirectives(prompt string, tools []map[string]any) []core.ToolCall {
	offered := make(map[string]bool, len(tools))
	for _, t := range tools {
		if name, _ := t["name"].(string); name != "" {
			offered[name] = true
		}
	}
	const marker = "!tool "
	var out []core.ToolCall
	for _, line := range strings.Split(prompt, "\n") {
		idx := strings.Index(line, marker)
		if idx < 0 {
			continue
		}
		rest := line[idx+len(marker):]
		name, raw, _ := strings.Cut(rest, " ")
		name = strings.TrimSpace(name)
		if name == "" || !offered[name] {
			continue
		}
		args := map[string]any{}
		if strings.TrimSpace(raw) != "" {
			if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &args); err != nil {
				continue
			}
		}
		out = append(out, core.ToolCall{ID: fmt.Sprintf("mock_call_%d", len(out)+1), Name: name, Arguments: args})
	}
	return out
}

func mockToolCall(tool map[string]any, seed string, messages []map[string]any) core.ToolCall {
	name, _ := tool["name"].(string)
	seen := 0
	for _, m := range messages {
		if m["role"] == "assistant" {
			if calls, ok := m["tool_calls"].([]map[string]any); ok && len(calls) > 0 {
				seen++
			}
		}
	}
	args := map[string]any{}
	params, _ := tool["parameters"].(map[string]any)
	props, _ := params["properties"].(map[string]any)
	required, _ := params["required"].([]any)
	for _, r := range required {
		rn, ok := r.(string)
		if !ok {
			continue
		}
		var typ any
		if prop, ok := props[rn].(map[string]any); ok {
			typ = prop["type"]
		}
		args[rn] = mockFill(typ, seed)
	}
	return core.ToolCall{ID: fmt.Sprintf("mock_call_%d", seen+1), Name: name, Arguments: args}
}

func mockFill(typ any, seed string) any {
	switch typ {
	case "string":
		return "mock-" + seed
	case "number", "integer":
		return 1
	case "boolean":
		return true
	case "object":
		return map[string]any{}
	case "array":
		return []any{}
	default:
		return nil
	}
}

func mockReply(seed, prompt string, fromTool bool) string {
	body := prompt
	if fromTool {
		body = "tool result consumed"
	}
	body = strings.TrimSpace(body)
	if body == "" {
		body = "(empty)"
	}
	const max = 160
	if runes := []rune(body); len(runes) > max {
		body = string(runes[:max])
	}
	var who string
	if fromTool {
		who = "tool"
	} else {
		who = "prompt"
	}
	return fmt.Sprintf("[mock %s %s] %s", who, seed, body)
}

// mockChunks streams the reply in fixed-size RUNE chunks.
func mockChunks(text string) []string {
	const size = 16
	runes := []rune(text)
	if len(runes) == 0 {
		return nil
	}
	out := make([]string, 0, len(runes)/size+1)
	for i := 0; i < len(runes); i += size {
		end := i + size
		if end > len(runes) {
			end = len(runes)
		}
		out = append(out, string(runes[i:end]))
	}
	return out
}
