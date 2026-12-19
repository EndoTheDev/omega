// omega webui: the config-document tab. The wire helpers are exercised against a stubbed
// fetch, and the SFC is MOUNTED into a node host so its own state machine runs (setup,
// onMounted, load, the writer). The suite has no DOM and the SFC loads in SSR mode, so the
// template side is pinned as source - exactly the shape yamleditor.test.ts established.
import { after, describe, it } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, readFileSync, readdirSync, rmSync, statSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { createRenderer, defineComponent, h, nextTick, ssrContextKey } from "vue";
import vue from "@vitejs/plugin-vue";
import { createServer, type ViteDevServer } from "vite";

import {
  CONFIG_DOCUMENTS,
  CONFIG_DOCUMENT_OPEN_EVENT,
  configDocumentDraftRev,
  configDocumentView,
  fetchConfigDocument,
  isConfigDocument,
  openConfigDocument,
  saveConfigDocument,
  takeConfigDocumentDraft,
} from "../app/composables/configDocument.ts";
import {
  DOCKABLES,
  MENU_DOCKABLES,
  dockableOf,
  isClosableTab,
} from "../app/composables/dockables.ts";
import { findComponentTab, makePane, openSingleton } from "../app/composables/dock.ts";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");
const read = (...p: string[]): string => readFileSync(join(root, ...p), "utf8");
const TAB = "app/components/settings/ConfigDocumentTab.vue";
const tab = read("webui", TAB);
const app = read("webui", "app", "app.vue");
const composable = read("webui", "app", "composables", "configDocument.ts");

function walk(dir: string, out: string[] = []): string[] {
  for (const e of readdirSync(dir)) {
    if (e === "node_modules" || e.startsWith(".")) continue;
    const full = join(dir, e);
    if (statSync(full).isDirectory()) walk(full, out);
    else if (/\.(ts|vue)$/.test(e)) out.push(full);
  }
  return out;
}

/** the raw-document wire body, one field over the live shape per case */
const wire = (over: Record<string, unknown> = {}): string =>
  JSON.stringify({
    path: "/home/config/mcp.yaml",
    source: "mcp.yaml",
    writable: true,
    text: "servers: []\n",
    ...over,
  });

describe("the config documents ride the main pane", () => {
  it("both documents are main-area singleton tabs named after their file", () => {
    for (const doc of ["mcp", "cron"] as const) {
      const spec = CONFIG_DOCUMENTS[doc];
      const d = dockableOf(spec.component);
      assert.equal(d.area, "main", `${spec.component} is a main-area tab`);
      assert.equal(d.policy, "singleton", "one tab per document");
      assert.equal(d.closable, true, "and it closes like any tab");
      assert.equal(d.title, spec.file, "the tab label IS the document");
      assert.equal(isClosableTab(spec.component), true);
    }
    assert.equal(dockableOf("mcpdoc").title, "mcp.yaml");
    assert.equal(dockableOf("crondoc").title, "crons.yaml");
  });

  it("the '+' menu never mints an empty document tab (one door)", () => {
    assert.ok(!MENU_DOCKABLES.includes("mcpdoc"), "no mcpdoc menu entry");
    assert.ok(!MENU_DOCKABLES.includes("crondoc"), "no crondoc menu entry");
    assert.ok(
      DOCKABLES.some((d) => d.id === "mcpdoc") && DOCKABLES.some((d) => d.id === "crondoc"),
    );
  });

  it("openSingleton mints in the main pane, focuses the existing tab on a second open", () => {
    const tree = makePane("chat");
    const first = openSingleton(tree, tree.id, "mcpdoc");
    assert.equal(first.action, "created");
    assert.equal(findComponentTab(first.tree, "mcpdoc")?.tab.component, "mcpdoc", "the tab landed");
    const second = openSingleton(first.tree, tree.id, "mcpdoc");
    assert.equal(second.action, "focused", "a live instance is reused, never duplicated");
  });
});

