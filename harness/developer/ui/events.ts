// omega webui: the developer panel's own copy of the observability event read, DOM-free
// so the node suite can pin it (webui/test/developer.test.ts).
//
//   GET /observability/events?session=&limit= -> {events, buffered, capacity}
//
// The step view reads the always-on event ring; the ring's owner is the observability
// capsule (its routes.go), and this module reads it over HTTP like any other client. The
// copy is deliberate: a module's UI never imports another module's UI, so the wire guards
// live here and webui/test/developer.test.ts pins them against the same body.

export const EVENTS_PATH = "/observability/events";

/** one page: the capsule's ring page ceiling, i.e. essentially the whole live history */
export const EVENTS_LIMIT = 1000;
/** the bounded refresh while the tab is mounted: one 5s read, never a poll per record */
export const REFRESH_MS = 5000;

/** one ring record, exactly as the capsule serializes it; `level` is DERIVED server-side (info, warn, error). */
export interface ObservatoryEvent {
  seq: number;
  time: string;
  session?: string;
  origin?: string;
  type: string;
  level: string;
  tool?: string;
  turn?: number;
  duration_ms?: number;
  summary: string;
  error?: string;
}

export interface EventsPayload {
  events: ObservatoryEvent[];
  buffered: number;
  capacity: number;
}

const str = (v: unknown): string => (typeof v === "string" ? v : "");
const num = (v: unknown): number | undefined =>
  typeof v === "number" && Number.isFinite(v) ? v : undefined;

/** a malformed payload never crashes the pane: null, and the read drops the record. */
export function normalizeEvent(raw: unknown): ObservatoryEvent | null {
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return null;
  const e = raw as Record<string, unknown>;
  const type = str(e.type);
  if (!type) return null;
  const out: ObservatoryEvent = {
    seq: num(e.seq) ?? 0,
    time: str(e.time),
    type,
    level: str(e.level) || "info",
    summary: str(e.summary),
  };
  const session = str(e.session);
  if (session) out.session = session;
  const origin = str(e.origin);
  if (origin) out.origin = origin;
  const tool = str(e.tool);
  if (tool) out.tool = tool;
  const turn = num(e.turn);
  if (turn !== undefined) out.turn = turn;
  const duration = num(e.duration_ms);
  if (duration !== undefined) out.duration_ms = duration;
  const error = str(e.error);
  if (error) out.error = error;
  return out;
}

export function parseEventsPayload(body: unknown): EventsPayload {
  const b = (body && typeof body === "object" && !Array.isArray(body)
    ? body
    : {}) as Record<string, unknown>;
  const raw = Array.isArray(b.events) ? b.events : [];
  const events: ObservatoryEvent[] = [];
  for (const r of raw) {
    const e = normalizeEvent(r);
    if (e) events.push(e);
  }
  return {
    events,
    buffered: num(b.buffered) ?? events.length,
    capacity: num(b.capacity) ?? 0,
  };
}

export function eventsQuery(session: string, limit: number = EVENTS_LIMIT): string {
  const qs = new URLSearchParams();
  if (session) qs.set("session", session);
  qs.set("limit", String(limit));
  return qs.toString();
}

/** the row's clock reading; an unparseable stamp renders verbatim rather than "Invalid Date". */
export function formatEventTime(iso: string): string {
  if (!iso) return "-";
  const at = new Date(iso);
  if (Number.isNaN(at.getTime())) return iso;
  const pad = (n: number): string => String(n).padStart(2, "0");
  return `${pad(at.getHours())}:${pad(at.getMinutes())}:${pad(at.getSeconds())}`;
}

/** a missed pair carries no duration at all - a dash, never a fabricated zero. */
export function formatDuration(ms?: number): string {
  if (ms === undefined || ms < 0) return "-";
  if (ms < 1000) return `${Math.round(ms)}ms`;
  return `${(ms / 1000).toFixed(1)}s`;
}
