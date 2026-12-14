package agent_test

// The per-module cut: a module's own switch owns its own tools. Off, none of that module's
// tools reach the executable registry and its inventory row is gone, so the prompt's
// offered verdict cannot render off it; on, the exact prior list returns. The tools
// module's master cut (tools_gate_test.go) stays the aggregate above this one, and the
// per-tool fold stays the finer switch inside a module that is on.

import (
	"context"
	"net/http"
	"reflect"
	"sort"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// capsuleOwnership is the tool set each toggleable capsule owns at the base: the module's
// name and the tool names it registers. The names are the ones the capsules land
// (harness/<module>/plugin.go); a natural-name built-in still rides its capsule's provider,
// so terminal owns shell.* and store owns sessions.*.
var capsuleOwnership = []struct {
	module string
	tools  []string
}{
	{"files", []string{"files.batch", "files.edit", "files.glob", "files.grep", "files.read", "files.write"}},
	{"terminal", []string{"shell.kill", "shell.list", "shell.read", "shell.run"}},
	{"kanban", []string{"kanban.batch", "kanban.comment", "kanban.complete", "kanban.create", "kanban.delete", "kanban.list", "kanban.update"}},
	{"memory", []string{"memory.add", "memory.batch", "memory.remove", "memory.replace"}},
	{"skills", []string{"skills.curate", "skills.read", "skills.update", "skills.write"}},
	{"delegate", []string{"delegate.status", "delegate.task"}},
	{"store", []string{"sessions.hygiene", "sessions.search"}},
	{"trust", []string{"verdict.request"}}, {"mcp", []string{"proof.echo"}},
}

// capsuleTools is one module-bound provider: the shape the mount surface wraps every
// capsule's registered tool set in.
type capsuleTools struct {
	module string
	tools  map[string]core.Tool
}

func (c capsuleTools) Tools() map[string]core.Tool { return c.tools }
func (c capsuleTools) Module() string              { return c.module }

// capsuleAgent builds an agent carrying every capsule's tool set and inventory row.
func capsuleAgent() *agent.Agent {
	var providers []core.ToolProvider
	var infos []core.ExtensionInfo
	for _, row := range capsuleOwnership {
		set := make(map[string]core.Tool, len(row.tools))
		list := make([]core.ToolInfo, 0, len(row.tools))
		for _, name := range row.tools {
			set[name] = core.Tool{Description: name + " tool"}
			list = append(list, core.ToolInfo{Name: name, Description: name + " tool"})
		}
		providers = append(providers, capsuleTools{module: row.module, tools: set})
		infos = append(infos, core.ExtensionInfo{Name: row.module, Tools: len(list), ToolList: list})
	}
	a := agent.NewAgent(nil, nil, 0)
	a.SetToolProviders(providers)
	a.SetExtensionInfos(infos)
	return a
}

// capsuleSwitch answers the mount state of the capsule catalog: every module is mounted
// except the names in off, and a name outside the catalog is unknown (no switch).
func capsuleSwitch(off ...string) func(name string) (mounted, known bool) {
	offSet := make(map[string]bool, len(off))
	for _, name := range off {
		offSet[name] = true
	}
	return func(name string) (bool, bool) {
		for _, row := range capsuleOwnership {
			if row.module == name {
				return !offSet[name], true
			}
		}
		return true, false
	}
}

// infosHas reports whether the inventory still carries one module's row.
func infosHas(infos []core.ExtensionInfo, name string) bool {
	for _, info := range infos {
		if info.Name == name {
			return true
		}
	}
	return false
}

// TestModuleSwitchCutsItsOwnTools walks every capsule row: off removes exactly that
// module's tools and inventory row, on restores the exact prior list.
func TestModuleSwitchCutsItsOwnTools(t *testing.T) {
	baseline := toolNames(capsuleAgent().Tools())
	for _, row := range capsuleOwnership {
		t.Run(row.module, func(t *testing.T) {
			a := capsuleAgent()
			a.SetModuleStateSource(capsuleSwitch(row.module))

			tools := a.Tools()
			for _, name := range row.tools {
				if _, offered := tools[name]; offered {
					t.Fatalf("%s still offered with the %s module off", name, row.module)
				}
			}
			if want := len(baseline) - len(row.tools); len(tools) != want {
				t.Fatalf("registry with %s off carries %d tools, want %d: %v", row.module, len(tools), want, toolNames(tools))
			}
			if infosHas(a.ExtensionInfos(), row.module) {
				t.Fatalf("inventory still lists %s with the module off", row.module)
			}
			// The prompt's offered verdict reads the same inventory: no row, no claim.
			opts := core.PromptBuildOptions{Extensions: a.ExtensionInfos()}
			if opts.ToolEnabled(row.tools[0]) {
				t.Fatalf("prompt still treats %s as offered with %s off", row.tools[0], row.module)
			}

			a.SetModuleStateSource(capsuleSwitch())
			if got := toolNames(a.Tools()); !reflect.DeepEqual(got, baseline) {
				t.Fatalf("registry after re-enabling %s = %v, want %v", row.module, got, baseline)
			}
			if !infosHas(a.ExtensionInfos(), row.module) {
				t.Fatalf("inventory lost %s after re-enabling", row.module)
			}
		})
	}
}

// TestModuleSwitchLeavesTheOtherModulesAlone: one module off cuts that module only.
func TestModuleSwitchLeavesTheOtherModulesAlone(t *testing.T) {
	a := capsuleAgent()
	a.SetModuleStateSource(capsuleSwitch("skills"))
	got := toolNames(a.Tools())
	var want []string
	for _, row := range capsuleOwnership {
		if row.module == "skills" {
			continue
		}
		want = append(want, row.tools...)
	}
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("registry with skills off = %v, want %v", got, want)
	}
}

