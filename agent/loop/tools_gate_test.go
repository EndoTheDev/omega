package loop

// The tools master cut at the request boundary: with the tools module off the provider
// receives no tool schema at all - not a capsule's and not the loop's own built-ins. The
// proof is the schema block handed to Provider.Stream, never the registry read.

import (
	"context"
	"reflect"
	"sort"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/agent/testutil"
	"github.com/EndoTheDev/omega/core"
)

// gateToolProvider is one mounted capsule's contribution.
type gateToolProvider struct{}

func (gateToolProvider) Tools() map[string]core.Tool {
	return map[string]core.Tool{
		"demo.echo": {Description: "echo the argument"},
	}
}

// offeredSchemas runs one full agent turn and returns the tool names the provider saw,
// name-sorted. toolsOn is the live state of the tools module.
func offeredSchemas(t *testing.T, toolsOn bool) []string {
	t.Helper()
	provider := testutil.New[agent.Provider]("fake",
		core.StreamEnd{Type: "stream_end", FinishReason: "stop"},
	)
	ag := agent.NewAgent(provider, nil, 0)
	ag.SetLoopProvider(Loop{})
	ag.SetToolProviders([]core.ToolProvider{gateToolProvider{}})
	// The yield harness arms the loop's four navigation built-ins; they ride the tools
	// block like any capsule's schema.
	ag.SetYieldLedger(agent.NewMemYieldLedger())
	ag.SetYieldWake(func(string, core.YieldResult) {})
	ag.SetModuleStateSource(func(name string) (bool, bool) {
		if name == "tools" {
			return toolsOn, true
		}
		return true, false
	})

	for range ag.Run(context.Background(), []core.Message{core.NewUser("hi")}, nil) {
	}

	names := make([]string, 0, len(provider.LastTools))
	for _, schema := range provider.LastTools {
		names = append(names, schema.Name)
	}
	sort.Strings(names)
	return names
}

// TestToolsModuleOffSendsNoSchemas: off, the request carries no tool at all.
func TestToolsModuleOffSendsNoSchemas(t *testing.T) {
	if got := offeredSchemas(t, false); len(got) != 0 {
		t.Fatalf("provider received %v with the tools module off, want no tool", got)
	}
}

// TestToolsModuleOnRestoresTheSchemas: on, the capsule tool and the four built-ins return.
func TestToolsModuleOnRestoresTheSchemas(t *testing.T) {
	want := []string{
		"demo.echo",
		"toolcalls.cancel",
		"toolcalls.get",
		"toolcalls.list",
		"toolcalls.wait",
	}
	if got := offeredSchemas(t, true); !reflect.DeepEqual(got, want) {
		t.Fatalf("provider received %v, want %v", got, want)
	}
}
