package api

// GET /tool-registry tests: ONE payload names every registered tool exactly once under the
// module that registered it, carries the live description (a tool_descriptions override lands
// there), marks the offered flag from the serving agent's own rule, and names the loop's
// built-ins off the toolcalls table.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"testing"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// registryToolProvider is one module's registered tool set (the package already has a
// struct-shaped fakeToolProvider; this one carries a literal set).
type registryToolProvider map[string]core.Tool

func (p registryToolProvider) Tools() map[string]core.Tool { return p }

// toolRegistryAgent builds an agent with the inventory a mounted module set leaves behind.
func toolRegistryAgent(infos []core.ExtensionInfo, tools map[string]core.Tool, overrides map[string]string, fold []string) *agent.Agent {
	a := agent.NewAgent(newMockProvider("mock"), nil, 0)
	a.SetLoopProvider(testLoop{})
	a.SetExtensionInfos(infos)
	a.SetToolProviders([]core.ToolProvider{registryToolProvider(tools)})
	a.SetToolDescriptions(overrides)
	a.SetDisabledTools(fold)
	return a
}

// ownerStore answers the per-agent routing face (only SessionOwner is ever read).
type ownerStore struct {
	agent.StoreProvider
	owner string
}

func (o ownerStore) SessionOwner(string) string { return o.owner }

// fetchToolRegistry GETs the endpoint and decodes the payload.
func fetchToolRegistry(t *testing.T, s *Server, query string) *toolRegistryPayload {
	t.Helper()
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/tool-registry"+query, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /tool-registry%s: %d %s", query, rec.Code, rec.Body)
	}
	var payload toolRegistryPayload
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return &payload
}

// groupOf returns the module row named name.
func groupOf(t *testing.T, payload *toolRegistryPayload, name string) toolRegistryModule {
	t.Helper()
	for _, module := range payload.Modules {
		if module.Name == name {
			return module
		}
	}
	t.Fatalf("module %q missing from payload: %+v", name, payload.Modules)
	return toolRegistryModule{}
}

// hostInfos is the mounted inventory the tests serve.
func hostInfos() []core.ExtensionInfo {
	return []core.ExtensionInfo{
		{
			Name:        "files",
			Description: "files: read, search and edit files in the workspace",
			Tools:       4,
			ToolList: []core.ToolInfo{
				{Name: "files.edit", Description: "edit a file"},
				{Name: "files.glob", Description: "find files by name"},
				{Name: "files.grep", Description: "search file contents"},
				{Name: "files.read", Description: "read a file"},
			},
		},
		{
			Name:        "memory",
			Description: "durable memory: facts saved and recalled across sessions",
			Tools:       1,
			ToolList:    []core.ToolInfo{{Name: "memory.save", Description: "save a fact"}},
		},
	}
}

// hostTools is the live registry the same modules mounted.
func hostTools() map[string]core.Tool {
	return map[string]core.Tool{
		"files.edit":  {Description: "edit a file"},
		"files.glob":  {Description: "find files by name"},
		"files.grep":  {Description: "search file contents"},
		"files.read":  {Description: "read a file"},
		"memory.save": {Description: "save a fact"},
	}
}

