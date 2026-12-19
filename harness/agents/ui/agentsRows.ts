import { rowStatus, type OmegaWakeRow } from "./wakeRows.ts";

// the row is SECRET-FREE (agent/configedit.go): an agent names a provider INSTANCE,
// never a type, host or key.
export interface OmegaAgent {
  name: string;
  dir: string;
  description?: string;
  provider_instance?: string;
  model_name?: string;
  /** normal or one-tool - the run's tool list; absent reads normal. */
  mode?: string;
  /** per-feature overrides: absent (or a feature absent) means on. */
  switches?: Record<string, boolean>;
  /** the closed feature-name vocabulary the host serves on every row. */
  features?: readonly string[];
  toggles?: readonly string[];
  skills_allow?: readonly string[];
  inherits?: readonly string[];
  skill_count: number;
  skills?: readonly string[];
  memory_size: number;
  soul_size?: number;
  session_count: number;
  last_activity?: string;
  canonical_session_id?: string;
  last_report?: string;
  last_report_at?: string;
  wake?: boolean;
}

export interface OmegaAgentSession {
  id: string;
  label?: string;
  agent?: string;
  created_at?: string;
  updated_at?: string;
  message_count?: number;
  /** the wire row is a core.Session: the same row flags the main list carries. */
  pinned?: boolean;
  archived?: boolean;
  running?: boolean;
}

/** the model is the row's headline (the knob agents are created for); the default agent carries "(home config)" so an empty model_name never renders blank. */
export function agentModelText(a: OmegaAgent): string {
  return a.model_name || (a.name === "default" ? "(home config)" : "");
}

/** honest memory display: 0 = no memory written yet, never "0b". */
export function agentMemoryText(a: OmegaAgent): string {
  if (!a.memory_size) return "-";
  if (a.memory_size < 1024) return `${a.memory_size}b`;
  return `${Math.round(a.memory_size / 1024)}kb`;
}

export function agentDescriptionText(a: OmegaAgent): string {
  return a.description || "";
}

export function agentSkillsText(a: OmegaAgent): string {
  const names = a.skills ?? [];
  return names.length ? names.join(", ") : "";
}

export function agentsListIsEmpty(profiles: readonly OmegaAgent[]): boolean {
  return profiles.length === 0;
}

/** the same label rule the sessions sidebar uses: label, else a short id. */
export function agentSessionTitle(s: OmegaAgentSession): string {
  return s.label || s.id.slice(0, 12) + "...";
}

export function agentProviderText(a: OmegaAgent): string {
  if (a.provider_instance) return a.provider_instance;
  return a.name === "default" ? "(home config)" : "(main's provider)";
}

export function agentDetailLines(a: OmegaAgent): string[] {
  return [
    `model: ${agentModelText(a) || "-"}`,
    `provider: ${agentProviderText(a)}`,
    `dir: ${a.dir}`,
    `skills: ${agentSkillsText(a) || "none"}`,
    `memory: ${agentMemoryText(a)}`,
    `last activity: ${a.last_activity || "-"}`,
  ];
}

/** no wake row = no status; the live dot is off only for "sleeping" (rowStatus owns the word). */
export function agentStatusFor(
  c: OmegaWakeRow | null,
): { on: boolean; label: string } | undefined {
  if (!c) return undefined;
  const label = rowStatus(c);
  return { on: label !== "sleeping", label };
}

/** the default agent can never be disabled: the fold is filtered of it on display, so a stale persisted entry never renders. */
export const DefaultAgentName = "default";

export function agentIsMain(a: Pick<OmegaAgent, "name">): boolean {
  return a.name === DefaultAgentName;
}

/** zero is honest ("no sessions"), never "0 sessions" dressed up as activity. */
export function agentSessionCountText(n: number): string {
  if (!Number.isFinite(n) || n <= 0) return "no sessions";
  return n === 1 ? "1 session" : `${n} sessions`;
}

/** empty for a missing/unparseable stamp; a future stamp (clock skew) reads "just now", never a negative age. */
export function agentActivityText(iso?: string, now: Date = new Date()): string {
  if (!iso) return "";
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return "";
  const secs = Math.floor((now.getTime() - t) / 1000);
  if (secs < 60) return "just now";
  const mins = Math.floor(secs / 60);
  if (mins < 60) return `${mins}m ago`;
  const hours = Math.floor(mins / 60);
  if (hours < 24) return `${hours}h ago`;
  const days = Math.floor(hours / 24);
  if (days < 30) return `${days}d ago`;
  return iso.slice(0, 10);
}

