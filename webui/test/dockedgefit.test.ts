// omega webui: - two wall-law follow-ups from the same wave. D1: the both-flexible
// divider branch floors the LEFT pane at ITS contract floor (320 for a flexible chat
// pane), symmetric with the right side - the drag may never park a flexible pane at
// 128. D2: the reveal fit-check - an open that must CREATE a pane refuses cleanly
// BEFORE any state mutates (same tree back); a stowed pane's reopen never refuses,
// it clamps to the space the window has today.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { type DockComponentName } from "../app/composables/dockables.ts";
import {
  createDock,
  DOCK_LAYOUT_KEY,
  dragSplitDivider,
  ensurePinnedEdges,
  findComponentTab,
  findEdgePane,
  findPane,
  hideEdgePane,
  makePane,
  makeSplit,
  minDockPx,
  nextNodeId,
  recalledEdgePx,
  revealEdgePane,
  splitPane,
  tryRevealEdgePane,
  type DockNode,
  type DockPane,
  type DockSplit,
} from "../app/composables/dock.ts";

// helpers ---------------------------------------------------------------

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

function asPane(n: DockNode): DockPane {
  assert.equal(n.kind, "pane");
  return n as DockPane;
}
function asSplit(n: DockNode): DockSplit {
  assert.equal(n.kind, "split");
  return n as DockSplit;
}

/** the default boot shape's test twin. */
function shellTree(): DockSplit {
  const inspector: DockPane = {
    kind: "pane",
    id: nextNodeId(),
    tabs: [{ component: "insights" }],
    active: 0,
    fixed: 300,
  };
  return asSplit(
    ensurePinnedEdges(
      makeSplit("row", [makePane("sidebar", 240, "left"), makePane("chat", null), inspector]),
    ),
  );
}

function paneByComponent(t: DockNode, c: DockComponentName): DockPane {
  const loc = findComponentTab(t, c);
  assert.ok(loc, `expected a pane hosting ${c}`);
  return findPane(t, loc!.paneId)!;
}

/** the flexPair the dock.test.ts both-flexible pins use. */
function flexPair(): DockSplit {
  const base = shellTree();
  return asSplit(splitPane(base, paneByComponent(base, "chat").id, "row", "after").children[1]);
}

function grownRoot(): { tree: DockNode; contentPx: number } {
  let t: DockNode = hideEdgePane(hideEdgePane(ensurePinnedEdges(shellTree()), "inspector"), "sidebar");
  for (let i = 0; i < 4; i++) {
    const chat = paneByComponent(t, "chat");
    t = splitPane(t, chat.id, "row", "after");
  }
  const contentPx = minDockPx(t);
  assert.equal(contentPx, 5 * 320 + 4 * 4, "5 flexible panes + 4 dividers");
  return { tree: t, contentPx };
}

// D1: the left pane's floor in the both-flexible branch --------------------

