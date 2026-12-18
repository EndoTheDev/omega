// omega webui: the agents roster row's right-click rows and its empty-space row.
//
// EXISTING VERBS ONLY: Edit agent opens the panel's own edit form (the row's edit action),
// Sleep is the panel's own wake control (POST /agents/{name}/sleep - it ends a running wake,
// so it is offered only on an awake row), and Delete opens the row's existing confirm
// (DELETE /agents/{name} - the home, sessions included). The default agent is
// locked-on, so it carries no Delete: its home is the daemon's root. A right-click on the
// list's empty space opens the create form (POST /agents).

import type { ContextMenuEntry } from "../../../webui/app/composables/contextMenu.ts";

export interface AgentMenuDeps {
  edit: () => void;
  stop: () => void;
  remove: () => void;
}

export interface AgentNewMenuDeps {
  newAgent: () => void;
}

export function agentMenuItems(
  agent: { name: string; deletable: boolean; awake?: boolean },
  deps: AgentMenuDeps,
): ContextMenuEntry[] {
  const items: ContextMenuEntry[] = [
    { id: "agent:edit", label: "Edit agent", run: deps.edit },
  ];
  if (agent.awake) {
    items.push({ kind: "separator" });
    items.push({ id: "agent:stop", label: "Sleep", danger: true, run: deps.stop });
  }
  if (agent.deletable) {
    items.push({ kind: "separator" });
    items.push({ id: "agent:delete", label: "Delete", danger: true, run: deps.remove });
  }
  return items;
}

export function agentEmptyMenuItems(deps: AgentNewMenuDeps): ContextMenuEntry[] {
  return [{ id: "agent:new", label: "New agent", run: deps.newAgent }];
}
