// omega webui: the developer panel's PURE half, DOM-free so the node suite can pin it
// (webui/test/developer.test.ts). Four read-only reads over the developer capsule:
//
//   GET /developer/captures?session=&limit= -> {source, captures, buffered, capacity}
//   GET /developer/requests?session=&limit= -> {requests, returned}
//   GET /developer/approvals?session=&limit= -> {approvals, returned}
//   GET /developer/env?session=            -> {boundary, boundary_source, workspace_root, trust, secrets, modules, commands}
//
// plus the tab's step view, which reads the existing event ring (GET /observability/events)
// and shows TODAY's step fields. A field the step record does not carry is rendered as
// "not recorded yet" - never invented, never silently hidden.
//
// The panel is read-only by construction: every function here formats a GET payload and
// nothing else. The session-file recording behind it is always on; the Settings switch
// only shows or hides the panel.

import type { ObservatoryEvent } from "../events";

export const CAPTURES_PATH = "/developer/captures";
export const REQUESTS_PATH = "/developer/requests";
export const ENV_PATH = "/developer/env";

/** the client-state knob the Settings switch writes (prefix "developer." is client state) */
export const DEVELOPER_PANEL_KNOB = "developer.panel";

export const VIEWS = ["received", "steps", "requests", "env", "trace"] as const;
export type DeveloperView = (typeof VIEWS)[number];

export const VIEW_LABELS: Record<DeveloperView, string> = {
  received: "received",
  steps: "step details",
  requests: "request log",
  env: "environment",
  trace: "trace",
};

/** the one sentence a missing field shows. A field that is absent is NAMED, never faked. */
export const NOT_RECORDED = "not recorded yet";

/** the step-record fields step 1 does not carry yet; the panel names each one */
export const STEP_MISSING_FIELDS = [
  "full command",
  "complete output before trimming",
  "action kind",
  "trust decision and reason",
] as const;

export interface CaptureSection {
  name: string;
  /** the seat the builder gave the part; the panel renders by these numbers */
  order: number;
  tokens: number;
  bytes: number;
  text: string;
  /** the record stores this part's text once per chat; the mark names a repeat */
  text_same_as_previous?: boolean;
  truncated?: boolean;
}

export interface CaptureUsage {
  prompt_tokens: number;
  completion_tokens: number;
  /** prompt tokens the provider already had read; absent when no figure was sent */
  cached_tokens?: number;
}

export interface ModelCapture {
  id: string;
  at: string;
  session?: string;
  origin?: string;
  turn: number;
  model: string;
  sections: CaptureSection[];
  tools?: string[];
  bytes: number;
  truncated?: boolean;
  status?: string;
  finish_reason?: string;
  error?: string;
  duration_ms?: number;
  usage: CaptureUsage;
  /** the assistant text this call produced (the response half), when the record has it */
  answer?: string;
  /** the live copy hit the 256 KB ceiling and carries its marker */
  answer_truncated?: boolean;
}

export interface CapturesPayload {
  source: string;
  captures: ModelCapture[];
  returned: number;
  buffered: number;
  capacity: number;
  capacity_bytes: number;
}

export interface RequestRow {
  id: string;
  at: string;
  session?: string;
  origin?: string;
  turn: number;
  model: string;
  status?: string;
  finish_reason?: string;
  error?: string;
  sections: number;
  tools: number;
  bytes: number;
  duration_ms?: number;
  usage: CaptureUsage;
  truncated?: boolean;
}

export interface RequestsPayload {
  requests: RequestRow[];
  returned: number;
}

export interface EnvSecret {
  kind: string;
  count: number;
}

export interface EnvModule {
  name: string;
  tools: number;
  commands?: string[];
}

export interface EnvPayload {
  boundary: string;
  boundary_source: string;
  workspace_root: string;
  trust?: string;
  secrets: EnvSecret[];
  modules: EnvModule[];
  commands: string[];
}

const str = (v: unknown): string => (typeof v === "string" ? v : "");
const num = (v: unknown): number => (typeof v === "number" && Number.isFinite(v) ? v : 0);
const bool = (v: unknown): boolean => v === true;
const obj = (v: unknown): Record<string, unknown> =>
  v && typeof v === "object" && !Array.isArray(v) ? (v as Record<string, unknown>) : {};
const list = (v: unknown): unknown[] => (Array.isArray(v) ? v : []);

export function normalizeSection(raw: unknown): CaptureSection | null {
  const s = obj(raw);
  const name = str(s.name);
  if (!name) return null;
  const out: CaptureSection = {
    name,
    order: num(s.order),
    tokens: num(s.tokens),
    bytes: num(s.bytes),
    text: str(s.text),
    truncated: bool(s.truncated) || undefined,
  };
  if (bool(s.text_same_as_previous)) out.text_same_as_previous = true;
  return out;
}

export function normalizeUsage(raw: unknown): CaptureUsage {
  const u = obj(raw);
  const out: CaptureUsage = {
    prompt_tokens: num(u.prompt_tokens),
    completion_tokens: num(u.completion_tokens),
  };
  const cached = typeof u.cached_tokens === "number" && Number.isFinite(u.cached_tokens) ? u.cached_tokens : undefined;
  if (cached !== undefined) out.cached_tokens = cached;
  return out;
}

/** the share of the prompt the provider already had read, or null when no figure was sent */
export function cachedShare(u: CaptureUsage): number | null {
  if (u.cached_tokens === undefined || u.prompt_tokens <= 0) return null;
  return Math.round((u.cached_tokens / u.prompt_tokens) * 100);
}

/** the panel's token pair, with the cached share beside it only when the record carries one */
export function usageText(u: CaptureUsage): string {
  const base = `${u.prompt_tokens} / ${u.completion_tokens}`;
  const pct = cachedShare(u);
  return pct === null ? base : `${base} (${pct}% cached)`;
}

export function normalizeCapture(raw: unknown): ModelCapture | null {
  const c = obj(raw);
  const id = str(c.id);
  if (!id) return null;
  const sections: CaptureSection[] = [];
  for (const s of list(c.sections)) {
    const row = normalizeSection(s);
    if (row) sections.push(row);
  }
  const out: ModelCapture = {
    id,
    at: str(c.at),
    turn: num(c.turn),
    model: str(c.model),
    sections,
    bytes: num(c.bytes),
    usage: normalizeUsage(c.usage),
  };
  if (str(c.session)) out.session = str(c.session);
  if (str(c.origin)) out.origin = str(c.origin);
  if (bool(c.truncated)) out.truncated = true;
  if (str(c.status)) out.status = str(c.status);
  if (str(c.finish_reason)) out.finish_reason = str(c.finish_reason);
  if (str(c.error)) out.error = str(c.error);
  if (num(c.duration_ms)) out.duration_ms = num(c.duration_ms);
  if (str(c.answer)) out.answer = str(c.answer);
  if (bool(c.answer_truncated)) out.answer_truncated = true;
  const tools = list(c.tools).filter((t): t is string => typeof t === "string");
  if (tools.length) out.tools = tools;
  return out;
}