describe("both-flexible divider: the left pane floors at ITS contract floor (card t_8bcbe72e)", () => {
  it("a flexible chat pane on the LEFT stops at 320, never 128", () => {
    const inner = flexPair();
    // drag the divider far left: 498 - 900 << 128 - the clamp is 320
    const out = dragSplitDivider(inner, 1, [498, 498], -900, 996);
    assert.ok(out.split.sizes[0] * 996 >= 320 - 0.001, `left got ${out.split.sizes[0] * 996}`);
    assert.ok(Math.abs(out.split.sizes[0] * 996 - 320) < 1e-6);
    assert.ok(Math.abs(out.split.sizes[1] * 996 - 676) < 1e-6, "the right pane absorbs");
    assert.equal(out.collapsedPaneId, null);
  });
  it("a moderate sub-floor drag parks at 320 too (the t_f7201e02 tracking case)", () => {
    const inner = flexPair();
    const out = dragSplitDivider(inner, 1, [498, 498], -300, 996);
    assert.ok(Math.abs(out.split.sizes[0] * 996 - 320) < 1e-6);
  });
  it("the mirror case (drag right) is unchanged: the right keeps its 320", () => {
    const inner = flexPair();
    const out = dragSplitDivider(inner, 1, [498, 498], 900, 996);
    assert.ok(Math.abs(out.split.sizes[0] * 996 - 676) < 1e-9);
    assert.ok(out.split.sizes[1] * 996 >= 320 - 0.001);
  });
  it("a nested split on the left floors at ITS leaves, one pane at a time", () => {
    // [group[v1, v2], chat]: the group's own children carry the floors, so the drag never
    // parks the group on the flat 320 - the near leaf gives first, then the far one.
    const group = makeSplit("row", [makePane("viewer"), makePane("viewer")]);
    const inner = makeSplit("row", [group, makePane("chat", null)]);
    const out = dragSplitDivider(inner, 1, [498, 498], -100, 996);
    const nested = asSplit(out.split.children[0]);
    assert.ok(Math.abs(out.split.sizes[0] * 996 - 398) < 1e-6, "the group box gives 100");
    assert.ok(Math.abs(nested.sizes[0] * 394 - 247) < 1e-6, "the FAR leaf keeps its px");
    assert.ok(Math.abs(nested.sizes[1] * 394 - 147) < 1e-6, "only the NEAR leaf gives");
    // past both floors the group stops at their sum (128 + divider + 128), never 320
    const floored = dragSplitDivider(inner, 1, [498, 498], -900, 996);
    assert.ok(Math.abs(floored.split.sizes[0] * 996 - 260) < 1e-6);
    const flooredGroup = asSplit(floored.split.children[0]);
    assert.ok(Math.abs(flooredGroup.sizes[0] * 256 - 128) < 1e-6);
    assert.ok(Math.abs(flooredGroup.sizes[1] * 256 - 128) < 1e-6);
  });
});

// D2: the reveal fit-check - mints refuse, stowed reopens clamp ----------------

describe("revealEdgePane fit-check: mints refuse, stowed reopens clamp", () => {
  it("refuses when minDockPx(after) > contentPx: the SAME tree comes back", () => {
    const { tree, contentPx } = grownRoot();
    const out = revealEdgePane(tree, "inspector", "after", null, null, contentPx);
    assert.strictEqual(out, tree, "no insert - the refusal returns the caller's tree");
    const res = tryRevealEdgePane(tree, "inspector", "after", null, null, contentPx);
    assert.strictEqual(res.tree, tree);
    assert.equal(res.revealed, false);
    assert.equal(findEdgePane(tree, "inspector"), null, "nothing appeared");
  });
  it("Endo's sequence: a stowed pane stored wide reopens clamped, never refused", () => {
    // the rest of the tree needs 60px, so 900 + 60 + one 4px divider overflows 380
    const tree = makePane("chat", 60);
    const stow: DockPane = {
      kind: "pane",
      id: nextNodeId(),
      tabs: [{ component: "insights" }],
      active: 0,
      fixed: 900,
      edge: "right",
    };
    const res = tryRevealEdgePane(tree, "inspector", "after", 900, stow, 380);
    assert.equal(res.revealed, true, "a stowed reopen never refuses");
    assert.equal(findEdgePane(res.tree, "inspector")!.fixed, 320, "clamped to the sidebar floor");
    assert.equal(stow.fixed, 900, "the stow - the layout record's twin - keeps the stored width");
    // between the floor and the stored width the clamp is min(stored, space today)
    const mid = tryRevealEdgePane(tree, "inspector", "after", 900, stow, 700);
    assert.equal(findEdgePane(mid.tree, "inspector")!.fixed, 636);
    // room again: the SAME stow reopens at its full stored width
    const roomy = tryRevealEdgePane(tree, "inspector", "after", 900, stow, 1000);
    assert.equal(findEdgePane(roomy.tree, "inspector")!.fixed, 900);
  });
  it("the old stowed-refusal case clamps too: sub-floor space takes the pane's floor", () => {
    const { tree, contentPx } = grownRoot();
    const stow: DockPane = {
      kind: "pane",
      id: nextNodeId(),
      tabs: [{ component: "insights" }],
      active: 0,
      fixed: 360,
      edge: "right",
    };
    const res = tryRevealEdgePane(tree, "inspector", "after", null, stow, contentPx);
    assert.equal(res.revealed, true, "no refusal - the reopen clamps");
    assert.equal(findEdgePane(res.tree, "inspector")!.fixed, 320, "space is 0 - the floor wins");
  });
  it("a reopen that must CREATE a pane still refuses (the mint keeps the wall law)", () => {
    // every stowed tab already lives elsewhere: the reopen MINTS the default pane,
    // and a mint the window cannot seat refuses with the SAME tree back.
    const { tree, contentPx } = grownRoot();
    const stow: DockPane = {
      kind: "pane",
      id: nextNodeId(),
      tabs: [{ component: "chat" }],
      active: 0,
      fixed: 360,
      edge: "right",
    };
    const out = revealEdgePane(tree, "inspector", "after", null, stow, contentPx);
    assert.strictEqual(out, tree, "pane creation keeps the refusal");
  });
  it("boundary: minDockPx(after) == contentPx fits (the wall is <=, not <)", () => {
    const { tree, contentPx } = grownRoot();
    // the revealed pane (360 fixed) + one 4px divider exactly fills the budget
    const res = tryRevealEdgePane(tree, "inspector", "after", 360, null, contentPx + 4 + 360);
    assert.equal(res.revealed, true);
    const pane = findEdgePane(res.tree, "inspector")!;
    assert.equal(pane.fixed, 360);
    assert.equal(pane.edge, "right");
    assert.notStrictEqual(res.tree, tree);
  });
  it("reveal with room available inserts normally", () => {
    const { tree, contentPx } = grownRoot();
    const res = tryRevealEdgePane(tree, "inspector", "after", 360, null, 4000);
    assert.equal(res.revealed, true);
    assert.equal(findEdgePane(res.tree, "inspector")!.fixed, 360);
    // and the same call WITHOUT a measurement (contentPx omitted) behaves as today.
    const blind = revealEdgePane(tree, "inspector", "after", 360);
    assert.notStrictEqual(blind, tree);
  });
  it("reveals when the OTHER root edge's give-away CAN seat it (the t_66fa358e seam)", () => {
    // [sidebar(240), chat] at 800px: the inspector reveal (360 + divider)
    // only fits after the sidebar gives way - last-requested wins, so the
    // reveal proceeds and the watcher's squeeze executes exactly this
    let t: DockNode = hideEdgePane(ensurePinnedEdges(shellTree()), "inspector");
    const res = tryRevealEdgePane(t, "inspector", "after", 360, null, 800);
    assert.equal(res.revealed, true);
    assert.notStrictEqual(res.tree, t);
    assert.equal(findEdgePane(res.tree, "inspector")!.fixed, 360);
  });
});

