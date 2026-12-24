// omega webui: the cron job form pane - the plus button and a row's edit action open the
// form in a SECOND SPLIT PANE beside the list, the seat rule files and skills take.
// Pure tree ops first, then the store round trip, the wiring pins, and the mounted panel
// (the form face, the save/delete/cancel path, the narrow viewport).
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { createRenderer, defineComponent, h, nextTick, ssrContextKey } from "vue";
import vue from "@vitejs/plugin-vue";
import { createServer, type ViteDevServer } from "vite";

import {
  DOCK_LAYOUT_KEY,
  createDock,
  deserializeLayout,
  findFormPane,
  findFormTab,
  findPane,
  isPinnedPane,
  makePane,
  makeSplit,
  openFormBeside,
  serialize,
  type DockNode,
  type DockPane,
} from "../app/composables/dock.ts";
import {
  CRON_FORM_CLOSE_EVENT,
  CRON_FORM_OPEN_EVENT,
  CRONS_CHANGED_EVENT,
  type JobDraft,
} from "../../harness/cron/ui/edit.ts";
import {
  COMPONENT_TITLES,
  DOCK_COMPONENTS,
  DOCKABLES,
  MENU_DOCKABLES,
  cronFormTabTitle,
  dockableOf,
  validFormRef,
  type FormRef,
} from "../app/composables/dockables.ts";
import { navTabId } from "../app/composables/navHistory.ts";

const root = fileURLToPath(new URL("..", import.meta.url));
const repoRoot = fileURLToPath(new URL("../..", import.meta.url));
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
function formPanes(t: DockNode): DockPane[] {
  const out: DockPane[] = [];
  const walk = (x: DockNode): void => {
    if (x.kind === "pane") {
      if (x.tabs.some((tab) => tab.component === "cronform")) out.push(x);
      return;
    }
    x.children.forEach(walk);
  };
  walk(t);
  return out;
}

/** the boot shell: sessions left, the chat main pane, the inspector right. */
function shell(): { t: DockNode; chat: DockPane; side: DockPane } {
  const side = makePane("sidebar", 264, "left");
  side.tabs = [{ component: "sidebar" }];
  const chat = makePane(null);
  chat.tabs = [{ component: "chat" }];
  return { t: makeSplit("row", [side, chat]), chat, side };
}

const createRef: FormRef = { name: "" };
const editRef = (name: string): FormRef => ({ name });

// the dockable contract ----------------------------------------------------

describe("the cronform dockable", () => {
  it("is a main-area, multi, closable view and never a '+' menu entry", () => {
    const d = dockableOf("cronform");
    assert.equal(d.class, "main");
    assert.equal(d.area, "main");
    assert.equal(d.policy, "multi", "one form tab per job, like the viewer's refs");
    assert.equal(d.closable, true, "the pane closes like any on-demand tab");
    assert.ok((DOCK_COMPONENTS as readonly string[]).includes("cronform"));
    assert.ok(DOCKABLES.some((x) => x.id === "cronform"));
    assert.ok(!MENU_DOCKABLES.includes("cronform"), "an empty form means nothing - no menu seat");
    assert.equal(COMPONENT_TITLES.cronform, "Cron job");
    assert.ok(validFormRef(createRef), "the create form's empty target");
  });

  it("the tab chip names the job it edits, or the create voice", () => {
    assert.equal(cronFormTabTitle({ name: "backup" }), "backup");
    assert.equal(cronFormTabTitle(createRef), "new cron job");
    assert.equal(cronFormTabTitle(undefined), "new cron job");
  });
});

// the seat rule ------------------------------------------------------------