export function parseCapturesPayload(body: unknown): CapturesPayload {
  const b = obj(body);
  const captures: ModelCapture[] = [];
  for (const raw of list(b.captures)) {
    const c = normalizeCapture(raw);
    if (c) captures.push(c);
  }
  return {
    source: str(b.source),
    captures,
    returned: num(b.returned) || captures.length,
    buffered: num(b.buffered),
    capacity: num(b.capacity),
    capacity_bytes: num(b.capacity_bytes),
  };
}

export function parseRequestsPayload(body: unknown): RequestsPayload {
  const b = obj(body);
  const requests: RequestRow[] = [];
  for (const raw of list(b.requests)) {
    const r = obj(raw);
    const id = str(r.id);
    if (!id) continue;
    const row: RequestRow = {
      id,
      at: str(r.at),
      turn: num(r.turn),
      model: str(r.model),
      sections: num(r.sections),
      tools: num(r.tools),
      bytes: num(r.bytes),
      usage: normalizeUsage(r.usage),
    };
    if (str(r.session)) row.session = str(r.session);
    if (str(r.origin)) row.origin = str(r.origin);
    if (str(r.status)) row.status = str(r.status);
    if (str(r.finish_reason)) row.finish_reason = str(r.finish_reason);
    if (str(r.error)) row.error = str(r.error);
    if (num(r.duration_ms)) row.duration_ms = num(r.duration_ms);
    if (bool(r.truncated)) row.truncated = true;
    requests.push(row);
  }
  return { requests, returned: num(b.returned) || requests.length };
}

export function parseEnvPayload(body: unknown): EnvPayload {
  const b = obj(body);
  const secrets: EnvSecret[] = [];
  for (const raw of list(b.secrets)) {
    const s = obj(raw);
    const kind = str(s.kind);
    if (kind) secrets.push({ kind, count: num(s.count) });
  }
  const modules: EnvModule[] = [];
  for (const raw of list(b.modules)) {
    const m = obj(raw);
    const name = str(m.name);
    if (!name) continue;
    const row: EnvModule = { name, tools: num(m.tools) };
    const commands = list(m.commands).filter((c): c is string => typeof c === "string");
    if (commands.length) row.commands = commands;
    modules.push(row);
  }
  return {
    boundary: str(b.boundary),
    boundary_source: str(b.boundary_source),
    workspace_root: str(b.workspace_root),
    trust: str(b.trust) || undefined,
    secrets,
    modules,
    commands: list(b.commands).filter((c): c is string => typeof c === "string"),
  };
}

/** the environment read's query: the panel always scopes it to its open session */
export function envQuery(session: string): string {
  const qs = new URLSearchParams();
  if (session) qs.set("session", session);
  return qs.toString();
}

export function captureQuery(session: string, limit: number): string {
  const qs = new URLSearchParams();
  if (session) qs.set("session", session);
  qs.set("limit", String(limit));
  return qs.toString();
}

// --- the verdict trail -------------------------------------------------------------

export const APPROVALS_PATH = "/developer/approvals";

/** how many verdicts the panel asks for (one chat rarely pauses more often) */
export const APPROVAL_PAGE = 50;

export interface ApprovalRow {
  ts: string;
  mode?: string;
  origin?: string;
  session?: string;
  tool: string;
  verdict: string;
  step?: string;
  /** the CLASS of decider: reviewer, human_card, manual, cache, detector, monitor */
  decided_by?: string;
  executed: boolean;
}

export interface ApprovalsPayload {
  approvals: ApprovalRow[];
  returned: number;
}

export function parseApprovalsPayload(body: unknown): ApprovalsPayload {
  const b = obj(body);
  const approvals: ApprovalRow[] = [];
  for (const raw of list(b.approvals)) {
    const a = obj(raw);
    const ts = str(a.ts);
    const tool = str(a.tool);
    const verdict = str(a.verdict);
    if (!ts && !tool && !verdict) continue;
    const row: ApprovalRow = { ts, tool, verdict, executed: bool(a.executed) };
    if (str(a.mode)) row.mode = str(a.mode);
    if (str(a.origin)) row.origin = str(a.origin);
    if (str(a.session)) row.session = str(a.session);
    if (str(a.step)) row.step = str(a.step);
    if (str(a.decided_by)) row.decided_by = str(a.decided_by);
    approvals.push(row);
  }
  return { approvals, returned: num(b.returned) || approvals.length };
}

export function approvalsQuery(session: string, limit: number): string {
  const qs = new URLSearchParams();
  if (session) qs.set("session", session);
  qs.set("limit", String(limit));
  return qs.toString();
}

/** the one sentence the view owes about the decider: a class, never a person */
export const DECIDER_NOTE =
  "the verdict record names the class of decider (reviewer, human_card, manual, cache, detector, monitor), never a person's name";

/** approvalText is the body of a marked tool call: what was decided, by which class, when */
export function approvalText(a: ApprovalRow): string {
  const lines = [
    `tool: ${a.tool || "not recorded"}`,
    `verdict: ${a.verdict || "not recorded"}`,
    `decided by: ${a.decided_by || "not recorded"}`,
    `decided at: ${a.ts || "not recorded"}`,
    `executed: ${a.executed ? "yes" : "no"}`,
  ];
  if (a.step) lines.push(`step: ${a.step}`);
  return lines.join("\n");
}

/** how many calls the panel asks for (the ring's own ceiling) */
export const CAPTURE_PAGE = 20;

/**
 * CAPTURE_WINDOW is the received view's page: the live ring's own bound (its header states
 * 64 captures). The bar must reach from the first call on record to the newest, so the
 * view asks for the whole window and the request log keeps its shorter page.
 */
export const CAPTURE_WINDOW = 64;

// --- rendering helpers -------------------------------------------------------------

export function formatBytes(n: number): string {
  if (!Number.isFinite(n) || n <= 0) return "0 B";
  if (n < 1024) return `${Math.round(n)} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / (1024 * 1024)).toFixed(1)} MB`;
}