// the store-level toggle: refusal before ANY state mutates -----------------

describe("toggleEdge refusal - zero churn (card t_8bcbe72e)", () => {
  it("the toggle no-ops under overflow: no tree change, no record write, no hiddenEdges mutation", async () => {
    const mem = new MemoryStorage();
    const dock = createDock(mem as unknown as Storage);
    await flush();
    const grown = grownRoot().tree;
    dock.tree.value = grown;
    await flush();
    const before = mem.getItem(DOCK_LAYOUT_KEY);
    // the measurement lands (fits exactly - no give-way); the toggle reads it
    dock.narrowSqueeze(minDockPx(dock.tree.value));
    dock.toggleEdge("inspector", "after");
    await flush();
    assert.equal(dock.revealRefused.value, "inspector", "the refusal is surfaced");
    assert.strictEqual(dock.tree.value, grown, "the tree reference never changed");
    assert.equal(findEdgePane(dock.tree.value, "inspector"), null);
    assert.equal(mem.getItem(DOCK_LAYOUT_KEY), before, "the persistence record is untouched");
    // room arrives: the SAME toggle now opens cleanly
    dock.narrowSqueeze(minDockPx(dock.tree.value) + 800);
    dock.toggleEdge("inspector", "after");
    await flush();
    const pane = findEdgePane(dock.tree.value, "inspector");
    assert.ok(pane, "the same toggle opens once room exists");
    assert.notEqual(mem.getItem(DOCK_LAYOUT_KEY), before, "the successful reveal persists");
  });
});

// the store-level reopen clamp: Endo's sequence ------------------------------