func TestToolRegistryGlobalPayload(t *testing.T) {
	modules := &fakeModules{mods: []core.ModuleStatus{
		fakeModule("files", "mounted", true),
		fakeModule("memory", "mounted", true),
		fakeModule("cron", "disabled", true),
	}}
	a := toolRegistryAgent(hostInfos(), hostTools(), map[string]string{"files.edit": "edit a file (house style)"}, nil)
	s := NewServer(a, nil, nil, nil, modules, nil)

	payload := fetchToolRegistry(t, s, "")

	// Modules come name-sorted, with the registry's own state.
	var names []string
	for _, module := range payload.Modules {
		names = append(names, module.Name)
	}
	wantModules := []string{"cron", "files", "memory"}
	if len(names) != len(wantModules) {
		t.Fatalf("modules = %v, want %v", names, wantModules)
	}
	for i, name := range wantModules {
		if names[i] != name {
			t.Fatalf("modules = %v, want %v (alphabetical)", names, wantModules)
		}
	}
	if cron := groupOf(t, payload, "cron"); cron.Enabled || !cron.Toggleable || len(cron.Tools) != 0 {
		t.Fatalf("cron = %+v, want a disabled toggleable module with no tools", cron)
	}
	if files := groupOf(t, payload, "files"); files.Description != "files: read, search and edit files in the workspace" || !files.Enabled || !files.Toggleable {
		t.Fatalf("files header = %+v, want the module's own one-liner and mounted state", files)
	}

	// Every registered tool appears exactly once, alphabetical inside its group, and the
	// description is the LIVE registry text: the override shows, never the mount-time copy.
	files := groupOf(t, payload, "files")
	var toolNames []string
	for _, tool := range files.Tools {
		toolNames = append(toolNames, tool.Name)
		if tool.Name == "files.edit" && tool.Description != "edit a file (house style)" {
			t.Fatalf("files.edit description = %q, want the tool_descriptions override", tool.Description)
		}
		if !tool.Offered {
			t.Fatalf("%s offered = false, want true for a fresh agent", tool.Name)
		}
	}
	if want := []string{"files.edit", "files.glob", "files.grep", "files.read"}; len(toolNames) != len(want) {
		t.Fatalf("files tools = %v, want %v", toolNames, want)
	} else {
		for i, name := range want {
			if toolNames[i] != name {
				t.Fatalf("files tools = %v, want %v", toolNames, want)
			}
		}
	}

	// The tools module's old agent-side verbs are gone: no group, and no builtin, names them.
	for _, module := range payload.Modules {
		for _, tool := range module.Tools {
			if tool.Name == "prompt.inspect" || tool.Name == "tools.describe" {
				t.Fatalf("%s is still in the registry under %q", tool.Name, module.Name)
			}
		}
	}
	for _, builtin := range payload.Builtins {
		if builtin.Name == "prompt.inspect" || builtin.Name == "tools.describe" {
			t.Fatalf("%s is still a loop builtin", builtin.Name)
		}
	}

	seen := map[string]int{}
	for _, module := range payload.Modules {
		for _, tool := range module.Tools {
			seen[tool.Name]++
			if got := modulePrefix(tool.Name); got != module.Name {
				t.Fatalf("%s sits under %q, want its module prefix %q", tool.Name, module.Name, got)
			}
		}
	}
	for name := range hostTools() {
		if seen[name] != 1 {
			t.Fatalf("tool %q listed %d times, want exactly once", name, seen[name])
		}
	}
	if len(seen) != len(hostTools()) {
		t.Fatalf("payload names %d tools, registry has %d: %v", len(seen), len(hostTools()), seen)
	}

	// Builtins: the toolcalls table, name-sorted, descriptions straight off the same rows.
	specs := agent.BuiltinTools()
	if len(payload.Builtins) != len(specs) {
		t.Fatalf("builtins = %+v, want %d rows", payload.Builtins, len(specs))
	}
	for i, spec := range specs {
		if payload.Builtins[i].Name != spec.Name || payload.Builtins[i].Description != spec.Description {
			t.Fatalf("builtin %d = %+v, want %+v", i, payload.Builtins[i], spec)
		}
	}
	for _, want := range []string{"toolcalls.cancel", "toolcalls.get", "toolcalls.wait"} {
		found := false
		for _, builtin := range payload.Builtins {
			if builtin.Name == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("builtins %+v miss %s", payload.Builtins, want)
		}
	}
}

func TestToolRegistrySessionOffering(t *testing.T) {
	modules := &fakeModules{mods: []core.ModuleStatus{
		fakeModule("files", "mounted", true),
		fakeModule("memory", "mounted", true),
	}}
	host := toolRegistryAgent(hostInfos(), hostTools(), nil, nil)
	s := NewServer(host, nil, ownerStore{owner: "scout"}, nil, modules, nil)
	// The session's agent mounts files only and swears off files.edit: both disable shapes
	// (a module its config never mounted, a tool its fold names) answer offered=false.
	session := toolRegistryAgent([]core.ExtensionInfo{hostInfos()[0]}, map[string]core.Tool{
		"files.edit": {Description: "edit a file"},
		"files.glob": {Description: "find files by name"},
		"files.grep": {Description: "search file contents"},
		"files.read": {Description: "read a file"},
	}, nil, []string{"files.edit"})
	ran := ""
	s.SetAgentRunFactory(func(_ context.Context, name string) (*agent.Agent, error) {
		ran = name
		return session, nil
	})

	payload := fetchToolRegistry(t, s, "?session=sess-scout-1")
	if ran != "scout" {
		t.Fatalf("run factory asked for %q, want scout", ran)
	}

	// memory is in the host's name space even though the session agent never mounted it:
	// the tool keeps its row and says it is not offered.
	memory := groupOf(t, payload, "memory")
	if len(memory.Tools) != 1 || memory.Tools[0].Name != "memory.save" || memory.Tools[0].Offered {
		t.Fatalf("memory = %+v, want memory.save offered=false", memory)
	}
	// The fold, not the mount, turns files.edit off; every other files tool stays offered.
	files := groupOf(t, payload, "files")
	for _, tool := range files.Tools {
		wantOffered := tool.Name != "files.edit"
		if tool.Offered != wantOffered {
			t.Fatalf("%s offered = %v, want %v", tool.Name, tool.Offered, wantOffered)
		}
	}
	// The host keeps its own answer for the same session: the global shape is unaffected.
	global := fetchToolRegistry(t, s, "")
	for _, module := range global.Modules {
		for _, tool := range module.Tools {
			if !tool.Offered {
				t.Fatalf("global payload: %s offered = false, want every mounted tool offered", tool.Name)
			}
		}
	}
}

