// omega webui: the agents' chat doors (the merged chats list replaced the Agents tab).
//
// Every agent is a row of the left bar's merged list; the row opens to its chats, a chat
// row opens the chat through the shell's ordinary opener, and the main agent rides the list
// like every other home. The old Agents tab (the roster panel that opened an agent's
// canonical chat) is gone.
//
// Two layers, the house pattern:
// agentsRows.ts (PURE): the roster subtitle's facts (model, session count, last activity),
//   the preview line, the main-agent marker;
// source pins: the list reads the named agent's chats from the capsule's own route and
//   opens a chat through the sidebar's intent (app.vue's ordinary openChatTab).
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import {
  agentActivityText,
  agentIsMain,
  agentPreview,
  agentRosterSubtitle,
  agentSessionCountText,
  DefaultAgentName,
  type OmegaAgent,
} from "../../harness/agents/ui/agentsRows.ts";
import { CHAT_SESSION_OPEN_EVENT } from "../app/composables/chat.ts";
import { firstChatTab, makePane, makeSplit } from "../app/composables/dock.ts";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");
const listSrc = readFileSync(join(root, "harness", "store", "ui", "AgentChatList.vue"), "utf8");
const sidebarSrc = readFileSync(join(root, "harness", "store", "ui", "AppSidebar.vue"), "utf8");
const rowsSrc = readFileSync(join(root, "harness", "agents", "ui", "agentsRows.ts"), "utf8");
const panelSrc = readFileSync(join(root, "harness", "agents", "ui", "AgentsPanel.vue"), "utf8");
const registryListSrc = readFileSync(
  join(root, "webui", "app", "components", "RegistryList.vue"),
  "utf8",
);
const appSrc = readFileSync(join(root, "webui", "app", "app.vue"), "utf8");

const scout: OmegaAgent = {
  name: "scout",
  dir: "/home/x/.omega/agents/scout",
  description: "probe duty",
  provider_type: "ollama",
  model_name: "qwen3",
  skill_count: 1,
  skills: ["probe"],
  memory_size: 0,
  session_count: 3,
  last_activity: "2026-11-10T10:00:00Z",
  canonical_session_id: "scout-canonical",
  last_report: "patrol complete, 0 anomalies",
  last_report_at: "2026-11-10T11:00:00Z",
};

// the roster's facts --------------------------------------------------

test("the roster subtitle carries description, model, session count and last activity", () => {
  const now = new Date("2026-11-10T12:00:00Z");
  assert.equal(
    agentRosterSubtitle(scout, now),
    "probe duty · qwen3 · 3 sessions · last 2h ago",
  );
  // the count is always a fact; a model-less agent never renders a phantom model.
  const newborn: OmegaAgent = {
    name: "newborn",
    dir: "/home/x/.omega/agents/newborn",
    skill_count: 0,
    memory_size: 0,
    session_count: 0,
  };
  assert.equal(agentRosterSubtitle(newborn, now), "no sessions");
});

test("session count voice: zero is honest, never 0 sessions", () => {
  assert.equal(agentSessionCountText(0), "no sessions");
  assert.equal(agentSessionCountText(-1), "no sessions");
  assert.equal(agentSessionCountText(Number.NaN), "no sessions");
  assert.equal(agentSessionCountText(1), "1 session");
  assert.equal(agentSessionCountText(7), "7 sessions");
});

test("last activity voice: relative age, honest absence, no negative ages", () => {
  const now = new Date("2026-11-10T12:00:00Z");
  assert.equal(agentActivityText(undefined, now), "");
  assert.equal(agentActivityText("not-a-time", now), "");
  assert.equal(agentActivityText("2026-11-10T11:59:30Z", now), "just now");
  // clock skew (a future stamp) reads "just now", never -3m ago
  assert.equal(agentActivityText("2026-11-10T12:03:00Z", now), "just now");
  assert.equal(agentActivityText("2026-11-10T11:35:00Z", now), "25m ago");
  assert.equal(agentActivityText("2026-11-10T09:00:00Z", now), "3h ago");
  assert.equal(agentActivityText("2026-11-07T12:00:00Z", now), "3d ago");
  assert.equal(agentActivityText("2026-09-01T12:00:00Z", now), "2026-09-01");
});

