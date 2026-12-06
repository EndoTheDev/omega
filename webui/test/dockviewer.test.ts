// omega webui: previews open BESIDE the chat. The viewer's seat rule (a split pane next to
// the pane that asked, tabs stacked in it), the attachment image kind, and the wiring pins.
// Pure tree ops first; the opener through the real createDock store; source pins last.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import {
  DOCK_LAYOUT_KEY,
  createDock,
  deserializeLayout,
  findPane,
  findViewerTab,
  isPinnedPane,
  makePane,
  makeSplit,
  openViewerBeside,
  serialize,
  viewerPaneBeside,
  viewerRefEq,
  type DockNode,
  type DockPane,
} from "../app/composables/dock.ts";
import {
  validViewerRef,
  viewerTabTitle,
  type ViewerRef,
} from "../app/composables/dockables.ts";

const root = fileURLToPath(new URL("..", import.meta.url));
const read = (rel: string) => readFileSync(`${root}/${rel}`, "utf8");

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

function asPaneOf(t: DockNode, id: string): DockPane {
  const p = findPane(t, id);
  assert.ok(p, `expected pane ${id}`);
  return p as DockPane;
}
function comps(p: DockPane): string[] {
  return p.tabs.map((x) => x.component);
}
function viewerPanes(t: DockNode): DockPane[] {
  const out: DockPane[] = [];
  const walk = (x: DockNode): void => {
    if (x.kind === "pane") {
      if (x.tabs.some((tab) => tab.component === "viewer")) out.push(x);
      return;
    }
    x.children.forEach(walk);
  };
  walk(t);
  return out;
}

const fileRef = (name = "README.md"): ViewerRef => ({ kind: "file", name });
const imgRef = (name = "attached image 1", src = "data:image/png;base64,AA"): ViewerRef => ({
  kind: "image",
  name,
  src,
});

/** the boot shell: sessions left, the chat main pane, the inspector right. */
function shell(chatTabs: number = 1): { t: DockNode; chat: DockPane; side: DockPane; files: DockPane } {
  const side = makePane("sidebar", 264, "left");
  side.tabs = [{ component: "sidebar" }];
  const chat = makePane(null);
  chat.tabs = Array.from({ length: chatTabs }, () => ({ component: "chat" as const }));
  const files = makePane("files", 264, "right");
  files.tabs = [{ component: "files" }];
  return { t: makeSplit("row", [side, chat, files]), chat, side, files };
}

// the seat rule ------------------------------------------------------------

