// omega webui: the agent form pane - the plus button and a row's edit action open the
// agent view in a SECOND SPLIT PANE beside the list, the seat rule files and skills take.
// Pure tree ops first, then the store round trip and the wiring pins.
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
  mainPaneCount,
  makePane,
  makeSplit,
  movePane,
  openFormBeside,
  serialize,
  type DockNode,
  type DockPane,
} from "../app/composables/dock.ts";
import {
  AGENT_FORM_OPEN_EVENT,
  AGENT_FORM_CLOSE_EVENT,
  AGENTS_CHANGED_EVENT,
  scopeValue,
} from "../../harness/agents/ui/agentsRows.ts";
import {
  COMPONENT_TITLES,
  DOCK_COMPONENTS,
  DOCKABLES,
  MENU_DOCKABLES,
  agentFormTabTitle,
  dockableOf,
  validFormRef,
  type FormRef,
} from "../app/composables/dockables.ts";
import { navTabId } from "../app/composables/navHistory.ts";

const root = fileURLToPath(new URL("..", import.meta.url));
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
      if (x.tabs.some((tab) => tab.component === "agentform" || tab.component === "cronform"))
        out.push(x);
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

describe("the agentform dockable", () => {
  it("is a main-area, multi, closable view and never a '+' menu entry", () => {
    const d = dockableOf("agentform");
    assert.equal(d.class, "main");
    assert.equal(d.area, "main");
    assert.equal(d.policy, "multi", "one form tab per target, like the viewer's refs");
    assert.equal(d.closable, true, "the pane closes like any on-demand tab");
    assert.ok((DOCK_COMPONENTS as readonly string[]).includes("agentform"));
    assert.ok(DOCKABLES.some((x) => x.id === "agentform"));
    assert.ok(!MENU_DOCKABLES.includes("agentform"), "an empty form means nothing - no menu seat");
    assert.equal(COMPONENT_TITLES.agentform, "Agent");
  });

  it("validFormRef reads a named target or the create form, nothing else", () => {
    assert.ok(validFormRef({ name: "scout" }));
    assert.ok(validFormRef({ name: "" }));
    assert.ok(validFormRef({}), "an absent name is the create form");
    for (const bad of [null, "scout", [], { name: 4 }]) {
      assert.equal(validFormRef(bad), false, JSON.stringify(bad) + " is invalid");
    }
  });

  it("the tab chip names the agent it edits, or the create voice", () => {
    assert.equal(agentFormTabTitle({ name: "scout" }), "scout");
    assert.equal(agentFormTabTitle(createRef), "new agent");
    assert.equal(agentFormTabTitle(undefined), "new agent");
  });
});

// the seat rule ------------------------------------------------------------

describe("the agent form opens BESIDE the list pane that asked", () => {
  it("a row split seats the form in a NEW main pane next to the caller, never in its tabs", () => {
    const { t, chat, side } = shell();
    const res = openFormBeside(t, "agentform", createRef, chat.id);
    assert.equal(res.action, "created");
    assert.notEqual(res.paneId, chat.id);
    const seat = asPaneOf(res.tree, res.paneId);
    assert.deepEqual(comps(seat), ["agentform"], "the fresh pane carries the form");
    assert.deepEqual(seat.tabs[0]!.form, { name: "" }, "the create form's empty target");
    assert.equal(isPinnedPane(seat), false, "the seat is a main pane");
    assert.equal(findFormPane(res.tree), res.paneId, "the seat is the form pane");
    assert.deepEqual(comps(asPaneOf(res.tree, side.id)), ["sidebar"], "a sidebar is never a seat");
  });

  it("the split is a ROW after the caller - beside, never under", () => {
    const { t, chat } = shell();
    const res = openFormBeside(t, "agentform", createRef, chat.id);
    const top = res.tree as { children: DockNode[] };
    const split = top.children.find(
      (c) => c.kind === "split" && c.children.some((x) => x.id === res.paneId),
    ) as { direction: string; children: DockNode[] } | undefined;
    assert.ok(split, "the fresh pane rides a split of its own");
    assert.equal(split!.direction, "row");
    assert.equal(split!.children[0]!.id, chat.id, "the caller stays first");
    assert.equal(split!.children[1]!.id, res.paneId, "the form rides after it");
  });

  it("the SAME target focuses its tab; another target stacks a tab beside it", () => {
    const { t, chat } = shell();
    const create = openFormBeside(t, "agentform", createRef, chat.id);
    const again = openFormBeside(create.tree, "agentform", createRef, chat.id);
    assert.equal(again.action, "focused", "never two create forms");
    assert.equal(again.paneId, create.paneId);

    const scout = openFormBeside(again.tree, "agentform", editRef("scout"), chat.id);
    assert.equal(scout.action, "tabbed");
    assert.equal(scout.paneId, create.paneId, "one form pane beside the chat");
    const seat = asPaneOf(scout.tree, scout.paneId);
    assert.equal(seat.tabs.length, 2);
    assert.equal(seat.tabs[0]!.form!.name, "");
    assert.equal(seat.tabs[1]!.form!.name, "scout");
    assert.equal(seat.active, 1, "the newest tab is shown");
    assert.ok(findFormTab(scout.tree, "agentform", "scout"));
    assert.ok(findFormTab(scout.tree, "agentform", ""));

    // editing scout again focuses the scout tab, never the create form
    const focus = openFormBeside(scout.tree, "agentform", editRef("scout"), chat.id);
    assert.equal(focus.action, "focused");
    assert.equal(asPaneOf(focus.tree, focus.paneId).active, 1);
  });

  it("a moved form pane still takes the next form", () => {
    const side = makePane("sidebar", 264, "left");
    side.tabs = [{ component: "sidebar" }];
    const chat = makePane(null);
    chat.tabs = [{ component: "chat" }];
    const other = makePane(null);
    other.tabs = [{ component: "chat" }];
    const t = makeSplit("row", [side, chat, other]);
    const opened = openFormBeside(t, "agentform", createRef, chat.id);
    const moved = movePane(opened.tree, opened.paneId, other.id, "after");
    assert.notEqual(moved, opened.tree, "the form pane moved");

    const cron = openFormBeside(moved, "cronform", createRef, chat.id);
    assert.equal(cron.action, "tabbed");
    assert.equal(cron.paneId, opened.paneId, "the moved pane takes the cron tab");
    assert.equal(mainPaneCount(cron.tree), 3, "no new split");
    const seat = asPaneOf(cron.tree, opened.paneId);
    assert.equal(seat.tabs.length, 2);
    assert.equal(seat.tabs[1]!.component, "cronform");
    assert.equal(seat.active, 1, "the newest tab is in front");
  });

  it("another chat pane shares the ONE form pane - a second split never opens", () => {
    const side = makePane("sidebar", 264, "left");
    side.tabs = [{ component: "sidebar" }];
    const chatA = makePane(null);
    chatA.tabs = [{ component: "chat" }];
    const chatB = makePane(null);
    chatB.tabs = [{ component: "chat" }];
    const t = makeSplit("row", [side, chatA, chatB]);
    const besideA = openFormBeside(t, "agentform", editRef("a"), chatA.id);
    assert.equal(besideA.action, "created");
    assert.equal(mainPaneCount(besideA.tree), 3);
    const besideB = openFormBeside(besideA.tree, "agentform", editRef("b"), chatB.id);
    assert.equal(besideB.action, "tabbed", "the existing form pane takes the form");
    assert.equal(besideB.paneId, besideA.paneId);
    assert.equal(mainPaneCount(besideB.tree), 3, "no second split");
    const seat = asPaneOf(besideB.tree, besideB.paneId);
    assert.equal(seat.tabs.length, 2);
    assert.equal(seat.tabs[1]!.form!.name, "b");
    assert.equal(seat.active, 1, "the newest tab is shown");
  });
});

