// omega webui: the Agents panel MAKE-OVER
// 0.17.3). Six rulings on one tab, pinned the house way - a pure layer
// the node suite can probe, plus source assertions where only the SFC
// can answer (the suite has no DOM).
//
//   1. ONE create door: one "+", one form, the agent KIND inside it.
//      The "@" duplicate door died.
//   2. Delete = delete the HOME, sessions included; the confirm names
//      the count before the trigger fires.
//   3. Provider renders as a REFERENCED instance from settings - no
//      host, no api key, no type in the panel.
//   4. Toggles are the ALWAYS OFF set; skills are the explicit
//      allowlist (empty = none).
//   5. The inheritance chips: authored vs inherited, the same state
//      machine as the cron chain - the state is PRESENCE.
//   6. "Inherit from agent" at create is a materialized full COPY.
//
// Run: node --test test/agentsmakeover.test.ts
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import {
  AGENT_KINDS,
  agentCopyNote,
  agentCountLine,
  agentDeleteConfirm,
  agentFeaturesNote,
  agentKindLabel,
  agentKindOption,
  agentSkillsNote,
  agentTogglesNote,
  AGENT_KINDS as KINDS,
  AGENT_INHERIT_KINDS,
  allInherit,
  chipOf,
  cloneSources,
  createFollowUp,
  createRequest,
  emptyCreateDraft,
  fieldChips,
  INHERITABLE_FIELDS,
  kindNeedsWake,
  listAll,
  LOCKED_AGENT_MODULES,
  scopeIndex,
  seedCloneFromSource,
  seedCreateFromMain,
  skillOptions,
  switchesAll,
  toggleChoices,
  toggleOptions,
  type AgentCreateDraft,
  type OmegaAgent,
  type SettingsScope,
} from "../../harness/agents/ui/agentsRows.ts";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");
const panelSrc = readFileSync(
  join(root, "harness", "agents", "ui", "AgentsPanel.vue"),
  "utf8",
);
const rowsSrc = readFileSync(
  join(root, "harness", "agents", "ui", "agentsRows.ts"),
  "utf8",
);

function draft(over: Partial<AgentCreateDraft> = {}): AgentCreateDraft {
  return { ...emptyCreateDraft(), name: "scout", ...over };
}

const roster: OmegaAgent[] = [
  { name: "default", dir: "/home/x/.omega", skill_count: 0, memory_size: 0, session_count: 2, wake: false },
  { name: "scout", dir: "/home/x/.omega/agents/scout", skill_count: 1, memory_size: 0, session_count: 0, wake: true },
];

// one door, the kind inside ---------------------------

test("the kinds are the three the ONE door offers, and only one needs the capsule", () => {
  assert.deepEqual([...AGENT_KINDS], ["scaffold", "wake", "clone"]);
  assert.deepEqual([...KINDS], ["scaffold", "wake", "clone"], "one vocabulary, one spelling");
  assert.equal(kindNeedsWake("wake"), true);
  assert.equal(kindNeedsWake("scaffold"), false);
  assert.equal(kindNeedsWake("clone"), false);
  for (const kind of AGENT_KINDS) {
    assert.ok(agentKindLabel(kind).length > 0, `${kind} has a voice`);
  }
  assert.match(agentKindLabel("clone"), /full copy at birth/, "the clone says COPY, never a live link");
});

test("the kind picker's option line is the label's lead, never the clipped parenthetical", () => {
  for (const kind of AGENT_KINDS) {
    const option = agentKindOption(kind);
    assert.equal(option, agentKindLabel(kind).split(" (")[0], `${kind}: derived, one voice`);
    assert.ok(!option.includes("("), `${kind}: nothing left for the closed select to clip`);
    assert.ok(agentKindLabel(kind).startsWith(option), `${kind}: the full voice still leads with it`);
  }
  assert.match(agentKindOption("clone"), /inherit from an agent/);
  assert.match(agentKindOption("wake"), /wake agent/);
});

