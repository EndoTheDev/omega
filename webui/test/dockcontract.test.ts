// omega webui: leaf-contract characterization (v0.14.4 milestone 2). Pins TODAY'S
// divider-drag outcomes that the contract port touches - the FIXED absorbing neighbor
// (128 floor, not the chat's 320), the BOTH-FLEXIBLE fraction shift, and the contract
// factories/resolver. The port's law: defaults reproduce today exactly - a pane ships
// no contract until v:3 serializes one, so these must stay green through every port
// step.

import { describe, it } from "node:test";
import assert from "node:assert/strict";
import {
  dragSplitDivider,
  makePane,
  makeSplit,
  edgeShellContract,
  chatPaneContract,
  bottomShellContract,
  contractFloorOf,
  containerViews,
  deserializeLayout,
  findPane,
  serialize,
  setSectionCollapsed,
  MIN_PANE_PX,
  CHAT_FLOOR_PX,
  type DockPane,
  type DockSplit,
} from "../app/composables/dock.ts";

const asPane = (n: unknown) => n as DockPane;
const asSplit = (n: unknown) => n as DockSplit;

describe("dragSplitDivider characterization: the fixed absorbing neighbor", () => {
  // a row of TWO fixed panes.
  const twoFixed = () => makeSplit("row", [makePane("sidebar", 240), makePane("files", 300)]);

  it("left fixed over a fixed neighbor: the cap reads the neighbor's 128 floor", () => {
    const out = dragSplitDivider(twoFixed(), 1, [240, 300], 200, 540);
    assert.equal(asPane(out.split.children[0]).fixed, 412, "clamped at room - 128");
  });

  it("left fixed over a fixed neighbor: the drag floor and close intent stand", () => {
    const onFloor = dragSplitDivider(twoFixed(), 1, [240, 300], -112, 540);
    assert.equal(asPane(onFloor.split.children[0]).fixed, MIN_PANE_PX);
    const past = dragSplitDivider(twoFixed(), 1, [240, 300], -113, 540);
    assert.equal(past.collapsedPaneId, asPane(past.split.children[0]).id);
  });

  it("snap ladder still applies above a fixed neighbor (320 rung)", () => {
    const out = dragSplitDivider(twoFixed(), 1, [240, 300], 80, 540);
    assert.equal(asPane(out.split.children[0]).fixed, 320);
  });
});

describe("dragSplitDivider characterization: both panes flexible", () => {
  const flex = () => makeSplit("row", [makePane("chat"), makePane("files")]);
  const CONTENT = 1000;

  it("the drag shifts FRACTIONS against the content box, no fixed appears", () => {
    const out = dragSplitDivider(flex(), 1, [500, 500], 100, CONTENT);
    assert.deepEqual(asSplit(out.split).sizes.map((s) => Math.round(s * 100)), [60, 40]);
    assert.equal(asPane(asSplit(out.split).children[0]).fixed, null);
    assert.equal(out.collapsedPaneId, null);
  });

  it("the drag walls at the SIBLING's honest floor (t_8bcbe72e symmetry + t_ae9ac5cf per-component floors)", () => {
    // huge right drag: finalLeft clamps at pxHi = room - contractFloorOf(files)
    // - the files pane's honest floor is 128 now (a tool-only pane never
    // counted the chat wall), so the chat absorbs to 872
    const out = dragSplitDivider(flex(), 1, [500, 500], 900, CONTENT);
    assert.deepEqual(asSplit(out.split).sizes.map((s) => Math.round(s * 100)), [87, 13]);
    // huge left drag: finalLeft clamps at pxLo = contractFloorOf(chat) = 320 - a CHAT
    // pane still walls at 320, never 128
    const back = dragSplitDivider(flex(), 1, [500, 500], -900, CONTENT);
    assert.deepEqual(asSplit(back.split).sizes.map((s) => Math.round(s * 100)), [32, 68]);
  });

  it("the +320 attractor snaps a flexible drag like a fixed one", () => {
    // 500 + 130 = 630 -> inside 640's zone (625.655) -> snaps to 640
    const out = dragSplitDivider(flex(), 1, [500, 500], 130, CONTENT);
    assert.deepEqual(asSplit(out.split).sizes.map((s) => Math.round(s * 100)), [64, 36]);
  });
});

