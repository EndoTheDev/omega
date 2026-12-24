// omega webui: THE TOKEN BRIDGE + THE KIT FOUNDATION.
// The bridge (app/composables/tokens.ts) is the one programmatic view of the
// main.css :root set; the kit primitives read it and the api/themes.go allowlist
// says which tokens a user theme may override. These pins hold both ends:
//   - every :root property is registered, with its exact value;
//   - every light-ladder override is registered;
//   - every themeTokenKeys entry is flagged overridable (and nothing else is);
//   - no kit component carries a literal color or an unregistered var(--x);
//   - the kit's .kit-tool paint and TabBand's scoped copy cannot drift, and no
//     bare .band-tool rule exists (it would repaint pre-kit capsule markup);
//   - the new primitives are built on the adopted @ui-sdk foundation.
// The node suite has no DOM, so the component pins are source contracts (the
// same convention as tabband.test.ts / togglepill.test.ts).
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import {
  STRUCTURAL_TOKEN_NAMES,
  THEME_TOKEN_NAMES,
  TOKENS,
  TOKEN_NAMES,
  cssVar,
  isThemeToken,
  tokenValue,
  type TokenSpec,
} from "../app/composables/tokens.ts";

const here = dirname(fileURLToPath(import.meta.url));
const webui = join(here, "..");
const repo = join(webui, "..");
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

/** `--name: value` declarations of a CSS block, in order */
function cssTokens(block: string): Map<string, string> {
  const out = new Map<string, string>();
  for (const part of block.split(";")) {
    const m = part.match(/^\s*--([a-z0-9-]+)\s*:\s*(.+?)\s*$/);
    if (m) out.set(m[1]!, m[2]!);
  }
  return out;
}

/** `prop: value` declarations of one CSS rule */
function declarations(block: string): Map<string, string> {
  const out = new Map<string, string>();
  for (const part of block.split(";")) {
    const m = part.match(/^\s*([a-z-]+)\s*:\s*(.+?)\s*$/);
    if (m) out.set(m[1]!, m[2]!);
  }
  return out;
}

