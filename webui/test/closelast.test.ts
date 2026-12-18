// omega webui: the last-main-pane law plus THE LOCKED LAST TAB. The LAST main pane
// never closes its PANE: `removePane` refuses it as a no-op whatever carried the
// request in - button, shortcut, stale state (the guards read the LIVE tree). The main
// area never reaches zero panes; the empty launcher pane IS a main pane and stays. Its
// lone tab is locked: `closeTab` refuses the request and its X stays drawn - disabled
// and dimmed. The last tab of any OTHER main pane closes and the pane closes with it,
// for every closable tab kind and both split directions. Nothing is seated in a
// closed pane's place: the never-zero placeholder of commit 8eabefc7 is retired as the
// blank "empty bad looking space" Endo closed his last chat.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath, URL } from "node:url";
import {
  createDock,
  closeTab,
  findPane,
  isLastMainPane,
  lastTabLocked,
  mainPaneCount,
  makePane,
  makeSplit,
  movePane,
  moveTab,
  openTab,
  removePane,
  repairPaneSeats,
  serialize,
  splitPane,
  DOCK_LAYOUT_KEY,
  paneCount,
  type DockNode,
  type DockPane,
  type DockSplit,
  type DockTab,
} from "../app/composables/dock.ts";

const root = fileURLToPath(new URL("..", import.meta.url));
const src = (p: string): string => readFileSync(`${root}${p}`, "utf8");

// minified in-memory Storage (same shape as the sibling suites)
class MemoryStorage {
  private m = new Map<string, string>();
  getItem(k: string): string | null {
    return this.m.get(k) ?? null;
  }
  setItem(k: string, v: string): void {
    this.m.set(k, String(v));
  }
  removeItem(k: string): void {
    this.m.delete(k);
  }
  get length(): number {
    return this.m.size;
  }
  key(): string | null {
    return null;
  }
  clear(): void {
    this.m.clear();
  }
}

function flush(): Promise<void> {
  return new Promise((r) => setTimeout(r, 0));
}

function panes(t: DockNode): DockPane[] {
  const out: DockPane[] = [];
  const walk = (n: DockNode): void => {
    if (n.kind === "pane") out.push(n);
    else n.children.forEach(walk);
  };
  walk(t);
  return out;
}

/** the pane with this id (asserting it exists) */
function asPaneOf(t: DockNode, id: string): DockPane {
  const p = panes(t).find((x) => x.id === id);
  assert.ok(p, `expected pane ${id}`);
  return p!;
}

function comps(p: DockPane): string[] {
  return p.tabs.map((t) => t.component);
}

/** a persisted never-zero placeholder tab. */
function legacySeat(): DockTab {
  return { component: "newtab" } as unknown as DockTab;
}

/**
 * the fixed shell shape: left sessions + the single main pane + right inspector (the
 * census reads 1 - the shells never count) / /
 */
function shellTree(): { t: DockNode; main: DockPane } {
  const t: DockNode = makeSplit("row", [
    makePane("sidebar", 240, "left"),
    makePane("chat", null),
    makePane("files", 300, "right"),
  ]);
  return { t, main: panes(t).find((p) => p.edge === undefined)! };
}

/**
 * the same shell with the main pane hosting TWO chat tabs.
 */
function shellTreeTwoTabs(): { t: DockNode; main: DockPane } {
  const { t, main } = shellTree();
  const twoTabs: DockPane = { ...main, tabs: [{ component: "chat" }, { component: "chat" }] };
  const out: DockNode = makeSplit("row", [
    (t as { children: DockNode[] }).children[0]!,
    twoTabs,
    (t as { children: DockNode[] }).children[2]!,
  ]);
  return { t: out, main: twoTabs };
}

/**
 * a fresh dock over the persisted shell shape.
 */
async function dockOver(t: DockNode): Promise<ReturnType<typeof createDock>> {
  const mem = new MemoryStorage() as unknown as Storage;
  mem.setItem(DOCK_LAYOUT_KEY, serialize(t));
  const dock = createDock(mem);
  await flush();
  return dock;
}

