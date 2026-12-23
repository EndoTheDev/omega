// omega webui: the agents panel's EDIT WRITE - the pure diff behind PUT /agents/{name}.
import { test } from "node:test";
import assert from "node:assert/strict";

import {
  AGENT_INHERIT_KINDS,
  createAgentSettings,
  createFollowUp,
  createInheritNote,
  createRequest,
  editDraftFrom,
  editRequest,
  emptyCreateDraft,
  fieldChips,
  offSwitches,
  seedCloneFromSource,
  switchesFrom,
  type AgentEditDraft,
  type OmegaAgent,
  type SettingsScope,
} from "../../harness/agents/ui/agentsRows.ts";

const scope: SettingsScope = {
  name: "scout",
  groups: [
    {
      key: "provider",
      overridden: false,
      knobs: [
        { key: "provider.instance", value: "default", overridden: false },
        { key: "provider.model_name", value: "glm-5.3", overridden: false },
      ],
    },
    { key: "system_prompt", overridden: false, knobs: [{ key: "system_prompt", value: "main prompt", overridden: false }] },
    { key: "max_turns", overridden: false, knobs: [{ key: "max_turns", value: 100, overridden: false }] },
  ],
};

const chips = fieldChips(scope);

const saved: OmegaAgent = {
  name: "scout",
  dir: "/home/x/.omega/agents/scout",
  description: "probe duty",
  skill_count: 0,
  memory_size: 0,
  session_count: 0,
};

function draft(over: Partial<AgentEditDraft> = {}): AgentEditDraft {
  const inherit = {} as Record<(typeof AGENT_INHERIT_KINDS)[number], boolean>;
  for (const kind of AGENT_INHERIT_KINDS) inherit[kind] = false;
  return {
    description: "probe duty",
    system_prompt: "main prompt",
    provider_instance: "default",
    model_name: "glm-5.3",
    max_turns: "100",
    toggles: [],
    skills_allow: [],
    inherit,
    mode: "normal",
    acting_mode: "act",
    switches: {},
    ...over,
  };
}

test("an untouched draft writes nothing at all (the no-changes beat)", () => {
  assert.equal(editRequest(draft(), saved, chips), null);
});

test("a NUMBER from the number input does not kill the save (the live repro)", () => {
  const body = editRequest(draft({ max_turns: 7 }), saved, chips);
  assert.ok(body, "the save still builds a body");
  assert.equal(body!.max_turns, 7, "the typed cap is the one number that changed");
  assert.equal(Object.keys(body!).length, 1, "nothing else rode along");
});

test("clearing the number box is the reset verb, not a zero cap", () => {
  const body = editRequest(draft({ max_turns: "" }), saved, chips);
  assert.deepEqual(body, { unset: ["max_turns"] });
});

test("the diff carries only what changed, and sets compare as sets", () => {
  const body = editRequest(
    draft({ toggles: ["cron"], skills_allow: ["probe"], provider_instance: "work" }),
    { ...saved, toggles: [], skills_allow: ["probe"] },
    chips,
  );
  assert.deepEqual(body, { provider_instance: "work", toggles: ["cron"] });
  // the same set in another order is NOT a change
  assert.equal(
    editRequest(draft({ toggles: ["b", "a"] }), { ...saved, toggles: ["a", "b"] }, chips),
    null,
  );
});

test("an inherited knob that was typed over is written; an equal value is not", () => {
  assert.deepEqual(
    editRequest(draft({ system_prompt: "agent prompt" }), saved, chips),
    { system_prompt: "agent prompt" },
  );
  // typing main's own value leaves the knob INHERITED (no phantom override)
  assert.equal(editRequest(draft({ system_prompt: "main prompt" }), saved, chips), null);
  // and an explicitly empty prompt IS an authored value (the layer law)
  assert.deepEqual(editRequest(draft({ system_prompt: "" }), saved, chips), { system_prompt: "" });
});

test("the inherit flags travel as one block when any kind flips", () => {
  const d = draft();
  d.inherit.skills = true;
  const body = editRequest(d, saved, chips);
  assert.deepEqual(body, { inherit: { skills: true, soul: false, user: false, memory: false } });
  assert.equal(editRequest(d, { ...saved, inherits: ["skills"] }, chips), null);
});

// the mode and the per-feature switches on the edit wire (one-tool mode card 2) --

