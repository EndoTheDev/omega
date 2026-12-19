// omega webui: the shared YAML editor - the parse check, the shared save path, and a
// real mount of the component (compiled through vite, rendered server-side: the suite
// has no DOM, and the point is that the SFC itself renders, not that a regex matches).
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import {
  createRenderer,
  createSSRApp,
  defineComponent,
  h,
  nextTick,
  ref,
  ssrContextKey,
  type Ref,
} from "vue";
import { renderToString } from "vue/server-renderer";
import vue from "@vitejs/plugin-vue";
import { createServer, type ViteDevServer } from "vite";

import { faultLine, saveYamlText, yamlFault } from "../app/composables/yaml.ts";

const EDITOR = "app/components/settings/YamlEditor.vue";
const editorSource = readFileSync(new URL(`../${EDITOR}`, import.meta.url), "utf8");

// config.yaml's own shape: nested maps, lists, a masked secret, a bool and a number
const CONFIG_DOC = [
  "provider:",
  "  model_name: local-model",
  "  api_key: \"****\"",
  "  host: http://127.0.0.1:11434",
  "server:",
  "  bind:",
  "    - 127.0.0.1:8098",
  "  public_hosts:",
  "    - localhost:3000",
  "approvals:",
  "  mode: \"off\"",
  "  monitor: 5",
  "compaction:",
  "  enabled: true",
  "",
].join("\n");

// --- the parse check -----------------------------------------------------------

test("a real config document parses clean - the check never blocks a legitimate save", async () => {
  assert.equal(await yamlFault(CONFIG_DOC), null);
});

test("a broken document answers ONE row naming the line", async () => {
  const line = await yamlFault("provider:\n  model_name: x\n   bad: indent\n");
  assert.ok(line, "a structural fault is reported");
  assert.ok(!String(line).includes("\n"), "the fault is one row, never a parse dump");
  assert.match(String(line), /^line \d+: /, "the row names the line to go fix");
});

test("a duplicate key is a fault - the last one would silently win", async () => {
  const line = await yamlFault("server:\n  port: 8098\n  port: 8099\n");
  assert.equal(line, "line 3: Map keys must be unique");
});

test("a tab indent is a fault, named where it starts", async () => {
  assert.equal(await yamlFault("server:\n\tport: 8098\n"), "line 2: Tabs are not allowed as indentation");
});

test("an empty or blank document is a fault, the host's refusal said up front", async () => {
  for (const text of ["", "   \n\n"]) {
    assert.equal(await yamlFault(text), "the document is empty");
  }
});

test("shapes the host accepts stay accepted (multi-document, flow style, block scalar)", async () => {
  for (const text of [
    "---\na: 1\n---\nb: 2\n",
    "a: {b: 1, c: [1, 2]}\n",
    "desc: |\n  line one\n  - not a list\n",
    "a: it's fine\n",
  ]) {
    assert.equal(await yamlFault(text), null, `no false fault for ${JSON.stringify(text)}`);
  }
});

test("faultLine flattens a host sentence too - one row, no snippet", () => {
  assert.equal(
    faultLine(new Error("parse config.yaml: yaml: line 4: did not find expected key")),
    "parse config.yaml: yaml: line 4: did not find expected key",
  );
  assert.equal(faultLine(new Error("bad:\n  more: context")), "bad:");
});

// --- the shared save path ------------------------------------------------------

test("the edit reaches the writer exactly as typed, and the save answers no line", async () => {
  const written: string[] = [];
  const edited = CONFIG_DOC.replace("monitor: 5", "monitor: 30");
  const result = await saveYamlText(edited, async (text) => {
    written.push(text);
    return { ok: true };
  });
  assert.deepEqual(written, [edited], "the writer gets the edited text, once");
  assert.equal(result.saved, true);
  assert.equal(result.line, null);
  assert.deepEqual(result.value, { ok: true });
});

test("a document that will not parse never reaches the writer", async () => {
  let calls = 0;
  const result = await saveYamlText("server: [unclosed\n", async () => {
    calls += 1;
    return null;
  });
  assert.equal(calls, 0, "no broken file is ever written");
  assert.equal(result.saved, false);
  assert.ok(result.line && !result.line.includes("\n"), "one row, and it is the fault");
});

test("a refused write answers the host's sentence as one row and stays unsaved", async () => {
  const result = await saveYamlText(CONFIG_DOC, async () => {
    throw new Error("config save failed: 400 parse config.yaml: line 3: bad indent\nsecond row");
  });
  assert.equal(result.saved, false);
  assert.equal(result.line, "config save failed: 400 parse config.yaml: line 3: bad indent");
});

// --- the component renders in isolation ---------------------------------------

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

const viteCacheDir = mkdtempSync(join(tmpdir(), "omega-yamleditor-vite-"));

async function module() {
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
  const loaded = await bounded(
    "vite ssrLoadModule of the yaml editor",
    server.ssrLoadModule(`/${EDITOR}`),
  );
  return loaded.default;
}

async function mount(props: Record<string, unknown>) {
  return await renderToString(createSSRApp(await module(), props));
}

// --- the save in flight --------------------------------------------------------
// The suite has no DOM, so the mounted component gets a node host of its own: enough
// for a real v-model round-trip (type, save, type again), no rendering to look at.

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

// vite serves this SFC in its SSR build: it reaches for the SSR context at setup and
// carries no client render function, so the host provides the context and drops the
// "missing render" warning.

