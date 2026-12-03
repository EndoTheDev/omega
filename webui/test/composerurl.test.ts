// omega webui: the composer's URL pill.
// A pasted lone URL is a draft TOKEN now, not an attach: it renders as a chip, sends as
// the text it always was, and offers attach-as-image as an explicit verb on the chip.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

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

// the composer wiring ------------------------------------------- AppComposer is an SFC:
// node reads it, and the handlers are eval'd against stubs (composer.test.ts's harness
// shape). The paste path must write TEXT and nothing else.

const here = dirname(fileURLToPath(import.meta.url));
const composerSrc = readFileSync(
  join(here, "../app/components/chat/AppComposer.vue"),
  "utf8",
);
const chatTabSrc = readFileSync(join(here, "../app/components/ChatTab.vue"), "utf8");

// extractFn returns a whole function declaration by name (balanced braces). The
// parameter list is walked first: a destructured or typed parameter carries braces that
// would otherwise read as the body's.
function extractFn(src: string, name: string): string {
  const at = src.indexOf(`function ${name}(`);
  assert.ok(at > -1, `carries function ${name}`);
  const paramsAt = src.indexOf("(", at);
  let parens = 0;
  let paramsEnd = -1;
  for (let i = paramsAt; i < src.length; i++) {
    if (src[i] === "(") parens++;
    else if (src[i] === ")") {
      parens--;
      if (parens === 0) {
        paramsEnd = i;
        break;
      }
    }
  }
  assert.ok(paramsEnd > -1, `unbalanced parameters around ${name}`);
  let depth = 0;
  for (let i = src.indexOf("{", paramsEnd); i < src.length; i++) {
    if (src[i] === "{") depth++;
    else if (src[i] === "}") {
      depth--;
      if (depth === 0) return src.slice(at, i + 1);
    }
  }
  return assert.fail(`unbalanced braces around ${name}`);
}

type PasteResult = {
  emitted: Array<{ name: string; args: unknown[] }>;
  inserted: string[];
  handled: unknown[];
  prevented: boolean;
  dissolved: Set<string>;
};

function runPaste(
  text: string,
  opts: { files?: Array<{ name: string; size: number }>; dissolved?: string[] } = {},
): PasteResult {
  const out: PasteResult = {
    emitted: [],
    inserted: [],
    handled: [],
    prevented: false,
    dissolved: new Set(),
  };
  const emit = (name: string, ...args: unknown[]) => out.emitted.push({ name, args });
  const insertAtCaret = (t: string) => out.inserted.push(t);
  const handleFiles = (f: unknown) => out.handled.push(f);
  // the dissolve set is a ref: the handler replaces the whole Set, so read it back after
  const dissolvedRef = { value: new Set(opts.dissolved ?? []) };
  const onPaste = new Function(
    "emit",
    "insertAtCaret",
    "handleFiles",
    "dissolvedChip",
    "scanRefTokens",
    "CHIP_SCAN",
    `${extractFn(composerSrc, "onPaste").replace(
      /function onPaste\(e: ClipboardEvent\)/,
      "function onPaste(e)",
    )}; return onPaste;`,
  )(
    emit,
    insertAtCaret,
    handleFiles,
    dissolvedRef,
    scanRefTokens,
    CHIP,
  ) as (e: unknown) => void;
  const event = {
    defaultPrevented: false,
    preventDefault() {
      event.defaultPrevented = true;
    },
    clipboardData: {
      files: opts.files ?? [],
      getData: () => text,
    },
  };
  onPaste(event);
  out.prevented = event.defaultPrevented;
  out.dissolved = dissolvedRef.value;
  return out;
}