test("the mode rides the PUT only when it changed, and the reopen reads it back", () => {
  // the pane pre-fills from the roster row: one-tool + one off feature
  const savedRow: OmegaAgent = {
    ...saved,
    mode: "one-tool",
    switches: { "the board": false },
    features: ["memory", "the board", "skills"],
  };
  const seeded = editDraftFrom(savedRow, chips);
  assert.equal(seeded.mode, "one-tool", "the reopened pane keeps the mode");
  assert.equal(seeded.switches["the board"], false, "the off feature is off");
  assert.equal(seeded.switches.memory, true, "an absent switch reads on");
  assert.equal(seeded.switches.skills, true);
  assert.equal(editRequest(seeded, savedRow, chips), null, "an untouched reopened draft writes nothing");

  // flipping the mode back to normal sends the mode alone
  assert.deepEqual(editRequest({ ...seeded, mode: "normal" }, savedRow, chips), { mode: "normal" });
});

test("the switch map travels as the OFF set only, and turning one on drops it", () => {
  const savedRow: OmegaAgent = {
    ...saved,
    mode: "normal",
    switches: { "the board": false },
    features: ["memory", "the board"],
  };
  const seeded = editDraftFrom(savedRow, chips);
  // turning skills off (a new off feature) sends the whole off map
  const body = editRequest({ ...seeded, switches: { memory: true, "the board": false, skills: false } }, savedRow, chips);
  assert.deepEqual(body, { switches: { skills: false, "the board": false } });
  // turning the board back on leaves an empty map: the layer drops the block, every feature on
  assert.deepEqual(
    editRequest({ ...seeded, switches: { memory: true, "the board": true } }, savedRow, chips),
    { switches: {} },
  );
  // the same set in another insertion order is NOT a change
  assert.equal(
    editRequest({ ...seeded, switches: { "the board": false, memory: true } }, savedRow, chips),
    null,
  );
});

test("switchesFrom seeds every served feature and offSwitches keeps only the false ones", () => {
  const row: OmegaAgent = {
    ...saved,
    switches: { "the board": false, web: false },
    features: ["memory", "the board", "web"],
  };
  assert.deepEqual(switchesFrom(row), { memory: true, "the board": false, web: false });
  assert.deepEqual(offSwitches(switchesFrom(row)), { web: false, "the board": false });
  assert.deepEqual(offSwitches({ memory: true }), {});
  assert.deepEqual(switchesFrom({ ...saved }), {}, "no served features, no switches");
});

test("a clone source seeds the create draft's mode, acting mode, switches and lists", () => {
  const row: OmegaAgent = {
    ...saved,
    mode: "one-tool",
    acting_mode: "dry-run",
    switches: { "the board": false },
    features: ["memory", "the board"],
    toggles: ["cron", "trust"],
    skills_allow: ["probe"],
    inherits: ["skills"],
  };
  const draft = seedCloneFromSource(emptyCreateDraft(), row);
  assert.equal(draft.mode, "one-tool", "the clone keeps its source's mode");
  assert.equal(draft.acting_mode, "dry-run", "the clone keeps its source's acting mode");
  assert.deepEqual(draft.switches, { memory: true, "the board": false });
  assert.deepEqual(draft.toggles, ["cron", "trust"]);
  assert.deepEqual(draft.skills_allow, ["probe"]);
  assert.deepEqual(draft.inherit, { skills: true, soul: false, user: false, memory: false });
  assert.deepEqual(createRequest({ ...draft, kind: "clone", name: "copy", inherit_from: "scout" }), {
    path: "/agents",
    body: {
      name: "copy",
      mode: "one-tool",
      acting_mode: "dry-run",
      switches: { "the board": false },
      description: "",
      inherit_from: "scout",
    },
  });
  // absent mode reads normal; every served feature defaults on
  const plain = seedCloneFromSource(emptyCreateDraft(), { ...saved, features: ["memory"] });
  assert.equal(plain.mode, "normal");
  assert.equal(plain.acting_mode, "act", "an existing source with no acting mode is act");
  assert.deepEqual(plain.switches, { memory: true });
  assert.deepEqual(plain.toggles, []);
});

// the modes of acting on the edit wire: a second field beside mode, never an overload --

test("an existing agent with no acting mode writes nothing and reads act", () => {
  const seeded = editDraftFrom(saved, chips);
  assert.equal(seeded.acting_mode, "act");
  assert.equal(editRequest(seeded, saved, chips), null, "the existing agent's draft is unchanged");
});

