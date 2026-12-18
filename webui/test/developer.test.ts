// omega webui: unit tests for the developer panel (the one-tool step 1, item 1).
// Two halves, the house convention:
//
//   1. the PURE half (harness/developer/ui/developer/developer.ts): the wire guards, the
//      section rows with their token counts, the "not recorded yet" fields, the request
//      log rows, the environment rows and the secret-kind summary.
//   2. the SFC wiring (DeveloperPanel.vue, app.vue, SettingsTab.vue) as structural pins,
//      plus the dock tree's own open/close ops - the node suite has no DOM.
//
// Run: node --test test/developer.test.ts
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

import {
  APPROVALS_PATH,
  APPROVAL_PAGE,
  approvalText,
  approvalTurn,
  approvalsQuery,
  attachApprovals,
  CAPTURES_PATH,
  CAPTURE_PAGE,
  CAPTURE_WINDOW,
  callBarLabel,
  callPosition,
  captureAnswer,
  captureQuery,
  captureRequests,
  captureTurns,
  captureTotals,
  DECIDER_NOTE,
  defaultOpenKeys,
  describePanelError,
  DEVELOPER_PANEL_KNOB,
  ENV_PATH,
  envQuery,
  envRows,
  formatBytes,
  HISTORY_PART,
  historyEntries,
  isNewest,
  NOT_RECORDED,
  normalizeUsage,
  OPEN_PARTS_KEY,
  parseApprovalsPayload,
  parseCapturesPayload,
  parseEnvPayload,
  parseOpenParts,
  parseRequestsPayload,
  requestStatus,
  REQUESTS_PATH,
  sectionRows,
  sectionText,
  secretSummary,
  STEP_MISSING_FIELDS,
  stepCall,
  stepFields,
  stepRows,
  TEXT_NOT_STORED,
  toggleOpen,
  turnKey,
  turnTimes,
  usageText,
  VIEW_LABELS,
  VIEWS,
  windowNote,
} from "../../harness/developer/ui/developer/developer.ts";
import {
  DEVELOPER_PANEL_KEY,
  developerPanelStored,
  type ModuleGate,
} from "../app/composables/dockables.ts";
import {
  bottomShellPane,
  findComponentTab,
  openSingleton,
  pruneGatedTabs,
  type DockNode,
} from "../app/composables/dock.ts";

const root = join(dirname(fileURLToPath(import.meta.url)), "..", "..");
const read = (p: string) => readFileSync(join(root, p), "utf8");
const panel = read("harness/developer/ui/developer/DeveloperPanel.vue");
const tab = read("harness/observability/ui/ObservabilityTab.vue");
const settings = read("webui/app/components/settings/SettingsTab.vue");
const nav = read("webui/app/components/settings/settingsNav.ts");
const app = read("webui/app/app.vue");
const registry = read("webui/app/composables/dockables.ts");
const drawer = read("webui/app/composables/mobileDrawer.ts");

// A byte-faithful slice of GET /developer/captures (core.ModelCapture).
const capturesBody = {
  source: "live",
  buffered: 1,
  capacity: 64,
  capacity_bytes: 262144,
  returned: 1,
  captures: [
    {
      id: "cap-1",
      at: "2026-12-11T05:00:00Z",
      session: "s1",
      turn: 2,
      model: "glm-5",
      bytes: 4096,
      truncated: true,
      tools: ["shell.run", "files.read"],
      sections: [
        { name: "system", order: 1, tokens: 100, bytes: 400, text: "you are omega" },
        { name: "tools", order: 100, tokens: 50, bytes: 200, text: "2 tool(s) offered" },
        { name: "history", order: 110, tokens: 300, bytes: 1200, text: "[user]\nhello", truncated: true },
      ],
      status: "ok",
      finish_reason: "stop",
      duration_ms: 1200,
      usage: { prompt_tokens: 450, completion_tokens: 20 },
    },
  ],
};

test("parseCapturesPayload keeps the per-section token counts and the envelope", () => {
  const got = parseCapturesPayload(capturesBody);
  assert.equal(got.source, "live");
  assert.equal(got.capacity_bytes, 262144);
  assert.equal(got.captures.length, 1);
  const c = got.captures[0]!;
  assert.deepEqual(c.tools, ["shell.run", "files.read"]);
  assert.equal(c.sections.length, 3);
  assert.deepEqual(
    sectionRows(c).map((s) => [s.name, s.tokens]),
    [
      ["system", 100],
      ["tools", 50],
      ["history", 300],
    ],
  );
  assert.equal(c.usage.prompt_tokens, 450);
  assert.match(captureTotals(c), /~450 tokens by section/);
  assert.match(captureTotals(c), /450 prompt \/ 20 completion reported/);
});

test("normalizeUsage keeps a cache figure when present and reads old rows without one", () => {
  const withFigure = normalizeUsage({ prompt_tokens: 1000, completion_tokens: 20, cached_tokens: 600 });
  assert.equal(withFigure.cached_tokens, 600);
  // a zero is a real figure the provider sent, not a missing one
  assert.equal(normalizeUsage({ prompt_tokens: 1000, completion_tokens: 20, cached_tokens: 0 }).cached_tokens, 0);
  // an old row carries no key at all, and the parser invents none
  const old = normalizeUsage({ prompt_tokens: 1000, completion_tokens: 20 });
  assert.equal("cached_tokens" in old, false);
  assert.equal(old.prompt_tokens, 1000);
  assert.equal(old.completion_tokens, 20);
});

test("the panel text shows the cached share beside the two numbers only when a figure exists", () => {
  const withFigure = normalizeUsage({ prompt_tokens: 1000, completion_tokens: 20, cached_tokens: 600 });
  assert.equal(usageText(withFigure), "1000 / 20 (60% cached)");
  const zero = normalizeUsage({ prompt_tokens: 1000, completion_tokens: 20, cached_tokens: 0 });
  assert.equal(usageText(zero), "1000 / 20 (0% cached)");
  const old = normalizeUsage({ prompt_tokens: 1000, completion_tokens: 20 });
  assert.equal(usageText(old), "1000 / 20", "no figure: nothing extra beside the numbers");

  // the received view's total line carries the same share, and stays bare without one
  const capture = (usage: unknown) =>
    parseCapturesPayload({ captures: [{ id: "cap-1", at: "t", turn: 1, model: "m", bytes: 1, usage, sections: [] }] }).captures[0]!;
  assert.match(captureTotals(capture({ prompt_tokens: 1000, completion_tokens: 20, cached_tokens: 600 })), /\(60% cached\)/);
  assert.ok(!/cached/.test(captureTotals(capture({ prompt_tokens: 1000, completion_tokens: 20 }))));
  // the request log's usage cell reads the same helper
  assert.match(panel, /\{\{ usageText\(r\.usage\) \}\}/);
});

