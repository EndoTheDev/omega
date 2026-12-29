// omega webui: one compact is ONE block in the chat, from start to finish - named compress,
// "Compacting..." and a running meter while it works, the server's done line and the total
// time when it lands, the summary (and the folded file) when it is opened. The live block
// and the durable compress step the store holds render through ONE component, so a reload
// shows the same block and the two surfaces cannot drift.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

import {
  COMPACT_FAILED_LINE,
  COMPACT_START_LINE,
  COMPACT_STATE_DONE,
  COMPACT_STATE_FAILED,
  COMPACT_STATE_QUEUED,
  COMPACT_STATE_SKIPPED,
  COMPACT_WAITING_LINE,
} from "../app/composables/commands.ts";
import {
  createChatHost,
  liveCompactOf,
  pushCompactNotice,
  retireCompactFromRows,
  type ChatHostDeps,
  type ChatState,
  type CompactBlock,
} from "../app/composables/chat.ts";
import type { ToolItem, TranscriptItem } from "../app/composables/omega.ts";

const here = dirname(fileURLToPath(import.meta.url));
const goCompact = readFileSync(join(here, "../../agent/sessioncompact.go"), "utf8");
const chatTab = readFileSync(join(here, "../app/components/ChatTab.vue"), "utf8");
const chatSource = readFileSync(join(here, "../app/composables/chat.ts"), "utf8");
const compactBlockSfc = readFileSync(
  join(here, "../app/components/chat/CompactBlock.vue"),
  "utf8",
);
const mainCss = readFileSync(join(here, "../app/assets/css/main.css"), "utf8");