func TestToolRegistryToolsModuleCut(t *testing.T) {
	modules := &fakeModules{mods: []core.ModuleStatus{
		fakeModule("files", "mounted", true),
		fakeModule("memory", "mounted", true),
		fakeModule("tools", "mounted", true),
	}}
	a := toolRegistryAgent(hostInfos(), hostTools(), nil, nil)
	toolsOn := true
	a.SetModuleStateSource(func(name string) (bool, bool) {
		if name == "tools" {
			return toolsOn, true
		}
		return true, false
	})
	s := NewServer(a, nil, nil, nil, modules, nil)

	// On: every tool is offered and the four built-ins ride the payload under the tools
	// module - the switch that owns them.
	live := fetchToolRegistry(t, s, "")
	specs := agent.BuiltinTools()
	if len(live.Builtins) != len(specs) {
		t.Fatalf("builtins = %+v, want %d rows", live.Builtins, len(specs))
	}
	for _, builtin := range live.Builtins {
		if builtin.Module != "tools" {
			t.Fatalf("builtin %s names module %q, want tools", builtin.Name, builtin.Module)
		}
	}
	for _, module := range live.Modules {
		for _, tool := range module.Tools {
			if !tool.Offered {
				t.Fatalf("%s offered = false with the tools module on", tool.Name)
			}
		}
	}

	// Off: nothing is offered and no built-in is named. The module rows keep their tools -
	// ownership is not offering.
	toolsOn = false
	off := fetchToolRegistry(t, s, "")
	if len(off.Builtins) != 0 {
		t.Fatalf("builtins with the tools module off = %+v, want none", off.Builtins)
	}
	for _, module := range off.Modules {
		for _, tool := range module.Tools {
			if tool.Offered {
				t.Fatalf("%s offered = true with the tools module off", tool.Name)
			}
		}
	}
	if files := groupOf(t, off, "files"); len(files.Tools) != 4 {
		t.Fatalf("files rows with the tools module off = %d, want the module's 4", len(files.Tools))
	}

	// On again: the exact prior offer returns.
	toolsOn = true
	restored := fetchToolRegistry(t, s, "")
	if len(restored.Builtins) != len(live.Builtins) {
		t.Fatalf("builtins after restore = %d, want %d", len(restored.Builtins), len(live.Builtins))
	}
	for _, module := range restored.Modules {
		for _, tool := range module.Tools {
			if !tool.Offered {
				t.Fatalf("%s offered = false after restore", tool.Name)
			}
		}
	}
}

func TestToolsEndpointToolsModuleCut(t *testing.T) {
	a := toolRegistryAgent(hostInfos(), hostTools(), nil, nil)
	toolsOn := true
	a.SetModuleStateSource(func(name string) (bool, bool) {
		if name == "tools" {
			return toolsOn, true
		}
		return true, false
	})
	s := NewServer(a, nil, nil, nil, nil, nil)

	list := func() []string {
		t.Helper()
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/tools", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /tools: %d %s", rec.Code, rec.Body)
		}
		var rows []struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil {
			t.Fatalf("decode /tools: %v", err)
		}
		names := make([]string, 0, len(rows))
		for _, row := range rows {
			names = append(names, row.Name)
		}
		sort.Strings(names)
		return names
	}

	before := list()
	if len(before) != len(hostTools()) {
		t.Fatalf("executable registry = %v, want the %d mounted tools", before, len(hostTools()))
	}
	toolsOn = false
	if got := list(); len(got) != 0 {
		t.Fatalf("executable registry with the tools module off = %v, want empty", got)
	}
	toolsOn = true
	if got := list(); !reflect.DeepEqual(got, before) {
		t.Fatalf("executable registry after restore = %v, want %v", got, before)
	}
}