describe("the census (mainPaneCount / isLastMainPane)", () => {
  it("shells don't count: the fixed shape reads ONE main pane", () => {
    const { t, main } = shellTree();
    assert.equal(paneCount(t), 3, "three panes total...");
    assert.equal(mainPaneCount(t), 1, "...but one MAIN pane");
    assert.equal(isLastMainPane(t, main), true, "the chat pane is the last main pane");
    const shell = panes(t).find((p) => p.edge === "left")!;
    assert.equal(isLastMainPane(t, shell), false, "a pinned shell is never the last main pane");
  });
  it("a split flips the read: two main panes, neither is last", () => {
    const { t, main } = shellTree();
    const out = splitPane(t, main.id, "row", "after");
    assert.equal(mainPaneCount(out), 2);
    for (const p of panes(out)) {
      if (p.edge === undefined) assert.equal(isLastMainPane(out, p), false);
    }
  });
});

describe("case 1: a single main pane - pane X hidden, its tabs locked", () => {
  it("removePane refuses it even with shells present (the old guard counted them)", () => {
    const { t, main } = shellTree();
    assert.equal(removePane(t, main.id), t, "the close request is a no-op");
    assert.ok(findPane(t, main.id), "the pane never left");
  });
  it("the pane's LONE tab is LOCKED: closeTab refuses, nothing is seated", () => {
    const { t, main } = shellTree();
    assert.equal(main.tabs.length, 1);
    assert.equal(closeTab(t, main.id, 0), t, "the last tab never closes");
    assert.deepEqual(comps(asPaneOf(t, main.id)), ["chat"], "the tab is still there");
  });
  it("lastTabLocked is the guard's own condition (card t_b72a4ee3)", () => {
    // one predicate: closeTab guards on it, DockPane's dimmed X reads it
    const { t, main } = shellTree();
    assert.equal(lastTabLocked(t, main), true, "the last main pane's lone tab is locked");
    const twoTabs = shellTreeTwoTabs();
    assert.equal(lastTabLocked(twoTabs.t, twoTabs.main), false, "a tab with company is free");
    const empty: DockPane = { ...main, tabs: [] };
    assert.equal(lastTabLocked(t, empty), true, "an empty last main pane has nothing to close");
    const two = splitPane(t, main.id, "row", "after");
    assert.equal(
      lastTabLocked(two, asPaneOf(two, main.id)),
      false,
      "a lone tab in a secondary pane is not locked",
    );
  });
  it("a tab WITH company still closes; the survivor is then locked", () => {
    const { t, main } = shellTreeTwoTabs();
    const after = closeTab(t, main.id, 0);
    assert.notEqual(after, t, "tab 0 closes");
    assert.deepEqual(comps(asPaneOf(after, main.id)), ["chat"], "one tab stays");
    assert.equal(asPaneOf(after, main.id).active, 0);
    // (THE LOCKED LAST TAB): the survivor is the pane's LAST tab - the close that used
    // to seat a placeholder is refused, so the pane is never empty and no "New Tab"
    // sticker appears
    const after2 = closeTab(after, main.id, 0);
    assert.equal(after2, after, "the last tab refuses - the tree is untouched");
    assert.deepEqual(comps(asPaneOf(after2, main.id)), ["chat"]);
    assert.ok(findPane(after2, main.id), "the pane never left the tree");
    assert.equal(mainPaneCount(after2), 1, "the pane is still a main pane");
  });
  it("an unclosable component's tab refuses whatever the tab count", () => {
    const { t, main } = shellTree();
    const files: DockPane = { ...main, tabs: [{ component: "chat" }, { component: "files" }] };
    const out: DockNode = makeSplit("row", [
      (t as { children: DockNode[] }).children[0]!,
      files,
      (t as { children: DockNode[] }).children[2]!,
    ]);
    assert.equal(closeTab(out, files.id, 1), out, "files carries no X (registry)");
  });
  it("the store still hides ONLY the pane X: canRemovePane false, the lone tab refuses", async () => {
    const { t, main } = shellTree();
    const dock = await dockOver(t);
    assert.equal(dock.canRemovePane(main.id), false, "no remove X on the last main pane");
    assert.equal(dock.isLastMainPane(main.id), true, "the pane guards on the census");
    const before = serialize(dock.tree.value);
    dock.closeTab(main.id, 0);
    await flush();
    assert.equal(serialize(dock.tree.value), before, "the locked tab changed nothing");
    assert.deepEqual(comps(findPane(dock.tree.value, main.id)!), ["chat"]);
    assert.ok(findPane(dock.tree.value, main.id), "the pane never left");
    assert.equal(mainPaneCount(dock.tree.value), 1);
  });
  it("a store close WITH company lands and leaves the survivor locked", async () => {
    const { t, main } = shellTreeTwoTabs();
    const dock = await dockOver(t);
    dock.closeTab(main.id, 0);
    await flush();
    assert.deepEqual(comps(findPane(dock.tree.value, main.id)!), ["chat"], "one tab closed");
    assert.equal(dock.canRemovePane(main.id), false, "still the last main pane");
  });
});

