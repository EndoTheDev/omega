// omega webui: the resolved-state surface. The wire helpers run against a stubbed
// fetch, the tab is MOUNTED into a node host so its own load path runs, and the
// read-only law is pinned at the source (no form control, no write verb, no request
// body anywhere on this surface).
import { after, describe, it } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { createRenderer, defineComponent, h, nextTick, ssrContextKey } from "vue";
import vue from "@vitejs/plugin-vue";
import { createServer, type ViteDevServer } from "vite";

import {
  DOCKABLES,
  MAIN_DOCKABLES,
  MENU_DOCKABLES,
  dockableOf,
  isClosableTab,
  zonesOf,
} from "../app/composables/dockables.ts";
import {
  RESOLVED_STATE_PATH,
  coerceResolvedState,
  fetchResolvedState,
  hashesAgree,
  seatText,
  servingText,
  shortHash,
  startResolvedRefresh,
  type ResolvedState,
} from "../app/composables/resolvedState.ts";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");
const read = (...p: string[]): string => readFileSync(join(root, ...p), "utf8");
const TAB = "app/components/StateTab.vue";
const tabSrc = read("webui", TAB);
const app = read("webui", "app", "app.vue");
const composable = read("webui", "app", "composables", "resolvedState.ts");
const goHandler = read("agent", "api", "resolved.go");

/** the endpoint body, one field over the live shape per case */
const wire = (over: Record<string, unknown> = {}) =>
  JSON.stringify({
    config_path: "/home/config/config.yaml",
    serving: "work",
    serving_row: {
      name: "work",
      type: "openai",
      host: "http://work:1234",
      api_key_mask: "****",
      serving: true,
    },
    provider_rows: [
      { name: "work", type: "openai", host: "http://work:1234", api_key_mask: "****", serving: true },
      { name: "local", type: "ollama", host: "http://localhost:11434", api_key_mask: "", serving: false },
    ],
    seats: [
      { seat: "main", key: "provider.model_name", model: "gpt-5" },
      { seat: "vision", key: "provider.vision_model", model: "" },
      { seat: "title", key: "provider.title_model", model: "default" },
    ],
    effective_hash: "a".repeat(64),
    raw_hash: "b".repeat(64),
    ...over,
  });

const state = (over: Record<string, unknown> = {}): ResolvedState =>
  coerceResolvedState(JSON.parse(wire(over))) as ResolvedState;

// until polls a predicate: the deadline bounds a HANG, it never decides correctness
async function until(ok: () => boolean, ms = 10_000): Promise<void> {
  const start = Date.now();
  while (!ok() && Date.now() - start < ms) {
    await new Promise((r) => setTimeout(r, 5));
    await nextTick();
  }
  assert.ok(ok(), "the awaited condition never became true");
}

// idle is the bounded window a NEGATIVE assertion gets: an armed path that wrongly fires
// does so on the next flush, long inside it
const idle = (): Promise<void> => new Promise((r) => setTimeout(r, 50));

