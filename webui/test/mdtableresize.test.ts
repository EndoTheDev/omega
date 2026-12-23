// omega webui: markdown preview tables drag their column borders. The width lands on
// the table's header cells and nowhere else (no record, no persistence), so the suite
// drives the real decoration pass over a minimal node stub and the SFC wiring is pinned
// by shape.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import {
  MD_COL_HANDLE_CLASS,
  MD_COL_MIN_PX,
  columnWidthAt,
  decorateTableResize,
} from "../app/composables/mdtableresize.ts";

const root = fileURLToPath(new URL("..", import.meta.url));
const read = (rel: string) => readFileSync(`${root}/${rel}`, "utf8");

type Listener = (ev: unknown) => void;

class FakeHandle {
  className = "";
  attrs: Record<string, string> = {};
  listeners = new Map<string, Listener[]>();
  setAttribute(k: string, v: string): void {
    this.attrs[k] = v;
  }
  addEventListener(type: string, fn: Listener): void {
    const list = this.listeners.get(type) ?? [];
    list.push(fn);
    this.listeners.set(type, list);
  }
  fire(type: string, ev: unknown): void {
    for (const fn of this.listeners.get(type) ?? []) fn(ev);
  }
}

class FakeCell {
  style: Record<string, string> = {};
  children: FakeHandle[] = [];
  width: number;
  constructor(width: number) {
    this.width = width;
  }
  append(child: FakeHandle): void {
    this.children.push(child);
  }
  getBoundingClientRect(): { width: number } {
    return { width: this.width };
  }
}

class FakeTable {
  style: Record<string, string> = {};
  private classes = new Set<string>();
  classList = {
    contains: (c: string) => this.classes.has(c),
    add: (c: string) => this.classes.add(c),
  };
  rows: { cells: FakeCell[] }[];
  constructor(widths: number[]) {
    this.rows = [{ cells: widths.map((w) => new FakeCell(w)) }];
  }
}

class FakeDoc {
  listeners = new Map<string, Listener[]>();
  createElement(): FakeHandle {
    return new FakeHandle();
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

const pointer = (clientX: number) => ({
  clientX,
  preventDefault() {},
  stopPropagation() {},
});

function mountTable(widths: number[]) {
  const table = new FakeTable(widths);
  const doc = new FakeDoc();
  const host = { querySelectorAll: () => [table] };
  decorateTableResize(host as unknown as HTMLElement, doc as unknown as Document);
  const cells = table.rows[0]!.cells;
  const handle = (i: number) => cells[i]!.children[0]!;
  return { table, doc, cells, handle };
}

describe("columnWidthAt", () => {
  it("adds the pointer travel to the start width", () => {
    assert.equal(columnWidthAt(120, 300, 340), 160);
    assert.equal(columnWidthAt(120, 300, 260), 80);
  });

  it("floors a column so a drag can never make it vanish", () => {
    assert.equal(columnWidthAt(120, 300, -500), MD_COL_MIN_PX);
  });
});

describe("the markdown table's column borders", () => {
  it("a border drag changes the column width", () => {
    const { table, doc, cells, handle } = mountTable([120, 120]);
    assert.equal(cells[0]!.children.length, 1, "one handle on the first header cell");
    assert.ok(table.classList.contains("md-table-resizable"), "the table is marked");

    handle(0).fire("pointerdown", pointer(300));
    assert.equal(table.style.tableLayout, "fixed", "fixed layout holds the other columns");
    assert.equal(table.style.width, "240px", "the table is pinned to its column sum");
    assert.equal(cells[1]!.style.width, "120px", "the neighbour is frozen at its measured width");

    doc.fire("pointermove", pointer(340));
    assert.equal(cells[0]!.style.width, "160px", "the dragged column follows the pointer");
    assert.equal(cells[1]!.style.width, "120px", "the neighbour never moves");
    assert.equal(table.style.width, "280px", "the table grows with the column, never squeezes it");

    doc.fire("pointerup", pointer(340));
    assert.equal(doc.listeners.get("pointermove")?.length ?? 0, 0, "the drag releases its listeners");
    doc.fire("pointermove", pointer(999));
    assert.equal(cells[0]!.style.width, "160px", "no width lives past the release");
  });

  it("installs one handle per column and skips a table already decorated", () => {
    const { table, cells } = mountTable([100, 140, 90]);
    assert.equal(cells.length, 3);
    for (const cell of cells) assert.equal(cell.children.length, 1);
    assert.equal(cells[0]!.children[0]!.className, MD_COL_HANDLE_CLASS);
    decorateTableResize(
      { querySelectorAll: () => [table] } as unknown as HTMLElement,
      new FakeDoc() as unknown as Document,
    );
    assert.equal(cells[0]!.children.length, 1, "the pass is idempotent across renders");
  });

  it("wires the decoration into the viewer's markdown branch after the v-html paint", () => {
    const viewer = read("app/components/ViewerTab.vue");
    assert.match(viewer, /import \{ decorateTableResize \} from "\.\.\/composables\/mdtableresize"/);
    assert.match(viewer, /nextTick\(\(\) => \{[\s\S]*?decorateTableResize\(mdEl\.value\)/);
  });

  it("styles the handles on the chat's tables and the viewer's alike", () => {
    const css = read("app/assets/css/main.css");
    assert.match(css, /\.content-viewer \.md table\.md-table-resizable th \{ position: relative; \}/);
    assert.match(css, /\.bubble \.md table\.md-table-resizable th,\n\.content-viewer \.md table\.md-table-resizable th \{ position: relative; \}/);
    assert.match(css, /\.content-viewer \.md table\.md-table-resizable \.md-col-resize \{[^}]*cursor: col-resize/s);
    assert.match(css, /\.bubble \.md table\.md-table-resizable \.md-col-resize,\n\.content-viewer \.md table\.md-table-resizable \.md-col-resize \{[^}]*cursor: col-resize/s);
    assert.match(css, /\.md-col-resize:focus-visible/);
    assert.match(css, /\.bubble \.md \.md-table-scroll \{[^}]*overflow-x: auto/s);
  });
});
