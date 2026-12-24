// omega webui: the round fold. A finished round with two or more steps ends in one grey
// line ("Worked for <time>, N steps"); a click opens its steps, one line each, in the
// order they ran. A round with one step makes no line: the step stands as one line.
// A question waiting for the operator never folds; the fold pin is remembered per chat.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import {
  ROUND_FOLD_KEY,
  firstSentence,
  foldRounds,
  isRoundFold,
  isRoundStep,
  readRoundFolds,
  rememberRoundFold,
  roundFoldLine,
  roundFoldRemembered,
  roundFoldStorageKey,
  roundKey,
  roundStepOf,
  type FoldStorage,
  type RoundFoldEntry,
  type RoundEntry,
  type RoundStep,
} from "../app/composables/roundFold.ts";
import {
  normalizeChatPayload,
  renderTranscriptItems,
  type ChatPayloadWire,
  type TranscriptItem,
  type TranscriptWireItem,
  type VerdictItem,
} from "../app/composables/omega.ts";
import { createCanvasTranscript } from "../app/composables/chat.ts";
import { isToolRun } from "../app/composables/toolGroup.ts";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..", "app");
const src = (p: string) => readFileSync(join(root, p), "utf8");

// the store's created_at shape (RFC 3339, UTC, nanoseconds)
const T0 = "2026-11-15T09:00:00.000000000Z";
const at = (ms: number) => new Date(Date.parse(T0) + ms).toISOString();

// one finished round: a thought, a command with its intent line, a file read, the answer.
function finishedTurn(): TranscriptWireItem[] {
  return [
    { kind: "user", id: "u1", content: "check the build", time: T0 },
    { kind: "thinking", content: "he wants the build checked first.", thinking_ms: 12_000 },
    {
      kind: "tool_call",
      tool_call: {
        id: "c1",
        name: "shell.run",
        arguments: { command: "npm run build", intent: "Build the webui bundle" },
      },
    },
    { kind: "tool_result", tool_call_id: "c1", content: "green", elapsed_ms: 40_000 },
    {
      kind: "tool_call",
      tool_call: { id: "c2", name: "files.read", arguments: { path: "webui/test/roundfold.test.ts" } },
    },
    { kind: "tool_result", tool_call_id: "c2", content: "file body", elapsed_ms: 10_000 },
    { kind: "message", id: "a1", content: "It builds.", time: at(167_000), response_ms: 900 },
  ];
}

function roundOf(entries: RoundEntry[]): RoundFoldEntry {
  const found = entries.find(isRoundFold);
  if (!found) throw new Error("the round did not fold into one grey line");
  return found;
}

function stepLines(round: RoundFoldEntry): RoundStep[] {
  return round.steps.map((entry, i) => roundStepOf(entry, i));
}

function memoryStorage(): FoldStorage & { data: Map<string, string> } {
  const data = new Map<string, string>();
  return {
    data,
    getItem: (key: string) => data.get(key) ?? null,
    setItem: (key: string, value: string) => {
      data.set(key, value);
    },
  };
}

const user = (content: string, id?: string, time?: string): TranscriptItem => ({
  kind: "message",
  role: "user",
  content,
  id,
  time,
});
const assistant = (
  content: string,
  opts: { id?: string; time?: string; turnMs?: number; streaming?: boolean; finalMs?: number } = {},
): TranscriptItem => ({ kind: "message", role: "assistant", content, ...opts });
const thinking = (content: string, finalMs?: number): TranscriptItem => ({
  kind: "thinking",
  content,
  finalMs,
});
const tool = (
  name: string,
  opts: Partial<{
    status: string;
    callId: string;
    id: string;
    output: string;
    result: string;
    finalMs: number;
    text: string;
    file: string;
    folded: number;
  }> = {},
): TranscriptItem => ({ kind: "tool", name, status: "done", ...opts });