describe("toggleEdge reopen clamp: shrink then reopen", () => {
  it("stored 900, closed, window at 380: reopens at 320, no toast, record keeps 900", async () => {
    const mem = new MemoryStorage();
    const dock = createDock(mem as unknown as Storage);
    await flush();
    dock.tree.value = makeSplit("row", [makePane("sidebar", 900, "left"), makePane("chat", null)]);
    await flush();
    dock.toggleEdge("sidebar", "before"); // close: the record remembers 900
    await flush();
    dock.narrowSqueeze(380); // the window shrank below the stored width
    dock.toggleEdge("sidebar", "before"); // reopen
    await flush();
    assert.equal(dock.revealRefused.value, null, "no refusal toast - the reopen clamps");
    const pane = findEdgePane(dock.tree.value, "sidebar");
    assert.ok(pane, "the sidebar reopened");
    assert.equal(pane!.fixed, 320, "clamped to the sidebar floor");
    assert.equal(
      recalledEdgePx(mem as unknown as Storage, "sidebar"),
      900,
      "the layout record still carries the wide width",
    );
  });

  it("the watcher's next squeeze at the same width keeps the revealed sidebar", async () => {
    // The boot chat is FLEXIBLE (floor 320), so the tree needs 320 + 320 + 4 = 644 to seat
    // a reopened sidebar. Under that the reveal's own squeeze hides by fallback order and
    // used to take the pane it had just restored with it - it must not, and neither must
    // the squeeze a later structural change issues at the same width.
    for (const contentPx of [632, 412]) {
      const mem = new MemoryStorage();
      const dock = createDock(mem as unknown as Storage);
      await flush();
      dock.tree.value = makeSplit("row", [makePane("sidebar", 900, "left"), makePane("chat", null)]);
      await flush();
      dock.toggleEdge("sidebar", "before"); // close: the record remembers 900
      await flush();
      dock.narrowSqueeze(contentPx); // the window shrank below the stored width
      dock.toggleEdge("sidebar", "before"); // reopen
      await flush();
      for (const pass of [1, 2]) {
        dock.narrowSqueeze(contentPx); // app.vue's tree watcher issues this right after
        const pane = findEdgePane(dock.tree.value, "sidebar");
        assert.ok(pane, `content ${contentPx}, squeeze ${pass}: the give-way keeps the restored pane`);
        assert.equal(pane!.fixed, 320, `content ${contentPx}, squeeze ${pass}: the sidebar floor`);
        assert.equal(dock.revealRefused.value, null, `content ${contentPx}, squeeze ${pass}: no toast`);
        assert.equal(
          recalledEdgePx(mem as unknown as Storage, "sidebar"),
          900,
          `content ${contentPx}, squeeze ${pass}: the record keeps the stored width`,
        );
      }
    }
  });

  it("a shrink past the reveal width resumes the give-way", async () => {
    const mem = new MemoryStorage();
    const dock = createDock(mem as unknown as Storage);
    await flush();
    dock.tree.value = makeSplit("row", [makePane("sidebar", 900, "left"), makePane("chat", null)]);
    await flush();
    dock.toggleEdge("sidebar", "before");
    await flush();
    dock.narrowSqueeze(632);
    dock.toggleEdge("sidebar", "before"); // reopen at 320, held
    await flush();
    dock.narrowSqueeze(632);
    assert.ok(findEdgePane(dock.tree.value, "sidebar"), "held at the reveal width");
    // the user drags the window narrower still: the give-way law takes over again
    dock.narrowSqueeze(500);
    assert.equal(findEdgePane(dock.tree.value, "sidebar"), null, "the pane yields on a real shrink");
    assert.equal(recalledEdgePx(mem as unknown as Storage, "sidebar"), 320, "the stow records its visible width");
  });

  it("with the other edge docked, the give-way stows IT and the sidebar keeps its room", async () => {
    const mem = new MemoryStorage();
    const dock = createDock(mem as unknown as Storage);
    await flush();
    dock.tree.value = makeSplit("row", [
      makePane("sidebar", 900, "left"),
      makePane("chat", null),
      makePane("insights", 320, "right"),
    ]);
    await flush();
    dock.toggleEdge("sidebar", "before");
    await flush();
    dock.narrowSqueeze(700);
    dock.toggleEdge("sidebar", "before");
    await flush();
    // 700 - 320 chat - 4 divider = 376: the clamp reads the room the inspector frees
    assert.equal(findEdgePane(dock.tree.value, "sidebar")!.fixed, 376);
    dock.narrowSqueeze(700); // the reveal's own squeeze
    assert.equal(findEdgePane(dock.tree.value, "sidebar")!.fixed, 376, "the sidebar keeps its room");
    assert.equal(findEdgePane(dock.tree.value, "inspector"), null, "the inspector gives way");
    assert.equal(recalledEdgePx(mem as unknown as Storage, "sidebar"), 900, "the sidebar record keeps 900");
    assert.equal(recalledEdgePx(mem as unknown as Storage, "inspector"), 320, "the stowed inspector records 320");
  });
});

