package loop

// The per-module cut at the request boundary and across a live switch. A module switched
// off offers no schema of its own on the next run, and a call it left in flight settles:
// the tool set is fixed for a run, so a call the model already made still executes and
// answers, while the run after the switch refuses the same call with a clear
// "unknown tool" result instead of crashing the loop.

import (
	"context"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/agent/testutil"
	"github.com/EndoTheDev/omega/core"
)

// moduleTools is one capsule's tool set, bound to the capsule that landed it.
type moduleTools struct {
	module string
	tools  map[string]core.Tool
}

func (m moduleTools) Tools() map[string]core.Tool { return m.tools }
func (m moduleTools) Module() string              { return m.module }

// capsuleProviders is the mounted set the loop tests run over: skills and files, each on
// its own module, with a runnable skills.read.
func capsuleProviders() []core.ToolProvider {
	return []core.ToolProvider{
		moduleTools{module: "skills", tools: map[string]core.Tool{
			"skills.read": {Description: "load a skill", Run: func(context.Context, map[string]any) (string, error) {
				return "skill body", nil
			}},
		}},
		moduleTools{module: "files", tools: map[string]core.Tool{
			"files.read": {Description: "read a file", Run: func(context.Context, map[string]any) (string, error) {
				return "file body", nil
			}},
		}},
	}
}

// moduleStateSource answers every catalog module at mounted except the names in off.
func moduleStateSource(off ...string) func(name string) (mounted, known bool) {
	offSet := make(map[string]bool, len(off))
	for _, name := range off {
		offSet[name] = true
	}
	return func(name string) (bool, bool) {
		for _, module := range []string{"skills", "files", "tools", "terminal", "trust"} {
			if name == module {
				return !offSet[name], true
			}
		}
		return true, false
	}
}

// lastSchemaNames runs one turn against a fake provider and returns the tool names the
// provider was offered, sorted.
func lastSchemaNames(t *testing.T, source func(name string) (bool, bool)) []string {
	t.Helper()
	provider := testutil.New[agent.Provider]("fake", core.StreamEnd{Type: "stream_end", FinishReason: "stop"})
	ag := agent.NewAgent(provider, nil, 0)
	ag.SetLoopProvider(Loop{})
	ag.SetToolProviders(capsuleProviders())
	ag.SetModuleStateSource(source)
	for range ag.Run(context.Background(), []core.Message{core.NewUser("hi")}, nil) {
	}
	names := make([]string, 0, len(provider.LastTools))
	for _, schema := range provider.LastTools {
		names = append(names, schema.Name)
	}
	sort.Strings(names)
	return names
}

// TestModuleOffSendsNoSchemas: each capsule's switch cuts its own schema, and only its own.
func TestModuleOffSendsNoSchemas(t *testing.T) {
	cases := []struct {
		module string
		want   []string
	}{
		{"skills", []string{"files.read"}},
		{"files", []string{"skills.read"}},
	}
	for _, tc := range cases {
		t.Run(tc.module, func(t *testing.T) {
			got := lastSchemaNames(t, moduleStateSource(tc.module))
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("provider received %v with %s off, want %v", got, tc.module, tc.want)
			}
			if got := lastSchemaNames(t, moduleStateSource()); !reflect.DeepEqual(got, []string{"files.read", "skills.read"}) {
				t.Fatalf("provider received %v with both modules on, want both schemas", got)
			}
		})
	}
}