export function agentRosterSubtitle(a: OmegaAgent, now: Date = new Date()): string {
  const parts: string[] = [];
  if (a.description) parts.push(a.description);
  const model = agentModelText(a);
  if (model) parts.push(model);
  parts.push(agentSessionCountText(a.session_count));
  const activity = agentActivityText(a.last_activity, now);
  if (activity) parts.push(`last ${activity}`);
  return parts.join(" · ");
}

/** whitespace collapsed so the preview can never be two lines; no reply means no preview, never a placeholder. */
export function agentPreview(
  a: OmegaAgent,
  now: Date = new Date(),
): { text: string; at: string } {
  const text = (a.last_report ?? "").replace(/\s+/g, " ").trim();
  if (!text) return { text: "", at: "" };
  return { text, at: agentActivityText(a.last_report_at, now) };
}

/** a null roster row renders the config summary alone - never a phantom "sleeping" for an agent with no wake schedule. */
export function mergedRowDetail(
  a: OmegaAgent,
  c: OmegaWakeRow | null,
): string[] {
  if (!c) return agentDetailLines(a);
  return [...agentDetailLines(a), `wake: ${rowStatus(c)}`];
}

/** the join key: the roster and the config listing share the agent name (its folder). */
export function wakeIndex(
  roster: readonly OmegaWakeRow[],
): Record<string, OmegaWakeRow> {
  const out: Record<string, OmegaWakeRow> = {};
  for (const r of roster) out[r.name] = r;
  return out;
}

// the create door: ONE "+" opens ONE form, and the KIND decides the wire (pure, so the
// suite pins it without a DOM):
//   scaffold   POST /agents - an empty, always-off home
//   wake       POST /agents/wake - home + canonical chat + wake schedule
//   clone      POST /agents {inherit_from} - a MATERIALIZED FULL COPY at birth (a path
//              is clone + delete, never a link)

export const AGENT_KINDS = ["scaffold", "wake", "clone"] as const;
export type AgentKind = (typeof AGENT_KINDS)[number];

// the two agent modes (agent/configedit.go): normal runs the selected tools, one-tool
// offers the shell family alone.
export const AGENT_MODES = ["normal", "one-tool"] as const;
export type AgentMode = (typeof AGENT_MODES)[number];

export function agentModeLabel(mode: AgentMode): string {
  return mode === "one-tool" ? "one-tool (the shell only)" : "normal (the selected tools)";
}

export function agentModeOf(a: Pick<OmegaAgent, "mode">): AgentMode {
  return a.mode === "one-tool" ? "one-tool" : "normal";
}

/** the feature list a switch renders: the roster row's features, deduped in order. */
export function agentFeatures(a: Pick<OmegaAgent, "features">): string[] {
  return [...new Set(a.features ?? [])];
}

/** a draft's switch map seeded from the row: absent means on, so only a named false flips. */
export function switchesFrom(
  a: Pick<OmegaAgent, "features" | "switches">,
): Record<string, boolean> {
  const out: Record<string, boolean> = {};
  for (const feature of agentFeatures(a)) out[feature] = a.switches?.[feature] !== false;
  return out;
}

/** the wire map: only the features switched OFF travel - absent means on. */
export function offSwitches(switches: Record<string, boolean>): Record<string, boolean> {
  const out: Record<string, boolean> = {};
  for (const name of Object.keys(switches).sort()) {
    if (switches[name] === false) out[name] = false;
  }
  return out;
}

function sameSwitches(a: Record<string, boolean>, b: Record<string, boolean>): boolean {
  const ao = offSwitches(a);
  const bo = offSwitches(b);
  const ak = Object.keys(ao);
  const bk = Object.keys(bo);
  return ak.length === bk.length && ak.every((k, i) => k === bk[i]);
}

// the module -> shell door: the Agents tab's "+" and a row's edit action ask the shell for
// the agent form pane in the second split pane (the empty name = create). Module UI
// imports no shell code, so the literal is copied in app.vue and pinned equal.
export const AGENT_FORM_OPEN_EVENT = "omega:open-agent-form";

/** the pane -> list seam: a saved form asks a mounted roster to reload its rows. */
export const AGENTS_CHANGED_EVENT = "omega:agents-changed";

