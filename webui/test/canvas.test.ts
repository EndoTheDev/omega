// omega webui: unit tests for the canvas surface. Three layers, matching
// the house patterns:
// composables/omega.ts canvas wrappers: GET /ui/canvas + POST
//   /ui/actions URL + body contract under fetch interception;
// the canvas store: snapshot-render + delta-update + the action
//   pipe's optimistic pending / error states, driven through the same
//   production paths (no ref unwrapping - the test law);
// handlePayload's view_model_delta dispatch: the exact wire frame
//   the arc 3b server serialization sends;
// source pins: the app.vue stream wiring + the v0.14.3 fold rule
//   the standalone canvas host tab is DELETED (its content reduced to
//   duplicates; v0.14.2's module rows own every module panel), so the
//   pins prove the ABSENCE as hard as the wiring's presence: no
//   registry id, no outlet, no renderer file, the /panels palette
//   route folded into the Modules tab.
// Run: node --test webui/test/ (node >= 23 runs TS natively)
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";
import { existsSync } from "node:fs";

import {
  fetchCanvas,
  postCanvasAction,
  normalizeCanvasPanel,
  handlePayload,
  type CanvasPanel,
} from "../app/composables/omega.ts";
import { createCanvasStore } from "../app/composables/canvas.ts";
import {
  DOCK_COMPONENTS,
  DOCKABLES,
  COMPONENT_TITLES,
  MENU_DOCKABLES,
  INSPECTOR_TAB_COMPONENTS,
} from "../app/composables/dockables.ts";

const here = dirname(fileURLToPath(import.meta.url));
const modules = join(here, "..", "..");

function read(...parts: string[]): string {
  return readFileSync(join(modules, ...parts), "utf8");
}

const WIRE_PANEL = {
  id: "kanban.board",
  title: "Board",
  kind: "kanban-board",
  payload: { cards: 3 },
  actions: [{ id: "refresh", label: "Refresh", module: "kanban" }],
};

// json: the Response shape production sends (Content-Type json).
function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json" },
  });
}

// wire wrappers: URL + body contract

test("fetchCanvas GETs /ui/canvas and normalizes the descriptor array", async () => {
  const seen: string[] = [];
  const realFetch = globalThis.fetch;
  globalThis.fetch = ((url: string | URL) => {
    seen.push(String(url));
    return Promise.resolve(json([WIRE_PANEL, { junk: true }, null, {
      id: "ghost.panel",
      title: "",
      kind: "",
      payload: undefined,
      actions: [{ id: "ping", module: "ghost" }, { nope: 1 }],
    }]));
  }) as typeof fetch;
  try {
    const panels = await fetchCanvas();
    assert.deepEqual(seen, ["/ui/canvas"]);
    assert.equal(panels.length, 2);
    assert.deepEqual(panels[0], {
      id: "kanban.board",
      title: "Board",
      kind: "kanban-board",
      payload: { cards: 3 },
      actions: [{ id: "refresh", label: "Refresh", module: "kanban" }],
    });
    assert.deepEqual(panels[1], {
      id: "ghost.panel",
      title: "ghost.panel",
      kind: "default",
      payload: null,
      actions: [{ id: "ping", label: "ping", module: "ghost" }],
    });
  } finally {
    globalThis.fetch = realFetch;
  }
});

test("fetchCanvas: nothing mounted is a state, not an error; non-arrays normalize empty", async () => {
  const realFetch = globalThis.fetch;
  globalThis.fetch = (async () => json([])) as typeof fetch;
  try {
    assert.deepEqual(await fetchCanvas(), []);
  } finally {
    globalThis.fetch = realFetch;
  }
  globalThis.fetch = (async () => json(null)) as typeof fetch;
  try {
    assert.deepEqual(await fetchCanvas(), []);
  } finally {
    globalThis.fetch = realFetch;
  }
});

