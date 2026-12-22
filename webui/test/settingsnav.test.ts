// omega webui: unit tests for the settings ONE-DOCUMENT pane.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import type { SettingGroup, SettingKnob } from "../app/composables/omega.ts";
import { filterSettingGroups } from "../app/composables/omega.ts";
import { dockTabMenuItems } from "../app/composables/dockables.ts";
import {
  COMMON_CATEGORY,
  GENERAL_SUBGROUP,
  KNOB_SUBGROUPS,
  MODULE_PAGES,
  NAV_STORAGE_KEY,
  OMEGA_GROUPS,
  SENDS_CATEGORY,
  SETTINGS_SECTION_PARAM,
  SUBGROUP_LABELS,
  SURFACE_BACKEND,
  SURFACE_FRONTEND,
  SURFACE_SENDS,
  TECH_INFO_STORAGE_KEY,
  anchorSelection,
  buildNav,
  categoryCount,
  categorySurface,
  clampEndFollow,
  clampedRange,
  columnHits,
  documentFor,
  expandedCategoryIds,
  groupPages,
  groupSelection,
  knobSubgroup,
  matchingCategoryIds,
  moduleColumn,
  moduleLives,
  modulePageIds,
  moduleSelection,
  pagePlace,
  paneScrollIsUser,
  paneScrollOwns,
  paneScrollSettle,
  paneScrollSettled,
  parsePick,
  parseSelection,
  parseSettingsSection,
  parseTechInfo,
  resolvePick,
  resolveSelection,
  sectionFilter,
  selectionId,
  selectionLost,
  sendsNavCategory,
  spyAnchorMayWrite,
  spyTargetIds,
  subgroupLabel,
  techInfoValue,
  withSettingsSection,
  withSubgroups,
  buildSpyTargets,
  targetSection,
  type PaneScrollState,
  type SpyAnchorTrace,
  type SpyNodeLike,
} from "../app/components/settings/settingsNav.ts";

// fixtures ----------------------------------------------------------

const knob = (
  key: string,
  label: string,
  value: unknown = "",
  extra: Partial<SettingKnob> = {},
): SettingKnob => ({ key, label, type: "text", value, ...extra });

const group = (key: string, label: string, knobs: SettingKnob[]): SettingGroup => ({
  key,
  label,
  knobs,
});

// a provider domain with two declared children (providers, models).
const providerGroup = () =>
  group("provider", "provider", [
    knob("provider.instances", "provider instances", []),
    knob("provider.model_name", "model name", "glm-5.3"),
  ]);

// every knob of this domain is undeclared -> one implicit "general" child
const logGroup = () =>
  group("unknown", "unknown", [
    knob("custom.one", "one knob", "x"),
    knob("custom.two", "another knob", "y"),
  ]);

const commonGroup = () =>
  group(COMMON_CATEGORY, "Commonly Used", [knob("provider.model_name", "model name", "glm-5.3")]);

// the nesting DATA --------------------------------------------------

test("the table is data per knob, never a derivation from the key", () => {
  assert.equal(knobSubgroup("chat.theme"), "appearance");
  assert.equal(knobSubgroup("chat.color_mode"), "appearance");
  assert.equal(knobSubgroup("provider.model_name"), "models");
  assert.equal(knobSubgroup("provider.instances"), "providers");
  assert.equal(knobSubgroup("totally.undeclared"), GENERAL_SUBGROUP);
  // and the lookup is NOT "first path segment" or any other key spelling
  assert.notEqual(knobSubgroup("provider.model_name"), "provider");
});

test("every declared child has a display label (no blank nav row)", () => {
  const declared = new Set(Object.values(KNOB_SUBGROUPS));
  for (const id of declared) {
    const label = subgroupLabel(id);
    assert.equal(typeof label, "string");
    assert.ok(label.length > 0, `child ${id} renders a non-empty label`);
    assert.equal(SUBGROUP_LABELS[id], label, `${id} is labelled by the table, not by the id`);
  }
});

test("withSubgroups stamps every knob and never mutates the caller", () => {
  const groups = [providerGroup(), logGroup()];
  const stamped = withSubgroups(groups);
  assert.equal(stamped[0].knobs[0].subgroup, "providers");
  assert.equal(stamped[0].knobs[1].subgroup, "models");
  assert.equal(stamped[1].knobs[1].subgroup, GENERAL_SUBGROUP);
  assert.equal(groups[0].knobs[0].subgroup, undefined, "the input stays untouched");
});

// the two-level tree ------------------------------------------------

test("buildNav derives parents with their children underneath", () => {
  const nav = buildNav(withSubgroups([providerGroup()]));
  assert.equal(nav.length, 1);
  assert.equal(nav[0].id, "provider");
  assert.deepEqual(nav[0].subgroups.map((s) => s.id), ["providers", "models"]);
  assert.deepEqual(nav[0].subgroups[0].knobs.map((k) => k.key), [
    "provider.instances",
  ]);
  assert.equal(nav[0].knobs.length, 2, "the parent still owns every knob");
});

test("an undeclared domain collapses to ONE implicit general child", () => {
  const nav = buildNav(withSubgroups([logGroup()]));
  assert.equal(nav[0].subgroups.length, 1);
  assert.equal(nav[0].subgroups[0].id, GENERAL_SUBGROUP);
  assert.equal(nav[0].subgroups[0].knobs.length, 2);
});

test("general is pinned FIRST among a domain's children (ruling 3)", () => {
  const mixed = group("provider", "provider", [
    knob("provider.model_name", "model name"), // models
    knob("totally.undeclared", "unclassified"), // general
    knob("provider.instances", "instances"), // providers
  ]);
  const nav = buildNav(withSubgroups([mixed]));
  assert.deepEqual(nav[0].subgroups.map((s) => s.id), [
    GENERAL_SUBGROUP,
    "models",
    "providers",
  ]);
});

test("empty categories never enter the nav (ruling 14)", () => {
  const nav = buildNav(withSubgroups([group("store", "store", [])]));
  assert.deepEqual(nav, []);
});

test("Commonly Used is a virtual FLAT top category", () => {
  const nav = buildNav(withSubgroups([commonGroup(), providerGroup()]));
  assert.equal(nav[0].id, COMMON_CATEGORY);
  assert.equal(nav[0].flat, true);
  assert.deepEqual(nav[0].subgroups, [], "curated knobs never nest across domains");
  assert.equal(nav[1].id, "provider");
});

// the ONE document --------------------------------------------------

test("the document carries EVERY category, in nav order, with no selection", () => {
  const nav = buildNav(withSubgroups([commonGroup(), providerGroup(), logGroup()]));
  const doc = documentFor(nav);
  assert.deepEqual(
    doc.map((section) => section.id),
    nav.map((category) => category.id),
    "one section per category, same order as the nav",
  );
  assert.equal(doc[0].id, COMMON_CATEGORY, "the curated category leads");
  assert.equal(doc[1].id, "provider");
  assert.equal(doc[2].id, "unknown");
  const rendered = doc.reduce((n, section) => n + section.count, 0);
  const total = nav.reduce((n, category) => n + category.knobs.length, 0);
  assert.equal(rendered, total, "no category is dropped from the one page");
});

test("a multi-child domain renders its children as headed blocks", () => {
  const nav = buildNav(withSubgroups([providerGroup()]));
  const section = documentFor(nav)[0];
  assert.equal(section.id, "provider");
  assert.equal(section.count, 2);
  assert.deepEqual(section.blocks.map((block) => block.id), [
    "provider/providers",
    "provider/models",
  ]);
  assert.ok(section.blocks.every((block) => block.heading), "each block names itself");
  assert.equal(selectionId("provider", "models"), "provider/models");
});

test("a flat or one-child domain renders ONE unheaded block", () => {
  const nav = buildNav(withSubgroups([logGroup(), commonGroup()]));
  const doc = documentFor(nav);
  assert.equal(doc[0].blocks.length, 1, "one implicit child: no duplicate heading");
  assert.equal(doc[0].blocks[0].heading, false);
  assert.equal(doc[0].blocks[0].id, "unknown", "the block answers to the category id");
  const common = doc.find((section) => section.id === COMMON_CATEGORY);
  assert.ok(common !== undefined);
  assert.equal(common.blocks[0].heading, false, "the curated list stays flat");
});

test("a live query filters the document IN PLACE and drops emptied sections", () => {
  const nav = buildNav(withSubgroups([commonGroup(), providerGroup(), logGroup()]));
  const hits = new Set(["provider.model_name", "custom.one"]);
  const doc = documentFor(nav, { hits });
  assert.deepEqual(doc.map((section) => section.id), ["provider", "unknown"]);
  assert.equal(
    doc.reduce((n, section) => n + section.count, 0),
    2,
    "each hit renders ONCE, under the domain that owns it",
  );
  // the curated category is a VIEW of other domains' knobs.
  assert.ok(!doc.some((section) => section.id === COMMON_CATEGORY));
});

test("a hit inside a category keeps only that category's surviving block", () => {
  const nav = buildNav(withSubgroups([providerGroup()]));
  const doc = documentFor(nav, { hits: new Set(["provider.model_name"]) });
  assert.equal(doc.length, 1);
  assert.deepEqual(doc[0].blocks.map((block) => block.id), ["provider/models"]);
  assert.equal(doc[0].count, 1);
});

test("an empty hit set is the empty state, never 'everything'", () => {
  const nav = buildNav(withSubgroups([providerGroup()]));
  assert.deepEqual(documentFor(nav, { hits: new Set() }), []);
  // null means NO query is live
  assert.equal(documentFor(nav, { hits: null }).length, 1);
  assert.equal(documentFor(nav, { hits: null })[0].count, 2);
});

