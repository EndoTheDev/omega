package agent

import (
	"github.com/EndoTheDev/omega/core"
)

// charsPerToken is the char-to-token ratio used by estimateTokens.
const charsPerToken = 4

// DefaultContextWindow is the nominal model context in tokens used when neither.
const DefaultContextWindow = 32768

const defaultReserveTokens = 16384

// CompactionConfig controls when the agent summarizes old messages to stay within.
type CompactionConfig struct {
	Enabled       bool    `yaml:"enabled"`
	Threshold     float64 `yaml:"threshold"`
	ContextWindow int     `yaml:"context_window"`
	KeepLast      int     `yaml:"keep_last"`
	KeepFirst     int     `yaml:"keep_first"`
	ReserveTokens int     `yaml:"reserve_tokens"`
	MaxToolOutput int     `yaml:"max_tool_output"`
	// MaxToolResultTokens bounds a tool result that ENTERS the chat, in estimated tokens.
	// Above it the loop writes the full result beside the chat and the chat keeps a
	// pointer; at or below it the character truncation above still applies. 0 = off.
	MaxToolResultTokens int `yaml:"max_tool_result_tokens"`
	// Model is the per-subsystem model slot. The host routing (cmd/omega
	// compactionSection) copies it in from the top-level compaction_model knob - never a
	// separate yaml key.
	Model string `yaml:"-"`
}

// Budget returns the token count at which compaction triggers, computed against.
func (c CompactionConfig) Budget() int {
	return c.BudgetWith(c.ContextWindow)
}

// BudgetWith is Budget against a caller-resolved context window.
func (c CompactionConfig) BudgetWith(window int) int {
	if window <= 0 {
		window = DefaultContextWindow
	}
	reserve := c.ReserveTokens
	if reserve <= 0 {
		reserve = defaultReserveTokens
	}
	effective := window - reserve
	if effective < window/2 {
		effective = window / 2 // never let reserve eat more than half
	}
	return int(float64(effective) * c.Threshold)
}

// EstimateTokens returns a rough token count for the message history.
func EstimateTokens(history []core.Message) int {
	total := 0
	for _, m := range history {
		total += len(MessageText(m))
	}
	return total / charsPerToken
}

// EstimateTextTokens returns a rough token count for one text block on the same
// chars-per-token scale as EstimateTokens.
func EstimateTextTokens(text string) int {
	return len(text) / charsPerToken
}

// ContextTokens is a conversation's token count as every surface reports it: the newest
// provider-reported run on the wire (its prompt plus completion), else the text estimate.
// One function so the compact's start line, its done line and the context counter cannot
// quote three different scales for the same conversation.
func ContextTokens(wire []core.Message) int {
	for i := len(wire) - 1; i >= 0; i-- {
		if a, ok := wire[i].(core.Assistant); ok && (a.PromptTokens > 0 || a.CompletionTokens > 0) {
			return a.PromptTokens + a.CompletionTokens
		}
	}
	return EstimateTokens(wire)
}

// SummaryTokens estimates what a compact's summary costs on the wire: the doctrine caps it
// at the summary budget, so the estimate bills the smaller of the text and that cap.
func SummaryTokens(summary string) int {
	tokens := len(summary) / charsPerToken
	if tokens > 2048 {
		return 2048
	}
	return tokens
}

// MessageText returns the user-visible text of a message, used for token estimation.
func MessageText(m core.Message) string {
	switch v := m.(type) {
	case core.System:
		return v.Content
	case core.User:
		return v.Content
	case core.Assistant:
		return v.Content
	case core.ToolResult:
		return v.Content
	}
	return ""
}
