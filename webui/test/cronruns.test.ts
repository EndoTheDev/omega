// omega webui: the cron console's output viewing - the run row opens the pane's run view.
//
// The path the feature rides spans four files: the pure reader (runs.ts), the SFC's
// expansion state (CronJobs.vue), the list route and the record route. The pure half is
// asserted directly; the row -> pane step is MOUNTED into a node host and fired for real,
// because a source pin cannot prove the click reaches the view.
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { createRenderer, defineComponent, h, nextTick, ssrContextKey } from "vue";
import vue from "@vitejs/plugin-vue";
import { createServer, type ViteDevServer } from "vite";

import {
  JOBS_VIEW,
  openRunView,
  runDurationLabel,
  runHeadline,
  runOutputText,
  runStatusOf,
  runsUrl,
  runTimeLabel,
  runTruncatedNote,
  runUrl,
  type CronRunDetail,
} from "../../harness/cron/ui/runs.ts";
import type { CronJobWire } from "../../harness/cron/ui/toggle.ts";

const run = (over: Partial<CronRunDetail> = {}): CronRunDetail => ({
  id: "1766000000000-1",
  job: "digest",
  started: "2026-11-29T15:04:00+07:00",
  finished: "2026-11-29T15:04:02+07:00",
  duration_ms: 2100,
  status: "ok",
  output: "three entries filed",
  ...over,
});

describe("cron run records, pure", () => {
  it("a run row opens the pane on that record, and the job list is the way back", () => {
    const view = openRunView("scout/wake", run({ job: "scout/wake", manual: true }));
    assert.equal(view.kind, "run");
    if (view.kind !== "run") return;
    assert.equal(view.job, "scout/wake");
    assert.equal(view.run.output, "three entries filed");
    assert.equal(JOBS_VIEW.kind, "jobs", "the back target is the listing");
  });

  it("the list route carries an agent-owned key as a query value, never a path", () => {
    assert.equal(runsUrl("scout/wake"), "/cron/runs?job=scout%2Fwake");
    assert.equal(runsUrl("digest"), "/cron/runs?job=digest");
    assert.equal(runUrl("scout/wake", "7-2"), "/cron/run?job=scout%2Fwake&id=7-2");
  });

  it("the row reads its stamp, its wall clock and its status word", () => {
    assert.equal(runStatusOf(run()), "ok");
    assert.equal(runStatusOf(run({ status: "error" })), "error");
    assert.equal(runStatusOf(run({ status: "skipped" })), "error", "an unknown status is no success");
    assert.equal(runStatusOf(run({ status: "running" })), "running", "a running fire is not a failure");
    assert.equal(runStatusOf(run({ status: "stopped" })), "stopped", "a stop a person asked for is not a failure");
    assert.equal(runDurationLabel(0), "0ms");
    assert.equal(runDurationLabel(2100), "2.1s");
    assert.equal(runDurationLabel(63_000), "1m 03s");
    assert.match(runTimeLabel("2026-11-29T15:04:00+07:00"), /^11\/29 \d{2}:\d{2}$/);
  });

  it("the header names the failure, and a failed fire with no output says why", () => {
    const failed = run({ status: "error", error: "provider exploded", output: "" });
    assert.match(runHeadline(failed), /^error - .* - 2\.1s: provider exploded$/);
    assert.equal(runOutputText(failed), "no output - provider exploded");
    assert.equal(runOutputText(run({ output: "   " })), "no output - the fire produced no final message");
    assert.equal(runOutputText(run({ status: "running", output: "" })), "no output yet - the fire is running");
    // A running fire's header has no duration and no failure word, and a stopped
    // fire's header names the stop.
    const runningHead = runHeadline(run({ status: "running", duration_ms: 0 }));
    assert.equal(runningHead.includes("0ms"), false, "a running fire shows no duration");
    assert.match(runningHead, /^running - /);
    assert.match(runHeadline(run({ status: "stopped", output: "" })), /^stopped - /);
    assert.equal(runOutputText(run({ status: "stopped", output: "" })), "no output - the fire was stopped");
    assert.equal(runOutputText(run()), "three entries filed");
    assert.equal(runTruncatedNote(run()), "");
    assert.match(runTruncatedNote(run({ truncated: true })), /last 8 KiB/);
  });
});