test("modified-only filters the WHOLE document, not one category", () => {
  const nav = buildNav(withSubgroups([providerGroup(), logGroup()]));
  const isModified = (k: SettingKnob) =>
    k.key === "provider.model_name" || k.key === "custom.two";
  const doc = documentFor(nav, { modifiedOnly: true, isModified });
  assert.deepEqual(
    doc.map((section) => section.id),
    ["provider", "unknown"],
    "both categories survive - the switch used to narrow one category at a time",
  );
  assert.equal(doc.reduce((n, section) => n + section.count, 0), 2);
  // the switch is inert without the predicate (never drops silently)
  assert.deepEqual(documentFor(nav, { modifiedOnly: true }), []);
});

test("modified-only intersects with the query", () => {
  const nav = buildNav(withSubgroups([providerGroup(), logGroup()]));
  const hits = new Set(["provider.model_name", "custom.one"]);
  const isModified = (k: SettingKnob) => k.key === "custom.one";
  const doc = documentFor(nav, { hits, modifiedOnly: true, isModified });
  assert.deepEqual(doc.map((section) => section.id), ["unknown"]);
  assert.equal(doc[0].count, 1);
});

test("spyTargetIds lists each section then its blocks, in document order", () => {
  const nav = buildNav(withSubgroups([commonGroup(), providerGroup()]));
  const doc = documentFor(nav);
  assert.deepEqual(spyTargetIds(doc), [
    COMMON_CATEGORY,
    "provider",
    "provider/providers",
    "provider/models",
  ]);
});

// the SECTION FILTER --------------------------------- Part 1. Commonly Used is a
// section like any other - selecting it narrows to the curated group, never back to the
// all-view.

test("the filter is the selected CATEGORY - and Commonly Used is one too", () => {
  assert.equal(sectionFilter(null, false), null, "nothing selected = the all-view");
  assert.equal(sectionFilter("provider", false), "provider");
  assert.equal(
    sectionFilter("provider/models", false),
    "provider",
    "a subsection narrows to its CATEGORY, which renders that block",
  );
  assert.equal(
    sectionFilter(COMMON_CATEGORY, false),
    COMMON_CATEGORY,
    "Commonly Used is a SECTION, not the all-view - it filters to its own curated key",
  );
  assert.equal(COMMON_CATEGORY, "common", "the curated key the filter hands back");
  assert.equal(
    sectionFilter("provider/models", true),
    null,
    "a live query stands the selection down - search is global",
  );
  assert.equal(
    sectionFilter(COMMON_CATEGORY, true),
    null,
    "and a query stands the curated selection down the same way",
  );
});

test("selecting Commonly Used renders ONLY the curated section", () => {
  const nav = buildNav(withSubgroups([commonGroup(), providerGroup(), logGroup()]));
  const doc = documentFor(nav, { only: sectionFilter(COMMON_CATEGORY, false) });
  assert.deepEqual(
    doc.map((section) => section.id),
    [COMMON_CATEGORY],
    "one section on screen - the curated group, nothing else",
  );
  assert.equal(doc[0].count, 1, "every curated knob is shown");
  assert.equal(doc[0].blocks.length, 1);
  assert.equal(doc[0].blocks[0].id, COMMON_CATEGORY, "its flat list answers to its own id");
  assert.deepEqual(spyTargetIds(doc), [COMMON_CATEGORY], "the spy has one target");
});

test("a selected section shows its rows and hides every other section", () => {
  const nav = buildNav(withSubgroups([commonGroup(), providerGroup(), logGroup()]));
  const all = documentFor(nav);
  assert.equal(all.length, 3, "the all-view really is every category");
  const doc = documentFor(nav, { only: sectionFilter("provider", false) });
  assert.deepEqual(
    doc.map((section) => section.id),
    ["provider"],
    "only the selected category survives",
  );
  assert.deepEqual(
    doc[0].blocks.map((block) => block.id),
    ["provider/providers", "provider/models"],
    "its subsections render with it",
  );
  assert.equal(
    doc[0].count,
    2,
    "every row of the section is shown - the filter hides SECTIONS, never rows",
  );
  assert.deepEqual(spyTargetIds(doc), [
    "provider",
    "provider/providers",
    "provider/models",
  ]);
});

test("a subsection selection filters to its CATEGORY (a block is not a section)", () => {
  const nav = buildNav(withSubgroups([providerGroup(), logGroup()]));
  const doc = documentFor(nav, { only: sectionFilter("provider/models", false) });
  assert.deepEqual(doc.map((section) => section.id), ["provider"]);
  assert.equal(doc[0].count, 2, "the whole category, not just the clicked child");
});

test("a search query OVERRIDES the section filter, and clearing it gives the filter back", () => {
  const nav = buildNav(withSubgroups([commonGroup(), providerGroup(), logGroup()]));
  const hits = new Set(["provider.model_name", "custom.one"]);
  // the pane's own composition: sectionFilter returns null while a query is up
  const searched = documentFor(nav, {
    hits,
    only: sectionFilter("provider", true),
  });
  assert.deepEqual(
    searched.map((section) => section.id),
    ["provider", "unknown"],
    "a live query matches EVERY section, not the selected one",
  );
  // a caller that forgets cannot filter a live query either.
  assert.deepEqual(
    documentFor(nav, { hits, only: "provider" }).map((section) => section.id),
    ["provider", "unknown"],
    "the builder ignores the filter under a live query",
  );
  const cleared = documentFor(nav, {
    hits: null,
    only: sectionFilter("provider", false),
  });
  assert.deepEqual(cleared.map((section) => section.id), ["provider"]);
});

test("modified-only still intersects the filtered section", () => {
  const nav = buildNav(withSubgroups([providerGroup(), logGroup()]));
  const isModified = (k: SettingKnob) =>
    k.key === "provider.model_name" || k.key === "custom.two";
  const doc = documentFor(nav, {
    modifiedOnly: true,
    isModified,
    only: "provider",
  });
  assert.deepEqual(doc.map((section) => section.id), ["provider"]);
  assert.equal(doc[0].count, 1, "the section shrinks to its modified rows");
});

test("the in-app URL carries the selected section on the query axis", () => {
  assert.equal(SETTINGS_SECTION_PARAM, "settings");
  // the PATH keeps owning the focused chat session, so a section rides the query.
  assert.equal(withSettingsSection("/", "provider"), "/?settings=provider");
  assert.equal(
    withSettingsSection("/chat/abc123", "provider/models"),
    "/chat/abc123?settings=provider/models",
    "the chat path survives, and a two-level id stays readable",
  );
  assert.equal(
    withSettingsSection("/chat/abc123?settings=provider/models", null),
    "/chat/abc123",
    "a deselect leaves NO stale section in the URL",
  );
  assert.equal(
    withSettingsSection("/?a=1&settings=dock&b=2", "store"),
    "/?a=1&b=2&settings=store",
    "other parameters survive the rewrite",
  );
  assert.equal(parseSettingsSection("/?settings=provider%2Fmodels"), "provider/models");
  assert.equal(parseSettingsSection("/chat/abc?settings=dock"), "dock");
  assert.equal(parseSettingsSection("/chat/abc"), null, "no parameter is no section");
  assert.equal(
    parseSettingsSection("/?settings="),
    null,
    "a blank value is a deselect that leaked into a bookmark, never a section named ''",
  );
  assert.equal(parseSettingsSection("/?other=1"), null);
});

test("a deep link lands pre-filtered: URL -> selection -> filter -> document", () => {
  const nav = buildNav(
    withSubgroups([
      commonGroup(),
      providerGroup(),
      logGroup(),
      group("dock", "dock", [knob("dock.bottom_width", "bottom panel width", "aligned")]),
    ]),
  );
  const href = "/chat/abc123?settings=provider/models";
  const id = parseSettingsSection(href);
  assert.equal(id, "provider/models", "the URL names the section");
  const resolved = resolveSelection(nav, id as string);
  assert.ok(resolved, "the id resolves against the LIVE nav");
  // the pane's opening selection is the nav's own id.
  const opening = selectionId(resolved!.category.id, resolved!.subgroup?.id ?? null);
  assert.equal(opening, "provider/models");
  const doc = documentFor(nav, { only: sectionFilter(opening, false) });
  assert.deepEqual(
    doc.map((section) => section.id),
    ["provider"],
    "the deep link opens the pane pre-filtered, not merely scrolled",
  );
  assert.equal(doc.length, 1, "the other categories are NOT rendered");
  assert.equal(resolveSelection(nav, "retired"), null);
  assert.equal(documentFor(nav, { only: sectionFilter(null, false) }).length, nav.length);
});

