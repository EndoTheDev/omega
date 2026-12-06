// omega webui: the tools tab's in-band search model.
//
// Search spans the WHOLE tool surface: a group survives when one of its tools matches by
// name or description, and it carries only the matching tools. A group with no match
// hides; the panel shows the total match count beside the input.

import type { ToolGroup } from "./toolRows";

export function filterToolGroups(groups: readonly ToolGroup[], query: string): ToolGroup[] {
  const q = query.trim().toLowerCase();
  if (!q) return [...groups];
  const out: ToolGroup[] = [];
  for (const group of groups) {
    const tools = group.tools.filter(
      (t) => t.name.toLowerCase().includes(q) || t.description.toLowerCase().includes(q),
    );
    if (tools.length === 0) continue;
    out.push({ ...group, tools });
  }
  return out;
}

/** matchCount is the search's tally: the tool rows the surviving groups carry. */
export function matchCount(groups: readonly ToolGroup[]): number {
  return groups.reduce((n, g) => n + g.tools.length, 0);
}