test("a malformed capture is dropped, never a crash", () => {
  assert.equal(parseCapturesPayload(null).captures.length, 0);
  assert.equal(parseCapturesPayload({ captures: "nope" }).captures.length, 0);
  const partial = parseCapturesPayload({ captures: [{ turn: 1 }, { id: "ok", sections: [{}] }] });
  assert.equal(partial.captures.length, 1);
  assert.equal(partial.captures[0]!.sections.length, 0);
});

test("a truncated live section is flagged for the reader", () => {
  const c = parseCapturesPayload(capturesBody).captures[0]!;
  const rows = sectionRows(c);
  assert.equal(rows[2]!.truncated, true);
  assert.match(captureTotals(c), /live copy bounded at 256 KB/);
});

test("a repeated part's mark shows the earlier text, or the plain line when none is stored", () => {
  const page = parseCapturesPayload({
    captures: [
      {
        id: "cap-1",
        at: "t",
        turn: 1,
        model: "m",
        bytes: 10,
        usage: {},
        sections: [
          { name: "basic instructions", order: 1, tokens: 5, bytes: 40, text: "the instructions", text_same_as_previous: true },
          { name: "tools", order: 100, tokens: 5, bytes: 20, text: "", text_same_as_previous: true },
          { name: "history", order: 110, tokens: 5, bytes: 10, text: "old row without the mark" },
        ],
      },
    ],
  });
  const rows = sectionRows(page.captures[0]!);
  // a resolved marked part carries the earlier record's text and keeps its mark
  assert.equal(rows[0]!.textSameAsPrevious, true);
  assert.equal(rows[0]!.textMissing, false);
  assert.equal(sectionText(rows[0]!), "the instructions");
  // a marked part with no earlier text shows the plain line, never a wrong text
  assert.equal(rows[1]!.textSameAsPrevious, true);
  assert.equal(rows[1]!.textMissing, true);
  assert.equal(sectionText(rows[1]!), TEXT_NOT_STORED);
  // an old record without the mark reads as it does today
  assert.equal(rows[2]!.textSameAsPrevious, false);
  assert.equal(rows[2]!.textMissing, false);
  assert.equal(sectionText(rows[2]!), "old row without the mark");
  // the panel renders the body through the helper and names a missing history row too
  assert.match(panel, /sectionText\(s\)/);
  assert.match(panel, /historyRow\?\.textMissing/);
  assert.match(panel, /TEXT_NOT_STORED/);
});

test("the parts render in the build's order, never in arrival order or by name", () => {
  // The wire's seats decide: a payload that arrives shuffled still renders basic
  // instructions -> memory -> environment -> tools -> history.
  const c = parseCapturesPayload({
    captures: [
      {
        id: "cap-order",
        at: "t",
        turn: 1,
        model: "glm-5",
        bytes: 900,
        usage: { prompt_tokens: 0, completion_tokens: 0 },
        sections: [
          { name: "history", order: 110, tokens: 10, bytes: 40, text: "h" },
          { name: "environment", order: 40, tokens: 10, bytes: 40, text: "e" },
          { name: "basic instructions", order: 1, tokens: 10, bytes: 40, text: "b" },
          { name: "memory", order: 10, tokens: 10, bytes: 40, text: "m" },
          { name: "tools", order: 100, tokens: 10, bytes: 40, text: "t" },
        ],
      },
    ],
  }).captures[0]!;
  assert.deepEqual(
    sectionRows(c).map((s) => s.name),
    ["basic instructions", "memory", "environment", "tools", "history"],
  );
  // The joined texts in that order are the wire's own bytes.
  assert.equal(sectionRows(c).map((s) => s.text).join(""), "bmeth");
  // Equal seats keep the build's order (the two appended prompts share one).
  const equal = parseCapturesPayload({
    captures: [
      {
        id: "cap-equal",
        at: "t",
        turn: 1,
        model: "glm-5",
        bytes: 2,
        usage: { prompt_tokens: 0, completion_tokens: 0 },
        sections: [
          { name: "appended prompt", order: 46, tokens: 0, bytes: 1, text: "1" },
          { name: "appended prompt", order: 46, tokens: 0, bytes: 1, text: "2" },
        ],
      },
    ],
  }).captures[0]!;
  assert.equal(sectionRows(equal).map((s) => s.text).join(""), "12");
});

test("the total line still matches the sum of the parts", () => {
  const c = parseCapturesPayload(capturesBody).captures[0]!;
  const rows = sectionRows(c);
  const sum = rows.reduce((n, s) => n + s.tokens, 0);
  assert.equal(sum, c.sections.reduce((n, s) => n + s.tokens, 0));
  assert.match(captureTotals(c), new RegExp(`~${sum} tokens by section`));
  assert.match(captureTotals(c), /4\.0 KB/);
});

test("an open part is remembered across a panel remount, and starts closed", () => {
  assert.equal(OPEN_PARTS_KEY, "omega.developer-open-parts");
  assert.deepEqual(parseOpenParts(null), [], "no stored list: every part starts closed");
  assert.deepEqual(parseOpenParts("nope"), [], "a corrupt list opens nothing");
  const afterOpen = toggleOpen([], "memory");
  assert.deepEqual(afterOpen, ["memory"]);
  // the stored list round-trips through the parser the panel reads on mount
  assert.deepEqual(parseOpenParts(JSON.stringify(afterOpen)), ["memory"]);
  assert.deepEqual(toggleOpen(afterOpen, "memory"), [], "a second click closes it");
  assert.deepEqual(toggleOpen(afterOpen, "environment"), ["memory", "environment"]);
});

