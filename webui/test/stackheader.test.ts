// omega webui: THE MEMBER'S HEADER LIVES INSIDE ITS OWN CARD.
//
// One card per stacked member: the header is the card's top row, inside the card's border,
// the body sits directly under it, and ONE border wraps both. The stack's own
// header strip and its stand-in spacing are deleted, never kept beside the new shape. The
// header renders through the kit's StackHeader, whose empty seats keep their width so titles
// align down the stack. The card takes the unstacked pane's geometry: no side margin, the
// pane's own radius, the sash alone between two of them (it draws a grip line that is
// visible at rest).
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import {
  SECTION_MIN_PX,
  containerViews,
  dragSectionSash,
  findPane,
  makePane,
  makeSplit,
  sectionKeyOf,
  setSectionCollapsed,
  type DockNode,
  type DockPane,
  type DockSplit,
} from "../app/composables/dock.ts";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");
const read = (...p: string[]) => readFileSync(join(root, ...p), "utf8");

const section = read("webui", "app", "components", "DockSection.vue");
const pane = read("webui", "app", "components", "DockPane.vue");
const header = read("webui", "app", "components", "ui", "StackHeader.vue");
const sheet = read("webui", "app", "assets", "css", "main.css");

describe("one card per member, the header inside the card", () => {
  it("the member renders ONE card element, with the header nested inside its border", () => {
    const open = section.indexOf("<section");
    const close = section.lastIndexOf("</section>");
    const head = section.indexOf("<StackHeader");
    const body = section.indexOf('class="dock-section-body"');
    assert.ok(open >= 0 && close > open, "the member is a section element");
    assert.ok(head > open && head < close, "the header renders INSIDE the card element");
    assert.equal((section.match(/<StackHeader/g) ?? []).length, 1, "one header per member, never a second");
    assert.equal((section.match(/<section/g) ?? []).length, 1, "one card element per member");
    assert.ok(body > head && body < close, "the body sits under the header inside the same card");
    // the pane renders one DockSection per visible member: a member cannot skip its card
    assert.match(pane, /v-for="\(view, i\) in stackViews"[\s\S]*?<DockSection/, "one card per member");
  });

  it("no stack-level header strip survives: the markup is gone and the CSS block is deleted", () => {
    assert.doesNotMatch(section, /dock-section-head/, "the strip's markup is gone from the member");
    assert.doesNotMatch(sheet, /\.dock-section-head/, "the strip's CSS block is deleted");
    assert.doesNotMatch(
      sheet,
      /\.dock-pane > \.dock-stack\s*\{[^}]*padding-top/,
      "no stand-in padding: the first card tucks under the band like the pane's own card",
    );
  });

  it("ONE border wraps the header and the body", () => {
    assert.match(
      sheet,
      /\.dock-section\s*\{[^}]*border:\s*1px solid var\(--stroke\)/,
      "the card carries the standard 1px card border",
    );
    assert.match(
      sheet,
      /\.dock-section\s*\{[^}]*border-radius:\s*var\(--r-pane\)/,
      "the card's corner is the pane's corner: stacked and unstacked read as the same object",
    );
    assert.doesNotMatch(
      sheet,
      /\.dock-section\s*\{[^}]*border-radius:\s*var\(--r-card\)/,
      "no second radius token survives on a stacked member",
    );
    assert.doesNotMatch(sheet, /\.stack-header\s*\{[^}]*border-top/, "the old strip's telling top stroke is gone");
    // the view's own pane box is suppressed: a second border would break the one-card read
    assert.match(
      sheet,
      /\.dock-section \.dock-content > \.pane\s*\{[^}]*border:\s*0/,
      "the body draws no box of its own inside the card",
    );
  });

  it("a collapsed member is its header row alone", () => {
    assert.match(sheet, /\.dock-section\.collapsed\s*\{[^}]*flex:\s*0 0 auto/, "the card shrinks to its row");
    assert.match(sheet, /\.dock-section\.collapsed\s*\{[^}]*min-height:\s*0/, "no body floor survives the collapse");
    assert.match(
      sheet,
      /\.dock-section\.collapsed > \.stack-header\s*\{[^}]*border-bottom:\s*0/,
      "the row drops its divider inside a collapsed card: the card's border is the foot, so one stroke, not two",
    );
    assert.match(header, /:class="\{ closed: !expanded \}"/, "the header's chevron reads the collapse state");
  });

  it("the card sits on the pane's own edges: no inset, the sash alone is the gap", () => {
    assert.match(
      sheet,
      /\.dock-pane > \.dock-stack\s*\{[^}]*padding:\s*0;/,
      "the stack pads nothing of its own",
    );
    assert.match(
      sheet,
      /\.dock-pane > \.dock-stack\s*\{[^}]*margin-top:\s*calc\(-1 \* var\(--r-pane\)\)/,
      "the first card tucks the pane's own 8px under the band",
    );
    assert.match(
      sheet,
      /\.dock-section\s*\{[^}]*margin:\s*0;/,
      "the card carries no inset: its left and right edges sit where the pane's edges sit",
    );
    assert.match(
      sheet,
      /\.stack-header\s*\{[^}]*padding:\s*0\s+8px/,
      "the row's content lands on the pane's content x: 8px inside the card's 1px border",
    );
    assert.match(sheet, /\.dock-sash\s*\{[^}]*height:\s*10px/, "the sash alone is the gap between two cards");
  });
});

