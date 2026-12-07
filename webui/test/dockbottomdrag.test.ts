// omega webui: the bottom shell's INNER divider drag. The shell is a pinned pane, so the
// only way to split it is a tab drop on its own body - that GROWS the root (growRoot), and
// the two leaves then live in `pane.grown`, a local split the drag has to graft back.
// The drag math always saw the right inputs; the graft could not find the grown root's own
// split, so the store discarded the replacement and the divider never moved.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import {
  createDock,
  findEdgePane,
  findPane,
  isSplit,
  dragSplitDivider,
  graftSplit,
  makeSplit,
  makePane,
  MIN_PANE_PX,
  type DockNode,
  type DockPane,
  type DockSplit,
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
}

const asSplit = (n: DockNode): DockSplit => {
  assert.equal(isSplit(n), true, "expected a split node");
  return n as DockSplit;
};
const asPane = (n: DockNode): DockPane => {
  assert.equal(n.kind, "pane", "expected a pane node");
  return n as DockPane;
};

/** the rendered px of a flexible child: the split's fraction times its content px. */
const sharePx = (split: DockSplit, idx: number, contentPx: number): number =>
  (split.sizes[idx] ?? 0) * contentPx;

function freshDock() {
  return createDock(new MemoryStorage() as unknown as Storage);
}

describe("a divider inside a grown shell drags (Logs | Terminal in the bottom band)", () => {
  it("the tab-drop grow puts both bottom views in ONE local row split", () => {
    const dock = freshDock();
    const shell = findEdgePane(dock.tree.value, "bottom")!;
    assert.ok(shell, "the default tree carries the bottom shell");
    // the ONLY UI route to split a pinned shell: drop one of its own tabs on its body
    dock.dockDropToZone(shell.id, 1, shell.id, "right");
    const grownRoot = findPane(dock.tree.value, shell.id)!;
    const grown = grownRoot.grown;
    assert.ok(grown, "the shell grew a local split instead of spawning a sibling pane");
    assert.equal(asSplit(grown).direction, "row", "side by side");
    assert.equal(grown.children.length, 2);
  });

  it("dragSplitDivider gets correct inputs from the grown split (the px model)", () => {
    const dock = freshDock();
    const shell = findEdgePane(dock.tree.value, "bottom")!;
    dock.dockDropToZone(shell.id, 1, shell.id, "right");
    const grown = asSplit(findPane(dock.tree.value, shell.id)!.grown!);
    // both leaves are flexible: the drag trades fractions of the local split's content
    const startPx = [500, 500];
    const contentPx = startPx[0]! + startPx[1]!;
    const out = dragSplitDivider(grown, 1, startPx, 100, contentPx);
    assert.ok(Math.abs(sharePx(out.split, 0, contentPx) - 600) < 1e-6);
    assert.ok(Math.abs(sharePx(out.split, 1, contentPx) - 400) < 1e-6);
  });

  it("the STORE keeps the moved split: both leaves trade exactly N px, the band height holds", () => {
    const dock = freshDock();
    const shell = findEdgePane(dock.tree.value, "bottom")!;
    const bandPx = shell.fixed;
    dock.dockDropToZone(shell.id, 1, shell.id, "right");
    const grown = asSplit(findPane(dock.tree.value, shell.id)!.grown!);
    const contentPx = 1000;
    const before = { left: sharePx(grown, 0, contentPx), right: sharePx(grown, 1, contentPx) };

    const res = dock.drag(grown.id, 1, [before.left, before.right], 100, contentPx);
    assert.equal(res.collapsedPaneId, null);

    const after = asSplit(findPane(dock.tree.value, shell.id)!.grown!);
    assert.ok(Math.abs(sharePx(after, 0, contentPx) - (before.left + 100)) < 1e-6, "left grew by N");
    assert.ok(Math.abs(sharePx(after, 1, contentPx) - (before.right - 100)) < 1e-6, "right shrank by N");
    // the band is the shell pane's own fixed height: the inner drag never touches it
    assert.equal(findPane(dock.tree.value, shell.id)!.fixed, bandPx);
    // the leaves stay the same panes, tabs intact
    assert.deepEqual(
      (after.children as DockPane[]).map((p) => p.tabs.map((t) => t.component)),
      [["terminal"], ["observability"]],
    );
  });

  it("events of one gesture are idempotent: each is the frozen baseline plus its own delta", () => {
    const dock = freshDock();
    const shell = findEdgePane(dock.tree.value, "bottom")!;
    dock.dockDropToZone(shell.id, 1, shell.id, "right");
    const grown = asSplit(findPane(dock.tree.value, shell.id)!.grown!);
    const contentPx = 1000;
    const start = [500, 500] as [number, number];
    const lefts: number[] = [];
    for (const delta of [20, 40, 60, 80]) {
      dock.drag(grown.id, 1, [...start], delta, contentPx);
      lefts.push(sharePx(asSplit(findPane(dock.tree.value, shell.id)!.grown!), 0, contentPx));
    }
    assert.deepEqual(lefts.map((v) => Math.round(v)), [520, 540, 560, 580]);
  });

  it("the floors hold inside the grown split: the leaving leaf stops at its contract floor", () => {
    const dock = freshDock();
    const shell = findEdgePane(dock.tree.value, "bottom")!;
    dock.dockDropToZone(shell.id, 1, shell.id, "right");
    const grown = asSplit(findPane(dock.tree.value, shell.id)!.grown!);
    const contentPx = 1000;
    dock.drag(grown.id, 1, [500, 500], 900, contentPx);
    const after = asSplit(findPane(dock.tree.value, shell.id)!.grown!);
    assert.ok(sharePx(after, 1, contentPx) >= MIN_PANE_PX - 1e-6, "the right leaf keeps its floor");
    assert.ok(sharePx(after, 0, contentPx) >= MIN_PANE_PX - 1e-6, "and so does the left");
  });

  it("the record persists the new sizes: a reload boots the same widths", async () => {
    const store = new MemoryStorage() as unknown as Storage;
    const dock = createDock(store);
    const shell = findEdgePane(dock.tree.value, "bottom")!;
    dock.dockDropToZone(shell.id, 1, shell.id, "right");
    const grown = asSplit(findPane(dock.tree.value, shell.id)!.grown!);
    dock.drag(grown.id, 1, [500, 500], 100, 1000);
    const dragged = asSplit(findPane(dock.tree.value, shell.id)!.grown!);
    await new Promise((r) => setTimeout(r, 0)); // the deep-watch record flushes on a microtask

    const reloaded = createDock(store);
    const shell2 = findEdgePane(reloaded.tree.value, "bottom")!;
    const grown2 = asSplit(shell2.grown!);
    assert.deepEqual(grown2.sizes, dragged.sizes);
    assert.equal(shell2.fixed, shell.fixed, "the band height rides the record too");
  });
});

