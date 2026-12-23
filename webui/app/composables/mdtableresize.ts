// omega webui: drag-to-resize column borders on the markdown tables of the viewer and the
// chat.
//
// A border sits between two columns: a drag moves width from one to the other, so the table
// keeps the width it had before the drag and no column goes under its longest word. The
// widths are written inline on the header cells. A chat table (options.share) gets its
// first share at install - every column floored at its longest word, measured in the font
// the word renders in (the code font inside <code>, the cell font otherwise), the spare
// width to the column with the most text - and, when a memory is handed in, the dragged
// columns are remembered as their share of the table per table fingerprint
// (composables/tableWidths.ts). A pane that changes width re-derives the columns from
// their share at the new width. The viewer keeps the stylesheet's first share and forgets
// its drag at the next render.
//
// Every handle is focusable: Left/Right move the border by a small step, Shift+Left/Right
// by a large step, and the handle reports the column width through aria-valuenow.

export const MD_COL_HANDLE_CLASS = "md-col-resize";
export const MD_COL_MIN_PX = 48;
export const MD_COL_KEY_STEP_PX = 8;
export const MD_COL_KEY_STEP_LARGE_PX = 32;
export const MD_TABLE_SCROLL_CLASS = "md-table-scroll";
/** the cell's horizontal padding (8px twice) plus its border and a pixel of slack. */
export const MD_CELL_CHROME_PX = 18;
/** the collapsed 1px cell border takes half a border on each outer edge, so the table's
 *  border box is this much wider than the sum of its column widths. */
export const MD_TABLE_EDGE_PX = 1;

/** the two widths either side of a moved border: the left column takes the travel and the
 *  right column gives it back, so their sum stays what the pair held before; each side
 *  stops where it reaches its word floor. */
