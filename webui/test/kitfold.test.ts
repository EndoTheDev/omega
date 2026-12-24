// omega webui: the kit's fold - KitFold.vue, the wrapper every surface uses instead of a
// hand-drawn <details>. Source contract first (the foundation's Collapsible, the trigger
// and panel anatomy, the token-only paint), then a mounted pass that opens and closes it
// through the trigger (the same path a click, Enter or Space takes).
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

const foldSrc = read("../webui/app/components/ui/KitFold.vue");
const gateSrc = read("../webui/app/components/chat/GateCard.vue");

describe("KitFold: the wrapper over the foundation's Collapsible", () => {
  it("stands on @ui-sdk/vue/collapsible with the trigger and the panel", () => {
    assert.match(foldSrc, /import \{[\s\S]{0,120}\} from "@ui-sdk\/vue\/collapsible"/, "the behavior is the foundation's");
    assert.match(foldSrc, /<Collapsible\b[\s\S]{0,200}:open="opened"/, "the root drives the open state");
    assert.match(foldSrc, /@update:open="onToggle"/, "the trigger's toggle lands in the wrapper");
    assert.match(foldSrc, /<CollapsibleTrigger\b[\s\S]{0,200}class="kit-fold-trigger"/, "the trigger is the kit's button");
    assert.match(foldSrc, /<CollapsiblePanel\b[\s\S]{0,120}class="kit-fold-panel"/, "the panel is the kit's panel");
    assert.match(foldSrc, /<slot \/>/, "the surface's content is the panel's content");
    assert.match(foldSrc, /import Icon from "\.\/Icon\.vue"/, "the state chevron rides the shared icon wrapper");
    assert.match(foldSrc, /const opened = ref\(props\.open\)/, "open is the starting state");
    assert.doesNotMatch(foldSrc, /<button\b/, "no hand-drawn button inside the wrapper");
    assert.doesNotMatch(foldSrc, /#[0-9a-fA-F]{3,8}\b|rgba?\(/, "the wrapper paint is tokens only");
  });

  it("the approval card uses it for its folded command and no browser fold", () => {
    assert.match(gateSrc, /import KitFold from "\.\.\/ui\/KitFold\.vue"/, "the card reaches the fold through its wrapper");
    assert.match(gateSrc, /<KitFold[\s\S]{0,200}v-if="command"[\s\S]{0,200}:open="commandOpen"/, "the folded command is the kit fold");
    assert.match(gateSrc, /<pre class="gate-command-text">\{\{ command \}\}<\/pre>/, "the command stands once in the panel");
    assert.doesNotMatch(gateSrc, /<details\b/, "the browser fold is gone");
    assert.doesNotMatch(gateSrc, /<summary\b/, "the browser summary is gone");
    assert.doesNotMatch(gateSrc, /@ui-sdk\/vue\//, "the surface never imports the kit directly");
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
  return [node.type === "#comment" ? "" : node.text, ...node.children.map(textOf)].join("").trim();
}

function allNodes(node: HostNode, pred: (n: HostNode) => boolean, out: HostNode[] = []): HostNode[] {
  if (pred(node)) out.push(node);
  for (const c of node.children) allNodes(c, pred, out);
  return out;
}

function className(node: HostNode): string {
  const cls = node.props.class;
  if (Array.isArray(cls)) return cls.join(" ");
  return typeof cls === "string" ? cls : "";
}

let server: ViteDevServer | null = null;
const viteCacheDir = mkdtempSync(join(tmpdir(), "omega-kitfold-vite-"));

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
): { root: HostNode; unmount: () => void } {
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

// the kit's trigger binds its press on the click prop; pressing it is the click path
async function press(node: HostNode): Promise<void> {
  const handler = node.props.onClick;
  const list = Array.isArray(handler) ? handler : [handler];
  for (const fn of list) {
    if (typeof fn === "function") await fn(fakeClick());
  }
  await nextTick();
}

describe("KitFold, mounted", () => {
  it("the trigger is a tabbable button, the panel opens and closes with it", async () => {
    const Fold = (await server!.ssrLoadModule("/@fs/" + repoRoot.replace(/\/$/, "") + "/webui/app/components/ui/KitFold.vue")).default;
    const m = mount(Fold, { summary: "command", open: false }, { default: () => h("pre", { class: "fold-body" }, "rm -rf build") });
    const trigger = find(m.root, (n) => n.type === "button");
    assert.ok(trigger, "the trigger renders a button");
    assert.equal(trigger!.props.type, "button");
    assert.equal(trigger!.props.role, undefined, "a native button keeps its implicit button role");
    assert.equal(trigger!.props.tabindex, undefined, "the trigger stays in the Tab order");
    assert.equal(String(trigger!.props["aria-expanded"]), "false", "a closed fold announces itself closed");
    assert.match(textOf(trigger!), /command/, "the trigger shows its summary");
    assert.equal(find(m.root, (n) => n.props.class === "fold-body"), null, "a closed panel is not in the page");

    await press(trigger!);
    const openedTrigger = find(m.root, (n) => n.type === "button");
    assert.equal(String(openedTrigger!.props["aria-expanded"]), "true", "the trigger reports the open state");
    const body = find(m.root, (n) => n.props.class === "fold-body");
    assert.ok(body, "the panel is in the page while open");
    assert.equal(textOf(body!), "rm -rf build", "the panel shows its content");

    await press(openedTrigger!);
    assert.equal(String(find(m.root, (n) => n.type === "button")!.props["aria-expanded"]), "false", "a second press closes it");
    assert.equal(find(m.root, (n) => n.props.class === "fold-body"), null, "the closed panel leaves the page again");
    m.unmount();
  });

  it("open starts it opened, and the bound update:open reports each toggle", async () => {
    const Fold = (await server!.ssrLoadModule("/@fs/" + repoRoot.replace(/\/$/, "") + "/webui/app/components/ui/KitFold.vue")).default;
    const seen: Array<{ open: boolean }> = [];
    const m = mount(
      Fold,
      { summary: "command", open: true, "onUpdate:open": (v: boolean) => seen.push({ open: v }) },
      { default: () => h("pre", { class: "fold-body" }, "ls -la") },
    );
    const trigger = find(m.root, (n) => n.type === "button");
    assert.equal(String(trigger!.props["aria-expanded"]), "true", "open starts opened");
    assert.ok(find(m.root, (n) => n.props.class === "fold-body"), "the panel is there at once");
    await press(trigger!);
    assert.equal(String(find(m.root, (n) => n.type === "button")!.props["aria-expanded"]), "false", "a press closes it");
    assert.deepEqual(seen, [{ open: false }], "the surface hears the toggle");
    m.unmount();
  });
});

describe("GateCard, mounted", () => {
  it("its three choices and its send button are the kit's button and the command folds with the kit", async () => {
    const Gate = (await server!.ssrLoadModule("/@fs/" + repoRoot.replace(/\/$/, "") + "/webui/app/components/chat/GateCard.vue")).default;
    const card = {
      id: "c1",
      session_id: "s1",
      title: "remove the build output folder",
      intent: "Remove the build folder",
      command: "rm -rf build",
      facts: "write - inside the workspace",
      options: [],
      allow_text: true,
      expires_at: 1893456000000,
    };
    const m = mount(Gate, { card });

    // the folded command: the kit trigger opens and closes the kit panel
    const trigger = allNodes(m.root, (n) => n.type === "button" && className(n).includes("gate-command-summary"))[0];
    assert.ok(trigger, "the command trigger is a native button");
    assert.equal(String(trigger!.props["aria-expanded"]), "false", "with a line the command starts closed");
    assert.equal(allNodes(m.root, (n) => className(n).includes("gate-command-text")).length, 0, "the closed command is not in the page");
    await press(trigger!);
    const openTrigger = allNodes(m.root, (n) => n.type === "button" && className(n).includes("gate-command-summary"))[0];
    assert.equal(String(openTrigger!.props["aria-expanded"]), "true", "a press opens the command");
    const pre = allNodes(m.root, (n) => className(n).includes("gate-command-text"))[0];
    assert.ok(pre && textOf(pre) === "rm -rf build", "the open panel shows the command");
    await press(openTrigger!);
    assert.equal(allNodes(m.root, (n) => className(n).includes("gate-command-text")).length, 0, "a second press closes it");

    // three choices: each is a native button with the kit paint and its own accessible name
    const rows = allNodes(m.root, (n) => className(n).includes("verdict-option-row"));
    assert.equal(rows.length, 3, "three choices");
    assert.deepEqual(rows.map((r) => r.props["aria-label"]), ["approve", "deny", "follow-up prompt"]);
    for (const r of rows) {
      assert.equal(r.type, "button", "the kit button renders a native button");
      assert.match(className(r), /band-tool kit-tool/, "the kit paint rides the choice");
      assert.equal(r.props.tabindex, undefined, "the choice stays in the Tab order");
      assert.equal(r.props.disabled, undefined, "the choice is enabled while idle");
      assert.equal(r.props["aria-disabled"], undefined);
    }

    // a choice with no session reports the card's own error line (the click path runs act())
    await press(rows[0]!);
    assert.ok(textOf(m.root).includes("no session yet - send a message first"), "a click on the choice reaches the card handler");

    // the follow-up prompt opens the free row; its send is the kit's button
    await press(rows[2]!);
    const send = allNodes(m.root, (n) => className(n).includes("verdict-free-send"))[0];
    assert.ok(send, "the send button shows in follow-up mode");
    assert.equal(send!.type, "button");
    assert.match(className(send!), /band-tool kit-tool/, "the send rides the kit paint");
    assert.equal(send!.props["aria-label"], "send", "the send keeps its name");
    assert.equal(send!.props.tabindex, undefined, "the send stays in the Tab order");
    assert.equal(textOf(send!), "send");
    m.unmount();
  });
});