describe("when the round ends", () => {
  it("folds its steps into one line with the turn's time and the count", () => {
    const entries = foldRounds(renderTranscriptItems(finishedTurn()));
    assert.deepEqual(
      entries.map((e) => (isRoundFold(e) ? "round" : isToolRun(e) ? "group" : e.kind)),
      ["message", "round", "message"],
      "the line stands where the first step stood, above the answer",
    );
    const round = roundOf(entries);
    assert.equal(round.timeMs, 167_000, "the time is the turn total the badge computes");
    assert.equal(round.count, 3, "a thought and two calls are three steps");
    assert.equal(round.key, "round:u1", "the round rides its user row's durable id");
    assert.equal(roundFoldLine(round), "Worked for 2m 47s, 3 steps");
    assert.equal(isToolRun(entries[0]), false);
    assert.ok(!isRoundFold(entries[2]));
    assert.equal((entries[2] as { content?: string }).content, "It builds.");
  });

  it("a round with one step makes no fold: the step stands as one line", () => {
    const items: TranscriptItem[] = [
      user("go", "u1", T0),
      thinking("only a thought.", 2_500),
      assistant("done.", { id: "a1", time: at(4_000), turnMs: 4_000 }),
    ];
    const entries = foldRounds(items);
    assert.equal(entries.some(isRoundFold), false, "no grey line for a single step");
    assert.deepEqual(
      entries.map((e) => (isRoundFold(e) ? "round" : isRoundStep(e) ? "step" : isToolRun(e) ? "group" : e.kind)),
      ["message", "step", "message"],
      "the one step stands between the message and the answer",
    );
    const lone = entries.find(isRoundStep)!;
    assert.equal(lone.key, "round:u1", "the lone step rides its round's key");
    assert.equal(lone.step, items[1], "the one step is the row that ran");
    const line = roundStepOf(lone.step, 0);
    assert.equal(line.kind, "thought");
    assert.equal(line.label, "Thought for 2s");
    assert.equal(line.text, "only a thought.");
    assert.equal((entries[2] as { role?: string }).role, "assistant");
  });

  it("a round with one command makes no fold: the command stands as one line", () => {
    const items: TranscriptItem[] = [
      user("list", "u1", T0),
      tool("shell.run", {
        callId: "c1",
        output: JSON.stringify({ command: "ls", intent: "List the folder" }),
        result: "a b",
      }),
      assistant("done.", { id: "a1", time: at(3_000), turnMs: 3_000 }),
    ];
    const entries = foldRounds(items);
    assert.equal(entries.some(isRoundFold), false);
    const lone = entries.find(isRoundStep)!;
    const line = roundStepOf(lone.step, 0);
    assert.equal(line.label, "Ran");
    assert.equal(line.text, "List the folder");
    assert.equal(entries.some((e) => isToolRun(e)), false, "a lone call is no group");
  });

  it("a round with two steps folds into one line that says '2 steps'", () => {
    const items: TranscriptItem[] = [
      user("go", "u1", T0),
      thinking("only a thought.", 2_500),
      tool("shell.run", { callId: "c1", output: JSON.stringify({ command: "ls" }), result: "out" }),
      assistant("done.", { id: "a1", time: at(4_000), turnMs: 4_000 }),
    ];
    const entries = foldRounds(items);
    const round = roundOf(entries);
    assert.equal(round.count, 2);
    assert.equal(roundFoldLine(round), "Worked for 4s, 2 steps");
    assert.deepEqual(
      entries.map((e) => (isRoundFold(e) ? "round" : isRoundStep(e) ? "step" : isToolRun(e) ? "group" : e.kind)),
      ["message", "round", "message"],
    );
    assert.equal(round.steps.length, 2);
  });

  it("each round totals itself: two ended rounds fold into two lines", () => {
    const items: TranscriptItem[] = [
      user("one", "u1", T0),
      thinking("first.", 1_000),
      tool("shell.run", { callId: "c1", output: JSON.stringify({ command: "ls" }) }),
      assistant("a", { id: "a1", time: at(5_000), turnMs: 5_000 }),
      user("two", "u2", at(20_000)),
      thinking("second.", 1_000),
      tool("shell.run", { callId: "c2", output: JSON.stringify({ command: "pwd" }) }),
      assistant("b", { id: "a2", time: at(32_000), turnMs: 12_000 }),
    ];
    const entries = foldRounds(items);
    const rounds = entries.filter(isRoundFold);
    assert.equal(rounds.length, 2);
    assert.equal(roundFoldLine(rounds[0]!), "Worked for 5s, 2 steps");
    assert.equal(roundFoldLine(rounds[1]!), "Worked for 12s, 2 steps");
    assert.equal(rounds[0]!.key, "round:u1");
    assert.equal(rounds[1]!.key, "round:u2");
    assert.equal(entries.some(isRoundStep), false, "each round has two steps, so both fold");
  });

  it("the write notice after the answer stays outside the fold", () => {
    const items: TranscriptItem[] = [
      user("go", "u1", T0),
      thinking("hm.", 1_000),
      tool("shell.run", { callId: "c1", output: JSON.stringify({ command: "ls" }) }),
      assistant("done.", { id: "a1", time: at(2_000), turnMs: 2_000 }),
      { kind: "files", files: ["notes.md"] },
    ];
    const entries = foldRounds(items);
    assert.deepEqual(
      entries.map(
        (e) => (isRoundFold(e) ? "round" : isToolRun(e) ? "group" : isRoundStep(e) ? "step" : e.kind),
      ),
      ["message", "round", "message", "files"],
    );
  });

  it("a round with no steps folds nothing - there is nothing to fold", () => {
    const items: TranscriptItem[] = [
      user("hi", "u1", T0),
      assistant("hello.", { id: "a1", time: at(1_000), turnMs: 1_000 }),
    ];
    const entries = foldRounds(items);
    assert.deepEqual(
      entries.map((e) => (isRoundFold(e) ? "round" : isRoundStep(e) ? "step" : isToolRun(e) ? "group" : e.kind)),
      ["message", "message"],
    );
    assert.equal(entries.some(isRoundStep), false, "nothing stands between the message and the answer");
  });

  it("a mid-turn prose segment is a step; the LAST assistant message is the answer", () => {
    const items: TranscriptItem[] = [
      user("check", "u1", T0),
      assistant("Let me look at the build. Then I will report.", { id: "m1", time: at(1_000), finalMs: 1_000 }),
      tool("shell.run", { callId: "c1", output: JSON.stringify({ command: "npm run build" }), result: "green" }),
      assistant("It builds.", { id: "a1", time: at(40_000), turnMs: 40_000 }),
    ];
    const entries = foldRounds(items);
    const round = roundOf(entries);
    // the stampTurnTotal pass only stamps the answer - the test's own hand item carries it
    assert.equal(round.count, 2);
    const lines = stepLines(round);
    assert.equal(lines[0]!.kind, "prose");
    assert.equal(lines[0]!.label, "Said");
    assert.equal(lines[0]!.text, "Let me look at the build.");
    assert.equal(lines[0]!.detail, "Let me look at the build. Then I will report.");
    assert.equal(lines[1]!.label, "Ran");
    assert.equal(lines[1]!.text, "shell.run npm run build");
  });
});

