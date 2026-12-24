// omega webui: the two kit parts this round adds - SplitButton and Tooltip.
// Source contracts first (the behavior library each stands on, the anatomy and the
// token-only paint), then a mounted pass that presses each part and reads the tooltip.
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { createRenderer, defineComponent, h, nextTick, ssrContextKey } from "vue";
import vue from "@vitejs/plugin-vue";
import { createServer, type ViteDevServer } from "vite";

const root = fileURLToPath(new URL("..", import.meta.url));
const repoRoot = fileURLToPath(new URL("../..", import.meta.url));
const read = (rel: string): string => readFileSync(join(root, rel), "utf8");

const splitSrc = read("../webui/app/components/ui/SplitButton.vue");
const tooltipSrc = read("../webui/app/components/ui/Tooltip.vue");
const listSrc = read("../harness/store/ui/AgentChatList.vue");
const tabStripSrc = read("../webui/app/components/ui/TabStrip.vue");
const tabKind = read("../webui/app/components/ui/tabStrip.ts");
const dockPaneSrc = read("../webui/app/components/DockPane.vue");

describe("SplitButton: the kit's two-part button", () => {
  it("stands on the foundation's Button for both parts and carries no hand-rolled press logic", () => {
    assert.match(splitSrc, /import \{ Button \} from "@ui-sdk\/vue\/button"/, "both parts are foundation buttons");
    assert.equal((splitSrc.match(/<Button\b/g) ?? []).length, 2, "exactly two parts");
    assert.match(splitSrc, /class="split-button-main"[\s\S]{0,400}@click="onPrimary"/, "left part emits primary");
    assert.match(splitSrc, /class="split-button-caret"[\s\S]{0,600}@click="onMenu"/, "right part emits menu");
    assert.match(splitSrc, /aria-haspopup="menu"/, "the right part announces the menu");
    assert.match(splitSrc, /:aria-expanded="menuOpen"/, "the right part reports the open state");
    assert.match(splitSrc, /:focusable-when-disabled="disabled \|\| undefined"/, "disabled keeps focus (DESIGN.md)");
    assert.doesNotMatch(splitSrc, /tabindex="?-1/, "both parts stay in the Tab order");
    assert.match(splitSrc, /border-right: none;/, "no double edge inside the shared shape");
    assert.match(splitSrc, /border-left: 1px solid var\(--stroke\);/, "one thin divider inside");
    assert.match(splitSrc, /:active\s*\{/, "each part shows its own pressed state");
  });

  it("the New button rides it, and the app's list opens through the kit menu", () => {
    assert.match(listSrc, /<SplitButton[\s\S]{0,400}@primary="newChat\(DefaultAgentName\)"/, "left part starts the main chat");
    assert.match(listSrc, /<SplitButton[\s\S]{0,500}@menu="openNewMenu"/, "right part opens the list");
    assert.match(listSrc, /openContextMenu\(x, y, newMenuItems\(\)\)/, "the list is the kit's ContextMenu");
  });
});

describe("Tooltip: the kit's description bubble", () => {
  it("stands on the foundation's Tooltip and renders a contents-only trigger", () => {
    assert.match(tooltipSrc, /from "@ui-sdk\/vue\/tooltip"/, "the behavior is the foundation's");
    assert.match(tooltipSrc, /<Tooltip\b/, "root is the foundation's Tooltip");
    assert.match(
      tooltipSrc,
      /<TooltipTrigger>\s*<slot \/>[\s\S]{0,300}<template #render="slotProps">/,
      "the trigger's own default slot carries the surface's content into the render slot",
    );
    assert.match(tooltipSrc, /class="kit-tooltip-trigger"[\s\S]{0,200}v-bind="slotProps\.props"/, "the trigger carries the behavior's own props");
    assert.match(tooltipSrc, /:disabled="disabled \|\| !text"/, "an empty description never opens a bubble");
    assert.match(tooltipSrc, /<TooltipContent[\s\S]{0,200}class="kit-tooltip"/, "the content is the foundation's content");
    assert.match(tooltipSrc, /\{\{ text \}\}/, "the bubble shows the description text");
    assert.match(tooltipSrc, /\.kit-tooltip-trigger\s*\{\s*display: contents;/, "the trigger adds no layout box");
  });

  it("the list row and the chat tab both feed it their description", () => {
    assert.match(listSrc, /<Tooltip\s+:text="chatDescription\(c\)"\s+:disabled="!chatDescription\(c\)">/, "row hover description");
    assert.match(tabStripSrc, /<Tooltip\s+:text="tab\.description \|\| ''"\s+side="bottom">/, "tab hover description under the name");
    assert.match(tabKind, /description\?: string;/, "the tab strip entry carries the description field");
    assert.match(dockPaneSrc, /description: tabDescription\(t\),/, "the dock fills the description per tab");
    assert.doesNotMatch(dockPaneSrc, /dock-tab-description/, "the grey line left the open chat");
  });
});

// the mounted half ---------------------------------------------------

interface HostNode {
  type: string;
  tagName: string;
  props: Record<string, unknown>;
  children: HostNode[];
  text: string;
  parent: HostNode | null;
}

// the minimal document the foundation's parts read when they bind: a part registers focus
// and key handlers on its element, compares document order and writes its hidden rule
const fakeDoc: Record<string, unknown> = {
  activeElement: null,
  defaultView: undefined,
  body: {},
  querySelector: () => null,
  querySelectorAll: () => [],
  head: { querySelector: () => null, querySelectorAll: () => [], prepend: () => {} },
  getElementById: () => null,
  createElement: () => ({ style: {}, setAttribute: () => {}, textContent: "" }),
  documentElement: { clientWidth: 0, clientHeight: 0, scrollLeft: 0, scrollTop: 0 },
  addEventListener: () => {},
  removeEventListener: () => {},
};

function hostNode(type: string): HostNode {
  const node: HostNode = { type, tagName: type.toUpperCase(), props: {}, children: [], text: "", parent: null };
  // the foundation's behavior binds to the element; the minimal DOM methods it reads
  Object.assign(node, {
    nodeType: 1,
    isConnected: true,
    getAttribute: () => null,
    setAttribute: () => {},
    hasAttribute: () => false,
    addEventListener: () => {},
    removeEventListener: () => {},
    contains: () => false,
    matches: () => false,
    closest: () => null,
    querySelector: () => null,
    querySelectorAll: () => [],
    ownerDocument: fakeDoc,
    style: { getPropertyValue: () => "", getPropertyPriority: () => "", setProperty: () => {}, removeProperty: () => {} },
    focus(this: HostNode) {
      fakeDoc.activeElement = this;
    },
    getBoundingClientRect: () => ({ x: 0, y: 0, left: 0, top: 0, right: 0, bottom: 0, width: 0, height: 0 }),
    compareDocumentPosition(this: HostNode, other: HostNode): number {
      if (other === this) return 0;
      const path = (n: HostNode): HostNode[] => {
        const out: HostNode[] = [];
        let at: HostNode | null = n;
        while (at) {
          out.unshift(at);
          at = at.parent;
        }
        return out;
      };
      const a = path(this);
      const b = path(other);
      let i = 0;
      while (i < a.length && i < b.length && a[i] === b[i]) i += 1;
      if (i >= a.length) return 16;
      if (i >= b.length) return 8;
      const siblings = a[i - 1]!.children;
      return siblings.indexOf(b[i]!) > siblings.indexOf(a[i]!) ? 4 : 2;
    },
  });
  Object.defineProperty(node, "nextElementSibling", {
    get(): HostNode | null {
      const siblings = node.parent ? node.parent.children : [];
      for (let i = siblings.indexOf(node) + 1; i < siblings.length; i += 1) {
        if (siblings[i]!.type !== "#text" && siblings[i]!.type !== "#comment") return siblings[i]!;
      }
      return null;
    },
  });
  return node;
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

function find(node: HostNode, pred: (n: HostNode) => boolean): HostNode | null {
  if (pred(node)) return node;
  for (const c of node.children) {
    const hit = find(c, pred);
    if (hit) return hit;
  }
  return null;
}

function textOf(node: HostNode): string {
  return [node.text, ...node.children.map(textOf)].join("").trim();
}

let server: ViteDevServer | null = null;
const viteCacheDir = mkdtempSync(join(tmpdir(), "omega-kitparts-vite-"));

// The kit components are compiled for the client renderer (the SSR transform emits only
// ssrRender); HMR is off so the dev-only import.meta.hot block is not emitted in node.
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

function mount(
  component: unknown,
  props: Record<string, unknown>,
  slots?: Record<string, () => unknown>,
): {
  root: HostNode;
  unmount: () => void;
} {
  const parent = defineComponent({
    setup: () => () => h(component as never, props, slots as never),
  });
  const app = renderer.createApp(parent);
  app.provide(ssrContextKey, { modules: new Set<string>() });
  app.config.warnHandler = () => {};
  app.config.errorHandler = () => {};
  const rootNode = hostNode("#test");
  app.mount(rootNode);
  return { root: rootNode, unmount: () => app.unmount() };
}

function fakeClick(): MouseEvent {
  return {
    clientX: 1,
    clientY: 1,
    preventDefault: () => {},
    stopPropagation: () => {},
    currentTarget: null,
  } as unknown as MouseEvent;
}

async function press(node: HostNode): Promise<void> {
  const handler = node.props.onClick;
  const list = Array.isArray(handler) ? handler : [handler];
  for (const fn of list) {
    if (typeof fn === "function") await fn(fakeClick());
  }
  await nextTick();
}

describe("SplitButton and Tooltip, mounted", () => {
  it("a click on the left part emits primary only; the right part emits menu only; both are tabbable buttons", async () => {
    const Split = (await server!.ssrLoadModule("/@fs/" + repoRoot.replace(/\/$/, "") + "/webui/app/components/ui/SplitButton.vue")).default;
    const emitted: string[] = [];
    const m = mount(Split, {
      label: "New chat",
      menuLabel: "New chat options",
      text: "New",
      onPrimary: () => emitted.push("primary"),
      onMenu: () => emitted.push("menu"),
    });
    const buttons: HostNode[] = [];
    const walk = (n: HostNode): void => {
      if (n.type === "button") buttons.push(n);
      n.children.forEach(walk);
    };
    walk(m.root);
    assert.equal(buttons.length, 2, "one root with two button parts");
    assert.equal(buttons[0]!.props.type, "button");
    assert.equal(buttons[1]!.props.type, "button");
    assert.equal(buttons[0]!.props.tabindex, undefined, "the left part is in the Tab order");
    assert.equal(buttons[1]!.props.tabindex, undefined, "the right part is in the Tab order");
    assert.equal(buttons[0]!.props["aria-label"], "New chat");
    assert.equal(buttons[1]!.props["aria-label"], "New chat options");
    assert.equal(buttons[1]!.props["aria-haspopup"], "menu");
    assert.equal(textOf(buttons[0]!), "New", "the left part shows its word");

    await press(buttons[0]!);
    assert.deepEqual(emitted, ["primary"], "left part starts a chat and opens no list");
    await press(buttons[1]!);
    assert.deepEqual(emitted, ["primary", "menu"], "right part opens the list and starts no chat");
    m.unmount();
  });

  it("the tooltip renders its description text inside the bubble", async () => {
    const Tip = (await server!.ssrLoadModule("/@fs/" + repoRoot.replace(/\/$/, "") + "/webui/app/components/ui/Tooltip.vue")).default;
    const m = mount(Tip, { text: "Deploy notes: the nightly failed on a missing chmod." });
    const trigger = find(m.root, (n) => n.props.class === "kit-tooltip-trigger");
    assert.ok(trigger, "the trigger renders a contents-only span");
    const bubble = find(m.root, (n) => {
      const cls = typeof n.props.class === "string" ? n.props.class.split(/\s+/) : [];
      return cls.includes("kit-tooltip");
    });
    assert.ok(bubble, "the tooltip content renders");
    assert.match(
      textOf(bubble!),
      /Deploy notes: the nightly failed on a missing chmod\./,
      "the bubble shows the description",
    );
    m.unmount();
  });

  it("the tab strip renders the chat name inside its tooltip trigger", async () => {
    const Strip = (await server!.ssrLoadModule("/@fs/" + repoRoot.replace(/\/$/, "") + "/webui/app/components/ui/TabStrip.vue")).default;
    const m = mount(Strip, {
      tabs: [
        {
          index: 0,
          title: "deploy notes",
          description: "the nightly failed on a missing chmod",
          active: true,
          close: true,
          locked: false,
          iconOnly: false,
        },
      ],
    });
    const title = find(m.root, (n) => n.props.class === "dock-tab-title-text");
    assert.ok(title, "the tab renders its title span");
    assert.equal(textOf(title!), "deploy notes", "the tab shows the chat's name");
    const trigger = find(m.root, (n) => n.props.class === "kit-tooltip-trigger");
    assert.ok(trigger, "the title rides the kit tooltip trigger");
    assert.match(textOf(trigger!), /deploy notes/, "the name reaches the page inside the trigger");
    m.unmount();
  });

  it("the tooltip hands its default slot content to the trigger", async () => {
    const Tip = (await server!.ssrLoadModule("/@fs/" + repoRoot.replace(/\/$/, "") + "/webui/app/components/ui/Tooltip.vue")).default;
    const m = mount(
      Tip,
      { text: "Deploy notes: the nightly failed on a missing chmod." },
      { default: () => h("span", { class: "row-title" }, "deploy notes") },
    );
    const trigger = find(m.root, (n) => n.props.class === "kit-tooltip-trigger");
    assert.ok(trigger, "the trigger renders a contents-only span");
    assert.equal(textOf(trigger!), "deploy notes", "the content a surface puts inside the tooltip shows on the page");
    assert.ok(
      find(trigger!, (n) => n.props.class === "row-title"),
      "the slotted element itself renders inside the trigger",
    );
    m.unmount();
  });
});

// the tabs wrapper ----------------------------------------------------

const mainCss = read("../webui/app/assets/css/main.css");

function all(root: HostNode, pred: (n: HostNode) => boolean): HostNode[] {
  const out: HostNode[] = [];
  const visit = (n: HostNode): void => {
    if (pred(n)) out.push(n);
    for (const child of n.children) visit(child);
  };
  visit(root);
  return out;
}

function tokens(value: unknown): string[] {
  if (typeof value !== "string") return [];
  return value.split(/\s+/).filter(Boolean);
}

describe("TabStrip: the pane's tabs are the kit's Tabs", () => {
  it("stands on the foundation's Tabs through the wrapper; no surface imports it directly", () => {
    assert.match(tabStripSrc, /import \{ Tabs, TabsList, TabsTab \} from "@ui-sdk\/vue\/tabs"/, "the wrapper stands on the foundation's Tabs");
    assert.match(tabStripSrc, /<Tabs[\s\S]{0,160}:value="activeValue"[\s\S]{0,160}@value-change="onValueChange"/, "controlled value, the host owns the selection");
    assert.match(tabStripSrc, /<TabsList[\s\S]{0,140}class="dock-tabs"[\s\S]{0,140}:aria-label="ariaLabel"/, "the kit's tablist IS the scrolling row");
    assert.match(tabStripSrc, /<TabsTab[\s\S]{0,260}:value="String\(tab\.index\)"/, "each chip is a kit tab keyed by the pane index");
    assert.match(tabStripSrc, /#render="\{ props: tabProps \}"/, "the kit tab renders omega's own chip markup");
    assert.doesNotMatch(tabStripSrc, /role="tablist"/, "the role comes from the kit, never hand-drawn");
    assert.doesNotMatch(tabStripSrc, /role="tab"/, "the role comes from the kit, never hand-drawn");
    assert.doesNotMatch(tabStripSrc, /aria-selected/, "the selected state comes from the kit");
    assert.match(tabStripSrc, /const activeValue = computed\(\(\) => \{[\s\S]{0,160}tab\.active/, "the kit value follows the host's active tab");
    assert.match(tabStripSrc, /emit\("select", index\)/, "a kit selection becomes the host's select");
    assert.match(mainCss, /\.dock-tabs-root \{ display: contents; \}/, "the kit root adds no layout box to the strip");
    assert.match(dockPaneSrc, /<TabStrip[\s\S]{0,240}:tabs="stripTabs"/, "the pane still hands the wrapper its data");
    assert.doesNotMatch(dockPaneSrc, /@ui-sdk\/vue\/tabs/, "the surface never imports the kit's tabs directly");
  });

  it("the mounted strip renders the kit's tablist and roving tabs with omega's chip chrome", async () => {
    const Strip = (await server!.ssrLoadModule("/@fs/" + repoRoot.replace(/\/$/, "") + "/webui/app/components/ui/TabStrip.vue")).default;
    const g = globalThis as Record<string, unknown>;
    const prevNode = g.Node;
    const prevStyle = g.getComputedStyle;
    g.Node = { ELEMENT_NODE: 1, TEXT_NODE: 3 };
    g.getComputedStyle = () => ({ overflowX: "visible", overflowY: "visible", getPropertyValue: () => "" });
    fakeDoc.activeElement = null;
    let m: { root: HostNode; unmount: () => void } | null = null;
    try {
      m = mount(Strip, {
        tabs: [
          { index: 0, title: "deploy notes", description: "the nightly failed on a missing chmod", active: true, close: true, locked: false, iconOnly: false },
          { index: 1, title: "files", active: false, close: true, locked: false, iconOnly: false },
          { index: 2, title: "cron", active: false, close: false, locked: false, iconOnly: false },
        ],
        onSelect: () => {},
      });
      const list = all(m.root, (n) => n.props.role === "tablist");
      assert.equal(list.length, 1, "the kit renders one tablist");
      assert.equal(list[0]!.props.class, "dock-tabs", "the tablist is the scrolling dock row");
      assert.equal(list[0]!.props["aria-label"], "pane tabs", "the list carries the accessible name");
      assert.equal(list[0]!.props["data-slot"], "tabs-list");

      const tabs = all(m.root, (n) => n.props.role === "tab");
      assert.equal(tabs.length, 3, "one kit tab per visible chip");
      tabs.forEach((tab, i) => {
        assert.equal(tab.props["data-slot"], "tabs-tab");
        assert.equal(tab.props["data-index"], i, "the pane index rides the chip for the dock's reads");
        assert.equal(tab.props["aria-selected"], i === 0 ? "true" : "false", "aria-selected comes from the kit");
        assert.equal(tab.props.tabindex, i === 0 ? "0" : "-1", "one roving tab stop on the open tab");
        assert.equal("data-selected" in tab.props, i === 0, "the kit marks the open tab");
        assert.equal(tab.props.draggable, true, "the chip stays draggable");
        assert.equal(tokens(tab.props.class).includes("dock-tab"), true, "the chip keeps the dock sheet's class");
        assert.equal(tokens(tab.props.class).includes("active"), i === 0);
      });
      assert.equal(tabs[0]!.props.title, "deploy notes");
      assert.equal(tabs[0]!.props["aria-label"], undefined, "a text chip reads its own title");
      const title = find(tabs[0]!, (n) => n.props.class === "dock-tab-title-text");
      assert.equal(textOf(title!), "deploy notes");
      const trigger = find(tabs[0]!, (n) => n.props.class === "kit-tooltip-trigger");
      assert.ok(trigger, "the chat description rides the kit tooltip trigger");
      const close = find(tabs[0]!, (n) => tokens(n.props.class).includes("dock-tab-close"));
      assert.ok(close, "the chip keeps its close button");
      assert.equal(close!.props["aria-label"], "close deploy notes tab");
      assert.ok(!find(tabs[2]!, (n) => tokens(n.props.class).includes("dock-tab-close")), "a chip with no close seat renders no X");

      m.unmount();
      m = null;

      // an icon-only locked notifications chip keeps its glyph, badge and named close
      const icon = mount(Strip, {
        tabs: [
          { index: 0, title: "notifications", active: true, close: true, locked: true, iconOnly: true, icon: "inbox", badge: "3" },
        ],
        onSelect: () => {},
      });
      try {
        const [chip] = all(icon.root, (n) => n.props.role === "tab");
        assert.equal(chip!.props["aria-label"], "notifications", "the icon-only chip keeps its accessible name");
        assert.equal(tokens(chip!.props.class).includes("ic-only"), true);
        assert.ok(find(chip!, (n) => tokens(n.props.class).includes("dock-tab-ic")), "the icon-only chip renders its glyph");
        assert.equal(find(chip!, (n) => n.props.class === "dock-tab-title"), null, "an icon-only chip renders no title");
        const badge = find(chip!, (n) => n.props.class === "dock-tab-badge");
        assert.ok(badge, "the unread badge stays on the chip");
        assert.equal(badge!.props.role, "status");
        assert.equal(badge!.props["aria-label"], "3 unread");
        assert.equal(textOf(badge!), "3");
        const close = find(chip!, (n) => tokens(n.props.class).includes("dock-tab-close"));
        assert.ok(close, "the icon chip keeps its close button");
        assert.equal(close!.props["aria-label"], "close notifications tab");
        assert.ok(close!.props["aria-disabled"], "the lone locked tab's X is disabled for assistive tech");
      } finally {
        icon.unmount();
      }
    } finally {
      m?.unmount();
      g.Node = prevNode;
      g.getComputedStyle = prevStyle;
      fakeDoc.activeElement = null;
    }
  });

  it("a click and an arrow key hand the choice to the host through select; the strip keeps its host listeners", async () => {
    const Strip = (await server!.ssrLoadModule("/@fs/" + repoRoot.replace(/\/$/, "") + "/webui/app/components/ui/TabStrip.vue")).default;
    const tabs = [
      { index: 0, title: "chat", active: true, close: true, locked: false, iconOnly: false },
      { index: 1, title: "files", active: false, close: true, locked: false, iconOnly: false },
      { index: 2, title: "cron", active: false, close: true, locked: false, iconOnly: false },
    ];

    // the strip root is the kit Tabs root: DockPane's auxclick/mousedown listeners fall through
    const listeners = mount(Strip, { tabs, onSelect: () => {}, onAuxclick: () => {}, onMousedown: () => {} });
    try {
      const roots = all(listeners.root, (n) => n.props.class === "dock-tabs-root");
      assert.equal(roots.length, 1, "the kit Tabs root carries the wrapper's class");
      assert.equal(typeof roots[0]!.props.onAuxclick, "function", "middle-click reaches the strip root");
      assert.equal(typeof roots[0]!.props.onMousedown, "function", "the autoscroll arming reaches the strip root");
    } finally {
      listeners.unmount();
    }

    // arrow: the kit's list key handler moves the roving stop and asks for the next tab
    const g = globalThis as Record<string, unknown>;
    const prevNode = g.Node;
    const prevStyle = g.getComputedStyle;
    g.Node = { ELEMENT_NODE: 1, TEXT_NODE: 3 };
    g.getComputedStyle = () => ({ overflowX: "visible", overflowY: "visible", getPropertyValue: () => "" });
    fakeDoc.activeElement = null;
    const arrowed: number[] = [];
    let m: { root: HostNode; unmount: () => void } | null = null;
    try {
      m = mount(Strip, { tabs, onSelect: (i: number) => arrowed.push(i) });
      const chips = all(m.root, (n) => n.props.role === "tab");
      const list = all(m.root, (n) => n.props.role === "tablist")[0]!;
      const key = {
        key: "ArrowRight",
        defaultPrevented: false,
        altKey: false,
        ctrlKey: false,
        metaKey: false,
        shiftKey: false,
        target: chips[0],
        preventDefault() {},
      };
      (list.props.onKeydown as (e: unknown) => void)(key);
      await nextTick();
      assert.deepEqual(arrowed, [1], "ArrowRight selects the next tab through the host's select");
      assert.equal(fakeDoc.activeElement, chips[1], "focus moved to the next chip");
    } finally {
      m?.unmount();
      g.Node = prevNode;
      g.getComputedStyle = prevStyle;
      fakeDoc.activeElement = null;
    }

    // click: the kit's press handler selects the pressed chip
    const clicked: number[] = [];
    const prevMouse = g.MouseEvent;
    const prevDoc = g.document;
    g.MouseEvent = class {
      button = 0;
      metaKey = false;
      ctrlKey = false;
      shiftKey = false;
      altKey = false;
      preventDefault() {}
      stopPropagation() {}
    };
    g.document = fakeDoc;
    let c: { root: HostNode; unmount: () => void } | null = null;
    try {
      c = mount(Strip, { tabs, onSelect: (i: number) => clicked.push(i) });
      const chips = all(c.root, (n) => n.props.role === "tab");
      const handler = chips[1]!.props.onClick;
      const handlers = Array.isArray(handler) ? handler : [handler];
      const event = Object.assign(new (g.MouseEvent as new () => object)(), { target: chips[1], clientX: 1, clientY: 1 });
      for (const fn of handlers) if (typeof fn === "function") await (fn as (e: unknown) => unknown)(event);
      await nextTick();
      assert.deepEqual(clicked, [1], "a press on the second chip selects it through the host's select");
    } finally {
      c?.unmount();
      g.MouseEvent = prevMouse;
      g.document = prevDoc;
      fakeDoc.activeElement = null;
    }
  });
});
