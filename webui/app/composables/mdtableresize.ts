// omega webui: drag-to-resize column borders on the markdown tables of the viewer and the
// chat.
//
// The width is written inline on the header cells of the table. A chat table (options.share)
// gets its first share at install - every column floored at its longest word, measured in
// the font the word renders in (the code font inside <code>, the cell font otherwise), the
// spare width to the column with the most text - and, when a memory is handed in, the
// dragged widths are remembered per table fingerprint (composables/tableWidths.ts). The
// viewer keeps the stylesheet's first share and forgets its drag at the next render.
//
// Every handle is focusable: Left/Right move the border by a small step, Shift+Left/Right by
// a large step, and the handle reports the column width through aria-valuenow.

export const MD_COL_HANDLE_CLASS = "md-col-resize";
export const MD_COL_MIN_PX = 48;
export const MD_COL_KEY_STEP_PX = 8;
export const MD_COL_KEY_STEP_LARGE_PX = 32;
export const MD_TABLE_SCROLL_CLASS = "md-table-scroll";
/** the cell's horizontal padding (8px twice) plus its border and a pixel of slack. */
export const MD_CELL_CHROME_PX = 18;

/** the width a drag lands on: the column's start width plus the pointer's travel,
 *  floored so a column can never vanish under the pointer. */
export function columnWidthAt(
  startPx: number,
  startX: number,
  pointerX: number,
  minPx = MD_COL_MIN_PX,
): number {
  return Math.max(minPx, Math.round(startPx + (pointerX - startX)));
}

/** the font a word renders in: the cell's own face, or the code face inside <code>. */
export type TableFont = "cell" | "code";

/** measure one word in px in the face it renders in. */
export type MeasureText = (text: string, font?: TableFont) => number;

/** one column's first-share inputs: the longest word's width (with cell chrome) and the
 *  column's total text length. */
export interface TableShareColumn {
  wordPx: number;
  chars: number;
}

/**
 * The chat table's first share of the available width: every column is at least its longest
 * word (so no word breaks), the spare width goes to the column with the most text, and a
 * single-column table takes the full width. When the word floors exceed the available width
 * the floors stand and the table scrolls inside its own wrapper.
 */
export function firstShareWidths(
  columns: readonly TableShareColumn[],
  availPx: number,
  minPx = MD_COL_MIN_PX,
): number[] {
  if (columns.length === 0) return [];
  const avail = Math.max(0, Math.round(availPx));
  const floors = columns.map((c) => Math.max(minPx, Math.ceil(c.wordPx)));
  if (columns.length === 1) return [Math.max(floors[0]!, avail)];
  const floorSum = floors.reduce((sum, w) => sum + w, 0);
  if (avail <= floorSum) return floors;
  let widest = 0;
  for (let i = 1; i < columns.length; i++) {
    if (columns[i]!.chars > columns[widest]!.chars) widest = i;
  }
  floors[widest] = floors[widest]! + (avail - floorSum);
  return floors;
}

/** the fingerprint of a table's text (all cell text plus the row count): a changed table
 *  yields a new key, so remembered widths no longer fit and the first share stands. */
export function tableFingerprint(table: HTMLTableElement): string {
  const rows = Array.from(table.rows ?? []);
  const parts: string[] = [String(rows.length)];
  for (const row of rows) {
    for (const cell of Array.from(row.cells ?? [])) {
      parts.push((cell.textContent ?? "").trim());
    }
  }
  const text = parts.join("\u0001");
  let hash = 0x811c9dc5;
  for (let i = 0; i < text.length; i++) {
    hash ^= text.charCodeAt(i);
    hash = Math.imul(hash, 0x01000193);
  }
  return `${rows.length}-${(hash >>> 0).toString(16)}`;
}

interface TextRun {
  text: string;
  font: TableFont;
}

/** the cell's text split into runs by the face it renders in: a run inside <code> is
 *  measured in the code font, every other run in the cell font. Installed resize handles
 *  carry no text and are skipped. */
