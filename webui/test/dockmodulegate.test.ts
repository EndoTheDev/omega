// omega webui: THE RUNTIME MODULE GATE - the dock half. A module toggled off in settings
// dismounts on the server live; its tabs must leave every surface with it. These tests pin
// the ownership join (which module ships which pane), the predicate (owned AND off), the
// prune (the chip leaves the tree, nothing is remembered), the boot wiring, the all-off
// sweep Endo ran by hand, and the one data-read guard that keeps a gone route answering
// 404 JSON instead of the page.

import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import {
  DOCKABLES,
  DOCK_COMPONENTS,
  EMPTY_MODULE_GATE,
  MODULE_PANE_ALIASES,
  SHELL_MOUNTED_VIEWS,
  compositionModuleIds,
  moduleGated,
  moduleOwnership,
  type ModuleGate,
} from "../app/composables/dockables.ts";
import {
  DOCK_LAYOUT_KEY,
  createDock,
  deserializeLayout,
  findComponentTab,
  findEdgePane,
  findPane,
  makeSplit,
  pruneGatedTabs,
  sectionKeyOf,
  serialize,
  setSectionCollapsed,
  type DockComponentName,
  type DockNode,
  type DockPane,
} from "../app/composables/dock.ts";
import {
  apiFetch,
  installApiAccept,
  jsonAcceptInit,
  withJsonAccept,
} from "../app/composables/apiFetch.ts";

const here = dirname(fileURLToPath(import.meta.url));
const repoRoot = resolve(here, "..", "..");
const read = (...p: string[]) => readFileSync(join(repoRoot, ...p), "utf8");

