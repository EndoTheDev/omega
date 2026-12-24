// omega webui: unit tests for the mobile drawer tab derivation. The drawer is decoupled
// from the dock tree: it reads the live edge pane's tabs when the pane exists, and
// falls back to the registry default when the pane was pruned by a desktop close (REPRO
// 1's root cause - the drawer must open with content regardless of the desktop-closed
// state).
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import { drawerTabsForEdge, clampDrawerTab } from "../app/composables/mobileDrawer.ts";
import {
  INSPECTOR_TAB_COMPONENTS,
  defaultHostTabs,
  COMPONENT_TITLES,
  dockableIcon,
  type DockComponentName,
} from "../app/composables/dockables.ts";
import type { DockPane } from "../app/composables/dock.ts";

const title = (id: DockComponentName) => COMPONENT_TITLES[id];

function pane(tabs: DockComponentName[], edge: "left" | "right"): DockPane {
  return {
    kind: "pane",
    id: "n1",
    tabs: tabs.map((component) => ({ component })),
    active: 0,
    fixed: 240,
    edge,
  };
}

test("drawerTabsForEdge: a pruned edge pane (null) falls back to the registry default - REPRO 1", () => {
  // the desktop toggle prunes the inspector pane from the tree; the drawer must still.
  const tabs = drawerTabsForEdge(null, INSPECTOR_TAB_COMPONENTS, title);
  assert.equal(tabs.length, INSPECTOR_TAB_COMPONENTS.length);
  assert.deepEqual(
    tabs.map((t) => t.id),
    [...INSPECTOR_TAB_COMPONENTS],
  );
  assert.deepEqual(
    tabs.map((t) => t.title),
    [...INSPECTOR_TAB_COMPONENTS].map((id) => COMPONENT_TITLES[id]),
  );
});

test("drawerTabsForEdge: the sidebar default is sessions alone", () => {
  const tabs = drawerTabsForEdge(null, ["sidebar"], title);
  assert.deepEqual(tabs, [
    { id: "sidebar", title: COMPONENT_TITLES.sidebar, icon: dockableIcon("sidebar") },
  ]);
});

test("drawerTabsForEdge: a live edge pane drives the tab set (its actual tabs, in order)", () => {
  const live = pane(["files", "cron", "skills"], "right");
  const tabs = drawerTabsForEdge(live, INSPECTOR_TAB_COMPONENTS, title);
  assert.deepEqual(
    tabs.map((t) => t.id),
    ["files", "cron", "skills"],
  );
});

test("drawerTabsForEdge: a free-content left pane hosting dragged-in inspector tabs surfaces them", () => {
  const live = pane(["sidebar", "files"], "left");
  const tabs = drawerTabsForEdge(live, ["sidebar"], title);
  assert.deepEqual(
    tabs.map((t) => t.id),
    ["sidebar", "files"],
  );
});

test("drawerTabsForEdge: the injected title resolver wins over the registry fallback", () => {
  // the resolver carries what the registry title cannot say.
  const resolve = (id: DockComponentName) =>
    id === "observability" ? "Logs (resolved)" : COMPONENT_TITLES[id];
  const tabs = drawerTabsForEdge(null, defaultHostTabs("bottom"), resolve);
  const logs = tabs.find((t) => t.id === "observability");
  assert.equal(logs?.title, "Logs (resolved)");
});

test("clampDrawerTab: an out-of-range active index clamps to the last tab", () => {
  const tabs = drawerTabsForEdge(null, INSPECTOR_TAB_COMPONENTS, title);
  // a DnD shrank the pane's tabs while the drawer held index 5; the drawer never.
  assert.equal(clampDrawerTab(tabs, 99)?.id, tabs[tabs.length - 1]!.id);
  assert.equal(clampDrawerTab(tabs, -3)?.id, tabs[0]!.id);
  assert.equal(clampDrawerTab(tabs, 2)?.id, tabs[2]!.id);
});

test("clampDrawerTab: an empty tab set yields undefined (no pane, no fallback)", () => {
  assert.equal(clampDrawerTab([], 0), undefined);
});

test("MobileDrawer.vue: the active tab keeps its raised hover fill over the kit hover", () => {
  const vue = readFileSync(
    join(dirname(fileURLToPath(import.meta.url)), "../app/components/shell/MobileDrawer.vue"),
    "utf8",
  );
  assert.match(
    vue,
    /\.mobile-drawer-tab\.active:hover:not\(:disabled\):not\(\[aria-disabled="true"\]\)\s*\{[^}]*background:\s*var\(--z1-raised\)/,
    "a scoped twin outranks the kit hover (main.css .kit-tool:hover, 0,4,0)",
  );
});