// omega webui: THE TOGGLE PILL - one switch, built on the foundation's Switch through
// SwitchControl. Source pins first (the kit import, the adapter wiring, the hosts' one
// click), then a mounted pass that reads the kit's role=switch button and presses it.
import { after, before, describe, it, test } from "node:test";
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
const viteCacheDir = mkdtempSync(join(tmpdir(), "omega-togglepill-vite-"));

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

const ui = (name: string): string => read(`app/components/ui/${name}.vue`);

const PILL = ["app", "components", "ui", "TogglePill.vue"] as const;
const SWITCH = ui("SwitchControl");
const stripHtmlComments = (src: string): string => src.replace(/<!--[\s\S]*?-->/g, "");

// every host that renders the shared pill
const HOSTS: { name: string; path: readonly string[]; apply: string }[] = [
  { name: "RegistryList", path: ["app", "components", "RegistryList.vue"], apply: 'emit("toggle"' },
  { name: "ModulesSection", path: ["app", "components", "settings", "ModulesSection.vue"], apply: "commitModuleToggle(" },
  { name: "CronJobs", path: ["../harness/cron/ui/CronJobs.vue"], apply: "apply(j" },
  { name: "McpServers", path: ["../harness/mcp/ui/McpServers.vue"], apply: "apply(s" },
];

// fnBody slices one `function <name>(.) {.
function fnBody(src: string, name: string): string {
  const start = src.indexOf(`function ${name}(`);
  assert.notEqual(start, -1, `the host carries a ${name} handler`);
  const open = src.indexOf("{", start);
  let depth = 0;
  for (let i = open; i < src.length; i += 1) {
    if (src[i] === "{") depth += 1;
    else if (src[i] === "}") {
      depth -= 1;
      if (depth === 0) return src.slice(open, i + 1);
    }
  }
  throw new Error(`unterminated ${name} body`);
}

const count = (haystack: string, needle: string): number =>
  haystack.split(needle).length - 1;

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

// the pill: one activation, one intent -----------------------------

test("the pill is the kit's Switch through SwitchControl", () => {
  const src = stripHtmlComments(read(PILL.join("/")));
  assert.match(src, /import SwitchControl from "\.\/SwitchControl\.vue"/, "the switch is the kit's, through the one wrapper");
  assert.match(src, /<SwitchControl[\s\S]*?class="toggle-pill"/, "the pill class stays on the switch face");
  assert.match(src, /<SwitchControl[\s\S]*?:class="\{ on: state \}"/, "the host's on-class paint hook stays");
  assert.match(src, /<SwitchControl[\s\S]*?:checked="state"/, "the host's live state is the controlled value");
  assert.match(src, /<SwitchControl[\s\S]*?:disabled="disabled"/, "disabled reaches the kit switch");
  assert.match(src, /<SwitchControl[\s\S]*?:aria-label="accessibleName"/, "the composed name is the switch's accessible name");
  assert.match(src, /<SwitchControl[\s\S]*?:title="accessibleName"/, "the tooltip is the same composed name");
  assert.match(src, /@update:checked="emit\('click'\)"/, "the kit's flip is the single intent");
  assert.equal(count(src, "emit('click')"), 1, "exactly one activation emit - never a double-fire");
  assert.ok(!src.includes("<button"), "no hand-drawn switch element survives");
  assert.ok(!src.includes("<style"), "no look of its own: SwitchControl paints the kit switch");
  assert.match(src, /hint\?: string/, "the hint prop stays a hint");

  const sw = stripHtmlComments(SWITCH);
  assert.match(sw, /import \{ Switch, SwitchThumb \} from "@ui-sdk\/vue\/switch"/, "SwitchControl is the foundation's Switch");
  assert.match(sw, /<Switch[\s\S]*?:checked="checked"/, "the wrapper feeds the kit the checked state");
  assert.match(sw, /<SwitchThumb class="switch-control-thumb" \/>/, "the knob is the kit's thumb part");
  assert.match(sw, /\.switch-control\[aria-checked="true"\] \{[^}]*background: var\(--accent\)/, "the ON paint is the accent token");
});