test("the call bar steps from the first call on record to the newest", () => {
  const page = parseCapturesPayload({
    source: "live",
    buffered: 12,
    returned: 12,
    captures: Array.from({ length: 12 }, (_, i) => ({
      id: `c${i + 1}`,
      at: "t",
      turn: i + 1,
      model: "glm-5",
      bytes: 1,
      usage: { prompt_tokens: 0, completion_tokens: 0 },
      sections: [],
    })),
  });
  // the bar's own words: the seat of the shown call inside the calls on record
  assert.equal(callBarLabel(callPosition(page, "c3")), "call 3 of 12");
  assert.equal(callBarLabel(callPosition(page, "c12")), "call 12 of 12");
  // back and forward move one call, and both ends clamp instead of wrapping
  assert.equal(stepCall(page, "c3", -1), "c2");
  assert.equal(stepCall(page, "c3", 1), "c4");
  assert.equal(stepCall(page, "c1", -1), "c1", "the first call on record is the floor");
  assert.equal(stepCall(page, "c12", 1), "c12", "the newest call is the ceiling");
  // the view asks the ring for its whole window, so the bar reaches the first call it holds
  assert.equal(CAPTURE_WINDOW, 64);
  assert.equal(captureQuery("s1", CAPTURE_WINDOW).endsWith("limit=64"), true);
  assert.equal(isNewest(page, "c12"), true);
  assert.equal(isNewest(page, "c1"), false);
});

test("a chat longer than the window says how many calls are on record", () => {
  // a history part holding n requests, as the builder writes it
  const history = (n: number) =>
    Array.from({ length: n }, (_, i) => `\n[user]\nquestion ${i + 1}\n`).join("");
  const call = (id: string, at: string, requests: number) => ({
    id,
    at,
    turn: 1,
    model: "glm-5",
    bytes: 1,
    usage: { prompt_tokens: 0, completion_tokens: 0 },
    sections: requests
      ? [{ name: HISTORY_PART, order: 110, tokens: 1, bytes: 20, text: history(requests) }]
      : [],
  });
  const caps = (n: number, oldestRequests: number) =>
    parseCapturesPayload({
      captures: Array.from({ length: n }, (_, i) =>
        call(`c${i + 1}`, `2026-12-12T10:00:0${i}Z`, i === 0 ? oldestRequests : oldestRequests + i),
      ),
    }).captures;

  assert.equal(windowNote([]), "", "no calls: nothing to explain");
  assert.equal(windowNote(caps(3, 1)), "", "a chat that fits the window needs no note");
  const full = caps(64, 2);
  assert.match(windowNote(full), /64 calls on record/, "the window names how many it holds");
  assert.match(
    windowNote(full),
    /earlier calls are not on record: the oldest call held is in turn 2/,
    "the oldest call held names the chat turn where the window starts",
  );

  // the count is the chat's own turn number, from the record's request headers - never the
  // loop's per-run model-call round that rides the same field name
  assert.equal(captureRequests(caps(1, 0)[0]!), 0, "a call with no history holds no turn");
  assert.equal(captureRequests(caps(1, 3)[0]!), 3);
  // each turn is dated by the OLDEST call whose history already holds it
  const times = turnTimes(caps(3, 1));
  assert.equal(times.get(1), "2026-12-12T10:00:00Z");
  assert.equal(times.get(2), "2026-12-12T10:00:01Z");
  assert.equal(times.get(3), "2026-12-12T10:00:02Z");
  assert.equal(times.get(9), undefined, "a turn no call holds has no time");
});

test("each step carries the answer of its own call", () => {
  const page = parseCapturesPayload({
    captures: [
      { id: "a", at: "t", turn: 1, model: "m", bytes: 1, usage: {}, sections: [], answer: "first answer" },
      { id: "b", at: "t", turn: 2, model: "m", bytes: 1, usage: {}, sections: [], answer: "second answer" },
      { id: "c", at: "t", turn: 3, model: "m", bytes: 1, usage: {}, sections: [] },
    ],
  });
  assert.equal(captureAnswer(page.captures[0]!), "first answer");
  assert.equal(captureAnswer(page.captures[1]!), "second answer");
  assert.equal(captureAnswer(page.captures[2]!), "", "a call with no answer never borrows its neighbour's");
  // the live ceiling marks the answer the ring cut
  const cut = parseCapturesPayload({
    captures: [
      { id: "d", at: "t", turn: 1, model: "m", bytes: 1, usage: {}, sections: [], answer: "a…truncated", answer_truncated: true },
    ],
  }).captures[0]!;
  assert.equal(cut.answer_truncated, true);
});

test("captureQuery scopes by session and always bounds the page", () => {
  assert.equal(captureQuery("s1", CAPTURE_PAGE), `session=s1&limit=${CAPTURE_PAGE}`);
  assert.equal(captureQuery("", 5), "limit=5");
});

test("stepRows keeps only tool rows; stepFields names every missing field", () => {
  const rows = stepRows([
    { seq: 1, time: "t", type: "agent_start", level: "info", summary: "run started" },
    { seq: 2, time: "t", type: "tool_call", level: "info", tool: "shell.run", summary: "calling shell.run" },
    { seq: 3, time: "t", type: "tool_result", level: "error", tool: "shell.run", summary: "shell.run failed", error: "exit 1", duration_ms: 34 },
  ]);
  assert.equal(rows.length, 2);
  assert.equal(rows[1]!.tool, "shell.run");
  const fields = stepFields(rows[1]!);
  const labels = fields.map((f) => f.label);
  for (const want of ["tool", "result", "duration", "error", ...STEP_MISSING_FIELDS]) {
    assert.ok(labels.includes(want), `missing field ${want}`);
  }
  const missing = fields.filter((f) => f.missing);
  assert.equal(missing.length, STEP_MISSING_FIELDS.length);
  for (const f of missing) assert.equal(f.value, NOT_RECORDED);
  // the carried fields keep their real values
  assert.equal(fields.find((f) => f.label === "duration")!.value, "34ms");
  assert.equal(fields.find((f) => f.label === "error")!.value, "exit 1");
});

test("stepFields marks duration missing when the record never paired the call", () => {
  const rows = stepRows([
    { seq: 1, time: "t", type: "tool_result", level: "info", tool: "files.read", summary: "files.read returned" },
  ]);
  const duration = stepFields(rows[0]!).find((f) => f.label === "duration")!;
  assert.equal(duration.missing, true);
  assert.equal(duration.value, NOT_RECORDED);
});

