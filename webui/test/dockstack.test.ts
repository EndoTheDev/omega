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
  parkGatedTabs,
  reorderMembers,
  seatHomePane,
  sectionKeyOf,
  serialize,
  setSectionCollapsed,
  treeShapesMatch,
  unstackView,
  type DockNode,
  type DockPane,
  type DockSplit,
} from "../app/composables/dock.ts";
import { JOIN_BAND, tabDropTarget } from "../app/composables/dockdnd.ts";
import { dockTabMenuItems, hiddenTabMenuItems } from "../app/composables/dockables.ts";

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
    assert.match(section, /<button\s+type="button"\s+class="dock-section-head"/, "the header is a REAL button (Enter/Space toggle natively)");
    assert.match(section, /:aria-label="title"/, "the view's title is the header's accessible name");
    assert.match(section, /@click="toggle"/, "the header toggles the section");
    assert.match(section, /@keydown="onKeydown"/, "the header joins the arrow-key group");
    assert.match(
      section,
      /querySelectorAll<HTMLElement>\("\.dock-section-head"\)/,
      "the arrows walk the header group",
    );
    assert.match(section, /v-if="expanded"[\s\S]{0,120}?class="dock-section-body"/, "a collapsed section keeps its header only (the body unmounts, so it leaves the tab order)");
    assert.match(section, /role="region"[\s\S]{0,80}?:aria-labelledby="headId"/, "the body is the header's region");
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

describe("unstack: the view returns to its seat-map home (Q11)", () => {
  /** the right shell: files hosting two members, beside the chat */
  function groupedIn(): { tree: DockSplit; right: DockPane } {
    const right = makePane("files", 240, "right");
    right.tabs = [{ component: "files", members: [{ component: "tools" }, { component: "git" }] }];
    return { tree: makeSplit("row", [right, makePane("chat")]), right };
  }

  it("the member becomes a strip tab of its home pane, focused", () => {
    const { tree, right } = groupedIn();
    const out = unstackView(tree, right.id, 0, 0);
    assert.notEqual(out, tree, "a real mutation");
    const pane = findPane(out, right.id)!;
    assert.deepEqual(comps(pane), ["files", "tools"], "the view left the group for the strip");
    assert.deepEqual(pane.tabs[0]!.members?.map((m) => m.component), ["git"], "the other member stayed");
    assert.equal(pane.active, 1, "the returning view is focused");
    assert.deepEqual(comps(findPane(tree, right.id)!), ["files"], "the source tree is untouched (pure op)");
  });

  it("the last member leaving retires the member list, never the host", () => {
    const right = makePane("files", 240, "right");
    right.tabs = [{ component: "files", members: [{ component: "tools" }] }];
    const tree = makeSplit("row", [right, makePane("chat")]);
    const out = unstackView(tree, right.id, 0, 0);
    const pane = findPane(out, right.id)!;
    assert.equal(pane.tabs[0]!.members, undefined, "one view is the merged shape again");
    assert.deepEqual(comps(pane), ["files", "tools"]);
  });

  it("a view of another class goes to ITS home, not the host's pane", () => {
    const left = makePane("sidebar", 240, "left");
    left.tabs = [{ component: "sidebar" }];
    const right = makePane("files", 240, "right");
    right.tabs = [{ component: "files", members: [{ component: "cron" }] }];
    const tree = makeSplit("row", [left, right, makePane("chat")]);
    const out = unstackView(tree, right.id, 0, 0);
    assert.deepEqual(comps(findPane(out, left.id)!), ["sidebar", "cron"], "cron calls the left shell home");
    assert.deepEqual(comps(findPane(out, right.id)!), ["files"], "the host keeps its chair");
  });

  it("a closed home shell falls to the first zone the class may occupy", () => {
    // no right shell at all: secondary-sidebar may visit left first
    const left = makePane("sidebar", 240, "left");
    left.tabs = [{ component: "sidebar" }];
    const main = makePane(null);
    main.tabs = [{ component: "settings", members: [{ component: "tools" }] }];
    const tree = makeSplit("row", [left, main]);
    assert.equal(seatHomePane(tree, "tools")?.id, left.id, "the fallback is the left shell");
    const out = unstackView(tree, main.id, 0, 0);
    assert.deepEqual(comps(findPane(out, left.id)!), ["sidebar", "tools"]);
  });

  it("a view already seated elsewhere is not duplicated", () => {
    const left = makePane("sidebar", 240, "left");
    left.tabs = [{ component: "sidebar" }, { component: "tools" }];
    const right = makePane("files", 240, "right");
    right.tabs = [{ component: "files", members: [{ component: "tools" }] }];
    const tree = makeSplit("row", [left, right]);
    const out = unstackView(tree, right.id, 0, 0);
    assert.deepEqual(comps(findPane(out, right.id)!), ["files"], "the stale row retired");
    assert.equal(comps(findPane(out, left.id)!).filter((c) => c === "tools").length, 1, "one tools, one seat");
  });

  it("no legal seat keeps the grouping, and a vanished row is a no-op", () => {
    // only the main pane renders: a bottom view has nowhere legal to go
    const main = makePane(null);
    main.tabs = [{ component: "settings", members: [{ component: "terminal" }] }];
    assert.equal(unstackView(main, main.id, 0, 0), main, "nothing is lost when no home is open");
    const { tree, right } = groupedIn();
    assert.equal(unstackView(tree, right.id, 0, 9), tree, "a member index past the list");
    assert.equal(unstackView(tree, "n999", 0, 0), tree, "a vanished pane");
  });
});