function collectTextRuns(cell: HTMLTableCellElement): TextRun[] {
  const runs: TextRun[] = [];
  const visit = (node: unknown, font: TableFont): void => {
    if (!node || typeof node !== "object") return;
    const n = node as {
      nodeType?: number;
      tagName?: string;
      className?: string;
      classList?: { contains?: (c: string) => boolean };
      textContent?: string | null;
      childNodes?: ArrayLike<unknown>;
      children?: ArrayLike<unknown>;
    };
    if (n.nodeType === 3) {
      const text = n.textContent ?? "";
      if (text) runs.push({ text, font });
      return;
    }
    if (
      (n.className ?? "").split(/\s+/).includes(MD_COL_HANDLE_CLASS) ||
      n.classList?.contains?.(MD_COL_HANDLE_CLASS)
    ) {
      return;
    }
    const next: TableFont = (n.tagName ?? "").toUpperCase() === "CODE" ? "code" : font;
    const before = runs.length;
    const kids =
      n.childNodes && n.childNodes.length > 0
        ? n.childNodes
        : n.children && n.children.length > 0
          ? n.children
          : null;
    if (kids) {
      for (const kid of Array.from(kids)) visit(kid, next);
    }
    if (runs.length === before) {
      const text = n.textContent ?? "";
      if (text) runs.push({ text, font: next });
    }
  };
  visit(cell, "cell");
  return runs;
}

/** read the table's columns for the first share; `measure` gives one word's width in px
 *  in the font the word renders in. */
export function tableShareColumns(
  table: HTMLTableElement,
  measure: MeasureText,
): TableShareColumn[] {
  const rows = Array.from(table.rows ?? []);
  const colCount = rows[0]?.cells.length ?? 0;
  const columns: TableShareColumn[] = [];
  for (let i = 0; i < colCount; i++) {
    let wordPx = 0;
    let chars = 0;
    for (const row of rows) {
      const cell = Array.from(row.cells ?? [])[i];
      if (!cell) continue;
      const runs = collectTextRuns(cell);
      const text = runs.map((run) => run.text).join("").trim();
      chars += text.length;
      for (const run of runs) {
        for (const word of run.text.split(/\s+/)) {
          if (!word) continue;
          wordPx = Math.max(wordPx, measure(word, run.font));
        }
      }
    }
    columns.push({ wordPx: wordPx + MD_CELL_CHROME_PX, chars });
  }
  return columns;
}

/** the memory a chat hands in: widths of the table keyed by its text fingerprint. */
export interface TableWidthMemory {
  get(fingerprint: string): number[] | null;
  set(fingerprint: string, widths: readonly number[]): void;
}

/** the chat's options: the first share of the width and (optional) the remembered widths. */
export interface TableShareOptions {
  /** the width the table may fill: the chat's markdown column */
  availPx: number;
  /** measure one word in px in the face it renders in; defaults to a canvas measure */
  measureText?: MeasureText;
  memory?: TableWidthMemory;
}

export interface TableResizeOptions {
  /** present on the chat; absent keeps the viewer's stylesheet widths */
  share?: TableShareOptions;
}

/**
 * Install a resize handle on every header cell of every table under `root`.
 * Idempotent: a table that already carries handles is skipped, so the pass can run
 * after every markdown render tick.
 */