describe("the wire (GET/PUT the capsule's raw-document door)", () => {
  let savedFetch: typeof globalThis.fetch;
  after(() => {
    globalThis.fetch = savedFetch;
  });

  it("GET reads the document's path, text and writability", async () => {
    savedFetch = globalThis.fetch;
    let url = "";
    globalThis.fetch = (async (input: RequestInfo | URL) => {
      url = String(input);
      return new Response(wire({ text: "servers:\n  - name: x\n" }), { status: 200 });
    }) as typeof globalThis.fetch;
    const doc = await fetchConfigDocument("mcp");
    assert.equal(url, "/mcp/yaml");
    assert.equal(doc.text, "servers:\n  - name: x\n");
    const view = configDocumentView(CONFIG_DOCUMENTS.mcp, doc);
    assert.equal(view.text, doc.text, "the tab mounts the fetched text");
    assert.equal(view.writable, true);
    assert.equal(view.caption, "mcp.yaml - /home/config/mcp.yaml");
    assert.equal(view.readOnlyHint, "", "a writable document carries no read-only line");
  });

  it("save PUTs the EDITED text as the raw body and answers the landed document", async () => {
    savedFetch = globalThis.fetch;
    const seen: { url: string; method: string; body: unknown }[] = [];
    globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
      seen.push({ url: String(input), method: init?.method ?? "GET", body: init?.body });
      return new Response(wire({ path: "/home/config/crons.yaml", text: "jobs: []\n" }), {
        status: 200,
      });
    }) as typeof globalThis.fetch;
    const edited = "jobs:\n  - name: nightly\n";
    const doc = await saveConfigDocument("cron", edited);
    assert.equal(seen.length, 1);
    assert.equal(seen[0]!.url, "/cron/yaml");
    assert.equal(seen[0]!.method, "PUT");
    assert.equal(seen[0]!.body, edited, "the edited text IS the request body");
    assert.equal(doc.text, "jobs: []\n", "the answer is adopted, not assumed");
  });

  it("a refused save throws one sentence, never a bare status", async () => {
    savedFetch = globalThis.fetch;
    globalThis.fetch = (async () =>
      new Response("cron yaml: line 3: mapping values are not allowed here\nsecond line", {
        status: 400,
      })) as typeof globalThis.fetch;
    await assert.rejects(saveConfigDocument("cron", "bad"), /line 3: mapping values/);
  });
});

describe("read-only degradation (writable=false)", () => {
  it("derives writable false and the honest hint", () => {
    const view = configDocumentView(CONFIG_DOCUMENTS.mcp, {
      path: "",
      source: "env",
      writable: false,
      reason: "",
      text: "",
    });
    assert.equal(view.writable, false);
    assert.equal(
      view.readOnlyHint,
      "read only: the live servers come from a source this tab cannot write",
    );
  });

  it("a locked source's reason becomes the caption", () => {
    const view = configDocumentView(CONFIG_DOCUMENTS.cron, {
      path: "/home/config/crons.yaml",
      source: "crons.yaml",
      writable: false,
      reason: "crons.yaml will not parse (line 2) - fix it in an editor first",
      text: "",
    });
    assert.equal(view.writable, false);
    assert.match(view.caption, /will not parse/);
    assert.equal(
      view.readOnlyHint,
      "read only: the live schedule comes from a source this tab cannot write",
    );
  });
});