describe("the unstack through the store: persisted, and undoable", () => {
  it("writes the home seat into the record and the undo ring restores the group", async () => {
    const store = new MemoryStorage();
    const dock = createDock(store as unknown as Storage);
    const right = findEdgePane(dock.tree.value, "inspector")!;
    dock.moveViewInto(right.id, 1, right.id, 0); // the second chip joins the first
    await Promise.resolve();
    const member = findPane(dock.tree.value, right.id)!.tabs[0]!.members![0]!;
    // a hide flag from the view's old chip must not land it invisible
    dock.setTabHidden(member.component, true);
    dock.unstackView(right.id, 0, 0);
    await Promise.resolve();
    const pane = findPane(dock.tree.value, right.id)!;
    assert.equal(pane.tabs[0]!.members, undefined, "the group is undone");
    assert.ok(pane.tabs.some((t) => t.component === member.component), "the view holds a strip seat");
    assert.equal(dock.hiddenTabs.value.includes(member.component), false, "the returning view is visible");
    const raw = store.getItem("omega.dock-layout");
    assert.ok(raw);
    const back = deserializeLayout(raw);
    assert.equal(
      containerViews(findPane(back!.tree, right.id)!.tabs[0]!).length,
      1,
      "the record carries the unstack",
    );
    assert.equal(dock.undoLayout(), true);
    const undone = findPane(dock.tree.value, right.id)!.tabs[0]!;
    assert.equal(containerViews(undone).length, 2, "undo puts the view back under its host");
  });
});

