package tools

// The prompt-inspect verify: the tool serves back exactly the bytes the model received.
// A seeded context carries two sectioners whose rendered order disagrees with their mount
// order, the real prompt builder assembles the run's prompt, and the dumped text is
// compared byte for byte against the system message the provider was handed.

import (
	"context"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/agent/loop"
	"github.com/EndoTheDev/omega/agent/testutil"
	"github.com/EndoTheDev/omega/core"
	"github.com/EndoTheDev/omega/harness/prompt"
)

// fixedSectioner contributes one section at a fixed order: the stub a capsule's
// PromptSections would return, with the mount order deliberately unrelated to Order.
type fixedSectioner struct{ section core.PromptSection }

func (s fixedSectioner) PromptSections(core.PromptBuildOptions) []core.PromptSection {
	return []core.PromptSection{s.section}
}

func TestPromptInspectDumpsTheAssembledPrompt(t *testing.T) {
	mctx := &core.Context{}
	if _, err := agent.MountAllAPI([]agent.Plugin{NewPluginWithHome(t.TempDir()), prompt.NewPlugin()}, mctx, nil, nil); err != nil {
		t.Fatalf("mount: %v", err)
	}
	builder, ok := mctx.Services().Resolve("prompt").(agent.PromptBuilder)
	if !ok || builder == nil {
		t.Fatal("the prompt need did not resolve to a builder")
	}
	// Mount order says alpha first; Section.Order says beta first. The dump must carry the
	// rendered order, never the registration order.
	mctx.PromptSectioners = append(mctx.PromptSectioners,
		fixedSectioner{core.PromptSection{Title: "Alpha", Body: "alpha body\n", Order: 20}},
		fixedSectioner{core.PromptSection{Title: "Beta", Body: "beta body\n", Order: 10}},
	)

	provider := testutil.NewScripts[agent.Provider]("test",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{
				ID: "c1", Name: promptInspectName, Arguments: map[string]any{},
			}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "done"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)

	events := make(chan core.Event, 256)
	done := make(chan struct{})
	go func() {
		defer close(events)
		defer close(done)
		loop.Loop{}.Run(context.Background(), agent.LoopOptions{
			Provider:      provider,
			Messages:      []core.Message{core.NewUser("dump your system prompt")},
			ToolProviders: mctx.ToolProviders,
			PromptBuilder: builder,
			PromptCustom:  "CUSTOM-LINE: be terse",
			CWD:           "/work",
			MaxTurns:      5,
			Events:        events,
		})
	}()

	var dumps []string
	var finish string
	for e := range events {
		switch v := e.(type) {
		case core.ToolResultEvent:
			if v.Message.IsError {
				t.Fatalf("prompt.inspect errored: %s", v.Message.Content)
			}
			dumps = append(dumps, v.Message.Content)
		case core.AgentEnd:
			finish = v.FinishReason
		}
	}
	<-done

	if finish != "stop" {
		t.Fatalf("FinishReason = %q, want stop", finish)
	}
	if len(dumps) != 1 {
		t.Fatalf("tool results = %d, want 1 (the prompt dump)", len(dumps))
	}

	sys, ok := provider.LastMessages[0].(core.System)
	if !ok {
		t.Fatalf("messages[0] = %T, want the system prompt", provider.LastMessages[0])
	}
	if dumps[0] != sys.Content {
		t.Fatalf("dumped prompt != assembled prompt\n--- dumped ---\n%s\n--- assembled ---\n%s", dumps[0], sys.Content)
	}

	beta, alpha := strings.Index(dumps[0], "## Beta"), strings.Index(dumps[0], "## Alpha")
	if beta < 0 || alpha < 0 {
		t.Fatalf("section headers missing from the dump:\n%s", dumps[0])
	}
	if beta > alpha {
		t.Errorf("sections rendered in mount order (alpha at %d, beta at %d): the dump must carry the assembled order", alpha, beta)
	}
	if !strings.Contains(dumps[0], "CUSTOM-LINE: be terse") {
		t.Errorf("custom line missing from the dump:\n%s", dumps[0])
	}
}

// TestPromptInspectWithoutSnapshot pins the honest empty case: a tool run outside a loop
// (no recorded prompt) reports that, never a fabricated empty prompt.
func TestPromptInspectWithoutSnapshot(t *testing.T) {
	if _, err := runPromptInspect(context.Background(), nil); err == nil {
		t.Fatal("runPromptInspect = nil error, want the no-snapshot refusal")
	}
}