describe("while the round is not over", () => {
  it("a live round renders exactly the rows it rendered before", () => {
    const items: TranscriptItem[] = [
      user("go", "u1", T0),
      thinking("thinking now.", undefined),
      tool("shell.run", { callId: "c1", status: "running", output: JSON.stringify({ command: "sleep 5" }) }),
    ];
    const entries = foldRounds(items);
    assert.equal(entries.some(isRoundFold), false, "no line while the answer has not landed");
    assert.deepEqual(
      entries.map((e) => (isToolRun(e) ? "group" : e.kind)),
      ["message", "thinking", "tool"],
    );
  });

  it("a round that ends in a tool call (no answer, no total) stays in flow", () => {
    const items: TranscriptItem[] = [
      user("go", "u1", T0),
      thinking("hmm.", 1_000),
      tool("shell.run", { callId: "c1", output: JSON.stringify({ command: "ls" }), result: "out" }),
    ];
    assert.equal(foldRounds(items).some(isRoundFold), false);
  });

  it("an answer the store has not stamped yet (no turnMs) leaves the round open", () => {
    const items: TranscriptItem[] = [
      user("go", "u1", T0),
      thinking("hmm.", 1_000),
      assistant("done.", { id: "a1" }),
    ];
    assert.equal(foldRounds(items).some(isRoundFold), false);
  });

  it("a step still running (or a pending chip) blocks the fold even beside an answer", () => {
    const running: TranscriptItem[] = [
      user("go", "u1", T0),
      tool("shell.run", { callId: "c1", status: "running" }),
      assistant("stale answer.", { id: "a1", time: at(1000), turnMs: 1000 }),
    ];
    assert.equal(foldRounds(running).some(isRoundFold), false);
    const pending: TranscriptItem[] = [
      user("go", "u1", T0),
      tool("delegate.task", { callId: "c1", status: "pending" }),
      assistant("stale answer.", { id: "a1", time: at(1000), turnMs: 1000 }),
    ];
    assert.equal(foldRounds(pending).some(isRoundFold), false);
  });

  it("a question waiting for the operator never folds", () => {
    const items: TranscriptItem[] = [
      user("delete the build", "u1", T0),
      tool("shell.run", { callId: "c1", output: JSON.stringify({ command: "rm -rf build" }), result: "" }),
      assistant("Done.", { id: "a1", time: at(3000), turnMs: 3000 }),
    ];
    // the approval card bound to the call row
    const bound = foldRounds(items, {
      hasGateCard: (item) => item.kind === "tool" && item.callId === "c1",
    });
    assert.equal(bound.some(isRoundFold), false, "the round with the waiting question stays open");
    assert.equal(
      bound.some((e) => !isRoundFold(e) && !isToolRun(e) && e.kind === "tool" && e.callId === "c1"),
      true,
      "the waiting call's row stays in flow for its card",
    );
    // a pending verdict card in the round is the same question
    const verdict: VerdictItem = {
      kind: "verdict",
      callId: "v1",
      title: "Ship it?",
      options: [],
      multi: false,
      allowText: true,
      status: "pending",
    };
    const asked: TranscriptItem[] = [
      user("ship?", "u1", T0),
      verdict,
      assistant("ok.", { id: "a1", time: at(3000), turnMs: 3000 }),
    ];
    assert.equal(foldRounds(asked).some(isRoundFold), false);
    // once the operator answered it is an ordinary step
    const settled: TranscriptItem[] = [
      user("ship?", "u1", T0),
      { ...verdict, status: "settled", verdictKind: "answer", answerText: "yes" },
      assistant("ok.", { id: "a1", time: at(3000), turnMs: 3000 }),
    ];
    const entries = foldRounds(settled);
    assert.equal(entries.some(isRoundFold), false, "one settled question is no fold");
    const lone = entries.find(isRoundStep)!;
    assert.equal(roundStepOf(lone.step, 0).kind, "question");
  });

  it("a branch anchor on a step keeps its switcher visible: the round does not fold", () => {
    const items: TranscriptItem[] = [
      user("go", "u1", T0),
      thinking("branch head.", 1_000),
      assistant("done.", { id: "a1", time: at(3000), turnMs: 3000 }),
    ];
    const entries = foldRounds(items, {
      hasVariant: (item) => item.kind === "thinking",
    });
    assert.equal(entries.some(isRoundFold), false);
    assert.equal(entries.some((e) => !isRoundFold(e) && !isToolRun(e) && e.kind === "thinking"), true);
  });

  it("hidden thinking blocks are no steps and count for none", () => {
    const items = renderTranscriptItems(finishedTurn());
    const shown = roundOf(foldRounds(items));
    assert.equal(shown.count, 3);
    const hidden = roundOf(foldRounds(items, { showThinking: false }));
    assert.equal(hidden.count, 2, "only the two calls remain");
    const thoughtOnly: TranscriptItem[] = [
      user("go", "u1", T0),
      thinking("only a thought.", 1_000),
      assistant("done.", { id: "a1", time: at(2000), turnMs: 2000 }),
    ];
    const shownOne = foldRounds(thoughtOnly);
    assert.equal(shownOne.some(isRoundFold), false);
    assert.equal(shownOne.some(isRoundStep), true, "one visible thought stands as its own line");
    const hiddenOne = foldRounds(thoughtOnly, { showThinking: false });
    assert.equal(hiddenOne.some(isRoundFold), false);
    assert.equal(hiddenOne.some(isRoundStep), false, "no step shows nothing between the message and the answer");
  });
});

