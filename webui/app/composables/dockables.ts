// THE DOCKABLE CONTRACT. Global chrome (MenuBar, StatusBar) is the window, not content -
// never dockable; dock.ts re-exports this inventory.

import type { PaneZone } from "./panes.ts";
import type { ContextMenuEntry, ContextMenuItem } from "./contextMenu.ts";
import type { InjectionKey } from "vue";

// Component names a dock pane may host, in tab order. nuxt.config.ts's module-tabs scan
// generates the manifest app.vue's outlets bind from.
export const TAB_MODULES = [
  "terminal",
  "browser",
  "notifications",
  "observability",
] as const;

// Module-shipped views the SHELL mounts itself: app.vue imports the component from the
// capsule's ui/ dir and owns the pane. Such a module never enters the panel manifest, so
// its pane id stays in the shell's own set - never clamped by a drawer. The gate still
// reads the id as the module's own name (moduleOwnership), so off hides the chip.
// The agents module ships the agent form pane (id "agentform") this way: the module has
// no tab of its own, and its ui/ must stay out of the panel manifest.
export const SHELL_MOUNTED_VIEWS = ["agents"] as const;
export const DOCK_COMPONENTS = [
  "sidebar",
  "chat",
  "viewer",
  "agentform",
  "cronform",
  "files",
  "git",
  "cron",
  "skills",
  "tools",
  "settings",
  "mcpdoc",
  "crondoc",
  "state",
  "kanban",
  "insights",
  "mcp",
  // the developer panel's own tab: switch-owned (Settings > developer), so it is never a
  // default seat and never opens from a menu - its pane body is a shell import
  "developer",
  // One terminal per pane (the singleton invariant reads one per host). Known ceiling:
  // X-Frame-Options sites refuse the embed; the tab shows a fallback panel, never blank.
  ...TAB_MODULES,
] as const;
export type DockComponentName = (typeof DOCK_COMPONENTS)[number];

// Ids a pre-reset tree can persist; their law is now THE LOCKED LAST TAB.
export const LEGACY_DOCK_COMPONENTS = ["inspector", "newtab"] as const;

export type DockInstancePolicy = "singleton" | "multi";

// THE CLASS LAW: one class, one default home, and the class IS the home's zone - `area`
// is DERIVED from it, never a second truth that could drift.
//
//   primary-sidebar    sessions, crons                          -> left
//   secondary-sidebar  files, git, skills, tools, mcp, kanban,  -> right
//                      insights, notifications
//   main               chat, viewer, browser, settings     -> main
//   bottom             logs (observability), terminal      -> bottom
//
// THE ZONE LAW: a view may OCCUPY exactly the zones its class allows (zonesOfClass is
// the one matrix). A visit is never a move-out - close returns the view to its home.
export type ViewClass = "primary-sidebar" | "secondary-sidebar" | "main" | "bottom";

export type DockArea = PaneZone;

/** THE CLASS <-> ZONE MAP (the one adapter; nothing else may spell it) */
export function areaOfClass(c: ViewClass): DockArea {
  switch (c) {
    case "primary-sidebar":
      return "left";
    case "secondary-sidebar":
      return "right";
    case "main":
      return "main";
    case "bottom":
      return "bottom";
  }
}

export function zonesOfClass(c: ViewClass): readonly DockArea[] {
  switch (c) {
    case "main":
      // main members NEVER leave the main pane.
      return ["main"];
    case "bottom":
      // bottom members may visit BOTH sidebars, never the main pane.
      return ["left", "right", "bottom"];
    case "primary-sidebar":
    case "secondary-sidebar":
      return ["left", "right", "main", "bottom"];
    default:
      // runtime data outside the union occupies nothing - the safe refusal, never a
      // throw inside a drag
      return [];
  }
}

// `icon` is a semantic NAME in composables/icons.ts ICONS: the iconset test pins every
// registry entry as a key and the Icon wrapper throws at render on an undeclared name.

// The honest floors: a pane that might show chat keeps the 320px wall, every tool
// component floors at MIN_PANE_PX and so never counts 320 against the "no room" math.
export const MIN_PANE_PX = 128;
export const CHAT_FLOOR_PX = 320;