export function decorateTableResize(
  root: HTMLElement | null,
  doc?: Document,
  options: TableResizeOptions = {},
): void {
  if (!root) return;
  const d = doc ?? (typeof document === "undefined" ? null : document);
  if (!d) return;
  for (const table of Array.from(root.querySelectorAll("table"))) {
    if (table.classList.contains("md-table-resizable")) continue;
    const headRow = table.rows[0];
    if (!headRow || headRow.cells.length === 0) continue;
    table.classList.add("md-table-resizable");
    const cells = Array.from(headRow.cells);
    const share = options.share;
    if (share) {
      wrapTableScroll(table, d);
      applyInitialChatWidths(table, cells, share, d);
    }
    const fingerprint = share?.memory ? tableFingerprint(table) : "";
    const save = () => {
      if (share?.memory) share.memory.set(fingerprint, cells.map(readCellWidth));
    };
    cells.forEach((cell, i) => {
      const handle = d.createElement("span");
      handle.className = MD_COL_HANDLE_CLASS;
      handle.setAttribute("role", "separator");
      handle.setAttribute("aria-orientation", "vertical");
      handle.setAttribute("aria-label", columnLabel(cell, i, cells.length));
      handle.setAttribute("aria-valuemin", String(MD_COL_MIN_PX));
      handle.setAttribute("aria-valuenow", String(Math.round(readCellWidth(cell))));
      handle.tabIndex = 0;
      handle.addEventListener("pointerdown", (ev) => {
        beginColumnDrag(ev as PointerEvent, table, cell, cells, d, save, handle);
      });
      handle.addEventListener("keydown", (ev) => {
        resizeColumnByKey(ev as KeyboardEvent, table, cell, cells, save, handle);
      });
      cell.append(handle);
    });
  }
}

/**
 * Re-run the chat's first share after its pane changed width. A table with remembered
 * widths keeps them; a table without any gets the first share at the new width.
 */
export function reshareTableResize(
  root: HTMLElement | null,
  share: TableShareOptions,
  doc?: Document,
): void {
  if (!root) return;
  const d = doc ?? (typeof document === "undefined" ? null : document);
  if (!d) return;
  for (const table of Array.from(root.querySelectorAll("table"))) {
    if (!table.classList.contains("md-table-resizable")) continue;
    const headRow = table.rows[0];
    if (!headRow || headRow.cells.length === 0) continue;
    const cells = Array.from(headRow.cells) as HTMLTableCellElement[];
    applyInitialChatWidths(table, cells, share, d);
  }
}

function columnLabel(cell: HTMLTableCellElement, index: number, total: number): string {
  const header = (cell.textContent ?? "").trim();
  const position = `column ${index + 1} of ${total}`;
  return header ? `${header}, ${position}` : position;
}

function readCellWidth(cell: HTMLTableCellElement): number {
  const inline = Number.parseFloat(cell.style?.width ?? "");
  if (Number.isFinite(inline) && inline > 0) return inline;
  return Math.round(cell.getBoundingClientRect?.().width ?? 0);
}

function applyColumnWidths(
  table: HTMLTableElement,
  cells: HTMLTableCellElement[],
  widths: readonly number[],
): void {
  const total = widths.reduce((sum, w) => sum + w, 0);
  table.style.tableLayout = "fixed";
  table.style.width = `${Math.round(total)}px`;
  cells.forEach((cell, i) => {
    const w = widths[i];
    if (w !== undefined) cell.style.width = `${Math.round(w)}px`;
  });
}

function wrapTableScroll(table: HTMLTableElement, doc: Document): void {
  const parent = table.parentNode as HTMLElement | null;
  if (!parent || typeof parent.insertBefore !== "function") return;
  if (parent.classList?.contains(MD_TABLE_SCROLL_CLASS)) return;
  const wrap = doc.createElement("div");
  wrap.className = MD_TABLE_SCROLL_CLASS;
  parent.insertBefore(wrap, table);
  wrap.appendChild(table);
}

function fontOf(cs: CSSStyleDeclaration): string {
  return `${cs.fontWeight} ${cs.fontSize} ${cs.fontFamily}`;
}

function defaultMeasure(
  doc: Document,
  table: HTMLTableElement,
  sample: HTMLElement | null,
): MeasureText {
  let ctx: CanvasRenderingContext2D | null = null;
  const fonts: Record<TableFont, string> = { cell: "", code: "" };
  try {
    const canvas = doc.createElement("canvas") as HTMLCanvasElement;
    ctx = typeof canvas.getContext === "function" ? canvas.getContext("2d") : null;
    const view = doc.defaultView;
    if (ctx && view && sample) {
      fonts.cell = fontOf(view.getComputedStyle(sample));
      const code =
        typeof table.querySelector === "function" ? table.querySelector("code") : null;
      fonts.code = code ? fontOf(view.getComputedStyle(code)) : fonts.cell;
    }
  } catch {
    ctx = null;
  }
  return (text, font = "cell") => {
    if (!ctx) return text.length * 7;
    const face = fonts[font];
    if (face) ctx.font = face;
    return ctx.measureText(text).width;
  };
}

