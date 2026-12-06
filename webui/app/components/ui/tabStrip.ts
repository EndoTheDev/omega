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
  closable: boolean;
  /** the locked last tab: the X is dimmed, aria-disabled and out of the tab order */
  locked: boolean;
  /** a pinned strip collapses to icon chips (no title text) */
  iconOnly: boolean;
}
