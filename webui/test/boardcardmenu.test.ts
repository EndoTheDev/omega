// omega webui: the board card's right-click rows - registration law and wiring pins.
//
// EXISTING VERBS ONLY. Open is the card's click, Copy id is client-side, Stop is the
// lane move's own PATCH to blocked (offered only while the card runs), Archive is the
// PATCH the lane arrow already sends - and an already-archived card offers no Archive,
// since a second move to the archived lane is not a verb. Delete is the drawer's own
// DELETE /tasks/{id}, behind an arm (the first pick only warns). The browser half is
// recipe 118.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { cardMenuItems } from "../../harness/kanban/ui/board/cardMenu.ts";
import {
  closeContextMenu,
  contextMenuEntries,
  contextMenuOpen,
  createContextMenuService,
  runContextMenuItem,
} from "../app/composables/contextMenu.ts";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");
const read = (...p: string[]) => readFileSync(join(root, ...p), "utf8");

function ids(entries: readonly unknown[]): string[] {
  return entries.map((e) => (e as { id?: string }).id ?? "separator");
}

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

describe("board cards: Open, Copy id, Stop, Archive, Delete", () => {
  it("a running card carries Stop above Archive and Delete", () => {
    const items = cardMenuItems({ id: "t_1", status: "running" }, calls());
    assert.deepEqual(ids(items), [
      "card:open",
      "card:copy-id",
      "separator",
      "card:stop",
      "card:archive",
      "card:delete",
    ]);
    const stop = items[3] as { danger?: boolean; run: () => void };
    assert.equal(stop.danger, true, "a stop wears the danger color");
  });

  it("an idle card offers no Stop (the verb cannot act)", () => {
    const items = cardMenuItems({ id: "t_1", status: "todo" }, calls());
    assert.deepEqual(ids(items), [
      "card:open",
      "card:copy-id",
      "separator",
      "card:archive",
      "card:delete",
    ]);
  });

  it("an archived card offers no Archive (the verb cannot act) but keeps Delete", () => {
    const items = cardMenuItems({ id: "t_1", status: "archived" }, calls());
    assert.deepEqual(ids(items), ["card:open", "card:copy-id", "separator", "card:delete"]);
    assert.ok(
      !items.some((e) => (e as { id?: string }).id === "card:archive"),
      "an archived card cannot archive again",
    );
  });

  it("Delete is destructive and arms: the armed list reads Confirm delete", () => {
    const plain = cardMenuItems({ id: "t_1", status: "todo" }, calls());
    const del = plain.find((e) => (e as { id?: string }).id === "card:delete") as {
      label: string;
      danger?: boolean;
    };
    assert.equal(del.label, "Delete");
    assert.equal(del.danger, true, "a delete wears the danger color");
    const armed = cardMenuItems({ id: "t_1", status: "todo" }, calls(), true);
    const again = armed.find((e) => (e as { id?: string }).id === "card:delete") as {
      label: string;
    };
    assert.equal(again.label, "Confirm delete", "the second pick is the confirm");
  });

  it("each row runs the verb it names, and only that one", () => {
    const d = calls();
    for (const item of cardMenuItems({ id: "t_1", status: "running" }, d)) {
      if ((item as { id?: string }).id) (item as { run: () => void }).run();
    }
    assert.deepEqual(d.log, ["open", "copy", "stop", "archive", "delete"]);
  });

  it("the row list is a menu the kit's service opens (no local menu)", () => {
    const items = cardMenuItems({ id: "t_1", status: "todo" }, calls());
    try {
      const service = createContextMenuService();
      assert.equal(
        service.open(items, { clientX: 40, clientY: 40 }),
        true,
        "the kit takes the card's rows",
      );
      assert.equal(contextMenuOpen.value, true);
      assert.deepEqual(ids(contextMenuEntries.value), ids(items));
      assert.equal(runContextMenuItem(0), true, "a row fires through the store, not the card");
    } finally {
      closeContextMenu();
    }
  });
});

describe("Board.vue wiring", () => {
  const boardVue = read("harness", "kanban", "ui", "Board.vue");

  it("registers the menu on the card, not on the lane or the drawer", () => {
    assert.match(boardVue, /class="card"[\s\S]{0,200}@contextmenu="onCardMenu\(\$event, t\)"/);
  });

  it("rides the injected kit service and the ONE clipboard path", () => {
    assert.match(boardVue, /import \{ CONTEXT_MENU_KEY \} from "~\/composables\/contextMenu"/);
    assert.match(boardVue, /const contextMenu = inject\(CONTEXT_MENU_KEY, null\)/, "a null default keeps the surface host-agnostic");
    assert.doesNotMatch(boardVue, /\bopenContextMenu\b/, "the capsule declares rows; it never opens the kit's store");
    assert.match(boardVue, /import \{ copyText \} from "~\/composables\/clipboard"/);
    assert.doesNotMatch(boardVue, /new (Mouse)?Event\("contextmenu"\)/, "no synthetic menu");
  });

  it("right-click prevents the native menu and menus the card under the pointer", () => {
    const handler = boardVue.slice(boardVue.indexOf("function onCardMenu"));
    const body = handler.slice(0, handler.indexOf("\n  }"));
    assert.match(body, /e\.preventDefault\(\)/, "the browser menu never wins on a card");
    assert.match(body, /cardMenuItems\(\s*\{ id: t\.id, status: t\.status \}/, "the pointed card, not the selection");
    assert.match(body, /stop: \(\) => void stopCard\(t\)/, "Stop rides the card's own stop");
    assert.match(body, /archive: \(\) => void moveBoard\(t, "archived"\)/, "Archive is the lane move's own PATCH");
    assert.match(body, /remove: \(\) => onCardDeleteRow\(t\)/, "Delete rides the arm gate");
    assert.match(body, /armedCardDelete\.value === t\.id/, "the arm is the pointed card's own");
    assert.match(body, /open: \(\) => openDetail\(t\)/, "Open is the card's own click");
  });

  it("Stop moves the card to blocked and stops its live session run", () => {
    const fn = boardVue.slice(boardVue.indexOf("async function stopCard"));
    const body = fn.slice(0, fn.indexOf("\n  }"));
    assert.match(body, /status: "blocked"/, "the stop is the lane PATCH");
    assert.match(body, /\/sessions\/\$\{encodeURIComponent\(t\.session_id\)\}\/stop/, "the card's live run is cancelled");
    assert.match(body, /res\.status !== 404/, "an idle session is not an error");
    assert.match(body, /if \(!res\.ok\) throw new Error\(`PATCH/, "a refused lane move returns early");
  });

  it("Delete fires the drawer's DELETE route, on the card's own board", () => {
    const fn = boardVue.slice(boardVue.indexOf("async function deleteCard"));
    const body = fn.slice(0, fn.indexOf("\n  }"));
    assert.match(body, /method: "DELETE"/, "the row fires the DELETE route");
    assert.match(body, /withBoard\(taskDeletePath\(id\), board\)/, "the encoded task path, on the card's board");
    assert.match(boardVue, /void deleteCard\(t\.id, boardOf\(t, boardName\.value\)\)/, "the menu row resolves the card's board");
  });

  it("the copy toast follows the clipboard's answer", () => {
    const fn = boardVue.slice(boardVue.indexOf("async function copyCardId"));
    const body = fn.slice(0, fn.indexOf("\n  }"));
    assert.match(body, /const ok = await copyText\(id\)/);
    assert.match(body, /if \(ok\) toastOk\(/, "a real copy toasts");
    assert.match(body, /else setNotice\("copy failed/, "a refused copy keeps the notice line");
  });
});