describe("the last tab of a secondary pane closes with its pane (card t_a6a269f7)", () => {
  it("two panes, one tab each: closing the second pane's tab leaves one pane holding its tab", () => {
    const { t, main } = shellTree();
    const two = splitPane(t, main.id, "row", "after");
    const other = panes(two).find((p) => p.edge === undefined && p.id !== main.id)!;
    const filled = openTab(two, other.id, { component: "chat" });
    const out = closeTab(filled, other.id, 0);
    assert.ok(!findPane(out, other.id), "the secondary pane closed with its last tab");
    assert.equal(mainPaneCount(out), 1, "one main pane is left");
    assert.deepEqual(comps(asPaneOf(out, main.id)), ["chat"], "the survivor keeps its tab");
    assert.equal(paneCount(out), 3, "the pinned shells are untouched");
  });
  it("three panes stacked one above the other: closing the middle pane's only tab repairs the split", () => {
    const a = makePane("chat");
    const b = makePane("chat");
    const c = makePane("chat");
    const t: DockNode = makeSplit("column", [a, b, c]);
    const out = closeTab(t, b.id, 0);
    assert.ok(!findPane(out, b.id), "the middle pane closed");
    assert.equal(mainPaneCount(out), 2);
    assert.equal(out.kind, "split");
    const split = out as DockSplit;
    assert.equal(split.direction, "column");
    assert.deepEqual(
      split.children.map((n) => n.id),
      [a.id, c.id],
      "two panes remain in order",
    );
    assert.equal(split.sizes.length, 2, "the sizes track the two remaining panes");
  });
  it("every split direction closes the secondary pane: side by side and one above the other", () => {
    for (const dir of ["row", "column"] as const) {
      const a = makePane("chat");
      const b = makePane("settings");
      const t: DockNode = makeSplit(dir, [a, b]);
      const out = closeTab(t, b.id, 0);
      assert.ok(!findPane(out, b.id), `${dir}: the secondary pane closed`);
      assert.deepEqual(comps(asPaneOf(out, a.id)), ["chat"], `${dir}: the survivor keeps its tab`);
    }
  });
  it("every kind of closable tab closes its secondary pane: chat, viewer, form, settings, browser, state, docs", () => {
    for (const component of [
      "chat",
      "viewer",
      "agentform",
      "cronform",
      "settings",
      "browser",
      "state",
      "mcpdoc",
      "crondoc",
    ] as const) {
      const a = makePane("chat");
      const b = makePane(component);
      const t: DockNode = makeSplit("row", [a, b]);
      const out = closeTab(t, b.id, 0);
      assert.ok(!findPane(out, b.id), `${component}: the secondary pane closes with its last tab`);
      assert.equal(mainPaneCount(out), 1, `${component}: one main pane stays`);
    }
  });
  it("one main pane with one tab: the close is refused and the pane count stays one", () => {
    const p = makePane("chat");
    assert.equal(closeTab(p, p.id, 0), p, "the last main pane's lone tab never closes");
    assert.equal(mainPaneCount(p), 1);
  });
  it("the store closes the secondary pane as one layout step, so undo brings it back", async () => {
    const { t, main } = shellTree();
    const dock = await dockOver(splitPane(t, main.id, "row", "after"));
    const other = panes(dock.tree.value).find((p) => p.edge === undefined && p.id !== main.id)!;
    assert.deepEqual(comps(other), ["chat"], "the boot repaired the fresh split onto a chat tab");
    dock.closeTab(other.id, 0);
    await flush();
    assert.ok(!findPane(dock.tree.value, other.id), "the secondary pane closed");
    assert.equal(mainPaneCount(dock.tree.value), 1);
    assert.equal(dock.undoLayout(), true, "the close entered the undo ring");
    assert.ok(findPane(dock.tree.value, other.id), "undo restores the pane with its tab");
  });
});

