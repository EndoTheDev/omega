// omega webui: the chat's markdown tables - handles after every render, the first share of
// the width, the remembered dragged widths and the keyboard path.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import {
  MD_COL_HANDLE_CLASS,
  MD_COL_KEY_STEP_LARGE_PX,
  MD_COL_KEY_STEP_PX,
  MD_COL_MIN_PX,
  MD_CELL_CHROME_PX,
  MD_TABLE_SCROLL_CLASS,
  decorateTableResize,
  firstShareWidths,
  tableFingerprint,
  tableShareColumns,
} from "../app/composables/mdtableresize.ts";
import {
  CHAT_TABLE_WIDTHS_KEY,
  chatTableWidthMemory,
  parseTableWidths,
  readTableWidths,
  writeTableWidths,
} from "../app/composables/tableWidths.ts";
import { renderMarkdown } from "../app/composables/omega.ts";

const root = fileURLToPath(new URL("..", import.meta.url));
const read = (rel: string) => readFileSync(`${root}/${rel}`, "utf8");

type Listener = (ev: unknown) => void;

function makeClassList() {
  const classes = new Set<string>();
  return {
    contains: (c: string) => classes.has(c),
    add: (c: string) => {
      classes.add(c);
    },
  };
}

class FakeNode {
  tagName: string;
  className = "";
  classList = makeClassList();
  attrs: Record<string, string> = {};
  listeners = new Map<string, Listener[]>();
  children: FakeNode[] = [];
  parentNode: FakeNode | null = null;
  tabIndex = -1;
  style: Record<string, string> = {};
  textContent = "";
  width = 0;
  doc: FakeDocument;

  constructor(tag: string, doc: FakeDocument) {
    this.tagName = tag.toUpperCase();
    this.doc = doc;
  }
  setAttribute(k: string, v: string): void {
    this.attrs[k] = v;
  }
  addEventListener(type: string, fn: Listener): void {
    const list = this.listeners.get(type) ?? [];
    list.push(fn);
    this.listeners.set(type, list);
  }
  removeEventListener(type: string, fn: Listener): void {
    this.listeners.set(type, (this.listeners.get(type) ?? []).filter((f) => f !== fn));
  }
  fire(type: string, ev: unknown): void {
    for (const fn of [...(this.listeners.get(type) ?? [])]) fn(ev);
  }
  append(child: FakeNode): void {
    if (child.parentNode) {
      const at = child.parentNode.children.indexOf(child);
      if (at >= 0) child.parentNode.children.splice(at, 1);
    }
    child.parentNode = this;
    this.children.push(child);
  }
  appendChild(child: FakeNode): FakeNode {
    this.append(child);
    return child;
  }
  insertBefore(node: FakeNode, ref: FakeNode): FakeNode {
    if (node.parentNode) {
      const old = node.parentNode.children.indexOf(node);
      if (old >= 0) node.parentNode.children.splice(old, 1);
    }
    node.parentNode = this;
    const at = this.children.indexOf(ref);
    if (at >= 0) this.children.splice(at, 0, node);
    else this.children.push(node);
    return node;
  }
  focus(): void {
    this.doc.activeElement = this;
  }
  getBoundingClientRect(): { width: number } {
    return { width: this.width };
  }
  querySelectorAll(selector: string): FakeNode[] {
    const want = selector.toUpperCase();
    const out: FakeNode[] = [];
    const walk = (n: FakeNode) => {
      for (const c of n.children) {
        if (c.tagName === want) out.push(c);
        walk(c);
      }
    };
    walk(this);
    return out;
  }
}

class FakeDocument {
  listeners = new Map<string, Listener[]>();
  activeElement: FakeNode | null = null;
  createElement(tag: string): FakeNode {
    return new FakeNode(tag, this);
  }
  addEventListener(type: string, fn: Listener): void {
    const list = this.listeners.get(type) ?? [];
    list.push(fn);
    this.listeners.set(type, list);
  }
  removeEventListener(type: string, fn: Listener): void {
    this.listeners.set(type, (this.listeners.get(type) ?? []).filter((f) => f !== fn));
  }
  fire(type: string, ev: unknown): void {
    for (const fn of [...(this.listeners.get(type) ?? [])]) fn(ev);
  }
}

interface TableSpec {
  header: string[];
  rows?: string[][];
  cellWidth?: number;
}