describe("the steps, opened: one line each, in the order they ran", () => {
  it("a thought reads 'Thought for <time>' and its first sentence; the whole thought on click", () => {
    const content = "First sentence here. Second sentence stays behind the line.";
    const step = roundStepOf(thinking(content, 2_500), 0);
    assert.equal(step.kind, "thought");
    assert.equal(step.label, "Thought for 2s");
    assert.equal(step.text, "First sentence here.");
    assert.equal(step.detail, content, "the click shows the whole thought");
    assert.equal(roundStepOf(thinking("no span."), 0).label, "Thought briefly");
  });

  it("a file read / write / edit names the file; a write adds its line delta", () => {
    const read = roundStepOf(
      tool("files.read", { callId: "r1", output: JSON.stringify({ path: "webui/app/a.ts" }), result: "code" }),
      0,
    );
    assert.equal(read.kind, "file");
    assert.equal(read.label, "Read");
    assert.equal(read.text, "a.ts");

    const edit = roundStepOf(
      tool("files.edit", {
        callId: "e1",
        output: JSON.stringify({
          path: "docs/notes.md",
          old_string: "one\ntwo\n",
          new_string: "one\nnew line\nthree\n",
        }),
        result: "patched",
      }),
      0,
    );
    assert.equal(edit.label, "Edited");
    assert.equal(edit.text, "notes.md");
    assert.equal(edit.removed, 2);
    assert.equal(edit.added, 3);

    const write = roundStepOf(
      tool("files.write", {
        callId: "w1",
        output: JSON.stringify({ path: "out/report.txt", content: "a\nb\n" }),
        result: "wrote 4 bytes",
      }),
      0,
    );
    assert.equal(write.label, "Wrote");
    assert.equal(write.text, "report.txt");
    assert.equal(write.added, 2);
    assert.equal(write.removed, undefined, "a write's removed count is not readable from the call");
  });

  it("a command shows the agent's intent line, else the tool name and its first argument", () => {
    const intended = roundStepOf(
      tool("shell.run", {
        callId: "c1",
        output: JSON.stringify({ command: "npm test", intent: "Run the webui tests" }),
        result: "ok",
        finalMs: 12_000,
      }),
      0,
    );
    assert.equal(intended.kind, "command");
    assert.equal(intended.label, "Ran");
    assert.equal(intended.text, "Run the webui tests");
    assert.equal(intended.elapsed, "12s");
    assert.match(intended.detail, /npm test/);

    const bare = roundStepOf(
      tool("shell.run", { callId: "c2", output: JSON.stringify({ command: "echo one" }) }),
      0,
    );
    assert.equal(bare.text, "shell.run echo one", "fallback: the name of the tool and its first argument");
  });

  it("a failed step shows that in its line and its reason on a click", () => {
    const failed = roundStepOf(
      tool("shell.run", {
        callId: "c1",
        status: "error",
        output: JSON.stringify({ command: "npm run build" }),
        result: "error: exit status 1: cannot find module nuxt",
      }),
      0,
    );
    assert.equal(failed.failed, true);
    assert.match(failed.detail, /error status 1|cannot find module nuxt/, "the reason rides the detail");
    const fileFailed = roundStepOf(
      tool("files.edit", {
        callId: "e1",
        status: "error",
        output: JSON.stringify({ path: "a.ts", old_string: "x", new_string: "y" }),
        result: "old_string not found in a.ts",
      }),
      0,
    );
    assert.equal(fileFailed.failed, true);
    assert.match(fileFailed.detail, /old_string not found/);
  });

  it("commands that ran one after the other stand in one line with the count of the others", () => {
    const items: TranscriptItem[] = [
      user("three", "u1", T0),
      tool("shell.run", { callId: "c1", output: JSON.stringify({ command: "echo one", intent: "Print one" }) }),
      tool("shell.run", { callId: "c2", output: JSON.stringify({ command: "echo two" }) }),
      tool("shell.run", { callId: "c3", output: JSON.stringify({ command: "echo three" }) }),
      assistant("done.", { id: "a1", time: at(9000), turnMs: 9000 }),
    ];
    const round = roundOf(foldRounds(items));
    assert.equal(round.count, 3, "each call is a step");
    assert.equal(round.steps.length, 1, "the three consecutive calls are one step line");
    const step = roundStepOf(round.steps[0]!, 0);
    assert.equal(step.others, 2, "the count of the others");
    assert.equal(step.text, "Print one");
    assert.equal(step.children?.length, 3, "a click shows each call");
    assert.deepEqual(
      step.children?.map((c) => c.text),
      ["Print one", "shell.run echo two", "shell.run echo three"],
    );
    assert.equal(step.children?.[1]!.label, "Ran");
  });

  it("the opened steps follow the order the steps ran", () => {
    const round = roundOf(foldRounds(renderTranscriptItems(finishedTurn())));
    const lines = stepLines(round);
    assert.deepEqual(
      lines.map((l) => l.kind),
      ["thought", "command"],
    );
    assert.equal(lines[1]!.children?.[0]!.kind, "command");
    assert.equal(lines[1]!.children?.[1]!.kind, "file");
  });

  it("a settled question and a compact are steps too", () => {
    const verdict = roundStepOf(
      {
        kind: "verdict",
        callId: "v1",
        title: "Ship the card?",
        body: "the board card waits",
        options: [],
        multi: false,
        allowText: true,
        status: "settled",
        verdictKind: "answer",
        answerText: "yes",
      },
      0,
    );
    assert.equal(verdict.label, "Asked");
    assert.equal(verdict.text, "Ship the card?");
    assert.match(verdict.detail, /yes/);
    const compact = roundStepOf(
      tool("compress", {
        callId: "k1",
        text: "Done: 12 messages folded, 40 kept",
        result: "summary text",
        file: "notes.md",
      }),
      0,
    );
    assert.equal(compact.label, "Compacted");
    assert.equal(compact.text, "Done: 12 messages folded, 40 kept");
  });

  it("firstSentence is one flat sentence, clamped when the text has no stop", () => {
    assert.equal(firstSentence("  hello\n\nworld.  next "), "hello world.");
    assert.equal(firstSentence(""), "");
    assert.equal(firstSentence("x".repeat(300)).length, 180);
    assert.ok(firstSentence("x".repeat(300)).endsWith("…"));
  });
});

