// omega webui: THE SIDEBAR SHAPE LAW - ONE STACKING METHOD.
//
// A sidebar is TABS + a STACK of collapsible rows (one container: its active view hosts, the
// other views follow as rows). The older two-card model - a shell carrying a LOCAL SPLIT
// TREE, so each view painted its own card with its own band - is GONE: a shell never splits,
// and no pane is ever minted inside one. This file pins the three halves of that law:
//   1. the shape predicate (panes.ts) and the bounded pointer read (dockdnd.ts) - a sidebar
//      body has no split half at all, and its vertical halves stack;
//   2. the record fold (foldGrownViews, reached through both loaders) - a stored record that
//      still carries a shell's `grown` tree loads as ONE container, so nobody loses their
//      views when the old model's record lands on the new code;
//   3. the loader's run (createDock) - a v4 record boots folded and re-persists v5, and a v5
//      record boots with no repair report at all.
// Render-free; node's built-in test runner.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import {
  allNodes,
  containerViews,
  createDock,
  deserializeLayout,
  findEdgePane,
  findPane,
  isPane,
  makePane,
  makeSplit,
  parseAnyLayout,
  predictDockDrop,
  sectionKeyOf,
  serialize,
  dockDropToZone,
  type DockNode,
  type DockPane,
  type DockSplit,
  type DockTab,
} from "../app/composables/dock.ts";
import { splitFitsZone, type PaneZone } from "../app/composables/panes.ts";
import { zoneForPointer } from "../app/composables/dockdnd.ts";
import { DOCK_LAYOUT_KEY } from "../app/composables/dock.ts";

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
const asSplit = (n: DockNode) => n as DockSplit;
const tabComps = (p: DockPane) => p.tabs.map((t) => t.component);

/** the shell arrangement: [left sidebar | main | right sidebar] */
function shellTree(): DockSplit {
  const left: DockPane = {
    kind: "pane",
    id: "n2",
    tabs: [{ component: "sidebar" }, { component: "agents" }],
    active: 0,
    fixed: 264,
    edge: "left",
  };
  const main = makePane("chat");
  const right: DockPane = {
    kind: "pane",
    id: "n9",
    tabs: [{ component: "files" }, { component: "tools" }],
    active: 0,
    fixed: 264,
    edge: "right",
  };
  return makeSplit("row", [left, main, right]);
}

/** a v4-era record: the left sidebar carrying the REMOVED model's local split tree. The retired
 *  TOP-half drop saved its fresh leaf FIRST (`zoneSplitOf("top")` = before); the bottom-half drop
 *  saved the shell's own leaf first. `freshTabs` seeds the fresh leaf's tab list. */
function grownRecord(
  freshFirst = false,
  freshTabs: DockTab[] = [{ component: "agents" }, { component: "cron" }],
): string {
  const tree = shellTree();
  const left: DockPane = {
    kind: "pane", id: "n2", tabs: [], active: 0, fixed: 264, edge: "left",
  };
  const own = { kind: "pane", id: "nb", tabs: [{ component: "sidebar" }], active: 0, fixed: null };
  const fresh = {
    kind: "pane", id: "na", tabs: freshTabs, active: Math.max(0, freshTabs.length - 1), fixed: null,
  };
  (left as unknown as { grown: unknown }).grown = {
    kind: "split", id: "nc", direction: "column",
    children: freshFirst ? [fresh, own] : [own, fresh],
    px: [500, 500],
  };
  const rec = {
    v: 4,
    tree: asSplit(makeSplit("row", [left as unknown as DockNode, asSplit(tree).children[1]!, asSplit(tree).children[2]!])),
    closedEdges: [],
  };
  return JSON.stringify(rec);
}

/** every view the tree holds, band chips and stack rows alike */
function viewsNamed(tree: DockNode, component: string): DockTab[] {
  const out: DockTab[] = [];
  for (const n of allNodes(tree)) {
    if (!isPane(n)) continue;
    for (const t of n.tabs) {
      for (const v of [t, ...(t.members ?? [])]) if (v.component === component) out.push(v);
    }
  }
  return out;
}