/** the pane -> shell seam after a create: close the agent form pane the shell opened. */
export const AGENT_FORM_CLOSE_EVENT = "omega:close-agent-form";

/** the routing reads only the fields its kind owns - an unused field is never sent. */
export interface AgentCreateDraft {
  name: string;
  kind: AgentKind;
  description: string;
  model_name: string;
  mode: AgentMode;
  switches: Record<string, boolean>;
  directive: string;
  schedule: string;
  inherit_from: string;
}

export function emptyCreateDraft(): AgentCreateDraft {
  return {
    name: "",
    kind: "scaffold",
    description: "",
    model_name: "",
    mode: "normal",
    switches: {},
    directive: "",
    schedule: "",
    inherit_from: "",
  };
}

/** a clone starts from its source's mode and feature switches; the draft defaults fit a fresh scaffold. */
export function seedCloneFromSource(
  d: AgentCreateDraft,
  row: Pick<OmegaAgent, "mode" | "features" | "switches">,
): AgentCreateDraft {
  d.mode = row.mode === "one-tool" ? "one-tool" : "normal";
  d.switches = switchesFrom(row);
  return d;
}

export function kindNeedsWake(kind: AgentKind): boolean {
  return kind === "wake";
}

/** a clone with no source, or any kind with no name, is null - the caller refuses instead of inventing an endpoint. */
export function createRequest(
  d: AgentCreateDraft,
): { path: string; body: Record<string, unknown> } | null {
  const name = d.name.trim();
  if (!name) return null;
  if (d.kind === "wake") {
    return {
      path: "/agents/wake",
      body: { name, directive: d.directive, schedule: d.schedule.trim() },
    };
  }
  if (d.kind === "clone") {
    const from = d.inherit_from.trim();
    if (!from) return null;
    return {
      path: "/agents",
      body: { ...createDefinitionBody(d, name), description: d.description, inherit_from: from },
    };
  }
  return { path: "/agents", body: { ...createDefinitionBody(d, name), description: d.description } };
}

/** the definition half of a create body: name, model (when named), mode, the off switches. */
function createDefinitionBody(
  d: AgentCreateDraft,
  name: string,
): Record<string, unknown> {
  const body: Record<string, unknown> = { name, mode: d.mode };
  const model = d.model_name.trim();
  if (model) body.model_name = model;
  const off = offSwitches(d.switches);
  if (Object.keys(off).length) body.switches = off;
  return body;
}

/** the wake create's second beat: POST /agents/wake carries only name, directive and
 *  schedule, so the pane's definition fields ride the PUT on the new agent. */
export function createFollowUp(
  d: AgentCreateDraft,
): { path: string; body: Record<string, unknown> } | null {
  const name = d.name.trim();
  if (d.kind !== "wake" || !name) return null;
  const body: Record<string, unknown> = { mode: d.mode };
  const model = d.model_name.trim();
  if (model) body.model_name = model;
  const description = d.description.trim();
  if (description) body.description = description;
  const off = offSwitches(d.switches);
  if (Object.keys(off).length) body.switches = off;
  return { path: `/agents/${encodeURIComponent(name)}`, body };
}

/** every OTHER agent home is a legal clone source, main included ("inherit from agent" must copy the home root). */
export function cloneSources(
  profiles: readonly OmegaAgent[],
  draftName: string,
): OmegaAgent[] {
  const name = draftName.trim();
  return profiles.filter((p) => p.name !== name);
}

export function agentKindLabel(kind: AgentKind): string {
  switch (kind) {
    case "wake":
      return "wake agent (directive + wake schedule)";
    case "clone":
      return "inherit from an agent (full copy at birth)";
    default:
      return "plain scaffold (empty, always off)";
  }
}

/** the parenthetical consequence is never lost: the kind's note under the grid speaks it. */
export function agentKindOption(kind: AgentKind): string {
  return agentKindLabel(kind).split(" (")[0];
}

// delete = delete the HOME

/** the count is the ROW's session_count, the same number the delete record answers - the dialog can never promise more. */
export function agentDeleteConfirm(name: string, sessions: number): string {
  if (!Number.isFinite(sessions) || sessions < 0) {
    return `delete ${name}? its home, including every session - the session count is unknown`;
  }
  const voice =
    sessions === 0 ? "no sessions" : sessions === 1 ? "1 session" : `${sessions} sessions`;
  return `delete ${name}? its home and ${voice} go with it - this cannot be undone`;
}

