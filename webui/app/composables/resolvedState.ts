// omega webui: the resolved-state surface's wire + view helpers. GET /config/resolved
// answers the machine's effective config truth - post-normalize, the provider pick
// resolved against the stack, credentials reduced to their mask - beside the raw file's
// own hash. This module only READS: there is no writer, no method option, no body.

export interface ResolvedProviderRow {
  name: string;
  type: string;
  host: string;
  /** the mask token when a key is configured, "" when none - never the key itself */
  api_key_mask: string;
  serving: boolean;
}

export interface ResolvedSeat {
  seat: string;
  /** the settings knob path the seat reads */
  key: string;
  /** the configured word: "" and "default" are resolution states, not model names */
  model: string;
}

export interface ResolvedState {
  config_path: string;
  /** provider.serving verbatim: a row name, "" when nothing is picked */
  serving: string;
  /** the picked row; null when the pick names no row (removed/renamed, or empty stack) */
  serving_row: ResolvedProviderRow | null;
  provider_rows: ResolvedProviderRow[];
  seats: ResolvedSeat[];
  /** sha256 of the normalized config re-serialized */
  effective_hash: string;
  /** sha256 of config.yaml as it sits on disk */
  raw_hash: string;
}

export const RESOLVED_STATE_PATH = "/config/resolved";

/** the words a seat's empty/`default` value actually resolves to, one per seat */
export const SEAT_EMPTY: Readonly<Record<string, string>> = {
  vision: "images ride the main provider unchanged",
  title: "the model this chat runs",
  compaction: "the session provider model",
  summarizer: "the session provider model",
  skills: "the session provider model",
  approvals: "off - every gated command escalates",
};

export const SEAT_DEFAULT = "follows the model the run serves";

function str(v: unknown): string {
  return typeof v === "string" ? v : "";
}

function coerceRow(item: unknown): ResolvedProviderRow | null {
  if (!item || typeof item !== "object") return null;
  const row = item as Record<string, unknown>;
  if (typeof row.name !== "string" || row.name === "") return null;
  return {
    name: row.name,
    type: str(row.type),
    host: str(row.host),
    api_key_mask: str(row.api_key_mask),
    serving: row.serving === true,
  };
}

/** coerceResolvedState validates the envelope: anything else is null, never a guess */
export function coerceResolvedState(doc: unknown): ResolvedState | null {
  if (!doc || typeof doc !== "object" || Array.isArray(doc)) return null;
  const body = doc as Record<string, unknown>;
  if (typeof body.serving !== "string") return null;
  if (!Array.isArray(body.provider_rows) || !Array.isArray(body.seats)) return null;
  if (typeof body.effective_hash !== "string" || typeof body.raw_hash !== "string") return null;
  const rows: ResolvedProviderRow[] = [];
  for (const item of body.provider_rows) {
    const row = coerceRow(item);
    if (row) rows.push(row);
  }
  const seats: ResolvedSeat[] = [];
  for (const item of body.seats) {
    if (!item || typeof item !== "object") continue;
    const seat = item as Record<string, unknown>;
    if (typeof seat.seat !== "string" || seat.seat === "") continue;
    seats.push({ seat: seat.seat, key: str(seat.key), model: str(seat.model) });
  }
  return {
    config_path: str(body.config_path),
    serving: body.serving,
    serving_row: coerceRow(body.serving_row),
    provider_rows: rows,
    seats,
    effective_hash: body.effective_hash,
    raw_hash: body.raw_hash,
  };
}

/** firstLine is the server's one-sentence refusal (http.Error writes one) */
function firstLine(text: string): string {
  return (text.split("\n")[0] ?? "").trim();
}

export async function fetchResolvedState(
  doFetch: (target: string) => Promise<Response> = (target) => fetch(target),
): Promise<ResolvedState> {
  const response = await doFetch(RESOLVED_STATE_PATH);
  if (!response.ok) {
    const detail = firstLine(await response.text().catch(() => ""));
    throw new Error(detail || `resolved state: the server answered ${response.status}`);
  }
  let doc: unknown;
  try {
    doc = await response.json();
  } catch {
    throw new Error("resolved state: the server answered no JSON (a build older than this surface?)");
  }
  const state = coerceResolvedState(doc);
  if (!state) throw new Error("resolved state: the server answered an unknown shape");
  return state;
}

