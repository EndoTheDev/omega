// THE DATA-READ GUARD: every read the page makes names JSON, so a route that is gone
// answers 404 JSON instead of the SPA page (api/module_routes.go wantsJSON). A panel that
// parsed that page read as a raw "Unexpected token '<'" error. Installed ONCE from app.vue:
// no panel carries its own header, and a caller's own Accept always wins.

const JSON_ACCEPT = "application/json";
const INSTALLED = Symbol.for("omega.apiAcceptInstalled");

function readOnly(init?: RequestInit): boolean {
  const method = (init?.method ?? "GET").toUpperCase();
  return method === "GET" || method === "HEAD";
}

/** the read's init with the default header; the caller's own Accept is never overridden */
export function jsonAcceptInit(init?: RequestInit): RequestInit {
  if (!init) return { headers: { Accept: JSON_ACCEPT } };
  if (!readOnly(init)) return init;
  const headers = new Headers(init.headers);
  if (headers.has("accept")) return init;
  headers.set("accept", JSON_ACCEPT);
  return { ...init, headers };
}

/** one app read through the guard */
export function apiFetch(input: RequestInfo | URL, init?: RequestInit): Promise<Response> {
  return fetch(input, jsonAcceptInit(init));
}

/** wrap a fetch so every read keeps the default; idempotent, returns the same wrapper */
export function withJsonAccept(orig: typeof fetch): typeof fetch {
  if ((orig as unknown as Record<symbol, boolean>)[INSTALLED]) return orig;
  const wrapped = ((input: RequestInfo | URL, init?: RequestInit) =>
    orig(input, jsonAcceptInit(init))) as typeof fetch;
  (wrapped as unknown as Record<symbol, boolean>)[INSTALLED] = true;
  return wrapped;
}

/**
 * Install the default for the whole page, ONCE, from the shell's root setup (app.vue):
 * no panel carries its own header, and a panel added later inherits the rule.
 */
export function installApiAccept(scope: { fetch: typeof fetch } = globalThis as any): void {
  if (typeof scope?.fetch !== "function") return; // a non-fetch host (SSR prepass) has none
  scope.fetch = withJsonAccept(scope.fetch);
}