test("postCanvasAction POSTs the module-qualified call; 4xx/5xx throw the server's verbatim reason", async () => {
  const seen: { url: string; method: string; body: string }[] = [];
  const realFetch = globalThis.fetch;
  globalThis.fetch = (async (url: string | URL, init?: RequestInit) => {
    seen.push({
      url: String(url),
      method: init?.method ?? "",
      body: String(init?.body),
    });
    return json({ result: "ok" });
  }) as typeof fetch;
  try {
    const result = await postCanvasAction("kanban", "refresh");
    assert.deepEqual(seen, [
      {
        url: "/ui/actions",
        method: "POST",
        body: JSON.stringify({ module: "kanban", action: "refresh" }),
      },
    ]);
    assert.equal(result, "ok");
  } finally {
    globalThis.fetch = realFetch;
  }
  globalThis.fetch = (async () =>
    new Response('canvas: unknown module: "ghost"', { status: 404 })) as typeof fetch;
  try {
    await assert.rejects(postCanvasAction("ghost", "x"), /unknown module/);
  } finally {
    globalThis.fetch = realFetch;
  }
  globalThis.fetch = (async () =>
    new Response("probe: exploded", { status: 500 })) as typeof fetch;
  try {
    await assert.rejects(postCanvasAction("kanban", "refresh"), /exploded/);
  } finally {
    globalThis.fetch = realFetch;
  }
});

// the canvas store: snapshot-render + delta-update + action states

test("applySnapshot replaces the list, order preserved, junk dropped", () => {
  const store = createCanvasStore();
  store.applySnapshot([WIRE_PANEL, null, { id: "x.y", title: "Y", kind: "default", payload: null, actions: [] }]);
  assert.deepEqual(store.panels.map((p) => p.id), ["kanban.board", "x.y"]);
  store.applySnapshot([{ id: "z.z", title: "Z", kind: "default", payload: null, actions: [] }]);
  assert.deepEqual(store.panels.map((p) => p.id), ["z.z"]);
  // non-array body: the previous view survives (malformed never blanks)
  store.applySnapshot("junk");
  assert.deepEqual(store.panels.map((p) => p.id), ["z.z"]);
});

test("applyDelta updates the matching panel in place, appends unknown ids", () => {
  const store = createCanvasStore();
  store.applySnapshot([WIRE_PANEL, { id: "x.y", title: "Y", kind: "default", payload: null, actions: [] }]);
  // the arc 3b SSE frame body: {type, panel} - only the panel matters here
  store.applyDelta({
    id: "x.y",
    title: "Y renamed",
    kind: "default",
    payload: { cards: 7 },
    actions: [{ id: "ping", module: "x" }],
  });
  assert.deepEqual(
    store.panels.map((p) => p.id),
    ["kanban.board", "x.y"],
    "delta replaces in place, never reorders",
  );
  assert.equal(store.panels[1]!.title, "Y renamed");
  assert.deepEqual(store.panels[1]!.payload, { cards: 7 });
  store.applyDelta(WIRE_PANEL);
  // replace-in-place never reorders
  assert.deepEqual(store.panels.map((p) => p.id), ["kanban.board", "x.y"]);
  assert.deepEqual(store.panels[0]!.payload, { cards: 3 });
  store.applyDelta({ nope: true });
  store.applyDelta(null);
  assert.equal(store.panels.length, 2);
});

test("invoke: optimistic pending observed synchronously, error state on 4xx/5xx, idle again on success", async () => {
  const store = createCanvasStore();
  store.applySnapshot([WIRE_PANEL]);
  const panel = store.panels[0]!;
  const action = panel.actions[0]!;
  let release: ((r: Response) => void) | null = null;
  const realFetch = globalThis.fetch;
  globalThis.fetch = (async () =>
    await new Promise<Response>((resolve) => {
      release = resolve;
    })) as typeof fetch;
  try {
    const call = store.invoke(panel, action);
    // the optimistic beat: pending is visible BEFORE the response lands
    assert.equal(store.actionState(panel.id, action.id).status, "pending");
    release!(json({ result: "done" }));
    await call;
    const done = store.actionState(panel.id, action.id);
    assert.equal(done.status, "idle");
    assert.equal(done.error, undefined);
  } finally {
    globalThis.fetch = realFetch;
  }
  globalThis.fetch = (async () =>
    new Response('canvas: unknown action: "refresh" on "kanban"', { status: 404 })) as typeof fetch;
  await store.invoke(panel, action);
  const st = store.actionState(panel.id, action.id);
  assert.equal(st.status, "error");
  assert.match(st.error ?? "", /unknown action/);
  assert.ok(st.status === "error");
  globalThis.fetch = (async () => json({ result: 1 })) as typeof fetch;
  await store.invoke(panel, action);
  const cleared = store.actionState(panel.id, action.id);
  assert.equal(cleared.status, "idle");
  assert.equal(cleared.error, undefined);
  globalThis.fetch = realFetch;
});

