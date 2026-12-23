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
  /** act, explain-only or dry-run - how much the agent may do on its own; absent reads act. */
  acting_mode?: string;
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
  /** the chat's short description (at most 50 words), absent until one is made */
  description?: string;
  agent?: string;
  created_at?: string;
  updated_at?: string;
  message_count?: number;
  /** the wire row is a core.Session: the same row flags the main list carries. */
  pinned?: boolean;
  archived?: boolean;
  running?: boolean;
  unread?: boolean;
}

/** the scheduler's label prefix on the sessions it fires (harness/cron/runner.go) */
export const CRON_CHAT_LABEL_PREFIX = "cron:";

/** a chat a cron job made carries the scheduler's label prefix; no row is a cron chat without it. */
export function isCronChatLabel(label?: string): boolean {
  return typeof label === "string" && label.startsWith(CRON_CHAT_LABEL_PREFIX);
}

export function agentDescriptionText(a: OmegaAgent): string {
  return a.description || "";
}

export function agentsListIsEmpty(profiles: readonly OmegaAgent[]): boolean {
  return profiles.length === 0;
}

/** a chat with no title keeps the name "New chat": a technical id is never a title. */
export function agentSessionTitle(s: OmegaAgentSession): string {
  return s.label || "New chat";
}

/** the chat's short description, trimmed; "" when the chat has none yet. */
export function agentSessionDescription(s: Pick<OmegaAgentSession, "description">): string {
  return typeof s.description === "string" ? s.description.trim() : "";
}

/** the default agent can never be disabled: the fold is filtered of it on display, so a stale persisted entry never renders. */
export const DefaultAgentName = "default";