export function agentDeleteLabel(name: string): string {
  return `delete ${name}'s home - sessions included`;
}

// the draft diff. One sharp edge the DOM hides: a `<input type="number">` under v-model
// hands back a NUMBER, not the string the draft declares, so every read goes through
// String - a typed 7 must not throw on .trim at submit time.

export const AGENT_INHERIT_KINDS = ["skills", "soul", "user", "memory"] as const;
export type AgentInheritKind = (typeof AGENT_INHERIT_KINDS)[number];

export interface AgentEditDraft {
  description: string;
  system_prompt: string;
  provider_instance: string;
  model_name: string;
  max_turns: string | number;
  toggles: readonly string[];
  skills_allow: readonly string[];
  inherit: Record<AgentInheritKind, boolean>;
  mode: AgentMode;
  switches: Record<string, boolean>;
}

export interface AgentEditTarget {
  description?: string;
  toggles?: readonly string[];
  skills_allow?: readonly string[];
  inherits?: readonly string[];
  mode?: string;
  switches?: Record<string, boolean>;
}

/** the pane's pre-filled draft for an existing agent: the effective inherited knobs come
 *  from the settings scope, the rest from the roster row. */
export function editDraftFrom(p: OmegaAgent, chips: readonly FieldChip[]): AgentEditDraft {
  const effective = (key: string): string => chipOf(chips, key)?.value ?? "";
  const inherit = {} as Record<AgentInheritKind, boolean>;
  for (const kind of AGENT_INHERIT_KINDS) {
    inherit[kind] = (p.inherits ?? []).includes(kind);
  }
  return {
    description: p.description ?? "",
    system_prompt: effective("system_prompt"),
    provider_instance: effective("provider.instance") || "default",
    model_name: effective("provider.model_name"),
    max_turns: effective("max_turns"),
    toggles: [...(p.toggles ?? [])],
    skills_allow: [...(p.skills_allow ?? [])],
    inherit,
    mode: agentModeOf(p),
    switches: switchesFrom(p),
  };
}

function sameSet(a: readonly string[], b: readonly string[]): boolean {
  const left = [...a].sort();
  const right = [...b].sort();
  return left.length === right.length && left.every((v, i) => v === right[i]);
}

/** null when nothing changed - the panel's "no changes" beat, never an empty write. */
export function editRequest(
  d: AgentEditDraft,
  saved: AgentEditTarget,
  chips: readonly FieldChip[],
): Record<string, unknown> | null {
  const seed = (key: string): string => chipOf(chips, key)?.value ?? "";
  const body: Record<string, unknown> = {};
  const unset: string[] = [];
  if (d.description !== (saved.description ?? "")) body.description = d.description.trim();
  if (d.system_prompt !== seed("system_prompt")) body.system_prompt = d.system_prompt.trim();
  if (d.provider_instance !== seed("provider.instance")) {
    body.provider_instance = d.provider_instance.trim();
  }
  if (d.model_name !== seed("provider.model_name")) body.model_name = d.model_name.trim();
  const turns = String(d.max_turns ?? "").trim();
  if (turns !== seed("max_turns")) {
    if (turns === "") unset.push("max_turns");
    else body.max_turns = Number(turns);
  }
  if (!sameSet(d.toggles, saved.toggles ?? [])) body.toggles = [...d.toggles].sort();
  if (!sameSet(d.skills_allow, saved.skills_allow ?? [])) {
    body.skills_allow = [...d.skills_allow].sort();
  }
  const inheritChanged = AGENT_INHERIT_KINDS.some(
    (kind) => d.inherit[kind] !== (saved.inherits ?? []).includes(kind),
  );
  if (inheritChanged) body.inherit = { ...d.inherit };
  if (d.mode !== (saved.mode === "one-tool" ? "one-tool" : "normal")) body.mode = d.mode;
  if (!sameSwitches(d.switches, saved.switches ?? {})) body.switches = offSwitches(d.switches);
  if (unset.length) body.unset = unset;
  return Object.keys(body).length ? body : null;
}

// the panel never re-parses yaml: one settings read feeds both surfaces.

/** ScopeKnob is one knob inside an agent scope (core.SettingsScopeKnob). */
export interface ScopeKnob {
  key: string;
  value: unknown;
  overridden: boolean;
}