/** the received view's section rows, in the builder's order, with the truncation marker */
export interface SectionRow {
  name: string;
  order: number;
  tokens: number;
  bytes: number;
  text: string;
  truncated: boolean;
  /** the mark has no earlier text to answer it: the text is not stored for this call */
  textMissing: boolean;
}

/** the plain line a part with no stored text shows, never an empty block */
export const TEXT_NOT_STORED = "the text is not stored for this call";

/**
 * sectionRows renders a capture's sections by the seat the builder gave each one. The
 * panel never guesses an order and never sorts the text: a part the wire did not send
 * leaves no row, and equal seats keep the build's own order (a stable sort).
 */
export function sectionRows(c: ModelCapture): SectionRow[] {
  return c.sections
    .map((s) => {
      const marked = s.text_same_as_previous === true;
      return {
        name: s.name,
        order: s.order,
        tokens: s.tokens,
        bytes: s.bytes,
        text: s.text,
        truncated: s.truncated === true,
        textMissing: marked && s.text === "",
      };
    })
    .sort((a, b) => a.order - b.order);
}

/** the body a part shows: its text, or the plain line when the text is not stored */
export function sectionText(s: Pick<SectionRow, "text" | "textMissing">): string {
  return s.textMissing ? TEXT_NOT_STORED : s.text;
}

/** the client-state key the received view's open parts ride: a remounted panel reopens them */
export const OPEN_PARTS_KEY = "omega.developer-open-parts";

/** parseOpenParts reads the stored open list. Anything else answers none open: a part
 *  starts closed until the reader opens it. */
export function parseOpenParts(raw: string | null): string[] {
  if (!raw) return [];
  try {
    const parsed: unknown = JSON.parse(raw);
    return list(parsed).filter((v): v is string => typeof v === "string");
  } catch {
    return [];
  }
}

/** toggleOpen flips one open key: a prompt part, a turn, or an entry inside a turn. */
export function toggleOpen(open: readonly string[], key: string): string[] {
  return open.includes(key) ? open.filter((n) => n !== key) : [...open, key];
}

// --- the history, grouped into turns -------------------------------------------------

/** the part whose text is the replayed chat (agent/loop's builder names it) */
export const HISTORY_PART = "history";

export type EntryKind =
  | "request"
  | "agent_response"
  | "tool_call"
  | "tool_response"
  | "pending"
  | "attachment"
  | "approval"
  | "raw";

/** one body inside the history part, as the [role] header names it */
export interface HistoryEntry {
  kind: EntryKind;
  text: string;
  /** a tool call carries the tool it asked for */
  tool?: string;
}

const ROLE_KIND: Record<string, EntryKind> = {
  user: "request",
  assistant: "agent_response",
  tool_result: "tool_response",
  pending: "pending",
  attachment: "attachment",
};

const TOOL_CALL_LINE = /^\[tool_call id=\S+ name=([^\]]+)\] ?(.*)$/;

/**
 * historyEntries splits the history part on the [role] headers the builder writes. The
 * bodies stay verbatim; only the header is consumed. A body's tool-call lines split off as
 * their own entries - a call is a thing the agent did, not prose.
 */
export function historyEntries(text: string): HistoryEntry[] {
  const marks: { role: string; head: number; start: number }[] = [];
  const re = /\n\[([a-z_]+)\]\n/g;
  for (let m = re.exec(text); m; m = re.exec(text)) {
    marks.push({ role: m[1]!, start: m.index, head: m.index + m[0].length });
  }
  if (!marks.length) {
    const raw = text.trim();
    return raw ? [{ kind: "raw", text: raw }] : [];
  }
  const out: HistoryEntry[] = [];
  for (let i = 0; i < marks.length; i++) {
    const kind = ROLE_KIND[marks[i]!.role];
    if (!kind) continue;
    const end = i + 1 < marks.length ? marks[i + 1]!.start : text.length;
    out.push(...splitToolCalls(kind, text.slice(marks[i]!.head, end).replace(/\n$/, "")));
  }
  return out;
}

function splitToolCalls(kind: EntryKind, body: string): HistoryEntry[] {
  if (kind !== "agent_response") return body ? [{ kind, text: body }] : [];
  const out: HistoryEntry[] = [];
  let prose: string[] = [];
  const flush = (): void => {
    const text = prose.join("\n").trim();
    if (text) out.push({ kind: "agent_response", text });
    prose = [];
  };
  for (const line of body.split("\n")) {
    const m = TOOL_CALL_LINE.exec(line);
    if (!m) {
      prose.push(line);
      continue;
    }
    flush();
    out.push({ kind: "tool_call", tool: m[1]!, text: (m[2] ?? "").trim() });
  }
  flush();
  return out;
}

export interface TurnEntry {
  key: string;
  kind: EntryKind;
  /** the entry's own name: "user request", "tool call shell.run", "waited for approval" */
  label: string;
  text: string;
  /** the first words, for the collapsed line */
  oneLine: string;
}

export interface Turn {
  number: number;
  /** the time of the call that carries this turn; "" when the record has no time for it */
  at: string;
  title: string;
  entries: TurnEntry[];
}

const ENTRY_LABEL: Record<EntryKind, string> = {
  request: "user request",
  agent_response: "agent response",
  tool_call: "tool call",
  tool_response: "tool response",
  pending: "pending call",
  attachment: "attachment",
  approval: "waited for approval",
  raw: "history text",
};

export function entryLabel(e: HistoryEntry): string {
  const base = ENTRY_LABEL[e.kind];
  return e.kind === "tool_call" && e.tool ? `${base} ${e.tool}` : base;
}

/** firstWords is the collapsed line: the body's first line, shortened */
export function firstWords(text: string, max = 60): string {
  const line = text.trim().split("\n")[0]?.trim() ?? "";
  return line.length > max ? `${line.slice(0, max)}...` : line;
}

export function turnKey(number: number): string {
  return `turn-${number}`;
}

function pushTurnEntry(turn: Turn, e: HistoryEntry): void {
  const seen = turn.entries.filter((x) => x.kind === e.kind).length + 1;
  turn.entries.push({
    key: `${turn.number}/${e.kind}-${seen}`,
    kind: e.kind,
    label: entryLabel(e),
    text: e.text.trim(),
    oneLine: firstWords(e.text),
  });
}

/**
 * captureRequests counts the requests the call's history holds: the chat turn the call was
 * made for. The loop's own `turn` field is the model-call round inside one run, reset on
 * every Run - never the chat's turn, and never read here.
 */