describe("a preview opens BESIDE the chat pane that asked", () => {
  it("a row split seats the viewer in a NEW pane next to the caller, never in its tabs", () => {
    const { t, chat, side } = shell();
    const res = openViewerBeside(t, fileRef("docs/a.md"), chat.id);
    assert.equal(res.action, "created");
    assert.notEqual(res.paneId, chat.id);
    const seat = asPaneOf(res.tree, res.paneId);
    assert.deepEqual(comps(seat), ["viewer"], "the fresh pane carries the viewer");
    assert.equal(seat.active, 0, "the viewer is the pane's shown tab");
    assert.deepEqual(comps(asPaneOf(res.tree, chat.id)), ["chat"], "the chat pane keeps its tabs");
    assert.equal(viewerPaneBeside(res.tree, chat.id), res.paneId, "the seat is ADJACENT to the caller");
    assert.equal(isPinnedPane(seat), false, "the seat is a main pane");
    assert.deepEqual(comps(asPaneOf(res.tree, side.id)), ["sidebar"], "a sidebar is never a seat");
  });

  it("the split is a ROW on the caller's after side - the pane sits beside, not under", () => {
    const { t, chat } = shell();
    const res = openViewerBeside(t, fileRef("a.md"), chat.id);
    const parent = (res.tree as { children: DockNode[] }).children.find(
      (c) => c.kind === "split" && c.children.some((x) => x.id === res.paneId),
    ) as { direction: string; children: DockNode[] } | undefined;
    assert.ok(parent, "the fresh pane rides a split of its own");
    assert.equal(parent!.direction, "row", "side by side, not stacked");
    assert.equal(parent!.children[0]!.id, chat.id, "the caller stays first");
    assert.equal(parent!.children[1]!.id, res.paneId, "the viewer rides after it");
  });

  it("a second preview STACKS a tab in that same pane; the newest tab is active", () => {
    const { t, chat } = shell();
    const first = openViewerBeside(t, fileRef("a.md"), chat.id);
    const second = openViewerBeside(first.tree, imgRef(), chat.id);
    assert.equal(second.action, "tabbed");
    assert.equal(second.paneId, first.paneId, "one viewer pane per chat pane");
    const seat = asPaneOf(second.tree, second.paneId);
    assert.deepEqual(comps(seat), ["viewer", "viewer"], "the second preview is a TAB");
    assert.equal(seat.active, 1, "the newest tab is the active one");
    assert.equal(second.index, 1);

    const third = openViewerBeside(second.tree, { kind: "skill", name: "x" }, chat.id);
    assert.equal(third.paneId, first.paneId, "skills stack there too");
    assert.equal(asPaneOf(third.tree, third.paneId).tabs.length, 3);
    assert.equal(viewerPanes(third.tree).length, 1, "still ONE viewer pane");
  });

  it("the SAME preview focuses its tab, never a duplicate", () => {
    const { t, chat } = shell();
    const first = openViewerBeside(t, fileRef("a.md"), chat.id);
    const again = openViewerBeside(first.tree, fileRef("a.md"), chat.id);
    assert.equal(again.action, "focused");
    assert.equal(again.paneId, first.paneId);
    assert.equal(asPaneOf(again.tree, first.paneId).tabs.length, 1);
    assert.ok(findViewerTab(again.tree, fileRef("a.md")), "the tab is found");
  });

  it("a preview from a DIFFERENT chat pane opens beside THAT pane", () => {
    const a = makePane(null);
    a.tabs = [{ component: "chat" }];
    const b = makePane(null);
    b.tabs = [{ component: "chat" }];
    const t = makeSplit("row", [a, b]);

    const besideA = openViewerBeside(t, fileRef("a.md"), a.id);
    const besideB = openViewerBeside(besideA.tree, fileRef("b.md"), b.id);
    assert.notEqual(besideB.paneId, besideA.paneId, "one viewer pane per chat pane");
    assert.equal(viewerPaneBeside(besideB.tree, a.id), besideA.paneId);
    assert.equal(viewerPaneBeside(besideB.tree, b.id), besideB.paneId);
    assert.equal(viewerPanes(besideB.tree).length, 2);
  });
});

// the image kind -----------------------------------------------------------

describe("the image kind: the attachment's data URL is the subject", () => {
  it("validViewerRef accepts an image ref with a src; the name stays mandatory", () => {
    assert.ok(validViewerRef(imgRef()));
    assert.ok(validViewerRef({ kind: "image", name: "x" }), "a record without src still reads");
    for (const bad of [
      { kind: "image", name: "" },
      { kind: "image", name: "x", src: 4 },
      { kind: "sheet", name: "x" },
    ]) {
      assert.equal(validViewerRef(bad), false, JSON.stringify(bad) + " is invalid");
    }
  });

  it("the tab is named for the image; two same-named attachments stay two tabs", () => {
    assert.equal(viewerTabTitle(imgRef("attached image 2")), "attached image 2");
    assert.ok(viewerRefEq(imgRef("i", "data:a"), imgRef("i", "data:a")));
    assert.ok(!viewerRefEq(imgRef("i", "data:a"), imgRef("i", "data:b")), "src is identity");
    assert.ok(!viewerRefEq(imgRef("i", "data:a"), { kind: "file", name: "i" }), "never a file twin");
  });

  it("the layout record never carries the data URL: image tabs are session-only", () => {
    const { t, chat } = shell();
    const opened = openViewerBeside(t, imgRef(), chat.id);
    const raw = serialize(opened.tree, []);
    assert.ok(!raw.includes("data:image"), "no bytes on the record");
    const back = deserializeLayout(raw)!;
    assert.ok(back, "the record still loads");
    assert.equal(viewerPanes(back.tree).length, 0, "the image tab dropped with the record");

    // a mixed pane keeps its FILE viewer tab; the image one goes, the active index clamps
    const mixed = openViewerBeside(opened.tree, fileRef("a.md"), chat.id);
    const mixedRaw = serialize(mixed.tree, []);
    assert.ok(!mixedRaw.includes("data:image"));
    const mixedBack = deserializeLayout(mixedRaw)!;
    const kept = viewerPanes(mixedBack.tree);
    assert.equal(kept.length, 1, "the file viewer survives");
    assert.equal(kept[0]!.tabs[kept[0]!.active]!.viewer!.name, "a.md", "and it is the active one");
  });
});

