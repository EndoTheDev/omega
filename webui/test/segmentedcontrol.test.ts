// omega webui: THE SEGMENTED CONTROL WRAPPER - the foundation's SegmentedControl behind
// omega's band-painted options. Source contract first (the kit import, the wrapper API,
// no hand-drawn option, no key handler), then an SSR pass and a mounted pass that reads
// the radiogroup the kit renders and drives it with the pointer and the keyboard.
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
import { DELIVER_TARGETS } from "../../harness/cron/ui/edit.ts";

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
  takeRecords() {
    return [];
  }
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
    querySelectorAll: (selector: string) => findAll(node, (n) => matchesSimple(n, selector)),
    querySelector: (selector: string) => find(node, (n) => matchesSimple(n, selector)),
    compareDocumentPosition: (other: HostNode) => {
      if (other === node) return 0;
      const order: HostNode[] = [];
      const walk = (n: HostNode) => {
        order.push(n);
        for (const c of n.children) walk(c);
      };
      walk(docStub.documentElement);
      const a = order.indexOf(node);
      const b = order.indexOf(other);
      if (a < 0 || b < 0) return 1;
      return a < b ? 4 : 2;
    },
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
  Object.defineProperty(node, "firstElementChild", {
    configurable: true,
    get: () => node.children.find((c: HostNode) => c.nodeType === 1) ?? null,
  });
  Object.defineProperty(node, "nextElementSibling", {
    configurable: true,
    get: () => {
      const sib = node.parent?.children ?? [];
      const at = sib.indexOf(node);
      return at >= 0 ? (sib.slice(at + 1).find((c: HostNode) => c.nodeType === 1) ?? null) : null;
    },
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

// -- the wrapper contract ------------------------------------------------

const ui = (name: string): string => read(`../webui/app/components/ui/${name}.vue`);

const SEGMENTED = ui("SegmentedControl");
const CRON = read("../harness/cron/ui/CronJobs.vue");
const BOARD = read("../harness/kanban/ui/Board.vue");
const OBS = read("../harness/observability/ui/ObservabilityTab.vue");

const stripHtmlComments = (src: string): string => src.replace(/<!--[\s\S]*?-->/g, "");

const clickEvent = (node: HostNode): FakeEvent => {
  const event: FakeEvent = {
    key: "",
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
};

describe("the segmented control wrapper stands on the kit part", () => {
  it("renders the foundation's SegmentedControl, its item and its indicator", () => {
    const src = stripHtmlComments(SEGMENTED);
    assert.match(
      src,
      /import \{[\s\S]*SegmentedControl,[\s\S]*SegmentedControlIndicator,[\s\S]*SegmentedControlItem,[\s\S]*\} from "@ui-sdk\/vue\/segmented-control"/,
      "the behavior is the foundation's",
    );
    assert.match(src, /<SegmentedControl[\s\S]*?:aria-label="label"/, "the host label names the radiogroup");
    assert.match(src, /:value="modelValue \?\? undefined"/, "the controlled value; nothing checked when null");
    assert.match(src, /:disabled="disabled \|\| undefined"/, "disabled reaches the group");
    assert.match(src, /:orientation="orientation"/, "orientation reaches the group");
    assert.match(src, /@update:value="onValue"/, "the kit's value event is the wrapper's door");
    assert.match(src, /<SegmentedControlIndicator class="segmented-control-indicator" \/>/, "the sliding indicator rides the root");
    assert.match(
      src,
      /<SegmentedControlItem[\s\S]*?v-for="option in options"[\s\S]*?:value="option\.value"[\s\S]*?:disabled="option\.disabled \|\| undefined"/,
      "each option is the kit's item",
    );
    assert.match(src, /class="band-tool kit-tool segmented-control-item"/, "an option wears the band chip paint");
    assert.match(src, /emit\("update:modelValue", value\)/, "a pick leaves as the model update");
    assert.doesNotMatch(src, /<button[\s>]/, "no hand-drawn option");
    assert.doesNotMatch(src, /@keydown|@keyup/, "the kit owns the arrow keys and Enter/Space");
    assert.doesNotMatch(src, /tabindex="-1"/, "the kit's roving tab stop stays");
    assert.doesNotMatch(src, /<style scoped>/, "unscoped: a kit item renders its button and hidden radio");
    assert.match(src, /\.segmented-control \{[\s\S]*?position: relative;/, "the indicator measures against the root");
    assert.match(src, /var\(--segmented-control-indicator-left/, "the indicator reads the kit's measured box");
    assert.match(src, /\.segmented-control-item\[aria-checked="true"\]/, "the checked option is painted through the kit's state");
    assert.match(
      src,
      /\.segmented-control \.segmented-control-item\[aria-checked="true"\]:hover:not\(:disabled\):not\(\[aria-disabled="true"\]\) \{\s*background: transparent;/,
      "the kit hover paint never covers the checked indicator",
    );
    assert.doesNotMatch(src, /#[0-9a-fA-F]{3,8}(?![0-9a-zA-Z_-])|\b(?:rgba?|hsla?)\(/, "no literal color");
  });
});

describe("the two- and three-option choices ride the wrapper, never the kit directly", () => {
  for (const [name, src] of [
    ["CronJobs", CRON],
    ["Board", BOARD],
    ["ObservabilityTab", OBS],
  ] as const) {
    it(`${name} imports the wrapper and never the kit entry`, () => {
      assert.match(
        src,
        /import SegmentedControl from "~\/components\/ui\/SegmentedControl\.vue"/,
        `${name}: the wrapper is imported, never an auto-import global`,
      );
      assert.doesNotMatch(src, /@ui-sdk\/vue\/segmented-control/, `${name}: never the kit directly`);
    });
  }

  it("CronJobs: the job kind (2) and the deliver target (3) are segmented choices", () => {
    assert.match(
      CRON,
      /<SegmentedControl[\s\S]{0,240}label="kind"[\s\S]{0,240}:options="KIND_OPTIONS"[\s\S]{0,240}@update:model-value="setEditorKind"/,
      "the two-way kind choice",
    );
    assert.match(
      CRON,
      /<SegmentedControl[\s\S]{0,240}label="deliver"[\s\S]{0,240}:options="DELIVER_OPTIONS"[\s\S]{0,240}@update:model-value="setEditorDeliver"/,
      "the three-way deliver choice",
    );
    assert.match(CRON, /\{ value: "cron", label: "cron \(5-field\)" \}/, "kind keeps its cron value");
    assert.match(CRON, /\{ value: "interval", label: "interval" \}/, "kind keeps its interval value");
    assert.equal(DELIVER_TARGETS.length, 3, "deliver keeps its three targets");
    assert.match(CRON, /function setEditorKind\(value: string\): void/, "the pick lands through a typed setter");
    assert.match(CRON, /function setEditorDeliver\(value: string\): void/, "and so does the deliver pick");
  });

  it("Board: the band scope is a two-option segmented choice that renders only while a query runs", () => {
    assert.match(
      BOARD,
      /<SegmentedControl[\s\S]{0,120}v-if="filtering"[\s\S]{0,240}label="filter scope"[\s\S]{0,240}:model-value="scope"[\s\S]{0,240}:options="SCOPE_OPTIONS"[\s\S]{0,240}@update:model-value="setScope"/,
    );
    assert.match(BOARD, /\{ value: "board", label: "this board" \}/, "the scoped option keeps its name");
    assert.match(BOARD, /\{ value: "all", label: "all boards" \}/, "the mixed option keeps its name");
    assert.match(BOARD, /function setScope\(next: string\): void/, "the pick lands through one setter");
    assert.match(BOARD, /const SCOPE_OPTIONS = \[/, "the two scopes are data");
  });

  it("ObservabilityTab: the band scope is a two-option segmented choice, disabled with no open session", () => {
    assert.match(
      OBS,
      /<SegmentedControl[\s\S]{0,240}class="obs-scope"[\s\S]{0,240}label="log scope"[\s\S]{0,240}:model-value="allScope \? 'all' : 'session'"[\s\S]{0,240}:options="SCOPE_OPTIONS"[\s\S]{0,240}:disabled="!session"[\s\S]{0,240}@update:model-value="setScopeAll"/,
    );
    assert.match(OBS, /\{ value: "session", label: "this session" \}/, "the session option keeps its name");
    assert.match(OBS, /\{ value: "all", label: "all sessions" \}/, "the all-sessions option keeps its name");
    assert.match(OBS, /function setScopeAll\(next: string\): void/, "the pick lands through one setter");
  });
});

// -- the mounted half ---------------------------------------------------

const scopeOptions = [
  { value: "board", label: "this board" },
  { value: "all", label: "all boards" },
];

describe("the segmented control mounted", () => {
  it("renders the kit radiogroup with the checked option and emits the pick", async () => {
    const C = await load("SegmentedControl.vue");
    const html = await ssr(C, {
      label: "filter scope",
      modelValue: "board",
      class: "board-scope",
      options: scopeOptions,
    });
    assert.match(html, /role="radiogroup"/, "the kit renders the radiogroup root");
    assert.match(html, /aria-label="filter scope"/, "the host label names the group");
    assert.match(html, /class="[^"]*board-scope/, "the host class rides the root");
    assert.match(html, /role="radio"/, "an option is the kit's radio button");
    assert.match(html, /aria-checked="true"/, "the model option is checked");
    assert.match(html, /aria-checked="false"/, "the other option is not");
    assert.match(html, /this board/, "the option label renders");
    assert.match(html, /all boards/, "every option renders its label");
    assert.match(html, /segmented-control-indicator/, "the indicator rides the root");

    const m = mountBound(C, "board", (value) => ({
      label: "filter scope",
      modelValue: value,
      class: "board-scope",
      options: scopeOptions,
    }));
    const items = () => findAll(m.root, (n) => n.props.role === "radio");
    assert.equal(items().length, 2, "one radio button per option");
    assert.equal(items()[0]!.type, "button", "an option is a native button");
    assert.equal(items()[0]!.props.type, "button", "and a non-submitting one");
    assert.equal(String(items()[0]!.props["aria-checked"]), "true", "the model option starts checked");
    assert.equal(String(items()[1]!.props["aria-checked"]), "false");
    assert.match(textOf(items()[1]!), /all boards/, "the option renders its label");
    assert.equal(String(items()[0]!.props.tabindex), "0", "the checked option is the group's one tab stop");
    assert.equal(String(items()[1]!.props.tabindex), "-1", "the rest leave the tab order");

    await fire(items()[1]!, "onClick", clickEvent(items()[1]!));
    await settle();
    assert.deepEqual(m.emitted, ["all"], "a press emits the picked value");
    assert.equal(m.value(), "all", "the host model holds the pick");
    assert.equal(String(items()[1]!.props["aria-checked"]), "true", "the checked state follows the model");
    assert.equal(String(items()[0]!.props["aria-checked"]), "false", "and leaves the old option");
    m.unmount();
  });

  it("keeps the kit's keyboard law: one tab stop, arrows move and check, Enter/Space activate the focused option", async () => {
    const C = await load("SegmentedControl.vue");
    const m = mountBound(C, "one", (value) => ({
      label: "kind",
      modelValue: value,
      options: [
        { value: "one", label: "one" },
        { value: "two", label: "two" },
        { value: "three", label: "three" },
      ],
    }));
    const items = () => findAll(m.root, (n) => n.props.role === "radio");
    assert.equal(items().length, 3, "three options");
    assert.deepEqual(
      items().map((n) => String(n.props.tabindex)),
      ["0", "-1", "-1"],
      "one roving tab stop: Tab reaches the group once",
    );
    assert.ok(items().every((n) => n.type === "button"), "every option is a native button (Enter/Space fire its click)");

    await pressKey(items()[0]!, "ArrowRight");
    await settle();
    assert.deepEqual(m.emitted, ["two"], "ArrowRight moves to and checks the next option");
    await pressKey(items()[1]!, "ArrowDown");
    await settle();
    assert.deepEqual(m.emitted, ["two", "three"], "ArrowDown keeps walking the group");
    await pressKey(items()[2]!, "ArrowRight");
    await settle();
    assert.deepEqual(m.emitted, ["two", "three", "one"], "the loop wraps back to the first option");
    assert.equal(String(items()[0]!.props["aria-checked"]), "true", "the wrapped option is the checked one");

    // a native button turns Enter and Space into its click: the kit's press picks the item
    await fire(items()[1]!, "onClick", clickEvent(items()[1]!));
    await settle();
    assert.deepEqual(m.emitted, ["two", "three", "one", "two"], "an activation picks the focused option");
    m.unmount();
  });

  it("disabled blocks the pick and leaves the group inert", async () => {
    const C = await load("SegmentedControl.vue");
    const m = mountBound(C, "session", (value) => ({
      label: "log scope",
      modelValue: value,
      disabled: true,
      options: [
        { value: "session", label: "this session" },
        { value: "all", label: "all sessions" },
      ],
    }));
    const items = () => findAll(m.root, (n) => n.props.role === "radio");
    await fire(items()[1]!, "onClick", clickEvent(items()[1]!));
    await settle();
    assert.deepEqual(m.emitted, [], "a disabled group emits nothing");
    assert.equal(m.value(), "session", "the value stands");
    m.unmount();
  });
});
