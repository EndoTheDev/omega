// mobile drawer tab derivation. The drawer must NEVER ride inside the dock pane's slot:
// a desktop-closed sidebar prunes the edge pane, so the slot never renders and the drawer
// opens blank. This pure derivation reads the dock's DATA when available, never the
// tree's presence, and the caller injects the title resolver (a module dockable.json title
// wins, the registry title is the fallback).

import type { DockPane } from "./dock";
import { dockableIcon, type DockComponentName } from "./dockables.ts";

export interface DrawerTab {
  id: DockComponentName;
  title: string;
  icon: string | null;
}

/** the drawer's tab set for one edge; its active state indexes this, never the dock tree */
export function drawerTabsForEdge(
  pane: DockPane | null,
  fallback: readonly DockComponentName[],
  resolveTitle: (id: DockComponentName) => string,
): DrawerTab[] {
  const ids: DockComponentName[] = pane
    ? (pane.tabs.map((t) => t.component) as DockComponentName[])
    : (fallback as readonly DockComponentName[]).slice();
  return ids.map((id) => ({ id, title: resolveTitle(id), icon: dockableIcon(id) }));
}

/** clamp an active index against the tab set, so a DnD that shrank the pane never overshoots */
export function clampDrawerTab(
  tabs: readonly DrawerTab[],
  index: number,
): DrawerTab | undefined {
  if (tabs.length === 0) return undefined;
  return tabs[Math.min(Math.max(0, index), tabs.length - 1)];
}

// the menubar toggle route. The toggles drive the OVERLAY DRAWER FLAGS: below the
// breakpoint the tree is chrome the zero-collapse CSS overrides, so a toggle driven against
// the dock would change state nothing renders. On mobile the dock api is NEVER called.

export type MobileShell = "sidebar" | "inspector" | "bottom";

/** the mobile flip - one drawer at a time (the established overlay rule) */
export function shellToggleMobile(
  shell: MobileShell,
  open: Record<MobileShell, boolean>,
): Record<MobileShell, boolean> {
  const next: Record<MobileShell, boolean> = {
    sidebar: false,
    inspector: false,
    bottom: false,
  };
  next[shell] = !open[shell];
  return next;
}

/** the dock surface the desktop route needs (the DOCK_API_KEY subset) */
export interface ShellDockApi {
  toggleEdge: (component: "sidebar" | "inspector", side: "before" | "after") => void;
  toggleBottom: () => void;
}

/** route one menubar toggle: mobile flips the overlay flags (one drawer at a time), never the dock */
export function routeShellToggle(
  shell: MobileShell,
  isMobile: boolean,
  dock: ShellDockApi | undefined,
  open: Record<MobileShell, boolean>,
): Record<MobileShell, boolean> {
  if (!isMobile) {
    if (dock) {
      if (shell === "sidebar") dock.toggleEdge("sidebar", "before");
      else if (shell === "inspector") dock.toggleEdge("inspector", "after");
      else dock.toggleBottom();
    }
    return open;
  }
  return shellToggleMobile(shell, open);
}

// the drawer's renderable clamp: a tab is FREE CONTENT
export const DRAWER_RENDERABLE: Record<MobileShell, readonly DockComponentName[]> = {
  sidebar: ["sidebar", "agents", "files", "settings"],
  inspector: ["files", "git", "settings", "insights", "notifications", "agents"],
  bottom: ["files", "settings", "observability", "developer", "terminal"],
};

/** the ids NO drawer block branches */
export const DRAWER_UNBRANCHED: readonly DockComponentName[] = [
  "chat",
  "viewer",
  "browser",
  // the config documents never leave the main pane, and the main pane is the one surface
  // the narrow viewport never collapses - no drawer has a branch to give them
  "mcpdoc",
  "crondoc",
  // the resolved-state surface is a main member too: same law, no drawer branch
  "state",
  // the agent form opens in the main area beside the list, which the narrow viewport never
  // collapses - no drawer has a branch to give it
  "agentform",
  // the cron form opens in the main area beside the list, which the narrow viewport never
  // collapses - no drawer has a branch to give it
  "cronform",
];

/**
 * a drawer's tab set. `canRender` is the caller's clamp; an id it refuses never reaches the
 * active-id chain, so there is no lying chip and no "module not loaded".
 */
export function drawerTabs(
  pane: DockPane | null,
  floor: readonly DockComponentName[],
  resolveTitle: (id: DockComponentName) => string,
  canRender: (id: DockComponentName) => boolean,
): DrawerTab[] {
  const keep = (tabs: readonly DrawerTab[]) => tabs.filter((t) => canRender(t.id));
  const live = pane ? keep(drawerTabsForEdge(pane, floor, resolveTitle)) : [];
  const seen = new Set(live.map((t) => t.id));
  const rest = keep(drawerTabsForEdge(null, floor, resolveTitle)).filter((t) => !seen.has(t.id));
  return live.concat(rest);
}