export function captureRequests(c: ModelCapture): number {
  const history = c.sections.find((s) => s.name === HISTORY_PART);
  if (!history) return 0;
  return (history.text.match(/\n\[user\]\n/g) ?? []).length;
}

/**
 * turnTimes dates each turn from the call that was made FOR it: a call whose history still
 * ends on its own request (nothing done for it yet) and holds N requests starts turn N. A
 * call that already answered, called a tool or read a result holds a turn older than itself,
 * so its time is not that turn's time and it dates nothing. A turn no call on record was
 * made for has no time, and the panel names it missing rather than borrowing one.
 */
export function turnTimes(captures: readonly ModelCapture[]): Map<number, string> {
  const out = new Map<number, string>();
  // the payload is oldest first, so the first call made for turn N holds its start
  for (const c of captures) {
    const history = c.sections.find((s) => s.name === HISTORY_PART);
    if (!history || lastRole(history.text) !== "user") continue;
    const n = captureRequests(c);
    if (n > 0 && !out.has(n)) out.set(n, c.at);
  }
  return out;
}

/** the last [role] header of a history part: the entry the call was made on */
function lastRole(text: string): string {
  let role = "";
  const re = /\n\[([a-z_]+)\]\n/g;
  for (let m = re.exec(text); m; m = re.exec(text)) role = m[1]!;
  return role;
}

/**
 * captureTurns groups one call's history into turns: a request opens a turn, everything the
 * agent did for it follows, and the call's own answer closes the last turn. The grouping
 * reads the roles already in the record - what the agent was told does not change. window
 * supplies each turn's time (turnTimes); a call shown alone has no window and no times.
 */
export function captureTurns(capture: ModelCapture, window: readonly ModelCapture[] = []): Turn[] {
  const history = capture.sections.find((s) => s.name === HISTORY_PART);
  const entries = history ? historyEntries(history.text) : [];
  const turns: Turn[] = [];
  for (const e of entries) {
    if (!turns.length || e.kind === "request") {
      turns.push({
        number: turns.length + 1,
        at: "",
        title: e.kind === "request" ? firstWords(e.text) : "",
        entries: [],
      });
    }
    pushTurnEntry(turns[turns.length - 1]!, e);
  }
  const answer = captureAnswer(capture);
  if (answer) {
    if (!turns.length) {
      turns.push({ number: 1, at: "", title: "", entries: [] });
    }
    // The answer splits exactly as a history body does: a call that answered with a tool
    // call closes its step with that call, not with an empty line.
    const closing = turns[turns.length - 1]!;
    for (const e of splitToolCalls("agent_response", answer)) pushTurnEntry(closing, e);
  }
  const times = turnTimes(window);
  for (const t of turns) t.at = times.get(t.number) ?? "";
  return turns;
}

/**
 * approvalTurn names the turn that was running when the verdict was written: the last call
 * on record that started before it, and that call's own request count - the chat turn, as
 * the panel numbers them. An approval is a pause inside the work of the agent, never a
 * message of its own.
 */
export function approvalTurn(ts: string, captures: readonly ModelCapture[]): number | null {
  const at = Date.parse(ts);
  if (Number.isNaN(at)) return null;
  let best: ModelCapture | null = null;
  let bestAt = Number.NEGATIVE_INFINITY;
  for (const c of captures) {
    const t = Date.parse(c.at);
    if (Number.isNaN(t) || t > at || t < bestAt) continue;
    best = c;
    bestAt = t;
  }
  if (!best) return null;
  return captureRequests(best) || null;
}

/** oldest first by the record's own time; a row with no readable time sorts last */
function byRecordedTime(a: ApprovalRow, b: ApprovalRow): number {
  const x = Date.parse(a.ts);
  const y = Date.parse(b.ts);
  if (Number.isNaN(x)) return Number.isNaN(y) ? 0 : 1;
  if (Number.isNaN(y)) return -1;
  return x - y;
}

/**
 * attachApprovals puts each verdict inside the turn that was running, ahead of that turn's
 * closing answer (a step that closed with a tool call keeps the pause after the call). A
 * verdict for a turn this view does not hold is counted, never silently dropped.
 */
export function attachApprovals(
  turns: readonly Turn[],
  approvals: readonly ApprovalRow[],
  captures: readonly ModelCapture[],
): { turns: Turn[]; unattached: number } {
  const out = turns.map((t) => ({ ...t, entries: [...t.entries] }));
  const byNumber = new Map(out.map((t) => [t.number, t] as const));
  let unattached = 0;
  // a replay runs forward, so two pauses in one turn read oldest first whatever order the
  // route handed them in; a row with no readable time sorts last
  for (const a of [...approvals].sort(byRecordedTime)) {
    const n = approvalTurn(a.ts, captures);
    const turn = n === null ? undefined : byNumber.get(n);
    if (!turn) {
      unattached += 1;
      continue;
    }
    const entry: TurnEntry = {
      key: `${turn.number}/approval-${turn.entries.filter((e) => e.kind === "approval").length + 1}`,
      kind: "approval",
      label: ENTRY_LABEL.approval,
      text: approvalText(a),
      oneLine: `${a.decided_by || "decider not recorded"} at ${a.ts || "time not recorded"}`,
    };
    const last = turn.entries[turn.entries.length - 1];
    if (last && last.kind === "agent_response") turn.entries.splice(turn.entries.length - 1, 0, entry);
    else turn.entries.push(entry);
  }
  return { turns: out, unattached };
}

/** the ruled default: only the last turn is open, with its request and answer inside it */
export function defaultOpenKeys(turns: readonly Turn[]): string[] {
  const last = turns[turns.length - 1];
  if (!last) return [];
  const keys = [turnKey(last.number)];
  for (const e of last.entries) {
    if (e.kind === "request" || e.kind === "agent_response") keys.push(e.key);
  }
  return keys;
}

/** one step of the call bar: the call's seat in the replay and how many calls it spans */
export interface CallPosition {
  /** zero-based seat of the shown call */
  index: number;
  /** calls on record for this chat */
  total: number;
}

export function callPosition(p: CapturesPayload, id: string): CallPosition {
  const total = p.captures.length;
  const i = p.captures.findIndex((c) => c.id === id);
  return { index: i < 0 ? Math.max(0, total - 1) : i, total };
}

/** the bar's own words: "call 3 of 12" */
export function callBarLabel(pos: CallPosition): string {
  if (pos.total <= 0) return "no calls on record";
  return `call ${pos.index + 1} of ${pos.total}`;
}

