// omega webui: unit tests for the agents surface (cards +
// + ). Two layers, matching the house patterns:
// agentsRows.ts (PURE): the display contracts - model voice, honest
//   memory (0 = "-", never "0b"), empty-state rules, the status
//   vocabulary (dot + word);
// AgentsPanel.vue: the wire contract - the panel fetches /agents
// and PUT/POST /agents ({name}?), and RENDERS NO
//   SESSION SURFACE: the expansion is details + edit.
// Run: node --test webui/test/ (node >= 23 runs TS natively)
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

import {
  agentSessionDescription,
  agentSessionTitle,
  agentsListIsEmpty,
  defaultAgentDraft,
  defaultAgentSaved,
  editRequest,
  fieldChips,
} from "../../harness/agents/ui/agentsRows.ts";

const here = dirname(fileURLToPath(import.meta.url));
const modules = join(here, "..", "..");

function read(...parts: string[]): string {
  return readFileSync(join(modules, ...parts), "utf8");
}

// agentsRows.ts: display contracts

test("agent session title: label, else the untitled name - never a cut id", () => {
  assert.equal(agentSessionTitle({ id: "abcdef1234567890", label: "nightly probe" }), "nightly probe");
  assert.equal(agentSessionTitle({ id: "abcdef1234567890" }), "New chat");
});

test("agent session description: the trimmed summary, empty until one is made", () => {
  assert.equal(agentSessionDescription({ description: "  the chat about the nightly  " }), "the chat about the nightly");
  assert.equal(agentSessionDescription({}), "");
  assert.equal(agentSessionDescription({ description: "   " }), "");
});

test("the delete confirm names an untitled chat New chat - never its session id", () => {
  const app = read("webui", "app", "app.vue");
  const at = app.indexOf("function askDelete(");
  assert.ok(at >= 0, "askDelete lives in app.vue");
  const body = app.slice(at, app.indexOf("\n  }", at));
  const line = body.split("\n").find((l) => l.includes("deleteLabel.value"));
  assert.ok(line, "askDelete sets the confirm label");
  assert.match(line!, /s\?\.label \|\| "New chat"/, "the label falls back to the untitled name");
  assert.ok(!line!.includes(".id"), "the session id never becomes the visible name");
});

test("agents list is never empty by construction: default exists", () => {
  const one = [{ name: "default", skill_count: 0, memory_size: 0 }];
  assert.equal(agentsListIsEmpty(one), false, "a default-only home renders one row");
  assert.equal(agentsListIsEmpty([]), true);
});

// AgentsPanel.vue: the wire contract

