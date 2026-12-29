// omega webui: the settings page's agent values - the scope tabs are gone, the page
// shows only what counts for all of omega, and the settings of one agent live in the
// form of that agent.
//
// Two layers, same as the other settings suites:
// the PURE helpers in composables/omega.ts (normalizeSettingsPayload still parses the
//     scopes slice the agent forms read);
// the component's WIRING (SettingsTab.vue, AgentsPanel.vue) - source assertions,
//     because the unit suite has no DOM.
// Run: node --test webui/test/ (node >= 23 runs TS natively)
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import { normalizeSettingsPayload } from "../app/composables/omega.ts";

const SETTINGS_TAB = readFileSync(
  fileURLToPath(new URL("../app/components/settings/SettingsTab.vue", import.meta.url)),
  "utf8",
);
const AGENTS_PANEL = readFileSync(
  fileURLToPath(new URL("../../harness/agents/ui/AgentsPanel.vue", import.meta.url)),
  "utf8",
);

// one scope as the server's settingsScopes emits it.
function scopePayload(overrides: Record<string, unknown> = {}) {
  const knob = (key: string, value: unknown, overridden: boolean) => ({ key, value, overridden });
  const groups = [
    {
      key: "provider",
      overridden: false,
      knobs: [
        knob("provider.instance", overrides["provider.instance"] ?? "default", "provider.instance" in overrides),
        knob("provider.model_name", "llama", "provider.model_name" in overrides),
      ],
    },
    {
      key: "description",
      overridden: false,
      knobs: [knob("description", overrides.description ?? "helper agent", "description" in overrides)],
    },
    {
      key: "max_turns",
      overridden: false,
      knobs: [knob("max_turns", overrides.max_turns ?? 42, "max_turns" in overrides)],
    },
  ];
  return { name: "alpha", groups };
}

// normalizeSettingsPayload: the scopes half of the wire the agent forms read

test("normalize keeps a well-formed scope: name, group order, overridden flags", () => {
  const out = normalizeSettingsPayload({
    groups: [],
    scopes: [scopePayload({ "provider.model_name": true, max_turns: 7 })],
  });
  assert.equal(out.scopes.length, 1);
  const scope = out.scopes[0];
  assert.equal(scope.name, "alpha");
  assert.deepEqual(
    scope.groups.map((g) => g.key),
    ["provider", "description", "max_turns"],
  );
  const model = scope.groups[0].knobs.find((k) => k.key === "provider.model_name");
  assert.equal(model?.overridden, true);
  const instance = scope.groups[0].knobs.find((k) => k.key === "provider.instance");
  assert.equal(instance?.overridden, false);
});

test("normalize ALWAYS answers an array of scopes (missing key = empty world)", () => {
  for (const raw of [{ groups: [] }, { groups: [], scopes: null }, { groups: [], scopes: "nope" }, {}]) {
    assert.deepEqual(normalizeSettingsPayload(raw).scopes, []);
  }
  assert.deepEqual(normalizeSettingsPayload({ groups: [], scopes: [] }).scopes, []);
});

test("normalize drops malformed scopes and keeps the rest", () => {
  const out = normalizeSettingsPayload({
    groups: [],
    scopes: [
      null,
      "nope",
      { groups: [] }, // no name
      { name: "" }, // empty name
      { name: "beta" }, // no groups array
      { name: "gamma", groups: [null, { key: "provider" }, { key: "provider", knobs: [null, { key: "provider.instance" }] }] },
    ],
  });
  assert.deepEqual(out.scopes.map((s) => s.name), ["gamma"]);
  assert.equal(out.scopes[0].groups.length, 1);
  assert.equal(out.scopes[0].groups[0].knobs.length, 0);
});

test("normalize keeps a scope error string and drops an empty one", () => {
  const withError = normalizeSettingsPayload({
    groups: [],
    scopes: [{ name: "alpha", groups: [], error: "parse config.yaml: bad indent" }],
  });
  assert.equal(withError.scopes[0].error, "parse config.yaml: bad indent");
  const empty = normalizeSettingsPayload({
    groups: [],
    scopes: [{ name: "alpha", groups: [], error: "" }],
  });
  assert.equal("error" in empty.scopes[0], false);
});

// SettingsTab.vue: the page carries no scope tab and no per-agent row

