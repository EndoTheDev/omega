// omega webui: the overlay kit wrappers - the menu, the window that asks, the dialog, the
// popover and the fading message. Source contracts first (each wrapper stands on the
// foundation's part and every surface goes through the wrapper), then a mounted pass on
// the fake DOM the toggle-pill test uses: the open surfaces render their kit roles and
// Escape reaches the no-change answer.
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { createRenderer, defineComponent, h, nextTick, ref, ssrContextKey } from "vue";
import vue from "@vitejs/plugin-vue";
import { createServer, type ViteDevServer } from "vite";

const root = fileURLToPath(new URL("..", import.meta.url));
const repoRoot = fileURLToPath(new URL("../..", import.meta.url));
const read = (rel: string): string => readFileSync(join(root, rel), "utf8");

const wrappers = {
  context: read("app/components/ui/ContextMenu.vue"),
  alert: read("app/components/ui/KitAlertDialog.vue"),
  dialog: read("app/components/ui/KitDialog.vue"),
  popover: read("app/components/ui/KitPopover.vue"),
  toast: read("app/components/ui/KitToast.vue"),
};

const surfaces = [
  "app/app.vue",
  "app/components/DockPane.vue",
  "app/components/ChatTab.vue",
  "app/components/chat/ModelSwitchDialog.vue",
  "app/components/nav/CommandPalette.vue",
  "app/components/settings/SettingsTab.vue",
  "app/components/settings/UpdatesSection.vue",
  "app/components/settings/ModelField.vue",
  "app/components/shell/MobileDrawer.vue",
  "app/components/shell/StatusBar.vue",
  "app/components/shell/NotificationToasts.vue",
  "app/components/shell/MenuBar.vue",
  "../harness/kanban/ui/Board.vue",
  "../harness/kanban/ui/board/DetailDrawer.vue",
  "../harness/skills/ui/SkillsList.vue",
  "../harness/notifications/ui/NotificationsPanel.vue",
  "../harness/store/ui/AgentChatList.vue",
];