describe("collapse: a section's closed state lives on the host tab, beside the members", () => {
  function container(): { tree: DockSplit; pane: DockPane } {
    const files = makePane("files");
    files.tabs = [{ component: "files", members: [{ component: "tools" }] }];
    return { tree: makeSplit("row", [files, makePane("chat")]), pane: files };
  }
  const hostKey = sectionKeyOf({ component: "files" });
  const memberKey = sectionKeyOf({ component: "tools" });

  it("collapses and reopens one section; the source tree stays pure", () => {
    const { tree, pane } = container();
    const closed = setSectionCollapsed(tree, pane.id, 0, memberKey, true);
    assert.notEqual(closed, tree, "a real mutation");
    assert.deepEqual(findPane(closed, pane.id)!.tabs[0]!.collapsed, [memberKey]);
    const both = setSectionCollapsed(closed, pane.id, 0, hostKey, true);
    assert.deepEqual(findPane(both, pane.id)!.tabs[0]!.collapsed, [memberKey, hostKey], "the host section collapses by its key too");
    const reopened = setSectionCollapsed(both, pane.id, 0, memberKey, false);
    assert.deepEqual(findPane(reopened, pane.id)!.tabs[0]!.collapsed, [hostKey]);
    const all = setSectionCollapsed(reopened, pane.id, 0, hostKey, false);
    assert.equal(findPane(all, pane.id)!.tabs[0]!.collapsed, undefined, "every section open retires the field");
    assert.equal(findPane(tree, pane.id)!.tabs[0]!.collapsed, undefined, "the source tree is untouched");
  });

  it("a one-view container, an unknown key and a vanished pane are no-ops", () => {
    const { tree, pane } = container();
    const single = makePane("files");
    assert.equal(setSectionCollapsed(single, single.id, 0, hostKey, true), single, "no header, nothing to collapse");
    assert.equal(setSectionCollapsed(tree, pane.id, 0, "nope\u0000", true), tree);
    assert.equal(setSectionCollapsed(tree, pane.id, 9, memberKey, true), tree);
    assert.equal(setSectionCollapsed(tree, "n999", 0, memberKey, true), tree);
    assert.equal(setSectionCollapsed(tree, pane.id, 0, memberKey, false), tree, "already open");
  });

  it("the record carries the closed set, and a stale key drops on load", () => {
    const { tree, pane } = container();
    const rec = serialize(setSectionCollapsed(tree, pane.id, 0, memberKey, true));
    assert.match(rec, /"collapsed":\["tools\\u0000"\]/, "the section key rides the record");
    const back = deserializeLayout(rec)!;
    assert.deepEqual(findPane(back.tree, pane.id)!.tabs[0]!.collapsed, [memberKey]);
    const stale = JSON.parse(rec) as { tree: { children: { tabs: { collapsed?: string[] }[] }[] } };
    stale.tree.children[0]!.tabs[0]!.collapsed = [memberKey, "gone\u0000"];
    const staleBack = deserializeLayout(JSON.stringify(stale))!;
    assert.deepEqual(
      findPane(staleBack.tree, pane.id)!.tabs[0]!.collapsed,
      [memberKey],
      "a key no view answers never resurrects a phantom closed section",
    );
  });

  it("the store persists the collapse, so the reload restores the closed section", async () => {
    const store = new MemoryStorage();
    const dock = createDock(store as unknown as Storage);
    const right = findEdgePane(dock.tree.value, "inspector")!;
    dock.moveViewInto(right.id, 1, right.id, 0);
    await Promise.resolve();
    const key = sectionKeyOf(findPane(dock.tree.value, right.id)!.tabs[0]!.members![0]!);
    dock.setSectionCollapsed(right.id, 0, key, true);
    await Promise.resolve();
    const raw = store.getItem("omega.dock-layout");
    assert.ok(raw, "the layout persisted");
    const back = deserializeLayout(raw)!;
    assert.deepEqual(findPane(back.tree, right.id)!.tabs[0]!.collapsed, [key], "the record carries the collapsed section");
  });

  it("a parked member takes its fold key with it, so the persist guard stays open", () => {
    const { tree, pane } = container();
    const closed = setSectionCollapsed(tree, pane.id, 0, memberKey, true);
    const parked = parkGatedTabs(closed, {
      owned: new Set(["tools"]),
      off: new Set(["tools"]),
    });
    assert.equal(parked.changed, true);
    const host = findPane(parked.tree, pane.id)!.tabs[0]!;
    assert.deepEqual(containerViews(host).map((v) => v.component), ["files"], "the gated member left");
    assert.equal(host.collapsed, undefined, "its key left with it - a live tree carries no key the loader would prune");
    const reload = deserializeLayout(serialize(parked.tree))!;
    assert.equal(
      treeShapesMatch(reload.tree, parked.tree),
      true,
      "the parser reloads exactly the live tree, so the round-trip guard keeps accepting writes",
    );
  });

  it("the pane reads the host tab's set, never a session-only ref", () => {
    const paneSrc = read("webui", "app", "components", "DockPane.vue");
    assert.match(
      paneSrc,
      /function sectionCollapsed\(view: DockTab\): boolean \{\s*return \(activeTab\.value\?\.collapsed \?\? \[\]\)\.includes\(sectionKeyOf\(view\)\);/,
      "the section state is the record's",
    );
    assert.match(paneSrc, /api\.setSectionCollapsed\(/, "the toggle writes the record");
    assert.doesNotMatch(paneSrc, /collapsedRows/, "the session-only ref is dead");
  });
});

describe("the strip-menu verb: the host's chip unstacks a named view (Q11)", () => {
  const hostPane = {
    tabs: [{ component: "files", members: [{ component: "tools" }, { component: "git" }] }],
  };

  it("names each member and hands its index to the writer", () => {
    const calls: number[] = [];
    const rows = dockTabMenuItems(hostPane, 0, {
      close: () => {},
      closeOthers: () => {},
      unstack: (i) => calls.push(i),
      memberTitle: (c) => c.toUpperCase(),
    });
    assert.deepEqual(
      rows.map((r) => ("id" in r ? r.id : "separator")),
      ["tab:unstack:0", "tab:unstack:1"],
    );
    assert.deepEqual(
      rows.map((r) => ("label" in r ? r.label : "")),
      ["Unstack TOOLS", "Unstack GIT"],
    );
    const second = rows[1] as { run: () => void };
    second.run();
    assert.deepEqual(calls, [1], "the row acts on the view it names");
  });

  it("a one-view container offers no unstack row", () => {
    const rows = dockTabMenuItems({ tabs: [{ component: "files" }] }, 0, {
      close: () => {},
      closeOthers: () => {},
      unstack: () => {},
    });
    assert.deepEqual(rows, [], "nothing is stacked, nothing to undo");
  });
});

describe("the restore list shows the member tree under its host (Q12)", () => {
  const ids = (rows: readonly unknown[]) =>
    rows.map((r) => (r as { id?: string }).id ?? "separator");

  it("a hidden host lists its hidden views nested beneath it", () => {
    const shown: string[] = [];
    const rows = hiddenTabMenuItems(
      {
        tabs: [
          { component: "files", members: [{ component: "tools" }, { component: "git" }] },
          { component: "skills" },
        ],
      },
      ["files", "tools"],
      (c) => c.toUpperCase(),
      (c) => shown.push(c),
    );
    assert.deepEqual(ids(rows), ["tab:show:files", "tab:show:tools"], "the host, then its member");
    assert.deepEqual(
      rows.map((r) => (r as { label: string }).label),
      ["Show FILES", "Show TOOLS"],
    );
    assert.deepEqual(
      rows.map((r) => (r as { nested?: boolean }).nested),
      [undefined, true],
      "the member row is a child, the host row is the root",
    );
    (rows[1] as { run: () => void }).run();
    assert.deepEqual(shown, ["tools"], "the child restores the view it names");
  });

  it("a visible host whose member is hidden keeps a dimmed parent row", () => {
    const rows = hiddenTabMenuItems(
      { tabs: [{ component: "files", members: [{ component: "tools" }] }] },
      ["tools"],
      (c) => c,
      () => {},
    );
    assert.deepEqual(ids(rows), ["tab:group:files", "tab:show:tools"]);
    assert.equal((rows[0] as { disabled?: boolean }).disabled, true, "the host is visible: its row names, never acts");
    assert.equal((rows[1] as { nested?: boolean }).nested, true, "the member hangs under it");
  });

  it("a plain hidden tab keeps today's flat row", () => {
    const rows = hiddenTabMenuItems({ tabs: [{ component: "files" }] }, ["files"], (c) => c, () => {});
    assert.deepEqual(ids(rows), ["tab:show:files"]);
    assert.equal((rows[0] as { nested?: boolean }).nested, undefined);
  });
});

describe("the wiring: the drag door, the verb, and the plain '+'", () => {
  const pane = read("webui", "app", "components", "DockPane.vue");
  const section = read("webui", "app", "components", "DockSection.vue");

  it("a section row records the member gesture; any strip and a foreign body take it", () => {
    assert.match(section, /memberDrag\.start\(\{/, "the row names the view it drags");
    assert.match(
      section,
      /if \(d\.p !== props\.paneId \|\| d\.h !== props\.hostIndex\) \{\s*api\.unstackView\(d\.p, d\.h, d\.m\);/,
      "a row dropped outside its container unstacks",
    );
    assert.match(pane, /if \(memberDrag\.current\(\)\) return acceptMemberDrag\(e\);/, "the strip takes the row");
    assert.match(
      pane,
      /if \(row\.paneId !== props\.node\.id\) \{\s*api\.unstackView\(row\.paneId, row\.hostIndex, row\.memberIndex\);/,
      "another pane's body takes the row; its own body is its container",
    );
  });

  it("the host chip carries the unstack verb", () => {
    assert.match(
      pane,
      /unstack: \(memberIndex: number\) =>\s*api\.unstackView\(props\.node\.id, index, memberIndex\)/,
    );
  });

  it("the '+' stays plain: drag is the only way INTO a group", () => {
    const plus = pane.match(/class="dock-tab-new"[\s\S]*?<\/button>/)![0];
    assert.match(plus, /@click\.stop="newSession\(\)"/, "the '+' is the new-session door alone");
    assert.doesNotMatch(plus, /memberDrag|unstack|ROW_MIME|@drop|@dragover/, "no group door rides it");
  });
});
