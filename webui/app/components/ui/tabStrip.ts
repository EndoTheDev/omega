/** one rendered tab chip: the host resolved the tab's identity, this is its whole surface */
export interface TabStripEntry {
  /** the tab's index in the PANE (hidden chips keep their original index) */
  index: number;
  title: string;
  icon?: string | null;
  badge?: string;
  active: boolean;
  caret?: boolean;
  /** the join target: a release here moves the dragged view INTO this chip's container */
  join?: boolean;
  /** the no-drop affordance: a locked drag over a refused target */
  refused?: boolean;
  close: boolean;
  /** the locked last tab: the X is dimmed, aria-disabled and out of the tab order */
  locked: boolean;
  /** icon-only: room-driven (a sidebar strip, or a pane below the narrow measure) */
  iconOnly: boolean;
}

/** a room decision, never the pin alone: a sidebar strip, or a pane below NARROW_MAX_PX */
export function iconOnlyStrip(inSidebar: boolean, narrow: boolean): boolean {
  return inSidebar || narrow;
}

/** GIVE-WAY: the title sheds when the strip runs short of room; the close does not - it
 *  follows `closable` alone, so an icon chip keeps the same X a named chip carries. */
export function chipSeats(iconOnly: boolean, closable: boolean): { title: boolean; close: boolean } {
  return { title: !iconOnly, close: closable };
}

/** a narrow unpinned strip paints no band pill: its blank tail would read as an empty tab. */
export function flatBand(narrow: boolean, pinned: boolean): boolean {
  return narrow && !pinned;
}