// the layout record --------------------------------------------------------

describe("the form payload survives the layout record", () => {
  it("round-trips the target name through serialize/deserializeLayout", () => {
    const { t, chat } = shell();
    const opened = openFormBeside(t, "agentform", editRef("scout"), chat.id);
    const raw = serialize(opened.tree, []);
    const back = deserializeLayout(raw)!;
    assert.ok(back, "the record loads");
    const seat = formPanes(back.tree)[0]!;
    assert.equal(seat.tabs[seat.active]!.form!.name, "scout");
  });

  it("an unreadable form payload is repaired away, never rendered", () => {
    const { t, chat } = shell();
    const opened = openFormBeside(t, "agentform", editRef("scout"), chat.id);
    const raw = JSON.parse(serialize(opened.tree, [])) as {
      tree: { children: Array<{ children?: Array<{ tabs?: Array<{ component: string; form?: unknown }> }> }> };
    };
    const walk = (n: { children?: unknown[]; tabs?: Array<{ component: string; form?: unknown }> }): void => {
      for (const tab of n.tabs ?? []) if (tab.component === "agentform") tab.form = { name: 7 };
      for (const c of (n.children ?? []) as typeof n[]) walk(c);
    };
    walk(raw.tree as never);
    const back = deserializeLayout(JSON.stringify(raw));
    assert.equal(back, null, "a writer bug's bad payload rejects the strict record");
  });

  it("navTabId names the form target so two form tabs never collide in one pane", () => {
    const a: FormRef = { name: "" };
    assert.notEqual(
      navTabId({ component: "agentform", form: a }),
      navTabId({ component: "agentform", form: editRef("scout") }),
    );
    assert.equal(navTabId({ component: "agentform", form: editRef("scout") }), "form:agentform:scout");
  });
});

// the opener through the store ---------------------------------------------

describe("openFormPane rides the dock store", () => {
  it("opens in a main pane beside the chat, never in the sidebar, and persists", async () => {
    const { t, side } = shell();
    const store = new MemoryStorage() as unknown as Storage;
    store.setItem(DOCK_LAYOUT_KEY, serialize(t));
    const dock = createDock(store);
    await flush();

    dock.openFormPane("agentform", createRef);
    const seat = formPanes(dock.tree.value)[0]!;
    assert.ok(seat, "a form pane opened");
    assert.equal(findFormPane(dock.tree.value), seat.id);
    assert.ok(
      !asPaneOf(dock.tree.value, side.id).tabs.some((t) => t.component === "agentform"),
      "a sidebar is never a seat",
    );

    // the persisted record carries the payload: a reload restores the same form pane
    await flush();
    const raw = store.getItem(DOCK_LAYOUT_KEY);
    assert.ok(raw && raw.includes('"agentform"'), "the form tab is on the record");
    const reloaded = createDock(store);
    await flush();
    assert.ok(formPanes(reloaded.tree.value).length === 1, "the form pane comes back");
  });

  it("every form shares the one second pane and the newest tab comes to the front", async () => {
    const { t } = shell();
    const store = new MemoryStorage() as unknown as Storage;
    store.setItem(DOCK_LAYOUT_KEY, serialize(t));
    const dock = createDock(store);
    await flush();

    dock.openFormPane("agentform", createRef);
    assert.equal(mainPaneCount(dock.tree.value), 2, "the list and the form pane");
    dock.openFormPane("agentform", editRef("scout"));
    assert.equal(mainPaneCount(dock.tree.value), 2, "an agent edit joins the form pane");
    dock.openFormPane("cronform", createRef);
    assert.equal(mainPaneCount(dock.tree.value), 2, "a cron form joins the form pane");

    const panes = formPanes(dock.tree.value);
    assert.equal(panes.length, 1, "ONE form pane");
    const seat = panes[0]!;
    assert.equal(seat.tabs.length, 3);
    assert.deepEqual(comps(seat), ["agentform", "agentform", "cronform"]);
    assert.equal(seat.active, 2, "the cron tab is in front");
  });

  it("opening the same form twice keeps its one tab, in front", async () => {
    const { t } = shell();
    const store = new MemoryStorage() as unknown as Storage;
    store.setItem(DOCK_LAYOUT_KEY, serialize(t));
    const dock = createDock(store);
    await flush();

    dock.openFormPane("agentform", createRef);
    dock.openFormPane("agentform", createRef);
    assert.equal(mainPaneCount(dock.tree.value), 2, "no second split");
    const panes = formPanes(dock.tree.value);
    assert.equal(panes.length, 1);
    assert.equal(panes[0]!.tabs.length, 1, "no second tab");
    assert.equal(panes[0]!.active, 0);
  });
});