test("requests parse newest-first fields and never carry section text", () => {
  const got = parseRequestsPayload({
    requests: [
      {
        id: "cap-1",
        at: "2026-12-11T05:00:00Z",
        turn: 1,
        model: "glm-5",
        status: "ok",
        sections: 4,
        tools: 7,
        bytes: 8192,
        duration_ms: 900,
        usage: { prompt_tokens: 1200, completion_tokens: 30 },
      },
      { id: "cap-2", at: "t", turn: 2, model: "glm-5", status: "error", error: "rate limited", bytes: 10 },
    ],
  });
  assert.equal(got.requests.length, 2);
  assert.equal(requestStatus(got.requests[0]!), "ok");
  assert.equal(requestStatus(got.requests[1]!), "rate limited");
  assert.equal(got.requests[0]!.usage.prompt_tokens, 1200);
});

test("envRows names secret KINDs and counts, never a value", () => {
  const env = parseEnvPayload({
    boundary: "/work",
    boundary_source: "session workspace",
    workspace_root: "/work",
    trust: "trusted",
    secrets: [
      { kind: "api key", count: 2 },
      { kind: "token", count: 1 },
    ],
    modules: [{ name: "observability", tools: 0, commands: ["/logs"] }],
    commands: ["/logs"],
  });
  assert.equal(secretSummary(env.secrets), "api key x2, token x1");
  const rows = envRows(env);
  const secretRow = rows.find((r) => r.label === "secrets visible")!;
  assert.equal(secretRow.value, "api key x2, token x1");
  assert.ok(!secretRow.value.includes("="), "a secret row carries no assignment");
  assert.equal(rows.find((r) => r.label === "trust")!.value, "trusted");
  const boundary = rows.find((r) => r.label === "workspace boundary")!;
  assert.equal(boundary.value, "/work (session workspace)", "the boundary row names its source");
  assert.ok(rows.some((r) => r.label === "module: observability" && r.value.includes("/logs")));
});

test("envQuery scopes the read to the open session", () => {
  assert.equal(envQuery("s1"), "session=s1");
  assert.equal(envQuery(""), "");
});

test("the panel's error sentence is named per route", () => {
  assert.match(describePanelError(CAPTURES_PATH, 404), /developer module is not loaded/);
  assert.match(describePanelError(REQUESTS_PATH, 500), /GET \/developer\/requests: 500/);
  assert.match(describePanelError(ENV_PATH, 500), /GET \/developer\/env: 500/);
});

test("the views and their labels are the four the ruling names", () => {
  assert.deepEqual([...VIEWS], ["received", "steps", "requests", "env"]);
  assert.equal(VIEW_LABELS.received, "received");
  assert.equal(VIEW_LABELS.steps, "step details");
  assert.equal(VIEW_LABELS.requests, "request log");
  assert.equal(VIEW_LABELS.env, "environment");
});

test("formatBytes reads like a size, never like a float", () => {
  assert.equal(formatBytes(0), "0 B");
  assert.equal(formatBytes(512), "512 B");
  assert.equal(formatBytes(2048), "2.0 KB");
  assert.equal(formatBytes(5 * 1024 * 1024), "5.0 MB");
});

// --- the history in turns -----------------------------------------------------------

// A history part as the builder writes it: [role] headers, the assistant's tool call on
// its own line, tool bodies verbatim.
const historyText = [
  "\n[user]\nfirst question\n",
  "\n[assistant]\nfirst answer\n",
  "\n[user]\nsecond question\n",
  "\n[assistant]\nsure\n[tool_call id=call-1 name=shell.run] {\"command\":\"ls\"}\n",
  "\n[tool_result]\nfile a\n",
].join("");

function captureWithHistory(text: string, answer?: string) {
  return parseCapturesPayload({
    captures: [
      {
        id: "cap-1",
        at: "2026-12-12T10:00:00Z",
        turn: 2,
        model: "glm-5",
        bytes: 160,
        usage: { prompt_tokens: 10, completion_tokens: 2 },
        sections: [
          { name: "system", order: 50, tokens: 1, bytes: 4, text: "sys" },
          { name: HISTORY_PART, order: 110, tokens: 40, bytes: 160, text },
        ],
        answer,
      },
    ],
  }).captures[0]!;
}

test("the history splits on the roles the record already carries", () => {
  const entries = historyEntries(historyText);
  assert.deepEqual(
    entries.map((e) => e.kind),
    ["request", "agent_response", "request", "agent_response", "tool_call", "tool_response"],
  );
  assert.equal(entries[4]!.tool, "shell.run", "a tool call carries the tool it asked for");
  assert.match(entries[4]!.text, /ls/);
  assert.equal(entries[5]!.text.trim(), "file a");
  // a body with no header at all is shown as raw history text, never dropped
  assert.deepEqual(historyEntries("no headers here").map((e) => e.kind), ["raw"]);
  assert.deepEqual(historyEntries(""), []);
});

test("a turn is one request, what the agent did for it, and its answer", () => {
  const capture = captureWithHistory(historyText, "the answer of this call");
  // the call that first held the first request: the oldest record of turn 1
  const first = parseCapturesPayload({
    captures: [
      {
        id: "cap-0",
        at: "2026-12-12T09:58:00Z",
        turn: 1,
        model: "glm-5",
        bytes: 40,
        usage: {},
        sections: [
          { name: HISTORY_PART, order: 110, tokens: 1, bytes: 18, text: "\n[user]\nfirst question\n" },
        ],
      },
    ],
  }).captures[0]!;

  const turns = captureTurns(capture, [first, capture]);
  assert.equal(turns.length, 2);
  assert.equal(turns[0]!.title, "first question");
  assert.deepEqual(turns[0]!.entries.map((e) => e.kind), ["request", "agent_response"]);
  assert.equal(turns[1]!.title, "second question");
  assert.deepEqual(
    turns[1]!.entries.map((e) => e.kind),
    ["request", "agent_response", "tool_call", "tool_response", "agent_response"],
  );
  // the answer of the shown call closes its own turn, and it is that call's own text
  const closing = turns[1]!.entries[turns[1]!.entries.length - 1]!;
  assert.equal(closing.text, "the answer of this call");
  // turn 1 is dated by the call made for it
  assert.equal(turns[0]!.at, "2026-12-12T09:58:00Z");
  // the shown call was made mid-turn (its history already ends on a tool result), so its
  // time is not turn 2's time and nothing dates that turn
  assert.equal(turns[1]!.at, "", "a call made mid-turn never dates the turn it works on");
  // a call shown alone has no window to date its turns, and the panel names them missing
  assert.equal(captureTurns(capture)[0]!.at, "", "no window: no time to borrow");
  // every entry carries its own key, so one opens without the rest
  const keys = turns.flatMap((t) => t.entries.map((e) => e.key));
  assert.equal(new Set(keys).size, keys.length);
});

