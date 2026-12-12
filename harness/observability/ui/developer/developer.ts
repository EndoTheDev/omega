// omega webui: the developer panel's PURE half, DOM-free so the node suite can pin it
// (webui/test/developer.test.ts). Four read-only views over the observability capsule:
//
//   GET /observability/captures?session=&limit= -> {source, captures, buffered, capacity}
//   GET /observability/requests?session=&limit= -> {requests, returned}
//   GET /observability/env?session=            -> {boundary, boundary_source, workspace_root, trust, secrets, modules, commands}
//
// plus the tab's step view, which reads the existing event ring (GET /observability/events)
// and shows TODAY's step fields. A field the step record does not carry is rendered as
// "not recorded yet" - never invented, never silently hidden.
//
// The panel is read-only by construction: every function here formats a GET payload and
// nothing else. The capture that feeds it is always on; the Settings switch only shows or
// hides the panel.

import type { ObservatoryEvent } from "../rows";

export const CAPTURES_PATH = "/observability/captures";
export const REQUESTS_PATH = "/observability/requests";
export const ENV_PATH = "/observability/env";

/** the client-state knob the Settings switch writes (prefix "developer." is client state) */
export const DEVELOPER_PANEL_KNOB = "developer.panel";

export const VIEWS = ["received", "steps", "requests", "env"] as const;
export type DeveloperView = (typeof VIEWS)[number];

export const VIEW_LABELS: Record<DeveloperView, string> = {
  received: "received",
  steps: "step details",
  requests: "request log",
  env: "environment",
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
  truncated?: boolean;
}

export interface CaptureUsage {
  prompt_tokens: number;
  completion_tokens: number;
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
  return {
    name,
    order: num(s.order),
    tokens: num(s.tokens),
    bytes: num(s.bytes),
    text: str(s.text),
    truncated: bool(s.truncated) || undefined,
  };
}

export function normalizeUsage(raw: unknown): CaptureUsage {
  const u = obj(raw);
  return { prompt_tokens: num(u.prompt_tokens), completion_tokens: num(u.completion_tokens) };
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
}

/**
 * sectionRows renders a capture's sections by the seat the builder gave each one. The
 * panel never guesses an order and never sorts the text: a part the wire did not send
 * leaves no row, and equal seats keep the build's own order (a stable sort).
 */
export function sectionRows(c: ModelCapture): SectionRow[] {
  return c.sections
    .map((s) => ({
      name: s.name,
      order: s.order,
      tokens: s.tokens,
      bytes: s.bytes,
      text: s.text,
      truncated: s.truncated === true,
    }))
    .sort((a, b) => a.order - b.order);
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

/** toggleOpenPart opens or closes one part and answers the next stored list. */
export function toggleOpenPart(open: readonly string[], name: string): string[] {
  return open.includes(name) ? open.filter((n) => n !== name) : [...open, name];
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
 * chat longer than that must say so rather than open on a silent gap.
 */
export function windowNote(captures: readonly ModelCapture[]): string {
  if (!captures.length) return "";
  const notes: string[] = [];
  if (captures.length >= CAPTURE_WINDOW) {
    notes.push(`${captures.length} calls on record (the live window)`);
  }
  const first = captures[0]!.turn;
  if (first > 1) {
    notes.push(`earlier calls are not on record: the oldest call held is turn ${first}`);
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
    parts.push(`${c.usage.prompt_tokens} prompt / ${c.usage.completion_tokens} completion reported`);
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
    return `${path}: 404 - the observability module is not loaded`;
  }
  return `GET ${path}: ${status}`;
}
