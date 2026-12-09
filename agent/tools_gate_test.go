package agent_test

// The tools module's master cut on the executable registry. The switch owns OFFERING:
// while it is off Agent.Tools serves nothing and the run is toolless, while the
// fold-aware management read keeps its rows (the per-tool switch inside an on module).

import (
	"reflect"
	"sort"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// gateAgent builds an agent whose registry carries one capsule tool.
func gateAgent() *agent.Agent {
	return agent.NewAgent(nil, map[string]core.Tool{
		"demo.echo": {Description: "echo the argument"},
	}, 0)
}

func toolNames(tools map[string]core.Tool) []string {
	names := make([]string, 0, len(tools))
	for name := range tools {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// setToolsModule installs a mount-state source whose answer for the tools module is on.
func setToolsModule(a *agent.Agent, on bool) {
	a.SetModuleStateSource(func(name string) (bool, bool) {
		if name == "tools" {
			return on, true
		}
		return true, false
	})
}

// TestToolsModuleGateCutsTheExecutableRegistry: off, the registry serves no tool; on, the
// exact prior list returns.
func TestToolsModuleGateCutsTheExecutableRegistry(t *testing.T) {
	a := gateAgent()
	// No source = no toggle seam: the boot posture keeps every module on.
	before := toolNames(a.Tools())
	if !reflect.DeepEqual(before, []string{"demo.echo"}) {
		t.Fatalf("baseline registry = %v, want [demo.echo]", before)
	}

	setToolsModule(a, false)
	if got := a.Tools(); len(got) != 0 {
		t.Fatalf("registry with the tools module off = %v, want empty", toolNames(got))
	}
	if a.ToolsOffered() {
		t.Fatal("ToolsOffered = true with the tools module off")
	}
	// The management read keeps the inventory: the finer per-tool switch still has rows.
	all, fold := a.ToolsWithDisabled()
	if len(all) != 1 || len(fold) != 0 {
		t.Fatalf("ToolsWithDisabled = %d tools / %d folded, want 1 / 0", len(all), len(fold))
	}

	setToolsModule(a, true)
	if !a.ToolsOffered() {
		t.Fatal("ToolsOffered = false with the tools module on")
	}
	if got := toolNames(a.Tools()); !reflect.DeepEqual(got, before) {
		t.Fatalf("restored registry = %v, want %v", got, before)
	}
}

// TestToolsModuleAbsentIsNotOff: a catalog without the tools module has no switch to be
// off. A capsule removed from the build must leave its capability intact.
func TestToolsModuleAbsentIsNotOff(t *testing.T) {
	a := gateAgent()
	a.SetModuleStateSource(func(string) (bool, bool) { return false, false })
	if !a.ToolsOffered() {
		t.Fatal("ToolsOffered = false for a module the catalog does not carry")
	}
	if got := toolNames(a.Tools()); !reflect.DeepEqual(got, []string{"demo.echo"}) {
		t.Fatalf("registry without the tools module = %v, want the tool intact", got)
	}
}