func TestBuiltinToolsTableIsTheSchemaSource(t *testing.T) {
	board := agent.NewYieldBoard(nil)
	tools := board.Tools()
	specs := agent.BuiltinTools()
	if len(tools) != len(specs) {
		t.Fatalf("Tools has %d rows, table has %d: a row drifted from the table", len(tools), len(specs))
	}
	for _, spec := range specs {
		tool, ok := tools[spec.Name]
		if !ok {
			t.Fatalf("table names %s, Tools does not carry it", spec.Name)
		}
		if tool.Description != spec.Description {
			t.Fatalf("%s description = %q, table says %q", spec.Name, tool.Description, spec.Description)
		}
	}
	var names []string
	for name := range tools {
		names = append(names, name)
	}
	sort.Strings(names)
	want := []string{"toolcalls.cancel", "toolcalls.get", "toolcalls.list", "toolcalls.wait"}
	if len(names) != len(want) {
		t.Fatalf("Tools names = %v, want %v", names, want)
	}
	for i, name := range want {
		if names[i] != name {
			t.Fatalf("Tools names = %v, want %v", names, want)
		}
	}
}

// moduleBoundProvider is one capsule's registered tool set: the shape the mount surface
// lands, carrying the module that owns it.
type moduleBoundProvider struct {
	module string
	tools  map[string]core.Tool
}

func (p moduleBoundProvider) Tools() map[string]core.Tool { return p.tools }
func (p moduleBoundProvider) Module() string              { return p.module }

// TestToolRegistryModuleCut: a module's own switch removes its tools from the payload -
// rows and offering alike - while the other modules keep theirs, and re-enabling restores
// the exact prior list. The tools master cut above it is a different switch (covered by
// TestToolRegistryToolsModuleCut).
func TestToolRegistryModuleCut(t *testing.T) {
	infos := []core.ExtensionInfo{
		{Name: "files", Description: "files", Tools: 2, ToolList: []core.ToolInfo{
			{Name: "files.read", Description: "read a file"},
			{Name: "files.write", Description: "write a file"},
		}},
		{Name: "skills", Description: "skills", Tools: 2, ToolList: []core.ToolInfo{
			{Name: "skills.read", Description: "load a skill"},
			{Name: "skills.write", Description: "save a skill"},
		}},
	}
	providers := []core.ToolProvider{
		moduleBoundProvider{module: "files", tools: map[string]core.Tool{
			"files.read":  {Description: "read a file"},
			"files.write": {Description: "write a file"},
		}},
		moduleBoundProvider{module: "skills", tools: map[string]core.Tool{
			"skills.read":  {Description: "load a skill"},
			"skills.write": {Description: "save a skill"},
		}},
	}
	a := agent.NewAgent(newMockProvider("mock"), nil, 0)
	a.SetLoopProvider(testLoop{})
	a.SetExtensionInfos(infos)
	a.SetToolProviders(providers)
	skillsOn := true
	a.SetModuleStateSource(func(name string) (bool, bool) {
		if name == "skills" {
			return skillsOn, true
		}
		return true, false
	})
	modules := &fakeModules{mods: []core.ModuleStatus{
		fakeModule("files", "mounted", true),
		fakeModule("skills", "disabled", true),
	}}
	s := NewServer(a, nil, nil, nil, modules, nil)

	live := fetchToolRegistry(t, s, "")
	var before []string
	for _, tool := range groupOf(t, live, "skills").Tools {
		before = append(before, tool.Name)
		if !tool.Offered {
			t.Fatalf("%s offered = false with the skills module on", tool.Name)
		}
	}
	if want := []string{"skills.read", "skills.write"}; !reflect.DeepEqual(before, want) {
		t.Fatalf("skills tools = %v, want %v", before, want)
	}

	skillsOn = false
	off := fetchToolRegistry(t, s, "")
	if got := groupOf(t, off, "skills").Tools; len(got) != 0 {
		t.Fatalf("skills tools with the module off = %+v, want none", got)
	}
	if files := groupOf(t, off, "files").Tools; len(files) != 2 {
		t.Fatalf("files tools with skills off = %d, want the module's 2 intact", len(files))
	}

	skillsOn = true
	restored := fetchToolRegistry(t, s, "")
	var after []string
	for _, tool := range groupOf(t, restored, "skills").Tools {
		after = append(after, tool.Name)
	}
	if !reflect.DeepEqual(after, before) {
		t.Fatalf("skills tools after restore = %v, want %v", after, before)
	}
}
