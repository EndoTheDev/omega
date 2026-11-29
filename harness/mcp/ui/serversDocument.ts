// The MCP settings section's pure half: the rows a document yields and the skeleton
// `add server` splices in. The section owns the fetch and the shared YamlEditor owns the
// save, so nothing here talks to the host.

import { yamlValue } from "../../../webui/app/composables/yaml.ts";

export interface McpDocumentRow {
  name: string;
  transport: "stdio" | "http" | "none";
  enabled: boolean;
}

/** rowsFromValue reads the `servers` list of a parsed document. Anything the document
    does not shape as a server stays out of the list - the editor still shows it. */
export function rowsFromValue(doc: unknown): McpDocumentRow[] {
  const servers = (doc as { servers?: unknown } | null)?.servers;
  if (!Array.isArray(servers)) return [];
  const rows: McpDocumentRow[] = [];
  for (const entry of servers) {
    if (!entry || typeof entry !== "object") continue;
    const record = entry as Record<string, unknown>;
    const name = typeof record.name === "string" ? record.name.trim() : "";
    const url = typeof record.url === "string" ? record.url.trim() : "";
    const command = typeof record.command === "string" ? record.command.trim() : "";
    rows.push({
      name: name || "(unnamed)",
      transport: url ? "http" : command ? "stdio" : "none",
      enabled: record.enabled !== false,
    });
  }
  return rows;
}

/** documentRows parses the edited text into rows. A document that will not parse has no
    list of servers yet - the editor's own fault line is the report. */
export async function documentRows(text: string): Promise<McpDocumentRow[]> {
  return rowsFromValue(await yamlValue(text));
}

/** uniqueServerName picks the skeleton's name: `new-server`, then `new-server-2` - a
    splice never renames an entry the file carries. */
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

/** serverTemplate is the entry `add server` splices: a name and the two transport
    shapes as comments. It carries no guessed command - an entry with neither command
    nor url is the state the server list reports as `none`. */
export function serverTemplate(name: string, indent = "  "): string {
  return [
    `${indent}- name: ${name}`,
    `${indent}  # command: npx -y <package>          (stdio)`,
    `${indent}  # url: http://127.0.0.1:27123/mcp/  (http)`,
  ].join("\n");
}

export interface SpliceResult {
  text: string;
  added: boolean;
  fault?: string;
}

/** withServer appends a skeleton entry to the `servers` list. Text surgery, never a
    re-serialize: the operator's comments and key order survive the add. A flow-style
    list is refused - a splice into `[a, b]` would guess at formatting. */
export function withServer(text: string, name: string): SpliceResult {
  const lines = text.split("\n");
  const key = lines.findIndex((line) => /^servers\s*:/.test(line));
  if (key < 0) {
    const head = text.trim() ? `${text.replace(/\s+$/, "")}\n` : "";
    return { text: `${head}servers:\n${serverTemplate(name)}\n`, added: true };
  }
  const inline = (lines[key] ?? "").slice((lines[key] ?? "").indexOf(":") + 1).trim();
  if (inline !== "" && inline !== "[]") {
    return { text, added: false, fault: "servers is a flow-style list here - add the entry by hand" };
  }
  let indent: string | null = null;
  let end = key + 1;
  for (let i = key + 1; i < lines.length; i += 1) {
    const line = lines[i] ?? "";
    if (line.trim() === "" || line.trimStart().startsWith("#")) continue;
    if (!/^\s/.test(line)) break; // the next top-level key ends the block
    // the FIRST item sets the list's own column: a later `- ` (an args list) is nested
    // under the entry above it, never a sibling of the servers
    const item = /^(\s*)- /.exec(line);
    if (item?.[1] && indent === null) indent = item[1];
    end = i + 1;
  }
  if (inline === "[]") lines[key] = "servers:";
  const head = lines.slice(0, end);
  const tail = lines.slice(end);
  const block = serverTemplate(name, indent ?? "  ").split("\n");
  return { text: [...head, ...block, ...tail].join("\n"), added: true };
}