describe("the cron form opens BESIDE the list pane that asked", () => {
  it("the plus button seats a NEW main pane next to the caller, never its tabs", () => {
    const { t, chat, side } = shell();
    const res = openFormBeside(t, "cronform", createRef, chat.id);
    assert.equal(res.action, "created");
    assert.notEqual(res.paneId, chat.id);
    const seat = asPaneOf(res.tree, res.paneId);
    assert.deepEqual(comps(seat), ["cronform"], "the fresh pane carries the form");
    assert.deepEqual(seat.tabs[0]!.form, { name: "" }, "the create form's empty target");
    assert.equal(isPinnedPane(seat), false, "the seat is a main pane");
    assert.equal(findFormPane(res.tree), res.paneId, "the seat is the form pane");
    assert.deepEqual(comps(asPaneOf(res.tree, side.id)), ["sidebar"], "a sidebar is never a seat");
  });

  it("a row click edits the job in a tab of that same form pane", () => {
    const { t, chat } = shell();
    const create = openFormBeside(t, "cronform", createRef, chat.id);
    const edit = openFormBeside(create.tree, "cronform", editRef("backup"), chat.id);
    assert.equal(edit.action, "tabbed");
    assert.equal(edit.paneId, create.paneId, "one form pane beside the chat");
    const seat = asPaneOf(edit.tree, edit.paneId);
    assert.equal(seat.tabs.length, 2);
    assert.equal(seat.tabs[0]!.form!.name, "");
    assert.equal(seat.tabs[1]!.form!.name, "backup");
    assert.equal(seat.active, 1, "the newest tab is shown");
    assert.ok(findFormTab(edit.tree, "cronform", "backup"));

    // editing the same job again focuses its tab, never a second copy
    const focus = openFormBeside(edit.tree, "cronform", editRef("backup"), chat.id);
    assert.equal(focus.action, "focused");
    assert.equal(asPaneOf(focus.tree, focus.paneId).active, 1);
  });
});

// the layout record --------------------------------------------------------

describe("the form payload survives the layout record", () => {
  it("round-trips the job name through serialize/deserializeLayout", () => {
    const { t, chat } = shell();
    const opened = openFormBeside(t, "cronform", editRef("backup"), chat.id);
    const raw = serialize(opened.tree, []);
    const back = deserializeLayout(raw)!;
    assert.ok(back, "the record loads");
    const seat = formPanes(back.tree)[0]!;
    assert.equal(seat.tabs[seat.active]!.form!.name, "backup");
  });

  it("navTabId names the form target so two form tabs never collide in one pane", () => {
    assert.notEqual(
      navTabId({ component: "cronform", form: createRef }),
      navTabId({ component: "cronform", form: editRef("backup") }),
    );
    assert.equal(navTabId({ component: "cronform", form: editRef("backup") }), "form:cronform:backup");
  });
});

// the opener through the store ---------------------------------------------

describe("openFormPane rides the dock store for the cron form", () => {
  it("opens in a main pane beside the chat, never in the sidebar, and persists", async () => {
    const { t, side } = shell();
    const store = new MemoryStorage() as unknown as Storage;
    store.setItem(DOCK_LAYOUT_KEY, serialize(t));
    const dock = createDock(store);
    await flush();

    dock.openFormPane("cronform", editRef("backup"));
    const seat = formPanes(dock.tree.value)[0]!;
    assert.ok(seat, "a form pane opened");
    assert.equal(findFormPane(dock.tree.value), seat.id);
    assert.ok(
      !asPaneOf(dock.tree.value, side.id).tabs.some((t) => t.component === "cronform"),
      "a sidebar is never a seat",
    );

    await flush();
    const raw = store.getItem(DOCK_LAYOUT_KEY);
    assert.ok(raw && raw.includes('"cronform"'), "the form tab is on the record");
    const reloaded = createDock(store);
    await flush();
    assert.ok(formPanes(reloaded.tree.value).length === 1, "the form pane comes back");
  });
});

// the wiring ---------------------------------------------------------------