test("a turn is dated only by the call made for it, never by a later call on record", () => {
  const call = (id: string, at: string, text: string) => ({
    id,
    at,
    turn: 1,
    model: "m",
    bytes: 1,
    usage: {},
    sections: [{ name: HISTORY_PART, order: 110, tokens: 1, bytes: 1, text }],
  });
  const twoRequests = "\n[user]\nrequest 1\n\n[assistant]\nanswer 1\n\n[user]\nrequest 2\n";
  const worked = `${twoRequests}\n[assistant]\nsure\n[tool_call id=c1 name=shell.run] {"command":"ls"}\n\n[tool_result]\nfile a\n`;

  // the restart shape: the window opens on a call that already carries two requests and
  // has had work done for the second - neither turn's start is on record
  const restarted = parseCapturesPayload({
    captures: [
      call("cap-3", "2026-12-12T14:10:54.7642248Z", worked),
      call("cap-4", "2026-12-12T14:10:56Z", worked),
    ],
  }).captures;
  const restartedTimes = turnTimes(restarted);
  assert.equal(restartedTimes.get(1), undefined, "turn 1 is older than the window");
  assert.equal(restartedTimes.get(2), undefined, "the call that made request 2 is not on record");
  const restartedTurns = captureTurns(restarted[1]!, restarted);
  assert.equal(restartedTurns[0]!.at, "", "an earlier turn never borrows the oldest call's time");
  assert.equal(restartedTurns[1]!.at, "");

  // the window opens on the call that made request 2: that turn is dated, turn 1 is not
  const opening = parseCapturesPayload({
    captures: [
      call("cap-3", "2026-12-12T14:10:54.7642248Z", twoRequests),
      call("cap-4", "2026-12-12T14:10:56Z", worked),
    ],
  }).captures;
  const openingTimes = turnTimes(opening);
  assert.equal(openingTimes.get(1), undefined);
  assert.equal(openingTimes.get(2), "2026-12-12T14:10:54.7642248Z");

  // the whole thread on record: each turn is dated by its own first call, not the oldest
  const whole = parseCapturesPayload({
    captures: [
      call("cap-1", "2026-12-12T14:10:50Z", "\n[user]\nrequest 1\n"),
      call("cap-2", "2026-12-12T14:10:52Z", twoRequests),
      call("cap-3", "2026-12-12T14:10:54.7642248Z", worked),
    ],
  }).captures;
  const wholeTimes = turnTimes(whole);
  assert.equal(wholeTimes.get(1), "2026-12-12T14:10:50Z");
  assert.equal(wholeTimes.get(2), "2026-12-12T14:10:52Z", "the mid-turn call dates nothing");
});


test("a call that answered with a tool call closes its step with that call", () => {
  // a call that answered with a call and no prose: the capture holds the builder's own
  // rendering, so the step ends with the call it made rather than with an empty line
  const capture = captureWithHistory(
    historyText,
    '\n[tool_call id=call-2 name=shell.run] {"command":"pwd"}',
  );
  const turns = captureTurns(capture, [capture]);
  const last = turns[1]!.entries[turns[1]!.entries.length - 1]!;
  assert.equal(last.kind, "tool_call");
  assert.equal(last.label, "tool call shell.run");
  assert.match(last.text, /pwd/);
  // the ruled default stays: only the request and the answer open, a tool row stays closed
  const keys = defaultOpenKeys(turns);
  assert.ok(keys.includes(turnKey(2)));
  assert.ok(!keys.includes(last.key), "a tool call opens only when the reader opens it");
});

test("an approval lands inside the turn that was running, marked and before its answer", () => {
  // A chat with two requests. The second request's run makes two calls (the loop's round
  // field reads 1 and 2 there), and the verdict is written between them: the running call
  // is the one whose history already holds BOTH requests. Its chat turn is 2 - the round
  // number on that same call is 1, and reading it puts the pause in the wrong turn.
  const call = (id: string, at: string, turn: number, answer?: string) => ({
    id,
    at,
    turn,
    model: "m",
    bytes: 1,
    usage: {},
    sections: [{ name: HISTORY_PART, order: 110, tokens: 1, bytes: 1, text: historyText }],
    answer,
  });
  const window = parseCapturesPayload({
    captures: [
      call("cap-a", "2026-12-12T10:00:05Z", 1),
      call("cap-b", "2026-12-12T10:00:09Z", 2, "the answer of this call"),
    ],
  }).captures;
  const shown = window[1]!;
  assert.equal(window[0]!.turn, 1, "the loop's round on the running call is 1, not its chat turn");
  assert.equal(captureRequests(window[0]!), 2, "the running call's history already holds both requests");

  const approvals = parseApprovalsPayload({
    approvals: [
      {
        ts: "2026-12-12T10:00:06Z",
        session: "s1",
        tool: "shell.run",
        verdict: "allow",
        decided_by: "reviewer",
        executed: true,
      },
    ],
  }).approvals;

  assert.equal(approvalTurn("2026-12-12T10:00:06Z", window), 2, "the chat turn comes from the request count");
  const grouped = attachApprovals(captureTurns(shown, window), approvals, window);
  assert.equal(grouped.unattached, 0);
  assert.equal(grouped.turns.length, 2, "a pause is never a turn of its own");
  assert.equal(
    grouped.turns[0]!.entries.some((e) => e.kind === "approval"),
    false,
    "the pause is not in the first request's turn",
  );
  const turn = grouped.turns[1]!;
  const kinds = turn.entries.map((e) => e.kind);
  assert.equal(kinds.filter((k) => k === "approval").length, 1);
  assert.equal(kinds[kinds.length - 1], "agent_response", "the answer still closes the turn");
  const approval = turn.entries.find((e) => e.kind === "approval")!;
  assert.equal(approval.label, "waited for approval");
  assert.match(approval.text, /decided by: reviewer/, "the decider class is shown");
  assert.match(approval.text, /decided at: 2026-12-12T10:00:06Z/, "the time is shown");
  assert.equal("command" in approval, false, "an approval entry never carries a command");

  // a verdict older than every call on record belongs to a turn the window lost
  const older = parseApprovalsPayload({
    approvals: [{ ts: "2026-12-12T09:00:00Z", tool: "shell.run", verdict: "allow", executed: true }],
  }).approvals;
  const strayed = attachApprovals(captureTurns(shown, window), older, window);
  assert.equal(strayed.unattached, 1);
  assert.equal(
    strayed.turns.some((t) => t.entries.some((e) => e.kind === "approval")),
    false,
  );
});