export interface DockableComponent {
  id: DockComponentName;
  title: string;
  icon: string;
  policy: DockInstancePolicy;
  class: ViewClass;
  /** default home zone - DERIVED from `class` by DOCKABLES, never declared twice */
  area: DockArea;
  /** hosts keeping it alive BEYOND `area`: the singleton invariant reads one per host */
  homes?: readonly DockArea[];
  defaultHome?: DockArea;
  closable: boolean;
  /** opened ONLY on demand (a switch, a door), never seeded by its zone's default floor */
  optIn?: boolean;
  /** the honest px floor a pane holding this tab may never be starved below */
  minPx: number;
}

// THE pinned identity: sidebar = the chats pane.
export const DOCKABLE_INVENTORY: readonly (Omit<DockableComponent, "minPx" | "area">)[] = [
  {
    id: "sidebar",
    title: "Chats",
    icon: "sidebar",
    policy: "singleton",
    class: "primary-sidebar",
    closable: false,
  },
  {
    id: "chat",
    title: "chat",
    icon: "chat",
    policy: "multi",
    class: "main",
    closable: true,
  },
  {
    // never in the '+' menus - an EMPTY viewer tab is meaningless, so its only entry
    // point is a row click; the opener SPLITS it in beside the chat pane that opened it
    id: "viewer",
    title: "viewer",
    icon: "file-text",
    policy: "multi",
    class: "main",
    closable: true,
  },
  {
    // the agent form (create one agent, or edit an existing one): the chats list's New agent
    // and a row's edit action open it BESIDE the pane that asked, the viewer's own seat rule.
    // Its target rides the tab's form payload (absent name = create), so never in the '+'
    // menu - an empty form means nothing.
    id: "agentform",
    title: "Agent",
    icon: "agents",
    policy: "multi",
    class: "main",
    closable: true,
  },
  {
    // the cron job form (create one job, or edit an existing one): the Crons tab's '+' and
    // a row's edit action open it BESIDE the pane that asked, the viewer's own seat rule.
    // Its target rides the tab's form payload (absent name = create), so never in the '+'
    // menu - an empty form means nothing.
    id: "cronform",
    title: "Cron job",
    icon: "cron",
    policy: "multi",
    class: "main",
    closable: true,
  },
  {
    id: "files",
    title: "Files",
    icon: "files",
    policy: "singleton",
    class: "secondary-sidebar",
    closable: false,
  },
  {
    // the working tree's changed paths and their unified diff, read-only: commit,
    // push and pull stay in the terminal capsule (the pane's only door is the strip).
    id: "git",
    title: "Git",
    icon: "git",
    policy: "singleton",
    class: "secondary-sidebar",
    closable: false,
  },
  {
    id: "cron",
    title: "cron",
    icon: "cron",
    policy: "singleton",
    class: "primary-sidebar",
    closable: false,
  },
  {
    id: "skills",
    title: "skills",
    icon: "skills",
    policy: "singleton",
    class: "secondary-sidebar",
    closable: false,
  },
  {
    id: "tools",
    title: "tools",
    icon: "tools",
    policy: "singleton",
    class: "secondary-sidebar",
    closable: false,
  },
  {
    // ON-DEMAND main-area tab, never a permanent inspector seat: retireInspectorSettings
    // drops a legacy seat on load.
    id: "settings",
    title: "Settings",
    icon: "settings",
    policy: "singleton",
    class: "main",
    closable: true,
  },
  {
    // the whole mcp.yaml in the shared editor; the configDocument door is its only entry
    // point (an empty document tab means nothing, so never in the '+' menu)
    id: "mcpdoc",
    title: "mcp.yaml",
    icon: "file-config",
    policy: "singleton",
    class: "main",
    closable: true,
  },
  {
    // the whole crons.yaml in the shared editor, same door and same law
    id: "crondoc",
    title: "crons.yaml",
    icon: "file-config",
    policy: "singleton",
    class: "main",
    closable: true,
  },
  {
    id: "kanban",
    title: "kanban",
    icon: "kanban",
    policy: "singleton",
    class: "secondary-sidebar",
    closable: false,
  },
  {
    id: "insights",
    title: "Insights",
    icon: "insights",
    policy: "singleton",
    class: "secondary-sidebar",
    closable: false,
  },
  {
    id: "mcp",
    title: "MCP",
    icon: "mcp",
    policy: "singleton",
    class: "secondary-sidebar",
    closable: false,
  },
  {
    id: "terminal",
    title: "Terminal",
    icon: "terminal",
    policy: "singleton",
    class: "bottom",
    closable: false,
  },
  {
    id: "observability",
    title: "Logs",
    icon: "activity",
    policy: "singleton",
    class: "bottom",
    closable: false,
  },
  {
    // the shell-mounted developer panel, its own tab: the Settings switch is its only door
    // and the developer capsule's own switch gates it too, so it is optIn and never rides
    // the bottom zone's default floor.
    id: "developer",
    title: "Developer",
    icon: "file-code",
    policy: "singleton",
    class: "bottom",
    closable: false,
    optIn: true,
  },
  {
    // the body is harness/browser/ui/BrowserTab.vue over GET/PUT /browser/last (the
    // resume URL); embed-refusing sites get the fallback panel, never a blank frame
    id: "browser",
    title: "Browser",
    icon: "browser",
    policy: "singleton",
    class: "main",
    closable: true,
  },
  {
    id: "notifications",
    title: "Inbox",
    icon: "inbox",
    policy: "singleton",
    class: "secondary-sidebar",
    closable: false,
  },
  {
    // the machine's effective truth, rendered read-only: GET /config/resolved (StateTab)
    id: "state",
    title: "state",
    icon: "activity",
    policy: "singleton",
    class: "main",
    closable: true,
  },
];