test("a scaffold create posts to /agents with its name, description and mode", () => {
  const req = createRequest(draft({ kind: "scaffold", description: "patrols" }));
  assert.ok(req);
  assert.equal(req!.path, "/agents");
  assert.deepEqual(req!.body, { name: "scout", description: "patrols", mode: "normal", acting_mode: "act" });
  assert.equal(req!.body.inherit_from, undefined, "no clone source on a scaffold");
  assert.equal(req!.body.directive, undefined, "no wake fields on a scaffold");
  assert.equal(req!.body.model_name, undefined, "an empty model inherits main's");
  assert.equal(req!.body.switches, undefined, "every feature starts on");
});

test("a create carries the model, the mode and the OFF switches the pane set", () => {
  const req = createRequest(
    draft({
      name: " pilot ",
      description: "one tool",
      model_name: " glm-5.3 ",
      mode: "one-tool",
      switches: { memory: true, "the board": false, web: false },
    }),
  );
  assert.ok(req);
  assert.equal(req!.path, "/agents");
  assert.deepEqual(req!.body, {
    name: "pilot",
    description: "one tool",
    mode: "one-tool",
    acting_mode: "act",
    model_name: "glm-5.3",
    switches: { web: false, "the board": false },
  });
  assert.equal((req!.body.switches as Record<string, boolean>).memory, undefined, "only the off features travel");
});

test("a wake create posts to /agents/wake and rides its definition fields on the PUT", () => {
  const d = draft({
    kind: "wake",
    description: "patrol duty",
    model_name: "glm-5.3",
    mode: "one-tool",
    switches: { memory: false },
    directive: "patrol the logs",
    schedule: " 17 * * * * ",
  });
  const req = createRequest(d);
  assert.ok(req);
  assert.equal(req!.path, "/agents/wake");
  assert.deepEqual(req!.body, {
    name: "scout",
    directive: "patrol the logs",
    schedule: "17 * * * *",
  });
  // POST /agents/wake carries name, directive and schedule only: the pane's definition
  // fields follow as a PUT on the new agent (its description, model, mode, off switches).
  const follow = createFollowUp(d);
  assert.ok(follow);
  assert.equal(follow!.path, "/agents/scout");
  assert.deepEqual(follow!.body, {
    mode: "one-tool",
    acting_mode: "act",
    model_name: "glm-5.3",
    description: "patrol duty",
    switches: { memory: false },
    toggles: [],
    skills_allow: [],
    inherit: { skills: false, soul: false, user: false, memory: false },
  });
  // a scaffold sends its lists on the same PUT: an empty list is the all-off answer
  assert.deepEqual(createFollowUp(draft({ kind: "scaffold" })), {
    path: "/agents/scout",
    body: {
      toggles: [],
      skills_allow: [],
      inherit: { skills: false, soul: false, user: false, memory: false },
    },
  });
  assert.equal(createFollowUp(draft({ name: "   " })), null, "no name, nothing to follow up on");
});

test("a clone create posts the inherited-create door (ruling 6)", () => {
  const req = createRequest(draft({ kind: "clone", inherit_from: "default" }));
  assert.ok(req);
  assert.equal(req!.path, "/agents");
  assert.deepEqual(req!.body, { name: "scout", description: "", inherit_from: "default", mode: "normal", acting_mode: "act" });
});

test("an incomplete form is refused before it reaches the wire", () => {
  assert.equal(createRequest(draft({ name: "   " })), null, "no name, no request");
  assert.equal(createRequest(draft({ kind: "clone", inherit_from: "" })), null, "a clone needs its source");
  assert.equal(createRequest(draft({ kind: "clone", inherit_from: "  " })), null, "whitespace is not a source");
});

test("cloneSources offers every other home, main included, never the name being created", () => {
  const sources = cloneSources(roster, " scout ");
  assert.deepEqual(sources.map((p) => p.name), ["default"], "main is a legal source; the draft name is not");
});

// delete = delete the HOME ----------------------------

test("the delete confirm names the session count the delete will take", () => {
  assert.equal(
    agentDeleteConfirm("scout", 3),
    "delete scout? its home and 3 sessions go with it - this cannot be undone",
  );
  assert.equal(
    agentDeleteConfirm("scout", 1),
    "delete scout? its home and 1 session go with it - this cannot be undone",
  );
  assert.equal(
    agentDeleteConfirm("scout", 0),
    "delete scout? its home and no sessions go with it - this cannot be undone",
  );
  assert.match(agentDeleteConfirm("scout", -1), /session count is unknown/);
});