test("a keystroke during the save round-trip stays dirty - the writer took the document in flight", async () => {
  const Editor = await module();
  const doc = ref(CONFIG_DOC);
  const written: string[] = [];
  let release: (value: unknown) => void = () => {};
  const answer = new Promise((resolve) => {
    release = resolve;
  });

  const parent = defineComponent({
    setup() {
      return () =>
        h(Editor, {
          modelValue: doc.value,
          label: "config.yaml",
          writer: (text: string) => {
            written.push(text);
            return answer;
          },
          "onUpdate:modelValue": (text: string) => {
            doc.value = text;
          },
        });
    },
  });

  const app = renderer.createApp(parent);
  app.provide(ssrContextKey, { modules: new Set<string>() });
  app.config.warnHandler = () => {};
  app.mount(hostNode("#test"));

  const editor = (
    app._instance as unknown as {
      subTree: {
        component: {
          exposed: unknown;
          setupState: { onInput: (event: { target: { value: string } }) => void };
        };
      };
    }
  ).subTree.component;
  const api = editor.exposed as {
    save: () => Promise<void>;
    dirty: Ref<boolean>;
    error: Ref<string | null>;
  };
  const type = (text: string) => editor.setupState.onInput({ target: { value: text } });

  const inFlight = CONFIG_DOC.replace("monitor: 5", "monitor: 30");
  const typedLater = CONFIG_DOC.replace("monitor: 5", "monitor: 45");

  type(inFlight);
  await nextTick();
  assert.equal(api.dirty.value, true, "an edit is dirty before the save is asked for");

  const flight = api.save();
  type(typedLater);
  await nextTick();
  release({ ok: true });
  await flight;
  await nextTick();

  assert.deepEqual(written, [inFlight], "the writer got the document that was in flight, once");
  assert.equal(api.error.value, null, "a save that went through shows no fault");
  assert.equal(
    api.dirty.value,
    true,
    "the trailing keystrokes are not on disk, so the editor stays dirty",
  );
  assert.match(doc.value, /monitor: 45/, "the parent still holds what the user last typed");

  await api.save();
  assert.deepEqual(written, [inFlight, typedLater], "and the next save takes the rest");
  assert.equal(api.dirty.value, false, "only then is the editor clean");
  app.unmount();
});

test("applyText is an edit, not a refetch - spliced text stays unsaved until the next save", async () => {
  const Editor = await module();
  const doc = ref(CONFIG_DOC);
  const written: string[] = [];

  const parent = defineComponent({
    setup() {
      return () =>
        h(Editor, {
          modelValue: doc.value,
          label: "config.yaml",
          writer: (text: string) => {
            written.push(text);
            return Promise.resolve({ ok: true });
          },
          "onUpdate:modelValue": (text: string) => {
            doc.value = text;
          },
        });
    },
  });

  const app = renderer.createApp(parent);
  app.provide(ssrContextKey, { modules: new Set<string>() });
  app.config.warnHandler = () => {};
  app.mount(hostNode("#test"));

  const api = (
    app._instance as unknown as {
      subTree: { component: { exposed: unknown } };
    }
  ).subTree.component.exposed as {
    save: () => Promise<void>;
    applyText: (next: string) => void;
    dirty: Ref<boolean>;
  };

  const spliced = `${CONFIG_DOC}  spliced: true\n`;
  api.applyText(spliced);
  await nextTick();

  assert.equal(doc.value, spliced, "the parent holds the spliced document");
  assert.equal(
    api.dirty.value,
    true,
    "the splice is an edit: what the file holds is still the old document",
  );

  await api.save();
  assert.deepEqual(written, [spliced], "the next save carries the spliced text");
  assert.equal(api.dirty.value, false, "and only then is it clean");
  app.unmount();
});

after(async () => {
  await server?.close();
  rmSync(viteCacheDir, { recursive: true, force: true });
});

test("the editor mounts alone and renders the document in one labelled textarea", async () => {
  const html = await mount({ modelValue: CONFIG_DOC, label: "config.yaml" });
  assert.match(html, /class="yaml-editor/, "the component's own root");
  assert.match(html, /aria-label="config.yaml"/, "the textarea carries the editor's name");
  assert.match(html, /<textarea[^>]*>provider:\n {2}model_name: local-model\n/, "the document is the textarea's text");
  assert.match(html, /yaml-editor-label[^>]*>config\.yaml</, "the head names the document");
  assert.ok(!/unsaved/.test(html), "a clean document carries no dirty mark");
});

test("a writer prop turns on the save row; without one the editor is a viewer", async () => {
  const withWriter = await mount({ modelValue: CONFIG_DOC, writer: async () => ({}) });
  assert.match(withWriter, /class="[^"]*yaml-editor-save"/, "the shared path is reachable from the UI");
  assert.match(withWriter, /ctrl\+enter saves/, "the keyboard door is named");
  assert.ok(!/readonly/.test(withWriter), "an editable document is editable");

  const viewer = await mount({ modelValue: CONFIG_DOC });
  assert.ok(!/yaml-editor-save/.test(viewer), "no writer, no save affordance");
  assert.match(viewer, /<textarea[^>]*readonly/, "a document the tab cannot write reads only");
});

test("the editor is YAML text, not a form: one textarea and no widgets", async () => {
  const html = await mount({ modelValue: CONFIG_DOC, writer: async () => ({}) });
  assert.equal(html.match(/<textarea/g)?.length, 1, "exactly one editor field");
  assert.ok(!/<input|<select|<form/i.test(html), "no schema-driven widget in sight");
});

test("the component saves through the shared path and never touches the network itself", () => {
  assert.match(editorSource, /import \{ saveYamlText, type YamlWriter \} from "\.\.\/\.\.\/composables\/yaml"/);
  assert.match(editorSource, /await saveYamlText\(text, props\.writer\)/, "the shared path gets the text the editor captured");
  assert.ok(!/fetch\(|XMLHttpRequest/.test(editorSource), "the writer prop is the only door out");
  assert.match(editorSource, /emit\("update:modelValue", text\)/, "the edit leaves as the parent's text");
});
