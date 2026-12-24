// omega webui: the tab chip's LABEL rule. A label is dropped only when the strip is short of
// room - a sidebar rail, or a pane below the shell's narrow measure - never merely because the
// pane is pinned. The bottom pane is pinned AND full width, so Terminal / Logs keep their text.
// The node suite has no DOM: the pure predicate runs directly, the wiring and the chip shape
// are pinned in source (the composition-test convention).
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import { chipSeats, iconOnlyStrip } from "../app/components/ui/tabStrip.ts";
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

test("give-way order: the title sheds first, the close follows closable alone", () => {
  for (const closable of [true, false]) {
    for (const iconOnly of [true, false]) {
      const seats = chipSeats(iconOnly, closable);
      assert.equal(seats.title, !iconOnly, `title seat at iconOnly=${iconOnly}`);
      assert.equal(seats.close, closable, `close seat at iconOnly=${iconOnly}, closable=${closable}`);
    }
  }
  // the 330px chip is the squeezed case: the icon alone, the inline X stays
  assert.deepEqual(chipSeats(true, true), { title: false, close: true }, "icon-only chip: no title, still its X");
  assert.deepEqual(chipSeats(true, false), { title: false, close: false }, "an icon chip that may not close: no X");
  assert.deepEqual(chipSeats(false, true), { title: true, close: true }, "a named chip keeps its X");
});

test("the kit renders the close from the seat, so an icon chip carries its X too", () => {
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

test("an icon chip's X shows on mouse-over only", () => {
  const css = read("app/assets/css/main.css");
  const base = css.match(/\n\.dock-tab-close \{[^}]*\}/);
  assert.ok(base, "the close has its base rule");
  assert.ok(base![0].includes("opacity: 0"), "at rest the X is away");
  assert.match(
    css,
    /\.dock-tab:hover \.dock-tab-close,\n\.dock-tab-close:focus-visible \{ opacity: 1; \}/,
    "the chip's hover brings it up (keyboard focus too)",
  );
  const overlay = css.match(/\.dock-tab\.ic-only \.dock-tab-close \{[^}]*\}/);
  assert.ok(overlay, "an icon chip's X has its own seat rule");
  assert.ok(!overlay![0].includes("opacity"), "the icon chip gains no resting reveal of its own");
  assert.ok(overlay![0].includes("top: 1px"), "the X takes the chip's top-right corner, never the middle");
  assert.ok(overlay![0].includes("right: 1px"), "the corner seat is the named chip's right edge, scaled to the chip");
  assert.doesNotMatch(overlay![0], /left:|transform:/, "the X is not centered over the glyph the chip is named by");
});

test("the lone icon tab wears the dimmed X at rest, the refusal a lone named tab wears", () => {
  const css = read("app/assets/css/main.css");
  const locked = css.match(/\.dock-tab-close\.locked,\n\.dock-tab:hover \.dock-tab-close\.locked \{[^}]*\}/);
  assert.ok(locked, "the locked X keeps its own rule");
  assert.ok(locked![0].includes("opacity: 0.3"), "dimmed at rest, and hover does not brighten it");
  assert.ok(locked![0].includes("cursor: default"), "it does not read as a live button");
  const strip = read("app/components/ui/TabStrip.vue");
  assert.match(strip, /:class="\{ locked: tab\.locked \}"/, "the refusal reaches the button");
  assert.match(strip, /:aria-disabled="tab\.locked \|\| undefined"/, "assistive tech hears the refusal");
  assert.match(strip, /:tabindex="tab\.locked \? -1 : undefined"/, "the locked X is out of the tab order");
  const pane = read("app/components/DockPane.vue");
  assert.match(pane, /locked: lastTabLocked\.value,/, "the pane resolves it through the dock's own predicate");
});

test("a tab that may not close gets no X, icon chip or not", () => {
  for (const iconOnly of [true, false]) {
    assert.equal(chipSeats(iconOnly, false).close, false, `no X at iconOnly=${iconOnly}`);
  }
  const strip = read("app/components/ui/TabStrip.vue");
  assert.match(strip, /v-if="tab\.close"/, "the template renders the X from the seat alone");
});