function applyInitialChatWidths(
  table: HTMLTableElement,
  cells: HTMLTableCellElement[],
  share: TableShareOptions,
  doc: Document,
): void {
  const remembered =
    share.memory && cells.length > 0
      ? share.memory.get(tableFingerprint(table))
      : null;
  if (
    remembered &&
    remembered.length === cells.length &&
    remembered.every((w) => Number.isFinite(w) && w > 0)
  ) {
    applyColumnWidths(table, cells, remembered);
    return;
  }
  if (share.availPx <= 0) return;
  const measure = share.measureText ?? defaultMeasure(doc, table, cells[0] ?? null);
  const columns = tableShareColumns(table, measure);
  if (columns.length !== cells.length) return;
  applyColumnWidths(table, cells, firstShareWidths(columns, share.availPx));
}

/** freeze every column at its measured width and pin the table to the column sum: fixed
 *  layout then holds the neighbours still, so a drag moves only the border under the
 *  pointer and the table grows or shrinks with the dragged column. */
function pinColumns(table: HTMLTableElement, cells: HTMLTableCellElement[]): number[] {
  const widths = cells.map(readCellWidth);
  const total = widths.reduce((sum, w) => sum + w, 0);
  table.style.tableLayout = "fixed";
  table.style.width = `${total}px`;
  cells.forEach((c, i) => {
    const width = widths[i];
    if (width !== undefined) c.style.width = `${width}px`;
  });
  return widths;
}

function beginColumnDrag(
  ev: PointerEvent,
  table: HTMLTableElement,
  cell: HTMLTableCellElement,
  cells: HTMLTableCellElement[],
  doc: Document,
  save: () => void,
  handle: HTMLElement,
): void {
  ev.preventDefault();
  ev.stopPropagation();
  const widths = pinColumns(table, cells);
  const total = widths.reduce((sum, w) => sum + w, 0);
  const startPx = widths[cells.indexOf(cell)] ?? readCellWidth(cell);
  const startX = ev.clientX;
  const move = (e: PointerEvent) => {
    const width = columnWidthAt(startPx, startX, e.clientX);
    cell.style.width = `${width}px`;
    table.style.width = `${total + width - startPx}px`;
    handle.setAttribute("aria-valuenow", String(width));
  };
  const up = () => {
    doc.removeEventListener("pointermove", move);
    doc.removeEventListener("pointerup", up);
    doc.removeEventListener("pointercancel", up);
    save();
  };
  doc.addEventListener("pointermove", move);
  doc.addEventListener("pointerup", up);
  doc.addEventListener("pointercancel", up);
}

function resizeColumnByKey(
  ev: KeyboardEvent,
  table: HTMLTableElement,
  cell: HTMLTableCellElement,
  cells: HTMLTableCellElement[],
  save: () => void,
  handle: HTMLElement,
): void {
  const key = ev.key;
  if (key !== "ArrowLeft" && key !== "ArrowRight") return;
  ev.preventDefault();
  ev.stopPropagation?.();
  const index = cells.indexOf(cell);
  if (index < 0) return;
  const step = ev.shiftKey ? MD_COL_KEY_STEP_LARGE_PX : MD_COL_KEY_STEP_PX;
  const delta = key === "ArrowRight" ? step : -step;
  const widths = pinColumns(table, cells);
  const total = widths.reduce((sum, w) => sum + w, 0);
  const startPx = widths[index] ?? readCellWidth(cell);
  const width = columnWidthAt(startPx, 0, delta);
  cell.style.width = `${width}px`;
  table.style.width = `${total + width - startPx}px`;
  handle.setAttribute("aria-valuenow", String(width));
  save();
}