export function borderWidths(
  leftStart: number,
  rightStart: number,
  travel: number,
  leftFloor: number,
  rightFloor: number,
): { left: number; right: number } {
  const sum = Math.round(leftStart + rightStart);
  const low = Math.ceil(leftFloor);
  const high = sum - Math.ceil(rightFloor);
  if (high < low) return { left: Math.round(leftStart), right: Math.round(rightStart) };
  const left = Math.min(high, Math.max(low, Math.round(leftStart + travel)));
  return { left, right: sum - left };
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

/** the narrowest a column may be without breaking a word: its longest word plus the cell
 *  chrome, never below `minPx`. */
function tableColumnFloors(
  columns: readonly TableShareColumn[],
  minPx = MD_COL_MIN_PX,
): number[] {
  return columns.map((c) => Math.max(minPx, Math.ceil(c.wordPx)));
}

/** the width the columns may sum to inside a box of `boxPx` px: the collapsed outer border
 *  takes MD_TABLE_EDGE_PX beyond the column sum. */
function tableColumnBudget(boxPx: number): number {
  if (!Number.isFinite(boxPx)) return 0;
  return Math.max(0, Math.round(boxPx) - MD_TABLE_EDGE_PX);
}

/** the inner width of the scroll wrapper a decorated table lies in: the box the table
 *  must fit. A wrapper that is not laid out (hidden pane) measures 0. */
export function tableBoxWidth(table: HTMLTableElement): number {
  const wrap = table.parentNode as HTMLElement | null;
  if (!wrap || !wrap.classList?.contains?.(MD_TABLE_SCROLL_CLASS)) return 0;
  const width = wrap.clientWidth;
  return Number.isFinite(width) && width > 0 ? width : 0;
}

/**
 * The chat table's first share of the available box width: every column is at least its
 * longest word (so no word breaks), the spare width goes to the column with the most text,
 * and a single-column table takes the full column budget. The column sum leaves
 * MD_TABLE_EDGE_PX spare so the table's border box ends flush with the box. When the word
 * floors exceed the budget the floors stand and the table scrolls inside its own wrapper.
 */
export function firstShareWidths(
  columns: readonly TableShareColumn[],
  availPx: number,
  minPx = MD_COL_MIN_PX,
): number[] {
  if (columns.length === 0) return [];
  const avail = tableColumnBudget(availPx);
  const floors = tableColumnFloors(columns, minPx);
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

/** the share of each column in the table: its width over the sum, or null when a width is
 *  not a positive number. */
export function columnShares(widths: readonly number[]): number[] | null {
  if (widths.length === 0) return null;
  if (!widths.every((w) => Number.isFinite(w) && w > 0)) return null;
  const sum = widths.reduce((s, w) => s + w, 0);
  if (sum <= 0) return null;
  return widths.map((w) => w / sum);
}

/** the remembered shares a memory holds, or null when the record is not one: an old
 *  pixel-width record does not sum to 1 and falls back to the first share. */
function rememberedShares(
  remembered: readonly number[] | null,
  columns: number,
): number[] | null {
  if (!remembered || columns === 0 || remembered.length !== columns) return null;
  if (!remembered.every((s) => Number.isFinite(s) && s > 0 && s <= 1)) return null;
  const sum = remembered.reduce((s, v) => s + v, 0);
  if (Math.abs(sum - 1) > 0.01) return null;
  return remembered.map((s) => s / sum);
}

/**
 * The pixel widths a share lays out in a box of `availPx`: every column keeps its share,
 * no column goes under its word floor, the column sum leaves MD_TABLE_EDGE_PX spare, and
 * when the floors together need more than the budget the floors stand (the table scrolls
 * inside its wrapper).
 */
export function shareWidths(
  shares: readonly number[],
  availPx: number,
  floors: readonly number[],
  minPx = MD_COL_MIN_PX,
): number[] {
  const count = shares.length;
  if (count === 0) return [];
  const floorAt = Array.from({ length: count }, (_, i) =>
    Math.max(minPx, Math.ceil(floors[i] ?? minPx)),
  );
  const avail = tableColumnBudget(availPx);
  const floorSum = floorAt.reduce((s, f) => s + f, 0);
  if (avail <= floorSum) return floorAt;

  const widths = new Array<number>(count).fill(0);
  const open = new Set<number>(Array.from({ length: count }, (_, i) => i));
  let remaining = avail;
  for (let pass = 0; pass <= count && open.size > 0; pass++) {
    const openCount = open.size;
    const totalShare = [...open].reduce((s, i) => s + (shares[i] ?? 0), 0);
    const part = (i: number) =>
      totalShare > 0 ? (shares[i] ?? 0) / totalShare : 1 / openCount;
    let clamped = false;
    for (const i of [...open]) {
      if (remaining * part(i) < floorAt[i]!) {
        widths[i] = floorAt[i]!;
        remaining -= floorAt[i]!;
        open.delete(i);
        clamped = true;
      }
    }
    if (!clamped) {
      for (const i of open) widths[i] = remaining * part(i);
      open.clear();
    }
  }

  const rounded = widths.map((w) => Math.round(w));
  const diff = avail - rounded.reduce((s, w) => s + w, 0);
  if (diff !== 0) {
    let at = -1;
    for (let i = 0; i < count; i++) {
      if (diff < 0 && rounded[i]! - floorAt[i]! >= -diff) {
        at = i;
        break;
      }
      if (diff > 0 && (at < 0 || rounded[i]! > rounded[at]!)) at = i;
    }
    if (at < 0) {
      at = 0;
      for (let i = 1; i < count; i++) if (rounded[i]! > rounded[at]!) at = i;
    }
    rounded[at] = rounded[at]! + diff;
  }
  return rounded;
}

/** the fingerprint of a table's text (all cell text plus the row count): a changed table
 *  yields a new key, so remembered shares no longer fit and the first share stands. */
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

/** the memory a chat hands in: the share of each column keyed by the table's fingerprint. */
export interface TableWidthMemory {
  get(fingerprint: string): number[] | null;
  set(fingerprint: string, shares: readonly number[]): void;
}

/** the chat's options: the first share of the width and (optional) the remembered shares. */
export interface TableShareOptions {
  /** measure one word in px in the face it renders in; defaults to a canvas measure */
  measureText?: MeasureText;
  memory?: TableWidthMemory;
}

export interface TableResizeOptions {
  /** present on the chat; absent keeps the viewer's stylesheet first share */
  share?: TableShareOptions;
}

/**
 * Install a resize handle on every border between two header cells of every table under
 * `root`. The table's right border has no column on its right, so it carries no handle.
 * Idempotent: a table that already carries handles is skipped, so the pass can run after
 * every markdown render tick.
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
    const cells = Array.from(headRow.cells) as HTMLTableCellElement[];
    const share = options.share;
    wrapTableScroll(table, d);
    if (share) applyInitialChatWidths(table, cells, share, d);
    const fingerprint = share?.memory ? tableFingerprint(table) : "";
    const measure = share?.measureText ?? defaultMeasure(d, table, cells[0] ?? null);
    const save = () => {
      if (!share?.memory) return;
      const shares = columnShares(cells.map(readCellWidth));
      if (shares) share.memory.set(fingerprint, shares);
    };
    cells.forEach((cell, i) => {
      if (i >= cells.length - 1) return;
      const handle = d.createElement("span");
      handle.className = MD_COL_HANDLE_CLASS;
      handle.setAttribute("role", "separator");
      handle.setAttribute("aria-orientation", "vertical");
      handle.setAttribute("aria-label", columnLabel(cell, i, cells.length));
      handle.setAttribute("aria-valuemin", String(MD_COL_MIN_PX));
      handle.setAttribute("aria-valuenow", String(Math.round(readCellWidth(cell))));
      handle.tabIndex = 0;
      handle.addEventListener("pointerdown", (ev) => {
        beginColumnDrag(ev as PointerEvent, table, cell, cells, d, save, handle, measure);
      });
      handle.addEventListener("keydown", (ev) => {
        resizeColumnByKey(ev as KeyboardEvent, table, cell, cells, save, handle, measure);
      });
      cell.append(handle);
    });
  }
}

/**
 * Re-derive the columns after the pane changed width: the table follows its box and every
 * column keeps its share of it, floored at its longest word. The chat's undragged table
 * runs its first share again; a dragged table (chat or viewer) keeps its share.
 */
export function reshareTableResize(
  root: HTMLElement | null,
  share?: TableShareOptions,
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
    // the viewer before any drag carries no inline widths: its stylesheet rules stand.
    // a chat table installed while its pane was hidden carries none either; the share
    // branch below gives it its first share at the pane's width now.
    if (!share && !cells.every(hasInlineWidth)) continue;
    const availPx = tableBoxWidth(table);
    if (!(availPx > 0)) continue;
    const remembered = share?.memory
      ? rememberedShares(share.memory.get(tableFingerprint(table)), cells.length)
      : null;
    if (share?.memory && !remembered) {
      applyInitialChatWidths(table, cells, share, d);
      continue;
    }
    const shares = remembered ?? columnShares(cells.map(readCellWidth));
    if (!shares) continue;
    const measure = share?.measureText ?? defaultMeasure(d, table, cells[0] ?? null);
    applyColumnWidths(table, cells, shareWidths(shares, availPx, tableFloors(table, cells, measure)));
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

function hasInlineWidth(cell: HTMLTableCellElement): boolean {
  const inline = Number.parseFloat(cell.style?.width ?? "");
  return Number.isFinite(inline) && inline > 0;
}

function tableFloors(
  table: HTMLTableElement,
  cells: HTMLTableCellElement[],
  measure: MeasureText,
): number[] {
  const columns = tableShareColumns(table, measure);
  if (columns.length !== cells.length) return cells.map(() => MD_COL_MIN_PX);
  return tableColumnFloors(columns);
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
  const availPx = tableBoxWidth(table);
  if (cells.length === 0 || !(availPx > 0)) return;
  const remembered = share.memory ? share.memory.get(tableFingerprint(table)) : null;
  const shares = rememberedShares(remembered, cells.length);
  const measure = share.measureText ?? defaultMeasure(doc, table, cells[0] ?? null);
  const columns = tableShareColumns(table, measure);
  if (columns.length !== cells.length) return;
  if (shares) {
    applyColumnWidths(
      table,
      cells,
      shareWidths(shares, availPx, tableColumnFloors(columns)),
    );
    return;
  }
  applyColumnWidths(table, cells, firstShareWidths(columns, availPx));
}

/** freeze every column at its measured width and pin the table to the column sum: fixed
 *  layout holds the neighbours still, so a drag moves only the border under the pointer
 *  and the table keeps that width. */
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
  measure: MeasureText,
): void {
  ev.preventDefault();
  ev.stopPropagation();
  const index = cells.indexOf(cell);
  const right = cells[index + 1];
  if (index < 0 || !right) return;
  const widths = pinColumns(table, cells);
  const floors = tableFloors(table, cells, measure);
  const leftStart = widths[index] ?? readCellWidth(cell);
  const rightStart = widths[index + 1] ?? readCellWidth(right);
  const startX = ev.clientX;
  const move = (e: PointerEvent) => {
    const pair = borderWidths(
      leftStart,
      rightStart,
      e.clientX - startX,
      floors[index]!,
      floors[index + 1]!,
    );
    cell.style.width = `${pair.left}px`;
    right.style.width = `${pair.right}px`;
    handle.setAttribute("aria-valuenow", String(pair.left));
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
  measure: MeasureText,
): void {
  const key = ev.key;
  if (key !== "ArrowLeft" && key !== "ArrowRight") return;
  ev.preventDefault();
  ev.stopPropagation?.();
  const index = cells.indexOf(cell);
  const right = cells[index + 1];
  if (index < 0 || !right) return;
  const step = ev.shiftKey ? MD_COL_KEY_STEP_LARGE_PX : MD_COL_KEY_STEP_PX;
  const travel = key === "ArrowRight" ? step : -step;
  const widths = pinColumns(table, cells);
  const floors = tableFloors(table, cells, measure);
  const pair = borderWidths(
    widths[index] ?? readCellWidth(cell),
    widths[index + 1] ?? readCellWidth(right),
    travel,
    floors[index]!,
    floors[index + 1]!,
  );
  cell.style.width = `${pair.left}px`;
  right.style.width = `${pair.right}px`;
  handle.setAttribute("aria-valuenow", String(pair.left));
  save();
}
