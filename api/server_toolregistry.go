package api

// server_toolregistry.go: GET /tool-registry, the ONE payload naming every tool the model
// can be offered - each module with its own one-liner, the tools it registers under their
// live names and descriptions, and whether the serving agent's config offers each of them.
// The loop's built-ins ride the same payload from agent.BuiltinTools, the table
// agent/toolcalls.go builds its schema from (one table, two readers).
//
// Read model only: the module registry owns the module rows, the serving agent's inventory
// owns tool ownership and the live descriptions, and core.PromptBuildOptions.ToolsEnabled
// owns the offered verdict - this file adds no second copy of any of them.

import (
	"context"
	"net/http"
	"sort"
	"strings"

	"github.com/EndoTheDev/omega/agent"
	"github.com/EndoTheDev/omega/core"
)

// toolRegistryPayload is the GET /tool-registry wire shape. Both arrays ride every answer,
// [] when empty, so a surface never tests for null.
type toolRegistryPayload struct {
	Modules  []toolRegistryModule  `json:"modules"`
	Builtins []toolRegistryBuiltin `json:"builtins"`
}

// toolRegistryModule is one module as a group header: the registry's own description, the
// live state, and every tool registered under it.
type toolRegistryModule struct {
	Name        string             `json:"name"`
	Description string             `json:"description"`
	Enabled     bool               `json:"enabled"`
	Toggleable  bool               `json:"toggleable"`
	Tools       []toolRegistryTool `json:"tools"`
}

// toolRegistryTool is one tool as the model would be offered it. name is the module-qualified
// name (module.tool); offered is false for a tool the serving agent's config switches off.
type toolRegistryTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Offered     bool   `json:"offered"`
}

// toolRegistryBuiltin is one loop built-in: always offered while the tools module is on,
// so no offered key. Module names the switch that owns it - the built-ins go dark with the
// tools module, never on their own.
type toolRegistryBuiltin struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Module      string `json:"module"`
}

// handleToolRegistry serves GET /tool-registry[?session=<id>]. A named session answers for
// the agent that serves it; without one the payload describes the daemon's own agent.
func (s *Server) handleToolRegistry(w http.ResponseWriter, r *http.Request) {
	if !getOnly(w, r) {
		return
	}
	payload, err := s.toolRegistryPayload(r.Context(), strings.TrimSpace(r.URL.Query().Get("session")))
	if err != nil {
		http.Error(w, "tool registry: "+err.Error(), http.StatusInternalServerError)
		return
	}
	writeSettingsJSON(w, payload)
}

// registryView is one agent's tool inventory: its module rows (tool ownership), its live
// tool union (descriptions with the config's tool_descriptions overrides applied), the
// disable fold, and the tools module's master cut.
type registryView struct {
	infos    []core.ExtensionInfo
	tools    map[string]core.Tool
	fold     map[string]bool
	toolsOff bool
}

// registryViewOf reads one agent's live view. A nil agent is an empty inventory, never a
// panic: a shell without a serving agent still answers the module catalog.
func registryViewOf(a *agent.Agent) registryView {
	if a == nil {
		return registryView{tools: map[string]core.Tool{}}
	}
	tools, fold := a.ToolsWithDisabled()
	if tools == nil {
		tools = map[string]core.Tool{}
	}
	return registryView{infos: a.ExtensionInfos(), tools: tools, fold: fold, toolsOff: !a.ToolsOffered()}
}

// offeredRule is the prompt build's own disable rule, reused verbatim: a tool is offered
// when the run's inventory carries it and the fold does not name it. The tools module's
// master cut rides the same rule - no second copy of the decision exists.
func (v registryView) offeredRule() core.PromptBuildOptions {
	opts := core.PromptBuildOptions{Extensions: v.infos, ToolsOff: v.toolsOff}
	for name := range v.fold {
		opts.DisabledTools = append(opts.DisabledTools, name)
	}
	sort.Strings(opts.DisabledTools)
	return opts
}

// toolOwnership is one tool and the module that registered it.
type toolOwnership struct {
	module string
	name   string
	desc   string
}

