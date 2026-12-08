// omega webui: ONE HEADER ROW PER STACKED MEMBER, INSIDE THE MEMBER'S OWN CARD.
//
// Endo's bug report: a stacked member drew the stack's section header (chevron, glyph,
// title) AND the view's own band again (title, actions), so the chevron, the title and the
// actions sat on different rows and the rhythm broke at every member. The law now: the
// member is ONE card, its top row IS the header (the kit's StackHeader), the member's own
// band teleports its lead and its actions INTO that row, and a stacked band draws no title
// of its own.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { SECTION_HEAD_PX, SECTION_MIN_PX } from "../app/composables/dock.ts";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");
const read = (...p: string[]) => readFileSync(join(root, ...p), "utf8");

const section = read("webui", "app", "components", "DockSection.vue");
const header = read("webui", "app", "components", "ui", "StackHeader.vue");
const pane = read("webui", "app", "components", "DockPane.vue");
const band = read("webui", "app", "components", "ui", "TabBand.vue");
const sheet = read("webui", "app", "assets", "css", "main.css");

describe("one header row per member", () => {
  it("the section draws exactly ONE row: the toggle, then the two seats", () => {
    const heads = section.match(/<StackHeader/g) ?? [];
    assert.equal(heads.length, 1, "one row element per section, never a second header");
    assert.match(header, /class="stack-header-toggle"/, "the row's collapse control");
    assert.match(section, /ref="leadEl"[\s\S]{0,80}?class="dock-section-lead"/, "the lead seat");
    assert.match(section, /ref="actionsEl"[\s\S]{0,80}?class="dock-section-actions"/, "the action seat");
    const titles = header.match(/<slot name="title"/g) ?? [];
    assert.equal(titles.length, 1, "the view's title is drawn once, by the row");
  });

  it("the chevron toggles the section FROM that row", () => {
    const toggle = header.match(/<button[\s\S]*?class="stack-header-toggle"[\s\S]*?<\/button>/)?.[0] ?? "";
    assert.ok(toggle.length > 0, "the toggle renders");
    assert.match(toggle, /@click="\$emit\('toggle'\)"/, "the row's button is the collapse door");
    assert.match(toggle, /:aria-expanded="expanded"/, "it reports the open state");
    assert.match(toggle, /:aria-controls="controls"/, "it names the body it controls (always there)");
    assert.match(toggle, /name="chevron-down"/, "the chevron rides the row");
    assert.match(section, /@toggle="toggle"/, "the row hands the toggle up to the pane");
    assert.match(pane, /@toggle="toggleSection\(sectionKey\(view\)\)"/, "the pane writes the record");
    assert.match(pane, /api\.setSectionCollapsed\(/, "the collapse persists on the host tab");
  });

  it("a stacked member's band teleports its seats and draws NO title row", () => {
    // the stacked branch: teleports only - no <header>, no .tab-band-title
    const stacked = band.match(/<template v-if="member">([\s\S]*?)<\/template>/)?.[1] ?? "";
    assert.ok(stacked.length > 0, "the member branch renders");
    assert.match(stacked, /<Teleport/, "the seats move into the section's row");
    assert.match(stacked, /:to="member\.leadEl\.value"/, "the lead seat");
    assert.match(stacked, /:to="member\.actionsEl\.value"/, "the action seat");
    assert.doesNotMatch(stacked, /tab-band-title/, "a stacked band draws no second title");
    assert.doesNotMatch(stacked, /<header/, "and no second band row");
    // the un-stacked branch is untouched: the band IS the header there
    assert.match(band, /<header\s+v-else\s+class="tab-band"/, "a plain view keeps its band");
  });

  it("every view that owns a band renders exactly one (a member cannot double it)", () => {
    const dirs = readdirSync(join(root, "harness"));
    const banded: string[] = [];
    for (const d of dirs) {
      const ui = join(root, "harness", d, "ui");
      let files: string[] = [];
      try {
        files = readdirSync(ui).filter((f) => f.endsWith(".vue"));
      } catch {
        continue;
      }
      for (const f of files) {
        const src = readFileSync(join(ui, f), "utf8");
        const count = (src.match(/<TabBand/g) ?? []).length;
        if (count === 0) continue;
        assert.equal(count, 1, `${d}/ui/${f}: one band per view (the row the stack folds in)`);
        banded.push(f);
      }
    }
    assert.ok(banded.length >= 8, `the banded views are the stack's members (${banded.length})`);
  });

  it("one row, one height: the CSS numbers and the model's floors agree", () => {
    assert.match(
      sheet,
      /\.stack-header\s*\{[^}]*height:\s*(\d+)px/,
      "the row is a fixed height, never content-driven",
    );
    const headPx = Number(sheet.match(/\.stack-header\s*\{[^}]*height:\s*(\d+)px/)![1]);
    assert.equal(headPx, SECTION_HEAD_PX, "main.css and SECTION_HEAD_PX are the same number");
    const floorPx = Number(
      sheet.match(/\.dock-section\s*\{[^}]*min-height:\s*(\d+)px/)![1],
    );
    assert.equal(floorPx, SECTION_MIN_PX, "main.css and SECTION_MIN_PX are the same number");
    // the glyph slot keeps its space with no icon, so titles align down the stack
    assert.match(
      sheet,
      /\.stack-header-icon\s*\{[^}]*width:\s*14px/,
      "an iconless member still holds the glyph column",
    );
    assert.match(
      sheet,
      /\.dock-section-body\.hidden\s*\{\s*display:\s*none/,
      "a collapsed member hides its body (display:none leaves the tab order)",
    );
  });
});
