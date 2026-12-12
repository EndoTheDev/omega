// omega webui: the composer's arrow-up recall - a terminal-style walk over this chat's
// own sent messages. The guard and the walk are pure (composables/chat.ts); the keydown
// harness pins that the composer routes the arrows through them and claims a key only
// when the walk moved.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";
import {
  RECALL_IDLE,
  recallDirection,
  recallStep,
  sentUserTexts,
} from "../app/composables/chat.ts";

const here = dirname(fileURLToPath(import.meta.url));
const composer = readFileSync(
  join(here, "../app/components/chat/AppComposer.vue"),
  "utf8",
);

// the onKeydown harness -------------------------------------------- AppComposer is an SFC:
// node cannot import it.
function extractOnKeydown(src: string): string {
  const at = src.indexOf("function onKeydown(e: KeyboardEvent)");
  assert.ok(at > -1, "AppComposer carries function onKeydown");
  let depth = 0;
  for (let i = src.indexOf("{", at); i < src.length; i++) {
    if (src[i] === "{") depth++;
    else if (src[i] === "}") {
      depth--;
      if (depth === 0) return src.slice(at, i + 1);
    }
  }
  assert.fail("unbalanced braces around onKeydown");
}

type KE = {
  key: string;
  shiftKey: boolean;
  defaultPrevented: boolean;
  preventDefault(): void;
  stopPropagation(): void;
};

function key(keyName: string): KE {
  const e: KE = {
    key: keyName,
    shiftKey: false,
    defaultPrevented: false,
    preventDefault() {
      e.defaultPrevented = true;
    },
    stopPropagation() {},
  };
  return e;
}

function build(opts: { open?: boolean; recall?: boolean } = {}) {
  const asked: string[] = [];
  const fnSrc = extractOnKeydown(composer).replace(
    /function onKeydown\(e: KeyboardEvent\)/,
    "function onKeydown(e)",
  );
  const factory = new Function(
    "deps",
    `const { paletteOpen, paletteItems, active, clampIndex, acceptActive, closePalette, emit, dissolveBehindCaret, insertAtCaret, recallKey, resetRecall } = deps;
     ${fnSrc}
     return onKeydown;`,
  );
  const onKeydown = factory({
    paletteOpen: { value: opts.open ?? false },
    paletteItems: { value: ["a", "b"] },
    active: { value: 0 },
    clampIndex: (i: number, d: number, len: number) =>
      len === 0 ? 0 : (i + d + len) % len,
    acceptActive: () => {},
    closePalette: () => {},
    emit: () => {},
    dissolveBehindCaret: () => false,
    insertAtCaret: () => {},
    recallKey: (e: KE) => {
      asked.push(e.key);
      return opts.recall ?? false;
    },
    resetRecall: () => {},
  }) as (e: KE) => void;
  return { onKeydown, asked };
}

describe("sentUserTexts: the recall source is this chat's own sent messages", () => {
  it("keeps user messages in order, oldest first", () => {
    const items = [
      { kind: "message", role: "user", content: "first" },
      { kind: "message", role: "assistant", content: "an answer" },
      { kind: "message", role: "user", content: "second" },
      { kind: "message", role: "user", content: "third" },
    ];
    assert.deepEqual(sentUserTexts(items), ["first", "second", "third"]);
  });

  it("drops system rows, non-message rows and empty sends", () => {
    const items = [
      { kind: "message", role: "system", content: "system prompt" },
      { kind: "thinking", content: "chatter" },
      { kind: "tool", content: "call" },
      { kind: "message", role: "user", content: "" },
      { kind: "message", role: "user", content: "kept" },
    ];
    assert.deepEqual(sentUserTexts(items), ["kept"]);
  });

  it("strips the wire's day stamp - the recalled draft is the bubble's text", () => {
    const items = [
      { kind: "message", role: "user", content: "[2026-12-03] the day's first send" },
      { kind: "message", role: "user", content: "later that day" },
      { kind: "message", role: "user", content: "[not a stamp] left alone" },
    ];
    assert.deepEqual(sentUserTexts(items), [
      "the day's first send",
      "later that day",
      "[not a stamp] left alone",
    ]);
  });
});

describe("the caret guard: when an arrow key is the recall's", () => {
  it("the palette owns both arrows whenever it is open", () => {
    assert.equal(recallDirection("ArrowUp", { paletteOpen: true, recalling: true, atStart: true }), 0);
    assert.equal(recallDirection("ArrowDown", { paletteOpen: true, recalling: true, atStart: true }), 0);
  });

  it("Up is claimed at the draft's start and left alone mid-draft", () => {
    assert.equal(
      recallDirection("ArrowUp", { paletteOpen: false, recalling: false, atStart: true }),
      -1,
      "empty draft (or caret at 0): Up recalls",
    );
    assert.equal(
      recallDirection("ArrowUp", { paletteOpen: false, recalling: false, atStart: false }),
      0,
      "a multi-line draft at a non-zero caret keeps its own caret movement",
    );
  });

  it("mid-recall Up keeps walking even though the caret sits at the recalled text's end", () => {
    assert.equal(
      recallDirection("ArrowUp", { paletteOpen: false, recalling: true, atStart: false }),
      -1,
    );
  });

  it("Down is claimed only mid-recall - at idle the line's caret movement wins", () => {
    assert.equal(
      recallDirection("ArrowDown", { paletteOpen: false, recalling: false, atStart: true }),
      0,
    );
    assert.equal(
      recallDirection("ArrowDown", { paletteOpen: false, recalling: true, atStart: false }),
      1,
    );
  });

  it("every other key is never the recall's", () => {
    for (const k of ["Enter", "Backspace", "Tab", "Escape", "ArrowLeft"]) {
      assert.equal(recallDirection(k, { paletteOpen: false, recalling: true, atStart: true }), 0);
    }
  });
});

