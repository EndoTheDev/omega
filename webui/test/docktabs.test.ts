// omega webui: the tab strip's polished edges - the clipped-chip restore list, the ONE pin
// predicate, the flush active accent and the cache chip's silence.
//
// The row builders are pure (dockables.ts), so the clipped-row law is exercised on real
// numbers; the component and the sheet are pinned for the wiring that makes them fire. The
// suite has no DOM, so the strip's geometry is the strip's own measurement (DockPane) and the
// law it feeds lives here.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { clippedTabMenuItems } from "../app/composables/dockables.ts";
import { closeTab, findPane, lastTabLocked, makePane, openTab } from "../app/composables/dock.ts";
import { cacheShare, formatCacheShare } from "../app/composables/tokenstat.ts";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");
const read = (...p: string[]) => readFileSync(join(root, ...p), "utf8");

function chip(index: number, left: number, width = 100) {
  return { index, left, width };
}

describe("the strip's clipped list: every chip the band cuts off, once", () => {
  it("lists the chips on both cut edges and never the one fully in the band", () => {
    // three 100px chips, the band covers the middle one exactly (scrolled 100, 100 wide)
    const shown: number[] = [];
    const rows = clippedTabMenuItems(
      [chip(0, 0), chip(1, 100), chip(2, 200)],
      { scrollLeft: 100, clientWidth: 100 },
      (index) => ["chat", "viewer", "files"][index]!,
      (index) => shown.push(index),
    );
    assert.deepEqual(
      rows.map((r) => r.id),
      ["tab:clip:0", "tab:clip:2"],
      "one row per clipped chip, in strip order",
    );
    assert.deepEqual(
      rows.map((r) => r.label),
      ["Show chat", "Show files"],
    );
    rows[1]!.run();
    assert.deepEqual(shown, [2], "a row shows its own tab, exactly once");
  });

  it("a chip flush with either band edge is fully visible, not clipped", () => {
    const rows = clippedTabMenuItems(
      [chip(0, 0), chip(1, 100)],
      { scrollLeft: 0, clientWidth: 200 },
      (index) => String(index),
      () => {},
    );
    assert.deepEqual(rows, [], "nothing clipped, nothing listed - the browser's menu stays");
  });

  it("a subpixel overhang still reads as visible", () => {
    const rows = clippedTabMenuItems(
      [chip(0, 0, 100.4)],
      { scrollLeft: 0, clientWidth: 100 },
      (index) => String(index),
      () => {},
    );
    assert.deepEqual(rows, []);
  });
});