test("refresh keeps the previous view on a failed snapshot fetch", async () => {
  const store = createCanvasStore();
  store.applySnapshot([WIRE_PANEL]);
  const realFetch = globalThis.fetch;
  globalThis.fetch = (async () => new Response("boom", { status: 500 })) as typeof fetch;
  try {
    await store.refresh();
    assert.deepEqual(store.panels.map((p) => p.id), ["kanban.board"]);
  } finally {
    globalThis.fetch = realFetch;
  }
});

// handlePayload: the delta frame dispatches like every event

function deltaFrame(panel: unknown): Record<string, unknown> {
  return { type: "view_model_delta", panel };
}

test("view_model_delta reaches onViewModelDelta, normalized", () => {
  const seen: CanvasPanel[] = [];
  handlePayload(
    deltaFrame(WIRE_PANEL),
    { onViewModelDelta: (p) => seen.push(p) } as unknown as Parameters<typeof handlePayload>[1],
    {},
  );
  assert.deepEqual(seen, [
    {
      id: "kanban.board",
      title: "Board",
      kind: "kanban-board",
      payload: { cards: 3 },
      actions: [{ id: "refresh", label: "Refresh", module: "kanban" }],
    },
  ]);
  // malformed descriptors are skipped, never crash the stream
  const len = seen.length;
  handlePayload(
    deltaFrame({ junk: true }),
    { onViewModelDelta: (p) => seen.push(p) } as unknown as Parameters<typeof handlePayload>[1],
    {},
  );
  handlePayload(
    deltaFrame(null),
    { onViewModelDelta: (p) => seen.push(p) } as unknown as Parameters<typeof handlePayload>[1],
    {},
  );
  assert.equal(seen.length, len);
});

test("absent onViewModelDelta: the frame is a no-op (no canvas, snapshot is the catch-up)", () => {
  handlePayload(
    deltaFrame(WIRE_PANEL),
    {} as unknown as Parameters<typeof handlePayload>[1],
    {},
  );
});

// (the dockables pins live in the fold block above.

// the v0.14.3 fold: the tab's absence is the pinned contract