describe("the open door", () => {
  it("is ONE function that dispatches ONE event with the document as the detail", () => {
    const seen: { type: string; detail: unknown }[] = [];
    const g = globalThis as unknown as { window?: unknown };
    const saved = g.window;
    g.window = {
      dispatchEvent: (e: Event) => {
        const custom = e as CustomEvent;
        seen.push({ type: custom.type, detail: custom.detail });
        return true;
      },
    };
    try {
      openConfigDocument("cron");
    } finally {
      g.window = saved;
    }
    assert.deepEqual(seen, [{ type: "omega:open-config-document", detail: "cron" }]);
    assert.equal(CONFIG_DOCUMENT_OPEN_EVENT, "omega:open-config-document");
    assert.equal(isConfigDocument("mcp"), true);
    assert.equal(isConfigDocument("crons.yaml"), false, "the event carries the doc id, not a path");
  });

  it("the event literal lives in exactly one file (no second opener anywhere)", () => {
    const files = [...walk(join(root, "webui", "app")), ...walk(join(root, "harness"))];
    const carrying = files.filter((f) =>
      readFileSync(f, "utf8").includes("omega:open-config-document"),
    );
    assert.deepEqual(
      carrying.map((f) => f.slice(root.length + 1).replace(/\\/g, "/")),
      ["webui/app/composables/configDocument.ts"],
      "only the composable may spell the event name",
    );
  });

  it("carries an unsaved draft on the SAME door, taken exactly once", () => {
    const seen: unknown[] = [];
    const g = globalThis as unknown as { window?: unknown };
    const saved = g.window;
    g.window = { dispatchEvent: (e: Event) => (seen.push((e as CustomEvent).detail), true) };
    const rev = configDocumentDraftRev.value;
    try {
      openConfigDocument("mcp", "servers:\n  - name: new-server\n");
    } finally {
      g.window = saved;
    }
    assert.deepEqual(seen, ["mcp"], "the detail stays the document id - the draft is the payload half");
    assert.equal(configDocumentDraftRev.value, rev + 1, "the tick is what a live tab watches");
    assert.equal(
      takeConfigDocumentDraft("mcp"),
      "servers:\n  - name: new-server\n",
      "the tab gets the spliced text",
    );
    assert.equal(takeConfigDocumentDraft("mcp"), undefined, "one take, one draft");
  });

  it("a bare open (edit as yaml) drops a draft nobody consumed - the file on disk wins", () => {
    const g = globalThis as unknown as { window?: unknown };
    const saved = g.window;
    g.window = { dispatchEvent: () => true };
    try {
      openConfigDocument("mcp", "servers:\n  - name: stale\n");
      openConfigDocument("mcp");
    } finally {
      g.window = saved;
    }
    assert.equal(takeConfigDocumentDraft("mcp"), undefined, "the plain open carries no text");
  });
});

// --- the SFC, mounted ---------------------------------------------------------
// A node host renderer: the tab's setup/onMounted path runs for real, so the load, the
// writer and the adopt-on-save are its own code, not a re-implementation in the test.

interface HostNode {
  type: string;
  props: Record<string, unknown>;
  children: HostNode[];
  text: string;
  parent: HostNode | null;
}

function hostNode(type: string): HostNode {
  return { type, props: {}, children: [], text: "", parent: null };
}

const renderer = createRenderer<HostNode, HostNode>({
  createElement: (type) => hostNode(type),
  createText: (text) => ({ ...hostNode("#text"), text }),
  createComment: (text) => ({ ...hostNode("#comment"), text }),
  setText: (node, text) => {
    node.text = text;
  },
  setElementText: (node, text) => {
    node.children = [];
    node.text = text;
  },
  insert: (child, parent, anchor) => {
    child.parent = parent;
    const at = anchor ? parent.children.indexOf(anchor) : -1;
    if (at < 0) parent.children.push(child);
    else parent.children.splice(at, 0, child);
  },
  remove: (child) => {
    const at = child.parent ? child.parent.children.indexOf(child) : -1;
    if (at >= 0) child.parent!.children.splice(at, 1);
  },
  parentNode: (node) => node.parent,
  nextSibling: (node) => {
    const at = node.parent ? node.parent.children.indexOf(node) : -1;
    return at >= 0 ? (node.parent!.children[at + 1] ?? null) : null;
  },
  patchProp: (node, key, _previous, next) => {
    node.props[key] = next;
  },
});

let server: ViteDevServer | null = null;

// Vite's default cacheDir is the shared node_modules/.vite, so parallel test
// files (and a live dev server on the same install) rewrite one dependency
// cache at once and a boot can wait on the optimizer forever. Each run gets a
// private dir, and the boot awaits are bounded so a wedge fails the test.
const BOOT_TIMEOUT_MS = 30_000;

function bounded<T>(what: string, run: Promise<T>): Promise<T> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const limit = new Promise<never>((_, reject) => {
    timer = setTimeout(
      () => reject(new Error(`${what} did not finish within ${BOOT_TIMEOUT_MS} ms`)),
      BOOT_TIMEOUT_MS,
    );
  });
  return Promise.race([run, limit]).finally(() => {
    clearTimeout(timer);
    run.catch(() => undefined);
  });
}

