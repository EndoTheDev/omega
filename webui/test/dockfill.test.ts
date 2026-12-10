// omega webui: THE STACKED MEMBER WEARS THE PANE'S FILL, like the active tab does.
//
// Endo's bug report: with two views stacked in one pane the pane changed colour. The
// stacked member card kept the strip's raised fill (--z1-raised) while the active tab
// and the unstacked .pane painted the surface (--z1), so tab and pane parted at the
// seam. main.css:617-640 states the law they break: the strip RAISES one step off the
// surface and the ACTIVE tab IS the surface, "tab + panel read as one continuous
// surface".
//
// The node suite has no DOM, so the pin reads the stylesheet: the card and the pane must
// name the SAME background token, the active tab must name it too, the member body must
// stay transparent (it shows the card's fill), and no state of the card may carry a
// fill of its own. A later edit cannot split the two silently.
//
// Run: node --test test/dockfill.test.ts
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath, URL } from "node:url";

const sheet = readFileSync(
  fileURLToPath(new URL("../app/assets/css/main.css", import.meta.url)),
  "utf8",
).replace(/\/\*[\s\S]*?\*\//g, "");

interface Rule {
  selector: string;
  body: string;
}

/** every style rule in the sheet, selector text and declaration body */
const rules: Rule[] = [];
for (const m of sheet.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
  rules.push({ selector: m[1].trim(), body: m[2] });
}

/** the ONE rule whose selector is exactly this text (a split into two would be a finding) */
function rule(selector: string): string {
  const hits = rules.filter((r) => r.selector === selector);
  assert.equal(hits.length, 1, `one ${selector} rule in main.css (found ${hits.length})`);
  return hits[0].body;
}

/** the background value a rule declares, from `background` or `background-color` */
function fillOf(body: string): string | undefined {
  const values = [...body.matchAll(/(?:^|;)\s*background(?:-color)?\s*:\s*([^;]+);/g)].map(
    (m) => m[1].trim(),
  );
  return values.length ? values[values.length - 1] : undefined;
}

/** every rule that names .dock-section itself (never .dock-section-body and friends) */
function sectionRules(): Rule[] {
  return rules.filter((r) =>
    r.selector
      .split(",")
      .some((s) => /(^|[^-\w])\.dock-section(?![-\w])/.test(s)),
  );
}

describe("the stacked member card wears the unstacked pane's fill", () => {
  it("the card and the pane name the SAME background token", () => {
    const card = fillOf(rule(".dock-section"));
    const pane = fillOf(rule(".pane"));
    assert.ok(card, ".dock-section declares a fill");
    assert.ok(pane, ".pane declares a fill");
    assert.equal(card, pane, `the card's fill (${card}) is the pane's fill (${pane})`);
  });

  it("the active tab wears that same token - tab and card are one surface", () => {
    const pane = fillOf(rule(".pane"));
    const active = rules.filter((r) => r.selector === ".dock-tab.active");
    assert.ok(active.length >= 1, "the active tab's rules render");
    const fills = active.map((r) => fillOf(r.body)).filter((v) => v !== undefined);
    assert.deepEqual(fills, [pane], "the active tab's one fill is the pane's fill");
  });

  it("the member body stays transparent: it shows the card's fill, never a second one", () => {
    const body = rule(".dock-section .dock-content > .pane");
    const fills = [...body.matchAll(/(?:^|;)\s*background(?:-color)?\s*:\s*([^;]+);/g)].map(
      (m) => m[1].trim(),
    );
    assert.deepEqual(fills, ["transparent"], "exactly one fill declaration, and it is transparent");
  });

  it("the strip keeps the raised token - the raise belongs to the strip and the inactive tabs", () => {
    const stripFills = rules
      .filter((r) => r.selector === ".dock-tabbar")
      .map((r) => fillOf(r.body))
      .filter((v) => v !== undefined);
    assert.deepEqual(stripFills, ["var(--z1-raised)"], "every strip rule's fill is the raised step");
    assert.equal(fillOf(rule(".dock-tab")), undefined, "an inactive tab blends into the strip");
  });

  it("NO state of the card carries a fill of its own", () => {
    const card = fillOf(rule(".dock-section"));
    const stray = sectionRules()
      .filter((r) => r.selector !== ".dock-section")
      .map((r) => ({ selector: r.selector, fill: fillOf(r.body) }))
      // the member body's transparent fill is the mechanism (pinned above), not a stray;
      // the drop/insert carets are ::before/::after 2px markers, not the card's fill
      .filter((r) => r.fill !== undefined && r.fill !== "transparent" && !r.selector.includes("::"));
    assert.deepEqual(stray, [], "collapsed / dragging / outside / drop states paint no fill");
    // the header's own hover lift is the header's, on the overlay token, never the card's
    assert.equal(fillOf(rule(".stack-header:hover")), "var(--z2)", "hover lifts the header row only");
    assert.equal(
      fillOf(rule(".dock-section.dragging > .stack-header")),
      undefined,
      "a dragging member dims its row (opacity), it does not refill the card",
    );
    assert.equal(
      fillOf(rule(".dock-section.outside > .stack-header")),
      undefined,
      "an outside member dashes its row (outline), it does not refill the card",
    );
    assert.equal(card, "var(--z1)", "the one card fill is the surface token");
  });

  it("the two tokens stay APART in both themes, so the pin keeps meaning something", () => {
    const theme = (head: string): { z1: string; raised: string } => {
      const at = sheet.indexOf(head);
      assert.ok(at >= 0, `${head} renders`);
      const block = sheet.slice(at, sheet.indexOf("}", at));
      const z1 = block.match(/--z1:\s*([^;]+);/)?.[1].trim();
      const raised = block.match(/--z1-raised:\s*([^;]+);/)?.[1].trim();
      assert.ok(z1 && raised, `${head} declares both tokens`);
      return { z1, raised };
    };
    for (const head of [":root {", "html[data-theme='light'] {"]) {
      const { z1, raised } = theme(head);
      assert.notEqual(z1, raised, `${head}: the surface and the raised step are different fills`);
    }
  });
});