test("AgentsPanel fetches the real endpoints (the wiring pass folded omega.ts in)", () => {
  const vue = read("webui", "..", "harness", "agents", "ui", "AgentsPanel.vue");
  assert.match(vue, /["'`]\/agents["'`]/, "GET inventory");
  assert.match(vue, /\/agents\/\$\{[^}]+\}["'`]/, "the agent-scoped PUT route");
  assert.match(vue, /method: ["'`]PUT["'`]/, "the edit is a PUT");
  assert.match(vue, /method: ["'`]POST["'`]/, "scaffold POST");
  // the form pane reads the host definitions and the capsule vocabulary it offers
  assert.match(vue, /fetch\(path, \{ headers: PANEL_JSON_HEADERS \}\)/, "the edit form reads the host definitions");
  assert.match(vue, /wantsDefault \? "\/settings\?default=1" : "\/settings"/, "the default slice for the default agent and the create form");
  assert.match(vue, /fetch\("\/modules", \{ headers: PANEL_JSON_HEADERS \}\)/, "the toggle vocabulary rides GET /modules");
});

// --, the expansion is details + edit --

test("AgentsPanel expansion carries the edit affordance, not sessions", () => {
  const vue = read("webui", "..", "harness", "agents", "ui", "AgentsPanel.vue");
  assert.match(vue, /class="agents-edit"/, "the edit form renders");
  assert.match(vue, /saveAgentEdit/, "the save affordance exists");
  // 0.17.3 make-over: the field set is the definition.
  for (const field of ["agent description", "system prompt", "provider instance", "model name", "max turns"]) {
    assert.match(vue, new RegExp(`aria-label="${field.replace(/ /g, "\\s")}"`), `the ${field} field is reachable`);
  }
  // SECRET-FREE (agent/configedit.go law 2).
  for (const dead of ["aria-label=\"api key\"", "aria-label=\"provider host\"", "aria-label=\"provider type\""]) {
    assert.ok(!vue.includes(dead), `the ${dead} field died with the secret-free law`);
  }
  // DEAD surfaces: the tab renders no session rows, no session button, no session
  // fetch.
  assert.doesNotMatch(vue, /agents-sessions/, "the session list died");
  assert.doesNotMatch(vue, /new session as this agent/, "the new-session button died");
  assert.doesNotMatch(vue, /fetch\([^)]*\/sessions/, "no session fetch rides the tab");
  assert.doesNotMatch(vue, /loadSessions|openAgentSession|newSessionAs/, "the session code died");
});

test("the default agent gets the same form, without the inherit rows", () => {
  const vue = read("webui", "..", "harness", "agents", "ui", "AgentsPanel.vue");
  assert.doesNotMatch(vue, /agents-readonly-note/, "the read-only note is gone");
  assert.match(vue, /const isDefaultForm = computed/, "the default agent is the same edit form");
  assert.match(vue, /agents-home-config-note/, "the form names where its values are saved");
  assert.match(vue, /values are saved in the home config/, "the home config note");
  // every inherit affordance and the copy block are gated off the default form
  for (const gate of [
    /v-if="!isDefaultForm && chipInherited\(/,
    /v-else-if="!isDefaultForm"/,
    /:inherit-row="!isDefaultForm"/,
    /v-if="!isDefaultForm"\s+class="agents-editor-btn danger"/,
  ]) {
    assert.match(vue, gate, `the default form carries no inherit row: ${gate}`);
  }
  assert.match(vue, /v-if="!isDefaultForm"\s+class="agents-editor-field agents-editor-wide">\s+<div class="agents-field-head">\s+<span class="agents-field-label">copy from the main agent<\/span>/, "the copy block is off the default form");
});

test("the default agent's draft reads the home config scope, and an untouched form sends nothing", () => {
  const row = {
    name: "default",
    dir: "/home/omega",
    skill_count: 0,
    memory_size: 0,
    session_count: 0,
    mode: "one-tool",
    acting_mode: "explain-only",
    features: ["memory", "the board"],
    switches: { memory: false },
  };
  const scope = {
    name: "default",
    groups: [
      {
        key: "provider",
        overridden: true,
        knobs: [
          { key: "provider.instance", value: "work", overridden: true },
          { key: "provider.model_name", value: "main-model", overridden: true },
        ],
      },
      { key: "system_prompt", overridden: true, knobs: [{ key: "system_prompt", value: "be brief", overridden: true }] },
      { key: "description", overridden: true, knobs: [{ key: "description", value: "the main agent", overridden: true }] },
      { key: "max_turns", overridden: true, knobs: [{ key: "max_turns", value: 40, overridden: true }] },
    ],
  };
  const draft = defaultAgentDraft(row, scope);
  assert.equal(draft.description, "the main agent");
  assert.equal(draft.system_prompt, "be brief");
  assert.equal(draft.provider_instance, "work");
  assert.equal(draft.model_name, "main-model");
  assert.equal(String(draft.max_turns), "40");
  assert.equal(draft.mode, "one-tool");
  assert.equal(draft.acting_mode, "explain-only");
  assert.equal(draft.switches.memory, false);
  assert.deepEqual(draft.inherit, { skills: false, soul: false, user: false, memory: false });

  // untouched: nothing to write; the diff base is the scope's own value
  assert.equal(editRequest(draft, defaultAgentSaved(row, scope), fieldChips(scope)), null);

  // a model change rides the same agent-form wire (the shell maps it onto the home config)
  const saved = defaultAgentSaved(row, scope);
  const body = editRequest({ ...draft, model_name: "new-model" }, saved, fieldChips(scope));
  assert.deepEqual(body, { model_name: "new-model" });
});

// -- the list contract --

test("AgentsPanel coerces a 200/null body, never crashes the render", () => {
  const vue = read("webui", "..", "harness", "agents", "ui", "AgentsPanel.vue");
  // Trust boundary: the shell may answer a route with the app's page or a null body,
  // so every list read goes through the one guard before it parses anything.
  assert.doesNotMatch(vue, /res\.json\(\)/, "no body is parsed straight off a response");
  for (const guard of [
    /readPanelJSON<OmegaAgent\[\]>\("\/agents", res/,
    /readPanelJSON<OmegaAgent>\(path, res, modules\.value\)/,
    /models\?: string\[\];/,
  ]) {
    assert.match(vue, guard, `every read is guarded: ${guard}`);
  }
});

// --: the Agents merge (one tab) --

test("the merged chats list joins the wake roster for the agent row's Sleep verb", () => {
  // the roster join moved with the rows: the Agents tab (the roster panel) is gone and
  // the left bar's merged list carries the agents and their chats.
  const list = read("webui", "..", "harness", "store", "ui", "AgentChatList.vue");
  assert.match(list, /fetch\("\/agents\/roster", \{ headers: PANEL_JSON_HEADERS \}\)/, "the roster loads with the agents");
  assert.match(list, /return !!r && rowStatus\(r\) !== "sleeping";/, "the status word is the roster voice");
  assert.match(list, /awake: isAwake\(a\.name\)/, "the row menu's Sleep verb rides the roster state");
  assert.match(list, /agentDescriptionText\(group\.agent\)/, "the closed row carries the agent's description");
  assert.doesNotMatch(list, /import ContinuousPanel|<ContinuousPanel/, "no panel import or mount survives");
  const panel = read("webui", "..", "harness", "agents", "ui", "AgentsPanel.vue");
  assert.doesNotMatch(panel, /wakeIndex/, "the roster join left the form pane");
});