// omega webui: THE HEADER IS THE DRAG HANDLE (VS Code's Explorer shape). Endo: "unable to
// move them out of the stack into their own tab". A pointer drag on a member's row reorders
// it inside the stack; a release OUTSIDE the stack's bounds opens the view as its own tab
// (the existing unstackView). The context menu's unstack verb stays the non-drag door.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import {
  containerViews,
  deserializeLayout,
  findPane,
  makePane,
  makeSplit,
  reorderMembers,
  sectionKeyOf,
  serialize,
  type DockSplit,
  type DockPane,
} from "../app/composables/dock.ts";
import { memberDropSlot, rowDropTargetAt } from "../app/composables/stackmember.ts";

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
const section = read("webui", "app", "components", "DockSection.vue");
const pane = read("webui", "app", "components", "DockPane.vue");
const sheet = read("webui", "app", "assets", "css", "main.css");

describe("rowDropTargetAt: the pointer names a row and a side", () => {
  const rows = [
    { index: 0, top: 100, bottom: 200 },
    { index: 1, top: 200, bottom: 300 },
    { index: 2, top: 300, bottom: 400 },
  ];

  it("above a row's midpoint lands BEFORE it, below lands AFTER", () => {
    assert.deepEqual(rowDropTargetAt(rows, 2, 120), { over: 0, edge: "before" });
    assert.deepEqual(rowDropTargetAt(rows, 2, 190), { over: 0, edge: "after" });
    assert.deepEqual(rowDropTargetAt(rows, 0, 210), { over: 1, edge: "before" });
    assert.deepEqual(rowDropTargetAt(rows, 0, 380), { over: 2, edge: "after" });
  });

  it("the dragged row itself is never a landing", () => {
    // hovering straight over its own row reads the neighbour the pointer is nearest
    assert.deepEqual(rowDropTargetAt(rows, 1, 250), { over: 0, edge: "after" });
    assert.deepEqual(rowDropTargetAt(rows, 1, 350), { over: 2, edge: "after" });
  });

  it("a lone member has nowhere to land", () => {
    assert.equal(rowDropTargetAt([{ index: 0, top: 0, bottom: 100 }], 0, 50), null);
  });
});

describe("memberDropSlot: the index reorderMembers takes, after the lift", () => {
  it("maps a landing to the post-removal slot", () => {
    assert.equal(memberDropSlot(0, "before", 2), 0, "top of the stack");
    assert.equal(memberDropSlot(0, "after", 2), 1);
    assert.equal(memberDropSlot(2, "before", 0), 1, "a lift shifts every later row down one");
    assert.equal(memberDropSlot(2, "after", 0), 2, "the last slot");
    assert.equal(memberDropSlot(1, "before", 0), 0, "a drop on its own top edge is a no-op");
  });
});

describe("a reorder drag reorders the members and persists", () => {
  function stack(): { tree: DockSplit; pane: DockPane } {
    const host = makePane("files");
    host.tabs = [
      { component: "files", members: [{ component: "tools" }, { component: "git" }, { component: "skills" }] },
    ];
    return { tree: makeSplit("row", [host, makePane("chat")]), pane: host };
  }

  it("writes the new member order into the record", () => {
    const { tree, pane: host } = stack();
    const slot = memberDropSlot(2, "after", 0);
    const out = reorderMembers(tree, host.id, 0, 0, slot);
    assert.deepEqual(
      containerViews(findPane(out, host.id)!.tabs[0]!).map((v) => v.component),
      ["files", "git", "skills", "tools"],
      "the host keeps the first slot, the member moved below the last one",
    );
    const back = deserializeLayout(serialize(out))!;
    assert.deepEqual(
      containerViews(findPane(back.tree, host.id)!.tabs[0]!).map((v) => v.component),
      ["files", "git", "skills", "tools"],
      "the reload reproduces the reordered stack",
    );
  });

  it("carries the member weights across the reorder (they are keyed, not positional)", () => {
    const { tree, pane: host } = stack();
    const keyed = findPane(tree, host.id)!.tabs[0]!;
    keyed.sizes = {
      [sectionKeyOf({ component: "files" })]: 300,
      [sectionKeyOf({ component: "tools" })]: 120,
    };
    const out = reorderMembers(tree, host.id, 0, 0, 2);
    const back = deserializeLayout(serialize(out))!;
    assert.deepEqual(
      findPane(back.tree, host.id)!.tabs[0]!.sizes,
      keyed.sizes,
      "a keyed weight follows its view, never the row index",
    );
  });
});

describe("the wiring: the row is the handle", () => {
  it("the row arms a POINTER gesture, not an HTML5 drag", () => {
    assert.match(section, /@pointerdown="onRowPointerDown"/, "the row starts the gesture");
    assert.match(section, /capturePointer\(e\.pointerId\)/, "the row captures the pointer once the drag proves itself");
    assert.match(section, /addEventListener\("pointermove", onRowPointerMove\)/, "a live drag");
    assert.match(section, /DRAG_THRESHOLD/, "a threshold separates the drag from the click");
    assert.doesNotMatch(section, /@dragstart|\bROW_MIME\b|memberDrag/, "the HTML5 door is retired");
    assert.match(sheet, /\.dock-section-head\.draggable\s*\{[^}]*cursor:\s*grab/, "it reads as a handle");
  });

  it("a release OUT of the stack's bounds calls unstackView", () => {
    assert.match(
      section,
      /const outside = x < box\.left \|\| x > box\.right \|\| y < box\.top \|\| y > box\.bottom;/,
      "the bounds read is the stack's own box",
    );
    assert.match(
      section,
      /if \(state\.outside\) \{\s*api\.unstackView\(props\.paneId, props\.hostIndex, props\.memberIndex\);/,
      "the view opens as its own tab",
    );
    assert.match(
      section,
      /api\.reorderMembers\(props\.paneId, props\.hostIndex, props\.memberIndex, to\)/,
      "inside the bounds the row reorders",
    );
    assert.match(section, /endStackDrag\(\)/, "the gesture record clears on release");
  });

  it("the seats' own controls never start a drag", () => {
    assert.match(
      section,
      /\?\.closest\?\.\(\s*"\.dock-section-lead, \.dock-section-actions, input, textarea, select, a, \[contenteditable='true'\]",\s*\)/,
      "a search field, a menu and a link keep their pointer work",
    );
    assert.match(section, /let swallowClick = false;/, "the click after a drag must not toggle");
    assert.match(section, /if \(swallowClick\) \{\s*swallowClick = false;\s*return;/, "so the row swallows it");
  });

  it("the context menu keeps the unstack verb as the non-drag door", () => {
    assert.match(
      pane,
      /unstack: \(memberIndex: number\) =>\s*api\.unstackView\(props\.node\.id, index, memberIndex\)/,
    );
  });
});
