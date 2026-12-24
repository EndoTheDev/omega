// omega webui: THE FIELD WRAPPERS - one per kind of field, each on one foundation part.
// Source contracts first (the kit import, no hand-drawn element, the emit wiring), then
// a mounted pass that reads the element the kit renders and presses each control.
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { createRenderer, createSSRApp, defineComponent, h, nextTick, ref, ssrContextKey } from "vue";
import { renderToString } from "vue/server-renderer";
import vue from "@vitejs/plugin-vue";
import { createServer, type ViteDevServer } from "vite";

const root = fileURLToPath(new URL("..", import.meta.url));
const repoRoot = fileURLToPath(new URL("../..", import.meta.url));
const read = (rel: string): string => readFileSync(join(root, rel), "utf8");

const ui = (name: string): string => read(`../webui/app/components/ui/${name}.vue`);

const kitInput = ui("KitInput");
const kitNumber = ui("KitNumber");
const kitTextarea = ui("KitTextarea");
const kitCheckbox = ui("KitCheckbox");
const kitSelect = ui("KitSelect");
const kitAutocomplete = ui("KitAutocomplete");

describe("the field wrappers stand on the kit parts", () => {
  it("KitInput is the foundation's Input", () => {
    assert.match(kitInput, /import \{ Input \} from "@ui-sdk\/vue\/input"/);
    assert.match(kitInput, /<Input[\s\S]*?:model-value="modelValue"/);
    assert.match(kitInput, /@update:model-value="onUpdate"/);
    assert.match(kitInput, /:disabled="disabled"/);
    assert.match(kitInput, /:read-only="readOnly"/);
    assert.match(kitInput, /v-bind="\$attrs"/, "class, type, placeholder and aria ride through");
    assert.match(kitInput, /emit\("update:modelValue", value\)/);
    assert.match(kitInput, /defineExpose\(\{ focus, contains \}\)/, "host code keeps its focus path");
    assert.doesNotMatch(kitInput, /<input[\s>]/);
  });

  it("KitNumber is the foundation's NumberInput and keeps a string draft", () => {
    assert.match(kitNumber, /from "@ui-sdk\/vue\/number-input"/);
    assert.match(kitNumber, /<NumberInput[\s\S]*?:model-value="numeric"/);
    assert.match(kitNumber, /:format="format"[\s\S]*?useGrouping: false/, "the field renders digits as typed");
    assert.match(kitNumber, /<NumberInputControl/);
    assert.match(kitNumber, /v-bind="\$attrs"/, "class and aria land on the control");
    assert.match(kitNumber, /emit\("update:modelValue", value === null \? "" : String\(value\)\)/);
    assert.doesNotMatch(kitNumber, /<input[\s>]/);
  });

  it("KitTextarea is the foundation's Textarea", () => {
    assert.match(kitTextarea, /import \{ Textarea \} from "@ui-sdk\/vue\/textarea"/);
    assert.match(kitTextarea, /<Textarea[\s\S]*?:model-value="modelValue"/);
    assert.match(kitTextarea, /@update:model-value="onUpdate"/);
    assert.match(kitTextarea, /:read-only="readOnly"/);
    assert.match(kitTextarea, /v-bind="\$attrs"/);
    assert.doesNotMatch(kitTextarea, /<textarea[\s>]/);
  });

  it("KitCheckbox is the foundation's Checkbox with the native checkbox contract", () => {
    assert.match(kitCheckbox, /import \{ Checkbox, CheckboxIndicator \} from "@ui-sdk\/vue\/checkbox"/);
    assert.match(kitCheckbox, /<Checkbox[\s\S]*?:checked="isChecked"/);
    assert.match(kitCheckbox, /@update:checked="onChecked"/);
    assert.match(kitCheckbox, /Array\.isArray\(props\.modelValue\)/, "an array model toggles its value");
    assert.match(kitCheckbox, /props\.modelValue\.includes\(props\.value as string\)/);
    assert.match(kitCheckbox, /emit\("update:modelValue", out\)/);
    assert.match(kitCheckbox, /<style>/, "unscoped: the kit renders two root nodes");
    assert.doesNotMatch(kitCheckbox, /<style scoped>/);
    assert.doesNotMatch(kitCheckbox, /<input[\s>]/);
  });

  it("KitSelect is the foundation's Select behind the chip seat", () => {
    assert.match(kitSelect, /from "@ui-sdk\/vue\/select"/);
    assert.match(kitSelect, /<Select[\s\S]{0,120}:items="items"/);
    assert.match(kitSelect, /<SelectTrigger[\s\S]{0,80}class="model-chip kit-tool"/);
    assert.match(kitSelect, /<SelectValue\s+class="chip-name"/);
    assert.match(kitSelect, /<SelectContent[\s\S]{0,80}class="model-pop"/);
    assert.match(kitSelect, /<SelectItem[\s\S]*?#render="sp"[\s\S]*?<li[\s\S]*?v-bind="sp\.props"/);
    assert.match(kitSelect, /emit\("update:modelValue", value\)/);
    assert.doesNotMatch(kitSelect, /<select[\s>]/);
    assert.doesNotMatch(kitSelect, /trigger\.value|defineExpose/, "no dead focus path in the wrapper");
  });

  it("KitAutocomplete is the foundation's Autocomplete", () => {
    assert.match(kitAutocomplete, /from "@ui-sdk\/vue\/autocomplete"/);
    assert.match(kitAutocomplete, /<Autocomplete[\s\S]*?:model-value="modelValue"/);
    assert.match(kitAutocomplete, /<AutocompleteInput/);
    assert.match(kitAutocomplete, /v-bind="\$attrs"[^>]*class="kit-autocomplete-input"/);
    assert.match(kitAutocomplete, /@update:model-value="onUpdate"/);
    assert.match(kitAutocomplete, /emit\("update:modelValue", value\)/);
    assert.match(kitAutocomplete, /<AutocompleteItem[\s\S]*?#render="sp"/, "the offered rows render as list items");
    assert.doesNotMatch(kitAutocomplete, /<input[\s>]/);
  });
});

// the migration law: no surface in the card's list draws a field by hand any more.
const SURFACES: string[] = [
  "../webui/app/components/chat/GateCard.vue",
  "../webui/app/components/chat/ModelSelect.vue",
  "../webui/app/components/chat/VerdictCard.vue",
  "../webui/app/components/nav/CommandPalette.vue",
  "../webui/app/components/settings/DesktopWindowField.vue",
  "../webui/app/components/settings/InstancesField.vue",
  "../webui/app/components/settings/ModelField.vue",
  "../webui/app/components/settings/ProvidersField.vue",
  "../webui/app/components/settings/SettingsTab.vue",
  "../webui/app/components/settings/YamlEditor.vue",
  "../webui/app/components/shell/SearchInput.vue",
  "../harness/agents/ui/AgentsPanel.vue",
  "../harness/browser/ui/BrowserTab.vue",
  "../harness/cron/ui/CronJobs.vue",
  "../harness/files/ui/FilesTab.vue",
  "../harness/kanban/ui/Board.vue",
  "../harness/kanban/ui/board/DetailDrawer.vue",
  "../harness/mcp/ui/McpServers.vue",
  "../harness/skills/ui/SkillsList.vue",
  "../harness/store/ui/AgentChatList.vue",
  "../harness/store/ui/InsightsTab.vue",
];

const strip = (src: string): string =>
  src
    .replace(/<!--[\s\S]*?-->/g, "")
    .replace(/<script[\s\S]*?<\/script>/g, "")
    .replace(/<style[\s\S]*?<\/style>/g, "");

describe("every field comes through its wrapper", () => {
  for (const rel of SURFACES) {
    const src = strip(read(rel));
    const name = rel.split("/").slice(-2).join("/");
    it(`${name} draws no raw field`, () => {
      assert.doesNotMatch(src, /<input[\s>]/, "no raw input");
      assert.doesNotMatch(src, /<textarea[\s>]/, "no raw textarea");
      assert.doesNotMatch(src, /<select[\s>]/, "no raw select");
      assert.doesNotMatch(src, /@ui-sdk\/vue\//, "the surface never imports the kit directly");
    });
  }

  it("the hidden file picker in the composer is the one non-field input left", () => {
    const composer = strip(read("../webui/app/components/chat/AppComposer.vue"));
    const raw = [...composer.matchAll(/<input\b[^>]*>/g)].map((m) => m[0]);
    assert.equal(raw.length, 1, "one raw input: the hidden file picker");
    assert.match(raw[0]!, /type="file"/);
    assert.doesNotMatch(composer, /<textarea[\s>]/, "no raw textarea");
    assert.doesNotMatch(composer, /<select[\s>]/, "no raw select");
  });

  it("the approval card's own-words field is the kit text field and keeps Enter", () => {
    const gate = read("../webui/app/components/chat/GateCard.vue");
    assert.match(gate, /<KitInput[\s\S]{0,320}v-model="draft"/);
    assert.match(gate, /@keyup\.enter="sendFollowup"/);
    assert.match(gate, /placeholder="what should happen instead"/);
    assert.match(gate, /aria-label="what should happen instead"/, "the field keeps its name for screen readers");
    assert.match(gate, /class="verdict-input"/, "the host look hook stays on the field");
    assert.match(gate, /v-if="error"[\s\S]{0,80}class="verdict-error" role="alert"|v-if="error"[\s\S]{0,80}class="verdict-error"/, "the error line stays");
  });

  it("the search fields ride the suggestions wrapper", () => {
    assert.match(read("../webui/app/components/shell/SearchInput.vue"), /<KitAutocomplete/);
    assert.match(read("../webui/app/components/nav/CommandPalette.vue"), /<KitAutocomplete/);
    assert.match(read("../harness/kanban/ui/Board.vue"), /<KitAutocomplete[\s\S]{0,200}v-model="query"/);
    assert.match(read("../harness/cron/ui/CronJobs.vue"), /<KitAutocomplete[\s\S]{0,400}v-model="editor\.draft\[f\.field\]"/);
  });
});

// the mounted half ---------------------------------------------------

interface HostNode {
  type: string;
  tagName: string;
  nodeType: number;
  props: Record<string, unknown>;
  children: HostNode[];
  text: string;
  parent: HostNode | null;
  style: Record<string, unknown>;
  listeners: Map<string, Array<(event: unknown) => void>>;
  attrs: Map<string, string>;
  value: string;
  focused: boolean;
  getAttribute(name: string): string | null;
  isConnected: boolean;
}

interface FakeEvent {
  key: string;
  altKey: boolean;
  ctrlKey: boolean;
  metaKey: boolean;
  shiftKey: boolean;
  defaultPrevented: boolean;
  preventDefault(): void;
  stopPropagation(): void;
  composedPath(): unknown[];
  target: unknown;
  currentTarget: unknown;
}

// the kit's ref bindings read the element's nodeType; its popup reads isConnected,
// closest and the document; its controls read getAttribute and focus
const fakeNodeGlobal = {
  ELEMENT_NODE: 1,
  TEXT_NODE: 3,
  COMMENT_NODE: 8,
  DOCUMENT_NODE: 9,
  DOCUMENT_FRAGMENT_NODE: 11,
};
(globalThis as Record<string, unknown>)["Node"] ??= fakeNodeGlobal;

class FakeElement {}
class FakeHTMLElement extends FakeElement {}
class FakeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}

const docEvents = new Map<string, Array<(event: unknown) => void>>();
const windowStub = {
  addEventListener: () => {},
  removeEventListener: () => {},
  innerWidth: 1280,
  innerHeight: 800,
  devicePixelRatio: 1,
  visualViewport: {
    width: 1280,
    height: 800,
    offsetTop: 0,
    offsetLeft: 0,
    addEventListener: () => {},
    removeEventListener: () => {},
  },
};

const docStub = {
  defaultView: windowStub,
  addEventListener: (name: string, fn: (event: unknown) => void) => {
    const list = docEvents.get(name) ?? [];
    list.push(fn);
    docEvents.set(name, list);
  },
  removeEventListener: (name: string, fn: (event: unknown) => void) => {
    const list = docEvents.get(name) ?? [];
    const at = list.indexOf(fn);
    if (at >= 0) list.splice(at, 1);
  },
  activeElement: null as HostNode | null,
  createElement: (type: string) => hostNode(type),
  documentElement: null as HostNode | null,
  body: null as HostNode | null,
  scrollingElement: null as HostNode | null,
  querySelector: () => null,
  querySelectorAll: () => [],
  hasFocus: () => true,
  getSelection: () => null,
};

const globalStubs = globalThis as Record<string, unknown>;
globalStubs["HTMLElement"] ??= FakeHTMLElement;
globalStubs["Element"] ??= FakeElement;
globalStubs["SVGElement"] ??= FakeElement;
for (const name of [
  "HTMLFieldSetElement",
  "HTMLInputElement",
  "HTMLButtonElement",
  "HTMLTextAreaElement",
  "HTMLSelectElement",
  "HTMLFormElement",
  "HTMLDivElement",
  "HTMLSpanElement",
  "HTMLLIElement",
  "HTMLUListElement",
]) {
  globalStubs[name] ??= FakeHTMLElement;
}
globalStubs["document"] ??= docStub;
globalStubs["window"] ??= windowStub;
globalStubs["navigator"] ??= { userAgent: "node", platform: "Linux", maxTouchPoints: 0 };
globalStubs["getComputedStyle"] ??= () =>
  new Proxy(
    { getPropertyValue: () => "", getPropertyPriority: () => "" } as Record<string | symbol, unknown>,
    { get: (target, key) => (key in target ? target[key] : "") },
  );
globalStubs["ResizeObserver"] ??= FakeObserver;
globalStubs["MutationObserver"] ??= FakeObserver;
globalStubs["IntersectionObserver"] ??= FakeObserver;
globalStubs["requestAnimationFrame"] ??= (cb: (time: number) => void) =>
  setTimeout(() => cb(Date.now()), 0);
globalStubs["cancelAnimationFrame"] ??= (id: number) => clearTimeout(id);
globalStubs["matchMedia"] ??= () => ({
  matches: false,
  addEventListener: () => {},
  removeEventListener: () => {},
  addListener: () => {},
  removeListener: () => {},
});

function matchesSimple(node: HostNode, selector: string): boolean {
  for (const part of selector.split(",").map((s) => s.trim())) {
    if (!part) continue;
    const m = part.match(/^([a-zA-Z][\w-]*)?(?:\[([\w-]+)(?:="([^"]*)")?\])?$/);
    if (!m) continue;
    const [, tag, name, value] = m;
    if (!tag && !name) continue;
    if (tag && node.tagName !== tag.toUpperCase()) continue;
    if (name) {
      const got = node.getAttribute(name);
      if (got === null) continue;
      if (value !== undefined && got !== value) continue;
    }
    return true;
  }
  return false;
}

function hostNode(type: string): HostNode {
  const nodeType = type === "#text" ? 3 : type === "#comment" ? 8 : 1;
  const listeners = new Map<string, Array<(event: unknown) => void>>();
  const node: HostNode = Object.assign(Object.create(FakeHTMLElement.prototype) as HostNode, {
    type,
    tagName: type.toUpperCase(),
    nodeType,
    props: {},
    children: [],
    text: "",
    parent: null,
    style: {
      setProperty: () => {},
      removeProperty: () => {},
      getPropertyValue: () => "",
      getPropertyPriority: () => "",
    },
    listeners,
    attrs: new Map<string, string>(),
    focused: false,
  });
  let fieldValue = "";
  Object.defineProperty(node, "value", {
    configurable: true,
    enumerable: true,
    get: () => fieldValue,
    set: (next: unknown) => {
      fieldValue = String(next ?? "");
    },
  });
  Object.assign(node, {
    ownerDocument: docStub,
    form: null,
    defaultValue: "",
    selectionStart: null,
    getAttribute: (name: string) => {
      const own = node.attrs.get(name);
      if (own !== undefined) return own;
      const prop = node.props[name];
      return prop !== undefined && prop !== null && typeof prop !== "function" && typeof prop !== "object"
        ? String(prop)
        : null;
    },
    setAttribute: (name: string, value: unknown) => {
      node.attrs.set(name, String(value));
    },
    removeAttribute: (name: string) => {
      node.attrs.delete(name);
    },
    hasAttribute: (name: string) => node.attrs.has(name) || node.props[name] !== undefined,
    toggleAttribute: (name: string, force?: boolean) => {
      const on = force ?? !node.attrs.has(name);
      if (on) node.attrs.set(name, "");
      else node.attrs.delete(name);
    },
    getRootNode: () => docStub,
    isContentEditable: false,
    scrollTop: 0,
    scrollLeft: 0,
    addEventListener: (name: string, fn: (event: unknown) => void) => {
      const list = listeners.get(name) ?? [];
      list.push(fn);
      listeners.set(name, list);
    },
    dispatchEvent: () => true,
    removeEventListener: (name: string, fn: (event: unknown) => void) => {
      const list = listeners.get(name) ?? [];
      const at = list.indexOf(fn);
      if (at >= 0) list.splice(at, 1);
    },
    contains: (other: unknown) => {
      let cur = other as HostNode | null;
      while (cur) {
        if (cur === node) return true;
        cur = cur.parent;
      }
      return false;
    },
    matches: (selector: string) => matchesSimple(node, selector),
    closest: (selector: string) => {
      let cur: HostNode | null = node;
      while (cur) {
        if (cur.tagName && matchesSimple(cur, selector)) return cur;
        cur = cur.parent;
      }
      return null;
    },
    focus: () => {
      node.focused = true;
      docStub.activeElement = node;
    },
    blur: () => {
      node.focused = false;
      if (docStub.activeElement === node) docStub.activeElement = null;
    },
    select: () => {},
    setSelectionRange: () => {},
    scrollIntoView: () => {},
    scrollTo: () => {},
    getBoundingClientRect: () => ({
      top: 0,
      left: 0,
      bottom: 20,
      right: 100,
      width: 100,
      height: 20,
      x: 0,
      y: 0,
    }),
    getClientRects: () => [],
  });
  Object.defineProperty(node, "parentElement", {
    configurable: true,
    get: () => (node.parent && node.parent.nodeType === 1 ? node.parent : null),
  });
  Object.defineProperty(node, "isConnected", {
    configurable: true,
    get: () => {
      let cur: HostNode | null = node;
      while (cur) {
        if (cur === docStub.body || cur === docStub.documentElement) return true;
        cur = cur.parent;
      }
      return false;
    },
  });
  return node;
}
docStub.documentElement = hostNode("html");
docStub.body = hostNode("body");
docStub.scrollingElement = docStub.documentElement;

const renderer = createRenderer<HostNode, HostNode>({
  createElement: (type) => hostNode(type),
  createText: (text) => Object.assign(hostNode("#text"), { text }),
  createComment: (text) => Object.assign(hostNode("#comment"), { text }),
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

function find(node: HostNode, pred: (n: HostNode) => boolean): HostNode | null {
  if (pred(node)) return node;
  for (const c of node.children) {
    const hit = find(c, pred);
    if (hit) return hit;
  }
  return null;
}

function findAll(node: HostNode, pred: (n: HostNode) => boolean, out: HostNode[] = []): HostNode[] {
  if (pred(node)) out.push(node);
  for (const c of node.children) findAll(c, pred, out);
  return out;
}

function textOf(node: HostNode): string {
  return [node.text, ...node.children.map(textOf)].join("").trim();
}

let server: ViteDevServer | null = null;
const viteCacheDir = mkdtempSync(join(tmpdir(), "omega-kitfields-vite-"));

const vueBase = vue() as {
  name: string;
  transform: { handler: (code: string, id: string, opts: unknown) => unknown };
};
const vueOrig = vueBase.transform.handler;
vueBase.transform = {
  ...vueBase.transform,
  handler(code: string, id: string, opts: unknown) {
    const next = id.endsWith(".vue") ? { ...(opts as object), ssr: false } : opts;
    return vueOrig.call(this, code, id, next);
  },
};

before(async () => {
  server = await createServer({
    root: root.replace(/\/$/, ""),
    configFile: false,
    logLevel: "silent",
    plugins: [vueBase],
    cacheDir: viteCacheDir,
    optimizeDeps: { noDiscovery: true },
    server: { middlewareMode: true, hmr: false, fs: { allow: [repoRoot] } },
    appType: "custom",
    resolve: { alias: { "~": root.replace(/\/$/, "") + "/app" } },
  });
});

after(async () => {
  await server?.close();
  rmSync(viteCacheDir, { recursive: true, force: true });
});

async function load(name: string): Promise<unknown> {
  const id = "/@fs/" + repoRoot.replace(/\/$/, "") + "/webui/app/components/ui/" + name;
  return (await server!.ssrLoadModule(id)).default;
}

async function ssr(
  component: unknown,
  props: Record<string, unknown>,
  slots?: Record<string, () => unknown>,
): Promise<string> {
  return renderToString(createSSRApp({ render: () => h(component as never, props, slots as never) }));
}

function appFor(parent: unknown): { root: HostNode; unmount: () => void } {
  const app = renderer.createApp(parent as never);
  app.provide(ssrContextKey, { modules: new Set<string>() });
  app.config.warnHandler = () => {};
  app.config.errorHandler = () => {};
  const rootNode = hostNode("#test");
  docStub.body!.children.push(rootNode);
  rootNode.parent = docStub.body;
  docStub.activeElement = null;
  app.mount(rootNode);
  return {
    root: rootNode,
    unmount: () => {
      app.unmount();
      const at = docStub.body!.children.indexOf(rootNode);
      if (at >= 0) docStub.body!.children.splice(at, 1);
      rootNode.parent = null;
      docStub.activeElement = null;
    },
  };
}

function mount(
  component: unknown,
  props: Record<string, unknown>,
  slots?: Record<string, () => unknown>,
): { root: HostNode; unmount: () => void } {
  const parent = defineComponent({
    setup: () => () => h(component as never, props, slots as never),
  });
  return appFor(parent);
}

function mountBound(
  component: unknown,
  initial: string,
  props: (value: string) => Record<string, unknown>,
): { root: HostNode; unmount: () => void; value: () => string; emitted: string[] } {
  const model = ref(initial);
  const emitted: string[] = [];
  const parent = defineComponent({
    setup: () => () =>
      h(component as never, {
        ...props(model.value),
        "onUpdate:modelValue": (value: string) => {
          emitted.push(value);
          model.value = value;
        },
      }),
  });
  return { ...appFor(parent), value: () => model.value, emitted };
}

const settle = async (): Promise<void> => {
  await nextTick();
  await new Promise((resolve) => setTimeout(resolve, 15));
  await nextTick();
};

const hasClass = (node: HostNode, name: string): boolean =>
  typeof node.props.class === "string" && node.props.class.split(/\s+/).includes(name);

function keyEvent(node: HostNode, key: string): FakeEvent {
  const event: FakeEvent = {
    key,
    altKey: false,
    ctrlKey: false,
    metaKey: false,
    shiftKey: false,
    defaultPrevented: false,
    preventDefault() {
      event.defaultPrevented = true;
    },
    stopPropagation: () => {},
    composedPath: () => [node],
    target: node,
    currentTarget: node,
  };
  return event;
}

// a keydown bubbles from the focused element up to the document, where the kit dismisses
async function pressKey(node: HostNode, key: string): Promise<void> {
  const event = keyEvent(node, key);
  let current: HostNode | null = node;
  while (current) {
    event.currentTarget = current;
    for (const fn of current.listeners.get("keydown") ?? []) fn(event);
    const handler = current.props.onKeydown;
    for (const fn of Array.isArray(handler) ? handler : [handler]) {
      if (typeof fn === "function") fn(event);
    }
    current = current.parent;
  }
  event.currentTarget = docStub;
  for (const fn of docEvents.get("keydown") ?? []) fn(event);
  await nextTick();
}

async function typeInto(node: HostNode, text: string): Promise<void> {
  node.value = text;
  const event = keyEvent(node, "");
  const handler = node.props.onInput;
  for (const fn of Array.isArray(handler) ? handler : [handler]) {
    if (typeof fn === "function") fn(event);
  }
  await nextTick();
}

async function fire(
  node: HostNode,
  key: "onInput" | "onClick" | "onChange",
  event: unknown,
): Promise<void> {
  // a browser writes the element's value before the input event reaches its listeners
  if (key === "onInput") {
    const target = (event as { target?: { value?: string } }).target;
    if (target && typeof target.value === "string") {
      (node as unknown as { value: string }).value = target.value;
    }
  }
  const native = key === "onInput" ? "input" : key === "onClick" ? "click" : "change";
  const listeners = node.listeners.get(native) ?? [];
  for (const fn of listeners) {
    if (typeof fn === "function") fn(event);
  }
  const handler = node.props[key];
  const list = Array.isArray(handler) ? handler : [handler];
  for (const fn of list) {
    if (typeof fn === "function") await fn(event);
  }
  await nextTick();
}

describe("the wrappers mounted", () => {
  it("KitInput renders the native input with its attrs and emits the typed value", async () => {
    const C = await load("KitInput.vue");
    const emitted: string[] = [];
    const m = mount(C, {
      modelValue: "hello",
      class: "setting-input",
      "aria-label": "name",
      placeholder: "type a name",
      "onUpdate:modelValue": (v: string) => emitted.push(v),
    });
    const input = find(m.root, (n) => n.type === "input");
    assert.ok(input, "the kit renders the native input");
    assert.equal(input!.props.value, "hello");
    assert.equal(input!.props["aria-label"], "name");
    assert.equal(input!.props.placeholder, "type a name");
    assert.match(String(input!.props.class), /setting-input/, "the host class rides the kit input");
    await fire(input!, "onInput", { target: { value: "renamed" } });
    assert.deepEqual(emitted, ["renamed"], "typing leaves through update:modelValue");
    m.unmount();
  });

  it("KitInput carries the disabled and read-only states to the input", async () => {
    const C = await load("KitInput.vue");
    const m = mount(C, { modelValue: "", disabled: true, readOnly: true });
    const input = find(m.root, (n) => n.type === "input");
    assert.equal(input!.props.disabled, true, "disabled reaches the native input");
    assert.equal(input!.props.readonly, true, "read-only reaches the native input");
    m.unmount();
  });

  it("KitTextarea renders the native textarea and passes rows and the value", async () => {
    const C = await load("KitTextarea.vue");
    const emitted: string[] = [];
    const m = mount(C, {
      modelValue: "line one",
      rows: "3",
      "aria-label": "body",
      "onUpdate:modelValue": (v: string) => emitted.push(v),
    });
    const ta = find(m.root, (n) => n.type === "textarea");
    assert.ok(ta, "the kit renders the native textarea");
    assert.equal(ta!.props.rows, "3");
    assert.equal(ta!.props["aria-label"], "body");
    await fire(ta!, "onInput", { target: { value: "line two" } });
    assert.deepEqual(emitted, ["line two"]);
    m.unmount();
  });

  it("KitNumber maps a string draft onto the kit number and back", async () => {
    const C = await load("KitNumber.vue");
    const emitted: string[] = [];
    const m = mount(C, {
      modelValue: "7",
      min: 0,
      class: "setting-input",
      "aria-label": "max turns",
      "onUpdate:modelValue": (v: string) => emitted.push(v),
    });
    const input = find(m.root, (n) => n.props["data-slot"] === "number-input-control");
    assert.ok(input, "the kit renders its number control");
    assert.equal(String(input!.props.value), "7", "the string draft reaches the kit as a number");
    assert.match(String(input!.props.class), /setting-input/, "the host class lands on the control");
    assert.equal(input!.props["aria-label"], "max turns");
    await fire(input!, "onInput", { target: { value: "12" } });
    assert.deepEqual(emitted, ["12"], "the edit leaves as the host's string draft");
    await fire(input!, "onInput", { target: { value: "" } });
    assert.deepEqual(emitted, ["12", ""], "an empty field stays empty (the inherit state)");
    m.unmount();

    const raw = mount(C, { modelValue: "8098" });
    const control = find(raw.root, (n) => n.props["data-slot"] === "number-input-control");
    const field = (
      control as unknown as {
        __vueParentComponent?: {
          parent?: { type?: { name?: string }; props?: Record<string, unknown> };
        };
      }
    ).__vueParentComponent?.parent;
    assert.equal(field?.type?.name, "NumberInput");
    assert.deepEqual(
      field?.props?.format,
      { useGrouping: false },
      "the wrapper hands NumberInput an ungrouped format",
    );
    assert.equal(
      String(control!.props.value),
      "8098",
      "a port reads as the digits typed, never the grouped 8,098",
    );
    raw.unmount();
  });

  it("KitCheckbox renders the kit checkbox button and emits a boolean", async () => {
    const C = await load("KitCheckbox.vue");
    const emitted: Array<boolean | string[]> = [];
    const m = mount(C, {
      modelValue: false,
      "aria-label": "tool trust",
      "onUpdate:modelValue": (v: boolean | string[]) => emitted.push(v),
    });
    const button = find(m.root, (n) => n.props.role === "checkbox");
    assert.ok(button, "the kit renders its button role=checkbox");
    assert.equal(button!.props["aria-checked"], "false");
    assert.equal(button!.props["aria-label"], "tool trust");
    assert.match(String(button!.props.class), /kit-checkbox/);
    await fire(button!, "onClick", { preventDefault: () => {}, stopPropagation: () => {} });
    assert.deepEqual(emitted, [true], "a press turns the boolean on");
    m.unmount();
  });

  it("KitCheckbox toggles an array model by its value", async () => {
    const C = await load("KitCheckbox.vue");
    const emitted: Array<boolean | string[]> = [];
    const m = mount(C, {
      modelValue: ["a"],
      value: "b",
      "onUpdate:modelValue": (v: boolean | string[]) => emitted.push(v),
    });
    const button = find(m.root, (n) => n.props.role === "checkbox");
    assert.equal(button!.props["aria-checked"], "false", "a value outside the array is unchecked");
    await fire(button!, "onClick", { preventDefault: () => {}, stopPropagation: () => {} });
    assert.deepEqual(emitted, [["a", "b"]], "a press adds the value");
    const on = mount(C, {
      modelValue: ["a", "b"],
      value: "b",
      "onUpdate:modelValue": (v: boolean | string[]) => emitted.push(v),
    });
    const onButton = find(on.root, (n) => n.props.role === "checkbox");
    assert.equal(onButton!.props["aria-checked"], "true", "a value inside the array is checked");
    await fire(onButton!, "onClick", { preventDefault: () => {}, stopPropagation: () => {} });
    assert.deepEqual(emitted.at(-1), ["a"], "a press removes the value");
    m.unmount();
    on.unmount();
  });

  it("KitSelect renders the chip, the hidden name and the kit trigger", async () => {
    const C = await load("KitSelect.vue");
    const emitted: string[] = [];
    const props = {
      modelValue: "b",
      label: "window in days",
      class: "insights-days",
      options: [
        { value: "a", label: "7 days" },
        { value: "b", label: "30 days" },
        { value: "c", label: "all time" },
      ],
      "onUpdate:modelValue": (v: string) => emitted.push(v),
    };
    const html = await ssr(C, props);
    assert.match(html, /class="model-select band-select kit-select"[^>]*class="[^"]*insights-days"?|class="[^"]*insights-days/, "the host class rides the root");
    assert.match(html, /role="combobox"/, "the trigger is a combobox");
    assert.match(html, /aria-expanded="false"/, "the closed state is announced");
    assert.match(html, /aria-label="window in days"/, "the host name reaches the trigger");
    assert.match(html, /class="chip-name"[^>]*>30 days</, "the selected label shows in the chip");
    assert.match(html, /class="chev"/, "the chip carries its chevron");
    assert.match(html, /class="kit-select-label"[^>]*>window in days</, "the accessible name is in the page");

    const m = mount(C, props);
    const rootSel = find(m.root, (n) => String(n.props.class ?? "").includes("model-select"));
    assert.ok(rootSel, "the wrapper root carries the shared select classes");
    const trigger = find(m.root, (n) => n.props.role === "combobox");
    assert.ok(trigger, "the kit trigger renders");
    assert.equal(trigger!.props["aria-expanded"], "false", "a mounted closed select is aria-expanded false");
    assert.match(textOf(trigger!), /30 days/, "the chip shows the current option");
    m.unmount();
  });

  it("KitSelect falls back to the raw value when no option matches", async () => {
    const C = await load("KitSelect.vue");
    const html = await ssr(C, {
      modelValue: "ghost",
      label: "board",
      options: [{ value: "main", label: "main" }],
    });
    assert.match(html, /class="chip-name"[^>]*>ghost</, "an unknown value still renders as its own label");
  });

  it("KitAutocomplete renders the combobox field with its attrs and emits the typed value", async () => {
    const C = await load("KitAutocomplete.vue");
    const emitted: string[] = [];
    const props = {
      modelValue: "ali",
      placeholder: "Search chats",
      class: "search-field",
      "aria-label": "Search chats",
      "onUpdate:modelValue": (v: string) => emitted.push(v),
    };
    const html = await ssr(C, props);
    assert.match(html, /role="combobox"/, "the field is a combobox");
    assert.match(html, /aria-label="Search chats"/, "the host name reaches the field");
    assert.match(html, /placeholder="Search chats"/);
    assert.match(html, /class="[^"]*search-field/, "the host class lands on the input");
    assert.match(html, /aria-expanded="false"/, "the closed state is announced");
    assert.match(html, /aria-autocomplete="list"/);

    const m = mount(C, props);
    const input = find(m.root, (n) => n.type === "input");
    assert.ok(input, "the kit renders the native input");
    assert.equal(input!.props.value, "ali");
    await fire(input!, "onInput", { target: { value: "vera" } });
    assert.deepEqual(emitted, ["vera"], "typing leaves through update:modelValue");
    m.unmount();
  });

  it("KitAutocomplete offers options while typing when the host passes items", async () => {
    const C = await load("KitAutocomplete.vue");
    const html = await ssr(C, {
      modelValue: "",
      label: "assignee",
      items: [
        { value: "cody", label: "cody", hint: "worker" },
        { value: "vera", label: "vera" },
      ],
    });
    // closed by default: the list is not in the page until the primitive opens it
    assert.doesNotMatch(html, /role="option"/, "a closed suggestions list renders no rows");
    assert.match(html, /role="combobox"/);
    const src = kitAutocomplete;
    assert.match(src, /:items="kitItems"/, "the options are handed to the primitive as data");
    assert.match(
      src,
      /const keywords = \[option\.value, option\.hint \?\? "", \.\.\.\(option\.keywords \?\? \[\]\)\]/,
      "the kit filters label + keywords only, so the value and the hint ride the keywords",
    );
    assert.match(
      src,
      /keywords: Array\.isArray\(item\.keywords\) \? item\.keywords\.map\(String\) : \[\]/,
      "the rendered row carries the keywords too",
    );
    assert.match(src, /v-if="options\.length"/, "no options, no popup - a search filtering its own list stays plain");
    assert.match(src, /function rowsOf\(entries: readonly unknown\[\] \| undefined\)/, "the filtered list is rendered through the kit's items");
  });
});

describe("the wrappers keep the kit's keyboard law", () => {
  it("KitSelect opens on ArrowDown, walks arrows/Home/End, picks on Enter and hands focus back on Escape", async () => {
    const C = await load("KitSelect.vue");
    const m = mountBound(C, "b", (value) => ({
      modelValue: value,
      label: "window in days",
      options: [
        { value: "a", label: "7 days" },
        { value: "b", label: "30 days" },
        { value: "c", label: "all time" },
      ],
    }));
    const trigger = () => find(m.root, (n) => n.props.role === "combobox");
    const popup = () => find(docStub.body!, (n) => hasClass(n, "model-pop"));
    const rows = () => (popup() ? findAll(popup()!, (n) => n.props.role === "option") : []);
    const highlighted = () => rows().find((row) => row.attrs.has("data-highlighted"));

    assert.ok(trigger(), "the kit trigger renders");
    assert.equal(String(trigger()!.props["aria-expanded"]), "false");
    assert.equal(rows().length, 0, "no rows while closed");

    await pressKey(trigger()!, "ArrowDown");
    await settle();
    assert.equal(String(trigger()!.props["aria-expanded"]), "true", "ArrowDown opens the list");
    assert.equal(rows().length, 3, "the list renders the three options");
    assert.equal(textOf(highlighted() ?? rows()[0]!), "30 days", "the current value starts highlighted");
    assert.equal(docStub.activeElement, highlighted(), "the highlighted row owns focus (one row at a time)");

    await pressKey(highlighted()!, "ArrowDown");
    await settle();
    assert.equal(textOf(highlighted()!), "all time", "ArrowDown moves the highlight down");
    await pressKey(highlighted()!, "ArrowUp");
    await settle();
    assert.equal(textOf(highlighted()!), "30 days", "ArrowUp moves it back");
    await pressKey(highlighted()!, "Home");
    await settle();
    assert.equal(textOf(highlighted()!), "7 days", "Home jumps to the first row");
    await pressKey(highlighted()!, "End");
    await settle();
    assert.equal(textOf(highlighted()!), "all time", "End jumps to the last row");

    await pressKey(highlighted()!, "Enter");
    await settle();
    assert.deepEqual(m.emitted, ["c"], "Enter picks the highlighted row and emits its value");
    assert.equal(m.value(), "c", "the host model holds the picked value");
    assert.equal(String(trigger()!.props["aria-expanded"]), "false", "a pick closes the list");
    assert.equal(rows().length, 0, "the popup leaves the page");
    assert.equal(docStub.activeElement, trigger(), "a pick hands focus back to the chip");

    await pressKey(trigger()!, "ArrowDown");
    await settle();
    assert.equal(textOf(highlighted()!), "all time", "a reopened list highlights the new value");
    await pressKey(highlighted()!, "Escape");
    await settle();
    assert.equal(String(trigger()!.props["aria-expanded"]), "false", "Escape closes the list");
    assert.equal(rows().length, 0, "the popup leaves the page on Escape");
    assert.equal(docStub.activeElement, trigger(), "Escape hands focus back to the chip");
    assert.deepEqual(m.emitted, ["c"], "Escape picks nothing");
    m.unmount();
  });

  it("KitAutocomplete matches an option by its hint and its value, and Escape keeps the typed text", async () => {
    const C = await load("KitAutocomplete.vue");
    const m = mountBound(C, "", (value) => ({
      modelValue: value,
      "aria-label": "agent",
      items: [
        { value: "cody", label: "cody", hint: "worker of the factory" },
        { value: "vera", label: "vera", hint: "reviewer of the cards" },
        { value: "agent-7", label: "Worker", hint: "runs the jobs" },
      ],
    }));
    const input = find(m.root, (n) => n.type === "input");
    const popup = () => find(docStub.body!, (n) => hasClass(n, "kit-autocomplete-pop"));
    const rows = () => (popup() ? findAll(popup()!, (n) => n.type === "li") : []);

    assert.ok(input, "the kit renders the native input");
    assert.equal(String(input!.props["aria-expanded"]), "false");

    // a word of the hint, not of the label: the kit filters label + keywords only
    await typeInto(input!, "factory");
    await settle();
    assert.equal(String(input!.props["aria-expanded"]), "true", "typing opens the suggestions");
    assert.ok(popup(), "the popup renders on the page");
    assert.equal(rows().length, 1, "the hint word matches the one option whose label does not carry it");
    assert.match(textOf(rows()[0]!), /cody/);
    assert.match(textOf(rows()[0]!), /worker of the factory/);

    // the raw value matches too, where the label differs
    await typeInto(input!, "agent-7");
    await settle();
    assert.equal(rows().length, 1, "the value matches an option whose label differs");
    assert.match(textOf(rows()[0]!), /Worker/);

    await pressKey(input!, "Escape");
    await settle();
    assert.equal(String(input!.props["aria-expanded"]), "false", "Escape closes the suggestions");
    assert.equal(popup() ?? null, null, "the popup leaves the page");
    assert.equal(m.value(), "agent-7", "the typed text stays the value");
    m.unmount();
  });
});
