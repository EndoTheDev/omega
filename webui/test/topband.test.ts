// omega webui: the top band's ONE anatomy at every width. The compact band (the 768px
// `.nav-cluster { display: none }`) is deleted: brand left, the nav cluster in its absolute
// middle, the four layout icons and the caption cells at the right - at 900, 520 and 340 px.
//
// The band folds its OWN pieces, measured on ITS rendered width (narrow.ts bandFold): the
// clock seat steps down first, the layout icons second, and every folded control stays
// reachable (the Ctrl+K toggle + chord for the palette, one row per toggle in the band's
// Layout menu). Nothing else hides, and no piece relocates.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import {
  BAND_CLOCK_FOLD_MAX_PX,
  BAND_LAYOUT_FOLD_MAX_PX,
  bandFold,
} from "../app/composables/narrow.ts";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");
const read = (...parts: string[]) => readFileSync(join(root, ...parts), "utf8");

const menubar = read("webui", "app", "components", "shell", "MenuBar.vue");
const cluster = read("webui", "app", "components", "nav", "NavCluster.vue");
const app = read("webui", "app", "app.vue");
const css = read("webui", "app", "assets", "css", "main.css");

// the element's own tag, so a guard can be asked about the button it belongs to
function tagAfter(source: string, at: number): string {
  const end = source.indexOf(">", at);
  return source.slice(at, end + 1);
}

describe("top band: one anatomy at every width", () => {
  it("the compact band is gone: no rule hides the cluster at any width", () => {
    assert.doesNotMatch(css, /\.nav-cluster\s*\{[^}]*display:\s*none/);
    // the drawer block (the sidebars' own anatomy) is not this rule and stays put
    assert.match(css, /@media \(max-width: 768px\)/);
  });

  it("the brand holds the left end and never takes a centered seat", () => {
    assert.equal((menubar.match(/class="brand"/g) ?? []).length, 1, "exactly one brand");
    for (const rule of css.match(/[^{}]*\.brand\s*\{[^}]*\}/g) ?? []) {
      assert.doesNotMatch(rule, /left:\s*50%|translateX\(|margin:\s*[^;]*\bauto\b/, rule);
    }
    // the one brand rule is the left-end gutter
    assert.match(css, /\.menubar \.brand \{ margin-right: 8px; \}/);
  });

  it("the band measures itself, never the window", () => {
    assert.match(menubar, /ref="barEl"/);
    assert.match(menubar, /useBandWidth\(barEl\)/);
    assert.match(menubar, /bandFold\(bandWidth\.value\)/);
    assert.doesNotMatch(menubar, /matchMedia|innerWidth/, "the fold is the band's own width");
    assert.doesNotMatch(menubar, /@media/, "a media query on the window cannot see a split");
  });

  it("the arrows, the command trigger, the brand and the caption cells never hide", () => {
    // the brand rides the header unconditionally
    assert.match(menubar, /<span\s+class="brand"\s+data-caption-region>Ωmega<\/span>/);
    // the caption cells carry no guard at all
    const controls = menubar.indexOf("<WindowControls");
    assert.ok(controls > 0, "the caption cells are in the band");
    assert.doesNotMatch(tagAfter(menubar, controls), /v-if|v-else/);
    // the cluster is mounted unconditionally - only its own pieces fold
    const navMount = menubar.indexOf("<NavCluster");
    assert.ok(navMount > 0, "the cluster is in the band");
    assert.doesNotMatch(tagAfter(menubar, navMount), /v-if/);
    // the arrows and the Ctrl+K toggle carry no fold guard: they never hide
    for (const label of ["Back", "Forward", "Command palette"]) {
      const at = cluster.indexOf(`aria-label="${label}"`);
      assert.ok(at > 0, `${label} is in the cluster`);
      const open = cluster.lastIndexOf("<button", at);
      assert.doesNotMatch(tagAfter(cluster, open), /v-if/, `${label} never folds`);
    }
  });

  it("the clock seat folds first and the palette stays one click / one chord away", () => {
    const seat = cluster.indexOf("class=\"nav-palette-input\"");
    assert.ok(seat > 0, "the clock seat is the palette's trigger");
    const seatTag = tagAfter(cluster, cluster.lastIndexOf("<button", seat));
    assert.match(seatTag, /v-if="!paletteOpen"/);
    assert.match(
      seatTag,
      /v-show="!clockHidden"/,
      "the folded band hides the seat without unmounting its clock",
    );
    // the palette's teleport seat survives the fold, so an open field still lands in place
    assert.match(cluster, /id="nav-palette-slot"/);
    // and the chord is the band-independent door
    assert.match(app, /\(e\.ctrlKey \|\| e\.metaKey\) && e\.key === "k"/);
  });

  it("the layout icons fold into the band's Layout menu, every toggle a row", () => {
    assert.match(menubar, /<template v-if="!fold\.layoutIcons">/);
    for (const label of [
      "Toggle left sidebar",
      "Toggle bottom panel",
      "Toggle right sidebar",
      "Open settings",
    ]) {
      assert.match(menubar, new RegExp(`aria-label="${label}"`));
    }
    assert.match(menubar, /aria-label="Layout"/);
    assert.match(menubar, /@click="openLayoutMenu\(\$event\)"/);
    for (const row of ["band:left", "band:bottom", "band:right", "band:settings"]) {
      assert.match(menubar, new RegExp(`id: "${row}"`), row);
    }
    // the rows ride the shell's ONE menu surface - the band never draws a second one
    assert.match(menubar, /openContextMenu\(e\.clientX, e\.clientY, rows\)/);
    assert.doesNotMatch(menubar, /role="menu"/);
  });
});

describe("top band: the fold ladder is pure", () => {
  it("900 px keeps the full band", () => {
    assert.deepEqual(bandFold(900), { clock: false, layoutIcons: false });
  });

  it("520 px folds the clock, the layout icons keep their seats", () => {
    assert.deepEqual(bandFold(520), { clock: true, layoutIcons: false });
  });

  it("340 px folds the clock first and the layout icons after it", () => {
    assert.deepEqual(bandFold(340), { clock: true, layoutIcons: true });
  });

  it("the order holds at every width: the icons fold only after the clock", () => {
    assert.ok(
      BAND_LAYOUT_FOLD_MAX_PX < BAND_CLOCK_FOLD_MAX_PX,
      "the icons' threshold sits below the clock's, so the clock steps down first",
    );
    for (let w = 1; w <= 2000; w++) {
      const fold = bandFold(w);
      assert.ok(!fold.layoutIcons || fold.clock, `folded icons without a folded clock at ${w}px`);
    }
  });

  it("an unmeasured band (zero width) is never mistaken for a narrow one", () => {
    assert.deepEqual(bandFold(0), { clock: false, layoutIcons: false });
  });
});