describe("case 2: two main panes - close on both, then the survivor loses it", () => {
  it("each pane may close while the other lives; the survivor's pane X goes", async () => {
    const { t, main } = shellTree();
    const dock = await dockOver(splitPane(t, main.id, "row", "after"));
    const mains = panes(dock.tree.value).filter((p) => p.edge === undefined);
    assert.equal(mains.length, 2, "the split minted a second main pane");
    for (const p of mains) {
      assert.equal(dock.canRemovePane(p.id), true, "both carry the pane X");
      assert.equal(dock.isLastMainPane(p.id), false, "neither is the last main pane");
    }
    const gone = mains.find((p) => p.id !== main.id)!;
    dock.remove(gone.id);
    await flush();
    const survivor = findPane(dock.tree.value, main.id)!;
    assert.ok(survivor, "the survivor stays");
    assert.equal(dock.canRemovePane(survivor.id), false, "the survivor's pane X is gone");
    assert.equal(dock.isLastMainPane(survivor.id), true, "its pane close path refuses");
    assert.equal(mainPaneCount(dock.tree.value), 1);
  });
  it("closing a TAB leaves the other pane's chrome alone (the pane stays)", async () => {
    const { t, main } = shellTreeTwoTabs();
    const dock = await dockOver(splitPane(t, main.id, "row", "after"));
    const mains = panes(dock.tree.value).filter((p) => p.edge === undefined);
    dock.closeTab(main.id, 0);
    await flush();
    // one tab left, the pane never left: the census still reads two
    assert.equal(mainPaneCount(dock.tree.value), 2, "the closed pane is still a main pane");
    const other = mains.find((p) => p.id !== main.id)!;
    assert.equal(dock.canRemovePane(other.id), true, "the neighbor keeps its X");
  });
});

describe("case 3: close-last via direct action call never removes the pane", () => {
  it("dock.remove on the last main pane changes nothing", async () => {
    const { t, main } = shellTree();
    const dock = await dockOver(t);
    const before = serialize(dock.tree.value);
    dock.remove(main.id);
    await flush();
    assert.equal(serialize(dock.tree.value), before, "the tree is untouched");
    assert.ok(findPane(dock.tree.value, main.id), "the pane never left");
  });
  it("dock.closeTab on the last main pane's lone tab is a refused no-op", async () => {
    const { t, main } = shellTree();
    const dock = await dockOver(t);
    const before = serialize(dock.tree.value);
    dock.closeTab(main.id, 0);
    await flush();
    assert.equal(serialize(dock.tree.value), before, "the locked tab changed nothing");
    assert.deepEqual(comps(findPane(dock.tree.value, main.id)!), ["chat"]);
    assert.equal(mainPaneCount(dock.tree.value), 1, "the main area still reads one");
  });
  it("movePane of the last main pane is a no-op, never a duplicate", () => {
    const { t, main } = shellTree();
    const shell = panes(t).find((p) => p.edge === "right")!;
    const out = movePane(t, main.id, shell.id, "before");
    assert.equal(out, t, "the refused detach never reaches the insert");
    assert.equal(
      panes(t).filter((p) => p.id === main.id).length,
      1,
      "no clone of the pane beside itself",
    );
  });
});

describe("the move-out exception: the last main pane survives its own last tab", () => {
  it("the drained source sits EMPTY (no placeholder is seated)", () => {
    // canvas C1: the drained tab must be one the class law lets LEAVE the
    // main pane - a sidebar view visiting main (files) returns to a sidebar;
    // a CHAT tab never leaves, so it can never drain a main pane.
    const t: DockNode = makeSplit("row", [
      makePane("sidebar", 240, "left"),
      makePane("files", null),
      makePane("files", 300, "right"),
    ]);
    const main = panes(t).find((p) => p.edge === undefined)!;
    const shell = panes(t).find((p) => p.edge === "right")!;
    const out = moveTab(t, main.id, 0, shell.id, shell.tabs.length);
    const srcPane = findPane(out, main.id);
    assert.ok(srcPane, "the last main pane never closes (t_aa9dbada exception)");
    assert.deepEqual(
      comps(srcPane!),
      [],
      "nothing is minted to fill it (card t_9855a20e: the seat retired)",
    );
    assert.equal(mainPaneCount(out), 1, "the main area never reaches zero panes");
    assert.deepEqual(comps(findPane(out, shell.id)!), ["files", "files"], "the tab landed");
  });
  it("a non-last main pane still closes on its last tab out (the law unchanged)", () => {
    const a = makePane("chat");
    const b = makePane("chat", null);
    const t: DockNode = makeSplit("row", [a, b]);
    const out = moveTab(t, a.id, 0, b.id, 0);
    assert.ok(!findPane(out, a.id), "the emptied source closed");
    assert.equal(mainPaneCount(out), 1, "the survivor is the last main pane now");
  });
});

