// omega webui: the kanban board surface's right-click rows.
//
// EXISTING VERBS ONLY: Rename and Delete are the board dropdown's own two picks (PATCH and
// DELETE /boards/{name}) behind the ONE arm state both doors share, so the same destructive
// verb never grows a second confirm. No board selected means no rows: an empty list opens
// no menu rather than rows that cannot act.

import type { ContextMenuEntry } from "../../../../webui/app/composables/contextMenu.ts";
import { canRemoveBoard } from "./boardLogic.ts";

export interface BoardMenuDeps {
  rename: () => void;
  remove: () => void;
}

export function boardMenuItems(
  board: { name: string; armed?: boolean },
  deps: BoardMenuDeps,
): ContextMenuEntry[] {
  if (!canRemoveBoard(board.name)) return [];
  return [
    { id: "board:rename", label: "Rename", run: deps.rename },
    { kind: "separator" },
    {
      id: "board:delete",
      label: board.armed ? "Confirm delete" : "Delete",
      danger: true,
      run: deps.remove,
    },
  ];
}

// The lane header's rows. Lanes ARE the nine fixed statuses: Rename relabels one
// header, Reset only exists while that header carries a label, and the default
// assignee seed is set (or cleared) here - there is no create and no delete, because
// a status cannot be created.
export interface LaneMenuDeps {
  rename: () => void;
  reset: () => void;
  setAssignee: () => void;
  clearAssignee: () => void;
}

export function laneMenuItems(
  lane: { status: string; label: string; assignee?: string },
  deps: LaneMenuDeps,
): ContextMenuEntry[] {
  const rows: ContextMenuEntry[] = [
    { id: "lane:rename", label: "Rename lane", run: deps.rename },
  ];
  if (lane.label !== lane.status) {
    rows.push({ id: "lane:reset", label: "Reset lane name", run: deps.reset });
  }
  const assignee = (lane.assignee ?? "").trim();
  rows.push({ kind: "separator" });
  rows.push({
    id: "lane:assignee",
    label: assignee ? `Default assignee: ${assignee}` : "Set default assignee",
    run: deps.setAssignee,
  });
  if (assignee) {
    rows.push({
      id: "lane:assignee-clear",
      label: "Clear default assignee",
      run: deps.clearAssignee,
    });
  }
  return rows;
}