// the inheritance state machine -----------------------

const scope = (overridden: Record<string, boolean>, values: Record<string, unknown> = {}): SettingsScope => ({
  name: "scout",
  groups: [
    {
      key: "provider",
      overridden: true,
      knobs: [
        { key: "provider.instance", value: values["provider.instance"] ?? "default", overridden: !!overridden["provider.instance"] },
        { key: "provider.model_name", value: values["provider.model_name"] ?? "glm-5.3", overridden: !!overridden["provider.model_name"] },
      ],
    },
    { key: "system_prompt", overridden: !!overridden["system_prompt"], knobs: [{ key: "system_prompt", value: values["system_prompt"] ?? "be brief", overridden: !!overridden["system_prompt"] }] },
    { key: "max_turns", overridden: !!overridden["max_turns"], knobs: [{ key: "max_turns", value: values["max_turns"] ?? 42, overridden: !!overridden["max_turns"] }] },
  ],
});

test("scopeIndex flattens the groups, and no scope is the all-inherited floor", () => {
  assert.equal(Object.keys(scopeIndex(scope({}))).length, 4);
  assert.deepEqual(scopeIndex(undefined), {});
  for (const chip of fieldChips(undefined)) {
    assert.equal(chip.inherited, true, "no scope read = every knob inherits");
    assert.match(chip.note, /inherited from main/);
  }
});

test("an omitted knob is INHERITED and its chip names the source and value", () => {
  const chips = fieldChips(scope({}));
  assert.equal(chips.length, INHERITABLE_FIELDS.length);
  for (const chip of chips) {
    assert.equal(chip.inherited, true);
    assert.equal(chip.chip, "inherited from main");
  }
  const model = chipOf(chips, "provider.model_name")!;
  assert.equal(model.value, "glm-5.3", "an inherited knob still carries main's value");
  assert.equal(model.note, "model inherited from main (glm-5.3)");
  const turns = chipOf(chips, "max_turns")!;
  assert.equal(turns.value, "42", "a numeric knob reads as text for the input");
  assert.equal(turns.note, "max turns inherited from main (42)");
});

test("a knob the layer NAMES is AUTHORED - no chip, and it keeps its own value", () => {
  const chips = fieldChips(
    scope({ "provider.instance": true, system_prompt: true }, { "provider.instance": "work", system_prompt: "" }),
  );
  const provider = chipOf(chips, "provider.instance")!;
  assert.equal(provider.inherited, false);
  assert.equal(provider.chip, "");
  assert.equal(provider.note, "");
  assert.equal(provider.value, "work");
  // an explicitly EMPTY prompt is still an override, not an inherit
  const prompt = chipOf(chips, "system_prompt")!;
  assert.equal(prompt.inherited, false, "empty-and-authored is authored (the layer law)");
  assert.equal(chipOf(chips, "max_turns")!.inherited, true);
});


test("the toggles picker offers mounted, toggleable capsules and never the locked pair", () => {
  const options = toggleOptions([
    { name: "cron", state: "mounted", toggleable: true },
    { name: "kanban", state: "disabled", toggleable: true },
    { name: "store", state: "mounted", toggleable: false },
    { name: "agent-loop", state: "mounted", toggleable: true },
    { name: "provider", state: "mounted", toggleable: true },
    { name: "skills", state: "mounted" },
  ]);
  assert.deepEqual(options, ["cron", "skills"]);
  assert.deepEqual([...LOCKED_AGENT_MODULES], ["agent-loop", "provider"]);
});