describe("the shape predicate (one stacking method)", () => {
  it("a sidebar never splits; main and bottom split both ways", () => {
    for (const zone of ["left", "right"] as const) {
      assert.equal(splitFitsZone(zone, "row"), false, `${zone}: no side-by-side columns`);
      assert.equal(splitFitsZone(zone, "column"), false, `${zone}: no split - the shell stacks rows`);
    }
    for (const zone of ["main", "bottom"] as const) {
      assert.equal(splitFitsZone(zone, "row"), true);
      assert.equal(splitFitsZone(zone, "column"), true);
    }
  });

  it("the pointer read has no left/right half inside a sidebar (the gesture is gone, not refused)", () => {
    const rect = { x: 100, y: 50, w: 264, h: 700 };
    const sides = new Set<string>();
    for (let x = rect.x; x <= rect.x + rect.w; x += 4) sides.add(zoneForPointer("left", x, 400, rect));
    for (let x = rect.x; x <= rect.x + rect.w; x += 4) sides.add(zoneForPointer("right", x, 400, rect));
    assert.deepEqual([...sides], ["center"], "every x in a sidebar's height band is the fold");
    assert.equal(zoneForPointer("left", 5, rect.y + 20, rect), "top");
    assert.equal(zoneForPointer("left", 5, rect.y + rect.h - 20, rect), "bottom");
    assert.equal(zoneForPointer("main", rect.x + 10, 400, rect), "left");
    assert.equal(zoneForPointer("main", rect.x + rect.w - 10, 400, rect), "right");
    const zone: PaneZone = "bottom";
    assert.equal(zoneForPointer(zone, rect.x + rect.w - 10, 400, rect), "right");
  });

  it("a sidebar body drop (its vertical half) stacks a ROW - it mints no pane", () => {
    const tree = shellTree();
    const left = findPane(tree, "n2") as DockPane;
    const main = findPane(tree, asSplit(tree).children[1]!.id) as DockPane;
    main.tabs = [{ component: "files" }]; // a sidebar-class view: the seat law lets it land
    const before = [...allNodes(tree)].filter(isPane).length;
    // the shell's ACTIVE view (sessions) hosts the container
    const stacked = dockDropToZone(tree, main.id, 0, left.id, "bottom");
    assert.notEqual(stacked, tree);
    assert.equal([...allNodes(stacked)].filter(isPane).length, before, "no pane minted");
    const shell = findPane(stacked, left.id) as DockPane;
    assert.deepEqual(tabComps(shell), ["sidebar", "agents"], "the chips keep their seats");
    assert.deepEqual(shell.tabs[0]!.members?.map((m) => m.component), ["files"],
      "the arriving view is the row under the host");
  });
});

describe("the record fold (a stored two-card shell loads as ONE container)", () => {
  it("the tolerant loader folds the leaf views into the pane's container, hosts first", () => {
    const p = parseAnyLayout(grownRecord(), shellTree);
    const shell = findPane(p.tree, "n2") as DockPane;
    assert.deepEqual(tabComps(shell), ["sidebar"], "the first leaf's ACTIVE view hosts");
    assert.deepEqual(containerViews(shell.tabs[0]!).map((v) => v.component), ["sidebar", "agents", "cron"],
      "every stored view survives as a row, none minted twice");
    assert.deepEqual(shell.tabs[0]!.collapsed, undefined, "no phantom closed rows");
    assert.equal(shell.edge, "left", "the zone marker is the shell's own");
    assert.equal(shell.fixed, 264, "the width is not part of the fold");
    assert.ok(p.repairs.some((r) => /folded into one container/.test(r)),
      `the receipt names the fold: ${JSON.stringify(p.repairs)}`);
    assert.equal([...allNodes(p.tree)].filter(isPane).length, 3, "the leaf panes are gone");
  });

  it("the strict loader folds it too, so a stow cannot lose its views", () => {
    const back = deserializeLayout(grownRecord())!;
    const shell = findPane(back.tree, "n2") as DockPane;
    assert.deepEqual(containerViews(shell.tabs[0]!).map((v) => v.component), ["sidebar", "agents", "cron"]);
  });

  it("the top-half order (the fresh leaf first) still hosts on the LOCKED view", () => {
    // zoneSplitOf("top") = before, so the retired gesture saved the fresh leaf first; the host
    // is the locked view, never the first leaf's active one - sessions may not become a row
    const p = parseAnyLayout(grownRecord(true), shellTree);
    const shell = findPane(p.tree, "n2") as DockPane;
    assert.deepEqual(tabComps(shell), ["sidebar"], "sessions keeps the band, never a member row");
    assert.deepEqual(containerViews(shell.tabs[0]!).map((v) => v.component), ["sidebar", "agents", "cron"],
      "every stored view survives as one row, none twice");
    assert.equal(shell.active, 0, "the container is the shell's one tab");
    assert.equal(viewsNamed(p.tree, "sidebar").length, 1, "one sessions view, never two");
    assert.equal([...allNodes(p.tree)].filter(isPane).length, 3, "the leaf panes are gone");
  });

  it("the strict loader picks the same host for that order", () => {
    const back = deserializeLayout(grownRecord(true))!;
    const shell = findPane(back.tree, "n2") as DockPane;
    assert.deepEqual(containerViews(shell.tabs[0]!).map((v) => v.component), ["sidebar", "agents", "cron"]);
    assert.equal(viewsNamed(back.tree, "sidebar").length, 1);
  });

  it("a leaf's own members flatten into the container, one level, as a joining view does", () => {
    const p = parseAnyLayout(
      grownRecord(true, [{ component: "cron", members: [{ component: "agents" }] }]),
      shellTree,
    );
    const shell = findPane(p.tree, "n2") as DockPane;
    assert.deepEqual(containerViews(shell.tabs[0]!).map((v) => v.component), ["sidebar", "cron", "agents"]);
    assert.ok(!(shell.tabs[0]!.members ?? []).some((m) => m.members?.length), "no nested stack");
  });

  it("a record with no stack tree earns no fold receipt and keeps its own tabs", () => {
    const p = parseAnyLayout(serialize(shellTree()), shellTree);
    assert.ok(!p.repairs.some((r) => /folded into one container/.test(r)), "nothing to fold");
    assert.deepEqual(tabComps(findPane(p.tree, "n2") as DockPane), ["sidebar", "agents"]);
  });
});