// the opener through the store ---------------------------------------------

describe("openViewer resolves its source pane from the gesture", () => {
  it("the noted pane decides the seat; un-noted falls to the first chat pane", async () => {
    const side = makePane("sidebar", 264, "left");
    side.tabs = [{ component: "sidebar" }];
    const chatA = makePane(null);
    chatA.tabs = [{ component: "chat" }];
    const chatB = makePane(null);
    chatB.tabs = [{ component: "chat" }];
    const files = makePane("files", 264, "right");
    files.tabs = [{ component: "files" }];
    const t = makeSplit("row", [side, chatA, chatB, files]);

    const store = new MemoryStorage() as unknown as Storage;
    store.setItem(DOCK_LAYOUT_KEY, serialize(t));
    const dock = createDock(store);
    await flush();

    // no gesture yet: the FIRST chat pane hosts the split, never a sidebar
    dock.openViewer(fileRef("a.md"));
    const firstSeat = viewerPanes(dock.tree.value)[0]!;
    assert.ok(firstSeat, "a viewer pane opened");
    assert.equal(viewerPaneBeside(dock.tree.value, chatA.id), firstSeat.id);
    assert.equal(viewerPaneBeside(dock.tree.value, chatB.id), null, "chat B is untouched");
    assert.ok(
      !asPaneOf(dock.tree.value, side.id).tabs.some((t) => t.component === "viewer"),
      "a sidebar is never a seat",
    );

    // a gesture in chat B opens a seat beside B, not into A's viewer pane
    dock.notePaneFocus(chatB.id);
    dock.openViewer(fileRef("b.md"));
    const seats = viewerPanes(dock.tree.value);
    assert.equal(seats.length, 2, "one viewer pane per chat pane");
    assert.notEqual(viewerPaneBeside(dock.tree.value, chatB.id), firstSeat.id);
    assert.equal(viewerPaneBeside(dock.tree.value, chatA.id), firstSeat.id);
    for (const seat of seats) assert.equal(isPinnedPane(seat), false);
  });
});

// the wiring pins ----------------------------------------------------------

describe("the wiring: the opener, the image click, the viewer body", () => {
  const dock = read("app/composables/dock.ts");
  const pane = read("app/components/DockPane.vue");
  const viewer = read("app/components/ViewerTab.vue");
  const message = read("app/components/chat/ChatMessage.vue");

  it("openViewer rides openViewerBeside, never the plain same-pane mint", () => {
    const body = dock.slice(
      dock.indexOf("const openViewer = (v: ViewerRef)"),
      dock.indexOf("const viewerSourcePane"),
    );
    assert.match(body, /openViewerBeside\(/, "the seat rule is the opener's");
    assert.match(body, /viewerSourcePane\(\)/, "the source pane resolves first");
    assert.ok(!body.includes("ensureMainPane()"), "the old ensured-main-pane seat is gone");
  });

  it("DockPane notes the pane a gesture landed in", () => {
    assert.match(pane, /@pointerdown\.capture="api\.notePaneFocus\(node\.id\)"/);
  });

  it("a transcript image opens the viewer, never a blank window", () => {
    assert.ok(!message.includes('window.open(dataUrl('), "the data-URL window is gone");
    assert.match(message, /kind: "image"/, "the image kind is the payload");
    assert.match(message, /src: dataUrl\(img\)/, "the data URL is the source");
    assert.match(message, /name: `attached image \$\{index \+ 1\}`/, "the tab is named for it");
    assert.match(message, /@click="openImage\(img, i\)"/);
  });

  it("the viewer renders the attachment through an img with the zoom toggle", () => {
    assert.match(viewer, /v-if="viewer\.kind === 'image'"/);
    assert.match(viewer, /class="viewer-attimg"/, "the fit body");
    assert.match(viewer, /:src="viewer\.src"/, "the attachment's own source");
    assert.match(viewer, /imgActual = !imgActual/, "click toggles actual size");
    assert.match(viewer, /\.viewer-attimg\.actual \.viewer-attimg-el/, "actual size lifts the fit");
    assert.match(viewer, /background: var\(--z1-raised\)/, "the backdrop is a theme token");
  });
});