test("the pane picks a group, a module or a page, reads and writes the URL", () => {
  assert.match(navSource, /export function parsePick\(/, "the pick rule lives in the pure module");
  assert.match(navSource, /export function resolvePick\(/, "a remembered/deep-linked pick resolves against the live column");
  assert.match(tab, /const pick = computed\(\(\) => parsePick\(selection\.value\)\)/);
  assert.match(tab, /function pickGroup\(id: string\) \{\s*choose\(groupSelection\(id\)\);/);
  assert.match(tab, /function pickModule\(name: string\) \{\s*choose\(moduleSelection\(name\)\);/);
  assert.match(tab, /function pickPage\(id: string\) \{\s*choose\(id\);/);
  assert.match(
    tab,
    /function choose\(id: string\) \{[\s\S]{0,200}persistAnchor\(id\);[\s\S]{0,200}writeUrlSection\(id\);/,
    "a pick is remembered as the anchor and written into the URL",
  );
  assert.match(
    tab,
    /documentFor\(nav\.value, \{[\s\S]{0,200}only,/,
    "the document is built for the picked page or the module's pages",
  );
  assert.match(
    tab,
    /if \(p\.kind === "module"\) return modulePageIds\(p\.id, nav\.value\);/,
    "a module's options are its own pages",
  );
  assert.match(
    tab,
    /history\.replaceState\([\s\S]{0,80}withSettingsSection\(window\.location\.href, section\)/,
    "replaceState only - the app never grows the history stack",
  );
  assert.match(
    tab,
    /const fromUrl = urlSectionSelection\(\);[\s\S]{0,200}selection\.value = fromUrl;/,
    "a URL pick opens the page directly - the user named it",
  );
  assert.match(
    tab,
    /const id = parseSettingsSection\(window\.location\.href\);/,
    "the live URL is the source of the deep link",
  );
});

test("a palette jump opens its pick through the live column", () => {
  assert.match(
    tab,
    /function applyJump\(\): boolean \{[\s\S]{0,200}const resolved = resolvePick\(nav\.value, id\);/,
    "the command's request resolves against the live nav and column",
  );
  assert.match(
    navSource,
    /if \(pick\.kind === "group"\)\s*return OMEGA_GROUPS\.some/,
    "a group pick must name one of the four groups",
  );
  assert.match(navSource, /if \(pick\.kind === "module"\) return pick\.id !== "" \? \(selection as string\) : null;/);
});

// the nav's grey-out set -------------------------------------------

test("matchingCategoryIds answers exactly the categories with a survivor", () => {
  const nav = buildNav(withSubgroups([commonGroup(), providerGroup(), logGroup()]));
  assert.deepEqual(
    [...matchingCategoryIds(nav, { hits: new Set(["custom.one"]) })],
    ["unknown"],
  );
  assert.deepEqual(
    [...matchingCategoryIds(nav, {})].sort(),
    [COMMON_CATEGORY, "unknown", "provider"].sort(),
  );
  assert.deepEqual(
    [...matchingCategoryIds(nav, { modifiedOnly: true, isModified: (k) => k.key === "provider.instances" })],
    ["provider"],
  );
});

// the anchor ----------------

test("selection ids round-trip, one level or two", () => {
  assert.equal(selectionId("provider"), "provider");
  assert.equal(selectionId("provider", "models"), "provider/models");
  assert.deepEqual(parseSelection("provider"), { category: "provider", subgroup: null });
  assert.deepEqual(parseSelection("provider/models"), {
    category: "provider",
    subgroup: "models",
  });
});

test("resolveSelection tolerates a vanished category and a vanished child", () => {
  const nav = buildNav(withSubgroups([providerGroup(), commonGroup()]));
  assert.equal(resolveSelection(nav, "gone"), null);
  assert.equal(resolveSelection(nav, "provider/gone")?.subgroup, null);
  assert.equal(resolveSelection(nav, "provider/gone")?.category.id, "provider");
});

test("anchorSelection restores only what the live nav still carries", () => {
  const nav = buildNav(withSubgroups([commonGroup(), providerGroup()]));
  assert.equal(anchorSelection(nav, "provider"), "provider");
  assert.equal(anchorSelection(nav, "provider/models"), "provider/models");
  // NO anchor - the opening state, and what a DESELECT persists - never invents.
  assert.equal(anchorSelection(nav, null), null);
  assert.equal(anchorSelection(nav, ""), null);
  assert.equal(anchorSelection(nav, "unmounted-domain"), null);
  // a child the nav dropped normalises to its category - a stale id is never.
  assert.equal(anchorSelection(nav, "provider/removed-child"), "provider");
  assert.equal(NAV_STORAGE_KEY, "omega.settings-category", "the key survives the model change");
});

// spy target RESOLUTION in the document ------------- A flat (or one-child). The
// resolution must hand that id to the SECTION - the box that owns the sticky heading -
// or a jump lands the block at y=0, hidden behind that heading, and the clamp measures
// the block instead of the section.

type FakeNode = SpyNodeLike & {
  readonly classes: readonly string[];
  readonly dataset: { readonly section?: string };
  readonly parent: FakeNode | null;
};

function fakeNode(
  classes: string[],
  section?: string,
  parent: FakeNode | null = null,
): FakeNode {
  const node: FakeNode = {
    classes,
    parent, // closest() walks this chain, exactly as a real element's ancestry
    dataset: section === undefined ? {} : { section },
    closest(selector: string) {
      if (selector !== ".settings-category")
        throw new Error(`unexpected selector ${selector}`);
      let cur: FakeNode | null = node;
      while (cur && !cur.classes.includes("settings-category")) cur = cur.parent;
      return cur;
    },
  };
  return node;
}

function fakeRoot(nodes: FakeNode[]) {
  return {
    querySelectorAll(selector: string): FakeNode[] {
      const match = /^\.([\w-]+)\[data-section\]$/.exec(selector);
      if (!match) throw new Error(`unexpected selector ${selector}`);
      const cls = match[1];
      return nodes.filter(
        (node) => node.classes.includes(cls) && node.dataset.section !== undefined,
      );
    },
  };
}

test("a flat category's repeated data-section id resolves to the SECTION, never its block", () => {
  // DOM order exactly as the pane paints it: the section, then its one block
  const common = fakeNode(["settings-category"], "common");
  const commonBlock = fakeNode(["settings-block"], "common", common);
  const provider = fakeNode(["settings-category"], "provider");
  const models = fakeNode(["settings-block"], "provider/models", provider);
  const store = fakeNode(["settings-category"], "store");
  const storeBlock = fakeNode(["settings-block"], "store", store);
  const pane = fakeRoot([common, commonBlock, provider, models, store, storeBlock]);

  const targets = buildSpyTargets<FakeNode>(pane);
  assert.equal(targets.get("common"), common, "the flat category's id belongs to its SECTION");
  assert.equal(targets.get("store"), store, "and so does a one-child category's id");
  assert.equal(targets.get("provider"), provider, "a multi-child category answers for itself");
  assert.equal(
    targets.get("provider/models"),
    models,
    "a genuinely distinct block still answers for itself",
  );
  assert.equal(targets.size, 4, "the duplicate id never adds a second entry");

  // the jump's clear: a section target IS its own section, so it subtracts no heading.
  const sectionTarget = targets.get("common")!;
  assert.equal(targetSection(sectionTarget), sectionTarget, "a section target resolves to itself");
  assert.equal(
    sectionTarget !== targetSection(sectionTarget),
    false,
    "isBlock is false for a section target",
  );

  const blockTarget = targets.get("provider/models")!;
  assert.equal(targetSection(blockTarget), provider, "a block target resolves to its section");
  assert.equal(
    blockTarget !== targetSection(blockTarget),
    true,
    "isBlock is true for a block target",
  );
});

// the pane's SOURCE pins -------------------------------------------

const root = fileURLToPath(new URL("..", import.meta.url));
const read = (rel: string) => readFileSync(`${root}/${rel}`, "utf8");
const tab = read("app/components/settings/SettingsTab.vue");
const navSource = read("app/components/settings/settingsNav.ts");
const modules = read("app/components/settings/ModulesSection.vue");
const dockPane = read("app/components/DockPane.vue");

// the registry's module names (buildPlugins in cmd/omega/main.go: the 22 capsules)
const REGISTRY_MODULES = [
  "agent-loop",
  "agents",
  "browser",
  "compactor",
  "cron",
  "delegate",
  "developer",
  "files",
  "kanban",
  "mcp",
  "memory",
  "notifications",
  "observability",
  "prompt",
  "provider",
  "server",
  "skills",
  "store",
  "terminal",
  "tools",
  "trust",
  "web",
];

test("the column names the four omega groups and every module of the registry once", () => {
  assert.deepEqual(
    OMEGA_GROUPS.map((g) => g.label),
    ["Updates", "Data", "Safety", "System"],
    "the four groups of omega, in order",
  );
  assert.ok(OMEGA_GROUPS.every((g) => g.line.trim().length > 0), "each group carries its true line");
  const rows = REGISTRY_MODULES.map((name) => ({
    name,
    state: "mounted",
    toggleable: !["agent-loop", "notifications", "observability", "prompt", "provider", "server"].includes(name),
  }));
  const column = moduleColumn(rows);
  assert.equal(new Set(column.map((r) => r.name)).size, REGISTRY_MODULES.length, "each module name once");
  assert.deepEqual(
    [...column.map((r) => r.name)].sort(),
    [...REGISTRY_MODULES].sort(),
    "every module of the registry is in the column",
  );
  // the column is fed by GET /modules through the shared store, never a second list
  assert.match(tab, /const moduleColumn = computed<ModuleColumnRow\[\]>\(\(\) =>\s*sortModuleRows\(moduleRows\.value\)/, "the column rows come from the module store in the server order");
  assert.match(tab, /v-for="row in moduleColumn"/, "the column renders every row");
  assert.match(tab, /:data-module="row\.name"/, "each row names its wire module");
  assert.match(tab, /<span class="settings-nav-label">\{\{ row\.label \}\}<\/span>/, "the row shows the module name");
  assert.match(tab, /<TogglePill[\s\S]{0,320}class="module-toggle"/, "a switchable row shows its switch");
  assert.match(tab, /v-else\s+class="module-alwayson"[\s\S]{0,120}>always on<\/span>/, "an always-on row shows 'always on' in place of a switch");
});

test("the module column order: always-on on top, each part alphabetical, a switched-off row stays in place", () => {
  const rows = [
    { name: "zeta", toggleable: true, state: "mounted" },
    { name: "provider", toggleable: false, state: "mounted" },
    { name: "alpha", toggleable: true, state: "mounted" },
    { name: "agent-loop", toggleable: false, state: "mounted" },
    { name: "beta", toggleable: true, state: "disabled" },
    { name: "notifications", toggleable: false, state: "mounted" },
  ];
  const column = moduleColumn(rows);
  assert.deepEqual(
    column.map((r) => r.name),
    ["agent-loop", "notifications", "provider", "alpha", "beta", "zeta"],
    "always-on block first, then switchable, each name-ascending by code point",
  );
  // the switched-off row did not move
  assert.equal(column[4]!.name, "beta");
  assert.equal(column[4]!.state, "disabled");
  // every always-on row stands above every switchable row
  const firstSwitchable = column.findIndex((r) => r.toggleable);
  assert.ok(
    column.slice(0, firstSwitchable).every((r) => !r.toggleable) &&
      column.slice(firstSwitchable).every((r) => r.toggleable),
    "no always-on row below a switchable row",
  );
});

test("Technical info defaults off, is remembered, and hides the tools/commands lines and always-on chips", () => {
  assert.equal(TECH_INFO_STORAGE_KEY, "omega.settings-technical");
  assert.equal(parseTechInfo(null), false, "off by default");
  assert.equal(parseTechInfo("0"), false);
  assert.equal(parseTechInfo("1"), true);
  assert.equal(parseTechInfo("true"), true);
  assert.equal(techInfoValue(true), "1");
  assert.equal(techInfoValue(false), "0");
  // the pane reads the remembered state at setup and writes it back on the switch
  assert.match(tab, /const technicalInfo = ref\(readTechnicalInfo\(\)\)/, "the switch opens on the remembered state");
  assert.match(tab, /return parseTechInfo\(localStorage\.getItem\(TECH_INFO_STORAGE_KEY\)\)/, "the stored state is the one source");
  assert.match(
    tab,
    /localStorage\.setItem\(TECH_INFO_STORAGE_KEY, techInfoValue\(technicalInfo\.value\)\)/,
    "the switch writes its state back",
  );
  assert.match(tab, /class="settings-tech-toggle"[\s\S]{0,220}:state="technicalInfo"/, "the switch sits at the top of the page");
  assert.match(tab, /<ModulesSection[\s\S]{0,120}:technical="technicalInfo"/, "the Modules page reads the switch");
  // off hides the lines about tools and commands and the always-on chips; on shows them as today
  assert.match(modules, /const technicalOn = computed\(\(\) => props\.technical === true\)/);
  assert.match(modules, /v-if="technicalOn" class="extensions-summary"/);
  assert.match(modules, /v-if="technicalOn"\s+class="extension-meta"/);
  assert.match(modules, /v-if="technicalOn && !row\.hasUi"\s+class="extension-noui"/);
  assert.match(modules, /v-else-if="technicalOn"\s+class="module-alwayson reg-row-ctrl"/);
  assert.match(modules, /v-if="isExpanded\(row\.name\) && technicalOn"\s+class="extension-detail"/);
  // the rows' names and switches are NEVER gated on it
  assert.match(modules, /v-if="seamAvailable && row\.toggleable"/);
  assert.match(modules, /class="extension-name reg-row-name"/);
});

test("a group click shows its pages with their counts; a module click shows its name, description, place and options", () => {
  const nav = buildNav(
    withSubgroups([
      providerGroup(),
      group("store", "store", [knob("store.db_path", "database path")]),
      group("sessions", "sessions", [knob("sessions.retention_days", "retention"), knob("sessions.summarize_after_hours", "summarize after")]),
      { ...group("compaction", "compaction", [knob("compaction.enabled", "enabled")]), module: "compactor" },
    ]),
  );
  // pure: a group's pages carry their label, true line and count
  const data = OMEGA_GROUPS.find((g) => g.id === "data")!;
  const pages = groupPages(data, nav);
  assert.deepEqual(pages.map((p) => p.id), ["store", "sessions"]);
  assert.deepEqual(pages.map((p) => p.count), [1, 2], "the counts are the pages' own settings");
  assert.ok(pages.every((p) => p.line.trim().length > 0), "each page names what it holds");
  // pure: a module's options are its own pages; a module with none answers []
  assert.deepEqual(modulePageIds("provider", nav), ["provider"]);
  assert.deepEqual(modulePageIds("compactor", nav), ["compaction"]);
  assert.deepEqual(modulePageIds("cron", nav), [], "a module with no settings of its own");
  // every module has a where-it-lives line, and the dockable ones name the dockable
  for (const name of REGISTRY_MODULES) assert.ok(moduleLives(name).label.trim().length > 0, `${name} has a lives line`);
  assert.equal(moduleLives("cron").dockable, "cron");
  assert.equal(moduleLives("store").dockable, "sidebar");
  assert.equal(moduleLives("trust").dockable, undefined, "no panel, no dead link");
  // the source: the right side renders each pick's shape
  assert.match(tab, /v-else-if="pickKind === 'group'"[\s\S]{0,500}currentGroup\?\.label[\s\S]{0,400}currentGroup\?\.line/, "a group click shows the group");
  assert.match(tab, /v-for="pg in currentGroupPages"[\s\S]{0,420}pg\.label[\s\S]{0,180}pg\.line[\s\S]{0,180}pg\.count/, "its pages with their counts");
  assert.match(tab, /@click="pickPage\(pg\.id\)"/, "a page click opens the page");
  assert.match(tab, /v-else-if="pickKind === 'module'"[\s\S]{0,400}currentModule\?\.label[\s\S]{0,300}currentModule\?\.description/, "a module click shows its registry name and description");
  assert.match(tab, /The module is \{\{ moduleStateWord \}\}/, "whether it is on");
  assert.match(tab, /It lives with \{\{ currentLives\.label \}\}/, "where it lives in daily use");
  assert.match(tab, /v-if="currentLives\.dockable"[\s\S]{0,200}@click="openLivesPanel\(\)"/, "a dockable module opens its panel");
  assert.match(tab, /v-if="moduleOptionsMissing"[\s\S]{0,120}this module has no setting of its own/, "a module with no option says so in one line");
  assert.match(tab, /function openLivesPanel\(\) \{\s*const dockable = currentLives\.value\.dockable;\s*if \(dockable\) emit\("open-module", dockable\);/, "the link opens the module's panel");
});

test("every page of the old list stands in a group or under a module", () => {
  const OLD_PAGES = [
    "updates",
    "store",
    "sessions",
    "sends",
    "trust",
    "server",
    "shell",
    "logging",
    "runtime",
    "desktop",
    "chat",
    "dock",
    "modules",
    "provider",
    "compaction",
    "skills",
    "memory",
    "developer",
  ];
  const placed = new Set<string>();
  for (const g of OMEGA_GROUPS) for (const id of g.pages) placed.add(id);
  for (const ids of Object.values(MODULE_PAGES)) for (const id of ids) placed.add(id);
  for (const id of OLD_PAGES) assert.ok(placed.has(id), `old page ${id} stands in a group or under a module`);
  for (const id of placed) assert.ok(OLD_PAGES.includes(id), `no invented page ${id}`);
  assert.equal(pagePlace("store").id, "data");
  assert.equal(pagePlace("sends").id, "safety");
  assert.equal(pagePlace("provider").kind, "module");
  assert.equal(pagePlace("provider").id, "provider");
  assert.equal(pagePlace("compaction").id, "compactor");
});

test("a search hit names its column row and opens the page that holds the setting", () => {
  const groups = withSubgroups([
    providerGroup(),
    group("store", "store", [knob("store.db_path", "database path")]),
  ]);
  const nav = buildNav(groups);
  const hits = columnHits(filterSettingGroups(groups, "model"), nav, (pageId) =>
    pagePlace(pageId).kind === "module" ? pagePlace(pageId).id : pagePlace(pageId).label,
  );
  assert.deepEqual(hits.map((h) => h.key), ["provider.model_name"]);
  assert.equal(hits[0]!.page, "provider");
  assert.equal(hits[0]!.place, "provider", "the place names the page's home");
  assert.equal(columnHits(filterSettingGroups(groups, "model"), nav, () => "")[0]!.label, "model name");
  // the source: the column's search is the one query ref, and a hit opens its page
  assert.match(tab, /const searchHits = computed<ColumnHit\[\]>\(\(\) => \{/, "the hits are the column's own list");
  assert.match(tab, /return columnHits\(\s*filterSettingGroups\(allGroups\.value, query\.value\),\s*nav\.value,\s*placeLabelOf,\s*\)/, "one filter across every setting");
  assert.match(tab, /function openHit\(hit: ColumnHit\) \{\s*query\.value = "";\s*choose\(hit\.page\);/, "a hit click opens the page that holds the setting");
  assert.match(tab, /v-for="hit in searchHits"[\s\S]{0,260}@click="openHit\(hit\)"/, "the column renders the hits as clickable rows");
  assert.match(tab, /class="settings-nav-search"[\s\S]{0,120}<SearchInput\s+v-model="query"/, "the search heads the left column");
});

test("the dock tab menu carries one Settings row on a module panel, opening settings with that module picked", () => {
  const calls: string[] = [];
  const items = dockTabMenuItems(
    { tabs: [{ component: "cron" }] },
    0,
    {
      close: () => calls.push("close"),
      closeOthers: () => calls.push("close-others"),
      lastTabLocked: false,
      settings: () => calls.push("settings"),
    },
  );
  const row = items.find((i) => (i as { id?: string }).id === "tab:settings") as
    | { id: string; label: string; run: () => void }
    | undefined;
  assert.ok(row, "a module panel's menu has the Settings row");
  assert.equal(row!.label, "Settings");
  row!.run();
  assert.deepEqual(calls, ["settings"], "the row runs the settings opener");
  // a shell tab carries no Settings row (no settings dep passed)
  const shellMenu = dockTabMenuItems(
    { tabs: [{ component: "chat" }] },
    0,
    { close: () => {}, closeOthers: () => {}, lastTabLocked: false },
  );
  assert.ok(!shellMenu.some((i) => (i as { id?: string }).id === "tab:settings"), "no Settings row without a module panel");
  // the pane derives the module through the ONE ownership join and opens settings with it picked
  assert.match(dockPane, /const moduleOwner = moduleOwnership\(modulePanels, moduleTabs\)/, "the panel's module comes from the composition manifests");
  assert.match(dockPane, /jumpToSettingsSection\(moduleSelection\(module\)\)/, "the settings page opens with that module picked");
  assert.match(dockPane, /api\.openSingleton\(api\.ensureMainPane\(\), "settings"\)/, "the settings tab opens when it is not up");
  assert.match(dockPane, /settings: \(\) => openSettingsForModule\(settingsModule\)/, "the menu row wires the opener");
});

test("the right side renders the picked page as today's settings section", () => {
  assert.match(tab, /v-for="group in docGroups"/, "the document is grouped by surface class");
  assert.match(tab, /v-for="section in group\.items"/, "and each section renders inside its group");
  assert.match(
    tab,
    /documentFor\(nav\.value, \{[\s\S]{0,220}modifiedOnly: modifiedOnly\.value/,
    "the document derives from the pure builder",
  );
  assert.match(tab, /:data-category="section\.id"/, "journey recipes key on the section id");
  assert.match(tab, /:data-section="section\.id"/, "and the spy keys on the same attribute");
  assert.match(tab, /v-for="block in section\.blocks"/, "children render as blocks inside the section");
  assert.match(navSource, /export function documentFor\(/, "the builder lives in one place");
  assert.ok(!tab.includes("view.sections"), "no single-category view remains");
  assert.ok(!tab.includes("contentFor("), "the master-detail content view is gone");
});

test("a column click opens its pick and marks it", () => {
  assert.match(tab, /@click="pickGroup\(group\.id\)"/, "every group row is a pick");
  assert.match(tab, /@click="pickModule\(row\.name\)"/, "every module row is a pick");
  assert.match(tab, /@click="pickPage\(pg\.id\)"/, "every page row is a pick");
  assert.match(tab, /:data-group="group\.id"/, "the group row carries its id");
  assert.match(tab, /:data-module="row\.name"/, "the module row carries its wire name");
  assert.match(tab, /:class="\{ active: activeGroupId === group\.id \}"/, "the group row marks the active pick");
  assert.match(tab, /:class="\{ active: activeModuleName === row\.name \}"/, "the module row marks the active pick");
  assert.match(tab, /:aria-current="activeModuleName === row\.name \? 'true' : undefined"/);
});

test("a module switch never picks the module; the row's name does", () => {
  assert.match(tab, /@click="onModuleToggle\(row, row\.state !== 'mounted'\)"/, "the switch commits the toggle only");
  assert.match(tab, /@click="pickModule\(row\.name\)"/, "the name opens the module page");
  assert.match(
    tab,
    /async function onModuleToggle\(row: ModuleRow, enable: boolean\) \{\s*if \(moduleToggleBusy\.value !== null\) return;/,
    "one flight at a time",
  );
  assert.match(tab, /await commitModuleToggle\(row\.name, enable\)/, "the one write path");
});

test("the column has no document scroll-spy, clamp or expansion state", () => {
  for (const dead of [
    "IntersectionObserver",
    "clampId",
    "lockSpy",
    "expandedIds",
    "collapsedIds",
    "omega.settings-collapsed",
  ]) {
    assert.ok(!tab.includes(dead), `SettingsTab carries no ${dead} - the column is a pick, not a scroll-spy`);
  }
  assert.ok(!navSource.includes("Collapsed"), "the nav module never resurrects collapse state");
});

test("the nav's expansion helper stays derived (pure)", () => {
  assert.deepEqual([...expandedCategoryIds(null)], []);
  // the selected branch is the ONLY one open - a category or a subsection
  assert.deepEqual([...expandedCategoryIds("provider")], ["provider"]);
  assert.deepEqual(
    [...expandedCategoryIds("provider/models")],
    ["provider"],
    "selecting a subsection opens its parent",
  );
  assert.deepEqual(
    [...expandedCategoryIds(null, new Set(["provider", "memory"]))].sort(),
    ["memory", "provider"],
  );
  assert.deepEqual(
    [...expandedCategoryIds("provider", new Set(["memory"]))],
    ["memory"],
    "the query wins while it is live",
  );
});

test("the two-screen drill-down is GONE: narrow is a drawer over the same document", () => {
  for (const dead of ["drilled", "settings-back", 'v-if="!narrow || drilled"']) {
    assert.ok(!tab.includes(dead), `the narrow two-screen state is gone (${dead})`);
  }
  assert.match(tab, /<BandButton[\s\S]{0,220}class="settings-jump"/, "narrow carries the drawer toggle (the kit's action seat)");
  assert.match(tab, /:class="\{ drawer: narrow \}"/, "the nav becomes the drawer");
  assert.match(tab, /v-if="!narrow \|\| drawerOpen"/, "wide keeps the nav always on screen");
  assert.match(
    tab,
    /if \(narrow\.value\) closeDrawer\(\);/,
    "a jump closes the drawer - through the one close path that returns focus (card t_a990f422)",
  );
  // the document itself is never gated by the width - same renderer
  assert.match(tab, /<section class="settings-content">/, "the content has no narrow gate");
});

test("the last pick is remembered per client and restored on open", () => {
  assert.match(tab, /localStorage\.setItem\(NAV_STORAGE_KEY, id\)/, "a pick is remembered");
  assert.match(
    tab,
    /else localStorage\.removeItem\(NAV_STORAGE_KEY\)/,
    "a cleared pick persists as no anchor",
  );
  assert.match(tab, /const id = resolvePick\(nav\.value, stored\);/, "the open resolves the anchor against the live column");
  assert.match(tab, /if \(id\) selection\.value = id;/, "a pane with no anchor opens on the landing");
});

test("the content head carries the scope strip and NOTHING else", () => {
  assert.match(
    tab,
    /<div v-if="scopeTabs\.length > 1" class="settings-content-head">/,
    "the head wrapper itself is gated - an empty flex child would still hold a seat",
  );
  assert.match(tab, /class="settings-scopes"/, "the tier-3 strip survives, in the content pane");
  for (const dead of [
    "settings-content-bar",
    "settings-content-title",
    "barTitle",
    "barCount",
  ]) {
    assert.ok(!tab.includes(dead), `the mirror stripe and its vocabulary are gone (${dead})`);
  }
});

test("the modified-only switch and the config menu sit in the band; the search in the column", () => {
  const bar = tab.match(/<div class="settings-filterbar">[\s\S]*?<div ref="configMenuEl"/)?.[0] ?? "";
  assert.match(
    bar,
    /class="settings-modified"[\s\S]{0,200}:pressed="modifiedOnly"/,
    "the modified-only switch lives in the band, still a pressed-state control",
  );
  assert.match(
    bar,
    /class="settings-tech"[\s\S]{0,220}:state="technicalInfo"/,
    "the Technical info switch sits in the band",
  );
  const column = tab.slice(tab.indexOf('class="settings-nav"'), tab.indexOf('class="settings-content"'));
  assert.match(column, /<SearchInput\s+v-model="query"/, "the search heads the left column");
  assert.ok(!bar.includes("<SearchInput"), "the band carries no second search");
});

test("the section heading is the pane's STICKY header", () => {
  const rule = tab.match(/\.settings-section-title\s*\{[^}]*\}/)?.[0] ?? "";
  assert.match(rule, /position:\s*sticky/, "the only heading sticks");
  assert.match(rule, /top:\s*0/, "it pins at the scrollport's top edge");
  assert.match(rule, /background:\s*var\(--z1\)/, "it is OPAQUE, on the pane's own token");
  // a sticky box pins its BORDER box at top.
  assert.match(rule, /margin:\s*0 0 2px/, "no top margin on the sticky box");
  assert.match(rule, /padding:\s*20px 0 6px/, "the old 14px lead rides padding-top");
  const first =
    tab.match(/\.settings-category:first-of-type \.\s*settings-section-title\s*\{[^}]*\}/)?.[0] ??
    "";
  assert.match(first, /border-top:\s*0/, "the first heading keeps its borderless top");
  assert.match(first, /padding-top:\s*4px/, "and its 4px lead, with no top margin");
});

test("the rows are EXACTLY tier 2b's (ruling 10: no restyle)", () => {
  for (const row of [
    "class=\"setting-dot\"",
    "class=\"setting-reset\"",
    "class=\"setting-dirty\"",
    "class=\"setting-row setting-toggle\"",
    "class=\"setting-item\"",
  ]) {
    assert.ok(tab.includes(row), `the row keeps ${row}`);
  }
});

test("the search stays ONE filter, wired to filterSettingGroups", () => {
  assert.match(tab, /filterSettingGroups\(allGroups\.value, query\.value\)/);
  assert.equal((tab.match(/<SearchInput/g) ?? []).length, 1, "one input, not one per screen");
  assert.match(tab, /if \(query\.value\.trim\(\) === ""\) return \[\];/, "no query is the empty hit list");
  assert.match(tab, /const searching = computed\(\(\) => query\.value\.trim\(\) !== ""\);/, "the live query is the column's own state");
});

// the selected-section scroll clamp ------------------ Endo, selecting a category must
// bound the pane's scroll to that category; a deselect restores free scroll through the
// whole document. The maths is here because it is the part that is easy to get wrong: a
// range that inverts, or one that answers a position the document cannot reach, is a
// pane that fights the hand or locks the user out.

test("a full-height section pins the pane to its own top", () => {
  // exactly as tall as the pane: there is no travel at all
  assert.deepEqual(
    clampedRange({ top: 300, height: 800, viewport: 800, content: 5000 }),
    [300, 300],
    "one legal position - the section's top at the pane's top edge",
  );
});

test("a taller section lets the pane travel its own height, no further", () => {
  const [min, max] = clampedRange({ top: 300, height: 2000, viewport: 800, content: 5000 });
  assert.equal(min, 300, "the section's top at the pane's top edge");
  assert.equal(max, 1500, "the section's bottom at the pane's bottom edge");
  assert.equal(300 + 2000 - 800, max, "max is exactly the bottom-aligned position");
  assert.ok(max < 5000 - 800, "a mid-document section stops short of the document's end");
});

test("a section shorter than the viewport does not scroll at all", () => {
  for (const height of [0, 40, 120, 799]) {
    const [min, max] = clampedRange({ top: 500, height, viewport: 800, content: 5000 });
    assert.equal(min, 500, `height ${height}: the range starts at the section's top`);
    assert.equal(max, 500, `height ${height}: and ends there - the pane rests`);
  }
});

test("the range can never invert, whatever the geometry", () => {
  for (let top = 0; top <= 2000; top += 137)
    for (const height of [0, 1, 300, 800, 1600])
      for (const viewport of [1, 400, 800, 1200]) {
        const [min, max] = clampedRange({ top, height, viewport, content: 5000 });
        assert.ok(
          min <= max,
          `top ${top} height ${height} viewport ${viewport} answered [${min}, ${max}]`,
        );
      }
});

test("a section at the very end answers a REACHABLE window", () => {
  // its natural max (top + height - viewport) overshoots the document's
  // last legal scroll position; answering that would leave the clamp
  // asking for a scrollTop the browser cannot hold
  assert.deepEqual(
    clampedRange({ top: 900, height: 100, viewport: 800, content: 1000 }),
    [200, 200],
    "the document's own end becomes the range",
  );
  assert.deepEqual(
    clampedRange({ top: 300, height: 700, viewport: 800, content: 1000 }),
    [200, 200],
    "a tall last section pins to the bottom of the document it ends",
  );
  // a document shorter than the pane has exactly one legal position
  assert.deepEqual(
    clampedRange({ top: 40, height: 100, viewport: 800, content: 500 }),
    [0, 0],
    "nothing can scroll, so the range is the document's top",
  );
});

test("the END follows a section that GROWS under a pane resting on it", () => {
  // the nightly's clamp witness: the pane rested at 810 while its own end measured 814,
  // and every later pass found 810 legal, so the 4px never healed.
  assert.equal(
    clampEndFollow(810, { at: 810, max: 810 }, 814),
    814,
    "a pane resting on the end is carried to the grown end",
  );
  assert.equal(clampEndFollow(772, { at: 772, max: 772 }, 776), 776);
});

test("a pane parked INSIDE the section never follows a grown end", () => {
  assert.equal(
    clampEndFollow(730, { at: 730, max: 810 }, 814),
    null,
    "a parked pane is never dragged down",
  );
  // and a scroll that moved OFF the recorded end clears the follow.
  assert.equal(clampEndFollow(808, { at: 810, max: 810 }, 814), null);
});

test("the follow never fights the bound or repeats itself", () => {
  // a SHRUNK end is the bound's job (min(now, max) pulls the pane up) -
  // the follow answers null so the two rules can never disagree
  assert.equal(clampEndFollow(810, { at: 810, max: 810 }, 806), null);
  assert.equal(clampEndFollow(814, { at: 814, max: 814 }, 814), null);
  assert.equal(clampEndFollow(810, { at: 810, max: 810 }, 810.4), null);
  assert.equal(clampEndFollow(810, null, 814), null);
});

test("the clamp arithmetic stays pure; the column pane clamps nothing", () => {
  assert.match(navSource, /export function clampedRange\(/);
  assert.match(navSource, /export function clampEndFollow\(/);
  assert.ok(!tab.includes("clampedRange("), "the pane carries no section clamp");
  assert.ok(!tab.includes("clampEndFollow("), "the pane carries no clamp follow");
  assert.ok(!tab.includes("applyClamp("), "no clamp pass runs in the column");
});


// a scroll with NO intent event is still the USER's
//
// The probe that opened this card (private lane 18201, 13 sections, pane
// clientHeight 423, document end 6247, provider range [1813, 2722]):
//
// nav-click provider -> scrollTop 1813
//   `.settings-body`.scrollTop = 1e6, NO intent event,
// dispatched 80ms after that click -> 6247 = the
//       document's end, UNCLAMPED (the section's bottom is 2722), and it
//       STAYED there
// the same assignment 1.2s after the click -> 2722, clamped
// a real wheel (the CDP input pipeline) -> 2722, clamped
// a real scrollbar drag -> pointerdown does
//       fire on the pane here, so the intent path released it
//   requestAnimationFrame blacked out + the recipe's own
// force_scroll (synthetic wheel + scrollTop) -> 6247 again
//
// So two things were true, and both are fixed: (1) the clamp only ever ran
// inside a requestAnimationFrame callback, which a hidden or occluded tab
// throttles to nothing, and (2) the suppression that gated it could only be
// released by wheel/touchstart/pointerdown/keydown - none of which a
// programmatic scrollTop, a scrollbar drag in other engines or an
// assistive-technology scroll dispatches. The suppression is now the pane's
// OWN scroll, tracked to its settle, and nothing else.
test("a scroll the pane did not issue is clamped and ends the suppression (t_e7404b84)", () => {
  const GRACE = 200;
  const travelling: PaneScrollState = { target: 1813, graceUntil: 0, intent: true };
  assert.equal(paneScrollSettled(travelling), false, "an animation in flight is not settled");
  assert.equal(paneScrollIsUser(travelling, 1000), false, "nor is it the user's scroll");
  // the events stop -> settle -> its last repeats stay the pane's.
  const settled = paneScrollSettle(1000, GRACE);
  assert.deepEqual(
    settled,
    { target: null, graceUntil: 1200, intent: false },
    "the pane's own scroll ended",
  );
  assert.equal(paneScrollSettled(settled), true, "the clamp may run again");
  assert.equal(paneScrollIsUser(settled, 1100), false, "a trailing repeat is still the pane's");
  // and past the settle window EVERY scroll is.
  assert.equal(
    paneScrollIsUser(settled, 1200),
    true,
    "a scroll with no pane animation behind it is the user's - clamped, spy released",
  );
  assert.equal(
    paneScrollIsUser({ target: null, graceUntil: 0, intent: false }, 0),
    true,
    "a fresh pane has no suppression at all",
  );
});

// WHO asked decides whether a pass may be dropped --
//
// The nightly held the pane to 816 while the settled box answered 814
// (`got [816] want [814]`), and the dev-tip probes found the other face: an
// overshoot left the pane resting on `content - clientHeight` (the document's
// own end, 4px past the section's) across eight 0.5s samples because every
// pass that could have corrected it was dropped by the coarse
// `!paneScrollSettled` guard - the clamp's own re-snap still counted as "the
// pane's scroll in flight", so the pass measured nothing and nothing re-ran
// it. Two rules follow, and the first is pure:
//
//   1. WHO asked decides the suppression. The pane's DELIBERATE landing (a
//      jump, a restore, a deselect) is exempt while it travels - a filtered
//      document leaves the pane's old position just past the section's end,
//      so enforcing there would cancel the animation a few px in and the pane
//      would never reach the section it was sent to. The clamp's own re-snap
//      is NOT exempt: its target is already a window answer, so a pass that
//      measures over it can only agree, and dropping it is what let a window
//      measured from a transient box stand.
//   2. A gesture that fires no scroll event (a same-value request: `scrollTop
// = 1e6` at the document's end, a nudge past the end) still measures
//      the intent event is its own trigger (pinned on the source above).
test("only the pane's own DELIBERATE scroll stands the clamp down (t_b8f64550)", () => {
  const jump: PaneScrollState = { target: 1813, graceUntil: 0, intent: true };
  assert.equal(paneScrollOwns(jump), true, "a jump in flight owns the pane");
  // the clamp's own re-snap is tracked too (the spy's anchor gate needs it) -
  // but it never owns the pane
  const snap: PaneScrollState = { target: 1151, graceUntil: 0, intent: false };
  assert.equal(paneScrollOwns(snap), false, "the clamp's own re-snap does not");
  assert.equal(paneScrollOwns({ target: null, graceUntil: 0, intent: false }), false);
  assert.equal(
    paneScrollOwns({ target: null, graceUntil: 200, intent: false }),
    false,
    "the settle grace after a scroll ends does not own the pane either",
  );
  assert.equal(paneScrollOwns(paneScrollSettle(1000, 200)), false);
  // and the window it must then be held to is the LIVE one.
  const nightly = { top: 0, height: 1237, viewport: 423, content: 1241 };
  assert.deepEqual(clampedRange(nightly), [0, 814], "the live window ends at the section's bottom");
  assert.equal(nightly.content - nightly.viewport, 818, "the document's own end is 4 further");
});

test("the pane-scroll helpers stay pure; the column pane issues no tracked scroll", () => {
  assert.match(navSource, /export function paneScrollIsUser\(/);
  assert.match(navSource, /export function paneScrollOwns\(/);
  assert.ok(!tab.includes("notePaneScroll("), "the pane issues no tracked scrolls");
  assert.ok(!tab.includes("scheduleClamp("), "nothing schedules a clamp in the column");
});

// a resize is not a scroll -------------------------- The probe that opened.
test("a resize re-spies the highlight but never rewrites the anchor (t_63c699ce)", () => {
  const fresh: SpyAnchorTrace = { userScrollAt: 0, geometryAt: 0, wroteAt: 0 };
  assert.equal(spyAnchorMayWrite(fresh), false, "a pane nobody scrolled writes nothing");
  // the drawer jump is the PANE's own scroll (notePaneScroll), so it stamps no user.
  const jumpedThenWidened: SpyAnchorTrace = { userScrollAt: 0, geometryAt: 1000, wroteAt: 0 };
  assert.equal(
    spyAnchorMayWrite(jumpedThenWidened),
    false,
    "the delivery a widen arms leaves the explicit jump's anchor alone",
  );
  const scrolled: SpyAnchorTrace = { ...jumpedThenWidened, userScrollAt: 1200 };
  assert.equal(spyAnchorMayWrite(scrolled), true, "a user scroll writes the anchor");
  assert.equal(
    spyAnchorMayWrite({ ...scrolled, wroteAt: 1200 }),
    false,
    "one write per scroll - the clamp's trailing delivery writes nothing",
  );
  // a scroll OLDER than the geometry change is not evidence.
  assert.equal(
    spyAnchorMayWrite({ userScrollAt: 900, geometryAt: 1000, wroteAt: 0 }),
    false,
    "a resize closes the write the user's previous scroll opened",
  );
});

test("the spy anchor order rule stays pure; the column pane carries no anchor writer", () => {
  assert.match(
    navSource,
    /export function spyAnchorMayWrite\(trace: SpyAnchorTrace\): boolean \{\s*return trace\.userScrollAt > trace\.geometryAt && trace\.userScrollAt > trace\.wroteAt;/,
    "the rule is ORDER: user scroll newer than the last geometry change, once per scroll",
  );
  assert.ok(!tab.includes("spyAnchorMayWrite("), "no scroll-spy anchor writer survives in the column");
  assert.ok(!tab.includes("anchorTrace"), "no spy anchor trace survives in the column");
});

// a scroll inside a lock is clamped when the lock ends
//
// The nightly reded on the SAME clamp assertion the merge before had fixed
// (113-settings-nav: scrollTop 5709, want 2509, document end 5709 - byte for
// byte the pre-fix numbers). The card guessed the 650ms spy lock refused the
// clamp; the probe on the dev lane says otherwise, and it reproduces:
//
//   nav-click provider, then wheel + `scrollTop = 1e6` in the NEXT task
//     (inside the same frame - a fast host's jsq round trip)
// > 6247, STAYED there
// the same wheel + assignment 2s after the click -> 2722 (clamped)
// the same, 3s after (no lock, nothing suppressed) -> 2722 (clamped)
// the same frame, WITHOUT the wheel -> 2722 (clamped)
//
// The un-wheeled row is the card's own hypothesis refuted: it sits inside the
// very same 650ms lock and still clamps, because the clamp never read that
// lock. The swallow is an EVENT-LESS scroll: the pane
// was already resting at the document's end (a previous free scroll left it
// there), so `scrollTop = 1e6` is a same-value instant request and fires no
// scroll event at all; the wheel that preceded it ended the pane's own scroll
// tracking AND cleared the 400ms settle timer that would have re-measured.
// Nothing is left pending, so the pane sits outside its section for good.
test("the old clamp window's numbers stay derivable from the pure rule", () => {
  // the arithmetic lives in settingsNav and is asserted above; the numbers from the
  // one-document probes still describe the same clampedRange.
  const lane = { top: 1813, height: 1332, viewport: 423, content: 6670 };
  assert.deepEqual(
    clampedRange(lane),
    [1813, 2722],
    "the probe document's window, measured by the pure rule",
  );
  const nightly = { top: 1589, height: 1343, viewport: 423, content: 6132 };
  assert.equal(nightly.content - nightly.viewport, 5709, "the nightly's document end");
  const [, hi] = clampedRange(nightly);
  assert.equal(hi, 2509, "and its 'want 2509' is this same clampedRange, no special case");
  assert.ok(!tab.includes("spyLocked"), "no spy lock window survives in the column");
  assert.ok(!tab.includes("PANE_SCROLL_GAP_MS"), "no pane scroll settle window survives in the column");
});

// the A11Y keyboard law --------------------------
//
// vera's trio, scoped to settings:
//   1. the model rows carried role="option" and nothing else - unreachable
//      by keyboard, un-pickable by Enter;
//   2. the narrow nav drawer had no Escape, no trap, no focus return, and a
//      scrim that was not decoration;
//   3. the pane's ONE heading STICKS, so any scroll omega did not issue
//      landed its target behind it (WCAG 2.2 SC 2.4.11).
// The node suite has no DOM: the handlers are pinned at the source, and the
// live keyboard round trip is the journey's job (recipe 113) plus the lane
// probe recorded on the card.

const picker = read("app/components/chat/ModelSelect.vue");
const fieldSource = read("app/components/settings/ModelField.vue");

test("settings model rows are a keyboard listbox: roving tabindex, arrows, Enter, Escape", () => {
  // the settings picker IS this component.
  assert.match(
    fieldSource,
    /import ModelSelect from "\.\.\/chat\/ModelSelect\.vue";/,
    "the settings model field renders the shared picker, not a second one",
  );

  assert.match(
    picker,
    /:tabindex="isActiveRow\(g\.name, m\) \? 0 : -1"/,
    "a roving tabindex - exactly one row is tabbable",
  );
  // the rows are a listbox's options, and the popup they sit in is the combobox.
  assert.match(picker, /role="listbox"/, "the section list is a real listbox");
  assert.match(picker, /@keydown="onRowKey\(\$event, g\.name, m\)"/, "the rows own their keydown");
  assert.match(
    picker,
    /function onRowKey\(e: KeyboardEvent, section: string, model: string\)/,
    "one handler for the whole grammar",
  );
  for (const key of ['"ArrowDown"', '"ArrowUp"', '"Enter"', '"Escape"']) {
    assert.ok(
      picker.includes(`case ${key}:`) || picker.includes(`e.key === ${key}`),
      `the rows handle ${key}`,
    );
  }
  // the wrap is the app's ONE keyboard arithmetic, not a second one
  assert.match(
    picker,
    /import \{ clampIndex \} from "\.\.\/\.\.\/composables\/commandRegistry";/,
    "the rows ride the command palette's clampIndex",
  );
  assert.match(
    picker,
    /const next = clampIndex\(activeIndex\.value, delta, flatRows\.value\.length\);/,
    "arrows wrap",
  );

  // focus follows the cursor AND the cursor follows focus.
  assert.match(picker, /@focus="seatOn\(g\.name, m\)"/, "focusing a row seats the cursor on it");
  assert.match(picker, /active: isActiveRow\(g\.name, m\)/, "the active row is highlighted");
  assert.match(picker, /\.model-list li\.active \{/, "and the highlight has a rule");

  // a keyboard pick rides the SAME guard as a click: a disabled row never emits,.
  assert.match(
    picker,
    /function pickRow\(section: string, model: string\) \{\s*if \(reasonFor\(section, model\) !== null\) return;/,
    "Enter on a disabled row is a no-op, not an override",
  );

  assert.match(
    picker,
    /function seatOnCurrent\(\)[\s\S]{0,260}activeKey\.value = seat \? rowKey\(seat\.section, seat\.model\) : null;/,
    "the popup seats on the current value",
  );
  assert.match(
    picker,
    /const seat = rows\.findIndex\(\s*\(r\) => rowKey\(r\.section, r\.model\) === activeKey\.value,\s*\);\s*return seat >= 0 \? seat : 0;/,
    "a filtered-away seat falls back to the first row",
  );

  // Escape closes and hands focus BACK to the chip: a keyboard user is never dropped.
  assert.match(picker, /const chipEl = ref<HTMLButtonElement \| null>\(null\);/, "the chip is the focus return target");
  assert.match(picker, /ref="chipEl"/, "and the template binds it");
  assert.match(
    picker,
    /const hadFocus = !!root\.value\?\.contains\(document\.activeElement\);[\s\S]{0,300}if \(restoreFocus && hadFocus\) void nextTick\(\(\) => chipEl\.value\?\.focus\(\)\);/,
    "closing from inside the popup returns focus to the chip",
  );
  // leaving by Tab must not be stolen back
  assert.match(picker, /case "Tab":[\s\S]{0,140}close\(false\);/, "a Tab close never steals the Tab");
});

test("the settings drawer honours Escape, holds focus, and returns it to the toggle", () => {
  assert.match(tab, /ref="jumpEl"/, "the toggle is addressable");
  assert.match(
    tab,
    /@click="drawerOpen \? closeDrawer\(\) : openDrawer\(\)"/,
    "one open path and one close path, never a bare boolean flip",
  );
  assert.match(
    tab,
    /function openDrawer\(\) \{\s*drawerOpen\.value = true;[\s\S]{0,240}nextTick\(\(\) => drawerFocusables\(\)\[0\]\?\.focus\(\)\);/,
    "opening lands focus INSIDE the drawer - a trap needs something to hold",
  );
  assert.match(
    tab,
    /function closeDrawer\(\) \{\s*if \(!drawerOpen\.value\) return;[\s\S]{0,320}nextTick\(\(\) => \(jumpEl\.value\?\.\$el as HTMLElement \| undefined\)\?\.focus\(\)\);/,
    "closing hands focus back to the toggle that opened it (the kit seat's host element)",
  );
  // EVERY close lands in closeDrawer: a jump link, a deselect, the scrim.
  // Exactly one assignment means no path can bypass the focus return.
  const clears = tab.match(/drawerOpen\.value = false;/g) ?? [];
  assert.equal(clears.length, 1, "closeDrawer is the ONLY place the drawer closes");
  assert.equal(
    (tab.match(/if \(narrow\.value\) closeDrawer\(\);/g) ?? []).length,
    1,
    "every pick closes the drawer through the one path",
  );

  assert.match(tab, /@keydown="onDrawerKey"/, "the pane root owns the drawer's keys");
  assert.match(
    tab,
    /if \(!narrow\.value \|\| !drawerOpen\.value\) return;\s*if \(e\.key === "Escape"\) \{\s*e\.preventDefault\(\);\s*e\.stopPropagation\(\);\s*closeDrawer\(\);/,
    "Escape closes the drawer",
  );
  assert.match(
    tab,
    /if \(e\.shiftKey && active === first\) \{\s*e\.preventDefault\(\);\s*last\.focus\(\);\s*\} else if \(!e\.shiftKey && active === last\) \{\s*e\.preventDefault\(\);\s*first\.focus\(\);/,
    "Tab wraps forward, Shift+Tab wraps back",
  );
  assert.match(tab, /const FOCUSABLE =\s*'button:not\(\[disabled\]\), \[href\]/, "the trap walks the drawer's own focusables");

  assert.match(
    tab,
    /class="settings-scrim"\s*role="presentation"\s*@click="closeDrawer\(\)"/,
    "the scrim is presentational and still click-to-close",
  );
});

test("the settings body reserves the pinned heading for native scrolls (SC 2.4.11)", () => {
  assert.match(
    tab,
    /\.settings-body \{\s*scroll-padding-top: 44px;\s*\}/,
    "the scrollport pads its own top edge",
  );
  // the number is not a mood: the pinned heading measures 42px on the lane (20px
  // padding-top + 6px padding-bottom + an 11px heading's line box + the 1px rule), and
  // the pad must leave a landed target CLEAR of it, not flush under it
  const heading = tab.match(
    /\.settings-section-title \{\s*position: sticky;[\s\S]{0,400}?padding: (\d+)px 0 (\d+)px;/,
  );
  assert.ok(heading, "the sticky heading's own padding is readable");
  const declared = Number(heading![1]) + Number(heading![2]) + 1; // + the top rule
  const pad = tab.match(/scroll-padding-top: (\d+)px;/);
  assert.ok(pad, "a pixel value, not a keyword");
  const value = Number(pad![1]);
  assert.ok(
    value > declared,
    `scroll-padding-top ${value}px must exceed the heading's ${declared}px of padding + rule`,
  );
  // the heading still pins - the pad is an addition to that law, not a replacement.
  assert.match(tab, /\.settings-section-title \{\s*position: sticky;/, "the heading still sticks");
});


// gate: the scope switch normalises the FILTER too ----- nightly 43586645271 (red 110):
// an agent tab's `description` selection survived the switch to Main, whose nav carries
// no `description` - the document was filtered to a category the live nav cannot
// resolve and the pane answered "no settings here" (the URL still said
// ?settings=description).
test("a scope switch drops a SECTION FILTER the live nav cannot resolve", () => {
  const mainNav = buildNav(
    withSubgroups([group("provider", "provider", [knob("provider.model_name", "model name")])]),
  );
  assert.notEqual(resolveSelection(mainNav, "provider"), null);
  assert.equal(resolveSelection(mainNav, "description"), null);
  assert.equal(
    selectionLost(mainNav, ["provider", "description"]),
    true,
    "the filter's own id decides - a highlight that resolves cannot save it",
  );
  assert.equal(selectionLost(mainNav, ["provider", null]), false);
  assert.equal(selectionLost(mainNav, [null, undefined]), false);
  assert.equal(selectionLost(mainNav, [""]), false, "an empty id is no id");
});

test("the nav watcher drops a pick the live nav cannot resolve", () => {
  assert.match(
    tab,
    /watch\(nav, \(next\) => \{\s*const current = pick\.value;\s*if \(current\.kind === "page" && selectionLost\(next, \[selection\.value\]\)\) selection\.value = null;\s*if \(activeScope\.value !== null && current\.kind !== "page"\) selection\.value = null;/,
    "the watcher normalises a page pick and drops a global pick on an agent scope",
  );
  assert.doesNotMatch(
    tab,
    /const id = selection\.value;\s*if \(id && !resolveSelection\(next, id\)\) \{/,
    "the highlight-only check (the blank-pane shape) is gone",
  );
});

// the desktop group is BACKEND state: its knob writes config.yaml's desktop.instances,
// beside the provider list it sits next to in the pane.
test("the desktop group classifies as backend", () => {
  assert.equal(categorySurface("desktop"), SURFACE_BACKEND);
  assert.equal(categorySurface("chat"), SURFACE_FRONTEND, "the frontend class is unchanged");
  const nav = buildNav(
    withSubgroups([
      group("desktop", "desktop", [knob("desktop.instances", "instances", [])]),
    ]),
  );
  assert.equal(nav.length, 1);
  assert.equal(nav[0].surface, SURFACE_BACKEND);
  assert.equal(nav[0].id, "desktop");
  // ONE knob renders flat: the category carries no child row
  assert.deepEqual(
    documentFor(nav).map((section) => section.blocks.length),
    [1],
    "the single-knob section renders one flat block",
  );
  assert.equal(documentFor(nav)[0].blocks[0].heading, false, "no subgroup line");
});

// the CAPSULE'S ACTION SEATS are the kit's ---------------------------------------
//
// The settings surface renders every action through the kit's BandButton (the
// foundation Button with the band seat's paint). The structures the kit does not
// model stay native, and they are named below so a later pass cannot hand-roll a
// second action button or trade the document tablist for the dock's chip row.

test("every settings action seat is the kit's BandButton", () => {
  const files = [
    "app/components/settings/SettingsTab.vue",
    "app/components/settings/ProvidersField.vue",
    "app/components/settings/InstancesField.vue",
    "app/components/settings/ModulesSection.vue",
    "app/components/settings/UpdatesSection.vue",
    "app/components/settings/YamlEditor.vue",
  ];
  for (const file of files)
    assert.match(
      read(file),
      /import BandButton from "\.\.\/ui\/BandButton\.vue"/,
      `${file} imports the kit's action seat`,
    );
  const pane = read("app/components/settings/SettingsTab.vue");
  for (const seat of [
    "settings-modified",
    "settings-jump",
    "settings-config-btn",
    "settings-lives-open",
    "setting-reset",
    "settings-save",
    "settings-revert",
    "settings-yaml-close",
  ]) {
    const at = pane.indexOf(`class="${seat}"`);
    assert.ok(at > 0, `${seat} renders in the pane`);
    assert.ok(
      pane.lastIndexOf("<BandButton", at) > pane.lastIndexOf("</BandButton>", at),
      `${seat} rides the kit's action seat`,
    );
  }
});

test("the structures the kit does not model stay native and named", () => {
  const pane = read("app/components/settings/SettingsTab.vue");
  // the scope strip is a document tablist over the whole pane, not the dock's chip row
  assert.match(pane, /class="settings-scopes"[\s\S]{0,120}role="tablist"/);
  // the column rows are native buttons carrying their own names (group, module, page)
  assert.match(pane, /class="settings-nav-cat settings-nav-group"/);
  assert.match(pane, /class="settings-nav-cat settings-nav-module-name"/);
  assert.match(pane, /class="settings-page-row"/);
  // the anchored config menu names the document it writes above its verbs
  assert.match(pane, /class="settings-config-target"/);
});

// the page "What omega sends" ------------------------------------------

test("the What omega sends entry is a jump target, never a knob section", () => {
  assert.equal(SENDS_CATEGORY, "sends");
  const cat = sendsNavCategory(8);
  assert.equal(cat.id, SENDS_CATEGORY, "the category is the jump target's id");
  assert.equal(cat.label, "What omega sends", "the page keeps its name in the nav");
  assert.equal(cat.flat, true, "no child jump links: the page has no subgroups");
  assert.deepEqual(cat.knobs, [], "its rows are NOT knobs");
  assert.deepEqual(cat.subgroups, []);
  assert.equal(categoryCount(cat), 8, "the nav prints the live row count");
  assert.equal(cat.surface, SURFACE_SENDS);
  assert.equal(categorySurface(SENDS_CATEGORY), SURFACE_SENDS);
  const sections = documentFor([sendsNavCategory(8), ...buildNav([providerGroup()])]);
  assert.ok(!sections.some((s) => s.id === SENDS_CATEGORY), "documentFor walks knobs only");
});

test("the pane appends the What omega sends page after MODULES and mounts it", () => {
  assert.match(tab, /import WhatOmegaSends from "\.\/WhatOmegaSends\.vue"/);
  assert.match(tab, /<WhatOmegaSends/, "the page body is mounted");
  assert.match(
    tab,
    /class="settings-category settings-sends-category"[\s\S]{0,160}data-section="sends"/,
    "the section carries the category + data-section the spy and the clamp read",
  );
  assert.match(
    tab,
    /modulesNavCategory\(moduleCount\.value\),\s*sendsNavCategory\(sendsCount\.value\)/,
    "the page is appended to the nav after MODULES",
  );
  assert.match(tab, /sendsCount = \$event/, "the page reports its row count");
  assert.match(tab, /<WhatOmegaSends[\s\S]{0,120}:narrow="narrow"/, "the pane passes its measurement down");
  assert.match(tab, /const sendsShown = computed\(/, "one truth for the page's visibility");
  assert.match(tab, /v-if="sendsShown"/, "the section is gated on it");
  assert.match(
    tab,
    /!modulesShown && !sendsShown/,
    "the empty state accounts for the page as it does for the module rows",
  );
  assert.match(
    tab,
    /const resolved = resolvePick\(nav\.value, id\);/,
    "a palette jump resolves against the live nav, never a hidden page",
  );
});

test("the page rows are the code's outbound census, one row per service", () => {
  const page = read("app/components/settings/WhatOmegaSends.vue");
  const goSettings = readFileSync(`${root}/../cmd/omega/settings.go`, "utf8");

  // the page's table: key, what leaves, which service gets it, when
  const tableStart = page.indexOf("const SENDS_ROWS");
  assert.ok(tableStart > 0, "the page carries a SENDS_ROWS table");
  const table = page.slice(tableStart, page.indexOf("];", tableStart));
  const rowRe =
    /\{\s*key:\s*"([a-z0-9_-]+)",\s*what:\s*"((?:[^"\\]|\\.)+)",\s*service:\s*"((?:[^"\\]|\\.)+)",\s*when:\s*"((?:[^"\\]|\\.)+)",\s*\}/g;
  const rows = [...table.matchAll(rowRe)].map((m) => ({
    key: m[1]!,
    what: m[2]!,
    service: m[3]!,
    when: m[4]!,
  }));
  assert.ok(rows.length > 0, "the table parses");

  // the Go table: the census in cmd/omega/settings.go
  const goStart = goSettings.indexOf("func whatOmegaSends()");
  assert.ok(goStart > 0, "whatOmegaSends lives in cmd/omega/settings.go");
  const goBody = goSettings.slice(goStart, goSettings.indexOf("\n}\n", goStart));
  const goKeys = [...goBody.matchAll(/Key:\s*"([a-z0-9_-]+)"/g)].map((m) => m[1]!);

  assert.deepEqual(
    rows.map((r) => r.key).sort(),
    [...goKeys].sort(),
    "every row of the Go census has a row on the page, and no row is invented",
  );

  for (const row of rows) {
    assert.ok(row.what.trim().length > 0, `${row.key}: what leaves is named`);
    assert.ok(row.service.trim().length > 0, `${row.key}: the service is named`);
    assert.ok(row.when.trim().length > 0, `${row.key}: when is named`);
    assert.doesNotMatch(row.what + row.service + row.when, /[\u2013\u2014]/, `${row.key}: plain hyphens, no long dashes`);
  }

  // the page names what stays here by rule, including the approval check's true promise
  const staysStart = page.indexOf("const SENDS_STAYS");
  assert.ok(staysStart > 0, "the page carries the stays-on-this-computer list");
  const stays = page.slice(staysStart, page.indexOf("];", staysStart));
  assert.ok([...stays.matchAll(/^\s{4}"[^"]+",$/gm)].length >= 3, "the stays list has its lines");
  assert.match(stays, /approval check masks/, "the approval rule is the documented one, not a promise of silence");
  assert.match(stays, /never sends the agent's reasoning/);
});