/** the modules the two generated manifests name (read as text: they import .vue files) */
function manifestModules(): string[] {
  const modulesOf = (src: string) =>
    [...src.matchAll(/\{ module: "([^"]+)"/g)].map((m) => m[1]!);
  return [
    ...modulesOf(read("webui", "app", "composables", "module-panels.generated.ts")),
    ...modulesOf(read("webui", "app", "composables", "module-tabs.generated.ts")),
  ];
}

/** THE OWNERSHIP UNDER TEST: the real join, straight from the manifests on disk */
function ownership(): Map<string, string> {
  return moduleOwnership(manifestModules().map((module) => ({ module })));
}

/** the off set of ENDO'S EXPERIMENT: every capsule that opts into the toggleable tier */
function switchableModules(): string[] {
  const out: string[] = [];
  for (const name of readdirSync(join(repoRoot, "harness"))) {
    let src: string;
    try {
      src = read("harness", name, "plugin.go");
    } catch {
      continue; // a dir without a plugin file ships no module
    }
    if (/func \(p \*Plugin\) Toggleable\(\) bool \{ return true \}/.test(src)) out.push(name);
  }
  return out;
}

/** a gate literal: these ids have these owners, these modules are off */
function gateOf(owner: [string, string][], off: string[]): ModuleGate {
  return { owner: new Map(owner), off: new Set(off) };
}

/** a pane literal with the given seats (tests name their own pane ids) */
function paneOf(
  id: string,
  tabs: string[],
  active = 0,
  edge?: "left" | "right" | "bottom",
): DockPane {
  return {
    kind: "pane",
    id,
    tabs: tabs.map((component) => ({ component: component as DockComponentName })),
    active,
    fixed: null,
    ...(edge ? { edge } : {}),
  } as DockPane;
}

/** the inspector shell: [files, cron, skills] with cron active in the middle */
function inspectorPane(extra: Partial<DockPane> = {}): DockPane {
  return { ...paneOf("p-right", ["files", "cron", "skills"], 1, "right"), ...extra };
}

/** main pane + the inspector shell, the shipped shape in miniature */
function shell(pane: DockPane = inspectorPane()): DockNode {
  return makeSplit("row", [paneOf("p-main", ["chat"]), pane]);
}

function tabIds(tree: DockNode, paneId: string): string[] {
  const pane = findPane(tree, paneId);
  return pane ? pane.tabs.map((t) => t.component) : [];
}

/** every tab the tree hosts, stacked members included */
function allTabIds(tree: DockNode): string[] {
  const out: string[] = [];
  const walk = (n: DockNode) => {
    if (n.kind === "pane") {
      for (const t of n.tabs) {
        out.push(t.component);
        for (const m of t.members ?? []) out.push(m.component);
      }
      return;
    }
    n.children.forEach(walk);
  };
  walk(tree);
  return out;
}

class MemoryStorage {
  private m = new Map<string, string>();
  getItem(k: string): string | null {
    return this.m.get(k) ?? null;
  }
  setItem(k: string, v: string): void {
    this.m.set(k, v);
  }
  removeItem(k: string): void {
    this.m.delete(k);
  }
}

// 1. the predicate ----------------------------------------------------------

describe("the gate predicate: a module ships the pane AND that module is off", () => {
  it("hides a module-owned dockable whose module is off", () => {
    assert.equal(moduleGated("cron", gateOf([["cron", "cron"]], ["cron"])), true);
  });

  it("keeps a module-owned dockable whose module runs", () => {
    assert.equal(moduleGated("cron", gateOf([["cron", "cron"]], [])), false);
  });

  it("reads the OWNER, not the name: an aliased pane follows its module", () => {
    const gate = gateOf([["files", "files"], ["git", "files"]], ["files"]);
    assert.equal(moduleGated("git", gate), true, "GitPane ships from the files module");
    assert.equal(moduleGated("files", gate), true);
    assert.equal(moduleGated("git", gateOf([["git", "files"]], ["cron"])), false);
  });

  it("keeps a shell pane whose NAME sits in the off set", () => {
    const gate = gateOf([["cron", "cron"]], ["chat", "settings", "viewer"]);
    for (const id of ["chat", "settings", "viewer"]) {
      assert.equal(moduleGated(id, gate), false, `${id} has no owner`);
    }
  });

  it("hides nothing under the empty gate", () => {
    for (const d of DOCKABLES) {
      assert.equal(moduleGated(d.id, EMPTY_MODULE_GATE), false, d.id);
    }
  });
});

// 2. the ownership join -----------------------------------------------------

describe("the ownership join is DERIVED from the composition manifests", () => {
  it("names each module's own tab plus the views it ships under another id", () => {
    const owner = moduleOwnership([
      { module: "cron" },
      { module: "files" },
      { module: "store" },
    ]);
    assert.equal(owner.get("cron"), "cron", "the tab-capsule identity law");
    assert.equal(owner.get("files"), "files");
    assert.equal(owner.get("git"), "files", "GitPane is the files module's view");
    assert.equal(owner.get("sidebar"), "store", "AppSidebar is the store's view");
    assert.equal(owner.get("insights"), "store", "InsightsTab is the store's view");
    assert.equal(owner.get("chat"), undefined, "the chat pane is the shell's own");
  });

  it("covers the shell-mounted views the modules ship", () => {
    const owner = moduleOwnership([]);
    for (const id of SHELL_MOUNTED_VIEWS) {
      assert.equal(owner.get(id), id, `${id} ships from the module of its own name`);
    }
  });

  it("the real manifests own every capsule pane and no shell pane", () => {
    const owner = ownership();
    for (const capsule of [
      "sidebar",
      "agents",
      "insights",
      "git",
      "files",
      "cron",
      "skills",
      "tools",
      "kanban",
      "mcp",
      "terminal",
      "browser",
      "notifications",
      "observability",
    ]) {
      assert.equal(owner.has(capsule), true, `${capsule} ships from a module`);
    }
    for (const shellOwned of ["chat", "viewer", "settings"]) {
      assert.equal(owner.has(shellOwned), false, `${shellOwned} is the shell's own pane`);
    }
  });

  it("every alias id is a dockable the shell can render", () => {
    // a rename in DOCK_COMPONENTS (or in the alias table) must not leave the gate
    // watching an id no pane can carry
    for (const [module, ids] of Object.entries(MODULE_PANE_ALIASES)) {
      assert.notEqual(module, "", "an alias names its module");
      for (const id of ids) {
        assert.ok(
          (DOCK_COMPONENTS as readonly string[]).includes(id),
          `${id} is not a dockable component`,
        );
        assert.notEqual(id, module, `${id} needs no alias: its name IS the module's`);
      }
    }
  });

  it("tolerates a junk manifest entry instead of throwing", () => {
    const owner = moduleOwnership([{ module: "" }, { module: "cron" }] as {
      module: string;
    }[]);
    assert.equal(owner.get("cron"), "cron");
    assert.equal(owner.has(""), false, "an empty module name invents no pane");
    assert.deepEqual([...compositionModuleIds([])], []);
  });
});

// 3. the prune --------------------------------------------------------------

describe("pruneGatedTabs: the chip leaves and nothing is remembered", () => {
  it("removes the gated tab and keeps the rest in order", () => {
    const res = pruneGatedTabs(shell(), gateOf([["cron", "cron"]], ["cron"]));
    assert.equal(res.changed, true);
    assert.deepEqual(tabIds(res.tree, "p-right"), ["files", "skills"]);
  });

  it("moves the focus off a gated ACTIVE tab, never past the strip", () => {
    const res = pruneGatedTabs(shell(), gateOf([["cron", "cron"]], ["cron"]));
    const pane = findPane(res.tree, "p-right") as DockPane;
    assert.notEqual(pane.tabs[pane.active]?.component, "cron");
    assert.ok(pane.active >= 0 && pane.active < pane.tabs.length);
  });

  it("keeps a kept active tab active", () => {
    const pane = inspectorPane({ active: 2 }); // skills
    const res = pruneGatedTabs(shell(pane), gateOf([["cron", "cron"]], ["cron"]));
    const after = findPane(res.tree, "p-right") as DockPane;
    assert.equal(after.tabs[after.active]?.component, "skills");
  });

  it("is the SAME tree object when nothing is gated (no churn)", () => {
    const tree = shell();
    const res = pruneGatedTabs(tree, gateOf([["cron", "cron"]], []));
    assert.equal(res.changed, false);
    assert.equal(res.tree, tree);
  });

  it("prunes across every pane, main ones included", () => {
    const tree = makeSplit("row", [paneOf("p-main", ["browser", "chat"]), inspectorPane()]);
    const res = pruneGatedTabs(
      tree,
      gateOf([["cron", "cron"], ["browser", "browser"]], ["cron", "browser"]),
    );
    assert.deepEqual(tabIds(res.tree, "p-main"), ["chat"]);
    assert.ok(!allTabIds(res.tree).includes("cron"));
  });
});

// 4. the store --------------------------------------------------------------

describe("createDock: the gate is part of the store", () => {
  it("a boot with a module off carries no chip and keeps no seat", async () => {
    const store = new MemoryStorage();
    store.setItem(DOCK_LAYOUT_KEY, serialize(shell(), []));
    const dock = createDock(store as unknown as Storage);
    dock.setModuleGate(gateOf([["cron", "cron"]], ["cron"]));
    assert.equal(findComponentTab(dock.tree.value, "cron"), null, "no ghost chip");
    // the tree watch is the ONE writer - it lands on the next tick
    await new Promise((r) => setTimeout(r, 0));
    assert.equal(
      (store.getItem(DOCK_LAYOUT_KEY) ?? "").includes('"cron"'),
      false,
      "the layout record carries no ghost pane",
    );
    assert.equal(
      store.getItem("omega.dock-module-stash"),
      null,
      "no seat is stashed: a closed tab is forgotten",
    );
  });

  it("a module returning makes its tab AVAILABLE, never reopened", () => {
    const store = new MemoryStorage();
    const dock = createDock(store as unknown as Storage);
    dock.setModuleGate(gateOf([["cron", "cron"]], ["cron"]));
    assert.equal(findComponentTab(dock.tree.value, "cron"), null);
    dock.setModuleGate(gateOf([["cron", "cron"]], []));
    assert.equal(
      findComponentTab(dock.tree.value, "cron"),
      null,
      "no memory of closed tabs: the tab does not reopen by itself",
    );
    const left = findEdgePane(dock.tree.value, "sidebar");
    assert.ok(left, "the primary sidebar hosts the primary-class views");
    assert.equal(dock.openSingleton(left!.id, "cron"), "created", "an explicit open works");
  });

  it("a reload while off stays closed after the module returns", () => {
    const store = new MemoryStorage();
    const first = createDock(store as unknown as Storage);
    first.setModuleGate(gateOf([["cron", "cron"]], ["cron"]));
    assert.equal(findComponentTab(first.tree.value, "cron"), null);

    // same browser, same localStorage: boot again with the module still off
    const second = createDock(store as unknown as Storage);
    second.setModuleGate(gateOf([["cron", "cron"]], ["cron"]));
    assert.equal(findComponentTab(second.tree.value, "cron"), null);
    second.setModuleGate(gateOf([["cron", "cron"]], []));
    assert.equal(findComponentTab(second.tree.value, "cron"), null);
  });

  it("ignores an empty gate (nothing hidden, nothing stashed)", () => {
    const store = new MemoryStorage();
    const dock = createDock(store as unknown as Storage);
    dock.setModuleGate(EMPTY_MODULE_GATE);
    assert.equal(store.getItem("omega.dock-module-stash"), null);
  });

  it("a collapsed member gated away leaves no stale fold, so later writes still land", async () => {
    const store = new MemoryStorage();
    store.setItem(DOCK_LAYOUT_KEY, serialize(shell(), []));
    const dock = createDock(store as unknown as Storage);
    const right = findEdgePane(dock.tree.value, "inspector")!;
    dock.moveViewInto(right.id, 1, right.id, 0); // cron joins files
    await new Promise((r) => setTimeout(r, 0));
    const key = sectionKeyOf(findPane(dock.tree.value, right.id)!.tabs[0]!.members![0]!);
    dock.setSectionCollapsed(right.id, 0, key, true);
    await new Promise((r) => setTimeout(r, 0));
    assert.match(store.getItem(DOCK_LAYOUT_KEY) ?? "", /"collapsed"/, "the fold reached the record");

    dock.setModuleGate(gateOf([["cron", "cron"]], ["cron"]));
    await new Promise((r) => setTimeout(r, 0));
    assert.ok(!allTabIds(dock.tree.value).includes("cron"), "the member is gone");
    assert.equal(
      (store.getItem(DOCK_LAYOUT_KEY) ?? "").includes("collapsed"),
      false,
      "the pruned member's key went with it, so the loader's prune cannot mismatch the live tree",
    );

    dock.focus(right.id, 1);
    await new Promise((r) => setTimeout(r, 0));
    const back = deserializeLayout(store.getItem(DOCK_LAYOUT_KEY) ?? "")!;
    assert.equal(findPane(back.tree, right.id)!.active, 1, "a later layout write is still persisted");
  });
});

// 5. the transient: a tab open at the moment its module is switched off ------

describe("a tab open at the moment its module is switched off", () => {
  it("closes on the spot and leaves the pane usable", () => {
    const store = new MemoryStorage();
    store.setItem(DOCK_LAYOUT_KEY, serialize(shell(), []));
    const dock = createDock(store as unknown as Storage);
    const right = findEdgePane(dock.tree.value, "inspector")!;
    assert.ok(tabIds(dock.tree.value, right.id).includes("insights"), "the tab is open");

    dock.setModuleGate({ owner: ownership(), off: new Set(["store"]) });
    assert.equal(findComponentTab(dock.tree.value, "insights"), null, "closed, not hidden");
    assert.equal(findComponentTab(dock.tree.value, "sidebar"), null, "its sibling view too");
    assert.ok(tabIds(dock.tree.value, right.id).length > 0, "the pane still hosts tabs");
    assert.ok(findPane(dock.tree.value, right.id), "the pane itself is still there");
  });

  it("never leaves an off module's chip in a closed strip's stow", () => {
    const store = new MemoryStorage();
    const dock = createDock(store as unknown as Storage);
    dock.toggleEdge("inspector", "after"); // close the strip: its pane is STOWED
    assert.equal(findEdgePane(dock.tree.value, "inspector"), null);

    dock.setModuleGate({ owner: ownership(), off: new Set(["files", "store", "skills"]) });
    dock.toggleEdge("inspector", "after"); // reveal
    const back = findEdgePane(dock.tree.value, "inspector")!;
    assert.ok(back, "the strip is back");
    for (const id of ["files", "git", "insights", "sidebar", "skills"]) {
      assert.equal(
        findComponentTab(dock.tree.value, id as DockComponentName),
        null,
        `${id} stays out`,
      );
    }
  });
});

// 6. Endo's experiment, automatic: every switchable module off ---------------

describe("the all-off sweep: every switchable module off", () => {
  it("leaves exactly the tabs whose modules still run, and nothing else", async () => {
    const off = switchableModules();
    assert.ok(off.length >= 10, `the sweep found the toggleable tier (${off.length})`);
    const owner = ownership();
    const store = new MemoryStorage();
    const dock = createDock(store as unknown as Storage);
    const before = allTabIds(dock.tree.value);

    dock.setModuleGate({ owner, off: new Set(off) });
    await new Promise((r) => setTimeout(r, 0));
    const after = allTabIds(dock.tree.value);

    // the acceptance list, named: every switchable module's pane is gone
    for (const gone of [
      "sidebar",
      "agents",
      "insights",
      "git",
      "files",
      "kanban",
      "cron",
      "skills",
      "tools",
      "mcp",
      "terminal",
      "browser",
    ]) {
      assert.equal(after.includes(gone), false, `${gone} is absent with its module off`);
    }
    // the floor: chat (new conversation) and Logs stay whatever is off
    for (const kept of ["chat", "observability"]) {
      assert.ok(after.includes(kept), `${kept} stays whatever is off`);
    }
    // nothing else: the remaining tabs are exactly the tabs whose modules run. A pane the
    // gate empties is repaired to host a new chat (the seat law), so chat may repeat.
    const expected = before.filter((id) => {
      const module = owner.get(id);
      return module === undefined || !off.includes(module);
    });
    assert.deepEqual(
      [...new Set(after)].sort(),
      [...new Set(expected)].sort(),
      "the tab list is exactly the tabs whose modules run",
    );
    for (const id of after) {
      assert.ok(
        id === "chat" || expected.includes(id),
        `${id} is not an off module's tab`,
      );
    }
  });

  it("hides nothing twice: a second apply is the same tree", () => {
    const gate: ModuleGate = { owner: ownership(), off: new Set(switchableModules()) };
    const store = new MemoryStorage();
    const dock = createDock(store as unknown as Storage);
    dock.setModuleGate(gate);
    const first = dock.tree.value;
    dock.setModuleGate(gate);
    assert.equal(dock.tree.value, first, "idempotent: no re-prune churn");
  });
});

// 7. the data-read guard ----------------------------------------------------

describe("the data-read guard: a gone route answers 404 JSON, never the page", () => {
  it("names JSON on a bare read", () => {
    const init = jsonAcceptInit();
    assert.equal(new Headers(init.headers).get("accept"), "application/json");
  });

  it("keeps the caller's own headers and adds only Accept", () => {
    const init = jsonAcceptInit({ headers: { "Content-Type": "application/json" } });
    const headers = new Headers(init.headers);
    assert.equal(headers.get("accept"), "application/json");
    assert.equal(headers.get("content-type"), "application/json");
  });

  it("never overrides a caller that names its own type", () => {
    const init = { headers: { Accept: "text/event-stream" } };
    assert.equal(jsonAcceptInit(init), init);
  });

  it("leaves a write alone: only reads declare JSON", () => {
    const post = { method: "POST" };
    assert.equal(jsonAcceptInit(post), post);
    const head = jsonAcceptInit({ method: "HEAD" });
    assert.equal(new Headers(head.headers).get("accept"), "application/json");
  });

  it("installs ONCE for the whole page", () => {
    const seen: { input: unknown; init?: RequestInit }[] = [];
    const scope = {
      fetch: ((input: unknown, init?: RequestInit) => {
        seen.push({ input, init });
        return Promise.resolve(new Response("{}"));
      }) as unknown as typeof fetch,
    };
    installApiAccept(scope);
    const once = scope.fetch;
    installApiAccept(scope);
    assert.equal(scope.fetch, once, "a second install is a no-op");
    void scope.fetch("/insights");
    assert.equal(new Headers(seen[0]!.init!.headers).get("accept"), "application/json");
    assert.equal(withJsonAccept(once), once, "the wrapper carries its own mark");
  });

  it("apiFetch is the helper form of the same rule", async () => {
    const real = globalThis.fetch;
    let sent: RequestInit | undefined;
    globalThis.fetch = ((_input: unknown, init?: RequestInit) => {
      sent = init;
      return Promise.resolve(new Response("{}"));
    }) as typeof fetch;
    try {
      await apiFetch("/files/git/status");
    } finally {
      globalThis.fetch = real;
    }
    assert.equal(new Headers(sent!.headers).get("accept"), "application/json");
  });

  it("the shell installs it once, from app.vue", () => {
    const src = read("webui", "app", "app.vue");
    assert.equal(
      [...src.matchAll(/installApiAccept\(/g)].length,
      1,
      "one install, at the root",
    );
  });

  it("the git pane decides on the status before it parses a body", () => {
    const git = read("harness", "files", "ui", "GitPane.vue");
    assert.match(
      git,
      /if \(!res\.ok\) throw await readFailure\(res, "git status failed"\);\s*\n\s*const body = await res\.json\(\);/,
      "the status decides before the body is parsed",
    );
    assert.match(
      git,
      /if \(!res\.ok\) throw await readFailure\(res, "git diff failed"\);\s*\n\s*const body = await res\.json\(\);/,
      "and the diff read too",
    );
    assert.doesNotMatch(git, /const body = await res\.json\(\);\s*\n\s*if \(!res\.ok\)/);
  });
});

// 8. the surfaces that must NOT be gated ------------------------------------

describe("the always-available surfaces stay outside the gate", () => {
  it("app.vue derives the ownership from the manifests and passes the live off set", () => {
    const src = read("webui", "app", "app.vue");
    assert.match(src, /moduleOwnership\(modulePanels, moduleTabs\)/, "derived, never a hand list");
    assert.match(src, /rawDock\.setModuleGate\(currentModuleGate\(\)\)/, "applied before paint");
    assert.match(src, /hydrateModuleState\(window\.localStorage\)/, "the cache hydrates first");
  });

  it("the settings modules section and the dock drink from ONE store", () => {
    const section = read("webui", "app", "components", "settings", "ModulesSection.vue");
    const state = read("webui", "app", "composables", "moduleState.ts");
    assert.match(section, /from "\.\.\/\.\.\/composables\/moduleState"/, "the store is the source");
    assert.match(state, /export async function commitModuleToggle/, "one write path");
    assert.match(state, /export async function loadModules/, "one read path");
    assert.doesNotMatch(state, /setInterval|setTimeout/, "no polling timer");
  });
});