// the wiring -----------------------------------------------------------------

describe("the door and the pane's wiring", () => {
  const app = read("app/app.vue");
  const panel = read("../harness/agents/ui/AgentsPanel.vue");

  it("the panel copies the event literals the shell listens on", () => {
    assert.equal(AGENT_FORM_OPEN_EVENT, "omega:open-agent-form");
    assert.equal(AGENT_FORM_CLOSE_EVENT, "omega:close-agent-form");
    assert.equal(AGENTS_CHANGED_EVENT, "omega:agents-changed");
    assert.match(app, /const AGENT_FORM_OPEN_EVENT = "omega:open-agent-form";/);
    assert.match(app, /const AGENT_FORM_CLOSE_EVENT = "omega:close-agent-form";/);
    assert.match(
      app,
      /window\.addEventListener\(AGENT_FORM_OPEN_EVENT, onAgentFormOpenEvent\)/,
    );
    assert.match(
      app,
      /dock\.openFormPane\("agentform", \{ name \}\)/,
      "the shell opens the pane through the dock's opener",
    );
    assert.match(app, /window\.addEventListener\(AGENT_FORM_CLOSE_EVENT, onAgentFormCloseEvent\)/);
    assert.match(
      app,
      /if \(pane && pane\.tabs\.length <= 1\) rawDock\.remove\(found\.paneId\);/,
      "a lone form pane closes whole - a pane's last tab never closeTab's",
    );
  });

  it("app.vue mounts the pane in its own dock outlet, fed by the tab's form payload", () => {
    assert.match(
      app,
      /<template #pane-agentform="\{ tab \}">[\s\S]{0,260}?<AgentsPanel[\s\S]{0,120}?:form-agent="tab\.form\?\.name \?\? ''"/,
      "the outlet mounts AgentsPanel in form mode",
    );
    assert.match(app, /return agentFormTabTitle\(tab\.form\)/, "the chip names the target");
  });

  it("the outlet has no isMobile gate - a narrow viewport gets the same pane as the viewer", () => {
    const block = app.match(/<template #pane-agentform="\{ tab \}">[\s\S]*?<\/template>/)?.[0] ?? "";
    assert.ok(block.includes("<AgentsPanel"), "the outlet still mounts the form");
    assert.ok(!block.includes("isMobile"), "no viewport guard: the + and edit doors work below 360px");
  });

  it("the row's edit action and the empty space's New agent both ride the one door", () => {
    const list = readFileSync(new URL("../../harness/store/ui/AgentChatList.vue", import.meta.url), "utf8");
    assert.match(
      list,
      /function openAgentForm\(name: string\): void \{\s*window\.dispatchEvent\(new CustomEvent\(AGENT_FORM_OPEN_EVENT, \{ detail: \{ name \} \}\)\);/,
      "the dispatch is the copied literal",
    );
    assert.match(list, /edit: \(\) => openAgentForm\(a\.name\)/, "the row's edit opens the pane pre-filled");
    assert.match(list, /newAgent: \(\) => openAgentForm\(""\)/, "the empty space opens the create form");
    assert.ok(!panel.includes("showCreate"), "the inline create toggle died");
    assert.ok(
      !panel.includes("AGENT_FORM_OPEN_EVENT"),
      "the form pane never opens a second form - the list owns both doors",
    );
  });

  it("the pane writes through the agents API: POST /agents or PUT /agents/{name}", () => {
    assert.match(panel, /const req = createRequest\(create\);/);
    assert.match(panel, /method: "POST"/);
    assert.match(panel, /const follow = createFollowUp\(create\);/);
    assert.match(panel, /method: "PUT"/);
    assert.match(panel, /const saved = name === DefaultAgentName \? defaultAgentSaved\(p, scope\) : p;/);
    assert.match(panel, /const body = editRequest\(d, saved, fieldChips\(scope\)\);/);
    // the mode switch and the switches are rendered and written from the pane
    assert.match(panel, /aria-label="one-tool mode"/);
    assert.match(panel, /aria-label="feature switches"/);
    assert.match(panel, /:checked="editDraft\[formName\]\.mode === 'one-tool'"/);
    assert.match(panel, /@update:checked="setEditOneTool\(formName, \$event\)"/);
    assert.match(panel, /v-model="editDraft\[formName\]\.switches\[f\]"/);
    assert.match(panel, /v-model="create\.switches\[f\]"/);
  });
});

// the form layout, mounted -------------------------------------------------

interface HostNode {
  type: string;
  props: Record<string, unknown>;
  children: HostNode[];
  text: string;
  parent: HostNode | null;
  focus: () => void;
  scrollIntoView: () => void;
  getBoundingClientRect: () => {
    top: number;
    bottom: number;
    left: number;
    right: number;
    width: number;
    height: number;
  };
}

function hostNode(type: string): HostNode {
  return {
    type,
    props: {},
    children: [],
    text: "",
    parent: null,
    focus: () => undefined,
    scrollIntoView: () => undefined,
    getBoundingClientRect: () => ({
      top: 0,
      bottom: 0,
      left: 0,
      right: 0,
      width: 0,
      height: 0,
    }),
  };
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

const repoRoot = fileURLToPath(new URL("../..", import.meta.url));
const ROW = "/@fs/" + repoRoot.replace(/\/$/, "") + "/harness/agents/ui/AgentsPanel.vue";

// the real default row: main has no agent config file, so it carries no toggles,
// skills_allow or inherits key - an absent list there means everything the host offers.
const AGENT_MAIN = {
  name: "default",
  dir: "/home/x/.omega",
  features: ["memory", "web", "cron", "skills"],
  switches: { web: false },
  skills: ["probe"],
  session_count: 0,
  skill_count: 1,
  memory_size: 0,
};

const AGENT = {
  name: "scout",
  dir: "/home/x/.omega/agents/scout",
  description: "patrols",
  features: ["memory", "web", "cron", "skills"],
  toggles: ["cron"],
  skills: ["probe"],
  session_count: 0,
  skill_count: 1,
  memory_size: 0,
  mode: "normal",
  switches: { memory: true, web: true, cron: true, skills: true },
};

const SCOPE = {
  name: "scout",
  groups: [
    {
      key: "provider",
      overridden: false,
      knobs: [
        { key: "provider.instance", value: "default", overridden: false },
        { key: "provider.model_name", value: "glm-5.4", overridden: false },
      ],
    },
    {
      key: "system_prompt",
      overridden: false,
      knobs: [{ key: "system_prompt", value: "be brief", overridden: false }],
    },
    {
      key: "max_turns",
      overridden: false,
      knobs: [{ key: "max_turns", value: 100, overridden: false }],
    },
  ],
};

// the default agent's own values: the home config carries them, so every knob is its own
// (overridden true - there is no inherit above the default agent).
const DEFAULT_SCOPE = {
  name: "default",
  groups: [
    {
      key: "provider",
      overridden: true,
      knobs: [
        { key: "provider.instance", value: "work", overridden: true },
        { key: "provider.model_name", value: "glm-5.4", overridden: true },
      ],
    },
    {
      key: "system_prompt",
      overridden: true,
      knobs: [{ key: "system_prompt", value: "be brief", overridden: true }],
    },
    {
      key: "description",
      overridden: true,
      knobs: [{ key: "description", value: "the main agent", overridden: true }],
    },
    {
      key: "max_turns",
      overridden: true,
      knobs: [{ key: "max_turns", value: 40, overridden: true }],
    },
  ],
};

interface PaneState {
  loading: boolean;
  loadError: string;
  profiles: unknown[];
  formName: string;
  isDefaultForm: boolean;
  defaultConfigLabel: string;
  editDraft: Record<string, {
    description: string;
    system_prompt: string;
    provider_instance: string;
    model_name: string;
    max_turns: string | number;
    mode: string;
    switches: Record<string, boolean>;
    toggles: string[];
    skills_allow: string[];
    inherit: Record<string, boolean>;
  }>;
  saveAgentEdit: (name: string) => Promise<void>;
  create: {
    name: string;
    description: string;
    system_prompt: string;
    provider_instance: string;
    model_name: string;
    max_turns: string | number;
    mode: string;
    switches: Record<string, boolean>;
    toggles: string[];
    skills_allow: string[];
    inherit: Record<string, boolean>;
  };
  createAgentSettings: (d: {
    system_prompt: string;
    provider_instance: string;
    max_turns: string | number;
  }) => { fields: Record<string, unknown>; invalid?: string };
  createInheritNote: (scope: unknown, key: string) => string;
  scopeValue: (scope: unknown, key: string) => string;
  mainScope: unknown;
  createError: string;
  createToolChoices: string[];
  createSkills: string[];
  createFeatureOn: number;
  createToolOn: number;
  createSkillOn: number;
  createCopyOn: number;
  setCreateFeatures: (on: boolean) => void;
  setCreateTools: (on: boolean) => void;
  setCreateSkills: (on: boolean) => void;
  setCreateCopy: (on: boolean) => void;
  submitCreate: () => Promise<void>;
  editFeatureOn: (name: string) => number;
  editToolOn: (name: string) => number;
  editSkillOn: (name: string) => number;
  editCopyOn: (name: string) => number;
  setEditTools: (name: string, on: boolean) => void;
  setEditCopy: (name: string, on: boolean) => void;
  modelNames: string[];
  modelGroups: Array<{ name: string; models: string[] }>;
  mainModel: string;
  createModelValue: string;
  createModelNote: string;
  editModelValue: (name: string) => string;
  fieldNote: (name: string, key: string) => string;
  chipInherited: (name: string, key: string) => boolean;
  setEditOneTool: (name: string, checked: boolean) => void;
  setCreateOneTool: (checked: boolean) => void;
  resetField: (name: string, key: string) => Promise<void>;
}

interface Call {
  url: string;
  method: string;
  body: unknown;
}

function json(payload: unknown): Response {
  return new Response(JSON.stringify(payload), {
    status: 200,
    headers: { "Content-Type": "application/json" },
  });
}

let server: ViteDevServer | null = null;
let savedFetch: typeof globalThis.fetch;
let calls: Call[] = [];
let events: { type: string; detail: unknown }[] = [];

// Vite's default cacheDir is the shared node_modules/.vite, so parallel test
// files (and a live dev server on the same install) rewrite one dependency
// cache at once and a boot can wait on the optimizer forever. Each run gets a
// private dir, and the two boot awaits are bounded so a wedge fails the test.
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

const viteCacheDir = mkdtempSync(join(tmpdir(), "omega-agentpane-vite-"));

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

function stubBrowser(): () => void {
  const g = globalThis as unknown as { window?: unknown; document?: unknown };
  const savedWindow = g.window;
  const savedDocument = g.document;
  g.window = {
    addEventListener: () => {},
    removeEventListener: () => {},
    innerHeight: 1000,
    dispatchEvent: (event: Event) => {
      events.push({ type: event.type, detail: (event as CustomEvent).detail });
      return true;
    },
  };
  g.document = {
    addEventListener: () => {},
    removeEventListener: () => {},
    activeElement: null,
  };
  return () => {
    g.window = savedWindow;
    g.document = savedDocument;
  };
}

async function mountForm(props: { formAgent?: string }, main: Record<string, unknown> = AGENT_MAIN): Promise<{
  state: PaneState;
  root: HostNode;
  unmount: () => void;
}> {
  const Tab = (await bounded("vite ssrLoadModule of the agents panel", server!.ssrLoadModule(ROW)))
    .default;
  savedFetch = globalThis.fetch;
  calls = [];
  events = [];
  globalThis.fetch = (async (input: string | URL, init?: RequestInit) => {
    const url = String(input);
    const method = init?.method ?? "GET";
    calls.push({
      url,
      method,
      body: typeof init?.body === "string" ? JSON.parse(init.body) : undefined,
    });
    if (url === "/modules")
      return json({
        modules: [
          { name: "cron", state: "mounted", toggleable: true },
          { name: "skills", state: "mounted", toggleable: true },
          { name: "trust", state: "mounted", toggleable: true },
        ],
      });
    if (url === "/models")
      return json({
        current: "glm-5.4",
        models: ["glm-5.4", "llama3", "qwen3"],
        providers: [
          { name: "default", models: ["glm-5.4", "llama3"] },
          { name: "backup", models: ["qwen3"] },
        ],
      });
    if (url === "/settings")
      return json({
        groups: [
          {
            key: "provider",
            knobs: [{ key: "provider.instances", value: [{ name: "work" }] }],
          },
        ],
        scopes: [SCOPE],
      });
    if (url === "/settings?default=1")
      return json({
        groups: [
          {
            key: "provider",
            knobs: [{ key: "provider.instances", value: [{ name: "work" }] }],
          },
        ],
        scopes: [DEFAULT_SCOPE],
      });
    if (url === "/config/resolved")
      return json({ config_path: "/home/x/.omega/config/config.yaml" });
    if (url === "/agents/default" && method === "PUT") return json({});
    if (url === "/agents/default") return json(main);
    if (url === "/agents/scout" && method === "PUT") return json({});
    if (url === "/agents/scout") return json(AGENT);
    if (url === "/agents") return json([main, AGENT]);
    return json({});
  }) as typeof globalThis.fetch;
  const restoreBrowser = stubBrowser();

  const parent = defineComponent({ setup: () => () => h(Tab, props) });
  const application = renderer.createApp(parent);
  application.provide(ssrContextKey, { modules: new Set<string>() });
  application.config.warnHandler = () => {};
  const rootNode = hostNode("#test");
  application.mount(rootNode);
  const state = (
    application._instance as unknown as {
      subTree: { component: { setupState: PaneState } };
    }
  ).subTree.component.setupState;

  const start = Date.now();
  while (
    (state.loading || (state.profiles.length === 0 && !state.loadError)) &&
    Date.now() - start < 2000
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
      restoreBrowser();
    },
  };
}

describe("the agent form layout", () => {
  const src = () => read("../harness/agents/ui/AgentsPanel.vue");

  it("the create form and the edit form both carry the two-column grid, folding at 760px", async () => {
    const panel = src();
    const createSlice = panel.slice(
      panel.indexOf('class="agents-create"'),
      panel.indexOf("<!-- THE SAME PANE"),
    );
    const editSlice = panel.slice(panel.indexOf('class="agents-edit"'));
    assert.match(createSlice, /class="agents-editor-grid"/, "the create form uses the grid");
    assert.match(editSlice, /class="agents-editor-grid"/, "the edit form uses the same grid");
    assert.match(
      createSlice,
      /class="agents-editor-field agents-editor-wide">\s*<span class="agents-field-label">description/,
      "create: description spans both columns",
    );
    assert.match(
      editSlice,
      /class="agents-editor-field agents-editor-wide">\s*<span class="agents-field-label">description/,
      "edit: description spans both columns",
    );
    assert.match(
      editSlice,
      /class="agents-editor-field agents-editor-wide">\s*<div class="agents-field-head">\s*<span class="agents-field-label">system prompt/,
      "edit: system prompt spans both columns",
    );
    assert.match(panel, /\.agents-editor-grid \{[\s\S]{0,80}?grid-template-columns: 1fr 1fr;/);
    assert.match(
      panel,
      /@container \(max-width: 760px\) \{\s*\.agents-editor-grid \{\s*grid-template-columns: 1fr;/,
      "one column on a narrow pane",
    );

    const create = await mountForm({ formAgent: "" });
    assert.equal(create.state.formName, "", "the create pane mounts on the empty name");
    assert.equal(create.state.createModelValue, "default", "create inherits the model by default");
    assert.match(create.state.createModelNote, /model inherited from main/);
    create.unmount();
    const edit = await mountForm({ formAgent: "scout" });
    assert.equal(edit.state.formName, "scout", "the edit pane targets the agent it was opened for");
    assert.ok(edit.state.editDraft.scout, "the edit draft seeded");
    edit.unmount();
  });

  it("the save result renders in the pinned save bar, not behind the lists", () => {
    const panel = src();
    const createStart = panel.indexOf('class="agents-create"');
    const createSlice = panel.slice(createStart, panel.indexOf("<!-- THE SAME PANE", createStart));
    const createScroll = createSlice.slice(
      createSlice.indexOf('class="agents-form-scroll"'),
      createSlice.indexOf('class="agents-savebar"'),
    );
    const createBar = createSlice.slice(createSlice.indexOf('class="agents-savebar"'));
    assert.doesNotMatch(createScroll, /createError/, "create: the error is not behind the lists");
    assert.match(
      createBar,
      /<p\s+v-if="createError"\s+class="agents-editor-error">\{\{ createError \}\}<\/p>/,
      "create: the error rides the save bar",
    );

    const editStart = panel.indexOf('class="agents-edit"');
    const editSlice = panel.slice(editStart, panel.indexOf("</form>", editStart));
    const editScroll = editSlice.slice(
      editSlice.indexOf('class="agents-form-scroll"'),
      editSlice.indexOf('class="agents-savebar"'),
    );
    const editBar = editSlice.slice(editSlice.indexOf('class="agents-savebar"'));
    assert.doesNotMatch(
      editScroll,
      /agents-edit-msg/,
      "edit: the save result is not behind the lists",
    );
    assert.match(
      editBar,
      /<p\s+v-if="editMsg\[formName\]"\s+class="agents-edit-msg">\{\{ editMsg\[formName\] \}\}<\/p>/,
      "edit: the save result rides the save bar",
    );
    assert.match(
      editBar,
      /<span\s+v-if="deleteError\[formName\]"\s+class="agents-editor-error">/,
      "delete: the error rides the save bar too",
    );
    assert.match(
      panel,
      /\.agents-savebar \{[\s\S]{0,120}?flex: none;/,
      "the bar never scrolls out of view",
    );
  });

  it("the model picker lists the models with the search and its first entry inherits from main", async () => {
    const { state, unmount } = await mountForm({ formAgent: "scout" });
    assert.deepEqual(state.modelNames, ["glm-5.4", "llama3", "qwen3"], "GET /models feeds the picker");
    assert.equal(state.modelGroups.length, 2, "the provider sections ride the picker");
    assert.equal(state.mainModel, "glm-5.4");
    assert.equal(state.editModelValue("scout"), "default", "the inherited model is the picker's default");
    assert.equal(
      state.fieldNote("scout", "provider.model_name"),
      "model inherited from main (glm-5.4)",
      "the grey line names the main model",
    );
    const panel = src();
    assert.equal(
      (panel.match(/:inherit-row="true"/g) ?? []).length,
      1,
      "the create form turns the inherit row on",
    );
    assert.equal(
      (panel.match(/:inherit-row="!isDefaultForm"/g) ?? []).length,
      1,
      "the edit form turns it on for an agent home and off for the default agent",
    );
    assert.equal(
      (panel.match(/inherit-label="inherit from main"/g) ?? []).length,
      2,
    );
    assert.equal((panel.match(/inherit-chip="main"/g) ?? []).length, 2);
    assert.equal(
      (panel.match(/inherit-title="follow the model the main agent runs"/g) ?? []).length,
      2,
      "the inherit row's tooltip names the main agent, not the chat",
    );
    assert.equal(
      (panel.match(/@refresh-models="loadModels"/g) ?? []).length,
      2,
      "refresh models re-reads the catalog in both forms",
    );
    assert.match(panel, /aria-label="model name"/);

    const picker = read("app/components/chat/ModelSelect.vue");
    assert.match(picker, /class="model-search"/, "the search field ships");
    assert.match(picker, /placeholder="filter models"/);
    assert.match(picker, /v-if="inheritRow"/, "the inherit row renders");
    assert.match(picker, /\{\{ inheritLabel \?\? INHERIT_LABEL \}\}/);
    assert.match(
      picker,
      /:title="inheritTitle \?\? 'follow the model the current chat runs'"/,
      "the inherit tooltip is a prop with the composer's voice as the floor",
    );
    assert.ok(
      picker.indexOf("model-inherit") < picker.indexOf('class="model-body"'),
      "the inherit row is the first entry, above every provider section",
    );
    unmount();
  });

  it("a new agent starts with every box the main agent has on, trust among them", async () => {
    const { state, unmount } = await mountForm({ formAgent: "" });
    assert.deepEqual(state.create.toggles, ["cron", "skills", "trust"], "main's absent list means every offered tool is on, trust included");
    assert.deepEqual(state.create.skills_allow, ["probe"], "every skill in main's registry is on");
    assert.deepEqual(
      state.create.inherit,
      { skills: false, soul: false, user: false, memory: false },
      "main carries no copy kinds: absent inherits means none on",
    );
    assert.equal(state.create.switches.memory, true, "a main-on feature starts on");
    assert.equal(state.create.switches.web, false, "a main-off feature starts off");
    assert.deepEqual(
      state.createToolChoices,
      ["cron", "skills", "trust"],
      "trust renders as one box of the tools list",
    );
    assert.deepEqual(state.createSkills, ["probe"]);
    assert.equal(state.createFeatureOn, 3, "memory, cron and skills are on");
    assert.equal(state.createToolOn, 3);
    assert.equal(state.createSkillOn, 1);
    assert.equal(state.createCopyOn, 0);

    // all off on the tools list flips that list alone
    state.setCreateTools(false);
    assert.deepEqual(state.create.toggles, [], "every tool box went off");
    assert.deepEqual(state.create.skills_allow, ["probe"], "the skills boxes stayed on");
    assert.equal(state.create.switches.memory, true, "the feature boxes stayed on");
    state.setCreateTools(true);
    assert.deepEqual(state.create.toggles, ["cron", "skills", "trust"], "all on brings them back");

    // all on on the copy list flips that list alone
    state.setCreateCopy(true);
    assert.equal(state.createCopyOn, 4);
    assert.equal(state.createToolOn, 3, "the tools list stayed on");
    state.setCreateCopy(false);
    assert.equal(state.createCopyOn, 0);

    // the save sends the lists of the form: switches in POST, lists in the follow-up PUT
    state.create.name = "rook";
    await state.submitCreate();
    const post = calls.find((c) => c.method === "POST" && c.url === "/agents");
    assert.deepEqual(
      (post?.body as Record<string, unknown>).switches,
      { web: false },
      "the off feature travels in the create body",
    );
    const put = calls.find((c) => c.method === "PUT" && c.url === "/agents/rook");
    assert.deepEqual(put?.body, {
      toggles: ["cron", "skills", "trust"],
      skills_allow: ["probe"],
      inherit: { skills: false, soul: false, user: false, memory: false },
    }, "the lists ride the PUT; the copy list was cleared before the save");
    unmount();
  });

  it("a main agent with explicit lists starts the new form with only what it has on", async () => {
    const explicitMain = {
      ...AGENT_MAIN,
      toggles: ["cron", "skills"],
      skills_allow: ["probe"],
      inherits: ["skills", "memory"],
    };
    const { state, unmount } = await mountForm({ formAgent: "" }, explicitMain);
    assert.deepEqual(state.create.toggles, ["cron", "skills"], "trust is off when main's explicit tools leave it out");
    assert.equal(state.createToolOn, 2);
    assert.deepEqual(state.create.skills_allow, ["probe"]);
    assert.deepEqual(
      state.create.inherit,
      { skills: true, soul: false, user: false, memory: true },
      "main's copy kinds are on",
    );
    assert.equal(state.createCopyOn, 2);
    state.setCreateCopy(false);
    assert.equal(state.createToolOn, 2, "the tools list stayed as main had it");
    unmount();
  });

  it("the edit form keeps the agent's own lists and flips one list at a time", async () => {
    const { state, unmount } = await mountForm({ formAgent: "scout" });
    assert.deepEqual(state.editDraft.scout!.toggles, ["cron"], "the agent's own tools, not main's");
    assert.equal(state.editToolOn("scout"), 1);
    assert.equal(state.editCopyOn("scout"), 0, "the agent had no copy kinds on");
    state.setEditTools("scout", true);
    assert.deepEqual(state.editDraft.scout!.toggles, ["cron", "skills", "trust"], "all on takes the offered union");
    assert.equal(state.editCopyOn("scout"), 0, "the copy list stayed untouched");
    state.setEditTools("scout", false);
    assert.deepEqual(state.editDraft.scout!.toggles, [], "all off empties the list");
    state.setEditCopy("scout", true);
    assert.equal(state.editCopyOn("scout"), 4);
    assert.equal(state.editToolOn("scout"), 0, "the tools list stayed empty");
    unmount();
  });

  it("the one-tool switch changes between the two modes and shows its grey line", async () => {
    const edit = await mountForm({ formAgent: "scout" });
    assert.equal(edit.state.editDraft.scout!.mode, "normal");
    edit.state.setEditOneTool("scout", true);
    assert.equal(edit.state.editDraft.scout!.mode, "one-tool", "on is the one-tool mode");
    edit.state.setEditOneTool("scout", false);
    assert.equal(edit.state.editDraft.scout!.mode, "normal", "off is the normal mode");
    edit.unmount();

    const create = await mountForm({ formAgent: "" });
    assert.equal(create.state.create.mode, "normal");
    create.state.setCreateOneTool(true);
    assert.equal(create.state.create.mode, "one-tool");
    create.state.setCreateOneTool(false);
    assert.equal(create.state.create.mode, "normal");
    create.unmount();

    const panel = src();
    assert.match(
      panel,
      /<SwitchControl[\s\S]{0,180}?:checked="editDraft\[formName\]\.mode === 'one-tool'"[\s\S]{0,120}?aria-label="one-tool mode"[\s\S]{0,80}?@update:checked="setEditOneTool\(formName, \$event\)"/,
      "the edit switch is the one-tool control",
    );
    const grey = "off means the normal mode with the selected tools";
    assert.ok(
      (panel.match(new RegExp(grey, "g")) ?? []).length >= 2,
      "one grey line under the edit switch and one under the create switch",
    );
    const sw = read("app/components/ui/SwitchControl.vue");
    assert.match(sw, /import \{ Switch, SwitchThumb \} from "@ui-sdk\/vue\/switch"/, "the switch rides the kit");
    assert.match(sw, /:checked="checked"/, "the checked state binds the kit control");
    assert.match(sw, /@update:checked="emit\('update:checked', \$event\)"/);
    assert.match(sw, /<SwitchThumb class="switch-control-thumb" \/>/, "the knob is the kit's thumb part");
    assert.match(sw, /<style>/, "the look is unscoped: the kit's two-root Switch drops the scope attribute");
    assert.doesNotMatch(sw, /<style scoped>/, "a scoped rule never paints the rendered button");
    assert.match(
      sw,
      /\.switch-control \{[\s\S]*?width: 34px;[\s\S]*?height: 18px;[\s\S]*?background: var\(--stroke\);/,
      "the track is 34 by 18 px, off in the stroke token",
    );
    assert.match(
      sw,
      /\.switch-control-thumb \{[\s\S]*?width: 14px;[\s\S]*?height: 14px;[\s\S]*?background: var\(--text\);/,
      "the knob is 14 px in the text token",
    );
    assert.match(
      sw,
      /\.switch-control\[aria-checked="true"\] \{[\s\S]*?background: var\(--accent\);/,
      "the on state paints the track in the accent",
    );
    assert.match(
      sw,
      /\.switch-control\[aria-checked="true"\] \.switch-control-thumb \{[\s\S]*?left: 16px;/,
      "the on state slides the knob to the other end",
    );
    assert.match(
      sw,
      /\.switch-control:focus-visible \{[\s\S]*?outline: 2px solid var\(--accent\);/,
      "the keyboard focus ring shows",
    );
  });

  it("the knob element paints in its token and slides on aria-checked", async () => {
    const sw = read("app/components/ui/SwitchControl.vue");
    assert.match(
      sw,
      /<SwitchThumb class="switch-control-thumb" \/>/,
      "the knob is a rendered thumb inside the switch button",
    );
    assert.match(
      sw,
      /\.switch-control-thumb \{[\s\S]*?position: absolute;[\s\S]*?border-radius: 50%;[\s\S]*?background: var\(--text\);/,
      "the knob rule paints the round thumb in the text token, in both themes",
    );
    assert.match(
      sw,
      /\.switch-control\[aria-checked="true"\] \.switch-control-thumb \{[\s\S]*?left: 16px;/,
      "the on state slides the knob by the aria-checked attribute tests and readers see",
    );
    assert.doesNotMatch(
      sw,
      /<style scoped>/,
      "the look stays global: the kit's two-root Switch carries no scope attribute",
    );
  });

  it("a new agent starts on inherit for every setting of its own, with main's value beside it", async () => {
    const { state, unmount } = await mountForm({ formAgent: "" });
    assert.ok(calls.some((c) => c.url === "/settings?default=1"), "the create form reads the default slice");
    assert.equal(state.create.system_prompt, "", "system prompt starts on inherit");
    assert.equal(state.create.provider_instance, "", "provider instance starts on inherit");
    assert.equal(state.create.model_name, "", "model starts on inherit");
    assert.equal(String(state.create.max_turns), "", "max turns start on inherit");
    assert.equal(state.createInheritNote(state.mainScope, "system_prompt"), "system prompt inherited from main (be brief)");
    assert.equal(state.createInheritNote(state.mainScope, "provider.instance"), "provider inherited from main (work)");
    assert.equal(state.createInheritNote(state.mainScope, "max_turns"), "max turns inherited from main (40)");
    assert.equal(scopeValue(state.mainScope as never, "provider.model_name"), "glm-5.4");
    // a named setting rides the follow-up PUT on the new agent; the untouched ones stay absent
    state.create.name = "rook";
    state.create.system_prompt = "patrol prompt";
    state.create.provider_instance = "work";
    state.create.max_turns = 7;
    await state.submitCreate();
    const put = calls.find((c) => c.method === "PUT" && c.url === "/agents/rook");
    assert.deepEqual(put?.body, {
      system_prompt: "patrol prompt",
      provider_instance: "work",
      max_turns: 7,
      toggles: ["cron", "skills", "trust"],
      skills_allow: ["probe"],
      inherit: { skills: false, soul: false, user: false, memory: false },
    });
    // a bad turn count is refused before the wire
    state.create.name = "rook2";
    state.create.max_turns = "7x";
    await state.submitCreate();
    assert.match(state.createError, /max turns/);
    assert.ok(!calls.some((c) => c.url === "/agents/rook2"), "nothing was written for a bad turn count");
    unmount();
  });

  it("a changed value loses the inherited badge and the button brings the inherited value back", async () => {
    const { state, unmount } = await mountForm({ formAgent: "scout" });
    assert.equal(state.chipInherited("scout", "system_prompt"), true, "an omitted field inherits");
    assert.equal(
      state.fieldNote("scout", "system_prompt"),
      "system prompt inherited from main (be brief)",
      "the grey line under the field",
    );
    state.editDraft.scout!.system_prompt = "custom prompt";
    assert.equal(
      state.chipInherited("scout", "system_prompt"),
      false,
      "a changed value loses the inherited badge",
    );
    await state.resetField("scout", "system_prompt");
    await new Promise((r) => setTimeout(r, 10));
    await nextTick();
    const put = calls.find((c) => c.method === "PUT" && c.url === "/agents/scout");
    assert.deepEqual(put?.body, { unset: ["system_prompt"] }, "the button unsets the override");
    assert.equal(state.editDraft.scout!.system_prompt, "be brief", "the inherited value returns");
    assert.equal(
      state.chipInherited("scout", "system_prompt"),
      true,
      "the badge returns with the inherited value",
    );
    const panel = src();
    assert.match(
      panel,
      /v-if="!isDefaultForm && chipInherited\(formName, 'system_prompt'\)"[\s\S]{0,360}?class="agents-field-note">\{\{ fieldNote\(formName, "system_prompt"\) \}\}/,
      "the badge and the grey line share one inherited state (the default agent's form has neither)",
    );
    assert.match(
      panel,
      /v-else-if="!isDefaultForm"[\s\S]{0,120}?class="agents-reset"[\s\S]{0,160}?@click="resetField\(formName, 'system_prompt'\)"/,
      "the reset button brings the inherited value back",
    );
    unmount();
  });

  it("the default agent opens the same form: home config values, no inherit rows, no delete, and the path note", async () => {
    const { state, unmount } = await mountForm({ formAgent: "default" });
    assert.equal(state.isDefaultForm, true, "the default agent is the same edit form");
    const draft = state.editDraft.default!;
    assert.ok(draft, "the default agent's draft seeded");
    assert.equal(draft.description, "the main agent", "description from the home config scope");
    assert.equal(draft.system_prompt, "be brief", "system prompt from the home config scope");
    assert.equal(draft.provider_instance, "work", "provider instance from the home config scope");
    assert.equal(draft.model_name, "glm-5.4", "model name from the home config scope");
    assert.equal(String(draft.max_turns), "40", "max turns from the home config scope");
    assert.deepEqual(draft.inherit, { skills: false, soul: false, user: false, memory: false });
    assert.equal(state.chipInherited("default", "system_prompt"), false, "no inherited value exists above it");
    assert.equal(state.fieldNote("default", "system_prompt"), "", "no inherited chip line");
    assert.equal(state.editModelValue("default"), "glm-5.4", "the picker shows the home config's model");
    assert.equal(state.defaultConfigLabel, "/home/x/.omega/config/config.yaml", "the note names the home config path");
    assert.ok(calls.some((c) => c.url === "/settings?default=1"), "the default scope is read");
    assert.ok(calls.some((c) => c.url === "/config/resolved"), "the config path is read");
    assert.ok(!calls.some((c) => c.url === "/settings"), "the plain scopes read is not used for the default agent");

    // a model change saves through the same agent-form wire (the shell maps it onto the home config)
    draft.model_name = "qwen3";
    await state.saveAgentEdit("default");
    const put = calls.find((c) => c.method === "PUT" && c.url === "/agents/default");
    assert.deepEqual(put?.body, { model_name: "qwen3" }, "the diff carries only the changed model");
    unmount();
  });
});