/** stepCall answers the neighbouring call's id, clamped at both ends of the replay */
export function stepCall(p: CapturesPayload, id: string, delta: number): string {
  if (!p.captures.length) return "";
  const { index, total } = callPosition(p, id);
  const next = Math.min(total - 1, Math.max(0, index + delta));
  return p.captures[next]!.id;
}

/**
 * windowNote names what the replay does NOT hold. The ring keeps the newest 64 calls: a
 * chat longer than that must say so rather than open on a silent gap. A call whose history
 * already holds more than the first request proves the earlier calls fell out of the ring.
 */
export function windowNote(captures: readonly ModelCapture[]): string {
  if (!captures.length) return "";
  const notes: string[] = [];
  if (captures.length >= CAPTURE_WINDOW) {
    notes.push(`${captures.length} calls on record (the live window)`);
  }
  const oldestTurn = captureRequests(captures[0]!);
  if (oldestTurn > 1) {
    notes.push(`earlier calls are not on record: the oldest call held is in turn ${oldestTurn}`);
  }
  return notes.join(" · ");
}

/** the answer this call produced, "" when the response half carries none */
export function captureAnswer(c: ModelCapture): string {
  return c.answer ?? "";
}

/** isNewest reports whether the shown call is the last one the payload carries. */
export function isNewest(p: CapturesPayload, id: string): boolean {
  return p.captures.length > 0 && p.captures[p.captures.length - 1]!.id === id;
}

/** the received view's one-line total: estimated per section, model-reported at the end */
export function captureTotals(c: ModelCapture): string {
  const estimated = c.sections.reduce((sum, s) => sum + s.tokens, 0);
  const parts = [`~${estimated} tokens by section`, formatBytes(c.bytes)];
  if (c.usage && (c.usage.prompt_tokens || c.usage.completion_tokens)) {
    const pct = cachedShare(c.usage);
    const share = pct === null ? "" : ` (${pct}% cached)`;
    parts.push(`${c.usage.prompt_tokens} prompt / ${c.usage.completion_tokens} completion reported${share}`);
  }
  if (c.truncated) parts.push("live copy bounded at 256 KB");
  return parts.join(" · ");
}

/** one step row: a tool call or its result, as TODAY's ring carries it */
export interface StepRow {
  seq: number;
  time: string;
  tool: string;
  level: string;
  summary: string;
  error?: string;
  duration_ms?: number;
}

export function stepRows(events: readonly ObservatoryEvent[]): StepRow[] {
  const rows: StepRow[] = [];
  for (const e of events) {
    if (e.type !== "tool_call" && e.type !== "tool_result") continue;
    const row: StepRow = {
      seq: e.seq,
      time: e.time,
      tool: e.tool || "unknown",
      level: e.level,
      summary: e.summary,
    };
    if (e.error) row.error = e.error;
    if (e.duration_ms !== undefined) row.duration_ms = e.duration_ms;
    rows.push(row);
  }
  return rows;
}

/** one labeled field of a step: a value the record carries, or the missing marker */
export interface StepField {
  label: string;
  value: string;
  missing: boolean;
}

/** stepFields renders what the step record carries and NAMES what it does not. */
export function stepFields(row: StepRow): StepField[] {
  const fields: StepField[] = [
    { label: "tool", value: row.tool, missing: false },
    { label: "result", value: row.summary || "-", missing: false },
    { label: "duration", value: row.duration_ms !== undefined ? `${row.duration_ms}ms` : NOT_RECORDED, missing: row.duration_ms === undefined },
  ];
  if (row.error) fields.push({ label: "error", value: row.error, missing: false });
  for (const missing of STEP_MISSING_FIELDS) {
    fields.push({ label: missing, value: NOT_RECORDED, missing: true });
  }
  return fields;
}

/** the request log's status word: what came back, not what was asked */
export function requestStatus(r: RequestRow): string {
  if (r.status === "error") return r.error || "error";
  if (r.status) return r.status;
  return "no response recorded";
}

/** envRows flattens the environment check for display. Secret KINDS and counts only. */
export interface EnvRow {
  label: string;
  value: string;
}

export function secretSummary(secrets: readonly EnvSecret[]): string {
  if (!secrets.length) return "none visible to a command";
  return secrets.map((s) => `${s.kind} x${s.count}`).join(", ");
}

export function envRows(env: EnvPayload): EnvRow[] {
  const boundary = env.boundary || "unknown";
  const rows: EnvRow[] = [
    {
      label: "workspace boundary",
      value: env.boundary_source ? `${boundary} (${env.boundary_source})` : boundary,
    },
    {
      label: "workspace root",
      value: env.workspace_root || "none (no AGENTS.md above this directory)",
    },
    { label: "trust", value: env.trust || "not declared" },
    { label: "secrets visible", value: secretSummary(env.secrets) },
  ];
  for (const m of env.modules) {
    const commands = m.commands?.length ? ` - ${m.commands.join(" ")}` : "";
    rows.push({ label: `module: ${m.name}`, value: `${m.tools} tool(s)${commands}` });
  }
  rows.push({
    label: "commands",
    value: env.commands.length ? env.commands.join(" ") : "none",
  });
  return rows;
}

/** the panel's read-error sentence, distinct per route */
export function describePanelError(path: string, status: number): string {
  if (status === 404) {
    return `${path}: 404 - the developer module is not loaded`;
  }
  return `GET ${path}: ${status}`;
}

// --- the trace: the steps of one run as spans on one time axis ----------------------
//
// The trace reads the session's TRANSCRIPT (GET /sessions/<id>/transcript), the record
// the backend builds in wire order: thinking, message, tool_call and tool_result items,
// each with its own timing. A run is the stretch from a user request to the next one; the
// run picked is the one that holds the picked capture (the call the panel follows).
//
// What each span's numbers are, and where they come from:
//   model call  - start = the call's first phase, end = its message stamp
//                 (a = message.time - response_ms - thinking_ms, b = message.time)
//   thinking    - duration = thinking_ms; it ends when the response phase began
//                 (message.time - response_ms), so its start is that minus thinking_ms
//   tool call   - start = the call's dispatch stamp (the assistant row's stamp, sent as
//                 the item's time), end = the result item's stamp; a call whose result has
//                 not landed ends at now, from its elapsed_ms
//   wait for an approval - start = the call's dispatch stamp, end = the verdict's ts
//                 (the gate is consulted before the tool's own clock starts)
//   agent handed work (delegate.task) - its children are the child session's own steps,
//                 read from that session's transcript and placed on the same clock
// No start or duration is invented: a step whose stamp the record does not carry leaves
// the bar out and the view names the run's steps it could not place.

