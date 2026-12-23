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
  MD_TABLE_EDGE_PX,
  MD_TABLE_SCROLL_CLASS,
  columnShares,
  decorateTableResize,
  firstShareWidths,
  reshareTableResize,
  tableBoxWidth,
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

class FakeNode {
  tagName: string;
  private classes = new Set<string>();
  get className(): string {
    return [...this.classes].join(" ");
  }
  set className(value: string) {
    this.classes = new Set(String(value).split(/\s+/).filter(Boolean));
  }
  classList = {
    contains: (c: string) => this.classes.has(c),
    add: (c: string) => {
      this.classes.add(c);
    },
  };
  attrs: Record<string, string> = {};
  listeners = new Map<string, Listener[]>();
  children: FakeNode[] = [];
  parentNode: FakeNode | null = null;
  tabIndex = -1;
  style: Record<string, string> = {};
  textContent = "";
  width = 0;
  doc: FakeDocument;

  get clientWidth(): number {
    return this.width;
  }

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

type CellSpec = string | { text: string; code?: boolean };

interface TableSpec {
  header: CellSpec[];
  rows?: CellSpec[][];
  cellWidth?: number;
}

function buildCell(doc: FakeDocument, spec: CellSpec, width: number): FakeNode {
  const text = typeof spec === "string" ? spec : spec.text;
  const cell = new FakeNode("th", doc);
  cell.textContent = text;
  cell.width = width;
  if (typeof spec !== "string" && spec.code) {
    const code = new FakeNode("code", doc);
    code.textContent = text;
    cell.append(code);
  }
  return cell;
}

function buildTable(doc: FakeDocument, spec: TableSpec): FakeNode {
  const table = new FakeNode("table", doc);
  const allRows = [spec.header, ...(spec.rows ?? [])];
  const rows = allRows.map((texts) => {
    const cells = texts.map((text) => buildCell(doc, text, spec.cellWidth ?? 100));
    return { cells };
  });
  (table as unknown as { rows: { cells: FakeNode[] }[] }).rows = rows;
  return table;
}

function mountChatTable(
  spec: TableSpec,
  options: {
    availPx?: number;
    memory?: ReturnType<typeof chatTableWidthMemory>;
    measureText?: (text: string, font?: string) => number;
  } = {},
) {
  const doc = new FakeDocument();
  const host = new FakeNode("div", doc);
  const table = buildTable(doc, spec);
  const wrap = new FakeNode("div", doc);
  wrap.className = MD_TABLE_SCROLL_CLASS;
  wrap.width = options.availPx ?? 600;
  host.append(wrap);
  wrap.append(table);
  decorateTableResize(host as unknown as HTMLElement, doc as unknown as Document, {
    share: {
      measureText: options.measureText ?? ((text) => text.length * 8),
      memory: options.memory,
    },
  });
  const cells = (table as unknown as { rows: { cells: FakeNode[] }[] }).rows[0]!.cells;
  const handle = (i: number) => cells[i]!.children[0]!;
  return { doc, host, wrap, table, cells, handle };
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
  it("a rendered chat markdown table carries a handle on every column border, none on the last", () => {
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
    assert.equal(cells[0]!.children.length, 1, "one handle on the border between the columns");
    assert.equal(handle(0).className, MD_COL_HANDLE_CLASS);
    assert.equal(handle(0).tabIndex, 0, "the handle is reachable with Tab");
    assert.equal(handle(0).attrs.role, "separator");
    assert.equal(cells[1]!.children.length, 0, "the table's last border carries no handle");
  });

  it("wraps a chat table in its own scroll container", () => {
    const doc = new FakeDocument();
    const host = new FakeNode("div", doc);
    const table = buildTable(doc, THREE_COLUMNS);
    host.append(table);
    decorateTableResize(host as unknown as HTMLElement, doc as unknown as Document, {
      share: { measureText: (text) => text.length * 8 },
    });
    assert.equal(host.children.length, 1, "the host holds the wrapper, not the bare table");
    const wrap = host.children[0]!;
    assert.equal(wrap.className, MD_TABLE_SCROLL_CLASS);
    assert.equal(table.parentNode, wrap, "the table rides inside the wrapper");
  });

  it("wires the decoration into ChatMessage's rendered watch", () => {
    const chatMessage = read("app/components/chat/ChatMessage.vue");
    assert.match(
      chatMessage,
      /import \{ decorateTableResize, reshareTableResize \} from "\.\.\/\.\.\/composables\/mdtableresize"/,
    );
    assert.match(chatMessage, /chatTableWidthMemory\(\)/);
    assert.match(
      chatMessage,
      /watch\(rendered,[\s\S]*?decorateTableResize\(root, undefined, \{[\s\S]*?share: \{ memory: tableWidthMemory \}/,
    );
    assert.doesNotMatch(chatMessage, /availPx/, "the chat reads the width from the table wrapper");
  });

  it("re-shares the chat's tables when the pane changes width", () => {
    const chatMessage = read("app/components/chat/ChatMessage.vue");
    assert.match(chatMessage, /new ResizeObserver\(/);
    assert.match(chatMessage, /reshareTableResize\(root, \{ memory: tableWidthMemory \}\)/);
    assert.match(chatMessage, /tableResizeObserver\?\.disconnect\(\)/);
  });

  it("labels each handle from its header and reports the column width", () => {
    const { cells, handle } = mountChatTable(THREE_COLUMNS, { availPx: 600 });
    assert.equal(handle(0).attrs["aria-label"], "Candidate, column 1 of 3");
    assert.equal(handle(1).attrs["aria-label"], "Window, column 2 of 3");
    assert.equal(cells[2]!.children.length, 0, "the last border carries no handle");
    const before = Number.parseFloat(cells[1]!.style.width ?? "");
    assert.equal(Number(handle(1).attrs["aria-valuenow"]), before);
    assert.equal(handle(1).attrs["aria-valuemin"], String(MD_COL_MIN_PX));
    handle(1).fire("keydown", key("ArrowRight"));
    assert.equal(Number(handle(1).attrs["aria-valuenow"]), before + MD_COL_KEY_STEP_PX);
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
    assert.equal(
      widths.reduce((s, w) => s + w, 0),
      600 - MD_TABLE_EDGE_PX,
      "the columns fill the box, leaving the collapsed border's spare",
    );
    assert.equal(
      widths[2],
      Math.max(...widths),
      "the column with the most text is the widest",
    );
  });

  it("gives a one-column table the full width", () => {
    const widths = firstShareWidths([{ wordPx: 120, chars: 10 }], 640);
    assert.deepEqual(widths, [640 - MD_TABLE_EDGE_PX]);
  });

  it("measures an inline-code word in the code font", () => {
    const doc = new FakeDocument();
    const spec: TableSpec = {
      header: ["Name", { text: "decorate_table_resize_columns", code: true }],
    };
    const monoWord = "decorate_table_resize_columns".length;
    const measure = (text: string, font?: string) =>
      text.length * (font === "code" ? 11 : 8);
    const table = buildTable(doc, spec);
    const columns = tableShareColumns(table as unknown as HTMLTableElement, measure);
    assert.equal(
      columns[1]!.wordPx,
      monoWord * 11 + MD_CELL_CHROME_PX,
      "the code word is measured in the code face",
    );
    const widths = firstShareWidths(columns, 600);
    assert.ok(
      widths[1]! >= monoWord * 11 + MD_CELL_CHROME_PX,
      "the column floor covers the code word, so no word breaks",
    );

    const mounted = mountChatTable(spec, { availPx: 600, measureText: measure });
    assert.ok(
      Number.parseFloat(mounted.cells[1]!.style.width ?? "") >= monoWord * 11 + MD_CELL_CHROME_PX,
      "the applied width covers the code word",
    );
  });

  it("keeps the word floors and overflows when the floors exceed the width", () => {
    const widths = firstShareWidths([{ wordPx: 300, chars: 5 }, { wordPx: 400, chars: 50 }], 500);
    assert.deepEqual(widths, [300, 400], "no column shrinks under its longest word");
  });

  it("applies the first share inline to a mounted chat table", () => {
    const { cells, table } = mountChatTable(THREE_COLUMNS, { availPx: 600 });
    assert.equal(table.style.tableLayout, "fixed");
    const widths = cells.map((c) => Number.parseFloat(c.style.width ?? ""));
    assert.equal(widths.reduce((s, w) => s + w, 0), 600 - MD_TABLE_EDGE_PX);
    assert.equal(
      widths[2]!,
      Math.max(...widths),
      "the most-text column gets the spare width",
    );
    assert.ok(widths[1]! >= "continuous".length * 8 + MD_CELL_CHROME_PX, "no word breaks");
  });

  it("a table rendered while its pane is hidden gets its first share when the pane opens", () => {
    const storage = memoryStorage();
    const memory = chatTableWidthMemory(storage);
    const measureText = (text: string) => text.length * 8;
    const { doc, host, wrap, table, cells } = mountChatTable(THREE_COLUMNS, {
      availPx: 0,
      memory,
      measureText,
    });
    assert.equal(cells[0]!.style.width, undefined, "a hidden pane lays out no widths");

    wrap.width = 600;
    reshareTableResize(
      host as unknown as HTMLElement,
      { memory, measureText },
      doc as unknown as Document,
    );
    assert.deepEqual(
      cells.map((c) => Number.parseFloat(c.style.width ?? "")),
      [90, 98, 411],
      "the opened pane runs the first share at its own width",
    );
    assert.equal(Number.parseFloat(table.style.width ?? ""), 600 - MD_TABLE_EDGE_PX);
  });

  it("leaves the viewer's first share alone (no share options)", () => {
    const doc = new FakeDocument();
    const host = new FakeNode("div", doc);
    const table = buildTable(doc, THREE_COLUMNS);
    host.append(table);
    decorateTableResize(host as unknown as HTMLElement, doc as unknown as Document);
    assert.equal(table.style.width, undefined, "the viewer keeps its stylesheet widths");
    assert.equal(
      table.parentNode?.className,
      MD_TABLE_SCROLL_CLASS,
      "the viewer gets the same scroll wrapper",
    );
    const cells = (table as unknown as { rows: { cells: FakeNode[] }[] }).rows[0]!.cells;
    assert.equal(cells[0]!.children.length, 1, "the handle is installed all the same");
    assert.equal(cells[2]!.children.length, 0, "the last border carries no handle");
  });
});

describe("remembered shares", () => {
  it("a drag stores the columns' share and a redraw or a restart lands on the dragged widths", () => {
    const storage = memoryStorage();
    const memory = chatTableWidthMemory(storage);
    const first = mountChatTable(THREE_COLUMNS, { memory });
    const firstShare = Number.parseFloat(first.cells[1]!.style.width ?? "");

    first.handle(1).fire("pointerdown", pointer(300));
    first.doc.fire("pointermove", pointer(340));
    first.doc.fire("pointerup", pointer(340));
    const dragged = first.cells.map((c) => Number.parseFloat(c.style.width ?? ""));
    assert.equal(dragged[1], firstShare + 40, "the drag moved the border by its travel");
    assert.equal(dragged.reduce((s, w) => s + w, 0), 600 - MD_TABLE_EDGE_PX, "the table kept its width");

    const fingerprint = tableFingerprint(first.table as unknown as HTMLTableElement);
    const stored = readTableWidths(fingerprint, storage);
    const shares = columnShares(dragged)!;
    assert.equal(stored?.length, shares.length);
    stored!.forEach((s, i) =>
      assert.ok(Math.abs(s - shares[i]!) < 1e-4, `column ${i} is stored as its share`),
    );

    // redraw of the chat: the bubble's v-html rebuilds the table from scratch
    const redraw = mountChatTable(THREE_COLUMNS, { memory });
    assert.deepEqual(
      redraw.cells.map((c) => Number.parseFloat(c.style.width ?? "")),
      dragged,
      "the redraw lands on the dragged widths at the same pane width",
    );

    // restart of omega: a fresh memory reading the same browser store
    const restarted = mountChatTable(THREE_COLUMNS, { memory: chatTableWidthMemory(storage) });
    assert.deepEqual(
      restarted.cells.map((c) => Number.parseFloat(c.style.width ?? "")),
      dragged,
    );
  });

  it("falls back to the first share when the table's text changes", () => {
    const storage = memoryStorage();
    const memory = chatTableWidthMemory(storage);
    const first = mountChatTable(THREE_COLUMNS, { memory });
    first.handle(1).fire("pointerdown", pointer(300));
    first.doc.fire("pointermove", pointer(380));
    first.doc.fire("pointerup", pointer(380));
    const dragged = Number.parseFloat(first.cells[1]!.style.width ?? "");

    const changed = mountChatTable(
      { ...THREE_COLUMNS, header: ["Candidate", "Window", "A different note"] },
      { memory },
    );
    const width = Number.parseFloat(changed.cells[1]!.style.width ?? "");
    assert.notEqual(width, dragged, "a changed table drops the remembered shares");
    assert.equal(width, firstShareWidths(
      tableShareColumns(changed.table as unknown as HTMLTableElement, (t) => t.length * 8),
      600,
    )[1], "the first share stands again");
  });

  it("falls back to the first share when the remembered record holds pixel widths", () => {
    const storage = memoryStorage();
    const memory = chatTableWidthMemory(storage);
    const first = mountChatTable(THREE_COLUMNS, { memory });
    const fingerprint = tableFingerprint(first.table as unknown as HTMLTableElement);
    storage.setItem(CHAT_TABLE_WIDTHS_KEY, JSON.stringify({ [fingerprint]: [120, 120, 360] }));

    const mounted = mountChatTable(THREE_COLUMNS, { memory });
    const widths = mounted.cells.map((c) => Number.parseFloat(c.style.width ?? ""));
    assert.equal(widths.reduce((s, w) => s + w, 0), 600 - MD_TABLE_EDGE_PX);
    assert.equal(
      widths[2],
      firstShareWidths(
        tableShareColumns(mounted.table as unknown as HTMLTableElement, (t) => t.length * 8),
        600,
      )[2],
      "an old pixel-width record does not sum to a share and the first share stands",
    );
  });

  it("re-shares an unremembered table when the pane changes width, and keeps a dragged table's share", () => {
    const storage = memoryStorage();
    const memory = chatTableWidthMemory(storage);
    const measureText = (text: string) => text.length * 8;
    const { doc, host, wrap, table, cells, handle } = mountChatTable(THREE_COLUMNS, {
      availPx: 600,
      memory,
      measureText,
    });
    wrap.width = 900;
    reshareTableResize(
      host as unknown as HTMLElement,
      { memory, measureText },
      doc as unknown as Document,
    );
    const resized = cells.map((c) => Number.parseFloat(c.style.width ?? ""));
    assert.equal(resized.reduce((s, w) => s + w, 0), 900 - MD_TABLE_EDGE_PX, "the table fills the wider pane");
    assert.equal(Number.parseFloat(table.style.width ?? ""), 900 - MD_TABLE_EDGE_PX);
    assert.equal(resized[2], Math.max(...resized), "the undragged table runs its first share again");

    handle(1).fire("pointerdown", pointer(300));
    doc.fire("pointermove", pointer(340));
    doc.fire("pointerup", pointer(340));
    const dragged = cells.map((c) => Number.parseFloat(c.style.width ?? ""));
    assert.equal(dragged.reduce((s, w) => s + w, 0), 900 - MD_TABLE_EDGE_PX, "the drag keeps the table's width");

    wrap.width = 1200;
    reshareTableResize(
      host as unknown as HTMLElement,
      { memory, measureText },
      doc as unknown as Document,
    );
    const widened = cells.map((c) => Number.parseFloat(c.style.width ?? ""));
    assert.equal(widened.reduce((s, w) => s + w, 0), 1200 - MD_TABLE_EDGE_PX, "the table fills the wider pane");
    assert.equal(Number.parseFloat(table.style.width ?? ""), 1200 - MD_TABLE_EDGE_PX);
    for (let i = 0; i < cells.length; i++) {
      assert.ok(
        Math.abs(widened[i]! / (1200 - MD_TABLE_EDGE_PX) - dragged[i]! / (900 - MD_TABLE_EDGE_PX)) < 0.005,
        `column ${i} kept its share of the table`,
      );
    }
  });

  it("makes the pane narrower after a drag and the columns keep their share", () => {
    const storage = memoryStorage();
    const memory = chatTableWidthMemory(storage);
    const measureText = (text: string) => text.length * 8;
    const spec: TableSpec = { header: ["A", "B"], rows: [["x", "y"]] };
    const { doc, host, wrap, table, cells, handle } = mountChatTable(spec, {
      availPx: 600,
      memory,
      measureText,
    });
    assert.deepEqual(
      cells.map((c) => Number.parseFloat(c.style.width ?? "")),
      [551, 48],
      "the first share holds before any drag",
    );
    handle(0).fire("pointerdown", pointer(300));
    doc.fire("pointermove", pointer(200));
    doc.fire("pointerup", pointer(200));
    const dragged = cells.map((c) => Number.parseFloat(c.style.width ?? ""));
    assert.deepEqual(dragged, [451, 148], "the drag moved 100px from the left column to the right");
    assert.equal(Number.parseFloat(table.style.width ?? ""), 600 - MD_TABLE_EDGE_PX);

    wrap.width = 300;
    reshareTableResize(
      host as unknown as HTMLElement,
      { memory, measureText },
      doc as unknown as Document,
    );
    const narrowed = cells.map((c) => Number.parseFloat(c.style.width ?? ""));
    assert.equal(narrowed.reduce((s, w) => s + w, 0), 300 - MD_TABLE_EDGE_PX, "the table follows its box");
    assert.equal(Number.parseFloat(table.style.width ?? ""), 300 - MD_TABLE_EDGE_PX);
    for (let i = 0; i < cells.length; i++) {
      assert.ok(
        Math.abs(narrowed[i]! / (300 - MD_TABLE_EDGE_PX) - dragged[i]! / (600 - MD_TABLE_EDGE_PX)) < 0.01,
        `column ${i} kept its share of the table`,
      );
    }
  });

  it("keeps the word floors and scrolls inside its wrapper when the box is narrower than the words", () => {
    const storage = memoryStorage();
    const memory = chatTableWidthMemory(storage);
    const measureText = (text: string) => text.length * 8;
    const { doc, host, wrap, table, cells } = mountChatTable(THREE_COLUMNS, {
      availPx: 600,
      memory,
      measureText,
    });
    wrap.width = 200;
    reshareTableResize(
      host as unknown as HTMLElement,
      { memory, measureText },
      doc as unknown as Document,
    );
    assert.deepEqual(
      cells.map((c) => Number.parseFloat(c.style.width ?? "")),
      [90, 98, 58],
      "no column goes under its longest word",
    );
    assert.equal(
      Number.parseFloat(table.style.width ?? ""),
      246,
      "the table takes its floors and scrolls",
    );
    assert.equal(table.parentNode?.className, MD_TABLE_SCROLL_CLASS);
  });

  it("gives the viewer's dragged table the same share rule on a pane change", () => {
    const doc = new FakeDocument();
    const host = new FakeNode("div", doc);
    const table = buildTable(doc, THREE_COLUMNS);
    host.append(table);
    decorateTableResize(host as unknown as HTMLElement, doc as unknown as Document);
    const wrap = table.parentNode as FakeNode;
    const cells = (table as unknown as { rows: { cells: FakeNode[] }[] }).rows[0]!.cells;
    const handle = cells[1]!.children[0]!;
    handle.fire("pointerdown", pointer(300));
    doc.fire("pointermove", pointer(360));
    doc.fire("pointerup", pointer(360));
    const dragged = cells.map((c) => Number.parseFloat(c.style.width ?? ""));
    assert.deepEqual(dragged, [100, 147, 53], "the drag stopped at the right column's longest word");
    assert.equal(Number.parseFloat(table.style.width ?? ""), 300, "the table keeps its width");

    wrap.width = 600;
    reshareTableResize(
      host as unknown as HTMLElement,
      undefined,
      doc as unknown as Document,
    );
    const widened = cells.map((c) => Number.parseFloat(c.style.width ?? ""));
    assert.equal(widened.reduce((s, w) => s + w, 0), 600 - MD_TABLE_EDGE_PX);
    assert.equal(Number.parseFloat(table.style.width ?? ""), 600 - MD_TABLE_EDGE_PX);
    for (let i = 0; i < cells.length; i++) {
      assert.ok(
        Math.abs(widened[i]! / (600 - MD_TABLE_EDGE_PX) - dragged[i]! / 300) < 0.01,
        `column ${i} kept its share of the table`,
      );
    }

    wrap.width = 200;
    reshareTableResize(
      host as unknown as HTMLElement,
      undefined,
      doc as unknown as Document,
    );
    assert.deepEqual(
      cells.map((c) => Number.parseFloat(c.style.width ?? "")),
      [81, 88, 53],
      "the viewer keeps the word floors when the box is too narrow",
    );
    assert.equal(Number.parseFloat(table.style.width ?? ""), 222);
  });

  it("stores one map under the chat's localStorage key, never a chat file", () => {
    const storage = memoryStorage();
    writeTableWidths("fp-a", [0.3, 0.7], storage);
    writeTableWidths("fp-b", [1], storage);
    assert.deepEqual(readTableWidths("fp-a", storage), [0.3, 0.7]);
    assert.deepEqual(readTableWidths("fp-b", storage), [1]);
    assert.equal(readTableWidths("missing", storage), null);
    const raw = storage.getItem(CHAT_TABLE_WIDTHS_KEY);
    assert.ok(raw, "the map sits under the one key");
    assert.deepEqual(parseTableWidths(raw), { "fp-a": [0.3, 0.7], "fp-b": [1] });
    assert.deepEqual(parseTableWidths("not json"), {});
    assert.deepEqual(parseTableWidths(JSON.stringify({ bad: [0, -4], ok: [0.5] })), { ok: [0.5] });
  });
});

describe("the keyboard path", () => {
  it("Tabs to a handle, Right moves the border like a drag of one step, Shift moves it more", () => {
    const { doc, cells, table, handle } = mountChatTable(THREE_COLUMNS, { availPx: 600 });
    // every handle is in the tab order: Tab walks the borders in DOM order
    const tabbable = [handle(0), handle(1)];
    let focused: FakeNode | null = null;
    for (const h of tabbable) {
      assert.equal(h.tabIndex, 0, "the handle takes the Tab stop");
      h.focus();
      focused = doc.activeElement;
    }
    assert.equal(focused, handle(1), "Tab reaches the last handle");
    handle(1).focus();

    const start = Number.parseFloat(cells[1]!.style.width ?? "");
    const startRight = Number.parseFloat(cells[2]!.style.width ?? "");
    handle(1).fire("keydown", key("ArrowRight"));
    assert.equal(Number.parseFloat(cells[1]!.style.width ?? ""), start + MD_COL_KEY_STEP_PX);
    assert.equal(Number.parseFloat(cells[2]!.style.width ?? ""), startRight - MD_COL_KEY_STEP_PX);
    handle(1).fire("keydown", key("ArrowRight", true));
    assert.equal(
      Number.parseFloat(cells[1]!.style.width ?? ""),
      start + MD_COL_KEY_STEP_PX + MD_COL_KEY_STEP_LARGE_PX,
    );
    handle(1).fire("keydown", key("ArrowLeft"));
    assert.equal(
      Number.parseFloat(cells[1]!.style.width ?? ""),
      start + MD_COL_KEY_STEP_LARGE_PX,
    );
    assert.equal(Number.parseFloat(table.style.width ?? ""), 600 - MD_TABLE_EDGE_PX, "the table keeps its width");
  });

  it("presses the arrow key on a handle and the border moves as a drag of one step does", () => {
    const keyed = mountChatTable(THREE_COLUMNS, { availPx: 600 });
    const dragged = mountChatTable(THREE_COLUMNS, { availPx: 600 });
    keyed.handle(1).fire("keydown", key("ArrowRight"));
    dragged.handle(1).fire("pointerdown", pointer(300));
    dragged.doc.fire("pointermove", pointer(300 + MD_COL_KEY_STEP_PX));
    dragged.doc.fire("pointerup", pointer(300 + MD_COL_KEY_STEP_PX));
    const px = (t: ReturnType<typeof mountChatTable>) =>
      t.cells.map((c) => Number.parseFloat(c.style.width ?? ""));
    assert.deepEqual(px(keyed), px(dragged), "the key moves the same width the drag does");
    assert.equal(px(keyed).reduce((s, w) => s + w, 0), 600 - MD_TABLE_EDGE_PX);
  });

  it("stops a column at its longest word under the arrow keys", () => {
    const spec: TableSpec = {
      header: ["Candidate", "Notes"],
      rows: [["alpha", "the quick brown fox jumps over the lazy dog"]],
    };
    const { cells, table, handle } = mountChatTable(spec, { availPx: 600 });
    for (let i = 0; i < 100; i++) handle(0).fire("keydown", key("ArrowRight", true));
    assert.equal(
      Number.parseFloat(cells[1]!.style.width ?? ""),
      58,
      "the right column stops at its longest word",
    );
    assert.equal(Number.parseFloat(cells[0]!.style.width ?? ""), 600 - MD_TABLE_EDGE_PX - 58);
    assert.equal(Number.parseFloat(table.style.width ?? ""), 600 - MD_TABLE_EDGE_PX, "the table keeps its width");
    handle(0).fire("keydown", key("ArrowLeft"));
    assert.equal(Number.parseFloat(cells[0]!.style.width ?? ""), 600 - MD_TABLE_EDGE_PX - 58 - MD_COL_KEY_STEP_PX);
    assert.equal(Number.parseFloat(cells[1]!.style.width ?? ""), 58 + MD_COL_KEY_STEP_PX);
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
    assert.equal(Number.parseFloat(cells[2]!.style.width ?? ""), 68, "the right column gives the width back");
    assert.equal(
      Number.parseFloat(cells[0]!.style.width ?? ""),
      100,
      "only the pair under the handle moves",
    );
    assert.equal(Number.parseFloat(table.style.width ?? ""), 300, "the table keeps its width");
  });
});

describe("the table's box fits the width of its wrapper", () => {
  const boxPx = (widths: readonly number[]) =>
    widths.reduce((sum, w) => sum + w, 0) + MD_TABLE_EDGE_PX;

  it("never exceeds an even, an odd or a one-pixel-spare available width", () => {
    const columns = [
      { wordPx: 90, chars: 10 },
      { wordPx: 98, chars: 30 },
    ];
    for (const avail of [600, 601]) {
      const widths = firstShareWidths(columns, avail);
      assert.equal(boxPx(widths), avail, `the table ends flush at ${avail}`);
      assert.ok(boxPx(widths) <= avail, `the table never exceeds ${avail}`);
    }
    const spare = firstShareWidths(
      [
        { wordPx: 300, chars: 5 },
        { wordPx: 298, chars: 50 },
      ],
      600,
    );
    assert.deepEqual(spare, [300, 299], "the one pixel spare goes to the most-text column");
    assert.equal(boxPx(spare), 600, "the table is flush with the wrapper");
  });

  it("leaves a table whose columns do not fit wider than its wrapper", () => {
    const widths = firstShareWidths(
      [
        { wordPx: 300, chars: 5 },
        { wordPx: 400, chars: 50 },
      ],
      500,
    );
    assert.deepEqual(widths, [300, 400], "no column shrinks under its longest word");
    assert.ok(boxPx(widths) > 500, "the table is wider than the wrapper and scrolls");
  });

  it("reads the width from the table's scroll wrapper, not the markdown root", () => {
    const doc = new FakeDocument();
    const host = new FakeNode("div", doc);
    host.width = 900;
    const wrap = new FakeNode("div", doc);
    wrap.className = MD_TABLE_SCROLL_CLASS;
    wrap.width = 600;
    const table = buildTable(doc, THREE_COLUMNS);
    host.append(wrap);
    wrap.append(table);
    decorateTableResize(host as unknown as HTMLElement, doc as unknown as Document, {
      share: { measureText: (text) => text.length * 8 },
    });
    assert.equal(tableBoxWidth(table as unknown as HTMLTableElement), 600);
    const cells = (table as unknown as { rows: { cells: FakeNode[] }[] }).rows[0]!.cells;
    const sum = cells.reduce((s, c) => s + Number.parseFloat(c.style.width ?? ""), 0);
    assert.equal(sum, 600 - MD_TABLE_EDGE_PX, "the columns fill the wrapper less its collapsed border");
    assert.equal(Number.parseFloat(table.style.width ?? ""), 600 - MD_TABLE_EDGE_PX);
  });
});
