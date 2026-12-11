// omega webui: the compact's chat lines and the terminal/log lines are ONE wording.
// The server decides both (agent.CompactSay); the chat must not invent its own phrasing,
// so the client constants are pinned to the Go source, and the render is pinned to show
// them IN the transcript (never only in the status line the activity text hides).
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

import {
  COMPACT_FAILED_LINE,
  COMPACT_START_LINE,
  COMPACT_STATE_DONE,
  COMPACT_WAITING_LINE,
} from "../app/composables/commands.ts";
import { createChatHost, type ChatHostDeps } from "../app/composables/chat.ts";
import type { ToolItem } from "../app/composables/omega.ts";

const here = dirname(fileURLToPath(import.meta.url));
const goCompact = readFileSync(join(here, "../../agent/sessioncompact.go"), "utf8");
const chatTab = readFileSync(join(here, "../app/components/ChatTab.vue"), "utf8");
const chatSource = readFileSync(join(here, "../app/composables/chat.ts"), "utf8");

describe("the compact's four lines: one wording across the two surfaces", () => {
  it("the start line is the server's own phrase", () => {
    assert.ok(
      goCompact.includes(`Text:  "${COMPACT_START_LINE}"`),
      `${COMPACT_START_LINE} must be the phrase agent.CompactStartWords words`,
    );
  });

  it("the failed line is the server's own phrase", () => {
    assert.ok(
      goCompact.includes(`Text:  "${COMPACT_FAILED_LINE}"`),
      `${COMPACT_FAILED_LINE} must be the phrase agent.CompactFailedWords words`,
    );
  });

  it("done and skipped are the server's, never re-derived in the client", () => {
    assert.match(goCompact, /"Done: from %d to %d tokens, %d messages folded"/);
    assert.ok(goCompact.includes(`"Skipped: " + compactSkipReason`), "one skipped wording");
    // the client renders the answer text verbatim: no local sprintf of the numbers
    assert.ok(COMPACT_STATE_DONE === "done");
    assert.match(COMPACT_WAITING_LINE, /Waiting for the compact/);
  });
});

describe("the compact lines live IN the chat", () => {
  it("the transcript renders them, ahead of the activity line", () => {
    const notices = chatTab.indexOf('class="compact-line"');
    const activity = chatTab.indexOf('class="activity-line"');
    assert.ok(notices > -1, "ChatTab renders the notice rows");
    assert.ok(activity > -1, "ChatTab still renders the activity line");
    assert.ok(notices < activity, "the compact lines precede the activity line");
  });

  it("each state carries its own class so the failed line can be tinted", () => {
    assert.match(chatTab, /:class="'compact-' \+ notice\.state"/);
  });

  it("the status line cannot hide them - they are not one of its branches", () => {
    const block = chatTab.slice(
      chatTab.indexOf('v-for="notice in notices"'),
      chatTab.indexOf('class="activity-line"'),
    );
    assert.doesNotMatch(block, /v-else-if="statusLine"/, "the notices are never the status line");
  });
});

// ---------------------------------------------------------------------------
// The live view and the reloaded view are ONE compaction. The server records a compact as a
// compress tool call plus its result at the session tail; a reload renders those rows, and
// the open chat must render the same rows the moment they land. These tests drive the real
// chat host with the wire stubbed, so the pin is the behavior a reader sees, not a string.

const SID = "s-1";
const DONE_TEXT = "Done: from 15691 to 1936 tokens, 43 messages folded";
const SUMMARY = "the folded summary of the earlier turns";
const NO_STEP_YET = [
  { kind: "user", id: "1", content: "an earlier question", time: "2026-12-11T09:00:00Z" },
  { kind: "message", id: "2", content: "an earlier answer", time: "2026-12-11T09:00:01Z" },
];
// the two rows AppendCompact writes at the tail (harness/store/blocks.go)
const WITH_STEP = [
  ...NO_STEP_YET,
  {
    kind: "tool_call",
    tool_call: { id: "compress-3", name: "compress", arguments: { from: "1", to: "2", messages: 43 } },
  },
  { kind: "tool_result", tool_call_id: "compress-3", content: SUMMARY, elapsed_ms: 0 },
];

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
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

// stubWire answers every route a compact touches; `rows()` is what the store holds right now.
function stubWire(rows: () => unknown[], dispatch: () => Response) {
  const saved = globalThis.fetch;
  globalThis.fetch = (async (input: unknown) => {
    const url = String(input);
    if (url === "/commands/dispatch") return dispatch();
    if (url.endsWith("/transcript"))
      return json({ session: { id: SID, updated_at: "2026-12-11T09:00:02Z" }, items: rows(), running: false });
    if (url.endsWith("/context")) return json({ run_tokens: 1936, tokens: 1936 });
    if (url.endsWith("/queue")) return json({ queued: [] });
    return json({}, 404);
  }) as typeof fetch;
  return () => {
    globalThis.fetch = saved;
  };
}

