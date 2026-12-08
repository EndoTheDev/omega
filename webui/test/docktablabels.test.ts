// omega webui: the tab chip's LABEL rule. A label is dropped only when the strip is short of
// room - a sidebar rail, or a pane below the shell's narrow measure - never merely because the
// pane is pinned. The bottom pane is pinned AND full width, so Terminal / Logs keep their text.
// The node suite has no DOM: the pure predicate runs directly, the wiring and the chip shape
// are pinned in source (the composition-test convention).
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import { chipSeats, flatBand, iconOnlyStrip } from "../app/components/ui/tabStrip.ts";
import { isNarrowWidth, NARROW_MAX_PX } from "../app/composables/narrow.ts";

const root = fileURLToPath(new URL("..", import.meta.url));
const read = (rel: string) => readFileSync(`${root}/${rel}`, "utf8");

test("a pinned BOTTOM pane with room keeps its labels", () => {
  const bottomStrip = 1132; // the reference capture's bottom strip width
  assert.equal(isNarrowWidth(bottomStrip), false, "the bottom strip is not narrow");
  assert.equal(
    iconOnlyStrip(false, isNarrowWidth(bottomStrip)),
    false,
    "not a sidebar, has room -> the chip renders its title",
  );
});

test("a pinned SIDEBAR pane stays icon-only at any width", () => {
  for (const px of [240, 300, 640]) {
    assert.equal(iconOnlyStrip(true, isNarrowWidth(px)), true, `a sidebar at ${px}px`);
  }
});

test("any pane below the narrow measure collapses to icons", () => {
  assert.equal(
    iconOnlyStrip(false, isNarrowWidth(NARROW_MAX_PX - 1)),
    true,
    "an unpinned pane squeezed under the measure has no room for a label",
  );
  assert.equal(
    iconOnlyStrip(false, isNarrowWidth(NARROW_MAX_PX)),
    false,
    "the threshold itself is wide - same measure, no second breakpoint",
  );
});

test("the pane resolves the chip mode from room, never from the pin alone", () => {
  const pane = read("app/components/DockPane.vue");
  assert.match(
    pane,
    /const iconTabs = computed\(\(\) => iconOnlyStrip\(inSidebarZone\.value, paneNarrow\.value\)\);/,
    "the sidebar zone AND the narrow measure decide the chip shape",
  );
  assert.match(
    pane,
    /const paneNarrow = useNarrow\(paneEl\);/,
    "the pane reuses the shell's narrow measure (NARROW_MAX_PX)",
  );
  assert.doesNotMatch(
    pane,
    /iconTabs = computed\(\(\) => pinned\.value\)/,
    "the pin alone never collapses a strip",
  );
  assert.match(pane, /narrow: paneNarrow,/, "the pane root carries the measured class");
});

test("the kit draws a title for every non-icon chip and keeps the accessible name", () => {
  const strip = read("app/components/ui/TabStrip.vue");
  assert.match(strip, /v-if="!tab\.iconOnly"\s*class="dock-tab-title"/s, "a text chip renders its title");
  assert.match(strip, /'ic-only': tab\.iconOnly,/, "the mode reaches the chip class");
  assert.match(
    strip,
    /:aria-label="tab\.iconOnly \? tab\.title : undefined"/,
    "an icon chip keeps its accessible name; a text chip reads its own title",
  );
});

test("an unpinned narrow pane's icon chip carries the 32px shape too", () => {
  const css = read("app/assets/css/main.css");
  const rule = css.match(/\.dock-pane\.narrow \.dock-tab\.ic-only\s*\{[^}]*\}/);
  assert.ok(rule, "the narrow pane's icon-only chip has its own shape rule");
  for (const needle of ["width: 32px", "min-width: 32px", "padding: 0", "justify-content: center"]) {
    assert.ok(rule![0].includes(needle), `the chip rule carries "${needle}"`);
  }
});