test("acting mode rides the PUT only when it changed, and the agent mode is untouched", () => {
  const seeded = editDraftFrom({ ...saved, mode: "one-tool", acting_mode: "act" }, chips);
  assert.deepEqual(
    editRequest({ ...seeded, acting_mode: "explain-only" }, { ...saved, mode: "one-tool", acting_mode: "act" }, chips),
    { acting_mode: "explain-only" },
  );
  assert.deepEqual(
    editRequest({ ...seeded, acting_mode: "dry-run" }, { ...saved, mode: "one-tool", acting_mode: "act" }, chips),
    { acting_mode: "dry-run" },
  );
  // both fields in one save: each rides its own key, neither folds into the other
  assert.deepEqual(
    editRequest({ ...seeded, mode: "normal", acting_mode: "dry-run" }, { ...saved, mode: "one-tool", acting_mode: "act" }, chips),
    { mode: "normal", acting_mode: "dry-run" },
  );
});

test("a new agent starts in act, and a clone carries its source's acting mode", () => {
  assert.equal(emptyCreateDraft().acting_mode, "act", "a new agent starts in act");
  const req = createRequest(emptyCreateDraft());
  assert.equal(req, null);
  const fresh = createRequest({ ...emptyCreateDraft(), name: "scout" });
  assert.ok(fresh);
  assert.equal(fresh!.body.acting_mode, "act");
});

// the settings of this agent on the create door (the group "Settings of this agent")

test("a new agent starts with every setting of its own on inherit", () => {
  const d = emptyCreateDraft();
  assert.equal(d.system_prompt, "", "system prompt starts empty = inherit");
  assert.equal(d.provider_instance, "", "provider instance starts empty = inherit");
  assert.equal(d.model_name, "", "model starts empty = inherit");
  assert.equal(String(d.max_turns), "", "max turns start empty = inherit");
  const req = createRequest({ ...d, name: "scout" });
  assert.ok(req);
  for (const key of ["system_prompt", "provider_instance", "model_name", "max_turns"]) {
    assert.equal(req!.body[key], undefined, `an untouched ${key} is never written`);
  }
  const follow = createFollowUp({ ...d, name: "scout" });
  assert.ok(follow);
  for (const key of ["system_prompt", "provider_instance", "max_turns"]) {
    assert.equal(follow!.body[key], undefined, `an untouched ${key} stays absent on the follow-up PUT`);
  }
});

test("createAgentSettings sends only the settings the operator named, max turns as a number", () => {
  const named = createAgentSettings({
    system_prompt: " be brief ",
    provider_instance: " work ",
    max_turns: " 7 ",
  });
  assert.equal(named.invalid, undefined);
  assert.deepEqual(named.fields, {
    system_prompt: "be brief",
    provider_instance: "work",
    max_turns: 7,
  });
  assert.deepEqual(
    createAgentSettings({ system_prompt: "", provider_instance: "", max_turns: "" }).fields,
    {},
    "every empty field is the inherit state, left off the wire",
  );
  assert.deepEqual(
    createAgentSettings({ system_prompt: "", provider_instance: "", max_turns: 0 }).fields,
    { max_turns: 0 },
    "0 is a real turn cap, never folded into inherit",
  );
  for (const bad of ["7x", 1.5, -1]) {
    const out = createAgentSettings({ system_prompt: "", provider_instance: "", max_turns: bad });
    assert.match(out.invalid ?? "", /max turns/);
    assert.equal(out.fields.max_turns, undefined);
  }
});

test("createInheritNote names the main agent's value beside the inherited field", () => {
  const mainScope: SettingsScope = {
    name: "default",
    groups: [
      {
        key: "provider",
        overridden: true,
        knobs: [
          { key: "provider.instance", value: "work", overridden: true },
          { key: "provider.model_name", value: "glm-5.4", overridden: true },
        ],
      },
      { key: "system_prompt", overridden: true, knobs: [{ key: "system_prompt", value: "be brief", overridden: true }] },
      { key: "max_turns", overridden: true, knobs: [{ key: "max_turns", value: 40, overridden: true }] },
    ],
  };
  assert.equal(createInheritNote(mainScope, "system_prompt"), "system prompt inherited from main (be brief)");
  assert.equal(createInheritNote(mainScope, "provider.instance"), "provider inherited from main (work)");
  assert.equal(createInheritNote(mainScope, "max_turns"), "max turns inherited from main (40)");
  assert.equal(
    createInheritNote(undefined, "system_prompt"),
    "system prompt inherited from main",
    "an unread default scope keeps the note without a value",
  );
});