describe("the overlay wrappers stand on the foundation's parts", () => {
  it("ContextMenu is the foundation's Menu, store-fed, anchored at the click point", () => {
    assert.match(wrappers.context, /from "@ui-sdk\/vue\/menu"/);
    for (const part of ["Menu", "MenuContent", "MenuItem", "MenuCheckboxItem", "MenuSeparator"]) {
      assert.ok(wrappers.context.includes(part), `ContextMenu uses the kit's ${part}`);
    }
    assert.match(wrappers.context, /<Menu[\s\S]{0,200}:open="contextMenuOpen"/);
    assert.match(wrappers.context, /<MenuContent[\s\S]{0,160}:anchor="anchor"/, "opens at the click point");
    assert.doesNotMatch(wrappers.context, /role="menu"/, "the role comes from the kit, never hand-drawn");
    assert.match(wrappers.context, /contextMenuCaption/, "the anchored menus keep their caption line");
    assert.match(wrappers.context, /installContentMenuFallback\(\)/);
  });

  it("KitAlertDialog is the foundation's AlertDialog: modal, Escape is cancel, focus returns", () => {
    assert.match(wrappers.alert, /from "@ui-sdk\/vue\/alert-dialog"/);
    for (const part of ["AlertDialog", "AlertDialogBackdrop", "AlertDialogContent", "AlertDialogTitle", "AlertDialogDescription"]) {
      assert.ok(wrappers.alert.includes(part), `KitAlertDialog uses ${part}`);
    }
    assert.doesNotMatch(wrappers.alert, /role="alertdialog"/, "the role comes from the kit");
    assert.match(wrappers.alert, /:initial-focus="initialFocus"/, "focus starts inside the open window");
    assert.match(wrappers.alert, /initialFocus: "content"/, "a dialog element, not a primary button");
    assert.match(wrappers.alert, /@update:open="onOpen"/);
    assert.match(wrappers.alert, /if \(!open\) emit\("cancel"\)/, "Escape answers with the no-change choice");
    assert.match(wrappers.alert, /@open-change-complete="onComplete"/, "focus returns on the kit's close-complete seam");
    assert.match(
      wrappers.alert,
      /\.kit-alert-dialog \{[\s\S]{0,160}width: fit-content;[\s\S]{0,80}height: fit-content;/,
      "the box sizes to its content - a fixed box with inset 0 must not stretch to the viewport",
    );
    assert.match(wrappers.alert, /background: var\(--scrim\)/, "the veil is the registered scrim token, in both themes");
    assert.match(wrappers.alert, /returnFocus\?: FocusTarget/, "an opener the surface replaced can name its return target");
  });

  it("KitDialog is the foundation's Dialog with an in-place (inline) mode for drawers", () => {
    assert.match(wrappers.dialog, /from "@ui-sdk\/vue\/dialog"/);
    for (const part of ["Dialog", "DialogContent", "DialogBackdrop", "DialogTitle"]) {
      assert.ok(wrappers.dialog.includes(part), `KitDialog uses ${part}`);
    }
    assert.match(wrappers.dialog, /:modal="modal"/);
    assert.match(wrappers.dialog, /:close-on-outside-press="closeOnOutsidePress"/);
    assert.match(wrappers.dialog, /:persistent-elements="persistentElements"/);
    assert.match(wrappers.dialog, /:inline="inline"/);
    assert.match(wrappers.dialog, /if \(!open\) emit\("close"\)/);
    assert.doesNotMatch(
      wrappers.dialog,
      /\.kit-dialog-surface\[popover\]/,
      "no centring rule on every surface - a surface that places itself (the command palette) keeps its place",
    );
    assert.match(wrappers.dialog, /'kit-dialog-centered': centered/, "the centred box is opt-in");
    assert.match(
      wrappers.dialog,
      /\.kit-dialog-centered\[popover\] \{[\s\S]{0,160}width: fit-content;[\s\S]{0,80}height: fit-content;/,
      "the centred box fits its content",
    );
    assert.match(wrappers.dialog, /@open-change-complete="onComplete"/, "focus returns on the kit's close-complete seam");
    assert.match(wrappers.dialog, /returnFocus\?: FocusTarget/);
  });

  it("KitPopover is the foundation's Popover, anchored beside its mark", () => {
    assert.match(wrappers.popover, /from "@ui-sdk\/vue\/popover"/);
    assert.match(wrappers.popover, /<Popover[\s\S]{0,200}:open="open"/);
    assert.match(wrappers.popover, /<PopoverContent[\s\S]{0,220}:anchor="anchor"/);
    assert.match(wrappers.popover, /:side="side"[\s\S]{0,120}:align="align"[\s\S]{0,120}:side-offset="sideOffset"/);
    assert.match(wrappers.popover, /if \(!open\) emit\("close"\)/);
    assert.match(wrappers.popover, /PopoverTrigger/, "a mark inside the wrapper is the kit's own trigger");
    assert.match(
      wrappers.popover,
      /<PopoverTrigger v-if="\$slots\.trigger">[\s\S]{0,180}<slot\s+name="trigger"\s+:props="tp\.props"/,
      "the #trigger slot receives the kit's trigger props",
    );
  });

  it("KitToast is the foundation's Toast: region, toast, close, leaving animation", () => {
    assert.match(wrappers.toast, /from "@ui-sdk\/vue\/toast"/);
    for (const part of ["ToastRegion", "Toast", "ToastClose", "createToaster"]) {
      assert.ok(wrappers.toast.includes(part), `KitToast uses ${part}`);
    }
    assert.match(wrappers.toast, /createToaster<KitToastItem>\(\{ duration: Infinity \}\)/, "the store keeps the dwell");
    assert.match(wrappers.toast, /toaster\.dismiss\(t\.id\)/, "a removed store row leaves the kit region");
    assert.match(wrappers.toast, /emit\("dismiss", item \? item\.key : id\)/, "a kit close answers the store");
  });
});

describe("the surfaces go through the wrappers, never the kit directly", () => {
  it("no surface imports @ui-sdk/vue directly", () => {
    for (const rel of surfaces) {
      const src = read(rel);
      assert.doesNotMatch(src, /@ui-sdk\/vue/, `${rel} uses a ui/ wrapper, not the kit`);
    }
  });

  it("the right-click menu, the dialogs and the toast all ride their wrappers", () => {
    const app = read("app/app.vue");
    assert.match(app, /<KitAlertDialog[\s\S]{0,160}title="Delete session\?"/);
    assert.match(read("app/components/chat/ModelSwitchDialog.vue"), /<KitAlertDialog\b/);
    assert.match(read("app/components/settings/UpdatesSection.vue"), /<KitAlertDialog\b/);
    const detail = read("../harness/kanban/ui/board/DetailDrawer.vue");
    assert.match(detail, /<KitDialog\b[\s\S]{0,120}inline/);
    assert.match(detail, /<KitAlertDialog\b[\s\S]{0,160}confirm card delete/);
    assert.match(detail, /return-focus="\.drawer-delete"/, "the confirm returns focus to the delete button it replaced");
    assert.match(read("app/components/nav/CommandPalette.vue"), /<KitDialog\b/);
    assert.match(read("app/components/shell/MobileDrawer.vue"), /<KitDialog\b[\s\S]{0,120}inline/);
    assert.match(read("app/components/shell/StatusBar.vue"), /<KitPopover\b[\s\S]{0,300}content-class="health-pop"/);
    assert.match(read("app/components/shell/NotificationToasts.vue"), /<KitToast\b/);
  });

  it("the hand-drawn role menus are gone from the tree", () => {
    for (const rel of [
      "app/components/ui/ContextMenu.vue",
      "app/components/DockPane.vue",
      "app/components/settings/SettingsTab.vue",
    ]) {
      assert.doesNotMatch(read(rel), /role="menu"/, `${rel} leaves the menu role to the kit`);
    }
    assert.match(read("app/components/DockPane.vue"), /openRows\(rows, \{/);
    assert.match(read("app/components/settings/SettingsTab.vue"), /openContextMenu\(/);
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
  focused: boolean;
  value: string;
  ownerDocument: unknown;
  getAttribute(name: string): string | null;
  setAttribute(name: string, value: unknown): void;
  removeAttribute(name: string): void;
  hasAttribute(name: string): boolean;
  toggleAttribute(name: string, force?: boolean): void;
  addEventListener(name: string, fn: (event: unknown) => void): void;
  removeEventListener(name: string, fn: (event: unknown) => void): void;
  dispatchEvent(event: unknown): boolean;
  contains(other: unknown): boolean;
  matches(selector: string): boolean;
  closest(selector: string): HostNode | null;
  querySelector(selector: string): HostNode | null;
  querySelectorAll(selector: string): HostNode[];
  append(...nodes: unknown[]): void;
  focus(): void;
  blur(): void;
  getBoundingClientRect(): { top: number; left: number; bottom: number; right: number; width: number; height: number; x: number; y: number };
  isConnected: boolean;
}

const globalStubs = globalThis as Record<string, unknown>;
globalStubs["Node"] ??= { ELEMENT_NODE: 1, TEXT_NODE: 3, COMMENT_NODE: 8, DOCUMENT_NODE: 9, DOCUMENT_FRAGMENT_NODE: 11 };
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
const winEvents = new Map<string, Array<(event: unknown) => void>>();
const windowStub = {
  addEventListener: (name: string, fn: (event: unknown) => void) => {
    const list = winEvents.get(name) ?? [];
    list.push(fn);
    winEvents.set(name, list);
  },
  removeEventListener: (name: string, fn: (event: unknown) => void) => {
    const list = winEvents.get(name) ?? [];
    const at = list.indexOf(fn);
    if (at >= 0) list.splice(at, 1);
  },
  innerWidth: 1280,
  innerHeight: 800,
  devicePixelRatio: 1,
  getComputedStyle: (el: unknown) =>
    new Proxy(
      { getPropertyValue: () => "", getPropertyPriority: () => "" } as Record<string | symbol, unknown>,
      { get: (target, key) => (key in target ? target[key] : "") },
    ),
  visualViewport: { width: 1280, height: 800, offsetTop: 0, offsetLeft: 0, addEventListener: () => {}, removeEventListener: () => {} },
  document: null as unknown,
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
  querySelector: (selector: string) =>
    selector === "body" ? docStub.body : selector === "html" ? docStub.documentElement : null,
  querySelectorAll: () => [],
  hasFocus: () => true,
  getSelection: () => null,
};

globalStubs["HTMLElement"] ??= FakeHTMLElement;
globalStubs["Element"] ??= FakeElement;
globalStubs["SVGElement"] ??= FakeElement;
globalStubs["ShadowRoot"] ??= class FakeShadowRoot extends FakeElement {};
globalStubs["DocumentFragment"] ??= class FakeDocumentFragment extends FakeElement {};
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
globalStubs["requestAnimationFrame"] ??= (cb: (time: number) => void) => setTimeout(() => cb(Date.now()), 0);
globalStubs["cancelAnimationFrame"] ??= (id: number) => clearTimeout(id);
globalStubs["matchMedia"] ??= () => ({
  matches: false,
  addEventListener: () => {},
  removeEventListener: () => {},
  addListener: () => {},
  removeListener: () => {},
});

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
    style: { setProperty: () => {}, removeProperty: () => {}, getPropertyValue: () => "", getPropertyPriority: () => "" },
    listeners,
    attrs: new Map<string, string>(),
    focused: false,
    value: "",
  });
  Object.assign(node, {
    ownerDocument: docStub,
    getAttribute: (name: string) => {
      const own = node.attrs.get(name);
      if (own !== undefined) return own;
      const prop = node.props[name];
      return prop !== undefined && prop !== null && typeof prop !== "function" && typeof prop !== "object" ? String(prop) : null;
    },
    setAttribute: (name: string, value: unknown) => node.attrs.set(name, String(value)),
    removeAttribute: (name: string) => node.attrs.delete(name),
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
    append: (...nodes: unknown[]) => {
      for (const raw of nodes) {
        const child = raw as HostNode;
        if (!child) continue;
        if (child.parent) {
          const at = child.parent.children.indexOf(child);
          if (at >= 0) child.parent.children.splice(at, 1);
        }
        child.parent = node;
        node.children.push(child);
      }
    },
    appendChild: (child: HostNode) => {
      (node as unknown as { append: (...n: unknown[]) => void }).append(child);
      return child;
    },
    removeChild: (child: HostNode) => {
      const at = node.children.indexOf(child);
      if (at >= 0) node.children.splice(at, 1);
      child.parent = null;
      return child;
    },
    insertBefore: (child: HostNode, ref: HostNode | null) => {
      if (child.parent) {
        const old = child.parent.children.indexOf(child);
        if (old >= 0) child.parent.children.splice(old, 1);
      }
      const at = ref ? node.children.indexOf(ref) : -1;
      child.parent = node;
      if (at < 0) node.children.push(child);
      else node.children.splice(at, 0, child);
      return child;
    },
    matches: (selector: string) => {
      if (selector.split(",").some((s) => s.trim() === "." + (node.props.class ?? "").toString().trim())) return true;
      return false;
    },
    closest: (selector: string) => {
      const classes = selector.split(",").map((s) => s.trim().replace(/^\./, ""));
      let cur: HostNode | null = node;
      while (cur) {
        const own = String(cur.props.class ?? "").split(/\s+/);
        if (classes.some((c) => own.includes(c))) return cur;
        cur = cur.parent;
      }
      return null;
    },
    querySelector: (selector: string) => find(node, (n) => matchesAny(n, selector)),
    querySelectorAll: (selector: string) => findAll(node, (n) => matchesAny(n, selector)),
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
    getBoundingClientRect: () => ({ top: 0, left: 0, bottom: 20, right: 100, width: 100, height: 20, x: 0, y: 0 }),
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
windowStub.document = docStub;

function matchesAny(node: HostNode, selector: string): boolean {
  for (const part of selector.split(",").map((s) => s.trim())) {
    if (!part) continue;
    const m = part.match(/^([a-zA-Z][\w-]*)?(?:\[([\w-]+)(?:=\"([^\"]*)\")?\])?$/);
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
    if (key.startsWith("on") && typeof next === "function") {
      const native = key.slice(2).toLowerCase();
      const list = node.listeners.get(native) ?? [];
      list.push(next as (event: unknown) => void);
      node.listeners.set(native, list);
    }
  },
  querySelector: (selector: string) => docStub.querySelector(selector),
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

function classHas(node: HostNode, name: string): boolean {
  const raw = node.props.class;
  const list: string[] = [];
  const collect = (v: any): void => {
    if (!v) return;
    if (typeof v === "string") list.push(...v.split(/\s+/));
    else if (Array.isArray(v)) v.forEach(collect);
    else if (typeof v === "object") for (const [k, on] of Object.entries(v)) if (on) list.push(k);
  };
  collect(raw);
  return list.includes(name);
}

async function settle(): Promise<void> {
  for (let i = 0; i < 6; i++) {
    await nextTick();
    await new Promise((resolve) => setTimeout(resolve, 0));
  }
}

function keyEvent(key: string): Record<string, unknown> {
  return {
    key,
    code: key,
    altKey: false,
    ctrlKey: false,
    metaKey: false,
    shiftKey: false,
    defaultPrevented: false,
    preventDefault() {
      this.defaultPrevented = true;
    },
    stopPropagation() {},
    composedPath: () => [],
    target: docStub.activeElement ?? docStub.body,
    currentTarget: docStub.activeElement ?? docStub.body,
  };
}

async function pressKey(key: string): Promise<void> {
  const event = keyEvent(key);
  for (const fn of docEvents.get("keydown") ?? []) fn(event);
  for (const fn of winEvents.get("keydown") ?? []) fn(event);
  await settle();
}

let server: ViteDevServer | null = null;
const viteCacheDir = mkdtempSync(join(tmpdir(), "omega-kitoverlays-vite-"));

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

function mount(
  component: unknown,
  props: Record<string, unknown>,
  slots?: Record<string, (scope: any) => unknown>,
): { root: HostNode; unmount: () => void } {
  const parent = defineComponent({
    setup: () => () => h(component as never, props, slots as never),
  });
  const app = renderer.createApp(parent);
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

describe("the overlay wrappers mounted", () => {
  it("ContextMenu is the kit menu at the click point; a row fires, Escape and an outside press close it", async () => {
    const C = await load("ContextMenu.vue");
    const store = await server!.ssrLoadModule("/@fs/" + repoRoot.replace(/\/$/, "") + "/webui/app/composables/contextMenu.ts");
    const m = mount(C, {});
    let ran = 0;
    try {
      await settle();
      store.openContextMenu(120, 80, [
        { id: "a", label: "Alpha", run: () => { ran += 1; } },
        { kind: "separator" },
        { id: "b", label: "Beta", checked: true, run: () => { ran += 10; } },
      ]);
      await settle();
      const menu = find(docStub.body!, (n) => classHas(n, "context-menu"));
      assert.ok(menu, "the kit menu renders");
      assert.equal(menu!.props.role, "menu", "the kit names the menu");
      assert.match(textOf(menu!), /Alpha/, "the rows render");
      assert.match(textOf(menu!), /Beta/, "the checked row renders");
      assert.equal(store.contextMenuEntries.value.length, 3);
      assert.ok(classHas(menu!, "measured"), "the measured box turns visible");

      const row = find(menu!, (n) => classHas(n, "context-menu-item"));
      assert.ok(row, "the row renders with the omega item seat");
      for (const fn of row!.listeners.get("click") ?? []) fn({ target: row, preventDefault() {}, stopPropagation() {} });
      const direct = row!.props.onClick;
      if (ran === 0) {
        for (const fn of Array.isArray(direct) ? direct : [direct]) if (typeof fn === "function") fn({ target: row, preventDefault() {}, stopPropagation() {} });
      }
      await settle();
      assert.equal(ran, 1, "a row runs its own verb");
      assert.equal(store.contextMenuOpen.value, false, "a picked row closes the menu");

      store.openContextMenu(120, 80, [{ id: "a", label: "Alpha", run: () => {} }]);
      await settle();
      for (const fn of docEvents.get("pointerdown") ?? []) fn({ target: docStub.body, preventDefault() {}, stopPropagation() {} });
      await settle();
      assert.equal(store.contextMenuOpen.value, false, "an outside press closes the menu");

      store.openContextMenu(120, 80, [{ id: "a", label: "Alpha", run: () => {} }]);
      await settle();
      const key = keyEvent("Escape");
      for (const fn of winEvents.get("keydown") ?? []) fn(key);
      await settle();
      assert.equal(store.contextMenuOpen.value, false, "Escape closes the menu");
    } finally {
      store.closeContextMenu();
      m.unmount();
    }
  });

  it("KitAlertDialog Escape answers the no-change choice and returns focus", async () => {
    const C = await load("KitAlertDialog.vue");
    const opener = hostNode("button");
    docStub.body!.append(opener);
    let cancelled = 0;
    const seen: boolean[] = [];
    const open = ref(false);
    const Parent = defineComponent({
      setup() {
        return () =>
          h(
            C as never,
            {
              open: open.value,
              title: "Delete session?",
              description: "no undo",
              onCancel: () => {
                cancelled += 1;
              },
              "onUpdate:open": (v: boolean) => {
                seen.push(v);
                if (!v) open.value = false;
              },
            },
            { actions: () => h("button", { class: "confirm-danger" }, "delete") },
          );
      },
    });
    const m = mount(Parent, {});
    try {
      opener.focus();
      open.value = true;
      await settle();
      const dialog = find(docStub.body!, (n) => n.props.role === "alertdialog");
      assert.ok(dialog, "the alertdialog is up");
      const key = keyEvent("Escape");
      key.target = dialog;
      key.currentTarget = dialog;
      for (const fn of dialog!.listeners.get("keydown") ?? []) fn(key);
      for (const fn of docEvents.get("keydown") ?? []) fn(key);
      await settle();
      assert.equal(cancelled, 1, "Escape answered with cancel");
      assert.equal(seen.at(-1), false, "the window asked to close");
      assert.ok(docStub.activeElement === opener, "focus returned to where it came from");
    } finally {
      m.unmount();
      opener.parent = null;
    }
  });

  it("KitAlertDialog returns focus to a replacement opener named by returnFocus after close completes", async () => {
    const C = await load("KitAlertDialog.vue");
    const opener = hostNode("button");
    docStub.body!.append(opener);
    const replacement = hostNode("button");
    let cancelled = 0;
    const open = ref(false);
    const Parent = defineComponent({
      setup() {
        return () =>
          h(
            C as never,
            {
              open: open.value,
              title: "Delete card?",
              returnFocus: () => replacement,
              onCancel: () => {
                cancelled += 1;
              },
              "onUpdate:open": (v: boolean) => {
                if (!v) open.value = false;
              },
            },
            { actions: () => h("button", { class: "confirm-danger" }, "delete") },
          );
      },
    });
    const m = mount(Parent, {});
    try {
      opener.focus();
      open.value = true;
      await settle();
      // the surface replaces the opener button while the question is up
      const at = docStub.body!.children.indexOf(opener);
      if (at >= 0) docStub.body!.children.splice(at, 1);
      opener.parent = null;
      docStub.body!.append(replacement);
      const dialog = find(docStub.body!, (n) => n.props.role === "alertdialog");
      assert.ok(dialog, "the alertdialog is up");
      const key = keyEvent("Escape");
      key.target = dialog;
      key.currentTarget = dialog;
      for (const fn of dialog!.listeners.get("keydown") ?? []) fn(key);
      for (const fn of docEvents.get("keydown") ?? []) fn(key);
      await settle();
      assert.equal(cancelled, 1, "Escape answered with cancel");
      assert.ok(docStub.activeElement === replacement, "focus returns to the replacement opener after the close completes");
    } finally {
      m.unmount();
      opener.parent = null;
      replacement.parent = null;
    }
  });

  it("KitAlertDialog renders the kit alertdialog with its question, body and choices", async () => {
    const C = await load("KitAlertDialog.vue");
    const m = mount(
      C,
      { open: true, title: "Delete session?", description: "no undo", initialFocus: "content" },
      { actions: () => h("button", { class: "confirm-danger" }, "delete") },
    );
    try {
      await settle();
      const dialog = find(docStub.body!, (n) => n.props.role === "alertdialog");
      assert.ok(dialog, "the kit renders role=alertdialog");
      assert.equal(String(dialog!.props["aria-modal"]), "true", "the window is modal");
      assert.match(textOf(dialog!), /Delete session\?/, "the question is rendered");
      assert.match(textOf(dialog!), /no undo/, "the body is rendered");
      assert.ok(find(dialog!, (n) => classHas(n, "confirm-danger")), "the choices render");
    } finally {
      m.unmount();
    }
  });

  it("KitDialog renders role=dialog and takes the persistent seats", async () => {
    const C = await load("KitDialog.vue");
    const m = mount(
      C,
      { open: true, modal: false, contentClass: "command-palette", ariaLabel: "Command palette", initialFocus: "none" },
      { default: () => h("p", { class: "row" }, "results") },
    );
    try {
      await settle();
      const dialog = find(docStub.body!, (n) => n.props.role === "dialog");
      assert.ok(dialog, "the kit renders role=dialog");
      assert.match(textOf(dialog!), /results/, "the panel content renders");
      assert.equal(dialog!.props["aria-label"], "Command palette", "the name reaches the dialog");
    } finally {
      m.unmount();
    }
  });

  it("KitPopover renders the kit dialog panel anchored beside its mark", async () => {
    const C = await load("KitPopover.vue");
    const m = mount(
      C,
      {
        open: true,
        anchor: { x: 12, y: 700 },
        side: "top",
        align: "start",
        contentClass: "health-pop",
        ariaLabel: "server health detail",
      },
      { default: () => h("p", { class: "hp-row" }, "server reachable") },
    );
    try {
      await settle();
      const panel = find(docStub.body!, (n) => classHas(n, "health-pop"));
      assert.ok(panel, "the panel renders with its seat class");
      assert.equal(panel!.props.role, "dialog", "the kit names the popover a dialog");
      assert.equal(panel!.props["aria-label"], "server health detail");
      assert.match(textOf(panel!), /server reachable/, "the facts render inside");
    } finally {
      m.unmount();
    }
  });

  it("KitPopover's #trigger slot is the kit trigger: aria state and a press toggle", async () => {
    const C = await load("KitPopover.vue");
    const open = ref(false);
    const seen: boolean[] = [];
    const Parent = defineComponent({
      setup() {
        return () =>
          h(
            C as never,
            {
              open: open.value,
              anchor: { x: 10, y: 10 },
              contentClass: "health-pop",
              "onUpdate:open": (v: boolean) => {
                seen.push(v);
                open.value = v;
              },
            },
            {
              trigger: (tp: any) =>
                h("button", { ...tp.props, class: "seg seg-btn health" }, "health"),
              default: () => h("p", { class: "hp-row" }, "server reachable"),
            },
          );
      },
    });
    const m = mount(Parent, {});
    try {
      await settle();
      const mark = find(docStub.body!, (n) => classHas(n, "health") && classHas(n, "seg-btn") && classHas(n, "seg"));
      assert.ok(mark, "the trigger slot renders its mark inside the wrapper");
      assert.equal(mark!.props["aria-haspopup"], "dialog", "the kit names what the mark opens");
      assert.equal(mark!.props["aria-expanded"], "false", "a shut panel reads collapsed");
      const press = { target: mark, currentTarget: mark, preventDefault() {}, stopPropagation() {} };
      for (const fn of mark!.listeners.get("click") ?? []) fn(press);
      const direct = mark!.props.onClick;
      for (const fn of Array.isArray(direct) ? direct : [direct]) if (typeof fn === "function") fn(press);
      await settle();
      assert.equal(seen.at(-1), true, "a press on the mark opens the kit popover");
      assert.ok(find(docStub.body!, (n) => classHas(n, "health-pop")), "the panel is up");
    } finally {
      m.unmount();
    }
  });

  it("KitToast renders the fading message through the kit region", async () => {
    const C = await load("KitToast.vue");
    const items = ref([
      { key: 1, title: "copied session id", description: "ok", cls: "notif-toast" },
    ]);
    const m = mount(C, { items: items.value }, {
      default: (scope: any) =>
        h("span", { class: "notif-row-title" }, scope.item?.title ?? ""),
    });
    try {
      await settle();
      const toast = find(docStub.body!, (n) => classHas(n, "notif-toast"));
      assert.ok(toast, "the kit renders the toast element");
      assert.match(textOf(toast!), /copied session id/, "the message text renders");
      assert.ok(find(toast!, (n) => classHas(n, "kit-toast-close")), "the kit close part renders");
    } finally {
      m.unmount();
    }
  });
});
