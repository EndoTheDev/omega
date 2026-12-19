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
  agentMemoryText,
  agentModelText,
  agentSessionTitle,
  agentSkillsText,
  agentsListIsEmpty,
} from "../../harness/agents/ui/agentsRows.ts";

const here = dirname(fileURLToPath(import.meta.url));
const modules = join(here, "..", "..");

function read(...parts: string[]): string {
  return readFileSync(join(modules, ...parts), "utf8");
}

// agentsRows.ts: display contracts

test("agent model voice: model_name wins, default falls back to home-config voice", () => {
  const scout: any = { name: "scout", skill_count: 0, memory_size: 0, model_name: "qwen3" };
  assert.equal(agentModelText(scout), "qwen3");
  const bare: any = { name: "default", skill_count: 0, memory_size: 0 };
  assert.equal(agentModelText(bare), "(home config)");
  const orphan: any = { name: "newborn", skill_count: 0, memory_size: 0 };
  assert.equal(agentModelText(orphan), "", "a non-default agent with no model shows nothing (its layer decides)");
});

test("agent memory text: honest zero, never a phantom 0b", () => {
  assert.equal(agentMemoryText({ name: "a", skill_count: 0, memory_size: 0 } as any), "-");
  assert.equal(agentMemoryText({ name: "a", skill_count: 0, memory_size: 12 } as any), "12b");
  assert.equal(agentMemoryText({ name: "a", skill_count: 0, memory_size: 4096 } as any), "4kb");
  assert.equal(agentMemoryText({ name: "a", skill_count: 0, memory_size: 2500 } as any), "2kb");
});

test("agent skills text: names when present, empty string when none", () => {
  assert.equal(agentSkillsText({ name: "a", skill_count: 2, memory_size: 0, skills: ["deploy", "probe"] } as any), "deploy, probe");
  assert.equal(agentSkillsText({ name: "a", skill_count: 0, memory_size: 0 } as any), "");
});

test("agent session title: label, else truncated id (sessions-sidebar voice)", () => {
  assert.equal(agentSessionTitle({ id: "abcdef1234567890", label: "nightly probe" }), "nightly probe");
  assert.equal(agentSessionTitle({ id: "abcdef1234567890" }), "abcdef123456...");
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
  assert.match(vue, /fetch\("\/settings", \{ headers: PANEL_JSON_HEADERS \}\)/, "the edit form reads the host definitions");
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

test("the default agent is read-only in the form (its config is the home config)", () => {
  const vue = read("webui", "..", "harness", "agents", "ui", "AgentsPanel.vue");
  assert.match(vue, /formName === DefaultAgentName/, "the default agent branches off");
  assert.match(vue, /agents-readonly-note/, "the read-only note explains why");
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
  assert.doesNotMatch(panel, /wakeIndex\(roster\.value\)/, "the roster join left the form pane");
});