// TestModuleSwitchAbsentIsNotOff: a module the catalog does not carry has no switch to be
// off. A capsule removed from the build leaves its capability intact.
func TestModuleSwitchAbsentIsNotOff(t *testing.T) {
	a := capsuleAgent()
	a.SetModuleStateSource(func(string) (bool, bool) { return false, false })
	if got := toolNames(a.Tools()); !reflect.DeepEqual(got, toolNames(capsuleAgent().Tools())) {
		t.Fatalf("registry with an unknown name answered off = %v, want every capsule intact", got)
	}
	if !infosHas(a.ExtensionInfos(), "skills") {
		t.Fatal("inventory lost a row for a module the catalog does not carry")
	}
}

// TestModuleSwitchKeepsHostProviders: a provider that carries no module is the host's own
// and never answers to a module switch.
func TestModuleSwitchKeepsHostProviders(t *testing.T) {
	a := agent.NewAgent(nil, nil, 0)
	a.SetToolProviders([]core.ToolProvider{
		registryToolProvider{"host.tool": {Description: "the host's own"}},
	})
	a.SetModuleStateSource(func(name string) (bool, bool) {
		return name == "tools", true // every capsule off except the tools master switch
	})
	if got := toolNames(a.Tools()); !reflect.DeepEqual(got, []string{"host.tool"}) {
		t.Fatalf("host provider cut by a module switch: %v", got)
	}
}

// registryToolProvider is a tool provider with no module binding (the api suite's shape).
type registryToolProvider map[string]core.Tool

func (p registryToolProvider) Tools() map[string]core.Tool { return p }

// surfaceCapsule is one toggleable capsule that lands every journaled surface: a tool, a
// command, a panel, a route and a CLI subcommand.
type surfaceCapsule struct{}

func (surfaceCapsule) Name() string       { return "surface" }
func (surfaceCapsule) Provides() []string { return []string{"tools"} }
func (surfaceCapsule) Requires() []string { return nil }
func (surfaceCapsule) Toggleable() bool   { return true }

func (surfaceCapsule) MountWithAPI(_ *core.Context, api *agent.ExtensionAPI) error {
	if err := api.RegisterTool("surface.probe", core.Tool{Description: "probe"}); err != nil {
		return err
	}
	if err := api.RegisterCommand("/probe", "probe the surface", nil, func(context.Context, string, string) (core.CommandResult, error) {
		return core.CommandResult{}, nil
	}); err != nil {
		return err
	}
	if err := api.RegisterPanelProvider(surfacePanel{}); err != nil {
		return err
	}
	if err := api.RegisterRoute("GET /surface/probe", func(http.ResponseWriter, *http.Request) {}); err != nil {
		return err
	}
	return api.RegisterSubcommand(agent.Subcommand{
		CommandDoc: agent.CommandDoc{
			Name:    "probe",
			Summary: "probe the surface",
			Usage:   []string{"omega probe"},
			Example: "omega probe",
		},
		Handler: func([]string) error { return nil },
	})
}

// surfacePanel is the capsule's panel provider.
type surfacePanel struct{}

func (surfacePanel) Panels() []core.Panel {
	return []core.Panel{{ID: "surface.probe", Title: "probe"}}
}
func (surfacePanel) HandleAction(core.ActionCall) (any, error) { return nil, nil }

// surfaceState reads every surface the capsule lands, as a comparable set.
func surfaceState(ctx *core.Context, reg *agent.Registry) map[string]bool {
	state := map[string]bool{}
	for _, c := range ctx.Commands {
		state["command:"+c.Name] = true
	}
	for _, rt := range ctx.ModuleRoutes {
		state["route:"+rt.Pattern] = true
	}
	for _, pp := range ctx.PanelProviders {
		for _, panel := range pp.Panels() {
			state["panel:"+panel.ID] = true
		}
	}
	for _, s := range reg.Subcommands() {
		state["subcommand:"+s.Name] = true
	}
	for _, tp := range ctx.ToolProviders {
		for name := range tp.Tools() {
			state["tool:"+name] = true
		}
	}
	return state
}