test("two pauses in one turn read in the order they happened", () => {
  const call = (id: string, at: string, text: string) => ({
    id,
    at,
    turn: 1,
    model: "m",
    bytes: 1,
    usage: {},
    sections: [{ name: HISTORY_PART, order: 110, tokens: 1, bytes: 1, text }],
  });
  const twoRequests = "\n[user]\nrequest 1\n\n[assistant]\nanswer 1\n\n[user]\nrequest 2\n";
  const worked = `${twoRequests}\n[assistant]\nsure\n[tool_call id=c1 name=shell.run] {"command":"ls"}\n\n[tool_result]\nfile a\n`;
  const window = parseCapturesPayload({
    captures: [
      call("cap-a", "2026-12-12T10:00:05Z", twoRequests),
      call("cap-b", "2026-12-12T10:00:09Z", worked),
    ],
  }).captures;
  const shown = window[1]!;
  // the route serves the trail newest first
  const approvals = parseApprovalsPayload({
    approvals: [
      { ts: "2026-12-12T10:00:08Z", tool: "shell.run", verdict: "allow", decided_by: "manual", executed: true },
      { ts: "2026-12-12T10:00:06Z", tool: "files.list", verdict: "allow", decided_by: "reviewer", executed: true },
    ],
  }).approvals;
  const grouped = attachApprovals(captureTurns(shown, window), approvals, window);
  const pauses = grouped.turns[1]!.entries.filter((e) => e.kind === "approval");
  assert.equal(pauses.length, 2);
  assert.match(pauses[0]!.oneLine, /10:00:06Z/, "the earlier pause comes first in a forward replay");
  assert.match(pauses[1]!.oneLine, /10:00:08Z/);
  // a row with no readable time stays unattached rather than borrowing a place
  const untimed = parseApprovalsPayload({
    approvals: [{ ts: "", tool: "shell.run", verdict: "allow", executed: true }],
  }).approvals;
  assert.equal(attachApprovals(captureTurns(shown, window), untimed, window).unattached, 1);
});