test("a capsule the agent enables but the host has since disabled stays VISIBLE", () => {
  // hiding it would leave an invisible enabled entry: the next toggle save carries the
  // name and the subset law answers 400 with a refusal the operator cannot act on
  assert.deepEqual(toggleChoices(["cron", "skills"], ["kanban"]), ["cron", "kanban", "skills"]);
  assert.deepEqual(toggleChoices(["cron"], []), ["cron"]);
  assert.deepEqual(toggleChoices([], ["kanban", "kanban"]), ["kanban"], "a set, not a list");
  assert.ok(panelSrc.includes("agents-check-off"), "the off-host entry renders dim");
  assert.match(panelSrc, /uncheck it here, or re-enable the capsule in settings/, "and says why");
});

test("an empty tools set is a REAL answer - the agent can only talk", () => {
  assert.equal(agentTogglesNote([]), "No tools. This agent can only talk");
  assert.equal(agentTogglesNote(["cron", "kanban"]), "These are the tools the agent may use");
});

test("the skills allowlist is explicit - empty means none", () => {
  assert.equal(agentSkillsNote([]), "No skills for this agent");
  assert.equal(agentSkillsNote(["probe"]), "These are the skills the agent may use");
  assert.deepEqual(skillOptions({ skills: ["probe", "deploy"] }), ["probe", "deploy"]);
  assert.deepEqual(skillOptions({}), []);
});

test("the plain grey lines are the shared voice of the form", () => {
  assert.equal(agentFeaturesNote(), "Off hides this part of omega from the agent");
  assert.equal(agentCopyNote(), "On means: a copy is made the next time you save");
});

test("the count line reads label and on-of-total", () => {
  assert.equal(agentCountLine("Tools", 15, 15), "Tools: 15 of 15 on");
  assert.equal(agentCountLine("Skills", 0, 3), "Skills: 0 of 3 on");
});

test("a new agent starts with every list the main agent has on, trust among them", () => {
  const main: OmegaAgent = {
    ...roster[0],
    features: ["memory", "web", "cron"],
    switches: { web: false },
    toggles: ["cron", "skills", "trust"],
    skills: ["probe", "deploy"],
    skills_allow: ["probe"],
    inherits: ["skills", "memory"],
  };
  const seeded = seedCreateFromMain(emptyCreateDraft(), main, ["cron", "skills", "trust"]);
  assert.deepEqual(seeded.switches, { memory: true, web: false, cron: true }, "a main-off feature starts off");
  assert.deepEqual(seeded.toggles, ["cron", "skills", "trust"], "trust is one tool in the list");
  assert.deepEqual(seeded.skills_allow, ["probe"]);
  assert.deepEqual(seeded.inherit, { skills: true, soul: false, user: false, memory: true });
  // an explicit list is read as it stands: an entry the main agent has off starts off
  const partial = seedCreateFromMain(
    emptyCreateDraft(),
    { ...main, toggles: ["cron", "skills"], skills_allow: [] },
    ["cron", "skills", "trust"],
  );
  assert.deepEqual(partial.toggles, ["cron", "skills"], "trust is off when main's explicit tools omit it");
  assert.deepEqual(partial.skills_allow, [], "an explicit empty skills list is none on");
});

test("a main row with no toggles or skills_allow keys seeds every offered tool and skill on", () => {
  // the real default row carries no agent config file, so the two lists are absent, not empty
  const main: OmegaAgent = {
    ...roster[0],
    features: ["memory", "web"],
    skills: ["probe", "deploy"],
  };
  const offered = ["cron", "skills", "trust"];
  const seeded = seedCreateFromMain(emptyCreateDraft(), main, offered);
  assert.deepEqual(seeded.toggles, ["cron", "skills", "trust"], "every offered tool is on, trust among them");
  assert.deepEqual(seeded.skills_allow, ["probe", "deploy"], "every skill in main's registry is on");
  assert.deepEqual(seeded.inherit, allInherit(false), "main carries no copy kinds");
  // an agent home with no list is off: only the main row's absent list means all on
  const agent = seedCreateFromMain(
    emptyCreateDraft(),
    { ...roster[1], skills: ["probe", "deploy"] },
    offered,
  );
  assert.deepEqual(agent.toggles, []);
  assert.deepEqual(agent.skills_allow, []);
  // a clone of main inherits the same all-on seed
  const cloned = seedCloneFromSource(emptyCreateDraft(), main, offered);
  assert.deepEqual(cloned.toggles, offered);
  assert.deepEqual(cloned.skills_allow, ["probe", "deploy"]);
});

