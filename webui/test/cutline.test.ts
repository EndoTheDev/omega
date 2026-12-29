// omega webui: the dim line under an answer the repetition guard cut.
//
// The two render paths read the same server field (payload.cut, transcript.cut) and append
// ONE dim row under the answer, above the files notice; the row is absent for a run that
// ended whole, and a later payload without the flag clears it.
// Run: node --test test/ (node >= 23 runs TS natively)
import { test } from "node:test";
import assert from "node:assert/strict";

import { createCanvasTranscript } from "../app/composables/chat.ts";
import { createRestoreTranscript } from "../app/composables/omega.ts";
import type { ChatPayloadWire, ChatRowWire, CutItem, FilesItem } from "../app/composables/omega.ts";

function answerRow(id: string, content: string): ChatRowWire {
  return {
    id,
    role: "assistant",
    status: "complete",
    blocks: [{ type: "text", content }],
  };
}

const payload = (rows: ChatRowWire[], cut?: boolean, files?: string[]): ChatPayloadWire => ({
  session: "s1",
  rows,
  ...(cut ? { cut: true } : {}),
  ...(files ? { files } : {}),
});

test("canvas paint: a cut run appends one cut row under the answer, above the files notice", () => {
  const t = createCanvasTranscript();
  const items = t.apply(payload([answerRow("m1", "the one statement")], true, ["a.ts"]));
  assert.equal(items.length, 3);
  assert.equal((items[items.length - 2] as CutItem).kind, "cut");
  assert.equal((items[items.length - 1] as FilesItem).kind, "files");
});

test("canvas paint: no row for a whole run, and the row leaves when a later payload carries none", () => {
  const t = createCanvasTranscript();
  const rows = [answerRow("m1", "a whole answer")];
  assert.equal(t.apply(payload(rows)).some((it) => it.kind === "cut"), false);

  assert.equal(t.apply(payload(rows, true)).some((it) => it.kind === "cut"), true);

  assert.equal(t.apply(payload(rows)).some((it) => it.kind === "cut"), false);
});

test("canvas paint: a delta repaint keeps the cut row\x27s object (no remount)", () => {
  const t = createCanvasTranscript();
  const first = t.apply(payload([answerRow("m1", "cut")], true));
  const second = t.apply(payload([answerRow("m1", "cut")], true));
  assert.equal(second[second.length - 1], first[first.length - 1]);
});

test("restore: the transcript\x27s cut flag appends the row, and clears with it", () => {
  const t = createRestoreTranscript();
  const wire = [{ kind: "message" as const, id: "m2", content: "the one statement" }];
  const withCut = t.apply(wire, "s1", ["a.ts"], true);
  assert.equal((withCut[withCut.length - 2] as CutItem).kind, "cut");
  assert.equal((withCut[withCut.length - 1] as FilesItem).kind, "files");

  const without = t.apply(wire, "s1", ["a.ts"]);
  assert.equal(without.some((it) => it.kind === "cut"), false);
});