const DOCKABLE_MIN_PX: Record<DockComponentName, number> = {
  sidebar: MIN_PANE_PX,
  chat: CHAT_FLOOR_PX,
  viewer: MIN_PANE_PX,
  agentform: MIN_PANE_PX,
  cronform: MIN_PANE_PX,
  files: MIN_PANE_PX,
  git: MIN_PANE_PX,
  cron: MIN_PANE_PX,
  skills: MIN_PANE_PX,
  tools: MIN_PANE_PX,
  settings: MIN_PANE_PX,
  mcpdoc: MIN_PANE_PX,
  crondoc: MIN_PANE_PX,
  state: MIN_PANE_PX,
  kanban: MIN_PANE_PX,
  insights: MIN_PANE_PX,
  mcp: MIN_PANE_PX,
  browser: MIN_PANE_PX,
  notifications: MIN_PANE_PX,
  developer: MIN_PANE_PX,
  terminal: MIN_PANE_PX,
  observability: MIN_PANE_PX,
};

export const DOCKABLES: readonly DockableComponent[] = DOCKABLE_INVENTORY.map(
  (d) => ({ ...d, area: areaOfClass(d.class), minPx: DOCKABLE_MIN_PX[d.id] }),
);

/** WHAT a viewer tab shows; same ref = same tab (the focus-reuse identity). */
export interface ViewerRef {
  kind: "file" | "skill" | "dir" | "image";
  name: string;
  /** the image kind's source: the attachment's data URL. A record never carries it -
   *  an image tab does not survive a reload (the bytes are the transcript's, not a file). */
  src?: string;
  /** the root folder `name` is read under for a file outside the focused workspace, like
   *  the settings file under the omega home: the read jail keeps `name` relative to it. */
  workspace?: string;
}

export function validViewerRef(
  raw: unknown,
): raw is ViewerRef {
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return false;
  const v = raw as { kind?: unknown; name?: unknown; src?: unknown; workspace?: unknown };
  if (typeof v.name !== "string" || v.name === "") return false;
  if (v.workspace !== undefined && (typeof v.workspace !== "string" || v.workspace === "")) {
    return false;
  }
  if (v.kind === "image") return v.src === undefined || typeof v.src === "string";
  return v.kind === "file" || v.kind === "skill" || v.kind === "dir";
}

