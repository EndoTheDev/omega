// omega webui: THE READING AND CODE SIZES RESOLVE THROUGH THE TOKENS.
// The chat body, the viewer's rendered markdown and the git pane's prose read
// --ui-font-size; scripts, logs and diffs read --code-font-size. This suite
// resolves each body rule through the :root var() chain (a real resolution, not
// a class-name pin) and fails naming the file and line when a literal returns.
// The browser receipt (computed style on a live lane) rides the card, not this
// node suite: it has no DOM.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import { TOKENS } from "../app/composables/tokens.ts";

const here = dirname(fileURLToPath(import.meta.url));
const webui = join(here, "..");
const read = (...parts: string[]): string => readFileSync(join(...parts), "utf8");

const stripComments = (src: string): string =>
  src
    .replace(/<!--[\s\S]*?-->/g, "")
    .replace(/\/\*[\s\S]*?\*\//g, "")
    .replace(/(^|[^:])\/\/[^\n]*/g, "$1");

/** the brace-matched body of the first block whose selector matches `opener` */
function blockBody(src: string, opener: RegExp): string {
  const m = opener.exec(src);
  if (!m) throw new Error(`the block ${opener} exists`);
  const open = src.indexOf("{", m.index);
  let depth = 0;
  for (let i = open; i < src.length; i += 1) {
    if (src[i] === "{") depth += 1;
    else if (src[i] === "}") {
      depth -= 1;
      if (depth === 0) return src.slice(open + 1, i);
    }
  }
  throw new Error(`unterminated block ${opener}`);
}

/** a rule's declarations, keyed by property */
function declarations(block: string): Map<string, string> {
  const out = new Map<string, string>();
  for (const part of stripComments(block).split(";")) {
    const m = part.match(/^\s*([a-z-]+)\s*:\s*(.+?)\s*$/);
    if (m) out.set(m[1]!, m[2]!);
  }
  return out;
}

/** `--name: value` declarations of a CSS block, keyed without the dashes */
function cssTokens(block: string): Map<string, string> {
  const out = new Map<string, string>();
  for (const part of stripComments(block).split(";")) {
    const m = part.match(/^\s*--([a-z0-9-]+)\s*:\s*(.+?)\s*$/);
    if (m) out.set(m[1]!, m[2]!);
  }
  return out;
}

const escape = (s: string): string => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

/** the raw index where `selector {` opens its block (a selector that heads a
 *  combined list - `.a, .b {` - matches too; the block is shared) */
function ruleIndex(raw: string, selector: string): number {
  const re = new RegExp(`(^|\\n)\\s*${escape(selector)}\\s*(?:,|\\{)`);
  const m = re.exec(raw);
  if (!m) throw new Error(`${selector} has a rule block`);
  return m.index + m[1]!.length;
}

/** `file:line` for a substring offset, so a failure points at the real line */
function at(raw: string, index: number): string {
  return String(raw.slice(0, index).split("\n").length);
}

const mainCssRaw = read(webui, "app", "assets", "css", "main.css");
const viewerRaw = read(webui, "app", "components", "ViewerTab.vue");
const gitRaw = read(webui, "..", "harness", "files", "ui", "GitPane.vue");

const mainCss = stripComments(mainCssRaw);
const rootValues = cssTokens(blockBody(mainCss, /(^|\n):root\s*\{/));

/** follow a var() chain to the :root literal it lands on */
function resolve(value: string): string | undefined {
  let current = value.trim();
  for (let hops = 0; hops < 8; hops += 1) {
    const m = current.match(/^var\(--([a-z0-9-]+)\)$/);
    if (!m) return current;
    current = rootValues.get(m[1]!) ?? "";
    if (!current) return undefined;
  }
  return undefined;
}

interface Body {
  readonly file: string;
  readonly raw: string;
  readonly selector: string;
  readonly token: "--ui-font-size" | "--code-font-size";
  readonly size: "14px" | "13px";
}

// Every surface the card names: prose reads the reading size, code reads the
// code size. No literal is allowed to survive on any of them.
const BODIES: readonly Body[] = [
  { file: "webui/app/assets/css/main.css", raw: mainCssRaw, selector: "body", token: "--ui-font-size", size: "14px" },
  { file: "webui/app/assets/css/main.css", raw: mainCssRaw, selector: ".bubble .md", token: "--ui-font-size", size: "14px" },
  { file: "webui/app/assets/css/main.css", raw: mainCssRaw, selector: ".composer .composer-input", token: "--ui-font-size", size: "14px" },
  // the markdown grammar's code rule is combined with `.content-viewer .md code`,
  // so one entry pins both the chat's and the viewer's inline/blocks code.
  { file: "webui/app/assets/css/main.css", raw: mainCssRaw, selector: ".bubble .md code", token: "--code-font-size", size: "13px" },
  { file: "webui/app/components/ViewerTab.vue", raw: viewerRaw, selector: ".viewer-body", token: "--code-font-size", size: "13px" },
  { file: "webui/app/components/ViewerTab.vue", raw: viewerRaw, selector: ".viewer-md", token: "--ui-font-size", size: "14px" },
  { file: "harness/files/ui/GitPane.vue", raw: gitRaw, selector: ".git-pane", token: "--ui-font-size", size: "14px" },
  { file: "harness/files/ui/GitPane.vue", raw: gitRaw, selector: ".git-scope", token: "--ui-font-size", size: "14px" },
  { file: "harness/files/ui/GitPane.vue", raw: gitRaw, selector: ".git-note", token: "--ui-font-size", size: "14px" },
  { file: "harness/files/ui/GitPane.vue", raw: gitRaw, selector: ".git-diff-path", token: "--code-font-size", size: "13px" },
  { file: "harness/files/ui/GitPane.vue", raw: gitRaw, selector: ".git-hunk-head", token: "--code-font-size", size: "13px" },
  { file: "harness/files/ui/GitPane.vue", raw: gitRaw, selector: ".git-line", token: "--code-font-size", size: "13px" },
  { file: "harness/files/ui/GitPane.vue", raw: gitRaw, selector: ".git-letter", token: "--code-font-size", size: "13px" },
  { file: "harness/files/ui/GitPane.vue", raw: gitRaw, selector: ".git-path", token: "--code-font-size", size: "13px" },
  { file: "harness/files/ui/GitPane.vue", raw: gitRaw, selector: ".git-orig", token: "--code-font-size", size: "13px" },
] as const;

test("the code size token exists and resolves to 13px", () => {
  assert.equal(TOKENS["code-font-size"].value, "13px");
  assert.equal(resolve("var(--code-font-size)"), "13px");
  assert.equal(resolve("var(--ui-font-size)"), "14px");
});

test("every named body rule points at its size token, never a literal", () => {
  for (const body of BODIES) {
    const index = ruleIndex(body.raw, body.selector);
    const block = body.raw.slice(index, index + 4000);
    const bodyText = blockBody(block, /^/);
    const decl = declarations(bodyText).get("font-size") ?? "";
    const where = `${body.file}:${at(body.raw, index)}`;
    assert.ok(decl, `${where}: ${body.selector} declares font-size`);
    assert.equal(
      decl,
      `var(${body.token})`,
      `${where}: ${body.selector} reads ${body.token}, not a literal`,
    );
    assert.equal(
      resolve(decl),
      body.size,
      `${where}: ${body.selector} resolves through the :root chain to ${body.size}`,
    );
  }
});

test("the three body literals are gone: 15px, 11px and the git pane's own size", () => {
  const bodyRule = stripComments(mainCssRaw);
  const chat = declarations(blockBody(bodyRule, /(^|\n)body\s*\{/)).get("font-size");
  assert.equal(chat, "var(--ui-font-size)", "the chat body moves 15 -> the reading token");
  assert.doesNotMatch(
    stripComments(viewerRaw),
    /\.viewer-body\s*\{[^}]*font-size:\s*11px/,
    "webui/app/components/ViewerTab.vue: the 11px script body literal is gone",
  );
  // the git pane declared no size of its own before; its body now declares the
  // reading token and no 15px literal returns anywhere in the pane.
  assert.doesNotMatch(gitRaw, /font-size:\s*15px/, "harness/files/ui/GitPane.vue: no 15px literal");
});

test("mono body surfaces read the code size; prose surfaces keep the reading size", () => {
  for (const body of BODIES) {
    const index = ruleIndex(body.raw, body.selector);
    const block = blockBody(body.raw.slice(index), /^/);
    const decl = declarations(block);
    const family = decl.get("font-family");
    if (family === "var(--mono)") {
      assert.equal(
        decl.get("font-size"),
        "var(--code-font-size)",
        `${body.file}:${at(body.raw, index)}: ${body.selector} is mono, so it reads the code size`,
      );
    }
  }
});
