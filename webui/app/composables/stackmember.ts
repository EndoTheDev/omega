// THE STACKED MEMBER: one header row per member, VS Code's shape. The SECTION owns the row
// (chevron, glyph, title, the drag handle, the collapse door); the member's own band
// teleports its lead and action seats INTO that row, so a member shows the view's controls
// under the stack's chrome - never a second title row.
import { ref, type InjectionKey, type Ref } from "vue";

/** the two seats the section's row offers the member's own band. Nothing else crosses the
 *  seam: the row owns the state, the band owns the controls. */
export interface StackMemberSeats {
  leadEl: Ref<HTMLElement | null>;
  actionsEl: Ref<HTMLElement | null>;
}

export const STACK_MEMBER_KEY: InjectionKey<StackMemberSeats> = Symbol("omega-stack-member");

/** the rows a drag may land between, in member order (the host row is index -1: never a
 *  landing, a member can move above the first member but not above the host) */
export interface StackRowRect {
  index: number;
  top: number;
  bottom: number;
}

export interface StackDropTarget {
  over: number;
  edge: "before" | "after";
}

/** PURE: which member row (and which side of it) a pointer at `y` names. The dragged row
 *  itself never reads as a landing - a drop on it is a no-op, not a re-stack. */
export function rowDropTargetAt(
  rows: readonly StackRowRect[],
  from: number,
  y: number,
): StackDropTarget | null {
  const others = rows.filter((r) => r.index !== from);
  const hit = rowHitAt(others, y);
  return hit ? { over: hit.row.index, edge: hit.edge } : null;
}

/** PURE: the row and side a FOREIGN view's drop at `y` names. Every rendered row joins the
 *  read, the host's own row (index -1) included: it is the list's top, since the host never
 *  leaves its slot. Shares rowDropTargetAt's geometry - one read, two gestures. */
export function foreignDropTargetAt(
  rows: readonly StackRowRect[],
  y: number,
): StackDropTarget | null {
  const hit = rowHitAt(rows, y);
  return hit ? { over: hit.row.index, edge: hit.edge } : null;
}

/** PURE: the member-list index a foreign landing takes. No lift happens in this list, so
 *  the side of the hit row IS the slot; the host row folds to the top. */
export function foreignInsertIndex(target: StackDropTarget): number {
  if (target.over < 0) return 0;
  return target.edge === "before" ? target.over : target.over + 1;
}

/** the pointer's row: the last one whose top the pointer has passed, its nearer half the
 *  side. Null when there is no row to land on. */
function rowHitAt(
  rows: readonly StackRowRect[],
  y: number,
): { row: StackRowRect; edge: "before" | "after" } | null {
  if (!rows.length) return null;
  let hit = rows[0]!;
  for (const r of rows) if (y >= r.top) hit = r;
  const edge = y < hit.top + (hit.bottom - hit.top) / 2 ? "before" : "after";
  return { row: hit, edge };
}

/** PURE: the `to` index reorderMembers takes (the insertion point AFTER the lift). */
export function memberDropSlot(
  over: number,
  edge: "before" | "after",
  from: number,
): number {
  const insertBefore = edge === "before" ? over : over + 1;
  return insertBefore > from ? insertBefore - 1 : insertBefore;
}

/** the live gesture: the pane and every row read it, the drag owner writes it. */
export interface StackDragState {
  paneId: string;
  hostIndex: number;
  memberIndex: number;
  over: number | null;
  edge: "before" | "after" | null;
  /** the pointer left the stack's bounds: a release opens the view as its own tab */
  outside: boolean;
}

export const stackDrag = ref<StackDragState | null>(null);

export function endStackDrag(): void {
  stackDrag.value = null;
}