export function viewerTabTitle(v: ViewerRef): string {
  if (v.kind === "skill" || v.kind === "image") return v.name;
  const base = v.name.split("/").pop() ?? "";
  return base !== "" ? base : v.name;
}

/** WHAT a form pane edits: an optional target name (absent or empty = create). The tab's
 *  identity is component + name, the same focus-reuse law the viewer's ref follows. */
export interface FormRef {
  name?: string;
}

export function validFormRef(raw: unknown): raw is FormRef {
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return false;
  const v = raw as { name?: unknown };
  return v.name === undefined || typeof v.name === "string";
}

/** the form tab's chip: an existing target's name, else the create voice. */
export function agentFormTabTitle(form?: FormRef): string {
  return form?.name ? form.name : "new agent";
}

/** the cron form tab's chip: the job it edits, else the create voice. */
export function cronFormTabTitle(form?: FormRef): string {
  return form?.name ? form.name : "new cron job";
}

/** a chat tab's chip: the title pushed over the chat topic, the session row's label, else
 *  the untitled name - never a cut id. */
export function chatTabTitle(
  sessionLabel: string | undefined,
  pushedTitle?: string,
): string {
  return pushedTitle || sessionLabel || "New chat";
}

/** a chat tab's description: the description pushed over the chat topic, else the session
 *  row's own; "" until the chat has one (its tab tooltip stays closed). */
export function chatTabDescription(
  sessionDescription: string | undefined,
  pushedDescription?: string,
): string {
  return (pushedDescription || sessionDescription || "").trim();
}

/** the app resolves a chat tab's description (the tooltip under the tab's name in the strip). */
export const DOCK_TAB_DESCRIPTION_KEY: InjectionKey<
  (tab: { component: string; sessionRef?: string | null }) => string
> = Symbol("omega-dock-tab-description");

/** throws on an unknown id - panes host only registry components */
export function dockableOf(id: DockComponentName): DockableComponent {
  const d = DOCKABLES.find((x) => x.id === id);
  if (!d) throw new Error(`dockable registry: unknown component "${id}"`);
  return d;
}
/** lenient for RUNTIME data: persisted trees carry pre-reset ids, so unknown -> null */
function safeEntry(id: string): DockableComponent | null {
  if (!(DOCK_COMPONENTS as readonly string[]).includes(id)) return null;
  return dockableOf(id as DockComponentName);
}

/** lenient like safeEntry: an undeclared id counts as a tool tab and never invokes the chat wall */
export function dockableMinPx(id: string): number {
  return safeEntry(id)?.minPx ?? MIN_PANE_PX;
}

/** lenient like safeEntry: an undeclared id renders no icon, never throws */
export function dockableIcon(id: string): string | null {
  return safeEntry(id)?.icon ?? null;
}

/** THE LOCKED TAB: sessions is the one component whose chip may never leave the left. */
export function isLockedTab(id: DockComponentName): boolean {
  const d = safeEntry(id);
  return d === null ? true : d.id === "sidebar";
}

export function viewClassOf(id: DockComponentName): ViewClass {
  return dockableOf(id).class;
}

export function dockableClass(id: string): ViewClass | null {
  return safeEntry(id)?.class ?? null;
}

export function zonesOf(id: string): readonly DockArea[] {
  const d = safeEntry(id);
  if (!d) return [];
  return isLockedTab(d.id) ? [d.area] : zonesOfClass(d.class);
}

/** THE ZONE GATE read by the dock's drag legality */
export function seatAllowsIn(id: string, zone: DockArea): boolean {
  return zonesOf(id).includes(zone);
}

export function classMembers(zone: DockArea): readonly DockComponentName[] {
  return DOCKABLES.filter((d) => d.area === zone).map((d) => d.id);
}

/** tab-bar X policy: closable components only (chat, viewer, browser, settings). */
export function isClosableTab(id: DockComponentName): boolean {
  const d = safeEntry(id);
  return d !== null && d.closable;
}