describe("a stacked sidebar keeps its collapsed sections (the record beside the grouping)", () => {
  it("the shell's container round-trips host, members and the closed set", () => {
    const tree = shellTree();
    const right = findPane(tree, "n9") as DockPane;
    const toolsKey = sectionKeyOf({ component: "tools" });
    right.tabs = [
      { component: "files", members: [{ component: "tools" }], collapsed: [toolsKey] },
      { component: "skills" },
    ];
    const back = deserializeLayout(serialize(tree))!;
    const host = findPane(back.tree, "n9")!.tabs[0]!;
    assert.deepEqual(containerViews(host).map((v) => v.component), ["files", "tools"], "the stack is the sidebar's shape");
    assert.deepEqual(host.collapsed, [toolsKey], "the closed section survives the reload");
  });

  it("the load drops a closed key whose member left (no phantom closed section)", () => {
    const tree = shellTree();
    const right = findPane(tree, "n9") as DockPane;
    right.tabs = [
      { component: "files", members: [{ component: "tools" }], collapsed: ["gone\u0000", sectionKeyOf({ component: "tools" })] },
    ];
    const back = deserializeLayout(serialize(tree))!;
    assert.deepEqual(findPane(back.tree, "n9")!.tabs[0]!.collapsed, [sectionKeyOf({ component: "tools" })]);
  });
});