describe("the kit header template", () => {
  it("renders every seat as a slot: chevron, icon, title, lead and actions", () => {
    for (const seat of ["chevron", "icon", "title", "lead", "actions"]) {
      assert.match(header, new RegExp(`<slot name="${seat}"`), `the ${seat} seat is a slot`);
    }
    assert.match(header, /class="stack-header"/, "the template's own root class");
    // literal-free: tokens and classes, never an inline style or a raw color
    assert.doesNotMatch(header, /style="/, "no inline style literal");
    assert.doesNotMatch(header, /#[0-9a-f]{3,8}\b/i, "no raw color literal");
  });

  it("an absent icon keeps the title's x position (the empty-slot space rule)", () => {
    assert.match(
      sheet,
      /\.stack-header-icon\s*\{[^}]*width:\s*14px/,
      "the icon column holds its width with no glyph",
    );
    assert.match(
      sheet,
      /\.stack-header-chevron\s*\{[^}]*width:\s*14px/,
      "the chevron column holds its width too",
    );
    // the seats render every time: no seat is behind a v-if, so an iconless member's row
    // never collapses a column
    const seated = header.match(/class="stack-header-(chevron|icon|title|lead|actions)"/g) ?? [];
    assert.equal(seated.length, 5, "all five seats render on every member");
    assert.doesNotMatch(header, /v-if/, "no seat is conditional");
  });

  it("the chevron is the collapse door and the title is the row's accessible name", () => {
    const toggle = header.match(/<button[\s\S]*?class="stack-header-toggle"[\s\S]*?<\/button>/)?.[0] ?? "";
    assert.ok(toggle.length > 0, "the row renders a real button");
    assert.match(toggle, /type="button"/, "Enter and Space fire its click natively");
    assert.match(toggle, /:aria-expanded="expanded"/, "it reports the open state");
    assert.match(toggle, /:aria-controls="controls"/, "it names the body it controls");
    assert.match(toggle, /:aria-label="label"/, "the view's title is its accessible name");
    assert.match(toggle, /@click="\$emit\('toggle'\)"/, "the click is the toggle intent");
    assert.match(section, /@toggle="toggle"/, "the member hands that intent up");
  });
});

describe("the sash between two cards", () => {
  /** files hosting tools + git beside the chat: the canonical two-sided stack. */
  function stack(): { tree: DockSplit; pane: DockPane } {
    const host = makePane("files");
    host.tabs = [{ component: "files", members: [{ component: "tools" }, { component: "git" }] }];
    return { tree: makeSplit("row", [host, makePane("chat")]), pane: host };
  }
  const weights = (t: DockNode, paneId: string): Record<string, number> | undefined =>
    findPane(t, paneId)!.tabs[0]!.sizes;
  const keyOf = (t: DockNode, paneId: string, index: number): string =>
    sectionKeyOf(containerViews(findPane(t, paneId)!.tabs[0]!)[index]!);

  it("trades height between adjacent cards only", () => {
    const { tree, pane: host } = stack();
    const out = dragSectionSash(tree, host.id, 0, 0, [200, 150, 100], 40);
    const w = weights(out, host.id)!;
    assert.equal(w[keyOf(tree, host.id, 0)], 240, "the card above took the drag");
    assert.equal(w[keyOf(tree, host.id, 1)], 110, "the card below paid it");
    assert.equal(w[keyOf(tree, host.id, 2)], 100, "the far member never moved");
  });

  it("a collapsed card is a fixed bar: the sash beside it moves the two open cards", () => {
    const { tree, pane: host } = stack();
    const collapsed = setSectionCollapsed(tree, host.id, 0, keyOf(tree, host.id, 1), true);
    const out = dragSectionSash(collapsed, host.id, 0, 0, [200, 28, 100], 30);
    const w = weights(out, host.id)!;
    assert.equal(w[keyOf(tree, host.id, 0)], 230, "the open card above the bar took the drag");
    assert.equal(w[keyOf(tree, host.id, 2)], 70, "the open card below it paid");
    assert.equal(keyOf(tree, host.id, 1) in w, false, "the collapsed card writes no size");
    assert.ok(SECTION_MIN_PX > 0, "the expanded floor the sash clamps to");
  });

  it("the sash is drawn between adjacent cards, with a grip visible at rest", () => {
    assert.match(
      pane,
      /v-if="i < stackViews\.length - 1"[\s\S]{0,200}?class="dock-sash"/,
      "a sash sits between two cards, never trailing",
    );
    assert.match(sheet, /\.dock-sash\s*\{[^}]*height:\s*10px/, "the sash band");
    assert.match(
      sheet,
      /\.dock-sash::before\s*\{[^}]*background:\s*var\(--stroke\)/,
      "the grip line is visible at rest",
    );
    assert.match(
      sheet,
      /\.dock-sash:hover::before,[\s\S]{0,80}?background:\s*var\(--accent\)/,
      "and brightens under the pointer",
    );
  });
});