/** what a dock tab's right-click menu can DO - the surface passes its own writers */
export interface DockTabMenuDeps {
  close: () => void;
  closeOthers: () => void;
  /** the dock's lock for this tab's pane (last main pane's lone tab); absent falls back to
   *  the pane-local lone-tab rule. */
  lastTabLocked?: boolean;
  /**
   * present ONLY on the secondary sidebar's strip: hiding is a visibility flag, never a
   * close - the tab keeps its seat and its state, the chip just stops rendering.
   */
  hide?: () => void;
  /** how many chips the strip still shows; hiding the last visible one is refused */
  visibleCount?: number;
  /** THE UNSTACK: one row per stacked view, returning it to its seat-map home. */
  unstack?: (memberIndex: number) => void;
  /** the title a member row reads; absent falls back to the component id */
  memberTitle?: (component: DockComponentName) => string;
  /** SPEC 13: a module panel's own entry "Settings" - opens the settings page with the
   *  panel's module picked. Absent for a shell tab (chat, settings, viewer, ...). */
  settings?: () => void;
}

/** the structural tab shape a strip menu reads: a container carries its members */
export interface MenuTab {
  component: string;
  members?: readonly { component: string }[];
}

/**
 * THE DOCK TAB MENU (the shared context menu's first surface). A row is offered only where it
 * would act: Close is the tab's own X, so it follows the X's two refusals (an uncloseable
 * component, and the last main pane's locked lone tab), and Close others needs another closable
 * tab to close.
 * Hide rides the same law on the other axis: a strip always keeps one chip, so the surface
 * that restores the rest stays on screen. Unstack names the container's views: the verb acts
 * on one, so a two-view host reads as two rows, never an ambiguous "unstack all". An empty
 * answer means no menu - the right-click does nothing.
 */
export function dockTabMenuItems(
  pane: { tabs: readonly MenuTab[] },
  index: number,
  deps: DockTabMenuDeps,
): ContextMenuEntry[] {
  const tab = pane.tabs[index];
  if (!tab) return [];
  const items: ContextMenuEntry[] = [];
  const closable = (component: string) => isClosableTab(component as DockComponentName);
  const lastLocked = deps.lastTabLocked ?? pane.tabs.length <= 1;
  const closeRows: ContextMenuEntry[] = [];
  if (closable(tab.component) && !lastLocked) {
    closeRows.push({ id: "tab:close", label: "Close", run: deps.close });
  }
  const others = pane.tabs.some((t, i) => i !== index && closable(t.component));
  if (others) {
    closeRows.push({ id: "tab:close-others", label: "Close others", run: deps.closeOthers });
  }
  if (deps.settings) {
    items.push({ id: "tab:settings", label: "Settings", run: deps.settings });
    if (closeRows.length > 0) items.push({ kind: "separator" });
  }
  items.push(...closeRows);
  if (deps.hide && (deps.visibleCount ?? 0) > 1) {
    // the rule only separates verbs; a strip with no other row starts on Hide
    if (items.length > 0) items.push({ kind: "separator" });
    items.push({ id: "tab:hide", label: "Hide this tab", run: deps.hide });
  }
  const members = tab.members ?? [];
  if (deps.unstack && members.length > 0) {
    if (items.length > 0) items.push({ kind: "separator" });
    const unstack = deps.unstack;
    members.forEach((member, i) => {
      const component = member.component as DockComponentName;
      items.push({
        id: "tab:unstack:" + i,
        label: "Unstack " + (deps.memberTitle?.(component) ?? component),
        run: () => unstack(i),
      });
    });
  }
  return items;
}

/**
 * THE STRIP'S RESTORE LIST: the hidden chips of this pane, host before its members - the
 * member tree reads under the container that holds it. A container row is a verb only while
 * the host itself is hidden; a visible host whose members are hidden keeps a dimmed parent
 * row so the tree still names where the view lives. Returns nothing when nothing is hidden,
 * so a right-click on the bare strip keeps the browser's menu.
 */
