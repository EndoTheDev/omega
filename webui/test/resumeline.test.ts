// omega webui: the restart lane's Continue line. Layers, matching the house patterns:
// the pure helpers (omega.ts): parseCutRun, cutRunLineVisible, the line text;
// the fetch wrappers: fetchCutRun / postContinueRun URLs, method and error reason;
// the chat host: continueRun refuses with the server's reason and attaches on success;
// source pins: ChatTab.vue places the line over the composer and guards ephemeral chats.
// Run: node --test webui/test/ (node >= 23 runs TS natively)
import { test, afterEach } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

import {
  CONTINUE_LABEL,
  RESTART_CUT_LINE,
  cutRunLineVisible,
  fetchCutRun,
  parseCutRun,
  postContinueRun,
} from "../app/composables/omega.ts";
import { createChatHost, type ChatHostDeps } from "../app/composables/chat.ts";

const here = dirname(fileURLToPath(import.meta.url));
const read = (rel: string): string => readFileSync(join(here, rel), "utf8");
const chatTab = read("../app/components/ChatTab.vue");

let savedFetch: typeof globalThis.fetch;
afterEach(() => {
  globalThis.fetch = savedFetch;
});

interface Call {
  url: string;
  method: string;
}

function stubFetch(route: (url: string, method: string) => Response): Call[] {
  savedFetch = globalThis.fetch;
  const calls: Call[] = [];
  globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    const method = (init?.method ?? "GET").toUpperCase();
    calls.push({ url, method });
    return route(url, method);
  }) as typeof globalThis.fetch;
  return calls;
}

function hostDeps(over: Partial<ChatHostDeps> = {}): ChatHostDeps {
  return {
    setTabSessionRef: () => {},
    refreshSessions: () => {},
    sessionRow: () => undefined,
    markRead: () => {},
    isFocused: () => false,
    ...over,
  };
}

// the pure contract

test("the line carries the exact wording and button label", () => {
  assert.equal(RESTART_CUT_LINE, "This run was cut off by a restart.");
  assert.equal(CONTINUE_LABEL, "Continue");
});

test("parseCutRun accepts only a literal true", () => {
  assert.equal(parseCutRun({ cut_run: true }), true);
  assert.equal(parseCutRun({ cut_run: false }), false);
  assert.equal(parseCutRun({ cut_run: "true" }), false);
  assert.equal(parseCutRun({ cut_run: 1 }), false);
  assert.equal(parseCutRun(null), false);
  assert.equal(parseCutRun(undefined), false);
  assert.equal(parseCutRun("true"), false);
});

test("cutRunLineVisible: a saved chat with a cut run only", () => {
  assert.equal(cutRunLineVisible(true, false, true), true);
  assert.equal(cutRunLineVisible(false, false, true), false, "no cut run, no line");
  assert.equal(cutRunLineVisible(true, true, true), false, "an ephemeral chat gets no line");
  assert.equal(cutRunLineVisible(true, false, false), false, "a draft has no session to ask");
});

// the fetch wrappers

test("fetchCutRun asks GET /sessions/{id}/resume and reads cut_run", async () => {
  const calls = stubFetch(() => new Response(JSON.stringify({ cut_run: true }), { status: 200 }));
  assert.equal(await fetchCutRun("s 1"), true);
  assert.deepEqual(calls, [{ url: "/sessions/s%201/resume", method: "GET" }]);

  stubFetch(() => new Response(JSON.stringify({ cut_run: false }), { status: 200 }));
  assert.equal(await fetchCutRun("s1"), false);

  stubFetch(() => new Response("", { status: 404 }));
  assert.equal(await fetchCutRun("s1"), false, "an unknown session answers no line");

  stubFetch(() => new Response("", { status: 501 }));
  assert.equal(await fetchCutRun("s1"), false, "a seam-off answer is no line");

  stubFetch(() => new Response("boom", { status: 500 }));
  await assert.rejects(() => fetchCutRun("s1"), /resume: 500/);
});

