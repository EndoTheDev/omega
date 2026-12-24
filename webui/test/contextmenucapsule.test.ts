// omega webui: the capsule -> kit context-menu contract (0.19.4).
//
// A module surface DECLARES its rows in the kit's grammar (id, label, an optional iconset
// glyph, disabled, danger, separators) and hands them to the injected CONTEXT_MENU_KEY
// service. The kit owns the one store and the one floating surface; a null service means
// the host offers no menu, so the surface still renders and the browser's own menu stands.
// The consumer imports the KEY, never the store's opener.
import { afterEach, describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import {
  CONTEXT_MENU_KEY,
  closeContextMenu,
  contextMenuEntries,
  contextMenuOpen,
  createContextMenuService,
  type ContextMenuEntry,
} from "../app/composables/contextMenu.ts";
import { cardMenuItems } from "../../harness/kanban/ui/board/cardMenu.ts";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");
const read = (...p: string[]) => readFileSync(join(root, ...p), "utf8");

afterEach(() => closeContextMenu());

function calls() {
  const log: string[] = [];
  return {
    log,
    open: () => log.push("open"),
    copyId: () => log.push("copy"),
    stop: () => log.push("stop"),
    archive: () => log.push("archive"),
    remove: () => log.push("delete"),
  };
}

function ids(entries: readonly ContextMenuEntry[]): string[] {
  return entries.map((e) => ("kind" in e ? "separator" : e.id));
}

describe("the declaration grammar is the kit's row type", () => {
  const src = read("webui", "app", "composables", "contextMenu.ts");

  it("a row carries id, label, an optional icon, disabled and danger", () => {
    const iface = src.slice(
      src.indexOf("export interface ContextMenuItem"),
      src.indexOf("export interface ContextMenuSeparator"),
    );
    for (const field of ["id:", "label:", "disabled?:", "danger?:"]) {
      assert.ok(iface.includes(field), `the row grammar carries ${field}`);
    }
    assert.match(iface, /icon\?: IconName;/, "the glyph is an iconset name, never markup");
  });

  it("a separator is its own kind, never a row with an empty verb", () => {
    assert.match(
      src,
      /export interface ContextMenuSeparator \{\s*kind: "separator";\s*\}/,
      "separators are spacing, not verbs",
    );
    assert.match(src, /export type ContextMenuEntry = ContextMenuItem \| ContextMenuSeparator/);
  });

  it("the icon vocabulary is the iconset, so a declarer never invents a glyph", () => {
    assert.match(src, /import type \{ IconName \} from "\.\/icons\.ts"/);
    assert.match(read("webui", "app", "composables", "icons.ts"), /export type IconName = keyof typeof ICONS/);
  });
});

describe("the service: a capsule's rows reach the kit's one menu", () => {
  it("open(rows, event) opens the singleton at the pointer and keeps the row order", () => {
    const rows = cardMenuItems({ id: "t_1", status: "running" }, calls());
    const service = createContextMenuService();
    assert.equal(service.open(rows, { clientX: 321, clientY: 187 }), true, "the kit takes the rows");
    assert.equal(contextMenuOpen.value, true);
    assert.deepEqual(ids(contextMenuEntries.value), ids(rows));
  });

  it("the handle forwards the pointer and the optional caption untouched - the pointer is the placement's whole input", () => {
    assert.match(
      read("webui", "app", "composables", "contextMenu.ts"),
      /open: \(rows, at, options\) => openContextMenu\(at\.clientX, at\.clientY, rows, options\)/,
    );
  });

  it("an empty declaration opens nothing and reports it, so the caller leaves the native menu", () => {
    const service = createContextMenuService();
    assert.equal(service.open([], { clientX: 5, clientY: 5 }), false);
    assert.equal(contextMenuOpen.value, false);
    const rulesOnly: ContextMenuEntry[] = [{ kind: "separator" }, { kind: "separator" }];
    assert.equal(service.open(rulesOnly, { clientX: 5, clientY: 5 }), false, "rules are not verbs");
  });

  it("a declaration of only disabled rows opens nothing (the empty-list law)", () => {
    const service = createContextMenuService();
    const dead: ContextMenuEntry[] = [
      { id: "x:dead", label: "Dead", disabled: true, run: () => {} },
    ];
    assert.equal(service.open(dead, { clientX: 5, clientY: 5 }), false);
    assert.equal(contextMenuOpen.value, false);
  });

  it("the key is one symbol the shell provides and every capsule injects", () => {
    assert.equal(typeof CONTEXT_MENU_KEY, "symbol", "one injection key, not a per-capsule menu");
    assert.match(
      read("webui", "app", "composables", "contextMenu.ts"),
      /export const CONTEXT_MENU_KEY: InjectionKey<ContextMenuService>/,
    );
  });
});

describe("the worked consumer: the kanban board declares its verbs", () => {
  const boardVue = read("harness", "kanban", "ui", "Board.vue");

  it("injects the key with a null default - never the store's opener", () => {
    assert.match(boardVue, /import \{ CONTEXT_MENU_KEY \} from "~\/composables\/contextMenu"/);
    assert.match(boardVue, /const contextMenu = inject\(CONTEXT_MENU_KEY, null\)/);
    assert.doesNotMatch(boardVue, /\bopenContextMenu\b/, "no capsule opens the store itself");
    assert.doesNotMatch(boardVue, /\bcontextMenuOpen\b/, "no capsule reads the menu's state");
  });

  it("a right-click declares the pointed card's rows through the service", () => {
    const fn = boardVue.slice(boardVue.indexOf("function onCardMenu"));
    const body = fn.slice(0, fn.indexOf("\n  }"));
    assert.match(body, /cardMenuItems\(\s*\{ id: t\.id, status: t\.status \}/, "the pointed card, not a selection");
    assert.match(body, /if \(contextMenu\?\.open\(rows, e\)\) e\.preventDefault\(\)/, "suppress the native menu only when the kit opened one");
  });

  it("a host with no menu service still renders the surface (no menu, native menu)", () => {
    assert.match(boardVue, /contextMenu\?\.open\(/, "the optional call is the absent-service path");
    assert.doesNotMatch(boardVue, /contextMenu\.open\(/, "never an unguarded call that would throw");
  });
});

describe("the second worked consumer: the files tree declares its row verbs", () => {
  const treeVue = read("harness", "files", "ui", "FileTree.vue");

  it("injects the key with a null default - never the store's opener", () => {
    assert.match(treeVue, /import \{ CONTEXT_MENU_KEY \} from "~\/composables\/contextMenu"/);
    assert.match(treeVue, /const contextMenu = inject\(CONTEXT_MENU_KEY, null\)/);
    assert.doesNotMatch(treeVue, /\bopenContextMenu\b/, "no capsule opens the store itself");
  });

  it("a right-click declares the pointed row's verbs through the service", () => {
    const fn = treeVue.slice(treeVue.indexOf("function onRowMenu"));
    const body = fn.slice(0, fn.indexOf("\n  }"));
    assert.match(body, /fileMenuItems\(/, "the pure builder owns the verb list");
    assert.match(
      body,
      /if \(contextMenu\?\.open\(items, e\)\) e\.preventDefault\(\)/,
      "suppress the native menu only when the kit opened one",
    );
  });
});

describe("the shell half: one provider, one surface", () => {
  const appVue = read("webui", "app", "app.vue");

  it("provides the service exactly once", () => {
    assert.equal(
      (appVue.match(/provide\(CONTEXT_MENU_KEY, createContextMenuService\(\)\)/g) ?? []).length,
      1,
      "one service handle for the window",
    );
  });

  it("mounts the one surface exactly once", () => {
    assert.equal((appVue.match(/<ContextMenu \/>/g) ?? []).length, 1);
    assert.match(appVue, /import ContextMenu from "\.\/components\/ui\/ContextMenu\.vue"/);
  });

  it("the surface draws a declared iconset glyph at the row-action size", () => {
    const surface = read("webui", "app", "components", "ui", "ContextMenu.vue");
    assert.match(surface, /import Icon from "\.\/Icon\.vue"/);
    assert.match(surface, /v-if="entry\.icon"/);
    assert.match(surface, /:name="entry\.icon"/);
    assert.match(surface, /:size="13"/, "row-action glyphs are 13px");
  });
});