// --- the mounted row -> pane path -------------------------------------------------

const webuiRoot = fileURLToPath(new URL("..", import.meta.url));
const repoRoot = fileURLToPath(new URL("../..", import.meta.url));
const ROW = "/@fs/" + repoRoot.replace(/\/$/, "") + "/harness/cron/ui/CronJobs.vue";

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

interface ConsoleState {
  loaded: boolean;
  jobs: CronJobWire[];
  runView: { kind: string; job?: string; run?: CronRunDetail };
  toggleRuns: (job: CronJobWire) => void;
  openRun: (job: CronJobWire, id: string) => Promise<void>;
  closeRun: () => void;
}

interface Call {
  url: string;
  method: string;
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

const viteCacheDir = mkdtempSync(join(tmpdir(), "omega-cronruns-vite-"));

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
});

after(async () => {
  await server?.close();
  rmSync(viteCacheDir, { recursive: true, force: true });
});

const jobRow = (over: Partial<CronJobWire> = {}): CronJobWire => ({
  name: "digest",
  schedule: "0 8 * * *",
  enabled: true,
  next: "2026-11-30T08:00:00+07:00",
  status: "ok",
  last: "2026-11-29T15:04:00+07:00",
  ...over,
});

async function mountConsole(jobs: CronJobWire[], runDetail: CronRunDetail): Promise<{
  state: ConsoleState;
  unmount: () => void;
}> {
  const Tab = (
    await bounded("vite ssrLoadModule of the cron jobs panel", server!.ssrLoadModule(ROW))
  ).default;
  savedFetch = globalThis.fetch;
  calls = [];
  globalThis.fetch = (async (input: string | URL, init?: RequestInit) => {
    const url = String(input);
    calls.push({ url, method: init?.method ?? "GET" });
    const answer = url === "/cron/jobs"
      ? jobs
      : url.startsWith("/cron/runs?")
        ? { job: runDetail.job, runs: [{ ...runDetail, output: undefined }] }
        : runDetail;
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
    application._instance as unknown as { subTree: { component: { setupState: ConsoleState } } }
  ).subTree.component.setupState;

  const start = Date.now();
  while (!state.loaded && Date.now() - start < 2000) {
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

describe("the cron console, mounted: a run row opens its log", () => {
  it("expanding a row lists its fires, and clicking one opens the record", async () => {
    const detail = run();
    const mounted = await mountConsole([jobRow()], detail);
    try {
      mounted.state.toggleRuns(mounted.state.jobs[0]!);
      await new Promise((r) => setTimeout(r, 20));
      await nextTick();
      assert.ok(
        calls.some((call) => call.url === "/cron/runs?job=digest"),
        "expanding reads the job's runs",
      );

      await mounted.state.openRun(mounted.state.jobs[0]!, detail.id);
      assert.ok(
        calls.some((call) => call.url === `/cron/run?job=digest&id=${detail.id}`),
        "the row opens through the record route",
      );
      assert.equal(mounted.state.runView.kind, "run");
      assert.equal(mounted.state.runView.job, "digest");
      assert.equal(mounted.state.runView.run?.output, "three entries filed");

      mounted.state.closeRun();
      await nextTick();
      assert.equal(mounted.state.runView.kind, "jobs", "back returns to the listing");
    } finally {
      mounted.unmount();
    }
  });

  it("an agent-owned row reads its run under the state key, never its bare name", async () => {
    const wake = jobRow({ name: "wake", agent: "scout", agent_owned: true });
    const detail = run({ job: "scout/wake" });
    const mounted = await mountConsole([wake], detail);
    try {
      await mounted.state.openRun(mounted.state.jobs[0]!, detail.id);
      assert.ok(
        calls.some((call) => call.url === `/cron/run?job=scout%2Fwake&id=${detail.id}`),
        "the route carries the state key",
      );
      assert.equal(mounted.state.runView.job, "scout/wake");
    } finally {
      mounted.unmount();
    }
  });
});
