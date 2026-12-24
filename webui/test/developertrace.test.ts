// omega webui: the developer panel's TRACE view - the steps of one run as spans on one
// time axis (the kit's waterfall).
// Two halves, the house convention:
//
//   1. the PURE half (harness/developer/ui/developer/developer.ts): the steps of a run
//      become spans with a name, a start, a duration and their nesting; the row link a
//      click follows into the view "received".
//   2. the SFC wiring (DeveloperPanel.vue, KitWaterfall.vue) as source pins.
//
// Run: node --test test/developertrace.test.ts
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

import {
  DELEGATE_TOOL,
  TRACE_EMPTY,
  delegateChildren,
  flatSpans,
  parseSessionsPayload,
  parseTranscriptPayload,
  traceRange,
  traceRunItems,
  traceSpans,
  transcriptPath,
  type ApprovalRow,
  type ModelCapture,
  type TraceChild,
  type TraceItem,
  type WaterfallSpan,
} from "../../harness/developer/ui/developer/developer.ts";

const here = dirname(fileURLToPath(import.meta.url));
const webui = join(here, "..");
const read = (...parts: string[]): string => readFileSync(join(...parts), "utf8");

const stripComments = (src: string): string =>
  src
    .replace(/<!--[\s\S]*?-->/g, "")
    .replace(/\/\*[\s\S]*?\*\//g, "")
    .replace(/(^|[^:])\/\/[^\n]*/g, "$1");

const T0 = Date.parse("2026-12-23T10:00:00.000Z");
const at = (ms: number): string => new Date(T0 + ms).toISOString();

const capture = (over: Partial<ModelCapture> = {}): ModelCapture => ({
  id: "cap-1",
  at: at(0),
  turn: 1,
  model: "test-model",
  sections: [],
  bytes: 0,
  usage: { prompt_tokens: 0, completion_tokens: 0 },
  duration_ms: 1000,
  ...over,
});

// one run: a request, a model call that thought and answered, a tool call with a wait for
// an approval, its result, then the next request (a new run)
const runItems: TraceItem[] = [
  { kind: "user", id: "u1", time: at(0) },
  { kind: "thinking", id: "m1", time: at(1000), thinking_ms: 400 },
  { kind: "message", id: "m1", time: at(1000), response_ms: 600 },
  { kind: "tool_call", id: "m1", time: at(1000), tool_call: { id: "tc1", name: "shell.run" } },
  { kind: "tool_result", id: "r1", time: at(3000), tool_call_id: "tc1", elapsed_ms: 1500 },
  { kind: "user", id: "u2", time: at(300000) },
  { kind: "message", id: "m2", time: at(301000), response_ms: 500 },
];

const approvals: ApprovalRow[] = [
  { ts: at(2000), tool: "shell.run", verdict: "allow", decided_by: "reviewer", executed: true },
];

test("the run picked is the one that holds the picked capture", () => {
  const slice = traceRunItems(runItems, T0 + 100);
  assert.deepEqual(
    slice.map((i) => i.id ?? i.kind),
    ["u1", "m1", "m1", "m1", "r1"],
    "the run stops at the next request",
  );
});

test("the steps of a run become spans with a name, a start and a duration", () => {
  const spans = traceSpans({
    capture: capture(),
    captures: [capture()],
    approvals,
    items: runItems,
    now: T0 + 5000,
  });
  assert.equal(spans.length, 1, "one model call in the run");
  const call = spans[0]!;
  assert.equal(call.kind, "model");
  assert.equal(call.label, "model call");
  assert.equal(call.start, 0);
  assert.equal(call.duration, 1000, "thinking 400 + response 600");
  const kids = call.children ?? [];
  assert.deepEqual(
    kids.map((k) => k.label),
    ["thinking", "tool call - shell.run"],
  );
  const think = kids[0]!;
  assert.equal(think.kind, "thinking");
  assert.equal(think.start, 0);
  assert.equal(think.duration, 400);
  const tool = kids[1]!;
  assert.equal(tool.kind, "tool");
  assert.equal(tool.start, 1000, "the call is dispatched when the answer lands");
  assert.equal(tool.duration, 2000, "from the dispatch to the result");
  const wait = (tool.children ?? [])[0];
  assert.ok(wait, "the verdict is a child of the call it gated");
  assert.equal(wait!.kind, "approval");
  assert.equal(wait!.label, "wait for approval");
  assert.equal(wait!.start, 1000);
  assert.equal(wait!.duration, 1000, "from the dispatch to the verdict's stamp");
});

test("a run with no placeable step is empty, and the view says so", () => {
  assert.deepEqual(traceSpans({ captures: [], approvals: [], items: [], now: T0 }), []);
  assert.deepEqual(
    traceSpans({ captures: [], approvals: [], items: [{ kind: "user", time: at(0) }], now: T0 }),
    [],
  );
  assert.equal(TRACE_EMPTY, "no steps of this run are on record yet");
});

test("a run still streaming places its running step at the clock now", () => {
  const items: TraceItem[] = [
    { kind: "user", id: "u1", time: at(0) },
    { kind: "thinking", id: "m1", running: true, elapsed_ms: 700 },
  ];
  const spans = traceSpans({ captures: [], approvals: [], items, now: T0 + 700 });
  assert.equal(spans.length, 1);
  assert.equal(spans[0]!.start, 0);
  assert.equal(spans[0]!.duration, 700);
  assert.equal(spans[0]!.children?.[0]?.kind, "thinking");
  assert.equal(spans[0]!.children?.[0]?.duration, 700);
});

test("an agent that was handed work carries its own steps as children", () => {
  const items: TraceItem[] = [
    { kind: "user", id: "u1", time: at(0) },
    { kind: "tool_call", id: "m1", time: at(1000), tool_call: { id: "d1", name: DELEGATE_TOOL } },
    { kind: "tool_result", id: "r1", time: at(9000), tool_call_id: "d1", elapsed_ms: 8000 },
  ];
  const child: TraceChild = {
    session: "child-1",
    label: "delegate:task-1",
    items: [
      { kind: "user", id: "cu", time: at(1200) },
      { kind: "thinking", id: "cm1", time: at(3000), thinking_ms: 500 },
      { kind: "message", id: "cm1", time: at(3000), response_ms: 400 },
      {
        kind: "tool_call",
        id: "cm1",
        time: at(3000),
        tool_call: { id: "ct1", name: "files.read" },
      },
      { kind: "tool_result", id: "cr1", time: at(4500), tool_call_id: "ct1", elapsed_ms: 1400 },
    ],
  };
  const spans = traceSpans({
    captures: [],
    approvals: [],
    items,
    children: [child],
    now: T0 + 10000,
  });
  const handed = flatSpans(spans).find((s) => s.kind === "delegate");
  assert.ok(handed, "the delegate call is a span of its own kind");
  assert.equal(handed!.label, "tool call - delegate.task");
  assert.equal(handed!.start, 1000, "the call is dispatched when the answer lands");
  assert.equal(handed!.duration, 8000, "from the dispatch to the child's result");
  const call = spans[0]!;
  assert.equal(call.kind, "model");
  assert.equal(call.start, 0, "the call that answered with a call alone began at the request");
  assert.equal(call.duration, 1000);
  const kids = handed!.children ?? [];
  assert.equal(kids.length, 1, "the child's model call");
  const childCall = kids[0]!;
  assert.equal(childCall.kind, "model");
  assert.equal(childCall.start, 2100, "placed on the parent's axis");
  assert.equal(childCall.duration, 900);
  assert.deepEqual(
    (childCall.children ?? []).map((k) => k.label),
    ["thinking", "tool call - files.read"],
  );
  const childTool = (childCall.children ?? [])[1]!;
  assert.equal(childTool.start, 3000);
  assert.equal(childTool.duration, 1500);
  assert.ok(
    flatSpans(spans).every((s) => s.value !== undefined && s.value !== ""),
    "every span has an id the kit can key on",
  );
  const ids = flatSpans(spans).map((s) => s.value);
  assert.equal(new Set(ids).size, ids.length, "span values are unique in the tree");
});

test("traceRange spans the latest end and never an empty stretch", () => {
  const spans: WaterfallSpan[] = [
    { value: "a", label: "a", kind: "model", start: 0, duration: 1000 },
    { value: "b", label: "b", kind: "tool", start: 500, duration: 700 },
  ];
  assert.deepEqual(traceRange(spans), [0, 1200]);
  assert.deepEqual(traceRange([]), [0, 1]);
});

test("a click on a bar finds the step's row in received, where the row exists", () => {
  const c = capture({
    sections: [
      {
        name: "history",
        order: 1,
        tokens: 10,
        bytes: 20,
        text: "\n[user]\nrun it\n",
      },
    ],
    answer: "[tool_call id=tc1 name=shell.run] {\"command\":\"ls\"}",
  });
  const spans = traceSpans({
    capture: c,
    captures: [c],
    approvals,
    items: runItems,
    now: T0 + 5000,
  });
  const call = spans[0]!;
  assert.deepEqual(call.row, { call: "cap-1" }, "the model call opens its capture");
  const tool = (call.children ?? [])[1]!;
  assert.equal(tool.row?.call, "cap-1");
  assert.match(tool.row?.key ?? "", /^1\/tool_call-/, "the tool call's own entry row");
  const wait = (tool.children ?? [])[0]!;
  assert.equal(wait.row?.call, "cap-1");
  assert.match(wait.row?.key ?? "", /^1\/approval-/, "the verdict's entry row");
});

test("the transcript read parses the wire and names its path", () => {
  assert.equal(transcriptPath("s 1"), "/sessions/s%201/transcript");
  const body = parseTranscriptPayload({
    items: [
      { kind: "user", id: "u1", time: at(0), content: "hi" },
      { kind: "tool_call", id: "m1", time: at(10), tool_call: { id: "t1", name: "shell.run" } },
      { kind: "tool_result", time: at(20), tool_call_id: "t1", elapsed_ms: 5 },
      { kind: "", content: "dropped" },
    ],
  });
  assert.equal(body.items.length, 3);
  assert.equal(body.items[1]!.tool_call?.name, "shell.run");
  assert.equal(body.items[2]!.elapsed_ms, 5);
});

test("delegate children are the sessions handed work by this chat, oldest first", () => {
  const rows = parseSessionsPayload([
    { id: "s1", label: "mine" },
    { id: "c2", delegate_parent: "s1", label: "delegate:task-2", created_at: at(9000) },
    { id: "c1", delegate_parent: "s1", label: "delegate:task-1", created_at: at(2000) },
    { id: "other", delegate_parent: "s2", label: "delegate:task-3", created_at: at(1000) },
  ]);
  const kids = delegateChildren(rows, "s1");
  assert.deepEqual(kids.map((k) => k.id), ["c1", "c2"]);
  assert.deepEqual(delegateChildren(rows, ""), []);
});

test("the panel has the fifth view and mounts the kit's waterfall through its wrapper", () => {
  const panel = stripComments(read("..", "harness", "developer", "ui", "developer", "DeveloperPanel.vue"));
  assert.match(panel, /v-for="v in VIEWS"/, "the view buttons come from the one list");
  assert.match(panel, /v-else-if="view === 'trace'"/, "the trace view is one of the branches");
  assert.match(panel, /import KitWaterfall from "~\/components\/ui\/KitWaterfall\.vue"/);
  assert.match(panel, /<KitWaterfall[\s\S]*?:items="trace"/, "the panel hands it the spans");
  assert.match(
    panel,
    /<KitWaterfall[\s\S]*?:label="VIEW_LABELS\.trace"/,
    "the waterfall's treegrid carries an accessible name",
  );
  assert.match(panel, /@value-change="onTraceValue"/, "a click opens the received row");
  assert.match(panel, /\{\{ TRACE_EMPTY \}\}/, "a run with no span shows the one line");
  assert.match(panel, /SESSIONS_PATH/, "the transcript is read through the one sessions prefix");
});

test("the wrapper rides the kit's waterfall and paints the four kinds from tokens", () => {
  const wf = stripComments(read("app", "components", "ui", "KitWaterfall.vue"));
  assert.match(wf, /from "@ui-sdk\/vue\/waterfall"/);
  assert.match(wf, /\blabel: string;/, "the wrapper requires the accessible name");
  assert.match(wf, /<Waterfall[\s\S]*?:aria-label="label"/, "the name lands on the treegrid");
  for (const part of [
    "WaterfallRow",
    "WaterfallRowHeader",
    "WaterfallIndicator",
    "WaterfallBar",
    "WaterfallAxis",
  ]) {
    assert.match(wf, new RegExp(`\\b${part}\\b`), `${part}: the kit's part renders the row`);
  }
  assert.match(wf, /var\(--waterfall-start\)/, "the primitive places the bar");
  assert.match(wf, /var\(--waterfall-size\)/);
  assert.match(wf, /var\(--waterfall-level/, "the primitive indents the tree");
  assert.doesNotMatch(wf, /keydown=/, "the keyboard is the primitive's, never hand-rolled");
  for (const [kind, token] of [
    ["model", "accent"],
    ["thinking", "text-dim"],
    ["tool", "unread"],
    ["delegate", "ok"],
    ["approval", "warn"],
  ] as const) {
    assert.match(
      wf,
      new RegExp(`\\.kit-wf-paint\\[data-kind="${kind}"\\]\\s*\\{[^}]*background:\\s*var\\(--${token}\\)`),
      `${kind}: its bar is the --${token} token`,
    );
  }
});