describe("paste: a URL is draft text", () => {
  it("a lone URL lands at the caret as text - no attach, no server fetch", () => {
    const url = "https://example.com/a?b=c";
    const r = runPaste(url);
    assert.deepEqual(r.inserted, [url], "the address is written into the draft");
    assert.deepEqual(
      r.emitted.filter((e) => e.name === "attach-url"),
      [],
      "a paste no longer decides that the URL is an image",
    );
    assert.ok(r.prevented, "the composer writes the text itself");
    assert.equal(
      scanRefTokens(r.inserted[0]!, CHIP)[0]?.kind,
      "url",
      "and the token law turns that text into the chip",
    );
  });

  it("ordinary text keeps the browser's own paste", () => {
    const r = runPaste("two words");
    assert.deepEqual(r.inserted, []);
    assert.equal(r.prevented, false);
  });

  it("a sentence with a URL in it is prose, not a lone address", () => {
    const r = runPaste("look at https://example.com/a");
    assert.deepEqual(r.inserted, []);
    assert.deepEqual(r.emitted, []);
  });

  it("files still win over the text on the clipboard", () => {
    const r = runPaste("https://example.com/a", { files: [{ name: "a.png", size: 10 }] });
    assert.equal(r.handled.length, 1, "the file lane took the paste");
    assert.deepEqual(r.inserted, []);
  });

  it("a re-pasted address chips even after Backspace dissolved it", () => {
    const url = "https://example.com/a";
    const r = runPaste(url, { dissolved: [url] });
    assert.deepEqual(r.dissolved, new Set(), "the paste clears the dissolve for its token");
    assert.deepEqual(r.inserted, [url]);
  });

  it("the dissolve of another token is untouched", () => {
    const r = runPaste("https://example.com/a", { dissolved: ["@notes.md"] });
    assert.deepEqual(r.dissolved, new Set(["@notes.md"]));
  });
});

describe("the chip's verbs", () => {
  const actions = extractFn(composerSrc, "openChipActions");

  it("the row menu carries attach-as-image and remove through the injected service", () => {
    assert.ok(
      composerSrc.includes("inject(CONTEXT_MENU_KEY, null)"),
      "the composer reads the shell's one menu service",
    );
    assert.match(actions, /label: "attach as image"/);
    assert.match(actions, /label: "remove"/);
    assert.ok(
      /id: "url:attach-image"[\s\S]*?emit\("attach-url", t\.token\)/.test(actions),
      "attach-as-image is the old paste behaviour, fired by the row",
    );
    assert.ok(
      /id: "url:remove"[\s\S]*?removeToken\(t\)/.test(actions),
      "remove rides the same drop-a-token door as the x",
    );
  });

  it("only the URL chip grows that menu; a file or skill chip keeps the browser's", () => {
    assert.match(actions, /if \(t\.kind !== "url" \|\| !contextMenu\) return false;/);
    assert.match(
      composerSrc,
      /wrap\.addEventListener\("contextmenu"[\s\S]*?openChipActions\(t, e\)/,
      "the chip element opens the rows at the pointer",
    );
    assert.match(
      composerSrc,
      /onOpen: \(\) => openRef\(t, wrap\)/,
      "the pill's click hands the chip's own element in as the anchor",
    );
    assert.match(
      extractFn(composerSrc, "openRef"),
      /if \(t\.kind === "url"\)[\s\S]*?openChipActions/,
      "a URL ref opens its verbs, never the viewer",
    );
  });

  it("the paste emit is the chip's, not the paste handler's", () => {
    const paste = extractFn(composerSrc, "onPaste");
    assert.ok(!paste.includes("attach-url"), "the paste path carries no attach");
    assert.equal(
      composerSrc.split('emit("attach-url"').length - 1,
      1,
      "exactly one attach-url door survives: the chip's row",
    );
  });
});

describe("send: the URL rides the wire as text", () => {
  it("a URL draft submits the address verbatim, with no image attach", () => {
    const calls: Array<{ name: string; args: unknown[] }> = [];
    const draft = { value: "https://example.com/a" };
    const host = {
      submit: (...args: unknown[]) => calls.push({ name: "submit", args }),
      command: (...args: unknown[]) => calls.push({ name: "command", args }),
      setFork: (...args: unknown[]) => calls.push({ name: "setFork", args }),
    };
    const onSend = new Function(
      "draft",
      "forkAnchor",
      "host",
      "stateKey",
      "modelValue",
      "props",
      "thinkingLevelWire",
      `${extractFn(chatTabSrc, "onSend")}; return onSend;`,
    )(
      draft,
      { value: null },
      host,
      "chat:1",
      { value: "model-a" },
      { thinking: "high" },
      (x: string) => x,
    ) as () => void;
    onSend();
    const submits = calls.filter((c) => c.name === "submit");
    assert.equal(submits.length, 1, "one send, no attach lane");
    assert.equal(
      submits[0]!.args[1],
      "https://example.com/a",
      "the payload is the address exactly as typed",
    );
    assert.equal(draft.value, "", "the draft cleared");
  });
});