const viteCacheDir = mkdtempSync(join(tmpdir(), "omega-configdocument-vite-"));

async function ensureServer(): Promise<ViteDevServer> {
  server ??= await bounded(
    "vite dev server boot",
    createServer({
      root: fileURLToPath(new URL("..", import.meta.url)),
      configFile: false,
      logLevel: "silent",
      plugins: [vue()],
      cacheDir: viteCacheDir,
      optimizeDeps: { noDiscovery: true },
      server: { middlewareMode: true },
      appType: "custom",
    }),
  );
  return server;
}

async function tabComponent() {
  const loaded = await bounded(
    "vite ssrLoadModule of the config document tab",
    (await ensureServer()).ssrLoadModule(`/${TAB}`),
  );
  return loaded.default;
}

// setupState is a proxyRefs view of the tab's bindings: top-level refs read UNWRAPPED here,
// so the type is the value, not the ref.
interface TabState {
  text: string;
  writable: boolean;
  caption: string;
  readOnlyHint: string;
  loaded: boolean;
  writer: ((text: string) => Promise<unknown>) | null;
  onSaved: (value: unknown) => void;
}

interface MountedTab {
  state: TabState;
  unmount: () => void;
}

async function mountTab(doc: "mcp" | "cron", answer: () => Response): Promise<MountedTab> {
  const Tab = await tabComponent();
  const savedFetch = globalThis.fetch;
  globalThis.fetch = (async () => answer()) as typeof globalThis.fetch;
  const parent = defineComponent({ setup: () => () => h(Tab, { doc }) });
  const application = renderer.createApp(parent);
  application.provide(ssrContextKey, { modules: new Set<string>() });
  application.config.warnHandler = () => {};
  application.mount(hostNode("#test"));
  const instance = (
    application._instance as unknown as { subTree: { component: { setupState: TabState } } }
  ).subTree.component;
  return {
    state: instance.setupState,
    unmount: () => {
      application.unmount();
      globalThis.fetch = savedFetch;
    },
  };
}

async function settle(state: TabState, ms = 1000): Promise<void> {
  const start = Date.now();
  while (!state.loaded && Date.now() - start < ms) {
    await new Promise((r) => setTimeout(r, 5));
    await nextTick();
  }
  assert.equal(state.loaded, true, "the document loaded");
}