test("all on and all off flip one list's boxes only", () => {
  assert.deepEqual(switchesAll(["memory", "web"], false), { memory: false, web: false });
  assert.deepEqual(switchesAll(["memory", "web"], true), { memory: true, web: true });
  assert.deepEqual(listAll(["cron", "skills", "trust"], false), []);
  assert.deepEqual(listAll(["cron", "skills", "trust"], true), ["cron", "skills", "trust"]);
  assert.deepEqual(allInherit(true), { skills: true, soul: true, user: true, memory: true });
});

test("the create route's lists ride the follow-up PUT on the new agent", () => {
  const d = draft({
    kind: "scaffold",
    toggles: ["trust", "cron"],
    skills_allow: ["probe"],
    inherit: { skills: true, soul: false, user: false, memory: false },
  });
  const follow = createFollowUp(d);
  assert.ok(follow, "lists need the follow-up PUT");
  assert.equal(follow!.path, "/agents/scout");
  assert.deepEqual(follow!.body, {
    toggles: ["cron", "trust"],
    skills_allow: ["probe"],
    inherit: { skills: true, soul: false, user: false, memory: false },
  });
});

test("a clone with every list switched off sends the empty lists, never its source's", () => {
  const source: OmegaAgent = {
    ...roster[0],
    mode: "normal",
    toggles: ["cron", "skills", "trust"],
    skills_allow: ["probe"],
    inherits: ["skills"],
  };
  const seeded = seedCloneFromSource(emptyCreateDraft(), source);
  assert.deepEqual(seeded.toggles, ["cron", "skills", "trust"], "the clone starts from the source's lists");
  const off = {
    ...seeded,
    name: "copy",
    kind: "clone" as const,
    inherit_from: source.name,
    toggles: listAll(seeded.toggles, false),
    skills_allow: listAll(seeded.skills_allow, false),
    inherit: allInherit(false),
  };
  const follow = createFollowUp(off);
  assert.ok(follow, "an all-off clone still rides the PUT");
  assert.equal(follow!.path, "/agents/copy");
  assert.deepEqual(follow!.body, {
    toggles: [],
    skills_allow: [],
    inherit: { skills: false, soul: false, user: false, memory: false },
  });
});

// the SFC's own half (source pins - the node suite has no DOM) --

test("the panel keeps ONE create form and the list carries the one New agent door", () => {
  const createForms = (panelSrc.match(/class="agents-create"/g) ?? []).length;
  assert.equal(createForms, 1, "one create form, not two near-identical ones");
  assert.ok(!panelSrc.includes(">@</button>"), "the @ duplicate button died");
  assert.ok(!panelSrc.includes("showContCreate"), "the second create form died");
  assert.ok(!panelSrc.includes("<TabBand"), "the roster band (its create '+') died with the Agents tab");
  assert.match(panelSrc, /aria-label="agent kind"/, "the kind choice lives inside the one form");
  // the create door is the merged list's New agent row
  const chatListSrc = readFileSync(join(root, "harness", "store", "ui", "AgentChatList.vue"), "utf8");
  assert.match(chatListSrc, /newAgent: \(\) => openAgentForm\(""\)/, "New agent opens the create form");
});

