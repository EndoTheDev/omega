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

function hostNode(type: string): HostNode {
  const node: HostNode = { type, tagName: type.toUpperCase(), props: {}, children: [], text: "", parent: null };
  // the foundation's behavior binds to the element; the minimal DOM methods it reads
  Object.assign(node, {
    getAttribute: () => null,
    setAttribute: () => {},
    hasAttribute: () => false,
    addEventListener: () => {},
    removeEventListener: () => {},
    contains: () => false,
    matches: () => false,
    closest: () => null,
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