// the first squeeze at the real width re-clamps a reopen with no fresh measure ----

describe("toggleEdge reopen without a fresh measure: the first squeeze clamps to the room", () => {
  it("no measure: the pane lands at 900, then the 992 window takes it to 668 and holds it", async () => {
    const mem = new MemoryStorage();
    const dock = createDock(mem as unknown as Storage);
    await flush();
    dock.tree.value = makeSplit("row", [makePane("sidebar", 900, "left"), makePane("chat", null)]);
    await flush();
    dock.toggleEdge("sidebar", "before"); // close: the record remembers 900, nothing measured yet
    await flush();
    dock.toggleEdge("sidebar", "before"); // reopen with no measure at all
    await flush();
    assert.equal(
      findEdgePane(dock.tree.value, "sidebar")!.fixed,
      900,
      "the unmeasured reveal comes back at the stored width",
    );
    for (const pass of [1, 2]) {
      dock.narrowSqueeze(992); // the first real measure: 992 - 320 chat - 4 divider = 668
      const pane = findEdgePane(dock.tree.value, "sidebar");
      assert.ok(pane, `squeeze ${pass}: the pane stays`);
      assert.equal(pane!.fixed, 668, `squeeze ${pass}: no wider than the room`);
      assert.equal(dock.revealRefused.value, null, `squeeze ${pass}: no toast`);
      assert.equal(
        recalledEdgePx(mem as unknown as Storage, "sidebar"),
        900,
        `squeeze ${pass}: the record keeps the stored width`,
      );
    }
  });

  it("stale measure: the reopen clamps to the old width, the first squeeze takes the room", async () => {
    const mem = new MemoryStorage();
    const dock = createDock(mem as unknown as Storage);
    await flush();
    dock.tree.value = makeSplit("row", [makePane("sidebar", 900, "left"), makePane("chat", null)]);
    await flush();
    dock.toggleEdge("sidebar", "before"); // close
    await flush();
    dock.narrowSqueeze(1192); // the last measure was the wide window
    dock.toggleEdge("sidebar", "before"); // reopen clamps to the stale measure
    await flush();
    assert.equal(
      findEdgePane(dock.tree.value, "sidebar")!.fixed,
      868,
      "the stale measure clamps the reveal (1192 - 320 - 4)",
    );
    for (const pass of [1, 2]) {
      dock.narrowSqueeze(992);
      assert.equal(
        findEdgePane(dock.tree.value, "sidebar")!.fixed,
        668,
        `squeeze ${pass}: the real room wins`,
      );
      assert.equal(
        recalledEdgePx(mem as unknown as Storage, "sidebar"),
        900,
        `squeeze ${pass}: the record keeps the stored width`,
      );
    }
  });

  it("inspector open in that state: the clamp leaves room, so the open is not silently undone", async () => {
    const mem = new MemoryStorage();
    const dock = createDock(mem as unknown as Storage);
    await flush();
    dock.tree.value = makeSplit("row", [makePane("sidebar", 900, "left"), makePane("chat", null)]);
    await flush();
    dock.toggleEdge("sidebar", "before");
    await flush();
    dock.narrowSqueeze(1192);
    dock.toggleEdge("sidebar", "before");
    await flush();
    dock.narrowSqueeze(992); // the first real measure re-clamps the sidebar to 668
    dock.narrowSqueeze(992);
    dock.toggleEdge("inspector", "after");
    await flush();
    assert.equal(dock.revealRefused.value, null, "the inspector's open is not refused");
    dock.narrowSqueeze(992); // the watcher's squeeze behind the inspector's own reveal
    const inspector = findEdgePane(dock.tree.value, "inspector");
    assert.ok(inspector, "the inspector open survives the squeeze");
    assert.equal(inspector!.fixed, 320, "at its floor");
    assert.equal(
      findEdgePane(dock.tree.value, "sidebar"),
      null,
      "the give-way takes the older edge instead of the new one",
    );
  });
});