describe("the pane-seat repair through reload (card t_9855a20e)", () => {
  it("a persisted placeholder seat becomes a fresh new chat (not a blank pane)", async () => {
    const t: DockNode = makeSplit("row", [
      makePane("sidebar", 240, "left"),
      { kind: "pane", id: "n900", tabs: [legacySeat()], active: 0, fixed: null },
      makePane("files", 300, "right"),
    ]);
    const dock = await dockOver(t);
    const main = panes(dock.tree.value).find((p) => p.edge === undefined)!;
    assert.deepEqual(comps(main), ["chat"], "the retired seat lands as a new chat");
    assert.ok(main.tabs[0]!.key, "the chat tab carries its instance key");
    assert.ok(
      dock.bootRepairs.some((r) => r.includes("no live tab")),
      "the boot reports the seat repair",
    );
  });
  it("a persisted ZERO-tab pane gets the same repair", async () => {
    const t: DockNode = makeSplit("row", [
      makePane("sidebar", 240, "left"),
      { kind: "pane", id: "n901", tabs: [], active: 0, fixed: null },
      makePane("files", 300, "right"),
    ]);
    const dock = await dockOver(t);
    const main = panes(dock.tree.value).find((p) => p.edge === undefined)!;
    assert.deepEqual(comps(main), ["chat"], "a zero-tab record boots a chat, never a blank pane");
  });
  it("a persisted seat beside real content is simply dropped", async () => {
    const t: DockNode = makeSplit("row", [
      makePane("sidebar", 240, "left"),
      {
        kind: "pane",
        id: "n902",
        tabs: [legacySeat(), { component: "chat" }],
        active: 0,
        fixed: null,
      },
      makePane("files", 300, "right"),
    ]);
    const dock = await dockOver(t);
    const main = panes(dock.tree.value).find((p) => p.edge === undefined)!;
    assert.deepEqual(comps(main), ["chat"], "the stale seat retired, the content stayed");
    assert.equal(main.active, 0, "focus follows the content it held");
  });
  it("repairPaneSeats is idempotent (same object when settled)", () => {
    const t = makeSplit("row", [makePane("chat"), makePane("sidebar", 240, "left")]);
    assert.equal(repairPaneSeats(t), t, "a settled tree is returned as-is");

    const seated = makeSplit("row", [
      { kind: "pane", id: "n903", tabs: [legacySeat()], active: 0, fixed: null },
      makePane("sidebar", 240, "left"),
    ]);
    const repaired = repairPaneSeats(seated);
    assert.notEqual(repaired, seated, "the repair changed the tree");
    assert.deepEqual(comps(asPaneOf(repaired, "n903")), ["chat"]);
    assert.equal(repairPaneSeats(repaired), repaired, "idempotent on the repaired tree");
  });
  it("real content arriving on a repaired pane keeps the pane honest", () => {
    const seated = makeSplit("row", [
      { kind: "pane", id: "n904", tabs: [], active: 0, fixed: null },
      makePane("sidebar", 240, "left"),
    ]);
    const out = openTab(seated, "n904", { component: "settings" });
    assert.deepEqual(comps(asPaneOf(out, "n904")), ["settings"]);
  });
});