test("postContinueRun posts and surfaces the server's refusal reason", async () => {
  const calls = stubFetch(() => new Response(JSON.stringify({ started: true }), { status: 200 }));
  await assert.doesNotReject(() => postContinueRun("s1"));
  assert.deepEqual(calls, [{ url: "/sessions/s1/resume", method: "POST" }]);

  stubFetch(() => new Response("session already running\n", { status: 409 }));
  await assert.rejects(
    () => postContinueRun("s1"),
    (e: unknown) => e instanceof Error && e.message === "session already running",
  );

  stubFetch(() => new Response("", { status: 409 }));
  await assert.rejects(
    () => postContinueRun("s1"),
    (e: unknown) => e instanceof Error && e.message === "continue: 409",
  );
});

// the chat host

test("continueRun says so and does nothing when the chat holds a live run", async () => {
  const calls = stubFetch(() => new Response("session already running\n", { status: 409 }));
  const host = createChatHost(hostDeps());
  const st = host.ensureState("k", "s1");
  const started = await host.continueRun("k");
  assert.equal(started, false);
  assert.equal(st.statusLine, "session already running");
  assert.deepEqual(calls, [{ url: "/sessions/s1/resume", method: "POST" }], "no attach or reload");
});

test("continueRun attaches on success and re-reads the rows", async () => {
  const calls = stubFetch((url, method) => {
    if (method === "POST") return new Response(JSON.stringify({ started: true }), { status: 200 });
    return new Response("missing", { status: 404 });
  });
  const host = createChatHost(hostDeps());
  const st = host.ensureState("k", "s1");
  st.statusLine = "old";
  const started = await host.continueRun("k");
  assert.equal(started, true);
  assert.equal(st.statusLine, "");
  assert.ok(
    calls.some((c) => c.url === "/sessions/s1/resume" && c.method === "POST"),
    "the click hits the continue route",
  );
  assert.ok(
    calls.some((c) => c.url === "/sessions/s1/events" && c.method === "GET"),
    "the detached run's live stream is attached",
  );
  assert.ok(
    calls.some((c) => c.url === "/sessions/s1/transcript" && c.method === "GET"),
    "the rows are re-read once the run ends",
  );
});

test("continueRun refuses a draft and an ephemeral chat without a request", async () => {
  const calls = stubFetch(() => new Response("{}", { status: 200 }));
  const host = createChatHost(hostDeps());
  host.ensureState("draft");
  assert.equal(await host.continueRun("draft"), false);
  host.ensureState("eph", "eph-x1", true);
  assert.equal(await host.continueRun("eph"), false);
  assert.deepEqual(calls, []);
});

// source pins: the component wiring (components are not importable in node)

test("ChatTab places the line at the end of the chat, over the composer", () => {
  const line = chatTab.indexOf('class="resume-line"');
  const composer = chatTab.indexOf("<AppComposer");
  const wrap = chatTab.indexOf('class="messages-wrap"');
  assert.ok(line > 0, "the resume line is missing from ChatTab.vue");
  assert.ok(wrap >= 0 && wrap < line, "the line stands after the chat scrollport");
  assert.ok(composer > line, "the line stands over the new-message field");
  assert.ok(chatTab.includes('v-if="showResumeLine"'), "the line is gated by the read-only answer");
  assert.ok(chatTab.includes("{{ RESTART_CUT_LINE }}"), "the line renders the exact wording");
  assert.ok(chatTab.includes("{{ CONTINUE_LABEL }}"), "the button renders the exact label");
  assert.ok(chatTab.includes('@click="onResumeContinue"'), "the click starts the run");
  assert.ok(chatTab.includes("fetchCutRun("), "the line comes from the read-only server question");
  assert.ok(chatTab.includes("host.continueRun(stateKey)"), "the click goes through the host");
  assert.ok(
    chatTab.includes("cutRunLineVisible(cutRun.value, isEphemeral || !!state.value?.ephemeral"),
    "an ephemeral chat never shows the line",
  );
});