describe("the door and the pane's wiring", () => {
  const app = read("app/app.vue");
  const panel = read("../harness/cron/ui/CronJobs.vue");

  it("the panel copies the event literals the shell listens on", () => {
    assert.equal(CRON_FORM_OPEN_EVENT, "omega:open-cron-form");
    assert.equal(CRON_FORM_CLOSE_EVENT, "omega:close-cron-form");
    assert.equal(CRONS_CHANGED_EVENT, "omega:crons-changed");
    assert.match(app, /const CRON_FORM_OPEN_EVENT = "omega:open-cron-form";/);
    assert.match(app, /const CRON_FORM_CLOSE_EVENT = "omega:close-cron-form";/);
    assert.match(app, /window\.addEventListener\(CRON_FORM_OPEN_EVENT, onCronFormOpenEvent\)/);
    assert.match(
      app,
      /dock\.openFormPane\("cronform", \{ name \}\)/,
      "the shell opens the pane through the dock's opener",
    );
    assert.match(app, /window\.addEventListener\(CRON_FORM_CLOSE_EVENT, onCronFormCloseEvent\)/);
    assert.match(
      app,
      /if \(pane && pane\.tabs\.length <= 1\) rawDock\.remove\(found\.paneId\);/,
      "a lone form pane closes whole - a pane's last tab never closeTab's",
    );
  });

  it("app.vue mounts the pane in its own dock outlet, fed by the tab's form payload", () => {
    assert.match(
      app,
      /<template #pane-cronform="\{ tab \}">[\s\S]{0,260}?<CronJobs[\s\S]{0,120}?:form-job="tab\.form\?\.name \?\? ''"/,
      "the outlet mounts CronJobs in form mode",
    );
    assert.match(app, /return cronFormTabTitle\(tab\.form\)/, "the chip names the target");
  });

  it("the outlet has no isMobile gate - a narrow viewport gets the same pane as the viewer", () => {
    const block = app.match(/<template #pane-cronform="\{ tab \}">[\s\S]*?<\/template>/)?.[0] ?? "";
    assert.ok(block.includes("<CronJobs"), "the outlet still mounts the form");
    assert.ok(!block.includes("isMobile"), "no viewport guard: the + and edit doors work below 360px");
  });

  it("the band's New button and the row's edit action both ride the one door", () => {
    assert.match(
      panel,
      /<SplitButton[\s\S]{0,120}label="New cron job"[\s\S]{0,160}@primary="openCronForm\(\)"/,
      "the band's New button opens the create form pane",
    );
    assert.match(
      panel,
      /@menu="openNewMenu"/,
      "the button's caret opens the kit menu",
    );
    assert.match(
      panel,
      /openContextMenu\(x, y, cronEmptyMenuItems\(\{ newJob: \(\) => openCronForm\(\) \}\)\)/,
      "the caret's one row is the same create door",
    );
    assert.match(panel, /:label="`edit cron job \$\{j\.name\}`"[\s\S]{0,220}@click="openCronForm\(j\.name\)"/, "the row's edit opens the pane pre-filled");
    assert.match(
      panel,
      /new CustomEvent\(CRON_FORM_OPEN_EVENT, \{ detail: \{ name \} \}\)/,
      "the dispatch is the copied literal",
    );
    assert.ok(!panel.includes("startNew"), "the inline create toggle died");
    assert.ok(!panel.includes("startEdit"), "the inline edit door died");
  });

  it("the form face replaces the list face - no editor sits above the rows", () => {
    // the editor lives in the formMode branch, before the list band; the list face carries
    // no cron-editor at all
    const formAt = panel.indexOf('<template v-if="formMode">');
    const editorAt = panel.indexOf('class="cron-editor"');
    const bandAt = panel.indexOf("<TabBand");
    const bodyAt = panel.indexOf('class="cron-body"');
    assert.ok(formAt > 0 && editorAt > formAt, "the editor is inside the form face");
    assert.ok(editorAt < bandAt, "the editor is not above the rows of the list face");
    assert.ok(bandAt < bodyAt, "the list band still heads the scroll body");
    const listFace = panel.slice(panel.indexOf("<template v-else>"));
    assert.ok(!listFace.includes('class="cron-editor"'), "the list face renders no editor panel");
  });

  it("the form pane's narrow rules ship in its own stylesheet", () => {
    assert.match(panel, /:class="\{ narrow: narrow, 'cron-formpane': formMode \}"/);
    assert.match(panel, /\.cron-list\.cron-formpane \{/);
    assert.match(panel, /\.cron-list\.narrow \.cron-editor-grid \{\s*grid-template-columns: 1fr;/, "the grid collapses to one column when narrow");
  });

  it("the form itself is unchanged: the same fields, validation, save and delete calls", () => {
    assert.match(panel, /v-model="editor\.draft\.name"/);
    assert.match(panel, /v-model="editor\.draft\.schedule"/);
    assert.match(panel, /v-model="editor\.draft\.prompt"/);
    assert.match(panel, /validateDraft\([\s\S]{0,80}mainAgentOf\(agentOptions\.value\),?[\s\S]{0,20}\)/);
    assert.match(panel, /saveCronJob\(editor\.value\.draft, editor\.value\.creating\)/);
    assert.match(panel, /deleteCronJob\(editor\.value\.draft\.name\)/);
    assert.match(panel, /class="cron-editor-error"/);
    assert.match(panel, /class="cron-editor-actions"/);
  });
});

// the mounted panel --------------------------------------------------------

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

interface PaneState {
  loaded: boolean;
  formMode: boolean;
  formName: string;
  formError: string;
  narrow: boolean;
  editor: {
    creating: boolean;
    draft: JobDraft;
    error: string;
    busy: boolean;
    armedDelete: boolean;
  } | null;
  commitEditor: () => Promise<void>;
  onDeleteFromEditor: () => Promise<void>;
  cancelEditor: () => void;
}

interface Call {
  url: string;
  method: string;
  body: unknown;
}

const ROW = "/@fs/" + repoRoot.replace(/\/$/, "") + "/harness/cron/ui/CronJobs.vue";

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

const viteCacheDir = mkdtempSync(join(tmpdir(), "omega-cronpane-vite-"));

let savedFetch: typeof globalThis.fetch;
let events: { type: string; detail: unknown }[] = [];
let calls: Call[] = [];

const JOB = {
  name: "backup",
  kind: "cron",
  schedule: "30 3 * * *",
  deliver: "new-session",
  model: "",
  file: "",
  agent: "",
  prompt: "the stored prompt",
  skills: [],
  enabled: true,
  next: "",
  status: "",
  last: "",
};

function json(payload: unknown): Response {
  return new Response(JSON.stringify(payload), {
    status: 200,
    headers: { "Content-Type": "application/json" },
  });
}

before(async () => {
  server = await bounded(
    "vite dev server boot",
    createServer({
      root: root.replace(/\/$/, ""),
      configFile: false,
      logLevel: "silent",
      plugins: [vue()],
      cacheDir: viteCacheDir,
      optimizeDeps: { noDiscovery: true },
      server: { middlewareMode: true, fs: { allow: [repoRoot] } },
      appType: "custom",
      resolve: { alias: { "~": root.replace(/\/$/, "") + "/app" } },
    }),
  );
});

after(async () => {
  await server?.close();
  rmSync(viteCacheDir, { recursive: true, force: true });
});

function stubWindow(): () => void {
  const globals = globalThis as unknown as { window?: unknown };
  const saved = globals.window;
  globals.window = {
    addEventListener: () => {},
    removeEventListener: () => {},
    dispatchEvent: (event: Event) => {
      events.push({ type: event.type, detail: (event as CustomEvent).detail });
      return true;
    },
  };
  return () => {
    globals.window = saved;
  };
}

async function mountPane(
  props: { formJob?: string },
  jobs: unknown[] = [JOB],
): Promise<{ state: PaneState; root: HostNode; unmount: () => void }> {
  const Tab = (
    await bounded("vite ssrLoadModule of the cron jobs panel", server!.ssrLoadModule(ROW))
  ).default;
  savedFetch = globalThis.fetch;
  calls = [];
  events = [];
  globalThis.fetch = (async (input: string | URL, init?: RequestInit) => {
    const url = String(input);
    calls.push({
      url,
      method: init?.method ?? "GET",
      body: typeof init?.body === "string" ? JSON.parse(init.body) : undefined,
    });
    if (url === "/cron/jobs") return json(jobs);
    if (url === "/cron/save") return json(jobs);
    if (url === "/cron/delete") return json([]);
    if (url === "/agents") return json([{ name: "default", wake: false }]);
    if (url === "/models") return json({ current: "m", models: ["m"] });
    if (url === "/skills") return json([]);
    return new Response("404", { status: 404 });
  }) as typeof globalThis.fetch;
  const restoreWindow = stubWindow();

  const parent = defineComponent({ setup: () => () => h(Tab, props) });
  const application = renderer.createApp(parent);
  application.provide(ssrContextKey, { modules: new Set<string>() });
  application.config.warnHandler = () => {};
  const rootNode = hostNode("#test");
  application.mount(rootNode);
  const state = (
    application._instance as unknown as { subTree: { component: { setupState: PaneState } } }
  ).subTree.component.setupState;

  const start = Date.now();
  while (
    !state.loaded &&
    state.editor === null &&
    !state.formError &&
    Date.now() - start < 1000
  ) {
    await new Promise((r) => setTimeout(r, 5));
    await nextTick();
  }
  await nextTick();

  return {
    state,
    root: rootNode,
    unmount: () => {
      application.unmount();
      globalThis.fetch = savedFetch;
      restoreWindow();
    },
  };
}

describe("the cron form pane, mounted", () => {
  it("create: opens empty, saves through POST /cron/save with expect_new, closes its pane", async () => {
    const { state, unmount } = await mountPane({ formJob: "" });
    assert.ok(state.editor, "the create form is on the pane");
    assert.equal(state.editor.creating, true);
    assert.equal(state.editor.draft.name, "");

    state.editor.draft.name = "nightly";
    state.editor.draft.schedule = "0 3 * * *";
    state.editor.draft.prompt = "do the thing";
    await state.commitEditor();
    await flush();

    const save = calls.find((c) => c.url === "/cron/save");
    assert.ok(save, "the save POST happened");
    assert.equal(save.method, "POST");
    const body = save.body as Record<string, unknown>;
    assert.equal(body.name, "nightly");
    assert.equal(body.schedule, "0 3 * * *");
    assert.equal(body.prompt, "do the thing");
    assert.equal(body.expect_new, true, "the create pane carries its intent");

    assert.ok(
      events.some((e) => e.type === CRONS_CHANGED_EVENT),
      "a mounted list is told to reload",
    );
    const close = events.find((e) => e.type === CRON_FORM_CLOSE_EVENT);
    assert.deepEqual(close?.detail, { name: "" }, "the create tab names its empty target");
    assert.equal(state.editor, null, "the form closed after the save");
    unmount();
  });

  it("edit: seeds the draft from the job's own row, saves the plain upsert, closes its pane", async () => {
    const { state, unmount } = await mountPane({ formJob: "backup" });
    assert.ok(state.editor, "the edit form is on the pane");
    await nextTick();
    assert.equal(state.editor.creating, false);
    assert.equal(state.editor.draft.name, "backup");
    assert.equal(state.editor.draft.schedule, "30 3 * * *");
    assert.equal(state.editor.draft.prompt, "the stored prompt");

    state.editor.draft.prompt = "the edited prompt";
    await state.commitEditor();
    await flush();

    const save = calls.find((c) => c.url === "/cron/save");
    const body = save!.body as Record<string, unknown>;
    assert.equal(body.name, "backup");
    assert.equal(body.prompt, "the edited prompt");
    assert.equal("expect_new" in body, false, "an edit keeps the plain upsert");
    const close = events.find((e) => e.type === CRON_FORM_CLOSE_EVENT);
    assert.deepEqual(close?.detail, { name: "backup" });
    assert.ok(events.some((e) => e.type === CRONS_CHANGED_EVENT));
    assert.equal(state.editor, null, "the form closed after the save");
    unmount();
  });

  it("an unknown job lands the load error in the pane, never a blank form", async () => {
    const { state, unmount } = await mountPane({ formJob: "ghost" });
    await nextTick();
    assert.equal(state.editor, null);
    assert.match(state.formError, /no cron job named "ghost"/);
    unmount();
  });

  it("delete: the armed confirm is two steps and the pane closes on the delete", async () => {
    const { state, unmount } = await mountPane({ formJob: "backup" });
    assert.ok(state.editor);
    await nextTick();
    await state.onDeleteFromEditor();
    assert.equal(state.editor!.armedDelete, true, "first click arms, writes nothing");
    assert.equal(calls.filter((c) => c.method === "POST").length, 0);
    await state.onDeleteFromEditor();
    await flush();
    const del = calls.find((c) => c.url === "/cron/delete");
    assert.ok(del, "the second click deletes");
    assert.deepEqual(del.body, { name: "backup" });
    const close = events.find((e) => e.type === CRON_FORM_CLOSE_EVENT);
    assert.deepEqual(close?.detail, { name: "backup" });
    assert.equal(state.editor, null);
    unmount();
  });

  it("cancel closes the pane - the list is what stands again", async () => {
    const { state, unmount } = await mountPane({ formJob: "backup" });
    assert.ok(state.editor);
    await nextTick();
    state.cancelEditor();
    await nextTick();
    const close = events.find((e) => e.type === CRON_FORM_CLOSE_EVENT);
    assert.deepEqual(close?.detail, { name: "backup" });
    unmount();
  });

  it("the list face still loads its own listing on the same component", async () => {
    const { state, unmount } = await mountPane({});
    const start = Date.now();
    while (!state.loaded && Date.now() - start < 1000) {
      await new Promise((r) => setTimeout(r, 5));
      await nextTick();
    }
    assert.equal(state.loaded, true, "the list face listed its jobs");
    assert.equal(state.formMode, false);
    assert.equal(calls.filter((c) => c.url === "/cron/jobs").length >= 1, true);
    unmount();
  });
});
