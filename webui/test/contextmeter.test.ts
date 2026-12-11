// The context meter reads the ACTIVE branch's latest completed run - the run's own
// provider-reported prompt + completion - never the session lifetime sum. The lifetime
// sum stays as the bar's "tokens spent" figure and keeps adding across runs, /retry
// siblings included.
//
// Run: node --test test/contextmeter.test.ts
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

import { meterTokens } from "../app/composables/tokenstat.ts";
import { contextPercent } from "../app/components/shell/statusStats.ts";
import {
  persistedTelemetry,
  rowMeta,
  type Session,
} from "../app/composables/omega.ts";

const root = fileURLToPath(new URL("..", import.meta.url));
const src = (p: string) => readFileSync(join(root, p), "utf8");

// The live case: one user turn retried five times. The ledger read 35208 prompt + 470
// completion; the wire of the conversation is about 7k tokens, and the active sibling's
// own run reported 7041+470.
const LEDGER = { prompt: 35208, completion: 470 };
const ONE_RUN = 7041 + 470;

const row = (extra: Partial<Session> = {}): Session => ({
  id: "s1",
  created_at: "2026-12-09T00:00:00Z",
  updated_at: "2026-12-09T00:00:00Z",
  prompt_tokens: LEDGER.prompt,
  completion_tokens: LEDGER.completion,
  ...extra,
});

describe("the meter's numerator", () => {
  it("is the latest run's reported usage, never the lifetime sum", () => {
    assert.equal(meterTokens(ONE_RUN, 6900), ONE_RUN, "the report outranks the estimate");
    assert.notEqual(
      meterTokens(ONE_RUN, 6900),
      LEDGER.prompt + LEDGER.completion,
      "the five-run sum is not the meter's number",
    );
  });

  it("falls back to the wire estimate only when no run on the path carries a report", () => {
    assert.equal(meterTokens(0, 6900), 6900, "an un-stamped path answers with the estimate");
    assert.equal(meterTokens(0, 0), 0, "nothing measured is zero, never a guess");
    assert.equal(meterTokens(Number.NaN, 6900), 6900);
  });
});

describe("the bar's percent", () => {
  const WINDOW = 32768;

  it("fills from the latest run, not from the ledger", () => {
    assert.equal(contextPercent(meterTokens(ONE_RUN, 6900), WINDOW), 23);
    assert.equal(
      contextPercent(LEDGER.prompt + LEDGER.completion, WINDOW),
      100,
      "the old numerator pinned the meter at the track",
    );
  });

  it("maps each run's report to its own percent of the window", () => {
    // the endpoint feeds the meter one branch's report at a time: the newest
    // sibling 2200, the selected first sibling 1100 - two different runs, two
    // different fills. (The switch itself is pinned by the Go test.)
    assert.equal(contextPercent(meterTokens(2200, 0), WINDOW), 7);
    assert.equal(contextPercent(meterTokens(1100, 0), WINDOW), 3);
    assert.notEqual(contextPercent(meterTokens(2200, 0), WINDOW), contextPercent(meterTokens(1100, 0), WINDOW));
  });

  it("no window, no meter", () => {
    assert.equal(contextPercent(meterTokens(ONE_RUN, 0), 0), null);
  });
});

describe("one number for the row, the bar and the endpoint", () => {
  it("the session list row shows the active branch's latest run", () => {
    const meta = rowMeta(row({ last_run: { prompt_tokens: 7041, completion_tokens: 470 } }));
    assert.match(meta, /7\.5k tok/, "the row reads the run, not the ledger");
    assert.doesNotMatch(meta, /35\.6k tok/, "the five-run sum never reaches the row");
  });

  it("a row whose runs predate the stamp keeps the lifetime figure it always showed", () => {
    assert.match(rowMeta(row()), /35\.6k tok/);
  });

  it("the spent figure is still the lifetime sum and still adds across runs", () => {
    const t = persistedTelemetry(row());
    assert.equal(t.tokens, LEDGER.prompt + LEDGER.completion, "the cost ledger is not reset");
    // a second run adds onto it; it never becomes one run's usage
    const after = persistedTelemetry(
      row({ prompt_tokens: LEDGER.prompt + 7041, completion_tokens: LEDGER.completion + 470 }),
    );
    assert.equal(after.tokens, t.tokens + ONE_RUN);
    assert.notEqual(after.tokens, ONE_RUN);
  });
});

describe("the wiring (source pins)", () => {
  const chat = src("app/composables/chat.ts");
  const bar = src("app/components/shell/StatusBar.vue");
  const app = src("app/app.vue");

  it("the bar's piece reads the run's numbers, never the spent figure", () => {
    assert.match(bar, /contextPercent\(meterTokens\(props\.runTokens \?\? 0, props\.contextTokens \?\? 0\)/);
    assert.doesNotMatch(bar, /contextPercent\(props\.tokens/, "the ledger never feeds the piece");
    assert.match(bar, /contextUsed\(props\.runTokens \?\? 0, props\.contextTokens \?\? 0\)/, "the piece's first number is the run's report, or its estimate");
    assert.match(bar, /spent in this chat: \$\{spent\} tokens/, "spent keeps its own line, in the hover");
  });

  it("the host hands the bar both numbers and the call count", () => {
    assert.match(app, /:run-tokens="runTokens"/);
    assert.match(app, /:context-tokens="contextTokens"/);
    assert.match(app, /:calls="runCalls"/);
    assert.match(app, /focusedChatState\.value\.runTokens/);
    assert.match(app, /focusedChatState\.value\.runCalls/);
  });

  it("chat.ts refreshes through the ONE endpoint on load and at run end", () => {
    assert.match(chat, /fetchSessionContext\(sid, ""\)/, "the probe asks for the session's own slot");
    const calls = chat.match(/await refreshContext\(st\)/g) ?? [];
    assert.equal(calls.length, 2, "the restore path and the run end both refresh");
    // a variant switch re-loads the tab (force), so the switch lands on the same refresh
    assert.match(chat, /postVariantSelect[\s\S]{0,400}load\(key, st\.sessionId, true\)/);
  });
});
