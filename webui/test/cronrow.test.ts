// omega webui: the cron console row's right-click chain, MOUNTED.
//
// The chain the row menu rides spans three files - the pure builder (cronMenu.ts), the
// SFC's own deps (CronJobs.vue) and the two destinations (the run route through
// settingsTrigger, the crons.yaml tab through the config-document door). A source pin can
// read each link; only the mounted row proves they are wired to each other, so the SFC is
// mounted into a node host and its menu is fired for real. The suite has no DOM and the
// SFC loads in SSR mode, so the template side stays a source pin.
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { createRenderer, defineComponent, h, nextTick, ssrContextKey } from "vue";
import vue from "@vitejs/plugin-vue";
import { createServer, type ViteDevServer } from "vite";

import { CONFIG_DOCUMENTS } from "../app/composables/configDocument.ts";
import type { CronJobWire } from "../../harness/cron/ui/toggle.ts";

const webuiRoot = fileURLToPath(new URL("..", import.meta.url));
const repoRoot = fileURLToPath(new URL("../..", import.meta.url));
const ROW = "/@fs/" + repoRoot.replace(/\/$/, "") + "/harness/cron/ui/CronJobs.vue";
const MENU = "/@fs/" + webuiRoot.replace(/\/$/, "") + "/app/composables/contextMenu.ts";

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

interface MenuEntry {
  id?: string;
  label?: string;
  run?: () => void | Promise<void>;
}

interface MenuStore {
  contextMenuEntries: { value: readonly MenuEntry[] };
  contextMenuOpen: { value: boolean };
  runContextMenuItem: (index: number) => boolean;
}

interface RowState {
  loaded: boolean;
  jobs: CronJobWire[];
  onRowMenu: (e: MouseEvent, job: CronJobWire) => void;
}

interface MountedRow {
  state: RowState;
  unmount: () => void;
}

interface Call {
  url: string;
  method: string;
  body: unknown;
}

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

const viteCacheDir = mkdtempSync(join(tmpdir(), "omega-cronrow-vite-"));

let menu: MenuStore;
let calls: Call[] = [];
let savedFetch: typeof globalThis.fetch;

before(async () => {
  server = await bounded(
    "vite dev server boot",
    createServer({
      root: webuiRoot,
      configFile: false,
      logLevel: "silent",
      plugins: [vue()],
      cacheDir: viteCacheDir,
      optimizeDeps: { noDiscovery: true },
      server: { middlewareMode: true, fs: { allow: [repoRoot] } },
      appType: "custom",
      resolve: { alias: { "~": webuiRoot.replace(/\/$/, "") + "/app" } },
    }),
  );
  menu = (await bounded(
    "vite ssrLoadModule of the context menu",
    server.ssrLoadModule(MENU),
  )) as MenuStore;
});

after(async () => {
  await server?.close();
  rmSync(viteCacheDir, { recursive: true, force: true });
});

const row = (over: Partial<CronJobWire> = {}): CronJobWire => ({
  name: "digest",
  schedule: "0 8 * * *",
  enabled: true,
  next: "2026-11-30T08:00:00+07:00",
  status: "ok",
  last: "2026-11-29T15:04:00+07:00",
  ...over,
});

