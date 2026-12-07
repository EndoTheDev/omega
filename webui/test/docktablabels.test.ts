// omega webui: the tab chip's LABEL rule. A label is dropped only when the strip is short of
// room - a sidebar rail, or a pane below the shell's narrow measure - never merely because the
// pane is pinned. The bottom pane is pinned AND full width, so Terminal / Logs keep their text.
// The node suite has no DOM: the pure predicate runs directly, the wiring and the chip shape
// are pinned in source (the composition-test convention).
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import { iconOnlyStrip } from "../app/components/ui/tabStrip.ts";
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
