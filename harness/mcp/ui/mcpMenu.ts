// EXISTING VERBS ONLY: every row is a route the capsule owns or a pure client intent.
// `edit as yaml` is the config-document door; Edit stays lossless because GET /mcp/servers
// carries args plain and env/header values masked, and POST /mcp/save - the route the
// CLI's `omega mcp edit` rides - swaps a masked value back for the one on disk, so a form
// built on the wire cannot drop an env-carried token.

import type { ContextMenuEntry } from "../../../webui/app/composables/contextMenu.ts";

export interface McpMenuDeps {
  open: () => void;
  edit: () => void;
  /** the whole document in its main-pane tab - the fields the entry form does not carry */
  openYaml: () => void;
  toggle: () => void;
  remove: () => void;
}

export function mcpMenuItems(
  server: { enabled: boolean },
  deps: McpMenuDeps,
): ContextMenuEntry[] {
  return [
    { id: "mcp:open", label: "Open", run: deps.open },
    { id: "mcp:edit", label: "Edit", run: deps.edit },
    { id: "mcp:yaml", label: "edit as yaml", run: deps.openYaml },
    {
      id: "mcp:toggle",
      label: server.enabled ? "Disable" : "Enable",
      run: deps.toggle,
    },
    { kind: "separator" },
    { id: "mcp:delete", label: "Delete", danger: true, run: deps.remove },
  ];
}
