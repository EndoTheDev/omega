// omega webui: Defect 2 - same-pane split drops. A MAIN pane's own half-zone drop SPLITS
// that pane (the dragged tab seats in the fresh half, the remaining tabs stay - VS Code's
// editor-group edge drop); the center zone stays the self-refused fold. A PINNED SHELL is
// the other half of the law: it never splits, and its body halves stack the view as a row
// of the shell's one container (the one stacking method).
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import {
  dockDropToZone,
  findPane,
  allNodes,
  isPane,
  isSplit,
  makePane,
  makeSplit,
  paneCount,
  predictDockDrop,
  type DockDropPrediction,
  type DockNode,
  type DockPane,
  type DockSplit,
} from "../app/composables/dock.ts";
import type { DragZone } from "../app/composables/dockdnd.ts";

function paneOf(t: DockNode, id: string): DockPane {
  const p = findPane(t, id);
  assert.ok(p, `pane ${id} missing`);
  return p as DockPane;
}
function panes(t: DockNode): DockPane[] {
  return [...allNodes(t)].filter(isPane) as DockPane[];
}
function tabsOf(t: DockNode, id: string): string[] {
  return paneOf(t, id).tabs.map((x) => x.component);
}
function expectDrop(p: DockDropPrediction): { tree: DockNode; freshPaneId: string | null } {
  if ("refused" in p) throw new Error(`unexpected refusal: ${p.reason}`);
  return p;
}
function expectRefusal(p: DockDropPrediction): string {
  if (!("refused" in p)) throw new Error("unexpected success");
  return p.reason;
}

/** a two-pane main row: A hosts [files, chat] (the drag source pair), B files */
function row(): { root: DockSplit; a: DockPane; b: DockPane } {
  const a = makePane("files");
  a.tabs = [{ component: "files" }, { component: "chat" }];
  a.active = 1;
  const b = makePane("chat");
  return { root: makeSplit("row", [a, b]), a, b };
}

describe("same-pane split drops (card t_ae9ac5cf Defect 2)", () => {
  it("a main pane's own LEFT half: the pane splits, the dragged tab seats in the fresh half", () => {
    const { root, a } = row();
    const before = new Set(panes(root).map((p) => p.id));
    const pred = expectDrop(predictDockDrop(root, a.id, 1, a.id, "left"));
    assert.notEqual(pred.tree, root);
    assert.ok(pred.freshPaneId);
    const out = dockDropToZone(root, a.id, 1, a.id, "left");
    // the commit mints its own fresh id (insertPane mints) - find it by diff
    const fresh = panes(out).find((p) => !before.has(p.id))!;
    assert.ok(fresh, "the commit minted the fresh half");
    assert.deepEqual(tabsOf(out, fresh.id), ["chat"], "the dragged tab seats in the new half");
    assert.deepEqual(tabsOf(out, a.id), ["files"], "the remaining tabs stay in the original pane");
    const pair = out.children[0] as DockSplit;
    assert.ok(isSplit(pair) && (pair as DockSplit).direction === "row");
    assert.equal((pair as DockSplit).children[0].id, fresh.id, "left zone: the fresh half sits BEFORE");
  });

  it("a main pane's own BOTTOM half: stacked split, same seat law", () => {
    const { root, a } = row();
    const out = dockDropToZone(root, a.id, 0, a.id, "bottom");
    assert.notEqual(out, root, "the split happened");
    const pair = out.children[0] as DockSplit;
    assert.equal(pair.direction, "column");
    // zone "bottom" = side AFTER: the fresh half rides BELOW the survivor
    assert.deepEqual(tabsOf(out, (pair.children[1] as DockPane).id), ["files"], "the dragged tab seats in the fresh half");
    assert.deepEqual(tabsOf(out, a.id), ["chat"], "chat stays with the original pane");
  });

  it("same-pane CENTER: no split, the tree is untouched (the fold stays)", () => {
    const { root, a } = row();
    assert.strictEqual(dockDropToZone(root, a.id, 0, a.id, "center"), root);
    assert.match(expectRefusal(predictDockDrop(root, a.id, 0, a.id, "center")), /self-dock|never/);
  });

  it("the source pane never lingers empty: a single-tab same-pane split prunes the emptied launcher", () => {
    // A with ONLY the chat tab.
    const a = makePane("chat");
    const b = makePane("files");
    const root = makeSplit("row", [a, b]);
    const out = dockDropToZone(root, a.id, 0, a.id, "left");
    assert.equal(paneCount(out), 2, "the emptied source closed with its move");
    assert.deepEqual(tabsOf(out, panes(out)[0]!.id), ["chat"], "the tab survives in the seat it landed");
    assert.deepEqual(tabsOf(out, b.id), ["files"]);
  });

  // the laws this card must NOT break ---------------------------------

  it("EDGE SHELLS: a shell never splits - its body halves stack the view into ONE container", () => {
    const a = makePane("chat");
    const b = makePane("files", 240, "right");
    b.tabs = [{ component: "files" }, { component: "agents" }];
    const root = makeSplit("row", [a, b]);
    const panesBefore = paneCount(root);
    assert.strictEqual(dockDropToZone(root, b.id, 0, b.id, "left"), root);
    assert.equal(expectRefusal(predictDockDrop(root, b.id, 0, b.id, "left")), "a shell stacks its views - it never splits");
    assert.strictEqual(dockDropToZone(root, b.id, 0, b.id, "bottom"), root, "the host's own view never self-docks");
    const stacked = dockDropToZone(root, b.id, 1, b.id, "bottom");
    assert.notEqual(stacked, root);
    assert.equal(paneCount(stacked), panesBefore, "no pane was minted: the shell keeps ONE card");
    const B = paneOf(stacked, b.id);
    assert.equal(isSplit(B as unknown as DockNode), false, "the shell is still a pane, never a split tree");
    assert.deepEqual(B.tabs.map((t) => t.component), ["files"], "the active view hosts the container");
    assert.deepEqual(B.tabs[0]!.members?.map((m) => m.component), ["agents"], "the dragged view is the row under it");
  });

  it("zones self-drop law summary: every split zone seats somewhere, only center folds", () => {
    const zones: DragZone[] = ["left", "right", "top", "bottom"];
    for (const zone of zones) {
      const { root, a } = row();
      const pred = expectDrop(predictDockDrop(root, a.id, 1, a.id, zone));
      assert.ok(pred.freshPaneId, `${zone}: the fresh half exists`);
      assert.notEqual(pred.freshPaneId, a.id, `${zone}: the seat is a NEW pane`);
    }
  });
});