test("the create form IS the agent pane - a title and a captioned grid, no inline seat", () => {
  assert.match(panelSrc, /class="agents-create"/, "still the ONE form (count pinned above)");
  // the form's title is the pane header: "new agent" when creating
  assert.match(panelSrc, /class="agents-editor-title agents-form-title">\{\{ formModeTitle \}\}/);
  assert.match(panelSrc, /"new agent"/, "the create voice");
  assert.match(panelSrc, /class="agents-editor-grid"/);
  // every create field carries a CAPTION above its input: name, kind, description, model,
  // the one-tool mode switch, the feature switches, plus the kind-conditional fields.
  const createForm = panelSrc.slice(
    panelSrc.indexOf('class="agents-create"'),
    panelSrc.indexOf("<!-- THE SAME PANE"),
  );
  const captions = createForm.match(
    /<span class="agents-field-label">(name|kind|description|system prompt|provider instance|model|maximum turns|one-tool mode|features|tools|skills|copy from the main agent|directive|wake schedule|copy from)<\/span>/g,
  ) ?? [];
  assert.equal(captions.length, 15, "name / kind / description / system prompt / provider instance / model / maximum turns / one-tool mode / features / tools / skills / copy from the main agent plus the kind-conditional fields");
  // the inline seat is retired: the form IS the pane's own face (the roster face left with
  // the Agents tab), so the pane carries no list band at all
  assert.ok(!panelSrc.includes("<RegistryList"), "no roster list beside the form");
  assert.ok(!panelSrc.includes('<TabBand title="Agents">'), "no roster band");
  assert.match(panelSrc, /class="pane agents agents-formpane"/, "the pane mounts in form mode");
  assert.match(panelSrc, /class="agents-editor-error"/);
  assert.match(panelSrc, /class="agents-savebar"/);
  // the one-tool switch and the per-feature switches ride the create form
  assert.match(panelSrc, /aria-label="one-tool mode"/);
  assert.match(panelSrc, /aria-label="feature switches"/);
  assert.match(panelSrc, /v-for="f in createFeatures"/);
  // the spacing mirrors the cron editor's: two full-width columns, the same gutters,
  // the wide fields spanning both, and the 760px container fold to one column.
  assert.match(panelSrc, /grid-template-columns: 1fr 1fr;/, "cron's two columns over the full pane");
  assert.match(panelSrc, /gap: 6px 10px;/, "the field grid's gutters, cron's");
  assert.match(panelSrc, /\.agents-editor-wide \{\s*grid-column: 1 \/ -1;/);
  assert.match(
    panelSrc,
    /@container \(max-width: 760px\) \{\s*\.agents-editor-grid \{\s*grid-template-columns: 1fr;/,
    "one column when the pane is narrow",
  );
});

test("the panel DELETEs the home and names the count before the trigger", () => {
  assert.match(panelSrc, /method: "DELETE"/, "the delete rides DELETE");
  assert.match(panelSrc, /const path = `\/agents\/\$\{encodeURIComponent\(name\)\}`;[\s\S]{0,80}?method: "DELETE"/, "the home, not a flag");
  assert.match(panelSrc, /agentDeleteConfirm\(formName, sessionCountOf\(formName\)\)/, "the confirm names the count");
  assert.match(panelSrc, /session_count/, "the count is the roster row's own fact");
  assert.match(panelSrc, /sessions\?: number/, "the receipt answers the same count");
});

test("the provider renders as a referenced instance picker from settings", () => {
  assert.match(panelSrc, /aria-label="provider instance"/);
  assert.match(panelSrc, /:options="createInstanceOptions"/, "the create select offers the settings instances");
  assert.match(panelSrc, /providerInstances\.value\.map/, "the options come from settings");
  assert.match(
    panelSrc,
    /const path = wantsDefault \? "\/settings\?default=1" : "\/settings";/,
    "the create and default forms read the default slice, an agent's form the plain payload",
  );
  assert.match(panelSrc, /fetch\(path, \{ headers: PANEL_JSON_HEADERS \}\)/, "read from the settings payload");
  assert.match(panelSrc, /k\.key === "provider\.instances"/, "the named instances knob");
  assert.match(panelSrc, /providerInstances\.value = rows/);
  assert.ok(!panelSrc.includes('aria-label="api key"'), "no api key input in the panel");
  assert.ok(!panelSrc.includes('type="password"'), "no secret input at all");
  assert.ok(!panelSrc.includes('aria-label="provider host"'), "no host field");
});

test("the chips render the inherited state and the reset is the layer's unset verb", () => {
  assert.match(panelSrc, /agents-inherit-chip/, "the chip renders");
  assert.match(panelSrc, /chipInherited\(formName, 'system_prompt'\)/, "per-knob state, not a per-form flag");
  assert.match(panelSrc, /chipInherited\(formName, 'provider\.instance'\)/);
  assert.match(panelSrc, /chipInherited\(formName, 'provider\.model_name'\)/);
  assert.match(panelSrc, /chipInherited\(formName, 'max_turns'\)/);
  assert.match(panelSrc, /JSON\.stringify\(\{ unset: \[key\] \}\)/, "reset DELETES the key so it inherits again");
});

test("tools and the skills allowlist render as explicit sets", () => {
  assert.match(panelSrc, /aria-label="tools"/);
  assert.match(panelSrc, /aria-label="skills"/);
  assert.match(panelSrc, /aria-label="copy from the main agent"/);
  assert.match(panelSrc, /agentTogglesNote\(/, "the tools note is the shared voice");
  assert.match(panelSrc, /agentSkillsNote\(/, "the allowlist note is the shared voice");
  assert.match(panelSrc, /agentFeaturesNote\(/, "the features note is the shared voice");
  assert.match(panelSrc, /agentCopyNote\(/, "the copy note is the shared voice");
  assert.match(panelSrc, /v-for="m in toggleChoicesFor\(formName\)"/, "the union set (an off-host entry stays visible)");
  assert.match(panelSrc, /v-for="m in createToolChoices"/, "the create form offers the tools too");
  assert.match(panelSrc, /v-for="s in skillOptionsFor\(formName\)"/);
  assert.match(panelSrc, /v-for="s in createSkills"/);
  assert.match(panelSrc, /v-for="kind in AGENT_INHERIT_KINDS"[\s\S]{0,160}create\.inherit\[kind\]/, "the create form's copy list");
});

test("every list carries its count line and the two all on / all off buttons", () => {
  assert.equal((panelSrc.match(/agentCountLine\(/g) ?? []).length, 8, "four lists in each form");
  assert.equal((panelSrc.match(/setCreateFeatures\(true\)/g) ?? []).length, 1);
  assert.equal((panelSrc.match(/setCreateTools\(true\)/g) ?? []).length, 1);
  assert.equal((panelSrc.match(/setCreateSkills\(true\)/g) ?? []).length, 1);
  assert.equal((panelSrc.match(/setCreateCopy\(true\)/g) ?? []).length, 1);
  assert.equal((panelSrc.match(/setEditFeatures\(formName, true\)/g) ?? []).length, 1);
  assert.equal((panelSrc.match(/setEditTools\(formName, true\)/g) ?? []).length, 1);
  assert.equal((panelSrc.match(/setEditSkills\(formName, true\)/g) ?? []).length, 1);
  assert.equal((panelSrc.match(/setEditCopy\(formName, true\)/g) ?? []).length, 1);
  assert.equal((panelSrc.match(/>all on</g) ?? []).length, 8, "one all on per list");
  assert.equal((panelSrc.match(/>all off</g) ?? []).length, 8, "one all off per list");
  assert.match(
    panelSrc,
    /<BandButton class="agents-mini-btn" label="all off" @click="setCreateTools\(false\)">all off<\/BandButton>/,
    "the buttons ride the kit button (type=button by default: a click never saves the form)",
  );
});

test("the create draft seeds from main once, when the form opens", () => {
  assert.match(
    panelSrc,
    /if \(!createSeeded\.value && profiles\.value\.length\) \{\s*seedCreateFromMain\(create, mainRow\.value, toggleNames\.value\);\s*createSeeded\.value = true;/,
    "a roster reload never overwrites the operator's unsaved boxes",
  );
  assert.equal(
    (panelSrc.match(/seedCreateFromMain\(/g) ?? []).length,
    1,
    "one seed site only",
  );
});

test("the clone door sends the landed inherit_from create (no duplicate endpoint)", () => {
  assert.match(panelSrc, /createRequest\(create\)/, "the routing is the pure function");
  assert.match(panelSrc, /cloneCandidates/, "the source picker lists the other homes");
  assert.match(rowsSrc, /inherit_from: from/);
  // the old duplicate route never comes back: clone is a CREATE, not an @
  assert.ok(!panelSrc.includes("/duplicate"), "no duplicate endpoint");
  assert.ok(!panelSrc.includes("/clone"), "no clone endpoint either - POST /agents with inherit_from is the door");
});