describe("the fold state is remembered per chat, across a reload and a restart", () => {
  it("an opened round stays opened and a closed round stays closed", () => {
    const storage = memoryStorage();
    assert.equal(roundFoldStorageKey("s1"), `${ROUND_FOLD_KEY}s1`);
    assert.equal(roundFoldRemembered("s1", "round:u1", storage), false, "a fresh chat is closed");
    rememberRoundFold("s1", "round:u1", true, storage);
    assert.equal(roundFoldRemembered("s1", "round:u1", storage), true, "a reload reads the pin back");
    assert.equal(readRoundFolds("s1", storage).get("round:u1"), true);
    assert.equal(roundFoldRemembered("s2", "round:u1", storage), false, "another chat keeps its own state");
    rememberRoundFold("s1", "round:u1", false, storage);
    assert.equal(roundFoldRemembered("s1", "round:u1", storage), false, "a closed round stays closed");
    // a second pin on the same chat leaves the first alone
    rememberRoundFold("s1", "round:u2", true, storage);
    assert.equal(roundFoldRemembered("s1", "round:u1", storage), false);
    assert.equal(roundFoldRemembered("s1", "round:u2", storage), true);
  });

  it("a tampered store reads as nothing remembered; a blocked store never throws", () => {
    const storage = memoryStorage();
    storage.setItem(roundFoldStorageKey("s1"), "{not json");
    assert.deepEqual([...readRoundFolds("s1", storage)], []);
    assert.equal(roundFoldRemembered("s1", "round:u1", storage), false);
    const blocked: FoldStorage = {
      getItem: () => {
        throw new Error("blocked");
      },
      setItem: () => {
        throw new Error("blocked");
      },
    };
    assert.deepEqual([...readRoundFolds("s1", blocked)], []);
    rememberRoundFold("s1", "round:u1", true, blocked);
    assert.equal(roundFoldRemembered("s1", "round:u1", blocked), false);
  });

  it("the round key's ladder: user row id, answer row id, then the start stamp", () => {
    assert.equal(roundKey({ id: "u1", time: T0 }, { id: "a1" }), "round:u1");
    assert.equal(roundKey({ time: T0 }, { id: "a1" }), "round:a1");
    assert.equal(roundKey({ time: T0 }, {}), `round:t:${T0}`);
    assert.equal(roundKey({}, {}), undefined);
  });

  it("a round whose step count changes shows the state that fits it and keeps its pin", () => {
    const storage = memoryStorage();
    const items: TranscriptItem[] = [
      user("go", "u1", T0),
      thinking("only a thought.", 1_000),
      tool("shell.run", { callId: "c1", output: JSON.stringify({ command: "ls" }), result: "out" }),
      assistant("done.", { id: "a1", time: at(4_000), turnMs: 4_000 }),
    ];
    const folded = roundOf(foldRounds(items));
    assert.equal(folded.key, "round:u1");
    rememberRoundFold("s1", folded.key!, true, storage);
    // the thought hidden leaves one step: no fold, the command stands as one line
    const loneEntries = foldRounds(items, { showThinking: false });
    assert.equal(loneEntries.some(isRoundFold), false, "one step makes no fold");
    const lone = loneEntries.find(isRoundStep)!;
    assert.equal(lone.key, "round:u1", "the round keeps its key");
    assert.equal(roundStepOf(lone.step, 0).label, "Ran");
    assert.equal(
      roundFoldRemembered("s1", "round:u1", storage),
      true,
      "the round's pin is kept for the fold it becomes again",
    );
    // the thought back: two steps fold again and open by the remembered pin
    const grown = roundOf(foldRounds(items));
    assert.equal(grown.key, "round:u1");
    assert.equal(
      roundFoldRemembered("s1", grown.key!, storage),
      true,
      "a grown round opens by its remembered state",
    );
    // no step at all: nothing stands between the message and the answer, and no pin is read
    const bare: TranscriptItem[] = [
      user("hi", "u2", T0),
      assistant("hello.", { id: "a2", time: at(1_000), turnMs: 1_000 }),
    ];
    assert.deepEqual(
      foldRounds(bare).map((e) =>
        isRoundFold(e) ? "round" : isRoundStep(e) ? "step" : isToolRun(e) ? "group" : e.kind,
      ),
      ["message", "message"],
    );
    assert.equal(roundFoldRemembered("s1", "round:u2", storage), false, "a round with no fold reads no pin");
  });
});