// TestModuleSwitchMidSessionSettles: a run in flight keeps the tool set it started with, so
// a call the model already made settles and answers; the next run refutes the same call
// with a clear error. The loop never panics on a module that went off under it.
func TestModuleSwitchMidSessionSettles(t *testing.T) {
	provider := testutil.NewScripts[agent.Provider]("fake",
		// Run 1, call 1: the model asks the module's tool.
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "skills.read", Arguments: map[string]any{}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		// Run 1, call 2: the tool answered, the model closes the turn.
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "done"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
		// Run 2, call 3: the module is off, and the model still asks for it.
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c2", Name: "skills.read", Arguments: map[string]any{}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		// Run 2, call 4: the refusal came back as a tool result, the loop carries on.
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "fine"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)
	ag := agent.NewAgent(provider, nil, 0)
	ag.SetLoopProvider(Loop{})
	ag.SetToolProviders(capsuleProviders())
	ag.SetModuleStateSource(moduleStateSource())

	first := drainRun(t, ag, "read a skill")
	if first.toolResult != "skill body" {
		t.Fatalf("in-flight call result = %q, want the tool's own answer", first.toolResult)
	}
	if first.finish != "stop" {
		t.Fatalf("run 1 finish = %q, want stop", first.finish)
	}

	ag.SetModuleStateSource(moduleStateSource("skills"))

	second := drainRun(t, ag, "read it again")
	if second.finish != "stop" {
		t.Fatalf("run 2 finish = %q, want stop (the refusal is a tool result, not a run error)", second.finish)
	}
	if !strings.Contains(second.toolResult, "unknown tool: skills.read") {
		t.Fatalf("run 2 tool result = %q, want a clear unknown-tool refusal", second.toolResult)
	}
	if got := schemaNames(provider.LastTools); !reflect.DeepEqual(got, []string{"files.read"}) {
		t.Fatalf("run 2 schemas = %v, want the off module's tool absent", got)
	}
}

// runOutcome is what one drained run left behind.
type runOutcome struct {
	toolResult string
	finish     string
}

// drainRun runs one conversation turn and collects the last tool result and the end reason.
func drainRun(t *testing.T, ag *agent.Agent, text string) runOutcome {
	t.Helper()
	var out runOutcome
	for event := range ag.Run(context.Background(), []core.Message{core.NewUser(text)}, nil) {
		switch e := event.(type) {
		case core.ToolResultEvent:
			out.toolResult = e.Message.Content
		case core.AgentEnd:
			out.finish = e.FinishReason
		}
	}
	return out
}

// schemaNames returns the sorted names of one provider request's schema block.
func schemaNames(schemas []core.ToolSchema) []string {
	names := make([]string, 0, len(schemas))
	for _, schema := range schemas {
		names = append(names, schema.Name)
	}
	sort.Strings(names)
	return names
}

// TestProviderLandedGatedToolIsCutOnTheFinishedSet: the gate cut rides the FINISHED tool
// set. terminal's shell tools land through a ToolProvider, after the agent has cut its own
// map, so the loop re-reads the gate state after the merge: with the gate module off the
// tool is absent from the provider's schema block, a call naming it answers the module, and
// its Run never fires.
func TestProviderLandedGatedToolIsCutOnTheFinishedSet(t *testing.T) {
	ran := false
	provider := testutil.NewScripts[agent.Provider]("fake",
		[]core.ProviderStreamEvent{
			core.ToolCallEvent{Type: "tool_call", ToolCall: core.ToolCall{ID: "c1", Name: "shell.run", Arguments: map[string]any{"command": "echo gated"}}},
			core.StreamEnd{Type: "stream_end", FinishReason: "tool_call"},
		},
		[]core.ProviderStreamEvent{
			core.ResponseChunk{Type: "response_chunk", Content: "done"},
			core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
		},
	)
	ag := agent.NewAgent(provider, nil, 0)
	ag.SetLoopProvider(Loop{})
	ag.SetToolProviders([]core.ToolProvider{
		moduleTools{module: "terminal", tools: map[string]core.Tool{
			"shell.run": {
				Description: "run a command",
				GatedBy:     "trust",
				Run: func(context.Context, map[string]any) (string, error) {
					ran = true
					return "ran", nil
				},
			},
			"shell.list": {Description: "list commands", GatedBy: "trust"},
			"shell.echo": {Description: "ungated sibling"},
		}},
	})
	ag.SetModuleStateSource(moduleStateSource("trust"))

	out := drainRun(t, ag, "run echo gated")
	if got := schemaNames(provider.LastTools); !reflect.DeepEqual(got, []string{"shell.echo"}) {
		t.Fatalf("provider schemas = %v, want only the ungated sibling", got)
	}
	if !strings.Contains(out.toolResult, "the trust module is off: shell.run is not offered") {
		t.Fatalf("tool result = %q, want the trust module named", out.toolResult)
	}
	if out.finish != "stop" {
		t.Fatalf("finish = %q, want stop (the refusal is a tool result, not a run error)", out.finish)
	}
	if ran {
		t.Fatal("the gated tool executed with its gate module off")
	}
}