/** GET /sessions/<id>/transcript and GET /sessions share one prefix */
export const SESSIONS_PATH = "/sessions";

export function transcriptPath(session: string): string {
  return `${SESSIONS_PATH}/${encodeURIComponent(session)}/transcript`;
}

/** how many delegate children one trace reads (a run hands off a handful at most) */
export const TRACE_CHILD_CAP = 8;

/** the line a run with no placeable step shows */
export const TRACE_EMPTY = "no steps of this run are on record yet";

/** one transcript item, as GET /sessions/<id>/transcript sends it (the fields a trace reads) */
export interface TraceItem {
  kind: string;
  id?: string;
  time?: string;
  response_ms?: number;
  thinking_ms?: number;
  elapsed_ms?: number;
  running?: boolean;
  started_at?: string;
  tool_call?: { id?: string; name?: string };
  tool_call_id?: string;
  is_error?: boolean;
  gate?: string;
}

export interface TranscriptPayload {
  items: TraceItem[];
  running: boolean;
}

const optNum = (v: unknown): number | undefined =>
  typeof v === "number" && Number.isFinite(v) ? v : undefined;

export function normalizeTranscriptItem(raw: unknown): TraceItem | null {
  const it = obj(raw);
  const kind = str(it.kind);
  if (!kind) return null;
  const out: TraceItem = { kind };
  if (str(it.id)) out.id = str(it.id);
  if (str(it.time)) out.time = str(it.time);
  const resp = optNum(it.response_ms);
  if (resp !== undefined) out.response_ms = resp;
  const think = optNum(it.thinking_ms);
  if (think !== undefined) out.thinking_ms = think;
  const elapsed = optNum(it.elapsed_ms);
  if (elapsed !== undefined) out.elapsed_ms = elapsed;
  if (bool(it.running)) out.running = true;
  if (str(it.started_at)) out.started_at = str(it.started_at);
  const tc = obj(it.tool_call);
  if (str(tc.name) || str(tc.id)) {
    out.tool_call = { id: str(tc.id), name: str(tc.name) };
  }
  if (str(it.tool_call_id)) out.tool_call_id = str(it.tool_call_id);
  if (bool(it.is_error)) out.is_error = true;
  if (str(it.gate)) out.gate = str(it.gate);
  return out;
}

export function parseTranscriptPayload(body: unknown): TranscriptPayload {
  const b = obj(body);
  const items: TraceItem[] = [];
  for (const raw of list(b.items)) {
    const it = normalizeTranscriptItem(raw);
    if (it) items.push(it);
  }
  return { items, running: bool(b.running) };
}

/** one session row of GET /sessions: what a delegate child lookup reads */
export interface TraceSessionRow {
  id: string;
  delegate_parent?: string;
  label?: string;
  created_at?: string;
}

export function parseSessionsPayload(body: unknown): TraceSessionRow[] {
  const out: TraceSessionRow[] = [];
  for (const raw of list(body)) {
    const s = obj(raw);
    const id = str(s.id);
    if (!id) continue;
    const row: TraceSessionRow = { id };
    if (str(s.delegate_parent)) row.delegate_parent = str(s.delegate_parent);
    if (str(s.label)) row.label = str(s.label);
    if (str(s.created_at)) row.created_at = str(s.created_at);
    out.push(row);
  }
  return out;
}

/** the sessions handed work by this chat, oldest first, capped */
export function delegateChildren(
  rows: readonly TraceSessionRow[],
  session: string,
): TraceSessionRow[] {
  if (!session) return [];
  return rows
    .filter((r) => r.delegate_parent === session)
    .sort((a, b) => (isoMs(a.created_at) ?? 0) - (isoMs(b.created_at) ?? 0))
    .slice(0, TRACE_CHILD_CAP);
}

/** the kind of a step: the colour of its bar */
export type SpanKind = "model" | "thinking" | "tool" | "approval" | "delegate";

/** where a click on a bar goes in the view "received" */
export interface TraceRowLink {
  call: string;
  /** the open key of the turn entry, when the step has one */
  key?: string;
}

/** one span, as the waterfall of the kit takes it */
export interface WaterfallSpan {
  value: string;
  label: string;
  start: number;
  duration: number;
  kind: SpanKind;
  children?: WaterfallSpan[];
  row?: TraceRowLink;
}

/** one delegate child: its session row and its transcript */
export interface TraceChild {
  session: string;
  label: string;
  items: readonly TraceItem[];
}

export interface TraceInput {
  /** the capture the panel follows: it names the run */
  capture?: ModelCapture;
  /** every capture on record, oldest first (row links read their turns) */
  captures: readonly ModelCapture[];
  /** the verdict trail of the chat (row links and waits) */
  approvals: readonly ApprovalRow[];
  /** the session's transcript items */
  items: readonly TraceItem[];
  /** the sessions this chat handed work to, with their transcripts */
  children?: readonly TraceChild[];
  /** the clock now, for a step still running */
  now: number;
}

/** the delegate tool whose call is the handed-off agent */
export const DELEGATE_TOOL = "delegate.task";

export function isoMs(stamp: string | undefined): number | null {
  if (!stamp) return null;
  const t = Date.parse(stamp);
  return Number.isNaN(t) ? null : t;
}

/**
 * traceRunItems picks the run that holds the call at `at` (ms): the stretch from the last
 * user request at or before it to the next request. No stamp takes the newest run.
 */
export function traceRunItems(items: readonly TraceItem[], at: number | null): TraceItem[] {
  if (!items.length) return [];
  const users: number[] = [];
  for (let i = 0; i < items.length; i += 1) {
    if (items[i]!.kind === "user") users.push(i);
  }
  if (!users.length) return [...items];
  let start = users[0]!;
  if (at === null) {
    start = users[users.length - 1]!;
  } else {
    let found = -1;
    for (const i of users) {
      const t = isoMs(items[i]!.time);
      if (t !== null && t <= at) found = i;
    }
    if (found >= 0) start = found;
  }
  let end = items.length;
  for (const i of users) {
    if (i > start) {
      end = i;
      break;
    }
  }
  return items.slice(start, end);
}

interface CallRec {
  id: string;
  name: string;
  start: number | null;
  end: number | null;
  elapsed: number;
}

interface GroupRec {
  stamp: number | null;
  thinkMs: number;
  thinkEnd: number | null;
  messageTime: number | null;
  responseMs: number;
  calls: CallRec[];
  /** the end stamp of the step before this call: where a call with no text or thinking began */
  enterPrev: number | null;
}