test("the canvas host tab is deleted (deletability, source + registry)", () => {
  assert.ok(
    !existsSync(join(modules, "webui", "app", "components", "canvas")),
    "components/canvas/ is gone",
  );
  const canvas = read("webui", "app", "composables", "canvas.ts");
  assert.doesNotMatch(canvas, /export function toastRowOf|export function formatCanvasPayload/);
  // no registry id: the dock cannot seat, refill or restore it
  assert.ok(!(DOCK_COMPONENTS as readonly string[]).includes("canvas"), "id out of DOCK_COMPONENTS");
  assert.ok(!DOCKABLES.some((d) => d.id === "canvas"), "no DOCKABLES entry");
  assert.ok(!MENU_DOCKABLES.includes("canvas" as never), "not in the '+' menu inventory");
  assert.ok(!(INSPECTOR_TAB_COMPONENTS as readonly string[]).includes("canvas"), "not in the inspector strip");
  assert.equal(COMPONENT_TITLES.canvas, undefined, "no stale title entry");
  const app = read("webui", "app", "app.vue");
  assert.doesNotMatch(app, /#pane-canvas/, "the outlet is gone");
  assert.doesNotMatch(app, /<\/CanvasPanel>|import CanvasPanel/, "the renderer import is gone");
  assert.doesNotMatch(app, /inspectorDrawerActiveId === 'canvas'/, "the drawer branch is gone");
  // and the CSS block went with it
  const css = read("webui", "app", "assets", "css", "main.css");
  assert.doesNotMatch(css, /\.canvas-pane|\.canvas-empty|\.canvas-panel/, "the canvas render CSS is gone");
});

test("/panels folds into the settings MODULES section (the palette keeps its name)", () => {
  const app = read("webui", "app", "app.vue");
  assert.match(app, /case "\/panels":/, "/panels stays a dispatching command");
  assert.match(
    app,
    /case "\/panels":[\s\S]*?openSettingsTab\(\);[\s\S]*?jumpToSettingsSection\(MODULES_CATEGORY\)/,
    "it opens settings and jumps to the MODULES section",
  );
  assert.match(app, /panels live under the module rows/, "the note says where they went");
  assert.ok(!/openModuleTab\("canvas"\)/.test(app), "no dispatch to the retired id");
  assert.ok(!/openModuleTab\("extensions"\)/.test(app), "no dispatch to the retired cockpit tab");
});

// v0.14.3: the contract's stream + boot wiring stayed.
test("app.vue: the boot snapshot and the delta wiring stay (the contract endures)", () => {
  const app = read("webui", "app", "app.vue");
  assert.match(app, /canvas\.refresh\(\)/, "the snapshot loads at boot (Q3b)");
  assert.match(app, /canvasDelta:\s*\(panel\)/, "the host forwards run-stream deltas");
  assert.match(app, /canvas\.applyDelta\(panel\)/, "deltas merge into the store");
  // Q5a law: the shell has no hardcoded panel id, the store is the presence list
  assert.ok(!/canvas\.panels\.some|panelsById/.test(app), "no hardcoded panel presence check");
});

test("normalizeCanvasPanel guards the descriptor", () => {
  assert.equal(normalizeCanvasPanel(null), null);
  assert.equal(normalizeCanvasPanel("junk"), null);
  assert.equal(normalizeCanvasPanel({ title: "no id" }), null);
  const p = normalizeCanvasPanel(WIRE_PANEL);
  assert.ok(p);
  assert.equal(p!.id, "kanban.board");
});

// source pins: the production boundary the node runner cannot import

test("chat.ts: canvas deltas forward from every stream handler set", () => {
  const chat = read("webui", "app", "composables", "chat.ts");
  assert.match(
    chat,
    /onViewModelDelta[^\n]*deps\.canvasDelta\?\.\(panel\)/,
    "the transport handlers forward the delta to the app's canvas",
  );
  assert.match(chat, /chatPanel\(\): CanvasPanel \| null/, "the host exposes the panel descriptor");
  assert.match(chat, /normalizeChatPayload\(panel\.payload\)/, "the payload guards at the paint site");
});

test("dockables: the registry carries no module-qualified panel id (Q5a law survives the fold)", () => {
  // no panel id may enter the registry: the component list is shell
  // domains only (the canvas contract's panels live in the snapshot)
  assert.ok(
    !DOCK_COMPONENTS.some((c) => c.includes(".")),
    "no module-qualified panel id in the registry",
  );
});

// ---------------------------------------------------------------- the compositor on the kit
// The arc's first consumer: the canvas renders on the shared primitives. These pins hold the
// COMPOSITION (which kit owns which chrome) while the behavior pins above hold the contract.

test("a pane's strip renders the kit's TabBand (strip mode) around the kit's TabStrip", () => {
  const pane = read("webui", "app", "components", "DockPane.vue");
  const band = read("webui", "app", "components", "ui", "TabBand.vue");
  const strip = read("webui", "app", "components", "ui", "TabStrip.vue");

  assert.match(
    pane,
    /<TabBand[\s\S]*?class="dock-tabbar"[\s\S]*?\bstrip\b/,
    "the pane header is the band, in strip mode",
  );
  assert.match(pane, /<TabStrip[\s\S]*?:tabs="stripTabs"/, "the chips are the kit's data surface");
  assert.match(
    pane,
    /const stripTabs = computed<TabStripEntry\[\]>\(\(\) =>\s*props\.node\.tabs/,
    "the pane resolves the chips, the kit renders them",
  );
  assert.match(strip, /import \{ Tabs, TabsList, TabsTab \} from "@ui-sdk\/vue\/tabs"/, "the strip stands on the foundation's Tabs");
  assert.match(strip, /<TabsList[\s\S]{0,160}class="dock-tabs"/, "the kit's tablist is the scrolling dock row");
  assert.match(strip, /<TabsTab[\s\S]{0,220}:value="String\(tab\.index\)"/, "each chip is a kit tab");
  assert.match(band, /<template v-if="strip">\s*<slot \/>/, "the strip row renders its slot raw");
  // the strip must not re-declare the dock sheet's row: no height/inset/gap of its own
  const stripBlock = band.match(/\.tab-band\.strip\s*\{[^}]*\}/)?.[0] ?? "";
  assert.ok(stripBlock, "the strip variant has its own block");
  assert.doesNotMatch(
    stripBlock,
    /(?:^|[\s;])(?:height|min-height|margin(?:-top)?|padding(?:-right)?|gap)\s*:/,
    "the .dock-tabbar row (35px, 2px gap, 4px inset) stays the one geometry source",
  );
  // the panel band's contract is untouched by the variant
  assert.match(
    band,
    /\.tab-band:not\(\.strip\)\s*\{[\s\S]*?min-height: 22px[\s\S]*?margin-top: 14px[\s\S]*?padding: 0 8px;/,
    "the panel band keeps the 22/14/8px contract",
  );
});

test("the strip's DOM contract: the kit owns roles and selection, the chip keeps its chrome and drag hooks", () => {
  const strip = read("webui", "app", "components", "ui", "TabStrip.vue");
  assert.match(strip, /<TabsTab[\s\S]{0,240}:value="String\(tab\.index\)"/, "the kit renders the tab role and aria-selected");
  assert.doesNotMatch(strip, /role="tablist"|role="tab"/, "no hand-drawn tab role survives");
  assert.doesNotMatch(strip, /:aria-selected/, "the selected state comes from the kit");
  for (const needle of [
    ':aria-label="tab.iconOnly ? tab.title : undefined"',
    ':title="tab.title"',
    ':draggable="true"',
    ':data-index="tab.index"',
    '@dragstart="$emit(\'dragstart\', tab.index, $event)"',
    '@dragover="$emit(\'dragover\', $event)"',
    '@drop="$emit(\'drop\', $event)"',
  ]) {
    assert.ok(strip.includes(needle), `the strip keeps ${needle}`);
  }
  assert.match(strip, /class="dock-tab"/, "the chip keeps the dock sheet's class");
  assert.match(strip, /class="dock-tab-ic"/);
  assert.match(strip, /class="dock-tab-badge"[\s\S]*?role="status"/);
  assert.match(strip, /class="dock-tab-close"/);
});

test("a pane menu arrives through the injected CONTEXT_MENU_KEY service", () => {
  const pane = read("webui", "app", "components", "DockPane.vue");
  assert.match(pane, /inject\(CONTEXT_MENU_KEY, null\)/, "the shell's one menu handle");
  assert.match(
    pane,
    /return contextMenu \? contextMenu\.open\(rows, at\) : false;/,
    "the capsule contract: a null host degrades to the browser's own menu",
  );
  assert.doesNotMatch(pane, /\bopenContextMenu\(/, "no surface opens the store directly");
  assert.doesNotMatch(
    pane,
    /import \{[^}]*openContextMenu[^}]*\} from "\.\.\/composables\/contextMenu"/,
    "the module-level opener is not the dock's door",
  );
});

test("the divider handle is the foundation's Separator; the gesture stays the shell's", () => {
  const divider = read("webui", "app", "components", "DockDivider.vue");
  assert.match(divider, /import \{ Separator \} from "@ui-sdk\/vue\/separator"/);
  assert.match(divider, /<Separator[\s\S]*?class="dock-divider"/);
  assert.match(divider, /:orientation="column \? 'horizontal' : 'vertical'"/, "the orientation is the prop");
  assert.doesNotMatch(divider, /role="separator"/, "the behavior package owns the role");
  assert.doesNotMatch(divider, /aria-orientation/, "the behavior package owns the aria");
  assert.match(divider, /setPointerCapture\(e\.pointerId\)/, "the pointer capture contract survives");
});

test("the dock geometry contracts did not move", () => {
  const css = read("webui", "app", "assets", "css", "main.css");
  const bar = css.match(/\.dock-tabbar\s*\{[^}]*\}/)?.[0] ?? "";
  assert.match(bar, /height:\s*35px/, "the strip keeps the MenuBar row");
  assert.match(bar, /gap:\s*2px/);
  assert.match(bar, /padding-right:\s*4px/);
  const pinnedBar = css.match(/\.dock-pane\.pinned \.dock-tabbar\s*\{[^}]*\}/)?.[0] ?? "";
  assert.match(pinnedBar, /height:\s*34px/, "the pinned strip keeps its one-pixel tuck");
  const divider = css.match(/\.dock-divider\s*\{[^}]*\}/)?.[0] ?? "";
  assert.match(divider, /width:\s*4px/, "the gutter keeps its 4px handle");
});