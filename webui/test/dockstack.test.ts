// omega webui: THE STACK - a view dropped ON another view's tab moves INTO that container,
// where the members render as stacked collapsible sections. One law, both sidebars: the drop
// read is pure, the container model is location-generic, and the undo ring covers the join.
//
// Render-free: the section law is the pure model (containerViews.length) and the pane that
// renders it is pinned on its source, the same contract style docktabs.test.ts uses for the
// strip's wiring.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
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
  moveTab,
  moveViewInto,
  reorderMembers,
  serialize,
  type DockNode,
  type DockPane,
  type DockSplit,
} from "../app/composables/dock.ts";
import { JOIN_BAND, tabDropTarget } from "../app/composables/dockdnd.ts";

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

const panes = (t: DockNode): DockPane[] => [...allNodes(t)].filter(isPane);
const comps = (p: DockPane) => p.tabs.map((t) => t.component);

/** a main pane holding files + tools beside the chat: the canonical two-container strip. */
function strip(): { root: DockSplit; pane: DockPane; chat: DockPane } {
  const pane = makePane("files");
  pane.tabs = [{ component: "files" }, { component: "tools" }];
  const chat = makePane("chat");
  return { root: makeSplit("row", [pane, chat]), pane, chat };
}

describe("the drop read: a join names a chip, a caret names a gap", () => {
  const chips = [
    { index: 0, left: 0, width: 100 },
    { index: 1, left: 100, width: 100 },
  ];

  it("the middle band of a chip joins that container", () => {
    assert.deepEqual(tabDropTarget(chips, 50), { join: 0, caret: null });
    assert.deepEqual(tabDropTarget(chips, 150), { join: 1, caret: null });
    // the band's exact edges still join (60% of the chip, centred)
    const edge = 100 * (1 - JOIN_BAND) / 2;
    assert.deepEqual(tabDropTarget(chips, edge), { join: 0, caret: null });
    assert.deepEqual(tabDropTarget(chips, 100 - edge), { join: 0, caret: null });
  });

  it("a chip's edge and the gap between chips are insertion points", () => {
    assert.deepEqual(tabDropTarget(chips, 5), { join: null, caret: 0 });
    assert.deepEqual(tabDropTarget(chips, 99), { join: null, caret: 1 });
    assert.deepEqual(tabDropTarget(chips, 101), { join: null, caret: 1 });
    assert.deepEqual(tabDropTarget(chips, 199), { join: null, caret: 2 });
    assert.deepEqual(tabDropTarget(chips, 600), { join: null, caret: 2 }, "past the strip appends");
    assert.deepEqual(tabDropTarget(chips, -40), { join: null, caret: 0 }, "before the strip prepends");
  });

  it("an empty strip is always a caret", () => {
    assert.deepEqual(tabDropTarget([], 10), { join: null, caret: 0 });
  });

  it("the read refuses a multi-instance HOST: its chip falls to the caret", () => {
    const paneSrc = read("webui", "app", "components", "DockPane.vue");
    assert.match(
      paneSrc,
      /const host = props\.node\.tabs\[target\.join\];\s*\n\s*if \(host && dockableOf\(host\.component\)\.policy === "multi"\) return \{ join: null, caret: target\.join \};/,
      "a multi-instance host chip never shows the join band",
    );
  });

  it("hidden chips keep the pane's index, so a caret still addresses the right tab", () => {
    // chip 1 is hidden (not rendered): the rendered pair is 0 and 2
    const gapped = [
      { index: 0, left: 0, width: 100 },
      { index: 2, left: 100, width: 100 },
    ];
    assert.deepEqual(tabDropTarget(gapped, 150), { join: 2, caret: null });
    assert.deepEqual(tabDropTarget(gapped, 199), { join: null, caret: 3 });
  });
});