const isCompressStep = (item: { kind?: string; name?: string }) =>
  item.kind === "tool" && item.name === "compress";

describe("a compact reaches the open chat as the step a reload shows", () => {
  it("a done compact lands as the compress tool step with no reload, and its lines stay", async () => {
    let compacted = false;
    let canvasReads = 0;
    const restore = stubWire(
      () => (compacted ? WITH_STEP : NO_STEP_YET),
      () => {
        compacted = true; // the server appended the carrier pair before it answered
        return json({
          kind: "command",
          text: DONE_TEXT,
          compact: { state: COMPACT_STATE_DONE, before: 15691, after: 1936, folded: 43 },
        });
      },
    );
    try {
      const host = createChatHost(
        hostDeps({
          canvasRefresh: async () => {
            canvasReads += 1;
          },
        }),
      );
      host.ensureState("c1", SID);
      await host.load("c1", SID);
      assert.equal(host.states.get("c1")!.restored.some(isCompressStep), false, "no step before the compact");

      await host.command("c1", "/compact");

      const st = host.states.get("c1")!;
      const step = st.restored.find(isCompressStep) as ToolItem;
      assert.ok(step, "the compress tool step is in the open chat's rows, with no reload");
      assert.equal(step.status, "done", "the call has its result, so it reads done");
      assert.equal(step.result, SUMMARY, "the step carries the server's summary verbatim");
      assert.match(String(step.output), /"messages":\s*43/, "the arguments name the folded span");
      assert.equal(canvasReads, 1, "the canvas panel rows were re-read too");

      // the lines stay: the start line, then the done line with both numbers and the count
      assert.deepEqual(
        st.notices.map((n) => [n.state, n.text]),
        [
          ["start", COMPACT_START_LINE],
          ["done", DONE_TEXT],
        ],
        "the notice lines stay after the step arrives",
      );
      assert.equal(st.statusLine, "", "the step does not leave an empty status in place of the lines");
    } finally {
      restore();
    }
  });

  it("a skipped compact keeps its line and appends no step", async () => {
    let canvasReads = 0;
    const restore = stubWire(
      () => NO_STEP_YET,
      () =>
        json({
          kind: "command",
          text: "Skipped: the chat is too short to fold",
          compact: { state: "skipped" },
        }),
    );
    try {
      const host = createChatHost(
        hostDeps({
          canvasRefresh: async () => {
            canvasReads += 1;
          },
        }),
      );
      host.ensureState("c1", SID);
      await host.load("c1", SID);
      await host.command("c1", "/compact");

      const st = host.states.get("c1")!;
      assert.deepEqual(
        st.notices.map((n) => [n.state, n.text]),
        [
          ["start", COMPACT_START_LINE],
          ["skipped", "Skipped: the chat is too short to fold"],
        ],
      );
      assert.equal(st.restored.some(isCompressStep), false, "a skip writes no step");
      assert.equal(canvasReads, 0, "nothing was appended, so nothing is re-read");
    } finally {
      restore();
    }
  });

  it("a failed compact keeps its line, both from the server and from a dispatch that never answered", async () => {
    const failedText = "Compacting failed: the model did not answer";
    const restore = stubWire(
      () => NO_STEP_YET,
      () => json({ kind: "command", text: failedText, compact: { state: "failed" } }),
    );
    try {
      const host = createChatHost(hostDeps());
      host.ensureState("c1", SID);
      await host.load("c1", SID);
      await host.command("c1", "/compact");

      const st = host.states.get("c1")!;
      assert.deepEqual(
        st.notices.map((n) => [n.state, n.text]),
        [
          ["start", COMPACT_START_LINE],
          ["failed", failedText],
        ],
      );
      assert.equal(st.restored.some(isCompressStep), false, "a failure writes no step");
    } finally {
      restore();
    }

    // the dispatch itself failing: the client's own line replaces the hanging start line
    const restoreThrow = stubWire(
      () => NO_STEP_YET,
      () => json({ error: "boom" }, 500),
    );
    try {
      const host = createChatHost(hostDeps());
      host.ensureState("c1", SID);
      await host.load("c1", SID);
      await host.command("c1", "/compact");

      const st = host.states.get("c1")!;
      assert.deepEqual(
        st.notices.map((n) => [n.state, n.text]),
        [
          ["start", COMPACT_START_LINE],
          ["failed", COMPACT_FAILED_LINE],
        ],
      );
      assert.equal(st.restored.some(isCompressStep), false, "a failed dispatch writes no step");
    } finally {
      restoreThrow();
    }
  });

  it("both compact doors read the appended rows back", () => {
    // the composer's /compact
    assert.match(chatSource, /if \(state === COMPACT_STATE_DONE\) await refreshCompactRows\(key\)/);
    // the model-switch dialog's "compact and switch" door
    assert.match(
      chatTab,
      /if \(compactState === COMPACT_STATE_DONE\) await host\.refreshCompactRows\(stateKey\)/,
    );
  });
});