test("give-way order: the title sheds first, the close with it - never a lone close", () => {
  for (const closable of [true, false]) {
    for (const iconOnly of [true, false]) {
      const seats = chipSeats(iconOnly, closable);
      assert.equal(seats.title, !iconOnly, `title seat at iconOnly=${iconOnly}`);
      assert.equal(seats.close, closable && !iconOnly, `close seat at iconOnly=${iconOnly}, closable=${closable}`);
      assert.ok(!seats.close || seats.title, "a chip never renders a close it cannot caption");
    }
  }
  // the 330px chip is the squeezed case: the icon alone, the inline X gone
  assert.deepEqual(chipSeats(true, true), { title: false, close: false }, "icon-only chip: no title, no X");
  assert.deepEqual(chipSeats(false, true), { title: true, close: true }, "a text chip keeps its X");
});

test("the kit renders the close from the seat, so an icon chip carries no inline X", () => {
  const strip = read("app/components/ui/TabStrip.vue");
  assert.match(strip, /v-if="tab\.close"\s*class="dock-tab-close"/s, "the close renders from its seat");
  assert.doesNotMatch(strip, /v-if="tab\.closable"/, "the un-sheddable close is gone");
  const pane = read("app/components/DockPane.vue");
  assert.match(
    pane,
    /close: chipSeats\(iconTabs\.value, tabClosable\(t\)\)\.close,/,
    "the pane resolves the seat through the give-way order, the way it resolves iconTabs",
  );
});

test("the close stays reachable where the inline X left: the pane menu's close row", () => {
  const pane = read("app/components/DockPane.vue");
  assert.match(
    pane,
    /menuRows\.value = \[\.\.\.activeTabRows\(\), \.\.\.clippedRowsNow\(\)\];/,
    "the pane-actions menu carries the active tab's verbs before the clipped chips",
  );
  assert.match(pane, /label: "Close " \+ tabTitle\(tab\)/, "the row names the tab it closes");
  assert.match(
    pane,
    /if \(!tab \|\| lastTabLocked\.value \|\| !tabClosable\(tab\)\) return \[\];/,
    "one tab left keeps the dock's refusal, exactly where the inline X would be dimmed",
  );
  assert.match(pane, /v-for="row in menuRows"/, "the menu renders those rows");
});

test("the empty band flattens only on a narrow unpinned strip", () => {
  assert.equal(flatBand(isNarrowWidth(330), false), true, "a 330px window: the band flattens");
  assert.equal(flatBand(isNarrowWidth(1400), false), false, "a normal window keeps its pill");
  assert.equal(flatBand(isNarrowWidth(330), true), false, "the pinned bottom shell keeps its pill");
  assert.equal(iconOnlyStrip(false, isNarrowWidth(330)), true, "the same 330px strip is icon-only");
});

test("the band's flatten rule is scoped, and the pill is the base rule", () => {
  const css = read("app/assets/css/main.css");
  const flat = css.match(/\.dock-pane\.band-flat \.dock-tabbar\s*\{[^}]*\}/);
  assert.ok(flat, "the flat band has its own rule");
  for (const needle of ["background: none", "border-left: 0", "border-right: 0", "border-radius: 0", "box-shadow: none"]) {
    assert.ok(flat![0].includes(needle), `the flat band carries "${needle}"`);
  }
  const base = css.match(/\n\.dock-tabbar \{[^}]*\}/);
  assert.ok(base, "the base band rule survives");
  for (const needle of ["background: var(--z1-raised)", "border-radius: var(--r-pane) var(--r-pane) 0 0", "box-shadow: inset 0 1px 0 var(--stroke)"]) {
    assert.ok(base![0].includes(needle), `the wide strip keeps "${needle}"`);
  }
  const pane = read("app/components/DockPane.vue");
  assert.match(pane, /const bandFlat = computed\(\(\) => flatBand\(paneNarrow\.value, pinned\.value\)\);/, "the pane resolves the band from room, never from the chip count");
  assert.match(pane, /'band-flat': bandFlat,/, "the resolved shape reaches the pane root");
});

test("the narrow breakpoint keeps the pane menu - it is the icon chip's close door", () => {
  const css = read("app/assets/css/main.css");
  assert.match(css, /\n {2}\.dock-tabbar \{ display: none; \}/, "the drawer's band still goes");
  assert.doesNotMatch(css, /\.dock-menu, \.dock-tabbar \{ display: none; \}/, "the menu is no longer hidden with it");
});