describe("moveViewInto: drop-ON a tab moves the view into that container", () => {
  it("the view leaves the strip and becomes the target container's member", () => {
    const { root: tree, pane } = strip();
    const out = moveViewInto(tree, pane.id, 1, pane.id, 0);
    assert.notEqual(out, tree, "a real mutation");
    const p = findPane(out, pane.id)!;
    assert.deepEqual(comps(p), ["files"], "the moved view left the strip");
    assert.deepEqual(
      containerViews(p.tabs[0]!).map((v) => v.component),
      ["files", "tools"],
      "host first, the arriving view under it",
    );
    assert.equal(p.tabs[0]!.members?.length, 1, "one member under the host");
    // the source tree is untouched (pure op)
    assert.deepEqual(comps(findPane(tree, pane.id)!), ["files", "tools"]);
    assert.equal(findPane(tree, pane.id)!.tabs[0]!.members, undefined);
  });

  it("a join from the LEFT of the host lands on the same container", () => {
    const { root: tree, pane } = strip();
    const out = moveViewInto(tree, pane.id, 0, pane.id, 1);
    const p = findPane(out, pane.id)!;
    assert.deepEqual(comps(p), ["tools"], "the host keeps the seat it held");
    assert.deepEqual(
      containerViews(p.tabs[0]!).map((v) => v.component),
      ["tools", "files"],
      "host first, whatever the drop order",
    );
  });

  it("a cross-pane join moves the view into the other pane's container", () => {
    const files = makePane("files");
    const git = makePane("skills");
    const chat = makePane("chat");
    const tree = makeSplit("row", [files, git, chat]);
    const out = moveViewInto(tree, files.id, 0, git.id, 0);
    assert.deepEqual(comps(findPane(out, git.id)!), ["skills"]);
    assert.deepEqual(
      containerViews(findPane(out, git.id)!.tabs[0]!).map((v) => v.component),
      ["skills", "files"],
    );
    assert.ok(!findPane(out, files.id), "the emptied source pane merged away");
  });

  it("the LOCKED sessions tab never joins: its bar is its identity", () => {
    const left = makePane("sidebar", 240, "left");
    left.tabs = [{ component: "sidebar" }, { component: "cron" }];
    const tree = makeSplit("row", [left, makePane("chat")]);
    assert.equal(moveViewInto(tree, left.id, 0, left.id, 1), tree, "sessions never hands its band away");
  });

  it("the seat law gates the landing exactly like a plain move", () => {
    const chat = makePane("chat");
    const left = makePane("cron", 240, "left");
    left.tabs = [{ component: "cron" }, { component: "agents" }];
    const tree = makeSplit("row", [chat, left]);
    assert.equal(moveViewInto(tree, chat.id, 0, left.id, 0), tree, "chat never sits in a sidebar");
  });

  it("a multi-instance view never joins: a chat and a viewed file keep their own seats", () => {
    const a = makePane("chat");
    a.tabs = [{ component: "chat", key: "c1" }, { component: "chat", key: "c2" }];
    const tree = makeSplit("row", [a, makePane("files")]);
    assert.equal(moveViewInto(tree, a.id, 1, a.id, 0), tree, "chat is an instance, not a view");
    const v = makePane("viewer");
    v.tabs = [{ component: "viewer", viewer: { kind: "file", name: "a.ts" } }, { component: "viewer", viewer: { kind: "file", name: "b.ts" } }];
    const vtree = makeSplit("row", [v, makePane("files")]);
    assert.equal(moveViewInto(vtree, v.id, 1, v.id, 0), vtree, "a viewed file is an instance too");
    // the HOST side refuses alike: a multi-instance instance never becomes a container
    const files = makePane("files");
    const chatHost = makePane("chat");
    const hostTree = makeSplit("row", [files, chatHost]);
    assert.equal(
      moveViewInto(hostTree, files.id, 0, chatHost.id, 0),
      hostTree,
      "a multi-instance HOST takes no members",
    );
  });

  it("a same-tab drop and a vanished pane are no-ops", () => {
    const { root: tree, pane } = strip();
    assert.equal(moveViewInto(tree, pane.id, 0, pane.id, 0), tree);
    assert.equal(moveViewInto(tree, "n999", 0, pane.id, 0), tree);
    assert.equal(moveViewInto(tree, pane.id, 7, pane.id, 0), tree);
  });

  it("a container that joins another brings its own members along, flattened", () => {
    const host = makePane("files");
    host.tabs = [{ component: "files", members: [{ component: "tools" }] }, { component: "git" }];
    const tree = makeSplit("row", [host, makePane("chat")]);
    const out = moveViewInto(tree, host.id, 1, host.id, 0);
    const one = findPane(out, host.id)!.tabs[0]!;
    assert.deepEqual(
      containerViews(one).map((v) => v.component),
      ["files", "tools", "git"],
      "the arriving container's member travels with it",
    );
    assert.equal(one.members!.every((m) => m.members === undefined), true, "one level, never nested");
  });
});

describe("drop-BETWEEN stays the reorder (the two gestures never blur)", () => {
  it("moveTab reorders the strip and mints no container", () => {
    const { root: tree, pane } = strip();
    const out = moveTab(tree, pane.id, 1, pane.id, 0);
    const p = findPane(out, pane.id)!;
    assert.deepEqual(comps(p), ["tools", "files"], "the strip order followed the caret");
    assert.equal(p.tabs.every((t) => t.members === undefined), true, "no view moved INTO a container");
  });
});