test("the pill carries no armed state, no confirm label and no checked prop (the two-click and stale-arm shapes are structurally dead)", () => {
  const src = read(PILL.join("/"));
  assert.ok(!src.includes("confirmLabel"), "no confirm-label prop: a host cannot relabel the button into a question");
  assert.ok(!/armed\s*[?:]/.test(src), "no armed prop / armed-aria branch");
  assert.ok(!src.includes("armed:"), "no armed class binding");
  assert.ok(!src.includes("checked: boolean"), "no checked prop on the pill: the stale-arm trap stays structurally dead");
  for (const prop of ["state: boolean", "label: string", "hint?: string", "disabled?: boolean"]) {
    assert.ok(src.includes(prop), `the pill declares ${prop}`);
  }
});

test("keyboard parity: the kit Switch is the native button, so Tab reaches it and Enter/Space fire the same single switch", () => {
  const src = read(PILL.join("/"));
  // a native <button> is focusable and fires click on Enter/Space. Any keydown handler
  // could double-fire (key + click), so there must be none.
  assert.ok(!src.includes("@keydown") && !src.includes("@keyup"), "no key handler rides the switch");
  assert.ok(!src.includes('tabindex="-1"'), "the switch stays focusable (no negative tabindex)");
  const sw = read("app/components/ui/SwitchControl.vue");
  assert.ok(!sw.includes("@keydown") && !sw.includes("@keyup"), "the wrapper adds no key handler either: the kit owns Enter/Space");
  assert.ok(!sw.includes('tabindex="-1"'), "and never removes the switch from the tab order");
});

test("the consequence text rides the accessible name and the title, it is never a gate", () => {
  const src = stripHtmlComments(read(PILL.join("/")));
  // (0.17.1 release gate, finding A2): `:aria-label="label"` alone won the accessible
  // name while the consequence rode `title` only - hover-only, so a screen reader never
  // heard it. One composed name now feeds BOTH attributes (they cannot drift), and it
  // carries the label.
  assert.match(src, /:aria-label="accessibleName"/, "the aria is the composed name, not the bare label");
  assert.match(src, /:title="accessibleName"/, "the tooltip is the same composed name (hover text unchanged)");
  assert.ok(!src.includes(':aria-label="label"'), "the bare-label aria cannot come back");
  assert.match(src, /props\.hint \? `\$\{props\.label\} - \$\{props\.hint\}` : props\.label/, "the name folds the hint in when there is one");
  assert.ok(!src.includes('aria-label="armed'), "no armed aria branch");
  // the hint is still only a hint: it never gates the activation
  assert.equal(count(src, "emit('click')"), 1, "one activation emit, hint or no hint");
});

// the hosts: one activation, one write -----------------------------