describe("the loader's run (createDock)", () => {
  it("a stored two-card sidebar boots as ONE container and re-persists v5", async () => {
    const store = new MemoryStorage();
    store.setItem(DOCK_LAYOUT_KEY, grownRecord());
    const dock = createDock(store as unknown as Storage);
    await flush();
    const tree = dock.tree.value;
    const left = findEdgePane(tree, "sidebar")!;
    assert.equal((left as unknown as { grown?: unknown }).grown, undefined, "no stack tree survives the load");
    assert.deepEqual(
      containerViews(left.tabs[0]!).map((v) => v.component).sort(),
      ["agents", "cron", "sidebar"],
      "every view is a row of the one container",
    );
    assert.ok(dock.bootRepairs.some((r) => /folded into one container/.test(r)),
      `the boot says what it did: ${JSON.stringify(dock.bootRepairs)}`);
    const persisted = JSON.parse(store.getItem(DOCK_LAYOUT_KEY)!) as { v: number };
    assert.equal(persisted.v, 5, "the record is the one-method shape now");
    assert.ok(!JSON.stringify(persisted).includes('"grown"'), "no stack tree is ever written again");
    const main = [...allNodes(tree)].filter(isPane).find((n) => n.tabs.some((t) => t.component === "chat"))!;
    assert.deepEqual(tabComps(main), ["chat"], "the main pane kept its work");
  });

  it("a stored top-half order boots one container hosted by sessions, no repair tab", async () => {
    const store = new MemoryStorage();
    store.setItem(DOCK_LAYOUT_KEY, grownRecord(true));
    const dock = createDock(store as unknown as Storage);
    await flush();
    const left = findEdgePane(dock.tree.value, "sidebar")!;
    assert.deepEqual(containerViews(left.tabs[0]!).map((v) => v.component), ["sidebar", "agents", "cron"]);
    assert.deepEqual(tabComps(left), ["sidebar"], "the band holds the container only");
    assert.equal(viewsNamed(dock.tree.value, "sidebar").length, 1,
      "a second sessions view would seat the locked tab as a row and mint a repair tab");
    const persisted = JSON.parse(store.getItem(DOCK_LAYOUT_KEY)!) as { v: number };
    assert.equal(persisted.v, 5, "the folded shape is what gets written");
  });

  it("a v5 record earns no receipt and keeps its rows", async () => {
    const store = new MemoryStorage();
    const seeded = new MemoryStorage();
    seeded.setItem(DOCK_LAYOUT_KEY, grownRecord());
    createDock(seeded as unknown as Storage);
    await flush();
    store.setItem(DOCK_LAYOUT_KEY, seeded.getItem(DOCK_LAYOUT_KEY)!);
    const dock = createDock(store as unknown as Storage);
    await flush();
    assert.deepEqual(dock.bootRepairs, [], "a current record earns no receipt");
    const left = findEdgePane(dock.tree.value, "sidebar")!;
    assert.deepEqual(
      containerViews(left.tabs[0]!).map((v) => v.component).sort(),
      ["agents", "cron", "sidebar"],
      "the folded rows stand",
    );
  });

  it("a closed sidebar's stow folds too, so a reopen restores the rows", async () => {
    const raw = JSON.parse(grownRecord()) as { hiddenEdges?: unknown; closedEdges?: string[] };
    raw.closedEdges = ["sidebar"];
    raw.hiddenEdges = {
      sidebar: {
        kind: "pane", id: "n80", tabs: [], active: 0, fixed: 264, edge: "left",
        grown: {
          kind: "split", id: "nd", direction: "column",
          children: [
            { kind: "pane", id: "ne", tabs: [{ component: "sidebar" }], active: 0, fixed: null },
            { kind: "pane", id: "nf", tabs: [{ component: "kanban" }], active: 0, fixed: null },
          ],
          px: [500, 500],
        },
      },
    };
    const back = deserializeLayout(JSON.stringify(raw))!;
    const stowed = back.hiddenEdges?.sidebar as DockPane | undefined;
    assert.ok(stowed, "the stow survives");
    assert.deepEqual(containerViews(stowed!.tabs[0]!).map((v) => v.component), ["sidebar", "kanban"],
      "the stowed shell carries its rows, not a local split tree");
  });

  it("a stow saved in the top-half order still hosts on the locked view", () => {
    const raw = JSON.parse(grownRecord()) as {
      tree: unknown;
      closedEdges?: string[];
      hiddenEdges?: unknown;
    };
    raw.closedEdges = ["sidebar"];
    raw.hiddenEdges = {
      sidebar: {
        kind: "pane", id: "n80", tabs: [], active: 0, fixed: 264, edge: "left",
        grown: {
          kind: "split", id: "nd", direction: "column",
          children: [
            { kind: "pane", id: "ne", tabs: [{ component: "kanban" }], active: 0, fixed: null },
            { kind: "pane", id: "nf", tabs: [{ component: "sidebar" }], active: 0, fixed: null },
          ],
          px: [500, 500],
        },
      },
    };
    const back = deserializeLayout(JSON.stringify(raw))!;
    const stowed = back.hiddenEdges?.sidebar as DockPane | undefined;
    assert.ok(stowed, "the stow survives");
    assert.deepEqual(containerViews(stowed!.tabs[0]!).map((v) => v.component), ["sidebar", "kanban"],
      "the locked view hosts the stowed shell's rows");
    assert.equal(viewsNamed(back.tree, "sidebar").length, 1, "the tree's one sessions view is the stow's host");
  });
});