describe("the render law: sections for many, the merged band for one", () => {
  it("a 2-member container reads as two sections", () => {
    const { root: tree, pane } = strip();
    const out = moveViewInto(tree, pane.id, 1, pane.id, 0);
    const host = findPane(out, pane.id)!.tabs[0]!;
    const sections = containerViews(host);
    assert.equal(sections.length, 2, "host + one member");
    assert.deepEqual(sections.map((s) => s.component), ["files", "tools"]);
    assert.ok(sections.length > 1, "more than one view is what renders a header per section");
  });

  it("a 1-member container hides the header (the band title is the view's title)", () => {
    const { pane } = strip();
    const lone = pane.tabs[0]!;
    assert.deepEqual(containerViews(lone).map((v) => v.component), ["files"]);
    assert.equal(
      containerViews(lone).length > 1,
      false,
      "one view: no section header, the band title IS the title",
    );
  });

  it("DockPane renders the stack only for a multi-view container, one section per view", () => {
    const paneSrc = read("webui", "app", "components", "DockPane.vue");
    assert.match(
      paneSrc,
      /const stackViews = computed\(\(\) =>\s*\(activeTab\.value \? containerViews\(activeTab\.value\) : \[\]\)\.filter\(\(v\) => !tabHidden\(v\)\),\s*\);/,
      "the section list is the container's views, hidden ones dropped",
    );
    assert.match(paneSrc, /v-if="stackViews\.length > 1"/, "a one-view container keeps the plain outlet");
    assert.match(
      paneSrc,
      /<DockSection[\s\S]*?v-for="\(view, i\) in stackViews"/,
      "one section per member",
    );
    assert.match(paneSrc, /:name="sectionOutlet\(view\)"/, "each section hosts its own outlet");
    assert.match(
      paneSrc,
      /return "pane-" \+ view\.component as `pane-\$\{DockComponentName\}`;/,
      "the outlet name follows the section's own view",
    );
    const section = read("webui", "app", "components", "DockSection.vue");
    assert.match(section, /class="dock-section-head"/, "the header is the collapse control");
    assert.match(section, /:aria-expanded="expanded"/, "the header reports its state");
    assert.match(section, /@click="toggle"/, "the header toggles the section");
    assert.match(section, /v-if="expanded" class="dock-section-body"/, "a collapsed section keeps its header only");
  });

  it("the host keeps its identity: no badge and no named group on the container tab", () => {
    const paneSrc = read("webui", "app", "components", "DockPane.vue");
    assert.doesNotMatch(paneSrc, /dock-group|stack-count|members\.length.*badge/i);
  });
});

describe("reorderMembers: the stack reorders inside its own pane", () => {
  it("moves a member row and keeps the host first", () => {
    const host = makePane("files");
    host.tabs = [
      { component: "files", members: [{ component: "tools" }, { component: "skills" }, { component: "git" }] },
    ];
    const tree = makeSplit("row", [host, makePane("chat")]);
    const out = reorderMembers(tree, host.id, 0, 2, 0);
    assert.deepEqual(
      containerViews(findPane(out, host.id)!.tabs[0]!).map((v) => v.component),
      ["files", "git", "tools", "skills"],
    );
    assert.equal(reorderMembers(tree, host.id, 0, 0, 0), tree, "a no-move is a no-op");
    assert.equal(reorderMembers(tree, host.id, 0, 9, 0), tree, "an out-of-range row is a no-op");
  });
});

describe("the record: the stack round-trips (a reload cannot lose the grouping)", () => {
  it("serialize carries the members and the loader reads them back", () => {
    const host = makePane("files");
    host.tabs = [{ component: "files", members: [{ component: "tools" }] }, { component: "git" }];
    const tree = makeSplit("row", [host, makePane("chat")]);
    const rec = serialize(tree);
    assert.match(rec, /"members":\[\{"component":"tools"\}\]/, "the member rides the record");
    const back = deserializeLayout(rec);
    assert.ok(back, "the record validates");
    const readBack = findPane(back!.tree, host.id)!.tabs[0]!;
    assert.deepEqual(
      containerViews(readBack).map((v) => v.component),
      ["files", "tools"],
    );
  });

  it("a store round-trip after a join is not refused (the repair law keeps the write)", async () => {
    const store = new MemoryStorage();
    const dock = createDock(store as unknown as Storage);
    const right = findEdgePane(dock.tree.value, "inspector")!;
    dock.moveViewInto(right.id, 1, right.id, 0);
    await Promise.resolve();
    const raw = store.getItem("omega.dock-layout");
    assert.ok(raw, "the layout persisted");
    const back = deserializeLayout(raw);
    const host = findPane(back!.tree, right.id)!.tabs[0]!;
    assert.equal(containerViews(host).length, 2, "the grouping survived the write");
  });
});