for (const host of HOSTS) {
  test(`${host.name}: one activation is one write (no arm branch, no confirm gate)`, () => {
    const src = read(host.path.join("/"));
    const body = fnBody(src, "onToggle").replace(/\/\/[^\n]*/g, "");
    assert.ok(!body.includes("armed"), "the handler carries no arm branch");
    // exactly one application site.
    assert.equal(count(body, host.apply), 1, `exactly one write per activation (${host.apply})`);
    const usage = src.slice(src.indexOf("<TogglePill"), src.indexOf("/>", src.indexOf("<TogglePill")));
    assert.ok(!usage.includes(":armed"), "the host passes no armed prop");
    assert.ok(!usage.includes("confirm-label"), "the host passes no confirm label");
    assert.match(usage, /@click="onToggle\(/, "the pill's single click is the handler");
  });
}

test("the armed confirm notes are gone from every host (no row note waits on a second click)", () => {
  const hosts = HOSTS.map((h) => ({ ...h, src: read(h.path.join("/")) }));
  for (const host of hosts) {
    assert.ok(!host.src.includes("click again to confirm"), `${host.name}: no "click again" copy`);
    assert.ok(!host.src.includes('"confirm apply to'), `${host.name}: no armed confirm aria`);
    assert.ok(!host.src.includes("registry-confirm"), `${host.name}: no armed confirm note element`);
  }
});

test("the busy lock survives: a stacked click cannot overlap two writes", () => {
  for (const host of HOSTS) {
    const src = read(host.path.join("/"));
    const body = fnBody(src, "onToggle");
    assert.match(body, /busy(\.value)?\s*!==\s*null/, `${host.name}: the in-flight gate is still first in the handler`);
  }
});

test("the no-toggle row still refuses: its row emits nothing, one click or two", () => {
  // the default agent's switch is GONE rather than locked.
  const src = read("app/components/RegistryList.vue");
  const body = fnBody(src, "onToggle");
  assert.match(body, /if \(r\.noToggle\) return;/, "a no-toggle row never writes");
  assert.ok(src.includes('v-if="toggleable && !r.noToggle"'), "and it renders no pill at all");
  assert.ok(!src.includes("toggle-locked"), "the locked pill is dead, not parked");
});

test("the consequence text is still reachable: the two informed hosts pass it as a hint", () => {
  const registry = read("app/components/RegistryList.vue");
  assert.match(registry, /:hint="toggleHint\(r\)"/, "registry rows hint the exclusion consequence");
  assert.match(registry, /registryNote\(props\.kind/, "the hint is the pinned registryNote text");
  assert.ok(!registry.includes("^disable .*?"), "no call site strips a confirm prefix any more");
  const extensions = read("app/components/settings/ModulesSection.vue");
  assert.match(extensions, /:hint="rowHint\(row\)"/, "module rows hint the dependents law");
  assert.match(extensions, /toggleNote\(asModuleRow\(row\)/, "the hint is the pinned toggleNote text");
  assert.ok(!extensions.includes("^disable .*?"), "no call site strips a confirm prefix any more");
});

// the switch mounted -------------------------------------------------

describe("the switch mounted on the kit", () => {
  it("renders the kit's role=switch button with the host's name, state and classes", async () => {
    const C = await load("TogglePill.vue");
    const html = await ssr(C, {
      state: true,
      label: "disable files",
      hint: "also disables its tools",
      class: "registry-toggle reg-row-ctrl",
    });
    assert.match(html, /role="switch"/, "the kit renders its switch role");
    assert.match(html, /aria-checked="true"/, "the state is the switch's checked state");
    assert.match(html, /aria-label="disable files - also disables its tools"/, "the composed name carries the hint");
    assert.match(html, /title="disable files - also disables its tools"/, "the tooltip is the same composed name");
    assert.match(html, /class="[^"]*registry-toggle/, "the host class rides the switch button");
    assert.match(html, /class="[^"]*\bon\b/, "the on class rides the switch while on");
    assert.match(html, /class="[^"]*switch-control/, "the switch paint is SwitchControl's");
    assert.match(html, /class="[^"]*toggle-pill/, "the pill hook stays on the switch face");
  });

  it("one press is one click intent; the host's state flips the switch; disabled blocks it", async () => {
    const C = await load("TogglePill.vue");
    const model = ref(false);
    const isDisabled = ref(false);
    const clicks: boolean[] = [];
    const parent = defineComponent({
      setup: () => () =>
        h(C as never, {
          state: model.value,
          label: "disable files",
          disabled: isDisabled.value,
          class: "registry-toggle",
          onClick: () => {
            clicks.push(true);
            model.value = !model.value;
          },
        }),
    });
    const m = appFor(parent);
    const button = () => find(m.root, (n) => n.props.role === "switch");
    assert.ok(button(), "the kit switch button renders");
    assert.equal(button()!.type, "button", "the switch is a native button (Tab reaches it, Enter/Space fire its click)");
    assert.equal(String(button()!.props["aria-checked"]), "false", "off at rest");
    assert.match(String(button()!.props.class), /\bregistry-toggle\b/, "the host class rides the button");

    await fire(button()!, "onClick", clickEvent(button()!));
    await settle();
    assert.equal(clicks.length, 1, "one press is one intent");
    assert.equal(model.value, true, "the host flipped its own state");
    assert.equal(String(button()!.props["aria-checked"]), "true", "the switch follows the host state");
    assert.match(String(button()!.props.class), /\bon\b/, "the on class follows the host state");

    isDisabled.value = true;
    await settle();
    assert.notEqual(button()!.props.disabled, undefined, "a disabled switch is a disabled native button (the browser dispatches no click)");
    assert.equal(String(button()!.props["aria-disabled"]), "true", "and announces its disabled state");
    assert.equal(clicks.length, 1, "no further intent while disabled");
    assert.equal(model.value, true, "and the state stands");
    m.unmount();
  });
});