describe("the same 1:1 trade in the row split nested directly in the column root", () => {
  it("dragSplitDivider moves the adjacent pair, never the rest of the column", () => {
    const dock = freshDock();
    const shell = findEdgePane(dock.tree.value, "bottom")!;
    dock.split(shell.id, "row", "after"); // insertPane: the row becomes a child of the column root
    const root = asSplit(dock.tree.value);
    const row = asSplit(root.children[1]!);
    assert.equal(row.direction, "row");
    const rowHeightBefore = sharePx(root, 1, 933);

    const out = dock.drag(row.id, 1, [shell.fixed!, 700], 60, shell.fixed! + 700);
    const root2 = asSplit(dock.tree.value);
    const row2 = asSplit(root2.children[1]!);
    assert.equal((row2.children[0] as DockPane).fixed, shell.fixed! + 60, "the shell pane grew by N");
    assert.ok(Math.abs(sharePx(root2, 1, 933) - rowHeightBefore) < 1e-6, "the band's share of the column holds");
    assert.equal(out.collapsedPaneId, null);
  });
});

describe("graftSplit reaches a grown root's OWN local split", () => {
  it("replaces pane.grown wholesale by id", () => {
    const leafA = makePane(null);
    const leafB = makePane(null);
    const local = makeSplit("row", [leafA, leafB]);
    const shell: DockPane = {
      kind: "pane", id: "shell", tabs: [], active: 0, fixed: 200, edge: "bottom", grown: local,
    };
    const main = makePane(null);
    const tree = makeSplit("column", [main, shell]);
    const replacement = dragSplitDivider(local, 1, [400, 400], 50, 800).split;
    const out = asSplit(graftSplit(tree, replacement));
    const grown = (out.children[1] as DockPane).grown!;
    assert.equal(grown.id, local.id, "the local split keeps its id");
    assert.deepEqual(grown, replacement, "the replacement lands in place");
    assert.equal((out.children[0] as DockPane).fixed, null, "the rest of the tree is untouched");
  });

  it("a deeper split inside the grown tree still grafts (the pre-existing lane)", () => {
    const inner = makeSplit("row", [makePane(null), makePane(null)]);
    const local = makeSplit("column", [makePane(null), inner]);
    const shell: DockPane = {
      kind: "pane", id: "shell", tabs: [], active: 0, fixed: 200, edge: "bottom", grown: local,
    };
    const tree = makeSplit("column", [makePane(null), shell]);
    const replacement = asSplit(structuredClone(inner));
    replacement.sizes = [0.7, 0.3];
    const out = asSplit(graftSplit(tree, replacement));
    const grown = asSplit((out.children[1] as DockPane).grown!);
    assert.deepEqual((grown.children[1] as DockSplit).sizes, [0.7, 0.3]);
  });

  it("a pane-rooted tree grafts its own grown split", () => {
    const local = makeSplit("row", [makePane(null), makePane(null)]);
    const shell: DockPane = { kind: "pane", id: "shell", tabs: [], active: 0, fixed: 200, grown: local };
    const replacement = asSplit(structuredClone(local));
    replacement.sizes = [0.8, 0.2];
    const out = asPane(graftSplit(shell, replacement));
    assert.deepEqual(out.grown!.sizes, [0.8, 0.2]);
  });
});