describe("a restored round and a live-ended round render the same shape", () => {
  const payload: ChatPayloadWire = {
    session: "s1",
    running: false,
    rows: [
      {
        id: "u1",
        role: "user",
        status: "complete",
        time: T0,
        blocks: [{ type: "text", content: "check the build" }],
      },
      {
        role: "assistant",
        status: "complete",
        blocks: [
          { type: "thinking", content: "he wants the build checked first.", thinking_ms: 12_000 },
        ],
      },
      {
        role: "assistant",
        status: "complete",
        blocks: [
          {
            type: "tool_call",
            tool_call: {
              id: "c1",
              name: "shell.run",
              arguments: { command: "npm run build", intent: "Build the webui bundle" },
            },
          },
        ],
      },
      {
        role: "tool",
        status: "complete",
        blocks: [{ type: "tool_result", tool_call_id: "c1", content: "green", elapsed_ms: 40_000 }],
      },
      {
        role: "assistant",
        status: "complete",
        blocks: [
          {
            type: "tool_call",
            tool_call: { id: "c2", name: "files.read", arguments: { path: "webui/test/roundfold.test.ts" } },
          },
        ],
      },
      {
        role: "tool",
        status: "complete",
        blocks: [{ type: "tool_result", tool_call_id: "c2", content: "file body", elapsed_ms: 10_000 }],
      },
      {
        id: "a1",
        role: "assistant",
        status: "complete",
        time: at(167_000),
        blocks: [{ type: "text", content: "It builds.", response_ms: 900 }],
      },
    ],
  };

  it("the canvas paint folds the same line and the same steps as the restore", () => {
    const live = foldRounds(createCanvasTranscript().apply(normalizeChatPayload(payload)!));
    const restored = foldRounds(renderTranscriptItems(finishedTurn()));
    const liveRound = roundOf(live);
    const restoredRound = roundOf(restored);
    assert.equal(roundFoldLine(liveRound), roundFoldLine(restoredRound));
    assert.equal(roundFoldLine(restoredRound), "Worked for 2m 47s, 3 steps");
    assert.equal(liveRound.count, restoredRound.count);
    assert.deepEqual(
      stepLines(liveRound).map((s) => [s.kind, s.label, s.text]),
      stepLines(restoredRound).map((s) => [s.kind, s.label, s.text]),
    );
    assert.deepEqual(
      stepLines(restoredRound).map((s) => s.text),
      ["he wants the build checked first.", "Build the webui bundle"],
    );
    assert.equal(isRoundFold(live[1]), true, "the line stands between the user row and the answer");
    assert.equal(isRoundFold(restored[1]), true);
  });
});