const mainCss = stripComments(read(webui, "app", "assets", "css", "main.css"));
const rootTokens = cssTokens(blockBody(mainCss, /(^|\n):root\s*\{/));

// ---------------------------------------------------------------- the :root set

test("every :root property is registered in the bridge with its exact value", () => {
  assert.ok(rootTokens.size > 0, "the :root block parsed");
  assert.deepEqual(
    [...rootTokens.keys()].sort(),
    [...TOKEN_NAMES].sort(),
    "the bridge and main.css :root name the same set - no orphan token on either side",
  );
  for (const [name, value] of rootTokens) {
    assert.equal(
      TOKENS[name as keyof typeof TOKENS].value,
      value,
      `--${name} matches its registered :root value`,
    );
  }
});

test("every light-ladder override is registered, and only real overrides are", () => {
  const light = cssTokens(
    blockBody(mainCss, /html\[data-theme=['"]light['"]\]\s*\{/),
  );
  assert.ok(light.size > 0, "the light block parsed");
  for (const [name, value] of light) {
    const spec = TOKENS[name as keyof typeof TOKENS] as TokenSpec | undefined;
    if (!spec) assert.fail(`--${name} is a registered token`);
    assert.equal(spec.light, value, `--${name} carries its light value`);
  }
  const declared = TOKEN_NAMES.filter(
    (n) => (TOKENS[n] as TokenSpec).light !== undefined,
  );
  assert.deepEqual(
    [...declared].sort(),
    [...light.keys()].sort(),
    "the bridge's light values are exactly main.css's light overrides",
  );
});

// ------------------------------------------------------- the size tokens

test("--code-font-size is a structural font token with one value on both sides", () => {
  const spec = TOKENS["code-font-size"];
  assert.ok(spec, "--code-font-size is registered in the bridge");
  assert.equal(spec.value, "13px", "the one code size");
  assert.equal(spec.kind, "font", "a size, not a color or a layout knob");
  assert.equal(spec.overridable, false, "a theme never restyles type (DESIGN.md)");
  assert.equal(
    rootTokens.get("code-font-size"),
    spec.value,
    "main.css :root declares the same --code-font-size value",
  );
});

// -------------------------------------------------- the accent's one home

// Brand orange belongs to the token: --accent's own declaration, and a var()
// fallback (which paints only when the token is undefined). Any other literal
// ignores the user's accent.
const BRAND_ORANGE_LITERAL = /rgba?\(\s*232\s*,\s*131\s*,\s*58|#e8833a/gi;

test("main.css hardcodes no brand orange outside the accent's own home", () => {
  const offenders: string[] = [];
  // the raw file, so a failure names the real line
  read(webui, "app", "assets", "css", "main.css")
    .split("\n")
    .forEach((line, index) => {
      if (/^\s*--accent\s*:/.test(line)) return;
      for (const hit of line.matchAll(BRAND_ORANGE_LITERAL)) {
        const before = line.slice(0, hit.index);
        if (/var\(\s*--[a-z0-9-]+\s*,\s*$/.test(before)) continue;
        offenders.push(`main.css:${index + 1}: ${line.trim()}`);
        break;
      }
    });
  assert.deepEqual(
    offenders,
    [],
    "every brand-orange use reads var(--accent) (translucent via color-mix) so a theme's accent reaches it",
  );
});

// ------------------------------------------------------- the theme allowlist

// api/themes.go themeTokenKeys is the user theme's allowlist. The map is the
// authority; the refusal message is a hand-written copy that has drifted
// (it omits warn) - this test reads the MAP, never the message.
const themesGo = read(repo, "api", "themes.go");
const allowlistBlock = blockBody(themesGo, /var themeTokenKeys\s*=\s*map\[string\]bool\s*\{/);
const allowlist = new Set(
  [...allowlistBlock.matchAll(/"([a-z0-9-]+)"\s*:\s*true/g)].map((m) => m[1]!),
);

test("every api/themes.go allowlist entry is flagged overridable", () => {
  assert.ok(allowlist.size > 0, "the allowlist parsed");
  for (const name of allowlist) {
    assert.ok(
      (THEME_TOKEN_NAMES as readonly string[]).includes(name),
      `--${name} is overridable in the bridge (the Go allowlist says a theme may set it)`,
    );
  }
  assert.deepEqual(
    [...THEME_TOKEN_NAMES].sort(),
    [...allowlist].sort(),
    "the bridge's overridable set is exactly the Go allowlist (warn included)",
  );
});

test("structural tokens are exactly the non-allowlisted set", () => {
  assert.deepEqual(
    [...STRUCTURAL_TOKEN_NAMES].sort(),
    TOKEN_NAMES.filter((n) => !allowlist.has(n)).sort(),
    "no structural token is theme-overridable",
  );
  // DESIGN.md: an override recolors (colors + the two layer shadows); radii,
  // fonts and geometry never restyle.
  for (const name of THEME_TOKEN_NAMES) {
    assert.ok(
      ["color", "shadow"].includes(TOKENS[name].kind),
      `--${name} is recolor-only (kind ${TOKENS[name].kind})`,
    );
  }
  for (const name of STRUCTURAL_TOKEN_NAMES) {
    assert.ok(
      ["radius", "font", "layout"].includes(TOKENS[name].kind),
      `--${name} is structural (kind ${TOKENS[name].kind})`,
    );
  }
});

// ------------------------------------------------------------- the bridge API

test("the bridge answers the var() reference, the literal, and the theme check", () => {
  assert.equal(cssVar("z2"), "var(--z2)");
  assert.equal(cssVar("z1-raised"), "var(--z1-raised)");
  assert.equal(tokenValue("accent"), "#E8833A");
  assert.equal(isThemeToken("accent"), true);
  assert.equal(isThemeToken("warn"), true);
  assert.equal(isThemeToken("r-pane"), false);
  assert.equal(isThemeToken("nope"), false);
});

// --------------------------------------------------------------- the kit files

const kitDir = join(webui, "app", "components", "ui");
const kitFiles = readdirSync(kitDir)
  .filter((name) => name.endsWith(".vue"))
  .sort();

test("the kit has the five shipped primitives plus the foundation button", () => {
  for (const name of [
    "KitAutocomplete.vue",
    "KitCheckbox.vue",
    "KitInput.vue",
    "KitNumber.vue",
    "KitSelect.vue",
    "KitTextarea.vue",
    "ContextMenu.vue",
    "Icon.vue",
    "TabBand.vue",
    "TabStrip.vue",
    "TogglePill.vue",
    "BandButton.vue",
    "SplitButton.vue",
    "Tooltip.vue",
    "KitWaterfall.vue",
  ]) {
    assert.ok(kitFiles.includes(name), `${name} lives in the shell-foundation home`);
  }
});

const COLOR_LITERAL = /#[0-9a-fA-F]{3,8}(?![0-9a-zA-Z_-])|\b(?:rgba?|hsla?)\(/;

test("no kit component carries a literal color", () => {
  for (const name of kitFiles) {
    const src = stripComments(read(kitDir, name));
    assert.doesNotMatch(
      src,
      COLOR_LITERAL,
      `${name}: every color resolves to a token`,
    );
  }
});

// The foundation primitives' OWN custom properties, not omega tokens: a primitive hands a
// wrapper its part geometry and marks through them (the waterfall places its rows and
// ticks this way), so a wrapper reads them without registering a theme token.
const KIT_PRIMITIVE_VARS = [
  "waterfall-start",
  "waterfall-size",
  "waterfall-level",
  "waterfall-tick",
  "segmented-control-indicator-left",
  "segmented-control-indicator-right",
  "segmented-control-indicator-top",
  "segmented-control-indicator-bottom",
  "segmented-control-indicator-width",
  "segmented-control-indicator-height",
];

test("every var(--x) a kit component references is a registered token", () => {
  for (const name of kitFiles) {
    const src = stripComments(read(kitDir, name));
    for (const m of src.matchAll(/var\(--([a-z0-9-]+)/g)) {
      assert.ok(
        (TOKEN_NAMES as readonly string[]).includes(m[1]!) || KIT_PRIMITIVE_VARS.includes(m[1]!),
        `${name}: var(--${m[1]}) is registered in the bridge or a kit primitive's own`,
      );
    }
  }
});

test("the script side of a kit component never spells a bare var(--x) string", () => {
  for (const name of kitFiles) {
    const src = stripComments(read(kitDir, name));
    const script = src.match(/<script[\s\S]*?<\/script>/)?.[0] ?? "";
    assert.doesNotMatch(
      script,
      /var\(--/,
      `${name}: programmatic paint reads cssVar(), never a hand-spelled var()`,
    );
  }
});

// ------------------------------------------------------- the band seat's paint

test("the kit's .kit-tool paint and TabBand's scoped copy carry the same look", () => {
  const globalBase = declarations(blockBody(mainCss, /(^|\n)\.kit-tool\s*\{/));
  const tabBand = stripComments(read(kitDir, "TabBand.vue"));
  const bandBase = declarations(
    blockBody(tabBand, /\.tab-band-actions :deep\(\.band-tool\)[^{]*\{/),
  );

  for (const [prop, value] of bandBase) {
    if (prop === "color") continue;
    assert.equal(
      globalBase.get(prop),
      value,
      `main.css .kit-tool keeps TabBand's ${prop} (the pre-kit copy cannot drift)`,
    );
  }
  // the one deliberate extension: the primitive's tone slot.
  assert.equal(globalBase.get("color"), "var(--band-tool-tone, var(--text-dim))");
  assert.equal(bandBase.get("color"), "var(--text-dim)");
});

test("the paint is kit-owned: no bare .band-tool rule repaints pre-kit markup", () => {
  // Pre-kit capsule buttons carry .band-tool outside any TabBand (BrowserTab's URL
  // row, CronJobs' and SkillsList's row edit). A global .band-tool rule would repaint
  // them; the kit's look rides .kit-tool, which only the primitives carry.
  assert.doesNotMatch(
    mainCss,
    /(^|\n)\s*\.band-tool(?=[\s,{:])/,
    "a bare .band-tool selector would repaint capsule controls that paint nothing today",
  );
});

// ------------------------------------------------------ the adopted foundation

const pkg = JSON.parse(read(webui, "package.json")) as {
  dependencies: Record<string, string>;
};

test("the foundation is an exact-pinned dependency, not a vendored fork", () => {
  for (const dep of ["@ui-sdk/core", "@ui-sdk/vue"]) {
    assert.equal(
      pkg.dependencies[dep],
      "0.1.0-beta.26",
      `${dep} is exact-pinned (a beta cannot float)`,
    );
  }
});

const bandButton = stripComments(read(kitDir, "BandButton.vue"));

test("BandButton is the foundation's native button with the kit's name law", () => {
  assert.match(bandButton, /import \{ Button \} from "@ui-sdk\/vue\/button"/);
  assert.match(bandButton, /<Button[\s\S]*?class="band-tool kit-tool"/, "it wears the band seat's class and the kit's paint");
  assert.match(bandButton, /:aria-label="label"/, "the host carries the accessible name");
  assert.match(bandButton, /:title="title \?\? label"/, "the tooltip never drifts from the name");
  assert.match(bandButton, /:aria-pressed="pressed"/, "a pressed button reports its state");
  assert.match(
    bandButton,
    /:focusable-when-disabled="disabled \|\| undefined"/,
    "a disabled button stays focusable (aria-disabled, DESIGN.md)",
  );
  assert.match(bandButton, /cssVar\("err"\)/, "the danger tone reads the bridge");
  assert.match(bandButton, /import Icon from "\.\/Icon\.vue"/, "the shared icon wrapper");
});
