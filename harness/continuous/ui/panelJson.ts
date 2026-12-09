// The panel's one guarded JSON read.
//
// The shell's catch-all answers an unknown path with the app's own page, so a
// read that parses the body without proof parses HTML and dies on
// `Unexpected token '<'`. The guard is the proof: an ok status and a JSON
// content type, or one plain line the panel can render as text.

export interface PanelModule {
  name?: string;
  state?: string;
}

/** the request header every panel JSON read carries. */
export const PANEL_JSON_HEADERS = { accept: "application/json" };

/** the capsule that owns each route root this panel reads. */
const ROUTE_OWNER: Array<[prefix: string, module: string]> = [
  ["/agents", "continuous"],
  ["/continuous", "continuous"],
];

/** a failed read, already voiced as the one line the panel renders. */
export class PanelReadError extends Error {}

/** moduleOff: the /modules row exists and does not read mounted. A module missing
 * from the list is unknown, never off - the toggle seam may be absent (501). */
export function moduleOff(modules: readonly PanelModule[], name: string): boolean {
  return modules.some((m) => m.name === name && m.state !== "mounted");
}

/** failureLine voices a read with no data in one plain line: the owning module named
 * off first, then the server's own message, then the bare status. Never raw HTML. */
export function failureLine(
  path: string,
  status: number,
  body: string,
  modules: readonly PanelModule[] = [],
): string {
  const owner = ROUTE_OWNER.find(
    ([prefix]) => path === prefix || path.startsWith(`${prefix}/`),
  )?.[1];
  if (owner && moduleOff(modules, owner)) return `the ${owner} module is off`;
  const message = serverMessage(body);
  if (message) return message;
  return `${path} answered ${status}`;
}

/** serverMessage: a JSON {"error"} or one line of plain text, never an HTML page. */
function serverMessage(body: string): string {
  const text = body.trim();
  if (!text || text.startsWith("<")) return "";
  try {
    const parsed = JSON.parse(text) as { error?: unknown };
    return typeof parsed?.error === "string" ? parsed.error : "";
  } catch {
    return text.split("\n")[0].slice(0, 200);
  }
}

/** readPanelJSON returns the parsed body or throws PanelReadError with the plain line. */
export async function readPanelJSON<T>(
  path: string,
  res: Response,
  modules: readonly PanelModule[] = [],
): Promise<T> {
  const type = (res.headers.get("content-type") ?? "").toLowerCase();
  const body = await res.text().catch(() => "");
  if (res.ok && type.includes("application/json")) {
    if (!body.trim()) return {} as T;
    try {
      return JSON.parse(body) as T;
    } catch {
      throw new PanelReadError(`${path}: the server answered with a broken JSON body`);
    }
  }
  throw new PanelReadError(failureLine(path, res.status, body, modules));
}

/** panelCheck is the write sites' guard: no body to parse, the same refusal line. */
export async function panelCheck(
  path: string,
  res: Response,
  modules: readonly PanelModule[] = [],
): Promise<void> {
  const body = await res.text().catch(() => "");
  if (res.ok) return;
  throw new PanelReadError(failureLine(path, res.status, body, modules));
}