export interface ScopeGroup {
  key: string;
  overridden: boolean;
  knobs: ScopeKnob[];
}

export interface SettingsScope {
  name: string;
  groups: ScopeGroup[];
  error?: string;
}

export function scopeIndex(scope?: SettingsScope | null): Record<string, ScopeKnob> {
  const out: Record<string, ScopeKnob> = {};
  for (const g of scope?.groups ?? []) {
    for (const k of g.knobs ?? []) out[k.key] = k;
  }
  return out;
}

export interface FieldChip {
  /** the dotted layer key - the same spelling the write lane's unset vocabulary takes, so reset and write cannot drift. */
  key: string;
  label: string;
  inherited: boolean;
  value: string;
  chip: string;
  note: string;
}

/** the knobs a secondary agent INHERITS, in render order; toggles and skills are never here (the always-off law). */
export const INHERITABLE_FIELDS: ReadonlyArray<{ key: string; label: string }> = [
  { key: "system_prompt", label: "system prompt" },
  { key: "provider.instance", label: "provider" },
  { key: "provider.model_name", label: "model" },
  { key: "max_turns", label: "max turns" },
];

/** main is the only link an agent has; "inherit from agent" at CREATE is a copy, not a link. */
export const INHERIT_SOURCE = "main";

function knobText(v: unknown): string {
  if (v === null || v === undefined) return "";
  if (Array.isArray(v)) return v.join(", ");
  return String(v);
}

export function fieldChips(scope?: SettingsScope | null): FieldChip[] {
  const idx = scopeIndex(scope);
  return INHERITABLE_FIELDS.map(({ key, label }) => {
    const knob = idx[key];
    const inherited = !knob?.overridden;
    const value = knobText(knob?.value);
    return {
      key,
      label,
      inherited,
      value,
      chip: inherited ? `inherited from ${INHERIT_SOURCE}` : "",
      note: inherited
        ? value
          ? `${label} inherited from ${INHERIT_SOURCE} (${value})`
          : `${label} inherited from ${INHERIT_SOURCE}`
        : "",
    };
  });
}

export function chipOf(chips: readonly FieldChip[], key: string): FieldChip | undefined {
  return chips.find((c) => c.key === key);
}


/** the toggles list is the ENABLED set: empty means "nothing enabled", never "inherits main's features". */
export function agentTogglesNote(toggles: readonly string[]): string {
  return toggles.length
    ? `${toggles.length} enabled - an agent only runs what it names here`
    : "nothing enabled - an agent never inherits main's feature set";
}

/** empty means NO skills: never a silent inheritance of main's registry. */
export function agentSkillsNote(allow: readonly string[]): string {
  return allow.length
    ? `${allow.length} allowed - the explicit allowlist that runs`
    : "no skills - an empty allowlist means none, never main's registry";
}

/** mirrors agent.AlwaysOnAgentModules: not in the toggleable tier at all, so the panel must not offer it. */
export const LOCKED_AGENT_MODULES: readonly string[] = ["agent-loop", "provider"];

/** the subset law: a module the host has off is not offered, so the operator never meets an avoidable refusal. */
export function toggleOptions(
  modules: ReadonlyArray<{ name: string; state?: string; toggleable?: boolean }>,
): string[] {
  return modules
    .filter((m) => m.toggleable !== false && (m.state ?? "mounted") === "mounted")
    .filter((m) => !LOCKED_AGENT_MODULES.includes(m.name))
    .map((m) => m.name);
}

/** the union matters: a capsule the host switched off after the agent enabled it stays visible (dim), or the next save is a 400. */
export function toggleChoices(offered: readonly string[], own: readonly string[]): string[] {
  return [...new Set([...offered, ...own])].sort();
}

/** the agent's VISIBLE registry - the backend validates the same list, so an offered name can never be refused. */
export function skillOptions(a: Pick<OmegaAgent, "skills">): string[] {
  return [...(a.skills ?? [])];
}

// the merged agents-and-chats list: one agent row that opens to its chats, the two stores
// joined on session id (GET /sessions carries the flags, GET /agents/{name}/sessions the
// named agent's own rows).

export interface AgentChatRow {
  id: string;
  label?: string;
  created_at?: string;
  updated_at?: string;
  message_count?: number;
  pinned: boolean;
  archived: boolean;
  running: boolean;
}