/** groupEnd is when the group's answer closed: its message, else its thinking, else its stamp */
function groupEnd(g: GroupRec): number | null {
  return g.messageTime ?? g.thinkEnd ?? g.stamp;
}

/** the thinking phase ends where the response phase began: the call's text stamp less its response */
function thinkingEndOf(g: GroupRec): number | null {
  if (g.messageTime !== null) return g.messageTime - g.responseMs;
  return g.thinkEnd;
}

/** spansOfGroups turns the run's ordered groups into the span tree (absolute ms) */
function spansOfGroups(
  slice: readonly TraceItem[],
  now: number,
): {
  spans: WaterfallSpan[];
  calls: Map<string, { span: WaterfallSpan; start: number | null; end: number | null; name: string }>;
} {
  const groups: GroupRec[] = [];
  const byId = new Map<string, GroupRec>();
  const callsById = new Map<string, CallRec>();
  let current: GroupRec | null = null;
  let prevEnd: number | null = null;

  const groupFor = (id: string): GroupRec => {
    if (id && byId.has(id)) return byId.get(id)!;
    const g: GroupRec = {
      stamp: null,
      thinkMs: 0,
      thinkEnd: null,
      messageTime: null,
      responseMs: 0,
      calls: [],
      enterPrev: prevEnd,
    };
    if (id) byId.set(id, g);
    groups.push(g);
    current = g;
    return g;
  };

  for (const it of slice) {
    switch (it.kind) {
      case "user": {
        const t = isoMs(it.time);
        if (t !== null) prevEnd = Math.max(prevEnd ?? t, t);
        break;
      }
      case "thinking": {
        const ms = it.thinking_ms ?? (it.running ? (it.elapsed_ms ?? 0) : 0);
        if (ms <= 0) break;
        const g = groupFor(it.id ?? "");
        g.thinkMs = ms;
        // a reasoning phase still running has no stamp yet: it is at the clock now
        g.thinkEnd = isoMs(it.time) ?? (it.running ? now : null);
        if (g.stamp === null) g.stamp = isoMs(it.time);
        break;
      }
      case "message": {
        const ms = it.response_ms ?? (it.running ? (it.elapsed_ms ?? 0) : 0);
        // a response still running ends at the clock now
        const t = isoMs(it.time) ?? (it.running && ms > 0 ? now : null);
        if (ms <= 0 && t === null) break;
        const g = groupFor(it.id ?? "");
        g.responseMs = ms;
        g.messageTime = t;
        if (g.stamp === null) g.stamp = t;
        if (t !== null) prevEnd = Math.max(prevEnd ?? t, t);
        break;
      }
      case "tool_call": {
        const id = it.tool_call?.id ?? "";
        const name = it.tool_call?.name || "tool";
        const at = isoMs(it.time) ?? isoMs(it.started_at) ?? null;
        // one assistant answer is one group: its text and thinking share the row id the
        // transcript stamps on them. A live record (no id) carries its calls after its own
        // text; a call that starts after the open group closed opens the next call.
        let g: GroupRec;
        if (id && byId.has(id)) {
          g = byId.get(id)!;
        } else if (
          current !== null &&
          (at === null || groupEnd(current) === null || at <= groupEnd(current)!)
        ) {
          g = current;
        } else {
          g = groupFor(id);
        }
        const start = at ?? g.stamp;
        const rec: CallRec = { id, name, start, end: null, elapsed: it.elapsed_ms ?? 0 };
        if (g.stamp === null) g.stamp = start;
        g.calls.push(rec);
        if (id) callsById.set(id, rec);
        break;
      }
      case "tool_result": {
        const callId = it.tool_call_id ?? "";
        const rec = callsById.get(callId);
        if (!rec) break;
        const t = isoMs(it.time) ?? null;
        rec.end = t;
        if (it.elapsed_ms !== undefined) rec.elapsed = it.elapsed_ms;
        if (t !== null) prevEnd = Math.max(prevEnd ?? t, t);
        break;
      }
      default:
        break;
    }
  }

  const spans: WaterfallSpan[] = [];
  const callSpans = new Map<string, { span: WaterfallSpan; start: number | null; end: number | null; name: string }>();
  let seq = 0;

  for (const g of groups) {
    const responseStart = g.messageTime !== null ? g.messageTime - g.responseMs : null;
    const thinkEnd = thinkingEndOf(g);
    const thinkStart = g.thinkMs > 0 && thinkEnd !== null ? thinkEnd - g.thinkMs : null;
    const firstCall = g.calls[0]?.start ?? null;
    // a call with text or thinking starts at its first phase; a call that answered with a
    // tool call alone began where the step before it ended (the request, the last result)
    const fallbackStart =
      g.enterPrev !== null && (g.stamp === null || g.enterPrev <= g.stamp) ? g.enterPrev : g.stamp;
    const start = thinkStart ?? responseStart ?? fallbackStart ?? firstCall;
    const end = g.messageTime ?? thinkEnd ?? g.stamp ?? firstCall;
    if (start === null || end === null) continue;
    const modelSpan: WaterfallSpan = {
      value: `call-${(seq += 1)}`,
      label: "model call",
      kind: "model",
      start,
      duration: Math.max(0, end - start),
    };
    const kids: WaterfallSpan[] = [];
    if (thinkStart !== null && g.thinkMs > 0) {
      kids.push({
        value: `think-${(seq += 1)}`,
        label: "thinking",
        kind: "thinking",
        start: thinkStart,
        duration: g.thinkMs,
      });
    }
    for (const call of g.calls) {
      const callStartAt = call.start;
      if (callStartAt === null) continue;
      let callEnd = call.end;
      if (callEnd === null) {
        // a call whose result has not landed: its own elapsed reading ends it
        callEnd = call.elapsed > 0 ? callStartAt + call.elapsed : now;
      }
      const span: WaterfallSpan = {
        value: `tool-${(seq += 1)}`,
        label: `tool call - ${call.name}`,
        kind: call.name === DELEGATE_TOOL ? "delegate" : "tool",
        start: callStartAt,
        duration: Math.max(0, callEnd - callStartAt),
      };
      kids.push(span);
      callSpans.set(call.id || span.value, { span, start: callStartAt, end: callEnd, name: call.name });
    }
    if (kids.length) modelSpan.children = kids;
    spans.push(modelSpan);
  }
  return { spans, calls: callSpans };
}