/** shortHash is the first 12 hex chars: enough to compare the pair by eye */
export function shortHash(hash: string): string {
  return hash.slice(0, 12);
}

/** hashesAgree: the file on disk IS the config the machine serves */
export function hashesAgree(state: ResolvedState): boolean {
  return state.effective_hash !== "" && state.effective_hash === state.raw_hash;
}

/** seatText renders a seat's resolved word honestly, never an invented model name */
export function seatText(seat: ResolvedSeat): string {
  if (seat.model === "") return SEAT_EMPTY[seat.seat] ?? "inherits the main model";
  if (seat.model === "default") return SEAT_DEFAULT;
  return seat.model;
}

/** servingText is the pick line: the row's own name + endpoint, or the no-provider state */
export function servingText(state: ResolvedState): string {
  if (state.serving === "") return "no provider picked - the next run fails loudly";
  if (!state.serving_row) return `"${state.serving}" names no row - the next run fails loudly`;
  return state.serving;
}

export interface ResolvedFocusWiring {
  add(fn: () => void): void;
  remove(fn: () => void): void;
}

/** the browser's focus door: a window focus or a tab coming back visible re-reads */
const windowFocus: ResolvedFocusWiring = {
  add(fn) {
    // SSR renders the tab's first paint with no window: the initial read still runs
    if (typeof window === "undefined") return;
    window.addEventListener("focus", fn);
    document.addEventListener("visibilitychange", fn);
  },
  remove(fn) {
    if (typeof window === "undefined") return;
    window.removeEventListener("focus", fn);
    document.removeEventListener("visibilitychange", fn);
  },
};

export interface ResolvedRefreshOptions {
  load?: () => Promise<ResolvedState>;
  onState?: (state: ResolvedState) => void;
  onError?: (message: string) => void;
  focus?: ResolvedFocusWiring;
  /** the hidden-tab test for EDGE reads; defaults to the document's own visibility */
  hidden?: () => boolean;
}

export interface ResolvedRefresh {
  /** one read now, then one per focus/visibility edge */
  start(): void;
  /** the tab unmounted: the listeners go */
  stop(): void;
  /** read once (a manual re-open path) */
  refresh(): Promise<void>;
  readonly running: boolean;
}

// startResolvedRefresh is the whole lifecycle: one read in flight, a focus edge that
// lands mid-read skipped rather than queued - the next edge is the retry.
export function startResolvedRefresh(options: ResolvedRefreshOptions = {}): ResolvedRefresh {
  const load = options.load ?? (() => fetchResolvedState());
  const focus = options.focus ?? windowFocus;
  const hidden = options.hidden ?? (() => typeof document !== "undefined" && document.visibilityState === "hidden");
  let live = false;
  let inFlight = false;

  async function refresh(force = false): Promise<void> {
    if (!live || inFlight) return;
    // a visibilitychange fires on the way OUT too: a hidden tab's EDGE costs no
    // traffic. The mount read is forced - a tab restored into a background pane has
    // state worth showing the moment a human looks at it.
    if (!force && hidden()) return;
    inFlight = true;
    try {
      // read FIRST, hand off second: an optional call must never gate the read
      const next = await load();
      options.onState?.(next);
    } catch (err) {
      options.onError?.(err instanceof Error ? err.message : String(err));
    } finally {
      inFlight = false;
    }
  }

  function onEdge(): void {
    void refresh();
  }

  return {
    start() {
      if (live) return;
      live = true;
      focus.add(onEdge);
      void refresh(true);
    },
    stop() {
      if (!live) return;
      live = false;
      focus.remove(onEdge);
    },
    refresh: () => refresh(true),
    get running() {
      return live;
    },
  };
}
