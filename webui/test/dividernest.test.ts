// omega webui: a divider drag resizes ONLY its two adjacent panes.
//
// The old body wrote the dragged split's two sizes and let a split child share the gain
// by ratio across its own children: Endo's omega recording has the chat's divider moving
// BOTH viewer dividers (the viewer group scaled as a whole, keeping its 50/50). The rule,
// read off the VS Code reference: the change lands on the adjacent group's child NEAREST
// the divider, every far leaf keeps its pixel width (so every far divider keeps its x),
// and a leaf already on its floor passes the overflow one pane further out.
//
// The payout is a function of the gesture's FROZEN baseline (leafPxOf at drag start) and
// the cumulative pointer delta, written whole on every event: a stroke that returns out of
// a push therefore gives the pushed pane its width back instead of leaving it floored.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import {
  makePane,
  makeSplit,
  dragSplitDivider,
  leafPxOf,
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

/** [chat, split[v1, split[v2, v3]]] at 1200px: three leaves on the dragged side, so the push
 *  has somewhere to walk and every leaf starts above its 128 floor. */
function chatThenDeepGroup(): DockSplit {
  return makeSplit("row", [
    makePane("chat"),
    makeSplit("row", [
      makePane("viewer"),
      makeSplit("row", [makePane("viewer"), makePane("viewer")]),
    ]),
  ]);
}
/** the deep layout's box: one divider at the root; the nested ones sit inside the children */
const DEEP_BOX = 1200 + DIVIDER;
const deepRounded = (tree: DockNode): number[] =>
  render(tree, DEEP_BOX).map((v) => Math.round(v));

/** the component's loop: frozen startPx + frozen start leaves, one call per move event. */
function feed(
  split: DockSplit,
  dividerIndex: number,
  startPx: number[],
  cumulatives: number[],
): DockSplit {
  const contentPx = startPx.reduce((a, p) => a + p, 0);
  const startLeaves = leafPxOf(split, contentPx);
  let node = split;
  for (const c of cumulatives) {
    node = dragSplitDivider(node, dividerIndex, startPx, c, contentPx, startLeaves)
      .split as DockSplit;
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

  it("a stroke back OUT of the push gives the pushed pane its px back", () => {
    const t = chatThenGroup();
    // +260 floors both viewers (740 / 128 / 128); the return stroke pays from the frozen
    // start leaves, so the near leaf stays floored and the pushed far leaf recovers.
    const out = feed(t, 1, [500, 500], [260, 140]);
    assert.deepEqual(rounded(out), [640, 128, 228], "the inverse stroke is the inverse layout");
    assert.deepEqual(
      rounded(feed(t, 1, [500, 500], [140])),
      rounded(out),
      "the same cumulative lands on the same frame however the pointer got there",
    );
    // all the way back: bit-identical fractions to the gesture start
    const back = feed(t, 1, [500, 500], [260, 140, 0]);
    assert.deepEqual(rounded(back), [500, 248, 248]);
    assert.deepEqual(back.sizes, t.sizes, "the record returns to the start exactly");
  });

  it("a sweep out and back never drifts from the single-event frame", () => {
    const t = chatThenGroup();
    const startPx = [500, 500];
    const path = [0, 5, 17, 43, 91, 140, 208, 260, 220, 160, 100, 40, 0];
    for (let k = 0; k < path.length; k++) {
      assert.deepEqual(
        px(feed(t, 1, startPx, path.slice(0, k + 1))),
        px(feed(t, 1, startPx, [path[k]!])),
        `cumulative ${path[k]} is the same frame on every path`,
      );
    }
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

  it("roles reversed, past the floor: the push walks out to v1 and back", () => {
    const t = groupThenChat();
    const out = feed(t, 1, [500, 500], [-200]);
    assert.deepEqual(rounded(out), [168, 128, 700], "v2 floors, v1 takes the 80 push");
    // the return stroke mirrors it: chat narrows, v2 stays floored, v1 gives back
    assert.deepEqual(rounded(feed(t, 1, [500, 500], [-260, -140])), [228, 128, 640]);
  });

  it("the vertical split gets the same rule (one implementation, both axes)", () => {
    const t = chatThenGroup("column");
    assert.deepEqual(rounded(t), [500, 248, 248]);
    const out = feed(t, 1, [500, 500], [50]);
    assert.deepEqual(rounded(out), [550, 198, 248], "drag DOWN: chat grows, v1 gives, v2 holds");
    const push = feed(t, 1, [500, 500], [200]);
    assert.deepEqual(rounded(push), [700, 128, 168]);
  });

  it("a side pane on the far side of the split holds its px (the offset slice)", () => {
    // [sidebar(fixed 240), chat, split[v1, v2]] at 1000px: the pair's leaves do not start
    // at index 0, so a payout sliced from 0 would drag the sidebar instead of the chat.
    const t = makeSplit("row", [
      makePane("sidebar", 240, "left"),
      makePane("chat"),
      makeSplit("row", [makePane("viewer"), makePane("viewer")]),
    ]);
    const box = CONTENT + 2 * DIVIDER; // two dividers at the root
    const at = (tree: DockNode): number[] => render(tree, box).map((v) => Math.round(v));
    assert.deepEqual(at(t), [240, 380, 188, 188], "the gesture-start measurement");
    // the chat floors at 320, so a -100 stroke pays 60 and stops
    const out = feed(t, 2, [240, 380, 380], [-100]);
    assert.deepEqual(at(out), [240, 320, 248, 188], "chat gives, the near viewer takes, v2 holds");
    assert.equal(at(out)[0], 240, "the sidebar keeps its px - its divider never moved");
    // the mirror: drag right until v1's floor, then v2 takes the overflow
    assert.deepEqual(at(feed(t, 2, [240, 380, 380], [100])), [240, 480, 128, 148]);
  });

  it("three levels deep: the push walks past the near leaf, one pane at a time", () => {
    const t = chatThenDeepGroup();
    assert.deepEqual(deepRounded(t), [600, 298, 147, 147], "the gesture-start measurement");
    // v1 gives 170 before its floor; at +180 the remaining 10 come from v2, v3 holds
    assert.deepEqual(deepRounded(feed(t, 1, [600, 600], [180])), [780, 128, 137, 147]);
    // +208 is the subtree's whole floor: the wall and the payout agree, so the boundary
    // reaches it instead of stalling on the way
    assert.deepEqual(deepRounded(feed(t, 1, [600, 600], [208])), [808, 128, 128, 128]);
    assert.deepEqual(deepRounded(feed(t, 1, [600, 600], [1000])), [808, 128, 128, 128]);
    // the return stroke recovers the near leaf first, the far leaves hold their px
    assert.deepEqual(deepRounded(feed(t, 1, [600, 600], [260, 120])), [720, 178, 147, 147]);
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
