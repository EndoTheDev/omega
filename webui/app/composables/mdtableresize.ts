// omega webui: drag-to-resize column borders on the viewer's markdown tables.
//
// The width is written inline on the header cells of the table that was dragged and
// nowhere else: v-html rebuilds the body on the next render and a reload starts again
// from the stylesheet, so nothing persists (the index asks for nothing more).
//
// Pointer-only in v1 - a keyboard path for a column border is a known ceiling.

export const MD_COL_HANDLE_CLASS = "md-col-resize";
export const MD_COL_MIN_PX = 48;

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

/**
 * Install a resize handle on every header cell of every table under `root`.
 * Idempotent: a table that already carries handles is skipped, so the pass can run
 * after every markdown render tick.
 */
export function decorateTableResize(root: HTMLElement | null, doc?: Document): void {
  if (!root) return;
  const d = doc ?? (typeof document === "undefined" ? null : document);
  if (!d) return;
  for (const table of Array.from(root.querySelectorAll("table"))) {
    if (table.classList.contains("md-table-resizable")) continue;
    const headRow = table.rows[0];
    if (!headRow || headRow.cells.length === 0) continue;
    table.classList.add("md-table-resizable");
    const cells = Array.from(headRow.cells);
    for (const cell of cells) {
      const handle = d.createElement("span");
      handle.className = MD_COL_HANDLE_CLASS;
      handle.setAttribute("aria-hidden", "true");
      handle.addEventListener("pointerdown", (ev) => {
        beginColumnDrag(ev as PointerEvent, table, cell, cells, d);
      });
      cell.append(handle);
    }
  }
}

function beginColumnDrag(
  ev: PointerEvent,
  table: HTMLTableElement,
  cell: HTMLTableCellElement,
  cells: HTMLTableCellElement[],
  doc: Document,
): void {
  ev.preventDefault();
  ev.stopPropagation();
  // Freeze every measured width before the pointer moves: fixed layout then holds
  // the columns still, so only the border under the pointer moves. The table's own
  // width is pinned to the column sum, or fixed layout would redistribute the drag
  // across its neighbours instead of moving the border.
  const widths = cells.map((c) => Math.round(c.getBoundingClientRect().width));
  const total = widths.reduce((sum, w) => sum + w, 0);
  table.style.tableLayout = "fixed";
  table.style.width = `${total}px`;
  cells.forEach((c, i) => {
    c.style.width = `${widths[i] ?? c.getBoundingClientRect().width}px`;
  });
  const startPx = widths[cells.indexOf(cell)] ?? cell.getBoundingClientRect().width;
  const startX = ev.clientX;
  const move = (e: PointerEvent) => {
    const width = columnWidthAt(startPx, startX, e.clientX);
    cell.style.width = `${width}px`;
    table.style.width = `${total + width - startPx}px`;
  };
  const up = () => {
    doc.removeEventListener("pointermove", move);
    doc.removeEventListener("pointerup", up);
    doc.removeEventListener("pointercancel", up);
  };
  doc.addEventListener("pointermove", move);
  doc.addEventListener("pointerup", up);
  doc.addEventListener("pointercancel", up);
}
