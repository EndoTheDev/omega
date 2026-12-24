// omega webui: the THEMED SELECT (KitSelect, on the foundation's Select).
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

const here = dirname(fileURLToPath(import.meta.url));
const webui = join(here, ".."); // webui/
const repo = join(here, "..", ".."); // the repo root (module UIs)

const read = (...parts: string[]): string =>
  readFileSync(join(...parts), "utf8");

// strip HTML comments: the files narrate the old native-select bug in their
// header comments - the pins must see the TEMPLATE, not the narrative
const stripComments = (src: string): string =>
  src.replace(/<!--[\s\S]*?-->/g, "");

const kitSelect = stripComments(read(webui, "app", "components", "ui", "KitSelect.vue"));

test("KitSelect is the foundation's Select with omega's chip seat", () => {
  assert.match(kitSelect, /from "@ui-sdk\/vue\/select"/, "the behavior is the foundation's");
  assert.match(kitSelect, /<Select[\s\S]{0,200}:items="items"/, "the options are data of the primitive");
  assert.match(kitSelect, /<SelectTrigger[\s\S]{0,120}class="model-chip kit-tool"/, "the trigger is the band's chip");
  assert.match(kitSelect, /<SelectValue\s+class="chip-name"/, "the value renders inside the chip");
  assert.match(kitSelect, /<SelectContent[\s\S]{0,120}class="model-pop"/, "the popup is the shared pop");
  assert.match(kitSelect, /<SelectItem[\s\S]{0,400}#render="sp"[\s\S]{0,200}<li[\s\S]{0,80}v-bind="sp\.props"/, "each row is a real option row the kit owns");
  assert.match(kitSelect, /class="model-list"/, "the rows ride the shared list class");
  assert.match(kitSelect, /emit\("update:modelValue"/, "a pick emits the model update");
  assert.match(kitSelect, /generic="V extends string \| number"/, "generic over the value type");
  // a host may mark its OWN rows (the kanban board dropdown's armed remove).
  assert.match(kitSelect, /o\.cls/, "an option's host marker class reaches its row");
  assert.match(kitSelect, /aria-label="name"/, "the host name reaches the trigger");
  assert.doesNotMatch(kitSelect, /<select[\s>]/);
  assert.doesNotMatch(kitSelect, /onRowKey|case "\s*"/, "the kit owns the keyboard - no hand-rolled key switch");
});

// one entry per converted site: the file, and what must carry the pattern
const SITES = [
  {
    file: join(webui, "app", "components", "settings", "SettingsTab.vue"),
    label: "settings knobs",
    select: /<KitSelect[\s\S]*?:options="knobOptions\(knob\)"/,
    labelProp: /:label="knob\.label"/,
  },
  {
    file: join(webui, "..", "harness", "store", "ui", "InsightsTab.vue"),
    label: "the insights window",
    select: /<KitSelect[\s\S]*?:options="WINDOW_OPTIONS"/,
    labelProp: /label="window in days, 0 = all time"/,
  },
  {
    file: join(repo, "harness", "kanban", "ui", "Board.vue"),
    label: "the board switcher",
    // the ladder is boards + the two board VERBS (rename, remove).
    select: /<KitSelect[\s\S]*?:options="boardMenu"/,
    labelProp: /@update:model-value="switchBoard\(\$event\)"/,
  },
  {
    file: join(repo, "harness", "kanban", "ui", "board", "DetailDrawer.vue"),
    label: "the drawer status",
    select: /<KitSelect[\s\S]*?:options="statusOptions"/,
    labelProp: /@update:model-value="\$emit\('move', \$event\)"/,
  },
  {
    file: join(webui, "app", "components", "chat", "AppComposer.vue"),
    label: "the composer effort chip",
    select: /<KitSelect[\s\S]*?:options="thinkingOptions"/,
    labelProp: /class="thinking-select"/,
  },
  {
    file: join(webui, "app", "components", "settings", "ProvidersField.vue"),
    label: "the provider type",
    select: /<KitSelect[\s\S]*?:options="types"/,
    labelProp: /label="instance type"/,
  },
];

for (const s of SITES) {
  test(`${s.label} rides the kit select (the pattern, not the chrome)`, () => {
    const src = stripComments(read(s.file));
    assert.match(src, s.select);
    assert.match(src, s.labelProp);
    assert.doesNotMatch(src, /<select[\s>]/);
    assert.doesNotMatch(src, /<BandSelect/);
  });
}

test("the drawer paints a real surface - no phantom --omega-bg token (audit M4)", () => {
  const drawer = SITES[3] ? read(SITES[3].file) : "";
  assert.match(drawer, /background:\s*var\(--z1\)/, "the drawer background is the layer-1 surface token");
  assert.doesNotMatch(drawer, /var\(--omega-bg/, "the phantom token is not referenced (browser-white draw)");
});

test("insights rides the token ladder (audit M7)", () => {
  const insights = read(webui, "..", "harness", "store", "ui", "InsightsTab.vue");
  assert.match(insights, /border-radius:\s*var\(--r-chip\)/, "the bar radius rides the 8/6/4 ladder, not 3px");
  assert.doesNotMatch(insights, /border-radius:\s*3px/);
  assert.doesNotMatch(insights, /border: 1px solid var\(--z1-raised\)/, "--z1-raised is a fill, not a border");
  assert.doesNotMatch(insights, /&#8635;/, "the recompute glyph is the Icon vocabulary, not an HTML entity");
  assert.match(insights, /icon="refresh"/, "the recompute glyph rides the kit button's icon prop");
});

test("board radii ride the ladder (the named band-work gaps)", () => {
  const board = read(repo, "harness", "kanban", "ui", "Board.vue");
  for (const [px, token] of [
    ["8px", "--r-pane"],
    ["6px", "--r-card"],
  ] as const) {
    const bare = board.match(new RegExp(`border-radius:\\s*${px}`, "g")) ?? [];
    assert.equal(bare.length, 0, `no bare ${px} radii left - they ride ${token}`);
  }
});

// the KEYBOARD LAW ---------------------------------- the model picker carries its own.
const modelSelect = stripComments(
  read(webui, "app", "components", "chat", "ModelSelect.vue"),
);

/** the `case "<key>":` labels a component's switch handles, sorted */
const keyLabels = (src: string): string[] =>
  [...src.matchAll(/case\s+("(?:[^"\\]|\\.)*")\s*:/g)].map((m) => m[1]!).sort();

/** every case body, keyed by its label - lets a pin name key AND action */
const caseBodies = (src: string): Map<string, string> => {
  const out = new Map<string, string>();
  // a case with an EMPTY body falls through to the next one (the Enter/Space pair).
  let carried: string[] = [];
  for (const part of src.split(/\n\s*case /).slice(1)) {
    const m = part.match(/^("(?:[^"\\]|\\.)*")\s*:([\s\S]*)$/);
    if (!m) continue;
    if (m[2]!.trim() === "") {
      carried.push(m[1]!);
      continue;
    }
    for (const key of [...carried, m[1]!]) out.set(key, m[2]!);
    carried = [];
  }
  return out;
};

test("keyboard law: the model picker keeps its named grammar; the select rides the kit's", () => {
  const law = ['" "', '"ArrowDown"', '"ArrowUp"', '"End"', '"Enter"', '"Escape"', '"Home"', '"Tab"'];
  assert.deepEqual(
    keyLabels(modelSelect),
    law,
    "the model picker keeps the roving grammar on its own rows",
  );
  assert.deepEqual(keyLabels(kitSelect), [], "KitSelect has no hand-rolled keyboard - the primitive owns it");
});

test("keyboard law: ModelSelect Escape and a pick stop at the pop", () => {
  const modelBodies = caseBodies(
    modelSelect.slice(modelSelect.indexOf("function onRowKey")),
  );
  assert.ok(
    /e\.stopPropagation\(\);[\s\S]*?close\(\)/.test(
      modelBodies.get('"Escape"') ?? "",
    ),
    "ModelSelect Escape stops at the pop too",
  );
  for (const key of ['"Enter"', '" "']) {
    assert.ok(
      /e\.stopPropagation\(\);[\s\S]*?pickRow\(section, model\)/.test(
        modelBodies.get(key) ?? "",
      ),
      `ModelSelect ${key} stops the act keystroke - type-to-capture must not steal the focus return`,
    );
  }
});
