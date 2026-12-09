// omega webui: pure row model for the TOOLS tab - the tool-first shape.
//
// Modules are GROUP HEADERS (one-liner, live tool count, one module-level toggle); every
// tool the model can be offered lists under the module that registered it, as a
// `module.tool` row carrying the LIVE registry description. The payload is the truth:
// GET /tool-registry (api/server_toolregistry.go) renders the same inventory the agent
// loop is offered, so the panel never keeps its own copy of a tool description.

/** One tool on the wire: the payload's name, live description and offered verdict. */
export interface ToolWire {
  name: string;
  description: string;
  offered?: boolean;
}

/** One module on the wire: the group header's identity plus the tools it registers. */
export interface ModuleWire {
  name: string;
  description?: string;
  enabled?: boolean;
  toggleable?: boolean;
  tools?: ToolWire[];
}

/** One loop built-in: always offered while the tools module is on, so no offered key. */
export interface BuiltinWire {
  name: string;
  description: string;
  /** the module switch that owns it: off, the built-ins go dark with that module */
  module?: string;
}

/** The GET /tool-registry body. */
export interface RegistryWire {
  modules?: ModuleWire[];
  builtins?: BuiltinWire[];
}

/** A tool row as the panel renders it. */
export interface ToolRow {
  name: string;
  description: string;
  offered: boolean;
}

/** A module header with its tool rows. */
export interface ToolGroup {
  name: string;
  description: string;
  tools: ToolRow[];
  /** the live tool count the header shows */
  count: number;
  /** true when the config offers none of the group's tools (the header toggle is off) */
  off: boolean;
  /**
   * the module's config state: a module switched off in settings > modules offers no tool,
   * so its pill is a read-only "off" face - the fold cannot re-enable it
   */
  enabled: boolean;
}

// The module one-liners, authored once. The payload's module description is a
// registry-facing sentence; the panel wants a short, tool-oriented line under the name.
// A module this map does not name falls back to the payload's own description.
export const MODULE_ONE_LINERS: Record<string, string> = {
  delegate: "spawn subagents to work a subtask in the background",
  files: "read, search and edit files in the workspace",
  http_channel: "fetch and search the web",
  kanban: "the durable task board: list, create, update and comment on cards",
  mcp: "tools exposed by the configured MCP servers",
  memory: "facts saved and recalled across sessions",
  skills: "reusable procedure files the agent can read, write and curate",
  store: "search past sessions and tidy the session store",
  terminal: "run and manage shell commands",
  tools: "search files by pattern, inspect the prompt, describe a tool",
  verdict: "ask the user to choose before the turn continues",
};

const byName = (a: string, b: string): number => (a < b ? -1 : a > b ? 1 : 0);

/**
 * toolGroups builds the panel's groups. A module with no tools renders no header: this is
 * the tool surface, not the module catalog. Tools sort by name (the prompt's order) and
 * keep the payload's offered verdict.
 */
export function toolGroups(payload: RegistryWire): ToolGroup[] {
  const modules = [...(payload.modules ?? [])].sort((a, b) => byName(a.name, b.name));
  const groups: ToolGroup[] = [];
  for (const module of modules) {
    const tools = (module.tools ?? [])
      .filter((t) => !!t.name)
      .map<ToolRow>((t) => ({
        name: t.name,
        description: t.description ?? "",
        offered: t.offered !== false,
      }))
      .sort((a, b) => byName(a.name, b.name));
    if (tools.length === 0) continue;
    groups.push({
      name: module.name,
      description: MODULE_ONE_LINERS[module.name] || module.description || "",
      tools,
      count: tools.length,
      off: tools.every((t) => !t.offered),
      enabled: module.enabled !== false,
    });
  }
  return groups;
}

/** builtinRows renders the loop's built-ins, name-sorted, with nothing to toggle. */
export function builtinRows(payload: RegistryWire): BuiltinWire[] {
  return [...(payload.builtins ?? [])]
    .filter((b) => !!b.name)
    .sort((a, b) => byName(a.name, b.name));
}

/**
 * isGroupOpen answers the collapsed default: a group is shut until clicked, except while
 * a search runs - there the matches must be visible, so every surviving group opens.
 */
export function isGroupOpen(name: string, open: readonly string[], query: string): boolean {
  if (query.trim()) return true;
  return open.includes(name);
}

/** moduleToggleTargets is the exact tool names a module toggle writes to the fold. */
export function moduleToggleTargets(group: ToolGroup): string[] {
  return group.tools.map((t) => t.name);
}