export function agentIsMain(a: Pick<OmegaAgent, "name">): boolean {
  return a.name === DefaultAgentName;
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

// the three modes of acting (agent/configedit.go): act, explain-only or dry-run. A
// second field beside the agent mode, never an overload of it.
export const AGENT_ACTING_MODES = ["act", "explain-only", "dry-run"] as const;
export type ActingMode = (typeof AGENT_ACTING_MODES)[number];

export function agentActingModeOf(a: Pick<OmegaAgent, "acting_mode">): ActingMode {
  const m = a.acting_mode;
  return m === "explain-only" || m === "dry-run" ? m : "act";
}

export function agentActingModeLabel(mode: ActingMode): string {
  switch (mode) {
    case "explain-only":
      return "explain only";
    case "dry-run":
      return "dry run";
    default:
      return "act";
  }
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

// the shell -> list seam: a generated title arrived on the chat topic (detail: {id, title}).
// The literal matches app.vue's copy, because module UI imports no shell code.
export const SESSION_TITLE_EVENT = "omega:session-title";

/** the routing reads only the fields its kind owns - an unused field is never sent. */
export interface AgentCreateDraft {
  name: string;
  kind: AgentKind;
  description: string;
  system_prompt: string;
  provider_instance: string;
  model_name: string;
  max_turns: string | number;
  mode: AgentMode;
  acting_mode: ActingMode;
  switches: Record<string, boolean>;
  toggles: string[];
  skills_allow: string[];
  inherit: Record<AgentInheritKind, boolean>;
  directive: string;
  schedule: string;
  inherit_from: string;
}

export function allInherit(on: boolean): Record<AgentInheritKind, boolean> {
  const out = {} as Record<AgentInheritKind, boolean>;
  for (const kind of AGENT_INHERIT_KINDS) out[kind] = on;
  return out;
}

/** a new agent starts with every setting of its own on "inherit": the empty value is
 *  the inherit verb - the field is left off the write and the layer falls back to
 *  main's value. */
export function emptyCreateDraft(): AgentCreateDraft {
  return {
    name: "",
    kind: "scaffold",
    description: "",
    system_prompt: "",
    provider_instance: "",
    model_name: "",
    max_turns: "",
    mode: "normal",
    acting_mode: "act",
    switches: {},
    toggles: [],
    skills_allow: [],
    inherit: allInherit(false),
    directive: "",
    schedule: "",
    inherit_from: "",
  };
}

/** the four lists a new agent starts with copy the main agent's lists: a new agent owns them from then on.
 *  The main row carries no agent config file, so an absent toggles/skills_allow there means
 *  every offered tool and every skill in its registry; an agent home with no list is off. */
export function seedCreateFromMain(
  d: AgentCreateDraft,
  row: Pick<
    OmegaAgent,
    "name" | "features" | "switches" | "toggles" | "skills_allow" | "inherits" | "skills"
  >,
  offeredTools: readonly string[] = [],
): AgentCreateDraft {
  const main = agentIsMain(row);
  d.switches = switchesFrom(row);
  d.toggles = row.toggles ? [...row.toggles] : main ? [...offeredTools] : [];
  d.skills_allow = row.skills_allow ? [...row.skills_allow] : main ? skillOptions(row) : [];
  d.inherit = allInherit(false);
  for (const kind of row.inherits ?? []) {
    if ((AGENT_INHERIT_KINDS as readonly string[]).includes(kind)) {
      d.inherit[kind as AgentInheritKind] = true;
    }
  }
  return d;
}

/** a clone starts from its source's mode and lists; the draft defaults fit a fresh scaffold. */
export function seedCloneFromSource(
  d: AgentCreateDraft,
  row: Pick<
    OmegaAgent,
    | "name"
    | "mode"
    | "acting_mode"
    | "features"
    | "switches"
    | "toggles"
    | "skills_allow"
    | "inherits"
    | "skills"
  >,
  offeredTools: readonly string[] = [],
): AgentCreateDraft {
  d.mode = row.mode === "one-tool" ? "one-tool" : "normal";
  d.acting_mode = agentActingModeOf(row);
  return seedCreateFromMain(d, row, offeredTools);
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

/** the definition half of a create body: name, model (when named), mode, acting mode, the off switches. */
function createDefinitionBody(
  d: AgentCreateDraft,
  name: string,
): Record<string, unknown> {
  const body: Record<string, unknown> = { name, mode: d.mode, acting_mode: d.acting_mode };
  const model = d.model_name.trim();
  if (model) body.model_name = model;
  const off = offSwitches(d.switches);
  if (Object.keys(off).length) body.switches = off;
  return body;
}

/** the settings of this agent a create draft may name: the same fields the edit form
 *  writes, and an empty field stays absent so the new agent inherits main's value. */
export function createAgentSettings(
  d: Pick<AgentCreateDraft, "system_prompt" | "provider_instance" | "max_turns">,
): { fields: Record<string, unknown>; invalid?: string } {
  const fields: Record<string, unknown> = {};
  const prompt = d.system_prompt.trim();
  if (prompt !== "") fields.system_prompt = prompt;
  const instance = d.provider_instance.trim();
  if (instance !== "") fields.provider_instance = instance;
  const turns = String(d.max_turns ?? "").trim();
  if (turns !== "") {
    const n = Number(turns);
    if (!Number.isInteger(n) || n < 0) {
      return { fields, invalid: `max turns: "${String(d.max_turns ?? "")}" is not a whole number` };
    }
    fields.max_turns = n;
  }
  return { fields };
}

/** the create route takes no lists: tools, skills and copy kinds ride the PUT on the new
 *  agent. The lists go on the wire even when empty: a clone starts from its source's
 *  config, so an empty list is the operator's all-off answer, never "leave it alone".
 *  The wake create also carries only name, directive and schedule, so the rest of its
 *  definition rides the same PUT. */
export function createFollowUp(
  d: AgentCreateDraft,
): { path: string; body: Record<string, unknown> } | null {
  const name = d.name.trim();
  if (!name) return null;
  const body: Record<string, unknown> = {};
  if (d.kind === "wake") {
    body.mode = d.mode;
    body.acting_mode = d.acting_mode;
    const model = d.model_name.trim();
    if (model) body.model_name = model;
    const description = d.description.trim();
    if (description) body.description = description;
    const off = offSwitches(d.switches);
    if (Object.keys(off).length) body.switches = off;
  }
  Object.assign(body, createAgentSettings(d).fields);
  body.toggles = [...d.toggles].sort();
  body.skills_allow = [...d.skills_allow].sort();
  body.inherit = { ...allInherit(false), ...d.inherit };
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
  acting_mode: ActingMode;
  switches: Record<string, boolean>;
}

export interface AgentEditTarget {
  description?: string;
  toggles?: readonly string[];
  skills_allow?: readonly string[];
  inherits?: readonly string[];
  mode?: string;
  acting_mode?: string;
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
    acting_mode: agentActingModeOf(p),
    switches: switchesFrom(p),
  };
}

/** the default agent's draft: its values ARE the home config (the "default" scope the
 *  form reads beside the roster row), never an inherited value. The four groups come
 *  from the scope, mode, acting mode and features from the roster row. */
export function defaultAgentDraft(p: OmegaAgent, scope?: SettingsScope | null): AgentEditDraft {
  const idx = scopeIndex(scope);
  const text = (key: string): string => knobText(idx[key]?.value);
  return {
    description: text("description"),
    system_prompt: text("system_prompt"),
    provider_instance: text("provider.instance") || "default",
    model_name: text("provider.model_name"),
    max_turns: text("max_turns"),
    toggles: [...(p.toggles ?? [])],
    skills_allow: [...(p.skills_allow ?? [])],
    inherit: allInherit(false),
    mode: agentModeOf(p),
    acting_mode: agentActingModeOf(p),
    switches: switchesFrom(p),
  };
}

/** the default agent's saved side for the form diff: the scope's description is its own
 *  value (never an inherit) and the row carries the rest, so an untouched form sends
 *  nothing. */
export function defaultAgentSaved(p: OmegaAgent, scope?: SettingsScope | null): AgentEditTarget {
  const idx = scopeIndex(scope);
  return {
    description: knobText(idx["description"]?.value),
    toggles: [...(p.toggles ?? [])],
    skills_allow: [...(p.skills_allow ?? [])],
    inherits: [],
    mode: p.mode,
    acting_mode: p.acting_mode,
    switches: p.switches ?? {},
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
  if (d.acting_mode !== agentActingModeOf({ acting_mode: saved.acting_mode })) {
    body.acting_mode = d.acting_mode;
  }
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

/** scopeValue reads one knob's value as text: main's value on the default scope, the
 *  effective value on an agent's own scope (the form's "inherited from main (value)" notes). */
export function scopeValue(scope: SettingsScope | null | undefined, key: string): string {
  return knobText(scopeIndex(scope)[key]?.value);
}

const INHERIT_LABELS: Record<string, string> = {
  system_prompt: "system prompt",
  "provider.instance": "provider",
  "provider.model_name": "model",
  max_turns: "max turns",
};

/** the grey line under an inherited create field: main's value rides beside the note. */
export function createInheritNote(mainScope: SettingsScope | null | undefined, key: string): string {
  const label = INHERIT_LABELS[key] ?? key;
  const value = scopeValue(mainScope, key);
  return value ? `${label} inherited from main (${value})` : `${label} inherited from main`;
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


/** the grey line under the features list. */
export function agentFeaturesNote(): string {
  return "Off hides this part of omega from the agent";
}

/** the tools list is the ENABLED set: empty means no tools at all. */
export function agentTogglesNote(toggles: readonly string[]): string {
  return toggles.length
    ? "These are the tools the agent may use"
    : "No tools. This agent can only talk";
}

/** empty means NO skills: never a silent inheritance of main's registry. */
export function agentSkillsNote(allow: readonly string[]): string {
  return allow.length ? "These are the skills the agent may use" : "No skills for this agent";
}

/** the grey line under the copy list. */
export function agentCopyNote(): string {
  return "On means: a copy is made the next time you save";
}

/** the count line every list carries, e.g. "Tools: 15 of 15 on". */
export function agentCountLine(label: string, on: number, total: number): string {
  return `${label}: ${on} of ${total} on`;
}

/** "all on" / "all off" for a switch map: every listed key gets the same value. */
export function switchesAll(features: readonly string[], on: boolean): Record<string, boolean> {
  const out: Record<string, boolean> = {};
  for (const feature of features) out[feature] = on;
  return out;
}

/** "all on" / "all off" for a checkbox list: the whole list or nothing. */
export function listAll(choices: readonly string[], on: boolean): string[] {
  return on ? [...choices] : [];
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
  description?: string;
  created_at?: string;
  updated_at?: string;
  message_count?: number;
  pinned: boolean;
  archived: boolean;
  running: boolean;
  unread?: boolean;
}

/** the main-store row shape the merge reads (Session carries these); structural so no shell import enters this module. */
export interface AgentChatKnownRow {
  id: string;
  label?: string;
  description?: string;
  created_at?: string;
  updated_at?: string;
  message_count?: number;
  pinned?: boolean;
  archived?: boolean;
  running?: boolean;
  unread?: boolean;
}

/** the session_title chat-topic frame: the session id and the new title, nothing else. */
export interface SessionTitleFrame {
  id: string;
  title: string;
}

/** reads one session_title frame; a malformed or empty payload is null. The envelope's
 *  session is the fallback for the id, never a substitute for the title. */
export function sessionTitleFromFrame(session: string, payload: unknown): SessionTitleFrame | null {
  if (!payload || typeof payload !== "object" || Array.isArray(payload)) return null;
  const f = payload as Record<string, unknown>;
  const title = typeof f.title === "string" ? f.title.trim() : "";
  if (!title) return null;
  const id = typeof f.session_id === "string" && f.session_id ? f.session_id : session;
  if (!id) return null;
  return { id, title };
}

/** one arrived title applied to the rows: the matching row takes the label, the rest stay. */
export function applySessionTitle(
  rows: readonly AgentChatRow[],
  id: string,
  title: string,
): AgentChatRow[] {
  if (!id || !title) return [...rows];
  return rows.map((r) => (r.id === id ? { ...r, label: title } : r));
}

/** the session_description chat-topic frame: the session id and the new description. */
export interface SessionDescriptionFrame {
  id: string;
  description: string;
}

/** reads one session_description frame; a malformed or empty payload is null. */
export function sessionDescriptionFromFrame(
  session: string,
  payload: unknown,
): SessionDescriptionFrame | null {
  if (!payload || typeof payload !== "object" || Array.isArray(payload)) return null;
  const f = payload as Record<string, unknown>;
  const description = typeof f.description === "string" ? f.description.trim() : "";
  if (!description) return null;
  const id = typeof f.session_id === "string" && f.session_id ? f.session_id : session;
  if (!id) return null;
  return { id, description };
}

/** the shell's window event carrying a landed description to the list's agent-home rows. */
export const SESSION_DESCRIPTION_EVENT = "omega:session-description";

/** one arrived description applied to the rows: the matching row takes it, the rest stay. */
export function applySessionDescription(
  rows: readonly AgentChatRow[],
  id: string,
  description: string,
): AgentChatRow[] {
  if (!id || !description) return [...rows];
  return rows.map((r) => (r.id === id ? { ...r, description } : r));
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
function newestByStamp<T extends Pick<AgentChatRow, "updated_at" | "created_at">>(
  rows: readonly T[],
): T[] {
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

export function newestAgentChats(rows: readonly AgentChatRow[]): AgentChatRow[] {
  return newestByStamp(rows);
}

/** the main agent owns the rows that carry no agent: the GET /sessions list. Chats a cron job
 *  made stay reachable through the Cron panel and never enter the human's list. */
export function mainAgentChatRows(rows: readonly AgentChatKnownRow[]): AgentChatRow[] {
  return newestAgentChats(
    rows
      .filter((s) => !isCronChatLabel(s.label))
      .map((s) => ({
        id: s.id,
        label: s.label,
        ...(s.description !== undefined ? { description: s.description } : {}),
        created_at: s.created_at,
        updated_at: s.updated_at,
        message_count: s.message_count,
        pinned: !!s.pinned,
        archived: !!s.archived,
        running: !!s.running,
        ...(s.unread !== undefined ? { unread: !!s.unread } : {}),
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
    own
      .filter((s) => !isCronChatLabel(s.label ?? byId.get(s.id)?.label))
      .map((s) => {
        const k = byId.get(s.id);
        return {
          id: s.id,
          label: s.label ?? k?.label,
          ...((s.description ?? k?.description) !== undefined
            ? { description: s.description ?? k?.description }
            : {}),
          created_at: s.created_at ?? k?.created_at,
          updated_at: s.updated_at ?? k?.updated_at,
          message_count: s.message_count ?? k?.message_count,
          pinned: k?.pinned ?? s.pinned ?? false,
          archived: k?.archived ?? s.archived ?? false,
          running: k?.running ?? s.running ?? false,
          ...((s.unread ?? k?.unread) !== undefined
            ? { unread: s.unread ?? k?.unread }
            : {}),
        };
      }),
  );
}

export interface AgentChatGroup {
  agent: OmegaAgent;
  chats: AgentChatRow[];
}

/** a pinned chat in the top group: the row plus the agent it came from. */
export interface PinnedAgentChat extends AgentChatRow {
  agent: string;
}

/** every pinned chat across every agent, newest first; an archived chat stands in Archived only. */
export function pinnedAgentChats(groups: readonly AgentChatGroup[]): PinnedAgentChat[] {
  return gatherAgentChats(groups, (c) => !!c.pinned && !c.archived);
}

/** every archived chat across every agent, newest first, each row naming its agent. */
export function archivedAgentChats(groups: readonly AgentChatGroup[]): PinnedAgentChat[] {
  return gatherAgentChats(groups, (c) => !!c.archived);
}

function gatherAgentChats(
  groups: readonly AgentChatGroup[],
  keep: (c: AgentChatRow) => boolean,
): PinnedAgentChat[] {
  const rows: PinnedAgentChat[] = [];
  for (const g of groups) {
    for (const c of g.chats) {
      if (keep(c)) rows.push({ ...c, agent: g.agent.name });
    }
  }
  return newestByStamp(rows);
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
