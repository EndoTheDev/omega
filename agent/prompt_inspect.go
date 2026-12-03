package agent

import "context"

type systemPromptKey struct{}

// WithSystemPromptSnapshot records the bytes this run sends as its system prompt, so an
// inspector serves them back instead of re-running the sectioners (which could reorder).
func WithSystemPromptSnapshot(ctx context.Context, prompt string) context.Context {
	return context.WithValue(ctx, systemPromptKey{}, prompt)
}

// SystemPromptSnapshot returns the recorded prompt; false when the run built none.
func SystemPromptSnapshot(ctx context.Context) (string, bool) {
	prompt, ok := ctx.Value(systemPromptKey{}).(string)
	return prompt, ok
}