describe("the tab rides the dock as a read-only main view", () => {
  it("state is a main-area singleton tab that closes like any tab", () => {
    const d = dockableOf("state");
    assert.equal(d.area, "main");
    assert.equal(d.policy, "singleton");
    assert.equal(d.closable, true);
    assert.equal(isClosableTab("state"), true);
    assert.deepEqual([...zonesOf("state")], ["main"], "a main member never leaves the main pane");
    assert.ok(MAIN_DOCKABLES.includes("state"));
    assert.ok(MENU_DOCKABLES.includes("state"), "the '+' menu is the door");
    assert.ok(DOCKABLES.some((x) => x.id === "state"));
  });

  it("app.vue hosts the outlet and imports the tab", () => {
    assert.match(app, /#pane-state[\s\S]*?<StateTab[\s\S]*?\/>/, "the state outlet");
    assert.match(app, /import StateTab from "\.\/components\/StateTab\.vue"/);
  });

  it("the wire path is the route the Go server registers (one string, two languages)", () => {
    assert.equal(RESOLVED_STATE_PATH, "/config/resolved");
    assert.match(goHandler, /GET \/config\/resolved/, "the handler names the surface");
    assert.ok(
      read("agent", "api", "server.go").includes(`"GET /config/resolved"`),
      "the route is wired in the existing route table",
    );
  });
});

describe("the wire", () => {
  it("GETs the resolved path and coerces the envelope", async () => {
    let url = "";
    const st = await fetchResolvedState(async (target) => {
      url = target;
      return new Response(wire());
    });
    assert.equal(url, "/config/resolved", "one GET, no body, no method option");
    assert.equal(st.serving, "work");
    assert.equal(st.serving_row?.host, "http://work:1234");
    assert.equal(st.provider_rows.length, 2);
    assert.equal(st.provider_rows[0]!.api_key_mask, "****");
    assert.equal(st.seats.length, 3);
  });

  it("a refusal throws the server's own sentence", async () => {
    await assert.rejects(
      fetchResolvedState(async () => new Response("resolved config not configured\n", { status: 501 })),
      /resolved config not configured/,
    );
  });

  it("a 200 that is not the envelope is refused, never guessed", async () => {
    await assert.rejects(
      fetchResolvedState(async () => new Response("<html>spa</html>", { status: 200 })),
      /no JSON/,
    );
    await assert.rejects(
      fetchResolvedState(async () => new Response(JSON.stringify({ serving: 3 }), { status: 200 })),
      /unknown shape/,
    );
  });

  it("an api key value never survives coercion: only the mask field rides", () => {
    const st = state({
      provider_rows: [{ name: "work", type: "openai", host: "h", api_key: "sk-secret", serving: true }],
    });
    assert.equal(st.provider_rows[0]!.api_key_mask, "");
    assert.ok(!JSON.stringify(st).includes("sk-secret"));
  });
});

describe("the view helpers", () => {
  it("the pair is compared by full hash, shown by a short prefix", () => {
    assert.equal(shortHash("a".repeat(64)), "a".repeat(12));
    assert.equal(hashesAgree(state()), false, "written differs from served here");
    assert.equal(hashesAgree(state({ raw_hash: "a".repeat(64) })), true, "the file IS the resolved config");
    assert.equal(hashesAgree(state({ effective_hash: "" })), false, "an absent hash is never agreement");
  });

  it("a seat renders its resolution word, never an invented model", () => {
    assert.equal(seatText({ seat: "main", key: "", model: "gpt-5" }), "gpt-5");
    assert.equal(
      seatText({ seat: "vision", key: "", model: "" }),
      "images ride the main provider unchanged",
    );
    assert.equal(seatText({ seat: "title", key: "", model: "" }), "the model this chat runs");
    assert.equal(
      seatText({ seat: "compaction", key: "", model: "default" }),
      "follows the model the run serves",
    );
    assert.equal(seatText({ seat: "unknown", key: "", model: "" }), "inherits the main model");
  });

  it("the serving line names the pick, the dangling pick, and the empty stack", () => {
    assert.equal(servingText(state()), "work");
    assert.match(
      servingText(state({ serving: "gone", serving_row: null })),
      /names no row - the next run fails loudly/,
    );
    assert.match(servingText(state({ serving: "", serving_row: null })), /no provider picked/);
  });
});

describe("the refresh", () => {
  it("reads once on start, re-reads on the focus edge, and stops clean", async () => {
    const loads: number[] = [];
    const listeners = { fns: [] as (() => void)[], add(fn: () => void) { this.fns.push(fn); }, remove(fn: () => void) { this.fns = this.fns.filter((f) => f !== fn); } };
    const seen: ResolvedState[] = [];
    const refresh = startResolvedRefresh({
      load: async () => {
        loads.push(loads.length + 1);
        return state();
      },
      onState: (s) => seen.push(s),
      focus: listeners,
    });
    assert.equal(listeners.fns.length, 0, "nothing is armed before start");
    refresh.start();
    await until(() => loads.length === 1);
    assert.equal(listeners.fns.length, 1, "one focus edge is armed");
    listeners.fns[0]!();
    await until(() => loads.length === 2);
    assert.equal(seen.length, 2);
    refresh.stop();
    assert.equal(listeners.fns.length, 0, "the unmount disarms the edge");
    listeners.fns[0]?.();
    await idle();
    assert.equal(loads.length, 2, "a stopped surface reads nothing");
  });

  it("a hidden tab's EDGE costs no traffic, but the mount read always runs", async () => {
    const loads: number[] = [];
    const listeners = { fns: [] as (() => void)[], add(fn: () => void) { this.fns.push(fn); }, remove(fn: () => void) { this.fns = this.fns.filter((f) => f !== fn); } };
    const refresh = startResolvedRefresh({
      load: async () => {
        loads.push(loads.length + 1);
        return state();
      },
      focus: listeners,
      hidden: () => true,
    });
    refresh.start();
    await until(() => loads.length === 1);
    assert.equal(loads.length, 1, "the mount read is forced even in a background pane");
    listeners.fns[0]!();
    await idle();
    assert.equal(loads.length, 1, "a hidden tab's focus edge is skipped");
    refresh.stop();
  });
});

describe("the read-only law", () => {
  it("the tab carries no form control and no write verb", () => {
    assert.doesNotMatch(
      tabSrc,
      /<input|<textarea|<select|<form|<button|contenteditable|@click|@input|@change|@submit|@keyup/i,
      "an edit affordance appeared on a read-only surface",
    );
  });

  it("the composable only GETs: no method option, no body, no verb", () => {
    assert.doesNotMatch(composable, /method\s*:/, "a request method option appeared");
    assert.doesNotMatch(composable, /\bbody\s*:/, "a request body appeared");
    assert.doesNotMatch(composable, /\b(PUT|POST|DELETE|PATCH)\b/, "a write verb appeared");
    assert.match(goHandler, /if !getOnly\(w, r\)/, "the handler refuses every non-GET");
  });
});

// --- the SFC, mounted ---------------------------------------------------------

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

const viteCacheDir = mkdtempSync(join(tmpdir(), "omega-state-vite-"));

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

interface TabState {
  state: ResolvedState | null;
  loadError: string;
}

async function mountTab(answer: () => Response): Promise<{
  tab: TabState;
  unmount: () => void;
}> {
  const loaded = await bounded(
    "vite ssrLoadModule of the state tab",
    (await ensureServer()).ssrLoadModule(`/${TAB}`),
  );
  const Tab = loaded.default;
  const savedFetch = globalThis.fetch;
  globalThis.fetch = (async () => answer()) as typeof globalThis.fetch;
  const parent = defineComponent({ setup: () => () => h(Tab) });
  const application = renderer.createApp(parent);
  application.provide(ssrContextKey, { modules: new Set<string>() });
  application.config.warnHandler = () => {};
  const host = hostNode("#test");
  application.mount(host);
  const instance = (
    application._instance as unknown as { subTree: { component: { setupState: TabState } } }
  ).subTree.component;
  return {
    tab: instance.setupState,
    unmount: () => {
      application.unmount();
      globalThis.fetch = savedFetch;
    },
  };
}

async function settle(tab: TabState, ms = 10_000): Promise<void> {
  const start = Date.now();
  while (tab.state === null && tab.loadError === "" && Date.now() - start < ms) {
    await new Promise((r) => setTimeout(r, 5));
    await nextTick();
  }
}

describe("the tab, mounted", () => {
  it("adopts the fetched body: the pick, the stack, the seats, both hashes", async () => {
    const mounted = await mountTab(() => new Response(wire()));
    await settle(mounted.tab);
    await nextTick();
    const st = mounted.tab.state;
    assert.ok(st, "the fetched body landed in the tab's own state");
    assert.equal(st!.serving, "work");
    assert.equal(st!.serving_row?.host, "http://work:1234");
    assert.equal(st!.provider_rows.length, 2);
    assert.equal(st!.provider_rows[0]!.api_key_mask, "****", "the mask rides, never a key");
    assert.equal(st!.seats[0]!.model, "gpt-5");
    assert.equal(st!.effective_hash, "a".repeat(64));
    assert.equal(st!.raw_hash, "b".repeat(64));
    assert.equal(mounted.tab.loadError, "", "a good read clears the error line");
    mounted.unmount();
  });

  it("the template binds every rendered fact to those helpers (no invented values)", () => {
    assert.match(tabSrc, /\{\{ servingText\(state\) \}\}/, "the pick line");
    assert.match(tabSrc, /\{\{ state\.serving_row\.host \|\| "no host" \}\}/, "the endpoint");
    assert.match(tabSrc, /v-for="row in state\.provider_rows"/, "the whole stack");
    assert.match(tabSrc, /\{\{ row\.api_key_mask \|\| "none" \}\}/, "the mask column");
    assert.match(tabSrc, /v-for="seat in state\.seats"/, "the seats");
    assert.match(tabSrc, /\{\{ seatText\(seat\) \}\}/, "the seat's resolution word");
    assert.match(tabSrc, /\{\{ shortHash\(state\.effective_hash\) \}\}/, "the effective hash");
    assert.match(tabSrc, /\{\{ shortHash\(state\.raw_hash\) \}\}/, "the raw hash");
    assert.match(tabSrc, /hashesAgree\(state\)/, "the drift verdict reads the pair");
    assert.match(tabSrc, /read only - this tab never writes config or state/);
  });

  it("a dangling pick lands as the loud no-row state", async () => {
    const mounted = await mountTab(() =>
      new Response(wire({ serving: "gone", serving_row: null, provider_rows: [] })),
    );
    await settle(mounted.tab);
    const st = mounted.tab.state;
    assert.ok(st);
    assert.equal(st!.serving_row, null, "no row rides for a pick that names nothing");
    assert.equal(st!.provider_rows.length, 0);
    assert.match(servingText(st!), /names no row - the next run fails loudly/);
    mounted.unmount();
  });

  it("a failed read says why in one line and holds no invented body", async () => {
    const mounted = await mountTab(() =>
      new Response("resolved config not configured\n", { status: 501 }),
    );
    await settle(mounted.tab);
    assert.equal(mounted.tab.state, null, "no body was invented on a refused read");
    assert.equal(mounted.tab.loadError, "resolved config not configured");
    mounted.unmount();
  });
});

after(async () => {
  await server?.close();
  rmSync(viteCacheDir, { recursive: true, force: true });
});