/** mountRow loads the console and lands its listing, so the row exists to right-click */
async function mountRow(jobs: CronJobWire[]): Promise<MountedRow> {
  const Tab = (
    await bounded("vite ssrLoadModule of the cron jobs panel", server!.ssrLoadModule(ROW))
  ).default;
  savedFetch = globalThis.fetch;
  calls = [];
  globalThis.fetch = (async (input: string | URL, init?: RequestInit) => {
    const url = String(input);
    calls.push({
      url,
      method: init?.method ?? "GET",
      body: typeof init?.body === "string" ? JSON.parse(init.body) : undefined,
    });
    const answer = url === "/cron/jobs" ? jobs : jobs.map((j) => ({ ...j, running: true }));
    return new Response(JSON.stringify(answer), {
      status: 200,
      headers: { "Content-Type": "application/json" },
    });
  }) as typeof globalThis.fetch;

  const parent = defineComponent({ setup: () => () => h(Tab, {}) });
  const application = renderer.createApp(parent);
  application.provide(ssrContextKey, { modules: new Set<string>() });
  application.config.warnHandler = () => {};
  application.mount(hostNode("#test"));
  const state = (
    application._instance as unknown as { subTree: { component: { setupState: RowState } } }
  ).subTree.component.setupState;

  const start = Date.now();
  while (!state.loaded && Date.now() - start < 1000) {
    await new Promise((r) => setTimeout(r, 5));
    await nextTick();
  }
  assert.equal(state.loaded, true, "the console listed its jobs");

  return {
    state,
    unmount: () => {
      application.unmount();
      globalThis.fetch = savedFetch;
    },
  };
}

/** openRowMenu right-clicks the first row and answers the menu's current ids */
async function openRowMenu(state: RowState): Promise<string[]> {
  state.onRowMenu(
    { preventDefault() {}, clientX: 4, clientY: 4 } as unknown as MouseEvent,
    state.jobs[0]!,
  );
  await nextTick();
  return menu.contextMenuEntries.value.map((entry) => entry.id ?? "separator");
}

/** settle one detached fire: the route answers on a microtask, the paint on the next tick */
async function settleFire(): Promise<void> {
  await new Promise((r) => setTimeout(r, 20));
  await nextTick();
}

describe("the cron console row, mounted", () => {
  it("right-clicks into the cron builder with Run now and Edit as yaml", async () => {
    const mounted = await mountRow([row()]);
    assert.deepEqual(await openRowMenu(mounted.state), [
      "cron:run-now",
      "cron:edit",
      "cron:edit-yaml",
      "cron:toggle",
      "separator",
      "cron:delete",
    ]);
    mounted.unmount();
  });

  it("Run now fires one POST /cron/run, on the settings trigger's own path", async () => {
    const mounted = await mountRow([row()]);
    const ids = await openRowMenu(mounted.state);
    menu.runContextMenuItem(ids.indexOf("cron:run-now"));
    await settleFire();
    const posts = calls.filter((call) => call.method === "POST");
    assert.deepEqual(posts, [{ url: "/cron/run", method: "POST", body: { key: "digest" } }]);
    mounted.unmount();
  });

  it("an agent-owned wake fires under its state key, never its bare name", async () => {
    const mounted = await mountRow([row({ name: "wake", agent: "scout", agent_owned: true })]);
    const ids = await openRowMenu(mounted.state);
    menu.runContextMenuItem(ids.indexOf("cron:run-now"));
    await settleFire();
    const posts = calls.filter((call) => call.method === "POST");
    assert.deepEqual(posts.map((call) => call.body), [{ key: "scout/wake" }]);
    mounted.unmount();
  });

  it("Edit as yaml opens the crons.yaml tab through the ONE config-document door", async () => {
    const mounted = await mountRow([row()]);
    const ids = await openRowMenu(mounted.state);
    const seen: { type: string; detail: unknown }[] = [];
    const globals = globalThis as unknown as { window?: unknown };
    const savedWindow = globals.window;
    globals.window = {
      dispatchEvent: (event: Event) => {
        seen.push({ type: event.type, detail: (event as CustomEvent).detail });
        return true;
      },
    };
    try {
      menu.runContextMenuItem(ids.indexOf("cron:edit-yaml"));
    } finally {
      globals.window = savedWindow;
    }
    assert.deepEqual(seen, [{ type: "omega:open-config-document", detail: "cron" }]);
    assert.equal(
      CONFIG_DOCUMENTS.cron.component,
      "crondoc",
      "the door's cron destination is the crons.yaml dock tab",
    );
    assert.equal(calls.filter((call) => call.method === "POST").length, 0, "opening writes nothing");
    mounted.unmount();
  });
});
