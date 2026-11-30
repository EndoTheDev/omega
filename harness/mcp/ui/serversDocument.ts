// The MCP panel's pure naming half: the fresh name a create draft starts under.

/** uniqueServerName picks the create draft's name: `new-server`, then `new-server-2` -
    a new draft never lands on a name the listing already carries. */
export function uniqueServerName(
  rows: readonly { name: string }[],
  base = "new-server",
): string {
  const taken = new Set(rows.map((row) => row.name));
  if (!taken.has(base)) return base;
  for (let n = 2; ; n += 1) {
    const candidate = `${base}-${n}`;
    if (!taken.has(candidate)) return candidate;
  }
}