test("a named tab keeps its title and its in-flow X - the overlay is the icon chip's alone", () => {
  assert.deepEqual(chipSeats(false, true), { title: true, close: true }, "title and X, as before");
  const css = read("app/assets/css/main.css");
  const base = css.match(/\n\.dock-tab-close \{[^}]*\}/);
  assert.ok(base, "the close has its base rule");
  assert.ok(base![0].includes("flex: 0 0 auto"), "a named chip keeps its X in flow beside the title");
  assert.ok(!base![0].includes("position: absolute"), "the named chip's X is never laid over the title");
  assert.match(css, /\n\.dock-tab:hover \.dock-tab-close,\n/, "the hover reveal reaches every chip, not icon chips only");
  assert.match(
    css,
    /\n\.dock-tab-title \{ overflow: hidden; text-overflow: ellipsis; white-space: nowrap; \}/,
    "the title keeps its ellipsis rule",
  );
  assert.match(css, /\.dock-tab\.ic-only \.dock-tab-close \{/, "only the icon chip overlays");
  assert.doesNotMatch(css, /\.dock-tab-title[^{]*\{[^}]*opacity/, "no rule dims the title to make room");
});

test("the icon chip measures 32px with the X and without it", () => {
  const css = read("app/assets/css/main.css");
  const overlay = css.match(/\.dock-tab\.ic-only \.dock-tab-close \{[^}]*\}/);
  assert.ok(overlay, "an icon chip's X has its own seat rule");
  assert.ok(overlay![0].includes("position: absolute"), "out of flow: an absolute X cannot widen the chip");
  assert.doesNotMatch(overlay![0], /width: 32px|min-width/, "the X adds no chip width of its own");
  for (const scope of ["pinned", "narrow"]) {
    const chip = css.match(new RegExp(`\\.dock-pane\\.${scope} \\.dock-tab\\.ic-only \\{[^}]*\\}`));
    assert.ok(chip, `the ${scope} pane's icon chip has its shape rule`);
    assert.ok(chip![0].includes("width: 32px"), `the ${scope} chip keeps its 32px width`);
    assert.ok(chip![0].includes("padding: 0"), `the ${scope} chip takes no padding for the X`);
  }
});

test("the pane menu keeps its close row beside the inline X", () => {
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
  assert.match(
    pane,
    /const rows: ContextMenuEntry\[\] = \[\.\.\.menuRows\.value, \.\.\.paneActionRows\(\)\];/,
    "the menu renders those rows through the shared kit menu",
  );
});

test("a narrow strip is icon-only and keeps the pane's one band", () => {
  assert.equal(iconOnlyStrip(false, isNarrowWidth(330)), true, "the same 330px strip is icon-only");
  assert.equal(iconOnlyStrip(false, isNarrowWidth(1400)), false, "a wide strip keeps its labels");
  const pane = read("app/components/DockPane.vue");
  assert.doesNotMatch(pane, /band-flat/, "the pane root binds one band, never a narrow variant");
  assert.doesNotMatch(pane, /flatBand/, "no room-driven band shape survives in the pane");
});

test("one band rule paints the tab row at every pane width", () => {
  const css = read("app/assets/css/main.css");
  const tabbar = css.match(/\n[^{}\n]*\.dock-tabbar[^{}\n]*\{[^}]*\}/g) ?? [];
  const base = tabbar.filter((rule) => /^\n\.dock-tabbar\s*\{/.test(rule));
  assert.equal(base.length, 1, "the tab row has ONE base surface rule");
  for (const needle of [
    "background: var(--z1-raised)",
    "border-left: 1px solid var(--stroke)",
    "border-right: 1px solid var(--stroke)",
    "border-radius: var(--r-pane) var(--r-pane) 0 0",
    "box-shadow: inset 0 1px 0 var(--stroke)",
  ]) {
    assert.ok(base[0].includes(needle), `the tab row carries "${needle}" at every width`);
  }
  const repaints = tabbar.filter(
    (rule) => !/^\n\.dock-tabbar\s*\{/.test(rule) && /background|-radius|box-shadow|border-left|border-right/.test(rule),
  );
  assert.deepEqual(repaints, [], "no narrower-pane selector repaints the tab row's surface");
  const pane = read("app/components/DockPane.vue");
  assert.doesNotMatch(pane, /'band-flat':/, "no band class reaches the pane root");
});

test("the narrow breakpoint keeps the pane menu - it is the icon chip's close door", () => {
  const css = read("app/assets/css/main.css");
  assert.match(css, /\n {2}\.dock-tabbar \{ display: none; \}/, "the drawer's band still goes");
  assert.doesNotMatch(css, /\.dock-menu, \.dock-tabbar \{ display: none; \}/, "the menu is no longer hidden with it");
});