describe("leaf contracts: factories resolve today's constants (ruling 7)", () => {
  it("edgeShell: min 128, preferred 320, leading anchor, no ceiling", () => {
    assert.deepEqual(edgeShellContract(), {
      minPx: 128, maxPx: null, maxFrac: null, preferred: 320, anchor: "leading",
    });
  });

  it("chat pane: the 320 wall, flexible otherwise", () => {
    assert.deepEqual(chatPaneContract(), {
      minPx: 320, maxPx: null, maxFrac: null, preferred: 0, anchor: "leading",
    });
  });

  it("bottom shell: min 128, preferred 200, no ceiling, bottom anchor", () => {
    assert.deepEqual(bottomShellContract(), {
      minPx: 128, maxPx: null, maxFrac: null, preferred: 200, anchor: "bottom",
    });
  });

  it("contractFloorOf: fixed -> the shared 128 floor; flexible -> the 320 wall", () => {
    const fixed = makePane("sidebar", 240);
    const flex = makePane("chat");
    const split = makeSplit("row", [fixed, flex]);
    assert.equal(contractFloorOf(fixed), MIN_PANE_PX);
    assert.equal(contractFloorOf(flex), CHAT_FLOOR_PX);
    assert.equal(contractFloorOf(split), CHAT_FLOOR_PX, "a nested split absorbs like a flexible pane");
    assert.equal(contractFloorOf(makeSplit("row", [])), CHAT_FLOOR_PX);
  });

  it("contractFloorOf: a pane carrying a contract reads ITS floor", () => {
    const stiff = { ...makePane("files"), contract: chatPaneContract() };
    assert.equal(contractFloorOf(stiff), CHAT_FLOOR_PX);
    const stiffFixed = { ...makePane("sidebar", 240), contract: edgeShellContract() };
    assert.equal(contractFloorOf(stiffFixed), MIN_PANE_PX, "fixed identity owns the drag floor");
  });

  it("contractFloorOf: the drag caps read it - a 640-floor pane really walls at 640", () => {
    // chat flexible with a hand-raised contract floor 640.
    const chat = { ...makePane("chat"), contract: { ...chatPaneContract(), minPx: 640 } };
    const sidebar = makePane("sidebar", 240);
    const split = makeSplit("row", [sidebar, chat]);
    const out = dragSplitDivider(split, 1, [240, 760], 900, 1000);
    assert.equal(asPane(out.split.children[0]).fixed, 360, "cap partitions by the contract floor");
    const snap = dragSplitDivider(split, 1, [240, 760], 120, 1000);
    assert.equal(asPane(snap.split.children[0]).fixed, 360, "req 360 == cap");
  });

  it("MIN_PANE_PX/CHAT_FLOOR_PX keep their values (the defaults cite them)", () => {
    assert.equal(MIN_PANE_PX, 128);
    assert.equal(CHAT_FLOOR_PX, 320);
  });
});

describe("the record carries a group (an additive field, no migration)", () => {
  /** the canonical record: a files host holding two views, beside the chat */
  function grouped(): { tree: DockSplit; host: DockPane } {
    const host = makePane("files", 240, "right");
    host.tabs = [
      { component: "files", members: [{ component: "tools" }, { component: "git" }] },
      { component: "skills" },
    ];
    return { tree: makeSplit("row", [host, makePane("chat")]), host };
  }

  it("round-trips a two-member group", () => {
    const { tree, host } = grouped();
    const rec = serialize(tree);
    assert.match(rec, /"members":\[\{"component":"tools"\},\{"component":"git"\}\]/, "the group rides the record");
    const back = deserializeLayout(rec);
    assert.ok(back, "the record validates");
    const hostBack = findPane(back!.tree, host.id)!.tabs[0]!;
    assert.deepEqual(
      containerViews(hostBack).map((v) => v.component),
      ["files", "tools", "git"],
      "the host first, the members in section order",
    );
    assert.deepEqual(findPane(back!.tree, host.id)!.tabs[1], { component: "skills" }, "the plain tab is untouched");
  });

  it("a record without the field loads as today (one-view containers)", () => {
    const before = JSON.stringify({
      v: 4,
      tree: {
        kind: "split",
        id: "n1",
        direction: "row",
        children: [
          { kind: "pane", id: "n2", tabs: [{ component: "files" }], active: 0, fixed: 240, edge: "right" },
          { kind: "pane", id: "n3", tabs: [{ component: "chat" }], active: 0, fixed: null },
        ],
        px: [240, 760],
      },
      closedEdges: [],
    });
    const back = deserializeLayout(before);
    assert.ok(back, "a pre-grouping record still loads");
    const pane = findPane(back!.tree, "n2")!;
    assert.equal(pane.tabs[0]!.members, undefined, "no member list is invented");
    assert.equal(containerViews(pane.tabs[0]!).length, 1, "the merged one-view shape, as today");
    assert.doesNotMatch(serialize(back!.tree), /"members"/, "the re-write adds no field");
  });

  it("carries the collapsed sections beside the group, and a fieldless record adds none", () => {
    const { tree, host } = grouped();
    const key = "tools\u0000";
    const withClosed = setSectionCollapsed(tree, host.id, 0, key, true);
    const rec = serialize(withClosed);
    assert.match(rec, /"collapsed":\["tools\\u0000"\]/, "the closed set rides the record beside the members");
    const back = deserializeLayout(rec);
    assert.ok(back, "the record validates");
    assert.deepEqual(findPane(back!.tree, host.id)!.tabs[0]!.collapsed, [key]);
    const plain = deserializeLayout(serialize(tree))!;
    assert.equal(findPane(plain.tree, host.id)!.tabs[0]!.collapsed, undefined, "an open container has no set");
    assert.doesNotMatch(serialize(plain.tree), /"collapsed"/, "the re-write invents no field");
  });

  it("a stale member degrades to the one-view default seat, never a broken pane", () => {
    const stale = JSON.stringify({
      v: 4,
      tree: {
        kind: "pane",
        id: "n2",
        tabs: [
          { component: "files", members: [{ component: "retiredtool" }, { component: "tools" }] },
          { component: "skills" },
        ],
        active: 0,
        fixed: null,
      },
      closedEdges: [],
    });
    const back = deserializeLayout(stale);
    assert.ok(back, "the record still loads: grouping is per-user state, not the layout's truth");
    const pane = findPane(back!.tree, "n2")!;
    assert.deepEqual(pane.tabs.map((t) => t.component), ["files", "skills"], "the HOST tab and its sibling survive");
    assert.deepEqual(
      containerViews(pane.tabs[0]!).map((v) => v.component),
      ["files", "tools"],
      "the dead row dropped, the live one stayed",
    );
  });
});