test("the settings page renders no scope tab", () => {
  for (const dead of [
    "settings-scopes",
    "settings-scope-tab",
    "settings-content-head",
    "scopeTabs",
    "selectScope",
    "scopeStates",
    "scopeLocks",
    "scopeMessage",
    "activeScope",
    "fetchSettingsScopes",
    "updateAgentConfig",
    "scopeConfigDiff",
    "scopeKnobDiffersFromMain",
  ]) {
    assert.ok(!SETTINGS_TAB.includes(dead), `the scope tab left the page (${dead})`);
  }
  assert.ok(!SETTINGS_TAB.includes('role="tablist"'), "no settings tablist remains");
  assert.ok(!SETTINGS_TAB.includes("differs from main"), "no dot names main as its base");
});

test("the settings page hides the agent's own knobs and keeps the omega-wide ones", () => {
  // the three agent values the schema still carries as knobs are filtered out of every
  // list the page renders (the column, the search, the pages, the owner lookup)
  assert.match(
    SETTINGS_TAB,
    /const AGENT_VALUE_KNOBS = new Set\(\["provider\.serving", "provider\.model_name", "max_turns"\]\);/,
  );
  assert.match(
    SETTINGS_TAB,
    /knobs: group\.knobs\.filter\(\(knob\) => !AGENT_VALUE_KNOBS\.has\(knob\.key\)\)/,
    "the page's groups drop the agent-owned knobs",
  );
  assert.match(SETTINGS_TAB, /\.\.\.settingsGroups\.value,/, "the column, search and owner lookup read the filtered groups");
  assert.ok(!SETTINGS_TAB.includes("...groups.value,"), "the raw schema groups never reach the column");
});

test("the settings page's dot and reset name the config default", () => {
  assert.match(SETTINGS_TAB, /const dotLabel = "differs from default";/);
  assert.match(SETTINGS_TAB, /const resetLabel = "reset to default";/);
  assert.match(SETTINGS_TAB, /knobDiffersFromDefault\(knobValue\(group, knob\), knob\.default\)/);
});

test("the config menu acts on the main config.yaml only", () => {
  assert.match(SETTINGS_TAB, /const configTargetLabel = "main config\.yaml";/);
  assert.match(SETTINGS_TAB, /caption: configTargetLabel/);
});

// the agent form owns the settings of one agent

test("the agent form carries the group Settings of this agent on both forms", () => {
  assert.equal(
    (AGENTS_PANEL.match(/class="agents-group-title agents-editor-wide">Settings of this agent</g) ?? []).length,
    2,
    "one group heading on the create form and one on the edit form",
  );
  const create = AGENTS_PANEL.slice(
    AGENTS_PANEL.indexOf('class="agents-create"'),
    AGENTS_PANEL.indexOf("<!-- THE SAME PANE", AGENTS_PANEL.indexOf('class="agents-create"')),
  );
  for (const label of [
    "agent description",
    "provider instance",
    "model name",
    "max turns",
  ]) {
    assert.ok(create.includes(`aria-label="${label}"`), `the create form carries the ${label} field`);
  }
  // the agent's own text lives in soul.md: the form carries no prompt field at all
  assert.equal(AGENTS_PANEL.includes('aria-label="system prompt"'), false, "the form carries no system prompt field");
  assert.equal(AGENTS_PANEL.includes("system_prompt"), false, "the form never names the retired key");
  assert.match(AGENTS_PANEL, /createInheritNote\(mainScope, "provider\.instance"\)/);
  assert.match(AGENTS_PANEL, /createInheritNote\(mainScope, "max_turns"\)/);
  assert.match(AGENTS_PANEL, /scopeValue\(mainScope(?:\.value)?, "provider\.instance"\)/, "the inherit option names main's instance");
});

test("the form carries no Copy button and no inherit switches", () => {
  // a folder agent reads main's files live when it has none of its own: there is no
  // switch to copy, so the form shows no copy block and names no inherit kinds
  assert.equal(AGENTS_PANEL.includes("copy from the main agent"), false, "the copy block is gone from both forms");
  assert.equal(AGENTS_PANEL.includes("AGENT_INHERIT_KINDS"), false, "the panel imports no inherit kinds");
});

test("the edit form's inherit notes show the value of the main agent beside it", () => {
  assert.match(AGENTS_PANEL, /chipInherited\(formName, 'provider\.instance'\)[\s\S]{0,360}?fieldNote\(formName, "provider\.instance"\)/);
  assert.match(AGENTS_PANEL, /chipInherited\(formName, 'provider\.model_name'\)[\s\S]{0,360}?fieldNote\(formName, "provider\.model_name"\)/);
  assert.match(AGENTS_PANEL, /chipInherited\(formName, 'max_turns'\)[\s\S]{0,360}?fieldNote\(formName, "max_turns"\)/);
});