function buildTable(doc: FakeDocument, spec: TableSpec): FakeNode {
  const table = new FakeNode("table", doc);
  const allRows = [spec.header, ...(spec.rows ?? [])];
  const rows = allRows.map((texts) => {
    const cells = texts.map((text) => {
      const cell = new FakeNode("th", doc);
      cell.textContent = text;
      cell.width = spec.cellWidth ?? 100;
      return cell;
    });
    return { cells };
  });
  (table as unknown as { rows: { cells: FakeNode[] }[] }).rows = rows;
  return table;
}

function mountChatTable(spec: TableSpec, options: { availPx?: number; memory?: ReturnType<typeof chatTableWidthMemory> } = {}) {
  const doc = new FakeDocument();
  const host = new FakeNode("div", doc);
  const table = buildTable(doc, spec);
  host.append(table);
  decorateTableResize(host as unknown as HTMLElement, doc as unknown as Document, {
    share: {
      availPx: options.availPx ?? 600,
      measureText: (text) => text.length * 8,
      memory: options.memory,
    },
  });
  const cells = (table as unknown as { rows: { cells: FakeNode[] }[] }).rows[0]!.cells;
  const handle = (i: number) => cells[i]!.children[0]!;
  return { doc, host, table, cells, handle };
}

function pointer(clientX: number) {
  return { clientX, preventDefault() {}, stopPropagation() {} };
}

function key(k: string, shiftKey = false) {
  return { key: k, shiftKey, preventDefault() {}, stopPropagation() {} };
}

function memoryStorage() {
  const data = new Map<string, string>();
  return {
    getItem: (k: string) => data.get(k) ?? null,
    setItem: (k: string, v: string) => {
      data.set(k, v);
    },
    raw: data,
  };
}

const THREE_COLUMNS: TableSpec = {
  header: ["Candidate", "Window", "Notes"],
  rows: [["alpha", "continuous", "the quick brown fox jumps over the lazy dog"]],
};