describe("the compact's words are the server's", () => {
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

  it("the done line says about, names the kept count, and the client never re-derives it", () => {
    assert.match(
      goCompact,
      /"Done: from about %s to about %s tokens, %d rows folded, %d kept at the start, %d kept unchanged\."/,
      "one wording, the server's: two about numbers, the rows folded, and both kept counts",
    );
    assert.match(goCompact, /func CompactDoneLine\(/, "the durable carrier quotes the same line");
    assert.ok(goCompact.includes(`"Skipped: " + compactSkipReason`), "one skipped wording");
    assert.equal(COMPACT_STATE_DONE, "done");
    assert.match(COMPACT_WAITING_LINE, /Waiting for the compact/);
  });
});

describe("the block is the chat's one surface for a compact", () => {
  it("the loose text rows are gone", () => {
    assert.doesNotMatch(chatTab, /class="compact-line"/, "no loose compact row in the panel");
    assert.doesNotMatch(chatTab, /compact-'\s*\+\s*notice\.state/, "no per-state loose row");
    assert.doesNotMatch(mainCss, /\.compact-line\b/, "the loose row's rules are deleted");
    assert.doesNotMatch(mainCss, /\.compact-queued\b/, "the queued tint went with it");
  });

  it("ChatTab renders the one block, and the parked send as a plain waiting line", () => {
    assert.match(chatTab, /<CompactBlock/, "the live block renders in the transcript");
    assert.match(chatTab, /liveCompactOf\(/, "one block per compact, by the pure rule");
    assert.match(
      chatTab,
      /retireCompactFromRows\(/,
      "the durable row takes the block over for good",
    );
    assert.doesNotMatch(
      chatTab,
      /transcriptItems\.value\.filter\(/,
      "the transcript keeps the durable row in its own place",
    );
    assert.match(chatTab, /class="compact-waiting"/, "a parked send keeps its own line");
  });

  it("the block wears the tool face: name, meter, opened sections", () => {
    assert.match(compactBlockSfc, /class="tool-name">compress</, "the block is named compress");
    assert.match(compactBlockSfc, /useElapsed/, "the running meter is the tool rows' meter");
    assert.match(compactBlockSfc, /tool-section-label">output</, "opened: the summary");
    assert.match(compactBlockSfc, /tool-section-label">file</, "opened: the folded file");
    assert.match(compactBlockSfc, /is-error/, "a skipped or failed compact reads as an error");
  });
});

// ---------------------------------------------------------------------------
// The live block's lifecycle. These drive the real composable, so the pin is the state a
// tab holds, not a string.

const SUMMARY = "the folded summary of the earlier turns";
const FILE = "/home/endo/.omega/chats/s-1/folded-1.md";
const DONE_TEXT =
  "Done: from about 15700 to about 1900 tokens, 43 messages folded, 2 kept unchanged.";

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

function blankState(): ChatState {
  return createChatHost(hostDeps()).ensureState("c1", "s-1");
}

const step = (result: string): ToolItem => ({
  kind: "tool",
  name: "compress",
  status: "done",
  result,
  text: DONE_TEXT,
  file: FILE,
  folded: 43,
});

describe("a compact's block: one, in place, from start to done", () => {
  it("the start notice opens it and the done notice settles THE SAME block", () => {
    const st = blankState();
    pushCompactNotice(st, "start", COMPACT_START_LINE);
    const opened = st.compact as CompactBlock;
    assert.ok(opened, "the start notice opens a block");
    assert.equal(opened.state, "start");
    assert.equal(opened.text, COMPACT_START_LINE);
    assert.equal(opened.closedAt, undefined, "a running block has no total yet");

    pushCompactNotice(st, COMPACT_STATE_DONE, DONE_TEXT, { summary: SUMMARY, file: FILE });
    const settled = st.compact as CompactBlock;
    assert.equal(settled.id, opened.id, "one compact is one block, never a second row");
    assert.equal(settled.state, "done");
    assert.equal(settled.text, DONE_TEXT, "the server's line, verbatim");
    assert.equal(settled.summary, SUMMARY, "the opened block shows the summary at once");
    assert.equal(settled.file, FILE, "and the folded file behind it");
    assert.ok(settled.closedAt! >= settled.openedAt, "the total runs from the opening notice");
  });

  it("a skipped compact keeps the block, with the server's skip text and no summary", () => {
    const st = blankState();
    pushCompactNotice(st, "start", COMPACT_START_LINE);
    pushCompactNotice(st, COMPACT_STATE_SKIPPED, "Skipped: too little to compact");
    const block = st.compact as CompactBlock;
    assert.equal(block.state, "skipped");
    assert.equal(block.summary, undefined);
    assert.equal(liveCompactOf(block, []), block, "nothing durable exists, so the block stays");
  });

  it("a parked send is a waiting line, never the block", () => {
    const st = blankState();
    pushCompactNotice(st, "start", COMPACT_START_LINE);
    const before = st.compact;
    pushCompactNotice(st, COMPACT_STATE_QUEUED, COMPACT_WAITING_LINE);
    assert.equal(st.compact, before, "the block is untouched by a parked send");
    assert.deepEqual(
      st.waiting.map((w) => w.text),
      [COMPACT_WAITING_LINE],
    );
  });

  it("the durable compress step replaces the live block, and never shows beside it", () => {
    const st = blankState();
    pushCompactNotice(st, "start", COMPACT_START_LINE);
    pushCompactNotice(st, COMPACT_STATE_DONE, DONE_TEXT, { summary: SUMMARY, file: FILE });
    const block = st.compact as CompactBlock;

    assert.equal(
      liveCompactOf(block, [step("some other summary")]),
      block,
      "an older step is not its twin",
    );
    assert.equal(
      liveCompactOf(block, [step(SUMMARY)]),
      null,
      "the store's step carries this summary: the durable row is the block now",
    );

    retireCompactFromRows(st, [step(SUMMARY)]);
    assert.equal(block.landed, true, "seeing the twin latches the live copy dead");
    assert.equal(
      liveCompactOf(block, []),
      null,
      "a window that slides the row out cannot resurrect the live copy",
    );
  });

  it("a failed dispatch settles the block with the failed words", () => {
    const st = blankState();
    pushCompactNotice(st, "start", COMPACT_START_LINE);
    pushCompactNotice(st, COMPACT_STATE_FAILED, COMPACT_FAILED_LINE);
    const block = st.compact as CompactBlock;
    assert.equal(block.state, "failed");
    assert.equal(block.text, COMPACT_FAILED_LINE);
  });
});

describe("a compact reaches the open chat as the step a reload shows", () => {
  const SID = "s-1";
  const NO_STEP_YET = [
    { kind: "user", id: "1", content: "an earlier question", time: "2026-12-11T09:00:00Z" },
    { kind: "message", id: "2", content: "an earlier answer", time: "2026-12-11T09:00:01Z" },
  ];
  // the two rows AppendCompact writes at the tail (harness/store/blocks.go)
  const WITH_STEP = [
    ...NO_STEP_YET,
    {
      kind: "tool_call",
      tool_call: {
        id: "compress-3",
        name: "compress",
        arguments: { from: "1", to: "2", messages: 43, text: DONE_TEXT, file: FILE },
      },
    },
    { kind: "tool_result", tool_call_id: "compress-3", content: SUMMARY, elapsed_ms: 0 },
  ];

  function json(body: unknown, status = 200): Response {
    return new Response(JSON.stringify(body), {
      status,
      headers: { "Content-Type": "application/json" },
    });
  }

  // stubWire answers every route a compact touches; `rows()` is what the store holds now.
  function stubWire(rows: () => unknown[], dispatch: () => Response) {
    const saved = globalThis.fetch;
    globalThis.fetch = (async (input: unknown) => {
      const url = String(input);
      if (url === "/commands/dispatch") return dispatch();
      if (url.endsWith("/transcript"))
        return json({
          session: { id: SID, updated_at: "2026-12-11T09:00:02Z" },
          items: rows(),
          running: false,
        });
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

  it("a done compact lands as the store's compress step, carrying the block's line and file", async () => {
    let compacted = false;
    let canvasReads = 0;
    const restore = stubWire(
      () => (compacted ? WITH_STEP : NO_STEP_YET),
      () => {
        compacted = true; // the server appended the carrier pair before it answered
        return json({
          kind: "command",
          text: DONE_TEXT,
          compact: {
            state: COMPACT_STATE_DONE,
            before: 15691,
            after: 1936,
            folded: 43,
            summary: SUMMARY,
            file: FILE,
          },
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
      assert.equal(
        host.states.get("c1")!.restored.some(isCompressStep),
        false,
        "no step before the compact",
      );

      await host.command("c1", "/compact");

      const st = host.states.get("c1")!;
      const landed = st.restored.find(isCompressStep) as ToolItem;
      assert.ok(landed, "the compress step is in the open chat's rows, with no reload");
      assert.equal(landed.status, "done", "the call has its result, so it reads done");
      assert.equal(landed.result, SUMMARY, "the step carries the server's summary verbatim");
      assert.equal(landed.text, DONE_TEXT, "and the done line, so a reload shows the same block");
      assert.equal(landed.file, FILE, "and the folded file the block names when opened");
      assert.equal(canvasReads, 1, "the canvas panel rows were re-read too");

      // the row is the block from here on: the pane draws the store's step in its place and
      // the live instance is latched dead - never two blocks for one compact.
      const block = st.compact as CompactBlock;
      assert.equal(block.summary, SUMMARY);
      assert.equal(
        liveCompactOf(block, st.restored as readonly TranscriptItem[]),
        null,
        "the pure rule knows the store's row is this compact's twin",
      );
      assert.equal(block.landed, true, "the handover is latched for good");
      assert.equal(
        st.statusLine,
        "",
        "the block does not leave an empty status in place of the line",
      );
    } finally {
      restore();
    }
  });

  it("a turn after the compact leaves the block in order, exactly once", async () => {
    const LATER = [
      ...WITH_STEP,
      { kind: "user", id: "4", content: "a later question", time: "2026-12-11T09:01:00Z" },
      { kind: "message", id: "5", content: "a later answer", time: "2026-12-11T09:01:01Z" },
    ];
    const restore = stubWire(
      () => LATER,
      () =>
        json({
          kind: "command",
          text: DONE_TEXT,
          compact: {
            state: COMPACT_STATE_DONE,
            before: 15691,
            after: 1936,
            folded: 43,
            summary: SUMMARY,
            file: FILE,
          },
        }),
    );
    try {
      const host = createChatHost(hostDeps());
      host.ensureState("c1", SID);
      await host.load("c1", SID);
      await host.command("c1", "/compact");

      const st = host.states.get("c1")!;
      assert.equal(st.restored.filter(isCompressStep).length, 1, "the block is one row");
      const at = st.restored.findIndex((it) => isCompressStep(it));
      assert.ok(
        at >= 0 && at < st.restored.length - 2,
        "the block sits before the turn that followed it, not at the tail",
      );
      assert.equal(
        liveCompactOf(st.compact, st.restored as readonly TranscriptItem[]),
        null,
        "the tail carries no second copy of the block",
      );
      assert.equal(st.compact?.landed, true, "the handover is latched");
    } finally {
      restore();
    }
  });

  it("a skipped compact keeps its block and appends no step", async () => {
    let canvasReads = 0;
    const restore = stubWire(
      () => NO_STEP_YET,
      () =>
        json({
          kind: "command",
          text: "Skipped: too little to compact",
          compact: { state: COMPACT_STATE_SKIPPED },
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
      assert.equal(st.compact?.state, COMPACT_STATE_SKIPPED);
      assert.equal(st.compact?.text, "Skipped: too little to compact");
      assert.equal(st.restored.some(isCompressStep), false, "a skip writes no step");
      assert.equal(canvasReads, 0, "nothing was appended, so nothing is re-read");
    } finally {
      restore();
    }
  });

  it("a failed compact settles the block, both from the server and from a dead dispatch", async () => {
    const failedText = "Compacting failed: the model did not answer";
    const restore = stubWire(
      () => NO_STEP_YET,
      () => json({ kind: "command", text: failedText, compact: { state: COMPACT_STATE_FAILED } }),
    );
    try {
      const host = createChatHost(hostDeps());
      host.ensureState("c1", SID);
      await host.load("c1", SID);
      await host.command("c1", "/compact");

      const st = host.states.get("c1")!;
      assert.equal(st.compact?.state, COMPACT_STATE_FAILED);
      assert.equal(st.compact?.text, failedText);
      assert.equal(st.restored.some(isCompressStep), false, "a failure writes no step");
    } finally {
      restore();
    }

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
      assert.equal(st.compact?.state, COMPACT_STATE_FAILED);
      assert.equal(st.compact?.text, COMPACT_FAILED_LINE);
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
