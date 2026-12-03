// omega webui: the composer's URL pill.
// A pasted lone URL is a draft TOKEN now, not an attach: it renders as a chip, sends as
// the text it always was, and offers attach-as-image as an explicit verb on the chip.
import { describe, it } from "node:test";
import assert from "node:assert/strict";

import {
  chipFor,
  deleteTokenAt,
  editorNodes,
  scanRefTokens,
  tokenBeforeCaret,
} from "../app/composables/pills.ts";

const CHIP = { inlineSkills: true, urls: true } as const;

// the token law -------------------------------------------------

describe("url tokens", () => {
  it("a lone pasted URL is one url token", () => {
    assert.deepEqual(scanRefTokens("https://example.com/a?b=c", CHIP), [
      {
        kind: "url",
        token: "https://example.com/a?b=c",
        label: "https://example.com/a?b=c",
        name: "https://example.com/a?b=c",
        start: 0,
      },
    ]);
  });

  it("the transcript scan keeps an address as prose - no chip outside the draft", () => {
    assert.deepEqual(scanRefTokens("https://example.com/a", { inlineSkills: true }), []);
    assert.deepEqual(scanRefTokens("https://example.com/a"), []);
  });

  it("a URL after the caret's word boundary chips too", () => {
    const text = "look at https://example.com/x now";
    const tokens = scanRefTokens(text, CHIP);
    assert.equal(tokens.length, 1);
    assert.equal(tokens[0]!.start, text.indexOf("https"));
    assert.equal(tokens[0]!.token, "https://example.com/x");
  });

  it("a scheme with no host is not a token", () => {
    assert.deepEqual(scanRefTokens("https://", CHIP), []);
    assert.deepEqual(scanRefTokens("https:///x", CHIP), []);
    assert.deepEqual(scanRefTokens("ftp://example.com", CHIP), []);
  });

  it("sentence punctuation stays out of the address, a balanced paren stays in", () => {
    assert.deepEqual(scanRefTokens("see https://example.com/a.", CHIP)[0]?.token, "https://example.com/a");
    assert.deepEqual(scanRefTokens("(https://example.com/a)", CHIP)[0]?.token, "https://example.com/a");
    assert.deepEqual(
      scanRefTokens("https://en.wikipedia.org/wiki/A_(b)", CHIP)[0]?.token,
      "https://en.wikipedia.org/wiki/A_(b)",
    );
  });
});

// the editor plan: a chip is a view of the span, never a copy - so the send payload is
// the draft byte-for-byte, exactly what typing the URL produced.

describe("url chip in the draft", () => {
  const draft = "https://example.com/a";
  const at = (caret: number, extra: Partial<{ paletteOpen: boolean }> = {}) => ({
    caret,
    paletteOpen: extra.paletteOpen ?? false,
    forced: new Set<string>(),
    dissolved: new Set<string>(),
  });

  it("chips once the caret leaves the span, raw while the caret is inside it", () => {
    const pieces = editorNodes(draft, at(draft.length), () => true, CHIP);
    assert.deepEqual(
      pieces.map((p) => (p.type === "chip" ? "CHIP:" + p.token.token : p.text)),
      ["CHIP:" + draft],
    );
    assert.equal(editorNodes(draft, at(4), () => true, CHIP)[0]!.type, "text");
    assert.equal(
      editorNodes(draft, at(draft.length, { paletteOpen: true }), () => true, CHIP)[0]!.type,
      "text",
      "an open palette at the span's end keeps the raw text",
    );
  });

  it("the plan reads back as the draft - the wire payload equals typing the URL", () => {
    const text = "read https://example.com/a please";
    for (const caret of [0, 5, 10, text.length]) {
      const plan = editorNodes(text, at(caret), () => true, CHIP);
      assert.equal(
        plan.map((p) => (p.type === "chip" ? p.token.token : p.text)).join(""),
        text,
        `caret ${caret}: the chip plan must re-serialise to the draft`,
      );
    }
    const chips = editorNodes(text, at(text.length), () => true, CHIP).filter(
      (p) => p.type === "chip",
    );
    assert.equal(chips.length, 1, "one URL, one chip");
  });

  it("a chip the rule accepts is the token the Backspace law dissolves", () => {
    const text = "ping https://example.com/a";
    const tok = tokenBeforeCaret(text, text.length, CHIP);
    assert.ok(tok);
    assert.equal(tok.kind, "url");
    assert.ok(chipFor(tok, at(text.length)), "the caret at the span's end sits on a chip");
    assert.deepEqual(deleteTokenAt(text, tok), { draft: "ping ", caret: 5 });
  });

  it("no url chip without the scan option, even under the same chip rule", () => {
    const text = "https://example.com/a";
    assert.deepEqual(editorNodes(text, at(text.length), () => true, { inlineSkills: true }), [
      { type: "text", text },
    ]);
  });
});