// the main agent is a row like any other -------------

test("the main agent is included and marked, not filtered out", () => {
  assert.equal(DefaultAgentName, "default");
  assert.equal(agentIsMain({ name: "default" }), true);
  assert.equal(agentIsMain({ name: "scout" }), false);
  // the list renders every agent it gets, main first in the payload.
  assert.match(listSrc, /agents\.value\.map\(/, "no filter drops the main row");
  assert.ok(
    !/agents\.value\.filter\(/.test(listSrc),
    "the groups are the whole profile list - no row is filtered out",
  );
  assert.match(
    listSrc,
    /v-if="group\.agent\.name === DefaultAgentName"[\s\S]{0,160}?class="agentchat-main-badge"/,
    "the main row carries the badge",
  );
  assert.match(listSrc, /\.agentchat-main-badge \{/, "the badge has a rule");
});

// the chat doors ---------------------------------------

test("a chat row opens the chat through the sidebar's open intent", () => {
  assert.match(
    listSrc,
    /class="agentchat-chat"[\s\S]{0,400}?@click="openChat\(c\.id\)"/,
    "the chat row is the open door",
  );
  assert.match(
    listSrc,
    /function openChat\(id: string\): void \{\s*if \(!id\) return;\s*emit\("open", id\);/,
    "the row emits the sidebar's open intent",
  );
  assert.match(sidebarSrc, /open: \(id: string\) => emit\("open", id\)/, "the shell forwards it");
  assert.match(appSrc, /@open="openChatTab"/, "the shell's ordinary opener takes it");
});

test("a named agent's chats come from its own sessions route", () => {
  assert.match(
    listSrc,
    /async function loadAgentChats\(name: string\): Promise<void> \{[\s\S]{0,200}?const path = `\/agents\/\$\{encodeURIComponent\(name\)\}\/sessions`;/,
    "the per-agent sessions route is the read",
  );
  assert.match(listSrc, /\.map\(\(a\) => loadAgentChats\(a\.name\)\)/, "every named agent's chats load");
  assert.match(rowsSrc, /canonical_session_id\?: string;/, "the row type carries the canonical id");
});

test("the preview line: one collapsed line of the agent's newest reply, with its age", () => {
  const now = new Date("2026-11-10T12:00:00Z");
  assert.deepEqual(agentPreview(scout, now), {
    text: "patrol complete, 0 anomalies",
    at: "1h ago",
  });
  // whitespace collapses: the row is ONE line, never a multiline report
  const noisy: OmegaAgent = {
    ...scout,
    last_report: "line one\n\nline   two\t end",
  };
  assert.equal(agentPreview(noisy, now).text, "line one line two end");
  // no reply yet = no preview line (never a fabricated placeholder)
  const silent: OmegaAgent = { ...scout, last_report: "" };
  assert.deepEqual(agentPreview(silent, now), { text: "", at: "" });
  const noReport: OmegaAgent = { ...scout, last_report: undefined };
  assert.deepEqual(agentPreview(noReport, now), { text: "", at: "" });
  // the shared RegistryList still renders the preview line (skills, crons)
  assert.match(
    registryListSrc,
    /v-if="r\.preview"[\s\S]{0,200}?class="registry-preview"/,
    "the preview text renders",
  );
  assert.match(registryListSrc, /class="registry-preview-at"/, "the age renders beside it");
  assert.match(registryListSrc, /\.registry-preview \{[\s\S]{0,160}?text-overflow: ellipsis;/, "one line, ellipsized");
});

test("the Agents tab is gone: the panel is the form pane only", () => {
  assert.ok(
    !panelSrc.includes("RegistryList") && !panelSrc.includes("agents-body"),
    "the roster half left the panel",
  );
  assert.ok(!panelSrc.includes("@open=\"openAgentChat\""), "no roster row open door");
  assert.ok(
    !panelSrc.includes("CHAT_SESSION_OPEN_EVENT"),
    "the panel mints no canonical chat - the list opens the chats",
  );
  assert.ok(!appSrc.includes("pane-agents"), "the shell mounts no Agents tab outlet");
});

test("app.vue listens on the seam and runs the ordinary chat opener", () => {
  assert.equal(CHAT_SESSION_OPEN_EVENT, "omega:open-chat-session");
  assert.match(
    appSrc,
    /window\.addEventListener\(CHAT_SESSION_OPEN_EVENT, onChatSessionOpenEvent\)/,
  );
  assert.match(
    appSrc,
    /if \(typeof id === "string" && id !== ""\) openChatTab\(id\);/,
    "a non-empty id goes straight to openChatTab",
  );
  assert.match(
    appSrc,
    /window\.removeEventListener\(CHAT_SESSION_OPEN_EVENT, onChatSessionOpenEvent\)/,
  );
});

test("focus-not-duplicate: openChatTab checks for a bound tab BEFORE it mints", () => {
  const fn = appSrc.slice(appSrc.indexOf("function openChatTab("));
  const body = fn.slice(0, fn.indexOf("\n  }\n"));
  const check = body.indexOf("dock.firstChatTab(sessionId)");
  const focus = body.indexOf("dock.focus(found.paneId, found.index)");
  const mint = body.indexOf("dock.openTab(pane,");
  assert.ok(check > -1 && focus > -1 && mint > -1, "the opener's three beats exist");
  assert.ok(check < mint, "the bound-tab check precedes the mint");
  assert.ok(focus < mint, "the focus happens before the mint");
});

test("a chat tab bound to the session is found wherever it lives (one tab per session)", () => {
  // the dock's lookup is what makes true for a session opened by ANY path.
  const left = makePane("chat", null, "left");
  left.tabs = [{ component: "chat", sessionRef: "sess-new", key: "k1" }];
  const tree = makeSplit("row", [left, makePane("cron")]);
  const found = firstChatTab(tree, "sess-new");
  assert.ok(found, "the bound tab was found in its non-main pane");
  assert.equal(found?.paneId, left.id);
  assert.equal(found?.tab.key, "k1");
  assert.equal(firstChatTab(tree, "sess-other"), null, "an unknown session mints");
});

test("an agent-bound tab is named by its session, never a generic chat chip", () => {
  // the sidebar list carries DEFAULT-agent sessions only, so the title
  // resolver finds nothing for a named agent's chat - the id
  // prefix names the tab (two agent chats must not look alike)
  assert.match(
    appSrc,
    /return s\?\.label \|\| `\$\{tab\.sessionRef\.slice\(0, 8\)\}\.\.\.`;/,
  );
  assert.ok(
    !/return s\?\.label \|\| "chat";/.test(appSrc),
    "the generic fallback is gone",
  );
});

// /new folds an agent chat, never forks it -------------

test("/new in a machinery-owned chat folds it; the human's own chat still forks", () => {
  const at = appSrc.indexOf('case "/new": {');
  assert.ok(at > -1, "the /new branch exists");
  const body = appSrc.slice(at, appSrc.indexOf('case "/sessions": {', at));
  // the fold is a POST on the focused session
  assert.match(
    body,
    /fetch\(`\/sessions\/\$\{encodeURIComponent\(id\)\}\/new`, \{\s*method: "POST",/,
    "the branch asks the server to fold the focused conversation",
  );
  assert.match(body, /body\.kind === "compacted"/, "a fold keeps the tab where it is");
  assert.match(body, /return true;/, "a fold ends the command - no new tab");
  const foldEnd = body.indexOf("openChatTab(null)");
  assert.ok(foldEnd > -1, "the fork fallback survives");
  assert.ok(
    body.indexOf('body.kind === "compacted"') < foldEnd,
    "the fold is decided BEFORE the fork - a compacted chat never opens a draft",
  );
});
