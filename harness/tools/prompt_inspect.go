package tools

// The prompt inspector: the exact bytes the model received as its system prompt - every
// section in rendered order, the custom lines, the Environment block. Read-only by design:
// the prompt is inspected here, and config.yaml is the only door that edits it.

import (
	"context"
	"fmt"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

const promptInspectName = "prompt.inspect"

func promptInspectTool() core.Tool {
	return core.Tool{
		Description: "Return the exact system prompt this session sent to the model, byte for byte: every prompt section in rendered order plus the custom lines. Read-only.",
		Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
		Run:         runPromptInspect,
	}
}

func runPromptInspect(ctx context.Context, _ map[string]any) (string, error) {
	prompt, ok := agent.SystemPromptSnapshot(ctx)
	if !ok {
		return "", fmt.Errorf("%s: this run recorded no system prompt (the host built none)", promptInspectName)
	}
	return prompt, nil
}