// toolRegistryPayload assembles the payload. sessionID empty answers the global shape.
func (s *Server) toolRegistryPayload(ctx context.Context, sessionID string) (toolRegistryPayload, error) {
	// The host's agent is the name space: it mounts every module the process serves, and a
	// session's agent sees only a subset of them. The serving agent decides what is offered
	// (its config can disable a module) and may refine a description with its own override.
	host := registryViewOf(s.Agent())
	serving := host
	if sessionID != "" {
		ag, err := s.AgentForSession(ctx, sessionID)
		if err != nil {
			return toolRegistryPayload{}, err
		}
		if ag != nil {
			serving = registryViewOf(ag)
		}
	}

	offered := serving.offeredRule()
	groups := make(map[string][]toolRegistryTool)
	for _, row := range toolRows(host, serving) {
		groups[row.module] = append(groups[row.module], toolRegistryTool{
			Name:        row.name,
			Description: row.desc,
			Offered:     offered.ToolsEnabled(row.name),
		})
	}
	for module := range groups {
		sort.Slice(groups[module], func(i, j int) bool { return groups[module][i].Name < groups[module][j].Name })
	}
	return toolRegistryPayload{Modules: s.moduleGroups(host, groups), Builtins: serving.builtinRows()}, nil
}

// toolRows collects every tool the host can offer with the module that registered it. A
// tool's description is the most specific live text: the mount row's, then the host
// registry's (its config overrides applied), then the serving agent's own (its overrides).
func toolRows(host, serving registryView) []toolOwnership {
	var out []toolOwnership
	seen := make(map[string]bool)
	add := func(module, name, fallback string) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		description := fallback
		if tool, ok := host.tools[name]; ok {
			description = tool.Description
		}
		if tool, ok := serving.tools[name]; ok {
			description = tool.Description
		}
		out = append(out, toolOwnership{module: module, name: name, desc: description})
	}
	for _, info := range host.infos {
		for _, tool := range info.ToolList {
			add(info.Name, tool.Name, tool.Description)
		}
	}
	// A tool no inventory row names (a directly-registered tool, a hand-built agent) still
	// gets a home: the module its dotted name claims. Alias shims are not inventory.
	for _, view := range []registryView{host, serving} {
		for _, name := range sortedToolNames(view.tools) {
			if view.tools[name].AliasOf == "" {
				add(modulePrefix(name), name, view.tools[name].Description)
			}
		}
	}
	return out
}

// sortedToolNames returns one view's tool names, sorted.
func sortedToolNames(tools map[string]core.Tool) []string {
	names := make([]string, 0, len(tools))
	for name := range tools {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// modulePrefix is the module a dotted tool name claims (module.tool).
func modulePrefix(name string) string {
	if i := strings.IndexByte(name, '.'); i > 0 {
		return name[:i]
	}
	return name
}

// moduleGroups renders the module headers, name-sorted. The module registry owns the rows
// and their one-liners; a module the inventory knows but the catalog does not (the serving
// shell) keeps its inventory description and is never toggleable.
func (s *Server) moduleGroups(host registryView, groups map[string][]toolRegistryTool) []toolRegistryModule {
	byName := make(map[string]toolRegistryModule, len(groups))
	descriptions := make(map[string]string, len(host.infos))
	for _, info := range host.infos {
		descriptions[info.Name] = info.Description
	}
	if toggles := s.ModuleToggles(); toggles != nil {
		for _, status := range toggles.Modules() {
			description := status.Description
			if description == "" {
				description = descriptions[status.Name]
			}
			byName[status.Name] = toolRegistryModule{
				Name:        status.Name,
				Description: description,
				Enabled:     status.State == "mounted",
				Toggleable:  status.Toggleable,
			}
		}
	}
	// A group the catalog does not name still has tools to show: it is mounted (its
	// inventory row exists), so enabled, and never toggleable.
	for module := range groups {
		if _, ok := byName[module]; ok {
			continue
		}
		byName[module] = toolRegistryModule{Name: module, Description: descriptions[module], Enabled: true}
	}
	out := make([]toolRegistryModule, 0, len(byName))
	for module, row := range byName {
		row.Tools = groups[module]
		if row.Tools == nil {
			row.Tools = []toolRegistryTool{}
		}
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// builtinToolsModule is the switch the loop's built-ins ride: the tools module owns every
// callable the loop ships, so its master cut darkens them with the module tools.
const builtinToolsModule = "tools"

// builtinRows renders the loop's built-in table, name-sorted, while the tools module is on.
// Off, the model can call none of them, so the payload names none.
func (v registryView) builtinRows() []toolRegistryBuiltin {
	out := make([]toolRegistryBuiltin, 0)
	if v.toolsOff {
		return out
	}
	specs := agent.BuiltinTools()
	for _, spec := range specs {
		out = append(out, toolRegistryBuiltin{Name: spec.Name, Description: spec.Description, Module: builtinToolsModule})
	}
	return out
}