describe("the wiring: the line and its steps in the pane", () => {
  it("ChatTab folds at both render sites and feeds the one derivation", () => {
    const tab = src("components/ChatTab.vue");
    assert.match(tab, /import \{ foldRounds, isRoundFold, isRoundStep, type RoundEntry \} from "\.\.\/composables\/roundFold"/);
    assert.match(tab, /foldRounds\(transcriptItems\.value, roundOptions\(\)\)/);
    assert.match(tab, /foldRounds\(block, roundOptions\(\)\)/);
    assert.doesNotMatch(tab, /foldRounds\(liveRun\.value\.body/);
    assert.match(tab, /showThinking: props\.showThinking/);
    assert.match(tab, /hasGateCard: \(item: TranscriptItem\) => gateCardForItem\(item\) !== null/);
    assert.match(tab, /hasVariant: \(item: TranscriptItem\) => variantOfItem\(item\) !== null/);
    assert.equal(tab.match(/<RoundFold(?![\\w-])/g)?.length, 2, "one line render per site");
    assert.equal(
      tab.match(/v-else-if="isRoundFold\(entry\) \|\| isRoundStep\(entry\)"/g)?.length,
      2,
      "both sites render the fold and the lone step",
    );
    assert.match(tab, /return isToolRun\(first\) \? itemKey\(first\.items\[0\]!\) : itemKey\(first\)/);
  });

  it("RoundFold is a details line: a click opens the steps, the pin is store-backed", () => {
    const fold = src("components/chat/RoundFold.vue");
    // the fold is a details element and a lone step a plain div: one markup block
    assert.match(fold, /<component\s+:is="folded \? 'details' : 'div'"/);
    assert.match(fold, /ref="el"/);
    assert.match(fold, /<summary\s+v-if="folded"\s+@click="onSummaryClick">/);
    assert.match(fold, /:class="\{ lone: !folded \}"/);
    assert.match(fold, /@click="onSummaryClick"/);
    assert.match(fold, /rememberRoundFold\(props\.sessionId \?\? "", props\.entry\.key \?\? "", open\)/);
    assert.match(fold, /readRoundFolds\(session\)/);
    assert.match(fold, /onMounted\(applyRemembered\)/);
    assert.match(fold, /if \(el\.value && folded\.value\) el\.value\.open = rememberedOpen\(\)/);
    assert.match(fold, /const open = !el\.value\.open/);
    // the watch source is a primitive, so a same-key entry swap (every transcript
    // recompute hands a fresh object) does not re-apply the stored pin over a click
    assert.match(fold, /watch\(\s*\(\) => `\$\{props\.entry\.key \?\? ""\}\|\$\{props\.sessionId \?\? ""\}`,/);
    assert.doesNotMatch(fold, /\(\) => \[props\.entry\.key, props\.sessionId\]/);
    // a round that grew past one step mounts a fresh fold: the pin applies by the flip
    assert.match(fold, /watch\(folded, \(\) => void nextTick\(applyRemembered\)\)/);
    assert.match(fold, /isRoundFold\(props\.entry\) \? props\.entry\.steps : \[props\.entry\.step\]/);
    assert.match(fold, /v-for="step in steps"/);
    assert.match(fold, /roundStepOf\(step, i\)/);
    assert.match(fold, /roundFoldLine\(props\.entry\)/);
    assert.match(fold, /step\.children \? 'roundstep-group kind-' \+ step\.kind : 'kind-' \+ step\.kind/);
    assert.match(fold, /class="roundstep roundstep-child"/);
    assert.match(fold, /\+\s*\{\{\s*step\.others\s*\}\} commands/);
    assert.match(fold, /class="roundstep-failed">failed</);
    // the line's width laws ride the tool rows': 70% flat, full stacked, 88% mobile
    assert.match(fold, /\.roundfold \{\s*max-width: 70%/);
    assert.match(fold, /\.messages\.stacked \.roundfold \{\s*max-width: 100%/);
    assert.match(fold, /@media \(max-width: 768px\) \{\s*\.roundfold \{\s*max-width: 88%/);
    // tokens only: no literal colors in the step face
    assert.doesNotMatch(fold, /#[0-9a-fA-F]{3,8}\b/);
  });
});