describe("the walk: Up older, Down newer, past the newest the stash returns", () => {
  const history = ["one", "two", "three"];

  it("Up from idle stashes the typed draft and shows the newest message", () => {
    const first = recallStep(history, RECALL_IDLE, -1, "half-written");
    assert.deepEqual(first, {
      cursor: { step: 1, stash: "half-written" },
      draft: "three",
    });
  });

  it("an empty draft stashes an empty draft", () => {
    const first = recallStep(history, RECALL_IDLE, -1, "");
    assert.equal(first?.draft, "three");
    assert.equal(first?.cursor.stash, "");
  });

  it("keeps walking older and holds at the oldest (claimed, no move)", () => {
    const at1 = recallStep(history, RECALL_IDLE, -1, "draft")!;
    const at2 = recallStep(history, at1.cursor, -1, at1.draft)!;
    assert.equal(at2.draft, "two");
    const at3 = recallStep(history, at2.cursor, -1, at2.draft)!;
    assert.equal(at3.draft, "one");
    const at4 = recallStep(history, at3.cursor, -1, at3.draft)!;
    assert.equal(at4.cursor.step, 3, "the oldest step holds");
    assert.equal(at4.draft, "one");
  });

  it("Down walks newer and past the newest restores the stash, leaving recall", () => {
    let cursor = RECALL_IDLE;
    let draft = "the draft I was typing";
    for (let i = 0; i < history.length; i++) {
      const older = recallStep(history, cursor, -1, draft)!;
      cursor = older.cursor;
      draft = older.draft;
    }
    assert.equal(draft, "one");
    assert.equal(cursor.stash, "the draft I was typing");

    const back2 = recallStep(history, cursor, 1, draft)!;
    assert.equal(back2.draft, "two");
    assert.equal(back2.cursor.stash, "the draft I was typing", "the stash survives the middle of the walk");
    const back3 = recallStep(history, back2.cursor, 1, back2.draft)!;
    assert.equal(back3.draft, "three");
    const back4 = recallStep(history, back3.cursor, 1, back3.draft)!;
    assert.deepEqual(back4, {
      cursor: { step: 0, stash: "the draft I was typing" },
      draft: "the draft I was typing",
    });
  });

  it("nothing moves: Down at idle and any walk over an empty history", () => {
    assert.equal(recallStep(history, RECALL_IDLE, 1, "draft"), null);
    assert.equal(recallStep([], RECALL_IDLE, -1, "draft"), null);
    assert.equal(recallStep([], { step: 1, stash: "x" }, 1, "three"), null);
  });
});

describe("the composer's wiring: the arrow branch asks the recall and claims the key", () => {
  it("a claimed arrow is consumed; an unclaimed one falls through to the caret", () => {
    const claimed = build({ recall: true });
    const up = key("ArrowUp");
    claimed.onKeydown(up);
    assert.deepEqual(claimed.asked, ["ArrowUp"]);
    assert.equal(up.defaultPrevented, true);

    const unclaimed = build({ recall: false });
    const up2 = key("ArrowUp");
    unclaimed.onKeydown(up2);
    assert.deepEqual(unclaimed.asked, ["ArrowUp"]);
    assert.equal(up2.defaultPrevented, false);
  });

  it("the palette block answers first: an open palette never reaches the recall", () => {
    const { onKeydown, asked } = build({ open: true, recall: true });
    const up = key("ArrowUp");
    onKeydown(up);
    assert.deepEqual(asked, [], "the palette block returned before the recall");
    assert.equal(up.defaultPrevented, true, "the palette still claims its arrow");
  });

  it("the branch sits between the palette block and the Backspace law", () => {
    const at = composer.indexOf("recallKey(e)");
    assert.ok(at > -1, "the recall branch exists");
    assert.ok(
      at > composer.indexOf("if (e.key === \"ArrowUp\") {\n        e.preventDefault();\n        active.value = clampIndex"),
      "after the palette block",
    );
    assert.ok(
      at < composer.indexOf('if (e.key === "Backspace"'),
      "before the Backspace dissolve",
    );
  });

  it("the guard reads the LIVE caret, not the cached index", () => {
    const fn = composer.slice(
      composer.indexOf("function atDraftStart"),
      composer.indexOf("function writeRecalled"),
    );
    assert.match(fn, /caretFromDom\(el\)/, "the live selection decides the caret's seat");
    assert.match(fn, /=== 0/, "at the start of the draft");
  });

  it("a recalled message is written as a normal draft with the caret at its end", () => {
    const fn = composer.slice(
      composer.indexOf("function writeRecalled"),
      composer.indexOf("function resetRecall"),
    );
    assert.match(fn, /emit\("update:draft", text\)/, "the recalled text rides the draft channel");
    assert.match(fn, /caretAt\.value = text\.length/);
    assert.match(fn, /placeCaretAt\(el, text\.length\)/, "the caret lands past the message");
  });

  it("typing ends the walk and a send resets it", () => {
    const absorb = composer.slice(
      composer.indexOf("function absorbWrite"),
      composer.indexOf("function insertAtCaret"),
    );
    assert.match(absorb, /resetRecall\(\)/, "typing stashes the edited draft on the next Up");
    const enter = composer.slice(composer.indexOf('if (e.key === "Enter") {'));
    assert.match(enter, /resetRecall\(\);\s*\n\s*emit\("send"\)/, "a send leaves recall");
  });

  it("the parent feeds the composer the chat's own sent messages", () => {
    const chat = readFileSync(join(here, "../app/components/ChatTab.vue"), "utf8");
    assert.match(chat, /sentUserTexts\(transcriptItems\.value\)/);
    assert.match(chat, /:history="recallHistory"/);
  });
});