// TestModuleSwitchOffRefusesItsCommandsAndPanel: a module switched off leaves none of its
// commands, panel, route, subcommand or tool live, and switching it back on restores the
// exact prior surface. At boot the module never mounts; a live toggle replays the journal.
func TestModuleSwitchOffRefusesItsCommandsAndPanel(t *testing.T) {
	want := []string{
		"command:/probe",
		"panel:surface.probe",
		"route:GET /surface/probe",
		"subcommand:probe",
		"tool:surface.probe",
	}
	hasAll := func(t *testing.T, ctx *core.Context, reg *agent.Registry, wantOn bool) {
		t.Helper()
		state := surfaceState(ctx, reg)
		for _, name := range want {
			if state[name] != wantOn {
				t.Fatalf("%s live = %v, want %v (surface: %v)", name, state[name], wantOn, state)
			}
		}
	}

	// A live toggle: mounted, switched off, switched back on.
	ctx := &core.Context{}
	reg, err := agent.MountAllAPI([]agent.Plugin{surfaceCapsule{}}, ctx, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	hasAll(t, ctx, reg, true)
	if err := reg.Toggle(ctx, "surface", false, core.StartDeps{}); err != nil {
		t.Fatal(err)
	}
	hasAll(t, ctx, reg, false)
	if err := reg.Toggle(ctx, "surface", true, core.StartDeps{}); err != nil {
		t.Fatal(err)
	}
	hasAll(t, ctx, reg, true)

	// The boot path: a module named in the disable list never mounts at all.
	bootCtx := &core.Context{}
	bootReg, err := agent.MountAllAPI([]agent.Plugin{surfaceCapsule{}}, bootCtx, nil, []string{"surface"})
	if err != nil {
		t.Fatal(err)
	}
	hasAll(t, bootCtx, bootReg, false)
}

// TestGatedToolsFollowTheirGateModule: a tool that declares GatedBy leaves the executable
// registry while that module is off - its own module staying on - and the gate map the loop
// reads names the module, so the call answers the switch, not "unknown tool". A catalog
// without the gate module never cuts.
func TestGatedToolsFollowTheirGateModule(t *testing.T) {
	build := func() *agent.Agent {
		a := agent.NewAgent(nil, nil, 0)
		a.SetToolProviders([]core.ToolProvider{
			capsuleTools{module: "terminal", tools: map[string]core.Tool{
				"shell.run":     {Description: "gated", GatedBy: "trust"},
				"shell.list":    {Description: "gated", GatedBy: "trust"},
				"shell.private": {Description: "ungated"},
			}},
		})
		return a
	}
	switchCatalog := func(off ...string) func(name string) (bool, bool) {
		known := map[string]bool{"terminal": true, "trust": true}
		offSet := map[string]bool{}
		for _, n := range off {
			offSet[n] = true
		}
		return func(name string) (bool, bool) {
			if !known[name] {
				return true, false
			}
			return !offSet[name], true
		}
	}

	on := build()
	on.SetModuleStateSource(switchCatalog())
	if _, ok := on.Tools()["shell.run"]; !ok {
		t.Fatal("shell.run missing with the gate module on")
	}

	off := build()
	off.SetModuleStateSource(switchCatalog("trust"))
	tools := off.Tools()
	if _, ok := tools["shell.run"]; ok {
		t.Fatal("shell.run offered with its gate module off")
	}
	if _, ok := tools["shell.list"]; ok {
		t.Fatal("shell.list offered with its gate module off")
	}
	if _, ok := tools["shell.private"]; !ok {
		t.Fatal("an ungated sibling was cut with the gate module off")
	}

	// A catalog that does not carry the gate module: no switch, no cut.
	absent := build()
	absent.SetModuleStateSource(func(string) (bool, bool) { return true, false })
	if _, ok := absent.Tools()["shell.run"]; !ok {
		t.Fatal("a gated tool was cut by a module the catalog does not carry")
	}
}

// TestModuleCutLeavesThePerToolFoldWorking: inside a module that is on, the per-tool fold
// still removes exactly the named tool and leaves its siblings; a cut module beside it
// does not disturb that.
func TestModuleCutLeavesThePerToolFoldWorking(t *testing.T) {
	a := capsuleAgent()
	a.SetModuleStateSource(capsuleSwitch("skills"))
	a.SetDisabledTools([]string{"files.read"})

	tools := a.Tools()
	if _, offered := tools["files.read"]; offered {
		t.Fatal("files.read still offered with the per-tool fold naming it")
	}
	for _, want := range []string{"files.edit", "files.write", "memory.add"} {
		if _, offered := tools[want]; !offered {
			t.Fatalf("%s missing: the per-tool fold must cut only its own name", want)
		}
	}
	if _, offered := tools["skills.read"]; offered {
		t.Fatal("skills.read offered with the skills module off")
	}
}
