// omega webui: the sessions panel's ruled top-to-bottom order. Card
// ruled "band, button, search";
// SUPERSEDES it: the
// search seats IN the band's top right (the band-tool slot), the old
// search row below the band dies, and the ruled order is
//   band [title + search] -> new-session button -> session rows
// second mandate: ONE ALIGNED WIDTH - the band's own
// 8px inset is the single inset for the whole sidebar stack (title,
// button row, section headers, rows), no stair-step. The node suite has
// no DOM, so the order AND the geometry are pinned structurally on the
// source - the same contract style tabband.test.ts uses. The mobile
// drawer renders the SAME component (app.vue mounts AppSidebar twice),
// so one source order covers both surfaces.
// Run: node --test test/sidebar-order.test.ts
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath, URL } from "node:url";

const root = fileURLToPath(new URL("..", import.meta.url));
const src = (p: string): string => readFileSync(`${root}${p}`, "utf8");

const sidebar = src("../harness/store/ui/AppSidebar.vue");
const mainCss = src("app/assets/css/main.css");
const tabband = src("app/components/ui/TabBand.vue");
const dockSection = src("app/components/DockSection.vue");
const dockPane = src("app/components/DockPane.vue");

// template landmarks, in SOURCE order (the file renders top-to-bottom)
const indexOf = (re: RegExp): number => sidebar.search(re);

describe("AppSidebar: the ruled panel order (card t_7ee0a673)", () => {
  it("renders band [title+search] -> new-session button -> rows, top to bottom", () => {
    const band = indexOf(/<TabBand title="Sessions">/);
    const search = indexOf(/<SearchInput/);
    const buttonRow = indexOf(/class="new-btn"/);
    const list = indexOf(/<ul class="session-list">/);
    assert.ok(band >= 0, "the band renders");
    assert.ok(search >= 0, "the search renders");
    assert.ok(buttonRow >= 0, "the new-session button renders");
    assert.ok(list >= 0, "the session rows render");
    assert.ok(band < search, "the band comes FIRST");
    assert.ok(search < buttonRow, "the search seats INSIDE the band, before the button row");
    assert.ok(buttonRow < list, "the button row comes BEFORE the session rows");
  });

  it("the search seats IN the band's top right (the band-tool slot, card t_7ee0a673)", () => {
    const bandStart = sidebar.indexOf('<TabBand title="Sessions">');
    const bandEnd = sidebar.indexOf("</TabBand>", bandStart);
    assert.ok(bandEnd > bandStart, "the band is no longer self-closing - it owns a slot");
    const bandChunk = sidebar.slice(bandStart, bandEnd);
    assert.match(bandChunk, /<SearchInput/, "the search input lives in the band");
    assert.match(bandChunk, /v-model="query"/, "the same query ref binds in-band (behavior intact)");
    // the NEW-session control stays OUT of the band
    assert.doesNotMatch(
      sidebar.slice(bandStart, bandEnd + 40),
      /\+ New Session/,
      "the split button does not live in the band",
    );
  });

  it("the search's old row below the band is DEAD (t_311fc40b's three-row law is gone)", () => {
    assert.doesNotMatch(sidebar, /class="session-search"/, "no .session-search wrapper in the template");
    assert.doesNotMatch(mainCss, /\.session-search/, "no .session-search selector in the shared sheet");
  });

  it("the new-session control keeps its OWN full-width row below the band", () => {
    const bandEnd = sidebar.indexOf("</TabBand>");
    const row = sidebar.match(/\.new-row\s*\{[^}]*\}/)?.[0] ?? "";
    assert.ok(row.length > 0, "the button row rule exists");
    assert.ok(sidebar.indexOf('class="new-btn"') > bandEnd, "the row renders after the band");
    assert.match(row, /padding:\s*8px;/, "the row rides the band's rhythm (top) and insets");
    assert.match(row, /position:\s*relative/, "the row anchors the type picker dropdown");
  });

  it("the caret type-picker travels WITH the button row, not the band", () => {
    const rowStart = sidebar.indexOf('class="new-btn"');
    const listAt = sidebar.indexOf('class="session-list"');
    const rowChunk = sidebar.slice(rowStart, listAt);
    assert.match(rowChunk, /class="new-caret"/, "the caret button rides the row");
    assert.match(rowChunk, /v-for="entry in newMenuEntries"/, "the picker dropdown renders from the row");
    assert.doesNotMatch(rowChunk, /<SearchInput/, "the search does NOT share the button row");
  });

  it("ONE ALIGNED WIDTH - the band's 8px inset is the whole stack's inset (card t_7ee0a673)", () => {
    // the panel band's numbers (the strip variant carries none of them)
    const bandRule = tabband.match(/\.tab-band:not\(\.strip\)\s*\{[^}]*\}/)?.[0] ?? "";
    assert.match(bandRule, /padding:\s*0\s+8px/, "the band title insets 8px - the reference edge");
    // the button row: same 8px sides (pinned above via.new-row)
    const newRow = sidebar.match(/\.new-row\s*\{[^}]*\}/)?.[0] ?? "";
    assert.match(newRow, /padding:\s*8px;/, "the button row seats on the band's 8px edges, not 12px");
    // the section headers: their OWN side padding is zero.
    const label = mainCss.match(/button\.bucket-label\s*\{[^}]*\}/)?.[0] ?? "";
    assert.match(label, /padding:\s*10px\s+0\s+4px/, "no 10px header indent - no stair-step");
    const list = mainCss.match(/\.session-list\s*\{[^}]*\}/)?.[0] ?? "";
    assert.match(list, /padding:\s*0\s+8px/, "the row boxes share the same 8px edges");
  });

  it("the in-band input keeps the band's 22px row - compact padding, no height growth", () => {
    // the seat's geometry moved into TabBand's scoped stylesheet.
    const seat = tabband.match(/\.band-search \.search-input input\)\s*\{[^}]*\}/)?.[0] ?? "";
    assert.match(seat, /padding:\s*2px/, "the band seat's input is compact (the shared 5px grows the band)");
    assert.doesNotMatch(sidebar, /^\.band-search\s*\{/m, "no per-tab seat copy - the shared definition owns it");
  });

  it("the narrow adaptation stacks the band by MEASURE, not a breakpoint guess", () => {
    assert.match(sidebar, /BAND_STACK_PX\s*=\s*\d+/, "the stack threshold is a named constant");
    assert.match(sidebar, /new ResizeObserver/, "the width is measured on the aside");
    assert.match(sidebar, /stacked\.value = w < BAND_STACK_PX/, "the class flips on the measured width");
    const wrap = sidebar.match(/\.sessions\.stacked :deep\(\.tab-band\)\s*\{[^}]*\}/)?.[0] ?? "";
    assert.match(wrap, /flex-wrap:\s*wrap/, "the stacked band wraps: title row, then input row");
  });

  it("the scrollport contract holds - band and rows stay OUT of .session-list", () => {
    const bandAt = sidebar.indexOf("<TabBand");
    const listAt = sidebar.indexOf('<ul class="session-list">');
    assert.ok(bandAt < listAt, "the band renders BEFORE the scrollport (tabband.test.ts law)");
    assert.doesNotMatch(sidebar, /class="sessions-head"/, "no old floating head row returns");
  });
});

