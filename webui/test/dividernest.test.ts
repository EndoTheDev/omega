// omega webui: a divider drag resizes ONLY its two adjacent panes.
//
// The old body wrote the dragged split's two sizes and let a split child share the gain
// by ratio across its own children: Endo's omega recording has the chat's divider moving
// BOTH viewer dividers (the viewer group scaled as a whole, keeping its 50/50). The rule,
// read off the VS Code reference: the change lands on the adjacent group's child NEAREST
// the divider, every far leaf keeps its pixel width (so every far divider keeps its x),
// and a leaf already on its floor passes the overflow one pane further out.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import {
  makePane,
  makeSplit,
  dragSplitDivider,
  type DockNode,
  type DockSplit,
} from "../app/composables/dock.ts";

/** the dock divider's px along the flex axis (main.css .dock-divider). */
const DIVIDER = 4;
const CONTENT = 1000;
const BOX = CONTENT + DIVIDER; // one divider between the two top children

/** the render law (DockSplit.vue cellStyleFor) with the real divider px, leaves in order. */
function render(node: DockNode, boxPx: number, out: number[] = []): number[] {
  if (node.kind === "pane") {
    out.push(boxPx);
    return out;
  }
  const n = node.children.length;
  let fixedSum = 0;
  let flexSum = 0;
  node.children.forEach((c, k) => {
    if (c.kind === "pane" && c.fixed !== null) fixedSum += c.fixed;
    else flexSum += node.sizes[k] ?? 0;
  });
  const free = boxPx - (n - 1) * DIVIDER - fixedSum;
  node.children.forEach((c, k) => {
    if (c.kind === "pane" && c.fixed !== null) render(c, c.fixed, out);
    else render(c, free * ((node.sizes[k] ?? 0) / flexSum), out);
  });
  return out;
}

const px = (tree: DockNode): number[] => render(tree, BOX).map((v) => Math.round(v * 1000) / 1000);
const rounded = (tree: DockNode): number[] => render(tree, BOX).map((v) => Math.round(v));

/** [chat, split[v1, v2]] - the report's shape: the chat's divider fronts a viewer group. */
function chatThenGroup(direction: "row" | "column" = "row"): DockSplit {
  return makeSplit(direction, [
    makePane("chat"),
    makeSplit(direction, [makePane("viewer"), makePane("viewer")]),
  ]);
}

/** the same layout from the right: [split[v1, v2], chat]. */
function groupThenChat(): DockSplit {
  return makeSplit("row", [
    makeSplit("row", [makePane("viewer"), makePane("viewer")]),
    makePane("chat"),
  ]);
}

/** the component's loop: frozen startPx, one call per move event, the grafted split. */
function feed(
  split: DockSplit,
  dividerIndex: number,
  startPx: number[],
  cumulatives: number[],
): DockSplit {
  let node = split;
  for (const c of cumulatives) {
    node = dragSplitDivider(node, dividerIndex, startPx, c, CONTENT).split as DockSplit;
  }
  return node;
}

describe("a nested divider drag trades only its adjacent leaves", () => {
  it("the chat/viewer layout: the far viewer keeps its px, the far divider its x", () => {
    const t = chatThenGroup();
    assert.deepEqual(rounded(t), [500, 248, 248], "the gesture-start measurement");
    const out = feed(t, 1, [500, 500], [50]);
    assert.deepEqual(rounded(out), [550, 198, 248], "only chat and v1 trade the 50px");
    // the far divider sits at chat + divider + v1: the same x in both frames
    const farBefore = 500 + DIVIDER + 248;
    const farAfter = rounded(out)[0]! + DIVIDER + rounded(out)[1]!;
    assert.equal(farAfter, farBefore, "the far divider did not move");
  });

  it("past v1's floor the overflow pushes v2, by exactly the overflow", () => {
    const t = chatThenGroup();
    // 200 to the right: v1 can only give 248 - 128 = 120, so 80 lands on v2
    const out = feed(t, 1, [500, 500], [200]);
    assert.deepEqual(rounded(out), [700, 128, 168], "v1 floors at 128, v2 takes the 80");
    const before = px(t);
    const after = px(out);
    assert.equal(128, Math.round(after[1]!), "a leaf is never rendered below its floor");
    assert.ok(
      Math.abs(before[2]! - after[2]! - (200 - (before[1]! - after[1]!))) < 1e-6,
      "v2 shrinks by exactly the overflow",
    );
  });

  it("roles reversed: dragging from the right leaves the far viewer's px alone too", () => {
    const t = groupThenChat();
    assert.deepEqual(rounded(t), [248, 248, 500]);
    // drag LEFT 50: the group's NEAR leaf (v2) gives, v1 holds
    const out = feed(t, 1, [500, 500], [-50]);
    assert.deepEqual(rounded(out), [248, 198, 550], "only v2 and chat trade the 50px");
    const farBefore = 248;
    const farAfter = rounded(out)[0]!;
    assert.equal(farAfter, farBefore, "v1 (and the group's own divider) never move");
  });

  it("roles reversed, past the floor: the push walks out to v1", () => {
    const t = groupThenChat();
    const out = feed(t, 1, [500, 500], [-200]);
    assert.deepEqual(rounded(out), [168, 128, 700], "v2 floors, v1 takes the 80 push");
  });

  it("the vertical split gets the same rule (one implementation, both axes)", () => {
    const t = chatThenGroup("column");
    assert.deepEqual(rounded(t), [500, 248, 248]);
    const out = feed(t, 1, [500, 500], [50]);
    assert.deepEqual(rounded(out), [550, 198, 248], "drag DOWN: chat grows, v1 gives, v2 holds");
    const push = feed(t, 1, [500, 500], [200]);
    assert.deepEqual(rounded(push), [700, 128, 168]);
  });

  it("multi-event loop: every event lands on the frozen baseline (no compounding)", () => {
    const t = chatThenGroup();
    const stepped = feed(t, 1, [500, 500], [10, 30, 50, 50]);
    const single = feed(t, 1, [500, 500], [50]);
    assert.deepEqual(px(stepped), px(single));
    assert.deepEqual(rounded(stepped), [550, 198, 248]);
  });

  it("a drag back to the start restores the gesture-start px exactly", () => {
    const t = chatThenGroup();
    const out = feed(t, 1, [500, 500], [120, -40, 0]);
    assert.deepEqual(rounded(out), [500, 248, 248]);
  });
});