test("the default open state survives a re-render: last turn open, tools closed", () => {
  // the panel reads the default on every refresh until the reader flips a key
  assert.match(panel, /if \(!keysTouched\) openKeys\.value = defaultOpenKeys\(grouped\.value\.turns\)/);
  // a step to another call starts that call at the default again, not at the old keys
  assert.match(panel, /watch\(current, \(shown\) => \{/);
  assert.match(panel, /keysTouched = false;/);
  // the prompt parts keep their own stored list, closed by default; the history keys are
  // panel state - one mechanism per thing, no second storage for the turns
  assert.equal(parseOpenParts(null).length, 0, "the prompt parts start closed");
  assert.ok(!/localStorage\.setItem\([^)]*openKeys/.test(panel), "the history keys are not a second store");
});

test("the approvals read parses the trail and never carries a command", () => {
  const got = parseApprovalsPayload({
    approvals: [
      {
        ts: "2026-12-12T10:00:03Z",
        tool: "shell.run",
        verdict: "deny",
        step: "detector",
        decided_by: "detector",
        executed: false,
        command: "rm -rf /", // the route never serves it; the parser keeps no field for it
      },
      { not: "a row" },
    ],
    returned: 2,
  });
  assert.equal(got.approvals.length, 1, "a row with no time, tool and verdict is dropped");
  assert.equal(got.approvals[0]!.decided_by, "detector");
  assert.equal("command" in got.approvals[0]!, false);
  assert.match(approvalText(got.approvals[0]!), /verdict: deny/);
  assert.match(DECIDER_NOTE, /never a person's name/, "the view says a name is not in the record");
  assert.equal(APPROVALS_PATH, "/developer/approvals");
  assert.equal(approvalsQuery("s1", APPROVAL_PAGE), `session=s1&limit=${APPROVAL_PAGE}`);
  assert.equal(approvalsQuery("", 5), "limit=5");
});

test("the default open state: the last turn open, its request and answer inside it", () => {
  const turns = captureTurns(captureWithHistory(historyText, "the answer of this call"));
  const keys = defaultOpenKeys(turns);
  assert.ok(keys.includes(turnKey(2)), "the last turn is open");
  assert.ok(!keys.includes(turnKey(1)), "an earlier turn starts closed");
  const open = turns[1]!.entries
    .filter((e) => keys.includes(e.key))
    .map((e) => e.kind);
  assert.deepEqual(open, ["request", "agent_response", "agent_response"],
    "the request and the answer are open; the tool rows stay closed");
  assert.deepEqual(defaultOpenKeys([]), []);
});


test("the panel is its own tab, never mounted inside the Logs tab", () => {
  // the Logs tab is back to the log view it always was
  assert.ok(!/DeveloperPanel|developer/.test(tab), "the Logs tab names no developer view");
  // app.vue owns the tab: the pane slot renders the harness component with the open session
  assert.match(
    app,
    /<template #pane-developer>[\s\S]*?<DeveloperPanel[\s\S]*?:session="focusedSessionId"/,
  );
  assert.match(
    app,
    /import DeveloperPanel from "\.\.\/\.\.\/harness\/developer\/ui\/developer\/DeveloperPanel\.vue"/,
  );
  // the mobile bottom drawer is the same zone's second face
  assert.match(app, /bottomDrawerActiveId === 'developer'/);
  assert.match(drawer, /bottom: \[[^\]]*"developer"/);
});

test("the switch and the tab read ONE stored state", () => {
  // the key and its parser live beside the tab's registry entry
  assert.match(registry, /DEVELOPER_PANEL_KEY = "omega\.developer-panel"/);
  assert.equal(DEVELOPER_PANEL_KEY, "omega.developer-panel");
  // the three refresh states at the one storage read: missing, off, on
  assert.equal(developerPanelStored(null), false, "no stored value: off");
  assert.equal(developerPanelStored("0"), false, "stored off: off");
  assert.equal(developerPanelStored("1"), true, "stored on: on");
  // boot restores through the parser
  assert.match(app, /developerPanelStored\(localStorage\.getItem\(DEVELOPER_PANEL_KEY\)\)/);
  // the tab rides the SHELL's module gate: developer is in the owner map, and the switch
  // off adds it to the off set, so the strip and the switch cannot disagree
  assert.match(app, /moduleOwners\.set\("developer", "developer"\)/);
  assert.match(app, /off\.add\("developer"\)/);
  assert.match(app, /watch\(\s*\[modulesOff, developerPanel\],/);
  // the module off also takes the switch out of Settings: the entry opens a tab the
  // capsule owns, and the module row is the door back on
  assert.match(
    settings,
    /modulesOff\.value\.has\("developer"\) \? \[\] : \[developerGroup\.value\]/,
  );
  // on: the opener seats it; a flip re-evaluates the gate in the same watcher pair
  assert.match(
    app,
    /function openDeveloperTab\(\) \{\s*paletteOpenDockable\("developer"\);\s*\}\s*watch\(developerPanel, \(on\) => \{\s*if \(on\) openDeveloperTab\(\);\s*\}\);/,
  );
});

test("the tab's seat follows the switch: the bottom floor never seeds it, the opener seats it, the gate removes it", () => {
  // off at boot: the default floor holds the two bottom views, never the switch-owned tab
  const booted = bottomShellPane();
  assert.deepEqual(
    booted.tabs.map((t) => t.component),
    ["terminal", "observability"],
  );
  let tree: DockNode = booted;
  assert.equal(findComponentTab(tree, "developer"), null, "no tab while the switch is off");
  // on: the opener seats it in the bottom shell
  const opened = openSingleton(tree, booted.id, "developer");
  assert.equal(opened.action, "created");
  tree = opened.tree;
  assert.ok(findComponentTab(tree, "developer"), "the tab is there while the switch is on");
  // off again: the shell gate prunes it out (it has no X, so the gate is the only close),
  // and the persisted tree then has nothing for a later boot to resurrect
  const gate: ModuleGate = { owner: new Map([["developer", "developer"]]), off: new Set(["developer"]) };
  const pruned = pruneGatedTabs(tree, gate);
  assert.equal(pruned.changed, true);
  assert.equal(findComponentTab(pruned.tree, "developer"), null, "the tab is gone after the switch off");
});

test("the panel scopes the environment read to its session", () => {
  assert.match(panel, /ENV_PATH\}\?\$\{envQuery\(scopedSession\.value\)\}/);
  assert.match(panel, /~\{\{ s\.tokens \}\} tokens/, "the per-section count reads as the estimate it is");
});

test("the received view shows one call, opens and closes its parts, and remembers them", () => {
  // one call: no row of call buttons, and the picker class is gone from the view
  assert.ok(!/dev-picker/.test(panel), "the row of call buttons is gone");
  assert.ok(
    !/v-for="c in captures"/.test(panel),
    "the received view no longer buttons one call per row",
  );
  // the bar above the view: back, "call x of y", forward, newest
  assert.match(panel, /@click="step\(-1\)"/, "back steps one call back");
  assert.match(panel, /@click="step\(1\)"/, "forward steps one call forward");
  assert.match(panel, /\{\{ barLabel \}\}/, "the bar names the seat of the shown call");
  assert.match(panel, /callBarLabel\(callPosition\(page\.value/, "the label counts the calls on record");
  assert.match(panel, /@click="pickNewest"/, "the newest call is one click away");
  // the arrow keys are the same step
  assert.match(panel, /window\.addEventListener\("keydown", onKey\)/);
  assert.match(panel, /e\.key === "ArrowLeft" \? -1 : 1/, "the arrow keys step the replay");
  // a part is its own collapsible block: the title line is a button that flips one part
  assert.match(
    panel,
    /<button\s+class="dev-sec-head"\s+type="button"\s+:aria-expanded="isOpen\(s\.name\)"\s+@click="togglePart\(s\.name\)">/,
    "the title line is the open/close control",
  );
  assert.match(panel, /<pre v-if="isOpen\(s\.name\)"/, "the body renders only while open");
  // the memory survives the panel: read on mount, written on every click
  assert.match(panel, /openParts\.value = parseOpenParts\(localStorage\.getItem\(OPEN_PARTS_KEY\)\)/);
  assert.match(panel, /localStorage\.setItem\(OPEN_PARTS_KEY, JSON\.stringify\(openParts\.value\)\)/);
  // the received view renders the payload's own sections, ordered by the builder's seats
  assert.match(panel, /v-for="\(s, index\) in parts"/);
  assert.match(panel, /const parts = computed<SectionRow\[\]>\(\(\) => sections\.value\.filter\(\(s\) => s\.name !== HISTORY_PART\)\)/);
  assert.match(panel, /sectionRows\(current\.value\)/);
});

test("the history renders as turns of collapsible entries, each with its own control", () => {
  // a turn is its own block: the title line shows the number, the time and the request
  assert.match(panel, /<strong>turn \{\{ t\.number \}\}<\/strong>/);
  assert.match(panel, /t\.at \? formatEventTime\(t\.at\) : NOT_RECORDED/);
  assert.match(panel, /\{\{ t\.title \}\}/);
  assert.match(
    panel,
    /:aria-expanded="isOpenKey\(turnKey\(t\.number\)\)"\s+@click="toggleKey\(turnKey\(t\.number\)\)"/,
    "the turn's title line opens and closes it",
  );
  // every entry inside a turn opens on its own
  assert.match(panel, /v-for="e in t\.entries"/);
  assert.match(
    panel,
    /:aria-expanded="isOpenKey\(e\.key\)"\s+@click="toggleKey\(e\.key\)"/,
    "an entry's title line opens and closes it",
  );
  assert.match(panel, /<pre v-if="isOpenKey\(e\.key\)" class="dev-pre">\{\{ e\.text \}\}<\/pre>/);
  // the approval is a marked tool call inside its turn, and the view says who is not named
  assert.match(panel, /'dev-entry-' \+ e\.kind/, "an approval entry carries its own mark");
  assert.match(panel, /\{\{ DECIDER_NOTE \}\}/);
});

test("each step ends with the answer of that call", () => {
  // the answer is the capture's own response half, folded into the last turn
  assert.match(panel, /const grouped = computed<\{ turns: Turn\[\]; unattached: number \}>/);
  assert.match(panel, /attachApprovals\(captureTurns\(shown, captures\.value\), approvals\.value, captures\.value\)/);
  assert.match(panel, /answer_truncated|historyRow\?\.truncated/, "the live cut is marked");
  // a chat over the window names how many calls it holds, from the pure half
  assert.match(panel, /\{\{ windowLine \}\}/);
  assert.match(read("harness/developer/ui/developer/developer.ts"), /calls on record/);
  assert.match(read("harness/developer/ui/developer/developer.ts"), /earlier calls are not on record/);
});

test("a request log row opens that call in the received view", () => {
  assert.match(panel, /@click="openCall\(r\.id\)"/, "the request log's row is the door");
  assert.match(
    panel,
    /function openCall\(id: string\): void \{\s*picked\.value = id;\s*view\.value = "received";/,
    "a row click picks the call and shows the received view",
  );
  // a picked call outlives new calls landing: the refresh only clears a pick the ring lost
  assert.match(
    panel,
    /if \(picked\.value && !body\.captures\.some\(\(c\) => c\.id === picked\.value\)\) \{\s*picked\.value = "";/,
    "the refresh keeps a live pick and drops a dead one",
  );
});

test("the panel's header row keeps the chat tab's room under the tab band", () => {
  // the chat's own lead-in is the .messages padding: 16px top. The panel carries the same
  // number and drops the second border line inside the pane's own edge.
  const sheet = read("webui/app/assets/css/main.css");
  const start = sheet.indexOf(".messages {");
  const chat = sheet.slice(start, sheet.indexOf("\n}", start));
  assert.ok(start > 0 && chat.length > 0, "the chat tab's scrollport rule moved");
  assert.match(chat, /padding: 16px 12px;/, "the chat tab's lead-in moved");
  const style = panel.slice(panel.indexOf("<style"));
  const paneStart = style.indexOf(".dev-panel {");
  const paneRule = style.slice(paneStart, style.indexOf("\n  }", paneStart));
  assert.match(paneRule, /padding: 16px 8px 10px;/, "the panel's top room matches the chat's");
  assert.ok(!/border-top:/.test(paneRule), "the pane's own border is the only edge");
});

test("the panel owns its refresh beat now that it is its own tab", () => {
  // the Logs tab used to hand it a tick; as its own tab the panel runs the same interval
  assert.match(panel, /setInterval\(\(\) => void load\(\), REFRESH_MS\)/);
  assert.match(panel, /import \{\s*computed,\s*onBeforeUnmount,\s*onMounted,/);
  assert.ok(!/:refresh-key/.test(app), "the shell passes no refresh tick");
  assert.ok(!/refreshKey/.test(panel), "no host tick prop is left behind");
});

test("the panel's own style carries theme tokens, never raw color literals", () => {
  const style = panel.slice(panel.indexOf("<style"));
  assert.ok(style.length > 0, "the panel ships a style block");
  assert.ok(!/#[0-9a-fA-F]{3,8}\b/.test(style), "a raw hex literal in the panel style");
  assert.ok(!/rgba?\(/.test(style), "a raw rgb() literal in the panel style");
  assert.ok(!/font-family\s*:/.test(style), "a raw font-family in the panel style");
});

test("the settings switch is its own client group, off by default", () => {
  assert.match(settings, /key: "developer\.panel"/);
  assert.match(settings, /key: "developer",\s*\n\s*label: "developer"/);
  assert.match(settings, /default: false/);
  assert.match(settings, /CLIENT_KNOB_PREFIXES = \["chat\.", "dock\.", "developer\."\]/);
  assert.match(settings, /emit\("update:developerPanel", on\)/);
  assert.match(settings, /opens the developer tab/);
  assert.match(nav, /developer: SURFACE_FRONTEND/);
  assert.equal(DEVELOPER_PANEL_KNOB, "developer.panel");
});

test("the switch's box reads the live prop, never a fallthrough", () => {
  // the reported defect: clientValue had no developer branch, so the box fell through to
  // the theme id and always rendered empty while the panel was open.
  const body = settings.slice(
    settings.indexOf("const clientValue"),
    settings.indexOf("// serverValue reads draft-first"),
  );
  assert.match(body, /if \(knob\.key === "developer\.panel"\) return props\.developerPanel === true;/);
  // the fallthrough must stay the theme id: the developer row can never own it
  assert.ok(
    body.trimEnd().endsWith("return props.themeId;\n  };"),
    "the theme id stays the last fallthrough",
  );
  assert.match(app, /v-model:developer-panel="developerPanel"/);
});

test("the panel and its pure half issue no write", () => {
  for (const [name, src] of [
    ["DeveloperPanel.vue", panel],
    ["developer.ts", read("harness/developer/ui/developer/developer.ts")],
  ] as const) {
    assert.ok(!/\bPOST\b/.test(src), `${name} mentions POST`);
    assert.ok(!/\bPUT\b/.test(src), `${name} mentions PUT`);
    assert.ok(!/\bDELETE\b/.test(src), `${name} mentions DELETE`);
    assert.ok(!/method:\s*["']/.test(src), `${name} passes a request method`);
  }
  // every fetch in the SFC is a bare GET of a route constant
  const fetches = panel.match(/fetch\(/g) ?? [];
  assert.equal(fetches.length, 1, "one fetch helper, one code path");
});