export function hiddenTabMenuItems(
  pane: { tabs: readonly MenuTab[] },
  hidden: readonly string[],
  title: (component: DockComponentName) => string,
  show: (component: DockComponentName) => void,
): ContextMenuEntry[] {
  const rows: ContextMenuEntry[] = [];
  for (const tab of pane.tabs) {
    const component = tab.component as DockComponentName;
    const hostHidden = hidden.includes(tab.component);
    const members = (tab.members ?? []).filter((m) => hidden.includes(m.component));
    if (!hostHidden && members.length === 0) continue;
    rows.push(
      hostHidden
        ? {
            id: "tab:show:" + component,
            label: "Show " + title(component),
            run: () => show(component),
          }
        : {
            id: "tab:group:" + component,
            label: title(component),
            disabled: true,
            run: () => {},
          },
    );
    for (const member of members) {
      const memberComponent = member.component as DockComponentName;
      rows.push({
        id: "tab:show:" + memberComponent,
        label: "Show " + title(memberComponent),
        nested: true,
        run: () => show(memberComponent),
      });
    }
  }
  return rows;
}

/** how far a chip may sit outside the band and still read as fully visible */
const STRIP_EDGE_EPSILON_PX = 0.5;

/** a rendered chip, measured in the strip's own SCROLL coordinates */
export interface StripChip {
  /** the tab's index in the pane (the writer's coordinate) */
  index: number;
  /** offset from the strip's content origin: chip left minus strip left, plus scrollLeft */
  left: number;
  width: number;
}

/** the strip's visible band, in the same scroll coordinates as the chips */
export interface StripBand {
  scrollLeft: number;
  clientWidth: number;
}

/**
 * THE STRIP'S CLIPPED LIST: the chips the scrolled band cuts off, one "Show" row each, in
 * strip order. A clipped chip is neither hidden nor reachable without hand-scrolling, so the
 * strip's menu is its door - the same row shape the hidden chips get. Measured at menu-open
 * time: the band is a snapshot, so a chip that scrolls away cannot leave a stale row behind.
 */
export function clippedTabMenuItems(
  chips: readonly StripChip[],
  band: StripBand,
  title: (index: number) => string,
  show: (index: number) => void,
): ContextMenuItem[] {
  const from = band.scrollLeft - STRIP_EDGE_EPSILON_PX;
  const to = band.scrollLeft + band.clientWidth + STRIP_EDGE_EPSILON_PX;
  return chips
    .filter((c) => c.left < from || c.left + c.width > to)
    .map((c) => ({
      id: "tab:clip:" + c.index,
      label: "Show " + title(c.index),
      run: () => show(c.index),
    }));
}

export const COMPONENT_TITLES: Record<DockComponentName, string> =
  Object.fromEntries(DOCKABLES.map((d) => [d.id, d.title])) as Record<
    DockComponentName,
    string
  >;

export const MAIN_DOCKABLES: readonly DockComponentName[] =
  DOCKABLES.filter((d) => d.area === "main").map((d) => d.id);

// the '+' / empty-pane MENU inventory; sessions is locked, so the loader alone seats it.
// The config documents open through the configDocument door - their tabs are never minted
// empty from a menu, so they sit out too. The developer tab rides its Settings switch.
export const MENU_DOCKABLES: readonly DockComponentName[] = DOCKABLES
  .filter(
    (d) =>
      d.id !== "sidebar" &&
      d.id !== "settings" &&
      d.id !== "viewer" &&
      d.id !== "agentform" &&
      d.id !== "cronform" &&
      d.id !== "mcpdoc" &&
      d.id !== "crondoc" &&
      d.id !== "developer",
  )
  .map((d) => d.id);

/** the set IS classMembers, so a seat-map edit cannot leave these lists behind */
export const INSPECTOR_TAB_COMPONENTS: readonly DockComponentName[] =
  classMembers("right");

export const PRIMARY_TAB_COMPONENTS: readonly DockComponentName[] =
  classMembers("left");

export function defaultHostTabs(host: DockArea): DockComponentName[] {
  return DOCKABLES
    .filter((d) => (d.defaultHome ?? d.area) === host && d.optIn !== true)
    .map((d) => d.id);
}