describe("the chat's markdown tables get handles after every render", () => {
  it("a rendered chat markdown table carries one handle on every header cell", () => {
    const markdown = [
      "| Candidate | Window |",
      "| --- | --- |",
      "| alpha | continuous 09:00 |",
    ].join("\n");
    const html = renderMarkdown(markdown);
    const headers = [...html.matchAll(/<th>([\s\S]*?)<\/th>/g)].map((m) =>
      m[1]!.replace(/<[^>]+>/g, ""),
    );
    const body = [...html.matchAll(/<td>([\s\S]*?)<\/td>/g)].map((m) =>
      m[1]!.replace(/<[^>]+>/g, ""),
    );
    assert.deepEqual(headers, ["Candidate", "Window"]);

    const { cells, handle, table } = mountChatTable({ header: headers, rows: [body] });
    assert.ok(table.classList.contains("md-table-resizable"), "the table is marked");
    assert.equal(cells.length, 2);
    for (let i = 0; i < cells.length; i++) {
      assert.equal(cells[i]!.children.length, 1, `one handle on header cell ${i}`);
      assert.equal(handle(i).className, MD_COL_HANDLE_CLASS);
      assert.equal(handle(i).tabIndex, 0, "the handle is reachable with Tab");
      assert.equal(handle(i).attrs.role, "separator");
    }
  });

  it("wraps a chat table in its own scroll container", () => {
    const { host, table } = mountChatTable(THREE_COLUMNS);
    assert.equal(host.children.length, 1, "the host holds the wrapper, not the bare table");
    const wrap = host.children[0]!;
    assert.equal(wrap.className, MD_TABLE_SCROLL_CLASS);
    assert.equal(table.parentNode, wrap, "the table rides inside the wrapper");
  });

  it("wires the decoration into ChatMessage's rendered watch", () => {
    const chatMessage = read("app/components/chat/ChatMessage.vue");
    assert.match(
      chatMessage,
      /import \{ decorateTableResize \} from "\.\.\/\.\.\/composables\/mdtableresize"/,
    );
    assert.match(chatMessage, /chatTableWidthMemory\(\)/);
    assert.match(
      chatMessage,
      /watch\(rendered,[\s\S]*?decorateTableResize\(root, undefined, \{[\s\S]*?share: \{ availPx: root\.clientWidth, memory: tableWidthMemory \}/,
    );
  });
});

describe("the chat table's first share of the width", () => {
  it("floors every column at its longest word and gives the spare width to the most text", () => {
    const doc = new FakeDocument();
    const table = buildTable(doc, THREE_COLUMNS);
    const columns = tableShareColumns(table as unknown as HTMLTableElement, (t) => t.length * 8);
    assert.equal(columns.length, 3);
    const widths = firstShareWidths(columns, 600);

    const words = [
      ["Candidate", "alpha"],
      ["Window", "continuous"],
      ["Notes", "the", "quick", "brown", "fox", "jumps", "over", "lazy", "dog"],
    ];
    for (let i = 0; i < 3; i++) {
      const longest = Math.max(...words[i]!.map((w) => w.length));
      assert.ok(
        widths[i]! >= longest * 8 + MD_CELL_CHROME_PX,
        `column ${i} is at least as wide as its longest word (no word break)`,
      );
    }
    assert.equal(widths.reduce((s, w) => s + w, 0), 600, "the columns fill the width");
    assert.equal(
      widths[2],
      Math.max(...widths),
      "the column with the most text is the widest",
    );
  });

  it("gives a one-column table the full width", () => {
    const widths = firstShareWidths([{ wordPx: 120, chars: 10 }], 640);
    assert.deepEqual(widths, [640]);
  });

  it("keeps the word floors and overflows when the floors exceed the width", () => {
    const widths = firstShareWidths([{ wordPx: 300, chars: 5 }, { wordPx: 400, chars: 50 }], 500);
    assert.deepEqual(widths, [300, 400], "no column shrinks under its longest word");
  });

  it("applies the first share inline to a mounted chat table", () => {
    const { cells, table } = mountChatTable(THREE_COLUMNS, { availPx: 600 });
    assert.equal(table.style.tableLayout, "fixed");
    const widths = cells.map((c) => Number.parseFloat(c.style.width ?? ""));
    assert.equal(widths.reduce((s, w) => s + w, 0), 600);
    assert.equal(
      widths[2]!,
      Math.max(...widths),
      "the most-text column gets the spare width",
    );
    assert.ok(widths[1]! >= "continuous".length * 8 + MD_CELL_CHROME_PX, "no word breaks");
  });

  it("leaves the viewer's first share alone (no share options)", () => {
    const doc = new FakeDocument();
    const host = new FakeNode("div", doc);
    const table = buildTable(doc, THREE_COLUMNS);
    host.append(table);
    decorateTableResize(host as unknown as HTMLElement, doc as unknown as Document);
    assert.equal(table.style.width, undefined, "the viewer keeps its stylesheet widths");
    assert.equal(table.parentNode, host, "the viewer gets no scroll wrapper");
    const cells = (table as unknown as { rows: { cells: FakeNode[] }[] }).rows[0]!.cells;
    assert.equal(cells[0]!.children.length, 1, "the handle is installed all the same");
  });
});

describe("remembered widths", () => {
  it("a drag sets the column back to the dragged width on a redraw and after a restart", () => {
    const storage = memoryStorage();
    const memory = chatTableWidthMemory(storage);
    const first = mountChatTable(THREE_COLUMNS, { memory });
    const firstShare = Number.parseFloat(first.cells[0]!.style.width ?? "");

    first.handle(0).fire("pointerdown", pointer(300));
    first.doc.fire("pointermove", pointer(340));
    first.doc.fire("pointerup", pointer(340));
    const dragged = Number.parseFloat(first.cells[0]!.style.width ?? "");
    assert.equal(dragged, firstShare + 40, "the drag moved the border by its travel");

    const fingerprint = tableFingerprint(first.table as unknown as HTMLTableElement);
    assert.deepEqual(readTableWidths(fingerprint, storage), first.cells.map((c) => Number.parseFloat(c.style.width ?? "")));

    // redraw of the chat: the bubble's v-html rebuilds the table from scratch
    const redraw = mountChatTable(THREE_COLUMNS, { memory });
    assert.equal(Number.parseFloat(redraw.cells[0]!.style.width ?? ""), dragged);

    // restart of omega: a fresh memory reading the same browser store
    const restarted = mountChatTable(THREE_COLUMNS, { memory: chatTableWidthMemory(storage) });
    assert.equal(Number.parseFloat(restarted.cells[0]!.style.width ?? ""), dragged);
  });

  it("falls back to the first share when the table's text changes", () => {
    const storage = memoryStorage();
    const memory = chatTableWidthMemory(storage);
    const first = mountChatTable(THREE_COLUMNS, { memory });
    first.handle(0).fire("pointerdown", pointer(300));
    first.doc.fire("pointermove", pointer(380));
    first.doc.fire("pointerup", pointer(380));
    const dragged = Number.parseFloat(first.cells[0]!.style.width ?? "");

    const changed = mountChatTable(
      { ...THREE_COLUMNS, header: ["Candidate", "Window", "A different note"] },
      { memory },
    );
    const width = Number.parseFloat(changed.cells[0]!.style.width ?? "");
    assert.notEqual(width, dragged, "a changed table drops the remembered widths");
    assert.equal(width, firstShareWidths(
      tableShareColumns(changed.table as unknown as HTMLTableElement, (t) => t.length * 8),
      600,
    )[0], "the first share stands again");
  });

  it("stores one map under the chat's localStorage key, never a chat file", () => {
    const storage = memoryStorage();
    writeTableWidths("fp-a", [100, 200], storage);
    writeTableWidths("fp-b", [120], storage);
    assert.deepEqual(readTableWidths("fp-a", storage), [100, 200]);
    assert.deepEqual(readTableWidths("fp-b", storage), [120]);
    assert.equal(readTableWidths("missing", storage), null);
    const raw = storage.getItem(CHAT_TABLE_WIDTHS_KEY);
    assert.ok(raw, "the map sits under the one key");
    assert.deepEqual(parseTableWidths(raw), { "fp-a": [100, 200], "fp-b": [120] });
    assert.deepEqual(parseTableWidths("not json"), {});
    assert.deepEqual(parseTableWidths(JSON.stringify({ bad: [0, -4], ok: [90] })), { ok: [90] });
  });
});

describe("the keyboard path", () => {
  it("Tabs to a handle, Right widens the column, Shift+Right widens it more", () => {
    const { doc, cells, handle } = mountChatTable(THREE_COLUMNS, { availPx: 600 });
    // every handle is in the tab order: Tab walks them in DOM order
    const tabbable = [handle(0), handle(1), handle(2)];
    let focused: FakeNode | null = null;
    for (const h of tabbable) {
      assert.equal(h.tabIndex, 0, "the handle takes the Tab stop");
      h.focus();
      focused = doc.activeElement;
    }
    assert.equal(focused, handle(2), "Tab reaches the last handle");
    handle(2).focus();

    const start = Number.parseFloat(cells[2]!.style.width ?? "");
    handle(2).fire("keydown", key("ArrowRight"));
    assert.equal(Number.parseFloat(cells[2]!.style.width ?? ""), start + MD_COL_KEY_STEP_PX);
    handle(2).fire("keydown", key("ArrowRight", true));
    assert.equal(
      Number.parseFloat(cells[2]!.style.width ?? ""),
      start + MD_COL_KEY_STEP_PX + MD_COL_KEY_STEP_LARGE_PX,
    );
    handle(2).fire("keydown", key("ArrowLeft"));
    assert.equal(
      Number.parseFloat(cells[2]!.style.width ?? ""),
      start + MD_COL_KEY_STEP_LARGE_PX,
    );
  });

  it("holds the smallest column width under the arrow keys", () => {
    const { cells, handle } = mountChatTable(THREE_COLUMNS, { availPx: 600 });
    for (let i = 0; i < 100; i++) handle(0).fire("keydown", key("ArrowLeft", true));
    assert.equal(Number.parseFloat(cells[0]!.style.width ?? ""), MD_COL_MIN_PX);
    handle(0).fire("keydown", key("ArrowRight"));
    assert.equal(Number.parseFloat(cells[0]!.style.width ?? ""), MD_COL_MIN_PX + MD_COL_KEY_STEP_PX);
  });

  it("gives the viewer the same keyboard path", () => {
    const doc = new FakeDocument();
    const host = new FakeNode("div", doc);
    const table = buildTable(doc, THREE_COLUMNS);
    host.append(table);
    decorateTableResize(host as unknown as HTMLElement, doc as unknown as Document);
    const cells = (table as unknown as { rows: { cells: FakeNode[] }[] }).rows[0]!.cells;
    const handle = cells[1]!.children[0]!;
    assert.equal(handle.tabIndex, 0);
    assert.equal(cells[1]!.width, 100, "the viewer starts from its measured width");
    handle.fire("keydown", key("ArrowRight", true));
    assert.equal(Number.parseFloat(cells[1]!.style.width ?? ""), 132);
    assert.equal(
      Number.parseFloat(cells[0]!.style.width ?? ""),
      100,
      "only the column under the handle moves",
    );
  });
});
