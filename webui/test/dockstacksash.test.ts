// omega webui: THE MEMBER SASH (VS Code's Explorer shape). Endo: "im unable to resize the
// stacks". The law: a sash moves the nearest OPEN member above it and the nearest OPEN
// member below it (resolveSashPair, the one resolver the gesture and the composable share);
// a collapsed member is a fixed bar that never takes part in a trade. The trade rides the
// host tab's record, so a reload reproduces the stack.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import {
  SECTION_MIN_PX,
  containerViews,
  createDock,
  deserializeLayout,
  dragSectionSash,
  findEdgePane,
  findPane,
  makePane,
  makeSplit,
  sectionKeyOf,
  serialize,
  setSectionCollapsed,
  treeShapesMatch,
  type DockNode,
  type DockPane,
  type DockSplit,
  type DockTab,
} from "../app/composables/dock.ts";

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
  key(i: number): string | null {
    return [...this.m.keys()][i] ?? null;
  }
  get length(): number {
    return this.m.size;
  }
}

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");
const read = (...p: string[]) => readFileSync(join(root, ...p), "utf8");

/** files hosting tools + git, beside the chat: the canonical three-row stack. */
function stack(): { tree: DockSplit; pane: DockPane } {
  return stackOf("tools", "git");
}
/** a stack whose host is `files` and whose members are the named rows, in order. */
function stackOf(...components: DockTab["component"][]): { tree: DockSplit; pane: DockPane } {
  const pane = makePane("files");
  pane.tabs = [{ component: "files", members: components.map((component) => ({ component })) }];
  return { tree: makeSplit("row", [pane, makePane("chat")]), pane };
}
/** collapse the rows at `indexes` (containerViews order) on the host tab. */
function collapseRows(tree: DockNode, paneId: string, ...indexes: number[]): DockNode {
  return indexes.reduce(
    (t, i) => setSectionCollapsed(t, paneId, 0, sectionKeyOf(containerViews(findPane(t, paneId)!.tabs[0]!)[i]!), true),
    tree,
  );
}
const weights = (t: DockNode, paneId: string): Record<string, number> | undefined =>
  findPane(t, paneId)!.tabs[0]!.sizes;
const keyOf = (t: DockNode, paneId: string, index: number): string =>
  sectionKeyOf(containerViews(findPane(t, paneId)!.tabs[0]!)[index]!);
const collapsedKeys = (t: DockNode, paneId: string): string[] =>
  findPane(t, paneId)!.tabs[0]!.collapsed ?? [];