// THE DEVELOPER TAB'S ONE STORED TRUTH. The switch and the tab read this key and nothing
// else, so a refresh can never leave the checkbox and the tab apart. Only "1" opens it: a
// missing key, "0" or any other value is off.
export const DEVELOPER_PANEL_KEY = "omega.developer-panel";
export function developerPanelStored(raw: string | null | undefined): boolean {
  return raw === "1";
}

export function hostsOf(id: DockComponentName): readonly DockArea[] {
  const d = dockableOf(id);
  return d.homes ?? [d.area];
}

export interface DockableSpec {
  title?: string;
  icon?: string;
  policy?: DockInstancePolicy;
}

const MODULE_ICON = "module";

export interface DockableComponentLike {
  id: string;
  title: string;
  icon: string;
  policy: DockInstancePolicy;
}

export function dockablesFromPanels(
  panels: readonly { module: string; dockable?: DockableSpec | null }[],
): DockableComponentLike[] {
  const openable = new Set<string>(DOCK_COMPONENTS);
  const out: DockableComponentLike[] = [];
  for (const p of panels) {
    if (!p.dockable || openable.has(p.module)) continue;
    out.push({
      id: p.module,
      title: p.dockable.title ?? p.module,
      icon: p.dockable.icon ?? MODULE_ICON,
      policy: p.dockable.policy ?? "singleton",
    });
  }
  return out;
}

// THE MODULE GATE: a dockable is MODULE-OWNED when its pane body ships from a module's
// ui/ dir. The ownership map is DERIVED from the composition manifests - a module owns
// the pane its own name names, plus the views its ui/ ships under another id
// (MODULE_PANE_ALIASES), plus the shell-mounted views it ships (SHELL_MOUNTED_VIEWS).
// Ids no module ships (chat, viewer, settings) have no owner and are never gated.

/** pane ids whose name is not their module's: module name -> the ids its ui/ views are
 *  mounted under. dockmodulegate.test.ts pins each id to a rendered dockable. */
export const MODULE_PANE_ALIASES: Readonly<Record<string, readonly string[]>> = {
  files: ["git"],
  store: ["sidebar", "insights"],
};

/** the shell's form/config tabs a module owns beside its manifest panels: the tab menu's
 *  "Settings" row names that module (cron's edit form, an agent's form, the mcp and crons
 *  yaml editors). */
export const MODULE_FORM_TAB_OWNERS: Readonly<Record<string, string>> = {
  cronform: "cron",
  agentform: "agents",
  mcpdoc: "mcp",
  crondoc: "cron",
};

export interface ModuleGate {
  /** dockable id -> the module whose ui/ ships it; absent = the shell's own pane */
  owner: ReadonlyMap<string, string>;
  off: ReadonlySet<string>;
}

/** no manifests, no state: nothing is ever hidden */
export const EMPTY_MODULE_GATE: ModuleGate = {
  owner: new Map<string, string>(),
  off: new Set<string>(),
};

export function compositionModuleIds(
  ...manifests: readonly (readonly { module: string }[])[]
): Set<string> {
  const ids = new Set<string>();
  for (const manifest of manifests) {
    for (const entry of manifest) {
      if (typeof entry?.module === "string" && entry.module !== "") ids.add(entry.module);
    }
  }
  return ids;
}

/** THE OWNERSHIP JOIN: one map from every module-shipped pane id to its module. */
export function moduleOwnership(
  ...manifests: readonly (readonly { module: string }[])[]
): Map<string, string> {
  const owner = new Map<string, string>();
  for (const id of compositionModuleIds(...manifests)) {
    // the tab-capsule identity law: a module's own tab carries its name
    owner.set(id, id);
    for (const alias of MODULE_PANE_ALIASES[id] ?? []) owner.set(alias, id);
  }
  for (const id of SHELL_MOUNTED_VIEWS) if (!owner.has(id)) owner.set(id, id);
  return owner;
}

/**
 * THE ONE GATE PREDICATE: hidden iff a module ships the pane and that module is off.
 */
export function moduleGated(dockableId: string, gate: ModuleGate): boolean {
  const owner = gate.owner.get(dockableId);
  return owner !== undefined && gate.off.has(owner);
}
