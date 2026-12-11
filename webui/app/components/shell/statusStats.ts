// omega webui: the statusbar's STAT SET - the one catalog the bar renders and its
// right-click menu toggles. Visibility is a persisted layout fact (dock.ts's record), so
// the bar and its menu can never disagree about what is on it.

import type { ContextMenuEntry } from "../../composables/contextMenu.ts";

interface StatusStat {
  /** stable id; the persisted hidden set holds these */
  id: string;
  /** the menu row's name - the segment's own word, never the rendered figure */
  label: string;
}

export const STATUS_STATS: readonly StatusStat[] = [
  { id: "pending", label: "Pending calls" },
  { id: "context", label: "Context" },
  { id: "cache", label: "Prompt cache" },
  { id: "throughput", label: "Throughput" },
  { id: "speed", label: "Generation speed" },
  { id: "messages", label: "Message count" },
  { id: "version", label: "Build version" },
];

/**
 * The context meter's fill: tokens used over the model's window, as a whole percent
 * clamped to the track. The fill's width and the printed percentage read this ONE number,
 * so the bar and the text can never disagree. A window the provider never reported (0 or
 * less) has no meter at all - null, never a guessed denominator.
 */
export function contextPercent(used: number, max: number): number | null {
  if (!Number.isFinite(max) || max <= 0) return null;
  if (!Number.isFinite(used) || used <= 0) return 0;
  return Math.min(100, Math.round((used / max) * 100));
}

/**
 * The context piece's first number: the active branch's latest completed run when one
 * answered (provider-REPORTED, the fixed opening included), else the wire estimate -
 * which `estimated` says to mark with "~". A path with neither answers zero, never a
 * guessed figure.
 */
export function contextUsed(
  runTokens: number,
  wireEstimate: number,
): { tokens: number; estimated: boolean } {
  if (Number.isFinite(runTokens) && runTokens > 0) {
    return { tokens: Math.round(runTokens), estimated: false };
  }
  const estimate = Number.isFinite(wireEstimate) && wireEstimate > 0 ? wireEstimate : 0;
  return { tokens: Math.round(estimate), estimated: true };
}

/**
 * A token count as the bar prints it: one decimal above a thousand with the unit letter
 * ("11.6K", "1.0M"), whole below it. The rounding up to the unit is folded in, so 999,950
 * reads "1.0M" and never "1000.0K".
 */
export function formatTokenCount(n: number): string {
  const value = Number.isFinite(n) && n > 0 ? n : 0;
  if (value >= 999_950) return `${(value / 1_000_000).toFixed(1)}M`;
  if (value >= 1_000) return `${(value / 1_000).toFixed(1)}K`;
  return String(Math.round(value));
}

/** a stat shows unless the persisted hidden set names it */
export function statVisible(hidden: readonly string[], id: string): boolean {
  return !hidden.includes(id);
}

/** the persisted reader: junk entries drop, never throw; unknown ids are kept (a later
    build may add one back) and simply match no stat in this build */
export function parseHiddenStats(raw: unknown): string[] {
  if (!Array.isArray(raw)) return [];
  const out: string[] = [];
  for (const entry of raw) {
    if (typeof entry === "string" && entry !== "" && !out.includes(entry)) out.push(entry);
  }
  return out;
}

/**
 * THE STAT MENU: every stat with its check state, so the menu is the bar's own inventory.
 * `checked` IS visibility (a check means the segment is on the bar); a click flips it.
 *
 * Reset is the last row and the one write that clears the WHOLE hidden set - it un-toggles
 * every hidden id through the same toggle writer (unknown ids included: the set is the
 * layout record's, not this build's catalog), so every stat shows again.
 */
export function statMenuItems(
  hidden: readonly string[],
  toggle: (id: string, hidden: boolean) => void,
): ContextMenuEntry[] {
  const items: ContextMenuEntry[] = STATUS_STATS.map((stat) => {
    const visible = statVisible(hidden, stat.id);
    return {
      id: "stat:" + stat.id,
      label: stat.label,
      checked: visible,
      run: () => toggle(stat.id, visible),
    };
  });
  items.push({ kind: "separator" });
  items.push({
    id: "stat:reset",
    label: "Reset statusbar",
    // nothing hidden = nothing to reset: the row stays in the inventory, dimmed
    disabled: hidden.length === 0,
    run: () => {
      for (const id of hidden) toggle(id, false);
    },
  });
  return items;
}