describe("dragSectionSash: the pair trades, nothing else moves", () => {
  it("drags the boundary between rows 0 and 1 and leaves row 2 alone", () => {
    const { tree, pane } = stack();
    const startPx = [200, 150, 100];
    const out = dragSectionSash(tree, pane.id, 0, 0, startPx, 40);
    assert.notEqual(out, tree, "a real mutation");
    const w = weights(out, pane.id)!;
    assert.equal(w[keyOf(tree, pane.id, 0)], 240, "the row above took the drag");
    assert.equal(w[keyOf(tree, pane.id, 1)], 110, "the row below paid it");
    assert.equal(w[keyOf(tree, pane.id, 2)], 100, "the far member never moved");
    assert.equal(findPane(tree, pane.id)!.tabs[0]!.sizes, undefined, "the source is untouched");
  });

  it("stops on the floors: neither member shrinks past SECTION_MIN_PX", () => {
    const { tree, pane } = stack();
    const startPx = [200, 150, 100];
    const down = dragSectionSash(tree, pane.id, 0, 0, startPx, -500);
    const d = weights(down, pane.id)!;
    assert.equal(d[keyOf(tree, pane.id, 0)], SECTION_MIN_PX, "the shrinking row holds its floor");
    assert.equal(
      d[keyOf(tree, pane.id, 1)],
      350 - SECTION_MIN_PX,
      "the growing row takes exactly what the floor released (the pair sums unchanged)",
    );
    const up = dragSectionSash(tree, pane.id, 0, 0, startPx, 500);
    const u = weights(up, pane.id)!;
    assert.equal(u[keyOf(tree, pane.id, 1)], SECTION_MIN_PX, "the other direction floors too");
    assert.equal(u[keyOf(tree, pane.id, 0)], 350 - SECTION_MIN_PX);
  });

  it("case 1: a collapsed middle member - either sash moves the two open members", () => {
    const { tree, pane } = stack();
    const [k0, k1, k2] = [0, 1, 2].map((i) => keyOf(tree, pane.id, i));
    const collapsed = collapseRows(tree, pane.id, 1);
    // the sash ABOVE the collapsed row: sessions grow, cron pays
    const above = dragSectionSash(collapsed, pane.id, 0, 0, [200, 28, 100], 30);
    const w = weights(above, pane.id)!;
    assert.equal(w[k0!], 230, "the open member above the bar took the drag");
    assert.equal(w[k2!], 70, "the open member below it paid");
    assert.equal(k1! in w, false, "the collapsed bar writes no size");
    assert.deepEqual(collapsedKeys(above, pane.id), [k1], "the collapsed set never changes");
    // the sash BELOW the collapsed row resolves the same pair
    const below = dragSectionSash(collapsed, pane.id, 0, 1, [200, 28, 100], 30);
    assert.deepEqual(weights(below, pane.id), weights(above, pane.id), "both sides move the same pair");
    assert.equal(findPane(tree, pane.id)!.tabs[0]!.sizes, undefined, "the source is untouched");
  });

  it("case 2: a collapsed END member - the divider between the open ones still trades", () => {
    const { tree, pane } = stack();
    const [k0, k1, k2] = [0, 1, 2].map((i) => keyOf(tree, pane.id, i));
    // collapsed at the TOP: the divider below it has no open member above it
    const top = collapseRows(tree, pane.id, 0);
    assert.equal(dragSectionSash(top, pane.id, 0, 0, [28, 200, 100], 40), top, "no open member above");
    const inner = dragSectionSash(top, pane.id, 0, 1, [28, 200, 100], 30);
    const w = weights(inner, pane.id)!;
    assert.equal(w[k1!], 230, "the row above the divider grew");
    assert.equal(w[k2!], 70, "the row below it paid");
    assert.equal(k0! in w, false, "the collapsed head writes no size");
    // collapsed at the BOTTOM: mirrored, the inner divider still trades
    const bottom = collapseRows(tree, pane.id, 2);
    assert.equal(dragSectionSash(bottom, pane.id, 0, 1, [200, 100, 28], 40), bottom, "no open member below");
    const mirrored = dragSectionSash(bottom, pane.id, 0, 0, [200, 100, 28], -20);
    const m = weights(mirrored, pane.id)!;
    assert.equal(m[k0!], 180, "the row above the divider paid");
    assert.equal(m[k1!], 120, "the row below it grew");
    assert.equal(k2! in m, false, "the collapsed foot writes no size");
  });

  it("case 3: two collapsed rows in a row - every divider between them moves the open pair", () => {
    const { tree, pane } = stackOf("tools", "git", "skills");
    const [k0, , , k3] = [0, 1, 2, 3].map((i) => keyOf(tree, pane.id, i));
    const collapsed = collapseRows(tree, pane.id, 1, 2);
    const runs = [0, 1, 2].map((sash) =>
      weights(dragSectionSash(collapsed, pane.id, 0, sash, [300, 28, 28, 200], 50), pane.id)!,
    );
    for (const w of runs) {
      assert.equal(w[k0!], 350, "the open member above the run took the drag");
      assert.equal(w[k3!], 150, "the open member below it paid");
    }
    assert.deepEqual(runs[0], runs[1], "the middle divider resolves the same pair");
    assert.deepEqual(runs[1], runs[2], "and so does the last one");
  });

  it("case 4: two collapsed rows between two open ones - the pair spans them", () => {
    const { tree, pane } = stackOf("tools", "git", "skills", "mcpdoc");
    const keys = [0, 1, 2, 3, 4].map((i) => keyOf(tree, pane.id, i));
    const collapsed = collapseRows(tree, pane.id, 2, 3);
    // the divider above the run and the divider inside it both move tools and mcpdoc
    const outer = weights(dragSectionSash(collapsed, pane.id, 0, 1, [100, 200, 28, 28, 300], 40), pane.id)!;
    assert.equal(outer[keys[1]!], 240, "tools grew");
    assert.equal(outer[keys[4]!], 260, "mcpdoc paid");
    assert.equal(outer[keys[0]!], 100, "the open member outside the pair kept its px");
    assert.equal(keys[2]! in outer, false, "a collapsed bar writes no size");
    const inner = weights(dragSectionSash(collapsed, pane.id, 0, 2, [100, 200, 28, 28, 300], 40), pane.id)!;
    assert.deepEqual(inner, outer, "the divider between the two collapsed rows resolves the same pair");
  });

  it("case 5: all but one collapsed - every divider is inert", () => {
    const { tree, pane } = stack();
    const collapsed = collapseRows(tree, pane.id, 1, 2);
    for (const sash of [0, 1]) {
      assert.equal(
        dragSectionSash(collapsed, pane.id, 0, sash, [200, 28, 100], 60),
        collapsed,
        "one open member has nothing to trade with",
      );
    }
  });

  it("clamps the open pair at SECTION_MIN_PX through a collapsed bar", () => {
    const { tree, pane } = stack();
    const [k0, k1, k2] = [0, 1, 2].map((i) => keyOf(tree, pane.id, i));
    const collapsed = collapseRows(tree, pane.id, 1);
    const w = weights(dragSectionSash(collapsed, pane.id, 0, 0, [200, 28, 100], -500), pane.id)!;
    assert.equal(w[k0!], SECTION_MIN_PX, "the shrinking open member holds its floor");
    assert.equal(w[k2!], 300 - SECTION_MIN_PX, "the growing one takes exactly what the floor released");
    assert.equal(k1! in w, false, "the bar between them still writes nothing");
  });

  it("refuses an unmeasured pair, a bad index and a vanished pane", () => {
    const { tree, pane } = stack();
    assert.equal(dragSectionSash(tree, pane.id, 0, 0, [0, 0, 0], 40), tree, "no measurement, no trade");
    assert.equal(dragSectionSash(tree, pane.id, 0, 5, [200, 150, 100], 40), tree, "past the last row");
    assert.equal(dragSectionSash(tree, pane.id, 0, -1, [200, 150, 100], 40), tree, "before the first");
    assert.equal(dragSectionSash(tree, "n999", 0, 0, [200, 150, 100], 40), tree, "a vanished pane");
    assert.equal(
      dragSectionSash(tree, pane.id, 0, 0, [200, 150, 100], 0),
      tree,
      "a zero delta is a no-op",
    );
    // a pair below both floors cannot trade either
    assert.equal(
      dragSectionSash(tree, pane.id, 0, 0, [SECTION_MIN_PX, SECTION_MIN_PX, 100], 10),
      tree,
    );
  });
});