describe("the wiring: one pin predicate, two strip menus", () => {
  const pane = read("webui", "app", "components", "DockPane.vue");
  const strip = read("webui", "app", "components", "ui", "TabStrip.vue");

  it("the icon collapse is a ROOM decision: sidebar zone or narrow measure, never the pin", () => {
    assert.match(pane, /const iconTabs = computed\(\(\) => iconOnlyStrip\(inSidebarZone\.value, paneNarrow\.value\)\);/);
    assert.match(
      pane,
      /const pinned = computed\(\(\) => props\.node\.edge !== undefined \|\| inSidebarZone\.value\)/,
      "the identity is the edge marker OR the sidebar zone",
    );
    assert.match(strip, /v-if="!tab\.iconOnly"\s*class="dock-tab-title"/s, "an icon-only chip renders no text");
    assert.match(pane, /iconOnly: iconTabs\.value/, "the resolved mode reaches the kit");
    assert.match(strip, /:aria-label="tab\.iconOnly \? tab\.title : undefined"/, "the glyph keeps its name");
  });

  it("the strip's right-click lists clipped chips on ANY pane, hidden chips on the right", () => {
    assert.match(pane, /\[\.\.\.hiddenStripRows\(\), \.\.\.clippedRowsNow\(\)\]/);
    assert.match(pane, /if \(paneZone\.value !== "right"\) return \[\];/, "hiding stays the right sidebar's axis");
  });

  it("the pane actions menu carries the active tab's verbs and the clipped rows, measured when it opens", () => {
    assert.match(pane, /@click\.stop="toggleActionsMenu"/);
    assert.match(pane, /function paneActionRows\(\): ContextMenuEntry\[\]/);
    assert.match(pane, /menuRows\.value = \[\.\.\.activeTabRows\(\), \.\.\.clippedRowsNow\(\)\];/);
    assert.match(pane, /openRows\(rows, \{/, "the rows ride the shared kit menu");
  });

  it("the rows are measured from the strip's scroll band, never from a stale list", () => {
    assert.match(pane, /clippedTabMenuItems\(\s*chips,\s*\{ scrollLeft: strip\.scrollLeft, clientWidth: strip\.clientWidth \},/s);
    assert.match(pane, /left: r\.left - sr\.left \+ strip\.scrollLeft/);
  });
});

describe("the cache chip: the figure or nothing", () => {
  const bar = read("webui", "app", "components", "shell", "StatusBar.vue");
  const stat = read("webui", "app", "composables", "tokenstat.ts");

  it("renders no row when the provider reported no share", () => {
    assert.match(bar, /v-if="cachePercent != null"/, "the absent figure takes the row with it");
    assert.doesNotMatch(bar, /cacheLabel|cacheTitle/, "no second label path survives");
    assert.doesNotMatch(bar, /cache \$\{NOT_REPORTED\}/, "the bar never says it in words");
  });

  it("renders the figure when it does", () => {
    assert.match(bar, /\{\{ formatCacheShare\(cachePercent\) \}\}/, "the figure renders");
    assert.match(bar, /:aria-label="METRIC_LABEL\.cache"/, "the word is the hover + accessible name now");
    const share = cacheShare(8000, 90000);
    assert.notEqual(share, null, "a reported figure is a number");
    assert.equal(formatCacheShare(share as number), "8.9%");
    assert.equal(formatCacheShare(cacheShare(0, 90000) as number), "0%");
  });

  it("the formatter has no absence branch - null is the bar's call, not a word", () => {
    assert.doesNotMatch(stat, /not reported/i);
    assert.equal(cacheShare(null, 90000), null, "absence stays absence");
  });
});

describe("middle-click closes a tab: the X door, never the strip's scroll", () => {
  const pane = read("webui", "app", "components", "DockPane.vue");

  it("the strip hears button 1 on the chip and closes through the same door as the X", () => {
    assert.match(pane, /@auxclick="onStripAuxClick"/, "the strip root carries the gesture");
    assert.match(pane, /@mousedown="onStripMouseDown"/, "the arming half is cancelled too");
    assert.match(
      pane,
      /function onStripAuxClick\(e: MouseEvent\) \{[\s\S]*?e\.preventDefault\(\);\s*onTabClose\(index\);/,
      "the click cancels its default and closes the pointed-at tab through onTabClose",
    );
    assert.match(
      pane,
      /function onStripMouseDown\(e: MouseEvent\) \{[\s\S]*?e\.preventDefault\(\);/,
      "mousedown cancels before the WebView can arm autoscroll",
    );
    assert.match(pane, /if \(e\.button !== 1\) return null;/, "left and right keep their own paths");
  });

  it("only a chip closes: the close control and every non-chip target are left alone", () => {
    assert.match(pane, /target\.closest\("\.dock-tab-close"\)\) return null;/);
    assert.match(pane, /target\.closest\("\.dock-tab"\)/, "the chip is the unit");
    assert.match(pane, /if \(lastTabLocked\.value\) return;/, "the X's lock guards the middle click");
  });

  it("the door closes an ordinary tab and refuses the last main pane's lone tab", () => {
    const base = makePane("chat");
    const two = openTab(base, base.id, { component: "files" });
    assert.equal(findPane(two, base.id)!.tabs.length, 2);
    const after = closeTab(two, base.id, 0);
    assert.equal(findPane(after, base.id)!.tabs.length, 1, "an ordinary tab closes");
    assert.equal(lastTabLocked(base, base), true);
    assert.equal(
      closeTab(base, base.id, 0),
      base,
      "the last main pane's lone tab is refused, never a half-close",
    );
  });
});