describe("the tab, mounted", () => {
  it("mounts the fetched document into the editor's model, writable", async () => {
    const mounted = await mountTab("mcp", () =>
      new Response(wire({ text: "servers:\n  - name: live\n" }), { status: 200 }),
    );
    await settle(mounted.state);
    assert.equal(mounted.state.text, "servers:\n  - name: live\n", "the editor's model IS the file");
    assert.equal(mounted.state.writable, true);
    assert.equal(mounted.state.caption, "mcp.yaml - /home/config/mcp.yaml");
    assert.equal(typeof mounted.state.writer, "function", "the editor gets a writer");
    mounted.unmount();
  });

  it("save calls PUT with the edited text, and the answer is adopted", async () => {
    const calls: { url: string; method: string; body: unknown }[] = [];
    const mounted = await mountTab("cron", () =>
      new Response(wire({ path: "/home/config/crons.yaml", source: "crons.yaml" })),
    );
    await settle(mounted.state);
    // the writer the EDITOR calls - saveYamlText invokes it after its parse check
    const savedFetch = globalThis.fetch;
    globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
      calls.push({ url: String(input), method: init?.method ?? "GET", body: init?.body });
      return new Response(
        wire({
          path: "/home/config/crons.yaml",
          source: "crons.yaml",
          text: "jobs:\n  - name: n\n",
        }),
      );
    }) as typeof globalThis.fetch;
    const edited = "jobs:\n  - name: n\n";
    const writer = mounted.state.writer;
    if (writer === null) assert.fail("a writable document carries a writer");
    const answer = await writer(edited);
    globalThis.fetch = savedFetch;
    assert.deepEqual(calls, [{ url: "/cron/yaml", method: "PUT", body: edited }]);
    // the editor's @saved hands the wire body straight back to the tab
    mounted.state.onSaved(answer);
    await nextTick();
    assert.equal(mounted.state.text, "jobs:\n  - name: n\n", "the landed text is adopted");
    mounted.unmount();
  });

  it("takes a door draft into the editor's applyText seam - an edit, never a refetch", () => {
    // The host renders this SFC in its SSR build (no client render function), so the
    // template never mounts here: the wiring is pinned as source, and the editor's own
    // half (applyText keeps the file as baseline, so the text reads unsaved) runs for
    // real in yamleditor.test.ts.
    assert.match(tab, /ref="editorEl"/, "the shared editor is reachable from the tab");
    assert.match(tab, /takeConfigDocumentDraft\(props\.doc\)/, "the draft rides the same door");
    assert.match(
      tab,
      /editorEl\.value\.applyText\(holdDraft\)/,
      "applyText keeps the file as the baseline - the splice reads unsaved",
    );
    assert.match(
      tab,
      /watch\(\[configDocumentDraftRev, loaded, editorEl\]/,
      "the door tick, the load and the editor's mount all trigger the hand-over",
    );
    assert.ok(!/text\.value\s*=\s*holdDraft/.test(tab), "a direct model write would read as a refetch");
  });

  it("a writable=false document mounts read-only: no writer, the honest hint", async () => {
    const mounted = await mountTab("mcp", () =>
      new Response(wire({ path: "", source: "env", writable: false, text: "" })),
    );
    await settle(mounted.state);
    assert.equal(mounted.state.writable, false);
    assert.equal(mounted.state.writer, null, "no writer, no way out");
    assert.equal(
      mounted.state.readOnlyHint,
      "read only: the live servers come from a source this tab cannot write",
    );
    mounted.unmount();
  });
});

describe("the tab's wiring in the shell (source pins: no DOM, no client render)", () => {
  it("hands the mounted text to the shared editor, which keeps the parse check itself", () => {
    assert.match(tab, /<YamlEditor/);
    assert.match(tab, /v-model="text"/, "the editor owns the mounted document text");
    assert.match(tab, /:label="spec\.file"/, "the editor is labelled with the file");
    assert.match(tab, /:writer="writer"/, "the writer is the ONLY write path");
    assert.match(tab, /@saved="onSaved"/, "the landed document is adopted");
    assert.match(tab, /fetchConfigDocument\(props\.doc\)/);
    assert.match(tab, /saveConfigDocument\(props\.doc, value\)/);
    assert.match(tab, /from "\.\/YamlEditor\.vue"/, "the shared editor, never a second one");
  });

  it("renders the read-only hint OUTSIDE the editor (the editor's hint row needs a writer)", () => {
    assert.match(tab, /v-if="!writable"/);
    assert.match(tab, /class="config-document-readonly">\{\{ readOnlyHint \}\}/);
    assert.match(tab, /writable\.value \? spec\.value\.saveHint : spec\.value\.readOnlyHint/);
  });

  it("app.vue hosts both outlets and the ONE listening door", () => {
    assert.match(app, /#pane-mcpdoc[\s\S]*?<ConfigDocumentTab[\s\S]*?doc="mcp"/, "the mcp outlet");
    assert.match(app, /#pane-crondoc[\s\S]*?<ConfigDocumentTab[\s\S]*?doc="cron"/, "the cron outlet");
    assert.match(app, /window\.addEventListener\(CONFIG_DOCUMENT_OPEN_EVENT/);
    assert.match(app, /window\.removeEventListener\(CONFIG_DOCUMENT_OPEN_EVENT/);
    assert.match(app, /dock\.openSingleton\(paneId, component\)/, "the shell mints through the dock");
    assert.match(app, /CONFIG_DOCUMENTS\[doc\]\.component/, "the component id is the spec's");
    assert.match(composable, /path: "\/mcp\/yaml"/);
    assert.match(composable, /path: "\/cron\/yaml"/);
  });
});

after(async () => {
  await server?.close();
  rmSync(viteCacheDir, { recursive: true, force: true });
});