describe("the stacked sidebar's section order and header contract", () => {
  it("renders the host's section first, members after, in the container's own order", () => {
    assert.match(dockPane, /containerViews\(activeTab\.value\)/, "the section list is the container's views, host first");
    assert.match(dockPane, /v-for="\(view, i\) in stackViews"/, "one section per view, in that order");
    assert.match(dockPane, /:title="tabTitle\(view\)"/, "each header is named by its view's title");
  });

  it("each row is a real button: titled, aria-expanded, Enter/Space toggles", () => {
    const stackHeader = src("app/components/ui/StackHeader.vue");
    const head = stackHeader.match(/<button[\s\S]*?class="stack-header-toggle"[\s\S]*?>/)?.[0] ?? "";
    assert.ok(head.length > 0, "the row renders");
    assert.match(head, /type="button"/, "a real button: Enter and Space fire its click natively");
    assert.match(head, /:aria-label="label"/, "the view's title is the accessible name");
    assert.match(head, /:aria-expanded="expanded"/, "the row reports its state");
    assert.match(head, /:aria-controls="controls"/, "the row names the body it controls");
    assert.match(dockSection, /role="region"/, "the body is a named region");
    assert.match(dockSection, /:aria-labelledby="headId"/, "the body is named by its row");
    assert.match(head, /@click="\$emit\('toggle'\)"/, "click toggles");
  });

  it("the arrows walk the rows, and a collapsed body leaves the tab order", () => {
    assert.match(dockSection, /@keydown="onRowKeydown"/);
    assert.match(dockSection, /closest\("\.dock-stack"\)/, "the row group is the stack");
    assert.match(dockSection, /heads\[next\]\?\.focus\(\)/, "focus moves between rows");
    assert.match(
      dockSection,
      /class="dock-section-body"[\s\S]{0,160}?:inert="!expanded \|\| undefined"/,
      "collapsed: the body hides and goes inert (display:none leaves the tab order)",
    );
    assert.doesNotMatch(dockSection, /v-show="expanded"/, "no hidden-but-focusable body");
  });
});