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
  if (!others.length) return null;
  let hit = others[0]!;
  for (const r of others) if (y >= r.top) hit = r;
  const edge = y < hit.top + (hit.bottom - hit.top) / 2 ? "before" : "after";
  return { over: hit.index, edge };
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