/** the bar of a wait for approval: from the call's dispatch to the verdict's stamp */
function waitSpan(
  value: string,
  callStart: number,
  verdictMs: number,
): WaterfallSpan {
  return {
    value,
    label: "wait for approval",
    kind: "approval",
    start: callStart,
    duration: Math.max(0, verdictMs - callStart),
  };
}

/**
 * traceSpans turns one run's steps into the span tree the waterfall draws. `start` and
 * `duration` are milliseconds on the run's own axis (0 = the earliest step).
 */
export function traceSpans(input: TraceInput): WaterfallSpan[] {
  const { capture, captures, approvals, items, children = [], now } = input;
  if (!items.length) return [];
  const slice = traceRunItems(items, capture ? isoMs(capture.at) : null);
  if (!slice.length) return [];

  const { spans, calls: callIndex } = spansOfGroups(slice, now);
  if (!spans.length) return [];

  // verdicts: each row lands in the tool call it gated (same tool, inside its window)
  let waitSeq = 0;
  for (const a of approvals) {
    const ts = isoMs(a.ts);
    if (ts === null) continue;
    let target: { span: WaterfallSpan; start: number | null; end: number | null; name: string } | null = null;
    for (const c of callIndex.values()) {
      if (c.start === null || c.end === null) continue;
      if (c.name !== a.tool) continue;
      if (ts < c.start || ts > c.end) continue;
      if (!target || (c.start ?? 0) > (target.start ?? 0)) target = c;
    }
    if (!target) continue;
    const w = waitSpan(`wait-${(waitSeq += 1)}`, target.start!, ts);
    target.span.children = [...(target.span.children ?? []), w];
  }

  // handed-off agents: the child's own steps become the delegate call's children
  if (children.length) {
    let childSeq = 0;
    for (const c of callIndex.values()) {
      if (c.name !== DELEGATE_TOOL) continue;
      const child = children[childSeq];
      if (!child) break;
      childSeq += 1;
      const childSlice = traceRunItems(child.items, null);
      const built = spansOfGroups(childSlice, now);
      if (!built.spans.length) continue;
      prefixValues(built.spans, `child-${childSeq}-`);
      c.span.children = [...(c.span.children ?? []), ...built.spans];
    }
  }

  // where a click opens a row in the view "received"
  const turnCache = new Map<string, Turn[]>();
  const turnsOf = (c: ModelCapture): Turn[] => {
    let t = turnCache.get(c.id);
    if (!t) {
      t = attachApprovals(captureTurns(c, captures), approvals, captures).turns;
      turnCache.set(c.id, t);
    }
    return t;
  };
  const callAt = (ms: number): ModelCapture | undefined => {
    let best: ModelCapture | undefined;
    for (const c of captures) {
      const t = isoMs(c.at);
      if (t !== null && t <= ms) best = c;
    }
    return best ?? captures[0];
  };
  const entryLink = (c: ModelCapture, match: (e: TurnEntry) => boolean): TraceRowLink => {
    const turns = turnsOf(c);
    for (let i = turns.length - 1; i >= 0; i -= 1) {
      const entries = turns[i]!.entries;
      for (let j = entries.length - 1; j >= 0; j -= 1) {
        if (match(entries[j]!)) return { call: c.id, key: entries[j]!.key };
      }
    }
    return { call: c.id };
  };

  const linkAll = (list: WaterfallSpan[]): void => {
    for (const s of list) {
      if (s.kind === "model" && captures.length) {
        // the capture whose call window ends on this model span's end
        const end = s.start + s.duration;
        let best: ModelCapture | undefined;
        let gap = Number.POSITIVE_INFINITY;
        for (const c of captures) {
          const t = isoMs(c.at);
          if (t === null || !c.duration_ms) continue;
          const d = Math.abs(t + c.duration_ms - end);
          if (d < gap) {
            gap = d;
            best = c;
          }
        }
        const c = best ?? callAt(s.start);
        if (c) s.row = { call: c.id };
      } else if (s.kind === "thinking") {
        const c = callAt(s.start);
        if (c) s.row = { call: c.id };
      } else if (s.kind === "tool" || s.kind === "delegate") {
        const c = callAt(s.start);
        if (!c) continue;
        const name = s.label.replace(/^tool call - /, "");
        s.row = entryLink(c, (e) => e.kind === "tool_call" && e.label === `tool call ${name}`);
      } else if (s.kind === "approval") {
        const ts = s.start + s.duration;
        const c = callAt(ts);
        if (!c) continue;
        s.row = entryLink(c, (e) => e.kind === "approval");
      }
      if (s.children?.length) {
        // only the parent run's own spans link; a child session's steps belong to the child
        if (s.kind !== "delegate") linkAll(s.children);
      }
    }
  };
  linkAll(spans);

  return normalizeAxis(spans);
}

/** prefixValues keeps a child session's span ids unique in the parent's tree */
function prefixValues(spans: WaterfallSpan[], prefix: string): void {
  for (const s of spans) {
    s.value = `${prefix}${s.value}`;
    if (s.children?.length) prefixValues(s.children, prefix);
  }
}

/** normalizeAxis puts the run on a zero-based axis: the earliest step starts at 0 */
function normalizeAxis(spans: WaterfallSpan[]): WaterfallSpan[] {
  let min = Number.POSITIVE_INFINITY;
  const walk = (list: WaterfallSpan[]): void => {
    for (const s of list) {
      if (s.start < min) min = s.start;
      if (s.children?.length) walk(s.children);
    }
  };
  walk(spans);
  if (!Number.isFinite(min)) min = 0;
  const shift = (list: WaterfallSpan[]): WaterfallSpan[] =>
    list.map((s) => ({
      ...s,
      start: Math.max(0, s.start - min),
      ...(s.children?.length ? { children: shift(s.children) } : {}),
    }));
  return shift(spans);
}

/** flatSpans lists every span of the tree, parents first */
export function flatSpans(spans: readonly WaterfallSpan[]): WaterfallSpan[] {
  const out: WaterfallSpan[] = [];
  const walk = (list: readonly WaterfallSpan[]): void => {
    for (const s of list) {
      out.push(s);
      if (s.children?.length) walk(s.children);
    }
  };
  walk(spans);
  return out;
}

/** the range the axis shows: [0, latest end], never an empty stretch */
export function traceRange(spans: readonly WaterfallSpan[]): [number, number] {
  let end = 0;
  for (const s of flatSpans(spans)) end = Math.max(end, s.start + s.duration);
  return [0, Math.max(1, end)];
}