/** the main-store row shape the merge reads (Session carries these); structural so no shell import enters this module. */
export interface AgentChatKnownRow {
  id: string;
  label?: string;
  created_at?: string;
  updated_at?: string;
  message_count?: number;
  pinned?: boolean;
  archived?: boolean;
  running?: boolean;
}

/** one page of chats under an opened agent: "Show 5 more" adds this many, "Show 5 less" hides this many. */
export const AGENT_CHATS_PAGE = 5;

/** updated_at wins; created_at stands in when the wire omits it; an unreadable stamp is NaN. */
export function agentChatStamp(c: Pick<AgentChatRow, "updated_at" | "created_at">): number {
  for (const iso of [c.updated_at, c.created_at]) {
    if (!iso) continue;
    const t = Date.parse(iso);
    if (!Number.isNaN(t)) return t;
  }
  return Number.NaN;
}

/** newest first; a row with no readable stamp keeps its place at the end, never jumps to the top. */
export function newestAgentChats(rows: readonly AgentChatRow[]): AgentChatRow[] {
  return rows
    .map((row, index) => ({ row, index, at: agentChatStamp(row) }))
    .sort((a, b) => {
      const an = Number.isNaN(a.at);
      const bn = Number.isNaN(b.at);
      if (an && bn) return a.index - b.index;
      if (an) return 1;
      if (bn) return -1;
      return b.at - a.at || a.index - b.index;
    })
    .map((entry) => entry.row);
}

/** the main agent owns the rows that carry no agent: the GET /sessions list. */
export function mainAgentChatRows(rows: readonly AgentChatKnownRow[]): AgentChatRow[] {
  return newestAgentChats(
    rows.map((s) => ({
      id: s.id,
      label: s.label,
      created_at: s.created_at,
      updated_at: s.updated_at,
      message_count: s.message_count,
      pinned: !!s.pinned,
      archived: !!s.archived,
      running: !!s.running,
    })),
  );
}

/** a named agent's own rows joined with the main list on session id: a main row's flags win when it has one. */
export function agentChatRows(
  own: readonly OmegaAgentSession[],
  known: readonly AgentChatKnownRow[] = [],
): AgentChatRow[] {
  const byId = new Map(known.map((k) => [k.id, k]));
  return newestAgentChats(
    own.map((s) => {
      const k = byId.get(s.id);
      return {
        id: s.id,
        label: s.label ?? k?.label,
        created_at: s.created_at ?? k?.created_at,
        updated_at: s.updated_at ?? k?.updated_at,
        message_count: s.message_count ?? k?.message_count,
        pinned: k?.pinned ?? s.pinned ?? false,
        archived: k?.archived ?? s.archived ?? false,
        running: k?.running ?? s.running ?? false,
      };
    }),
  );
}

export interface AgentChatGroup {
  agent: OmegaAgent;
  chats: AgentChatRow[];
}

/** agents with chats first, in the order of last use; agents without a chat follow in roster order. */
export function orderAgentChatGroups(groups: readonly AgentChatGroup[]): AgentChatGroup[] {
  const lastUse = (g: AgentChatGroup): number =>
    g.chats.reduce((max, c) => {
      const at = agentChatStamp(c);
      return Number.isNaN(at) ? max : Math.max(max, at);
    }, -Infinity);
  return groups
    .map((g, index) => ({ g, index, used: g.chats.length > 0, last: lastUse(g) }))
    .sort((a, b) => {
      if (a.used !== b.used) return a.used ? -1 : 1;
      if (a.used && a.last !== b.last) return b.last - a.last;
      return a.index - b.index;
    })
    .map((entry) => entry.g);
}

/** the opened agent's visible chats: `pages` pages of five, clamped to the list. */
export function visibleAgentChats(
  chats: readonly AgentChatRow[],
  pages: number,
): AgentChatRow[] {
  return chats.slice(0, Math.max(1, pages) * AGENT_CHATS_PAGE);
}

/** true while chats wait beyond the shown pages. */
export function agentChatsHaveMore(
  chats: readonly AgentChatRow[],
  pages: number,
): boolean {
  return chats.length > Math.max(1, pages) * AGENT_CHATS_PAGE;
}

/** true when more than one page of chats is shown: the "Show 5 less" line's gate. */
export function agentChatsHaveLess(
  chats: readonly AgentChatRow[],
  pages: number,
): boolean {
  return visibleAgentChats(chats, pages).length > AGENT_CHATS_PAGE;
}