describe("the chrome wiring (DockPane source pins)", () => {
  const strip = (): string => src("app/components/ui/TabStrip.vue");

  it("the tab X rides component closability ALONE - population no longer removes it", () => {
    const pane = src("app/components/DockPane.vue");
    // the chip resolves closability from the component, then sheds it with the title
    assert.match(pane, /close: chipSeats\(iconTabs\.value, tabClosable\(t\)\)\.close,/);
    assert.match(strip(), /v-if="tab\.close"/);
    assert.doesNotMatch(
      pane,
      /tabClosable.*isLastMainPane/,
      "the census never feeds the tab X",
    );
    // THE LOCKED LAST TAB's surface flipped.
    assert.match(
      pane,
      /function tabClosable\(t: DockTab\): boolean \{\s*return isClosableTab\(t\.component\);\s*\}/,
      "a pane's lone tab keeps its X",
    );
    assert.doesNotMatch(
      pane,
      /isClosableTab\(t\.component\) && props\.node\.tabs\.length/,
      "the pane population never decides whether the X exists",
    );
    assert.match(pane, /v-if="api\.canRemovePane\(node\.id\)"/);
  });
  it("the lone tab's X is disabled + dimmed over the guard's OWN predicate", () => {
    const pane = src("app/components/DockPane.vue");
    const dock = src("app/composables/dock.ts");
    // ONE condition: dock.ts exports it, closeTab guards with it, the pane computes.
    assert.match(
      dock,
      /export function lastTabLocked\(tree: DockNode, pane: DockPane\): boolean \{\s*return pane\.tabs\.length <= 1 && isLastMainPane\(tree, pane\);\s*\}/,
    );
    assert.match(dock, /if \(lastTabLocked\(tree, pane\)\) return tree;/);
    assert.match(dock, /if \(pane\.tabs\.length <= 1\) return removePane\(tree, pane\.id\);/);
    assert.match(pane, /lastTabLocked as lastTabLockedIn/);
    assert.match(
      pane,
      /const lastTabLocked = computed\(\(\) => lastTabLockedIn\(api\.tree\.value, props\.node\)\);/,
    );
    // the surface: dimmed class, aria-disabled, OUT of the tab order (a
    // keyboard focus must never reach a close that cannot happen)
    assert.match(pane, /locked: lastTabLocked\.value/);
    assert.match(strip(), /:class="\{ locked: tab\.locked \}"/);
    assert.match(strip(), /:aria-disabled="tab\.locked \|\| undefined"/);
    assert.match(strip(), /:tabindex="tab\.locked \? -1 : undefined"/);
    assert.match(
      strip(),
      /:title="tab\.locked \? 'the last tab cannot close' : 'close tab'"/,
      "the lock explains itself on hover",
    );
    // the click path refuses before it asks the store, and the live X keeps its old.
    assert.match(
      pane,
      /function onTabClose\(index: number\) \{\s*if \(lastTabLocked\.value\) return;\s*api\.closeTab\(props\.node\.id, index\);\s*\}/,
    );
    // the locked X is NOT the native disabled attribute.
    assert.doesNotMatch(pane, /:disabled="lastTabLocked/, "aria-disabled keeps the tooltip alive");
  });
  it("the locked X is the one X that does not wait for hover (css)", () => {
    const css = src("app/assets/css/main.css");
    assert.match(
      css,
      /\.dock-tab-close\.locked,[\s\S]{0,80}\.dock-tab:hover \.dock-tab-close\.locked \{[\s\S]*?opacity: 0?\.\d+/,
      "dimmed at rest, and hover cannot brighten it",
    );
    assert.match(css, /\.dock-tab-close\.locked[\s\S]*?cursor: default/);
  });
  it("the palette close-tab command follows the same rule", () => {
    const app = src("app/app.vue");
    assert.match(
      app,
      /function paletteCloseCurrent\(\)[\s\S]*?if \(lastTabLocked\(dock\.tree\.value, pane\)\) return;/,
    );
  });
  it("the X of a secondary pane's lone tab is drawn active; the last main pane's stays dimmed", () => {
    const a = makePane("chat");
    const b = makePane("chat");
    const two: DockNode = makeSplit("column", [a, b]);
    assert.equal(lastTabLocked(two, a), false, "secondary pane: the lone tab's X is active");
    assert.equal(lastTabLocked(two, b), false, "secondary pane: the lone tab's X is active");
    const after = closeTab(two, b.id, 0);
    assert.equal(
      lastTabLocked(after, asPaneOf(after, a.id)),
      true,
      "the survivor is the last main pane: its lone tab's X is dimmed",
    );
  });
});