describe("the record: member heights ride the host tab, and a reload reproduces them", () => {
  it("serialize carries the weights and the loader reads them back", () => {
    const { tree, pane } = stack();
    const sized = dragSectionSash(tree, pane.id, 0, 0, [200, 150, 100], 40);
    const rec = serialize(sized);
    assert.match(rec, /"sizes":\{/, "the weights ride the record");
    const back = deserializeLayout(rec)!;
    assert.deepEqual(
      findPane(back.tree, pane.id)!.tabs[0]!.sizes,
      findPane(sized, pane.id)!.tabs[0]!.sizes,
      "the reload reproduces the same stack",
    );
    assert.equal(treeShapesMatch(back.tree, sized), true, "the write guard's round-trip holds");
  });

  it("a junk weight drops and a stale key never resurrects", () => {
    const { tree, pane } = stack();
    const sized = dragSectionSash(tree, pane.id, 0, 0, [200, 150, 100], 40);
    const rec = JSON.parse(serialize(sized)) as {
      tree: { children: { tabs: { sizes?: Record<string, number> }[] }[] };
    };
    const tab = rec.tree.children[0]!.tabs[0]!;
    tab.sizes = { ...(tab.sizes ?? {}), "gone\u0000": 999, [keyOf(tree, pane.id, 0)]: -3 };
    const back = deserializeLayout(JSON.stringify(rec))!;
    const loaded = findPane(back.tree, pane.id)!.tabs[0]!.sizes!;
    assert.equal("gone\u0000" in loaded, false, "a key no view answers never resurrects");
    assert.equal(loaded[keyOf(tree, pane.id, 0)], undefined, "a junk weight drops");
    assert.ok(loaded[keyOf(tree, pane.id, 1)], "the readable weights survive");
  });

  it("a member leaving takes its weight with it (the round-trip guard stays open)", () => {
    const { tree, pane } = stack();
    const sized = dragSectionSash(tree, pane.id, 0, 0, [200, 150, 100], 40);
    const collapsed = setSectionCollapsed(sized, pane.id, 0, keyOf(tree, pane.id, 2), true);
    const rec = serialize(collapsed);
    const back = deserializeLayout(rec)!;
    assert.deepEqual(
      Object.keys(findPane(back.tree, pane.id)!.tabs[0]!.sizes ?? {}).sort(),
      Object.keys(findPane(collapsed, pane.id)!.tabs[0]!.sizes ?? {}).sort(),
      "exactly the live keys load back",
    );
  });

  it("the store's writer persists the trade like any other layout op", async () => {
    const store = new MemoryStorage();
    const dock = createDock(store as unknown as Storage);
    const right = findEdgePane(dock.tree.value, "inspector")!;
    dock.moveViewInto(right.id, 1, right.id, 0);
    await Promise.resolve();
    const views = containerViews(findPane(dock.tree.value, right.id)!.tabs[0]!);
    assert.equal(views.length, 2, "two rows to trade between");
    dock.beginResize();
    dock.resizeSections(right.id, 0, 0, [300, 200], 60);
    await Promise.resolve();
    const raw = store.getItem("omega.dock-layout");
    assert.ok(raw, "the layout persisted");
    const back = deserializeLayout(raw)!;
    const loaded = findPane(back.tree, right.id)!.tabs[0]!.sizes ?? {};
    assert.equal(loaded[sectionKeyOf(views[0]!)], 360, "the row above grew");
    assert.equal(loaded[sectionKeyOf(views[1]!)], 140, "the row below paid");
  });
});

describe("the wiring: one sash between adjacent rows, pointer-driven", () => {
  const pane = read("webui", "app", "components", "DockPane.vue");
  const dockSrc = read("webui", "app", "composables", "dock.ts");
  const sheet = read("webui", "app", "assets", "css", "main.css");

  it("the pane renders a sash between rows and never after the last", () => {
    assert.match(
      pane,
      /v-if="i < stackViews\.length - 1"[\s\S]{0,200}?class="dock-sash"/,
      "a sash sits between two rows, never trailing",
    );
    assert.match(pane, /role="separator"/, "the sash is a separator");
    assert.match(pane, /aria-orientation="horizontal"/, "horizontal, like the rows it divides");
    assert.match(pane, /@pointerdown="startSash\(\$event, view\)"/, "the gesture is pointer-driven");
  });

  it("the gesture measures the rows, resolves the open pair, and writes the record", () => {
    assert.match(pane, /const startPx: number\[\] = views\.map\(\(\) => 0\);/, "one start vector");
    assert.match(pane, /startPx\[index\] = el\.offsetHeight;/, "the measured row heights");
    assert.match(
      pane,
      /if \(!resolveSashPair\(views, tab\.collapsed \?\? \[\], a\)\) return;/,
      "the gesture asks the shared resolver for the nearest open pair",
    );
    assert.doesNotMatch(
      pane,
      /sectionCollapsed\(views\[a\]!\) \|\| sectionCollapsed\(views\[b\]!\)/,
      "the adjacent-only refusal never comes back",
    );
    assert.doesNotMatch(
      pane,
      /const b = a \+ 1;/,
      "the gesture never reads the neighbour pair directly",
    );
    assert.match(dockSrc, /export function resolveSashPair\(/, "ONE resolver lives in the composable");
    assert.match(
      dockSrc,
      /const pair = resolveSashPair\(views, host\.collapsed \?\? \[\], sashIndex\);/,
      "the trade reads the same resolver as the gesture",
    );
    assert.match(pane, /api\.beginResize\(\)/, "the gesture is ONE layout op");
    assert.match(
      pane,
      /api\.resizeSections\(props\.node\.id, activeIndex\.value, a, startPx, ev\.clientY - origin\)/,
      "every move pays out from the start vector",
    );
    assert.match(sheet, /\.dock-sash\s*\{[^}]*cursor:\s*row-resize/, "the sash reads as a divider");
    assert.match(sheet, /\.dock-sash\s*\{[^}]*height:\s*10px/, "a 10px band holding the grip");
    assert.match(
      sheet,
      /\.dock-sash::before\s*\{[^}]*background:\s*var\(--stroke\)/,
      "the grip line is VISIBLE at rest, not an invisible hit area",
    );
    assert.match(
      sheet,
      /\.dock-sash:hover::before,[\s\S]{0,80}?background:\s*var\(--accent\)/,
      "and it brightens under the pointer",
    );
  });
});
