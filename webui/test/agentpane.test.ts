// omega webui: the agent form pane - the plus button and a row's edit action open the
// agent view in a SECOND SPLIT PANE beside the list, the seat rule files and skills take.
// Pure tree ops first, then the store round trip and the wiring pins.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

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

  it("the plus button and the row's edit action both ride the one door", () => {
    assert.match(panel, /@click="openAgentForm\(\)"/, "the plus opens the create form pane");
    assert.match(panel, /@click="openAgentForm\(row\.name\)"/, "the row's edit opens the pane pre-filled");
    assert.match(
      panel,
      /new CustomEvent\(AGENT_FORM_OPEN_EVENT, \{ detail: \{ name \} \}\)/,
      "the dispatch is the copied literal",
    );
    assert.ok(!panel.includes("showCreate"), "the inline create toggle died");
  });

  it("the pane writes through the agents API: POST /agents or PUT /agents/{name}", () => {
    assert.match(panel, /const req = createRequest\(create\);/);
    assert.match(panel, /method: "POST"/);
    assert.match(panel, /const follow = createFollowUp\(create\);/);
    assert.match(panel, /method: "PUT"/);
    assert.match(panel, /const body = editRequest\(d, p, fieldChips\(scopeOf\(name\)\)\);/);
    // the mode and the switches are rendered and written from the pane
    assert.match(panel, /aria-label="agent mode"/);
    assert.match(panel, /aria-label="feature switches"/);
    assert.match(panel, /v-model="editDraft\[formName\]\.mode"/);
    assert.match(panel, /v-model="editDraft\[formName\]\.switches\[f\]"/);
    assert.match(panel, /v-model="create\.switches\[f\]"/);
  });
});
