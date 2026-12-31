// omega webui: unit tests for the settings ONE-DOCUMENT pane.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import type { SettingGroup, SettingKnob } from "../app/composables/omega.ts";
import { filterSettingGroups, knobDiffersFromDefault } from "../app/composables/omega.ts";
import { dockTabMenuItems, validViewerRef } from "../app/composables/dockables.ts";
import { sortModuleRows } from "../app/components/shell/extensionsRows.ts";
import {
  COMMON_CATEGORY,
  GENERAL_SUBGROUP,
  KNOB_SUBGROUPS,
  MODULE_PAGES,
  MODULES_CATEGORY,
  NAV_STORAGE_KEY,
  OMEGA_GROUPS,
  READONLY_ROWS,
  ROW_MARKS,
  SENDS_CATEGORY,
  SETTINGS_SECTION_PARAM,
  SUBGROUP_LABELS,
  SURFACE_BACKEND,
  SURFACE_FRONTEND,
  SURFACE_SENDS,
  TECH_INFO_STORAGE_KEY,
  buildNav,
  categoryCount,
  categorySurface,
  columnHits,
  configFileRef,
  documentFor,
  filterSettingRows,
  formatDefault,
  groupPages,
  groupSelection,
  groupTally,
  isTechnicalRow,
  knobSubgroup,
  moduleHits,
  moduleLives,
  modulePageIds,
  moduleSelection,
  pagePlace,
  parsePick,
  parseSelection,
  parseSettingsSection,
  parseTechInfo,
  resolvePick,
  resolveSelection,
  rowReadonly,
  rowReadonlyNote,
  rowShown,
  selectionId,
  selectionLost,
  sendsNavCategory,
  subgroupLabel,
  techInfoValue,
  withSettingsSection,
  withSubgroups,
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

test("selecting Commonly Used renders ONLY the curated section", () => {
  const nav = buildNav(withSubgroups([commonGroup(), providerGroup(), logGroup()]));
  const doc = documentFor(nav, { only: COMMON_CATEGORY });
  assert.deepEqual(
    doc.map((section) => section.id),
    [COMMON_CATEGORY],
    "one section on screen - the curated group, nothing else",
  );
  assert.equal(doc[0].count, 1, "every curated knob is shown");
  assert.equal(doc[0].blocks.length, 1);
  assert.equal(doc[0].blocks[0].id, COMMON_CATEGORY, "its flat list answers to its own id");
});

test("a selected section shows its rows and hides every other section", () => {
  const nav = buildNav(withSubgroups([commonGroup(), providerGroup(), logGroup()]));
  const all = documentFor(nav);
  assert.equal(all.length, 3, "the all-view really is every category");
  const doc = documentFor(nav, { only: "provider" });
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
});

test("a subsection selection filters to its CATEGORY (a block is not a section)", () => {
  const nav = buildNav(withSubgroups([providerGroup(), logGroup()]));
  const doc = documentFor(nav, { only: "provider" });
  assert.deepEqual(doc.map((section) => section.id), ["provider"]);
  assert.equal(doc[0].count, 2, "the whole category, not just the clicked child");
});

test("a search query OVERRIDES the section filter, and clearing it gives the filter back", () => {
  const nav = buildNav(withSubgroups([commonGroup(), providerGroup(), logGroup()]));
  const hits = new Set(["provider.model_name", "custom.one"]);
  const searched = documentFor(nav, {
    hits,
    only: "provider",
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
    only: "provider",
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
  const doc = documentFor(nav, { only: "provider" });
  assert.deepEqual(
    doc.map((section) => section.id),
    ["provider"],
    "the deep link opens the pane pre-filtered, not merely scrolled",
  );
  assert.equal(doc.length, 1, "the other categories are NOT rendered");
  assert.equal(resolveSelection(nav, "retired"), null);
  assert.equal(documentFor(nav).length, nav.length);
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

// the anchor ----------------

test("selection ids round-trip, one level or two", () => {
  assert.equal(selectionId("provider"), "provider");
  assert.equal(selectionId("provider", "models"), "provider/models");
  assert.deepEqual(parseSelection("provider"), { category: "provider", subgroup: null });
  assert.deepEqual(parseSelection("provider/models"), {
    category: "provider",
    subgroup: "models",
  });
  assert.equal(NAV_STORAGE_KEY, "omega.settings-category", "the key survives the model change");
});

test("resolveSelection tolerates a vanished category and a vanished child", () => {
  const nav = buildNav(withSubgroups([providerGroup(), commonGroup()]));
  assert.equal(resolveSelection(nav, "gone"), null);
  assert.equal(resolveSelection(nav, "provider/gone")?.subgroup, null);
  assert.equal(resolveSelection(nav, "provider/gone")?.category.id, "provider");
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

test("the column holds the four omega groups and one Modules row; no module stands in the column", () => {
  assert.deepEqual(
    OMEGA_GROUPS.map((g) => g.label),
    ["Updates", "Data", "Safety", "System"],
    "the four groups of omega, in order",
  );
  assert.ok(OMEGA_GROUPS.every((g) => g.line.trim().length > 0), "each group carries its true line");
  const column = tab.slice(tab.indexOf('class="settings-nav"'), tab.indexOf('class="settings-content"'));
  assert.match(column, /v-for="group in omegaGroups"/, "the four groups render from the one data table");
  assert.match(column, /:data-group="group\.id"/, "each group row carries its id");
  assert.match(column, /class="settings-nav-cat settings-nav-modules"/, "one row, Modules");
  assert.match(column, /<span class="settings-nav-label">Modules<\/span>/, "the row is named Modules");
  assert.match(column, /@click="pickPage\(MODULES_CATEGORY\)"/, "the row opens the modules page");
  assert.equal(
    (column.match(/class="settings-nav-cat/g) ?? []).length,
    2,
    "two button templates yield exactly five rows: the four groups and Modules",
  );
  assert.ok(!column.includes('v-for="row in moduleColumn"'), "no module row renders in the column");
  assert.ok(!column.includes('class="settings-nav-module"'), "the retired column module row is gone");
  assert.ok(!column.includes("settings-nav-module-name"), "the retired module name row is gone");
  assert.ok(!/MODULES\s*</.test(column), "no MODULES heading stands in the column");
});

test("the Modules page lists every module of the registry once, always-on on top, each part alphabetical", () => {
  const alwaysOn = ["agent-loop", "notifications", "observability", "prompt", "provider", "server"];
  const rows = REGISTRY_MODULES.map((name) => ({
    name,
    state: "mounted",
    toggleable: alwaysOn.includes(name) ? false : true,
    description: `${name} description`,
  }));
  const page = sortModuleRows(rows);
  assert.equal(new Set(page.map((r) => r.name)).size, REGISTRY_MODULES.length, "each module name once");
  assert.deepEqual(
    [...page.map((r) => r.name)].sort(),
    [...REGISTRY_MODULES].sort(),
    "every module of the registry is on the page",
  );
  const firstSwitchable = page.findIndex((r) => r.toggleable);
  assert.deepEqual(
    page.slice(0, firstSwitchable).map((r) => r.name),
    [...alwaysOn].sort(),
    "the always-on rows stand on top, alphabetical",
  );
  assert.deepEqual(
    page.slice(firstSwitchable).map((r) => r.name),
    REGISTRY_MODULES.filter((name) => !alwaysOn.includes(name)).sort(),
    "the switchable rows follow, alphabetical",
  );
  // the source: the Modules page renders every row with its description and its switch
  // (or its always-on chip), and a click on the name opens that module's page
  assert.match(modules, /sortModuleRows\(/, "the page reads the one server order");
  assert.match(modules, /v-for="row in rows"/, "the page renders every row");
  assert.match(modules, /:data-module="row\.name"/, "each row carries its wire module");
  assert.match(modules, /class="reg-row-sub-text extension-desc"/, "the row carries its description");
  assert.match(modules, /<TogglePill[\s\S]{0,400}class="module-toggle reg-row-ctrl"/, "a switchable row shows its switch");
  assert.match(modules, /v-else\s+class="module-alwayson reg-row-ctrl"[\s\S]{0,120}>always on<\/span>/, "an always-on row shows 'always on' in place of a switch");
  assert.match(modules, /@click="\$emit\('pick-module', row\.name\)"/, "a click on a module opens its page");
  assert.match(tab, /@pick-module="pickModule"/, "the pane opens the picked module's page");
});

test("the Modules page order: always-on on top, each part alphabetical, a switched-off row stays in place", () => {
  const rows = [
    { name: "zeta", toggleable: true, state: "mounted" },
    { name: "provider", toggleable: false, state: "mounted" },
    { name: "alpha", toggleable: true, state: "mounted" },
    { name: "agent-loop", toggleable: false, state: "mounted" },
    { name: "beta", toggleable: true, state: "disabled" },
    { name: "notifications", toggleable: false, state: "mounted" },
  ];
  const column = sortModuleRows(rows);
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

test("Technical info defaults off, is remembered, and hides the tools/commands lines; the always-on chip stays", () => {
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
  // off hides the lines about tools and commands; on shows them as today. The always-on
  // chip is a state, never a technical line: a module that cannot be switched off always
  // says so in place of a switch
  assert.match(modules, /const technicalOn = computed\(\(\) => props\.technical === true\)/);
  assert.match(modules, /v-if="technicalOn" class="extensions-summary"/);
  assert.match(modules, /v-if="technicalOn"\s+class="extension-meta"/);
  assert.match(modules, /v-if="technicalOn && !row\.hasUi"\s+class="extension-noui"/);
  assert.match(modules, /v-else\s+class="module-alwayson reg-row-ctrl"/);
  assert.match(modules, /v-if="isExpanded\(row\.name\) && technicalOn"\s+class="extension-detail"/);
  // the rows' names and switches are NEVER gated on it
  assert.match(modules, /v-if="seamAvailable && row\.toggleable"/);
  assert.match(modules, /class="extension-name extension-open-name reg-row-name"/);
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

test("the count beside a group is the number of rows the group shows now, through the Technical info switch", () => {
  const nav = buildNav(
    withSubgroups([
      group("store", "store", [knob("store.db_path", "database path"), knob("store.keep", "keep")]),
      group("sessions", "sessions", [knob("sessions.retention_days", "retention")]),
    ]),
  );
  const data = OMEGA_GROUPS.find((g) => g.id === "data")!;
  const isTechnical = (k: SettingKnob) => k.key === "store.db_path";
  // technical info off: the technical row does not count
  assert.deepEqual(groupTally(data, nav, {}, { technical: false, isTechnical }), {
    shown: 2,
    total: 3,
  });
  // on: every row counts
  assert.deepEqual(groupTally(data, nav, {}, { technical: true, isTechnical }), {
    shown: 3,
    total: 3,
  });
  // no row is marked at this base: every row shows either way
  assert.deepEqual(groupTally(data, nav, {}), { shown: 3, total: 3 });
  // a page that carries no knobs counts its reported rows (What omega sends)
  const safety = OMEGA_GROUPS.find((g) => g.id === "safety")!;
  assert.deepEqual(groupTally(safety, [...nav, sendsNavCategory(8)], { sends: 8 }), {
    shown: 8,
    total: 8,
  });
  // the pane reads the switch: the column count and the group page read the one tally
  assert.match(
    tab,
    /const groupCount = \(group: OmegaGroup\): number =>\s*groupTally\(group, nav\.value, groupCounts\.value, rowVisibility\.value\)\.shown;/,
  );
  assert.match(
    tab,
    /const rowVisibility = computed<RowVisibility>\(\(\) => \(\{\s*technical: technicalInfo\.value,\s*isTechnical: isTechnicalRow,\s*\}\)\)/,
    "the count follows the Technical info switch",
  );
  assert.match(tab, /<span class="settings-nav-count">\{\{ groupCount\(group\) \}\}<\/span>/, "the column prints the count beside the group");
});

test("the group page ends with its row count, the technical switch and the config file link", () => {
  assert.match(tab, /\{\{ currentGroupTally\.shown \}\} of \{\{ currentGroupTally\.total \}\} rows shown/, "the line names how many rows show");
  assert.match(tab, /:label="technicalLinkLabel"[\s\S]{0,120}@click="toggleTechnicalInfo\(\)">\{\{ technicalLinkLabel \}\}<\/BandButton>/, "one link switches the technical rows");
  assert.match(tab, /label="open the config file"[\s\S]{0,200}@click="openConfigFile\(\)">open the config file<\/BandButton>/, "one link opens the config file");
  assert.match(
    tab,
    /function openConfigFile\(\) \{\s*const ref = configFileRef\(configPath\.value\);\s*if \(ref\) openViewerRef\?\.\(ref\);/,
    "the link opens the settings file through a ref rooted at the file's folder",
  );
  assert.match(
    tab,
    /fetchResolvedState\(\)[\s\S]{0,140}configPath\.value = state\.config_path;/,
    "the resolved state names the settings file",
  );
});

test("the config file ref roots the read at the file's folder and keeps the name relative", () => {
  // GET /files/read refuses every absolute path; the ref sends the config dir as the
  // workspace root and the bare file name, the shape the read jail accepts.
  assert.deepEqual(configFileRef("C:\\Users\\User\\.omega\\config\\config.yaml"), {
    kind: "file",
    name: "config.yaml",
    workspace: "C:\\Users\\User\\.omega\\config",
  });
  assert.deepEqual(configFileRef("/home/endo/.omega/config/config.yaml"), {
    kind: "file",
    name: "config.yaml",
    workspace: "/home/endo/.omega/config",
  });
  assert.deepEqual(configFileRef("C:\\config.yaml"), {
    kind: "file",
    name: "config.yaml",
    workspace: "C:\\",
  });
  for (const path of ["C:\\Users\\u\\.omega\\config\\config.yaml", "/home/u/.omega/config/config.yaml"]) {
    const ref = configFileRef(path);
    if (!ref) throw new Error(`no ref for ${path}`);
    assert.ok(validViewerRef(ref), "the ref passes the viewer's own validation");
    assert.ok(!ref.name.includes("/") && !ref.name.includes("\\"), "the name is one relative segment");
    assert.ok(!ref.name.startsWith("/") && !ref.name.startsWith("\\"), "the name is never absolute");
    assert.ok(ref.workspace && !ref.workspace.endsWith("config.yaml"), "the workspace is the folder");
  }
  assert.equal(configFileRef(""), null, "no resolved config path -> no ref");
  assert.equal(configFileRef("   "), null);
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
    "tools",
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
  for (const id of OLD_PAGES) {
    if (id === MODULES_CATEGORY) continue;
    assert.ok(placed.has(id), `old page ${id} stands in a group or under a module`);
  }
  assert.ok(
    !placed.has(MODULES_CATEGORY),
    "modules is no page of a group - it is the column's own Modules row",
  );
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
  assert.equal(columnHits(filterSettingRows(groups, "model"), nav, () => "")[0]!.label, "model name");
  // the source: the column's search is the one query ref, and a hit opens its page
  assert.match(tab, /const searchHits = computed<ColumnHit\[\]>\(\(\) => \{/, "the hits are the column's own list");
  assert.match(tab, /const knobs = columnHits\(\s*filterSettingRows\(allGroups\.value, query\.value\),\s*nav\.value,\s*placeLabelOf,\s*\)/, "one filter across every setting, never the shown subset");
  assert.match(tab, /return \[\.\.\.knobs, \.\.\.moduleHits\(query\.value, moduleColumn\.value\)\]/, "the search also lists the matching modules");
  assert.match(tab, /function openHit\(hit: ColumnHit\) \{\s*query\.value = "";[\s\S]{0,260}choose\(hit\.page\);/, "a hit click opens the page that holds the setting");
  assert.match(tab, /v-for="hit in searchHits"[\s\S]{0,260}@click="openHit\(hit\)"/, "the column renders the hits as clickable rows");
  assert.match(tab, /class="settings-nav-search"[\s\S]{0,120}<SearchInput\s+v-model="query"/, "the search heads the left column");
});

test("the column search finds every module too", () => {
  const rows = [
    { name: "cron", label: "cron", description: "jobs that run on a schedule" },
    { name: "server", label: "API server", description: "the API server" },
  ];
  const hits = moduleHits("cron", rows);
  assert.equal(hits.length, 1);
  assert.equal(hits[0]!.key, "module:cron");
  assert.equal(hits[0]!.page, "module:cron", "a module hit opens that module's page");
  assert.equal(hits[0]!.place, "Modules");
  assert.equal(moduleHits("api", rows)[0]!.label, "API server", "the label matches too");
  assert.equal(moduleHits("schedule", rows).length, 1, "the description matches too");
  assert.deepEqual(moduleHits("   ", rows), [], "a blank query has no module hit");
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
  assert.match(tab, /@click="pickPage\(MODULES_CATEGORY\)"/, "the Modules row opens the modules page");
  assert.match(tab, /@click="pickPage\(pg\.id\)"/, "every page row is a pick");
  assert.match(tab, /:data-group="group\.id"/, "the group row carries its id");
  assert.match(tab, /:class="\{ active: activeGroupId === group\.id \}"/, "the group row marks the active pick");
  assert.match(tab, /:class="\{ active: modulesShown \}"/, "the Modules row marks the active page");
  assert.match(tab, /:aria-current="modulesShown \? 'true' : undefined"/);
  assert.match(modules, /@click="\$emit\('pick-module', row\.name\)"/, "a module row on the Modules page opens its module page");
});

test("a module switch never picks the module; the row's name does", () => {
  assert.match(modules, /@click="onToggle\(row, row\.state !== 'mounted'\)"/, "the switch commits the toggle only");
  assert.match(modules, /@click="\$emit\('pick-module', row\.name\)"/, "the name opens the module page");
  assert.match(
    modules,
    /async function onToggle\(row: ToggleRow, checked: boolean\) \{\s*if \(busy\.value !== null\) return;/,
    "one flight at a time",
  );
  assert.match(modules, /await commitModuleToggle\(row\.name, checked\)/, "the one write path");
  assert.match(
    tab,
    /async function onModuleToggle\(row: ModuleRow, enable: boolean\) \{\s*if \(moduleToggleBusy\.value !== null\) return;/,
    "the module page's switch takes the pane's one flight gate",
  );
  assert.match(tab, /await commitModuleToggle\(row\.name, enable\)/, "the module page's switch takes the pane's one write path");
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

test("the content head is gone: no scope strip and no mirror stripe", () => {
  for (const dead of [
    "settings-content-head",
    "settings-scopes",
    "settings-scope-tab",
    "role=\"tablist\"",
    "settings-content-bar",
    "settings-content-title",
    "barTitle",
    "barCount",
  ]) {
    assert.ok(!tab.includes(dead), `the scope strip and its vocabulary are gone (${dead})`);
  }
  assert.match(tab, /<section class="settings-content">\s*<p v-if="loadError" class="settings-error">/, "the content pane opens on the body");
});

test("the modified-only switch and the config menu sit in the band; the search in the column", () => {
  const bar = tab.match(/<div class="settings-filterbar">[\s\S]*?<div class="settings-config"/)?.[0] ?? "";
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

test("the search stays ONE filter, wired to filterSettingRows", () => {
  assert.match(tab, /filterSettingRows\(allGroups\.value, query\.value\)/);
  assert.equal((tab.match(/<SearchInput/g) ?? []).length, 1, "one input, not one per screen");
  assert.match(tab, /if \(query\.value\.trim\(\) === ""\) return \[\];/, "no query is the empty hit list");
  assert.match(tab, /const searching = computed\(\(\) => query\.value\.trim\(\) !== ""\);/, "the live query is the column's own state");
});

// the retired one-document scroll clamp, spy and pane-scroll tracking ------------

test("the column pane carries no clamp, spy or pane-scroll tracking", () => {
  for (const dead of [
    "clampedRange(",
    "clampEndFollow(",
    "applyClamp(",
    "notePaneScroll(",
    "scheduleClamp(",
    "spyAnchorMayWrite(",
    "anchorTrace",
    "spyLocked",
    "PANE_SCROLL_GAP_MS",
  ]) {
    assert.ok(!tab.includes(dead), `the column pane carries no ${dead}`);
  }
  for (const gone of [
    "export function clampedRange(",
    "export function clampEndFollow(",
    "export function paneScrollIsUser(",
    "export function paneScrollOwns(",
    "export function spyAnchorMayWrite(",
    "export function buildSpyTargets(",
    "export function sectionFilter(",
    "export function anchorSelection(",
    "export function expandedCategoryIds(",
    "export function matchingCategoryIds(",
  ]) {
    assert.ok(!navSource.includes(gone), `the retired helper is gone: ${gone}`);
  }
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
    /watch\(nav, \(next\) => \{\s*const current = pick\.value;\s*if \(current\.kind === "page" && selectionLost\(next, \[selection\.value\]\)\) selection\.value = null;\s*\}\);/,
    "the watcher normalises a page pick when the live nav drops its category",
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
  // the column rows are native buttons carrying their own names (group, Modules, page)
  assert.match(pane, /class="settings-nav-cat settings-nav-group"/);
  assert.match(pane, /class="settings-nav-cat settings-nav-modules"/);
  assert.match(pane, /class="settings-page-row"/);
  // the anchored config menu names the document it writes in the shared menu's caption
  assert.match(pane, /caption: configTargetLabel/);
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

// the settings page's FOUR GROUPS ------------------------------------------
// every row: a plain name, one line of help, the default and a reset; a technical row
// hides while Technical info is off.

// the 33 rows of the four omega groups at the short page (Updates 4, Data 3, Safety 6,
// System 20). A row added or removed on the page lands here.
const FOUR_GROUP_KEYS = [
  "updates.channel", "updates.auto_check", "updates.auto_update", "updates.managed",
  "store.db_path", "sessions.retention_days", "sessions.summarize_after_hours",
  "trust.approval.mode", "trust.approval.policy_file", "trust.approval.monitor",
  "trust.approval.judge_fail_closed", "trust.verdict.timeout_s", "trust.levels_file",
  "server.port", "shell", "server.default_workspace", "server.bind", "server.run_timeout",
  "server.cron_heartbeat_timeout", "compaction.max_tool_output",
  "compaction.max_tool_result_tokens", "logging.enabled", "logging.file", "desktop.instances",
  "desktop.start_minimized", "desktop.minimize_to_tray", "desktop.close_to_tray",
  "http_timeout", "chat.show_thinking", "chat.color_mode", "chat.theme", "chat.appearance",
  "chat.tool_display", "chat.thinking_display", "dock.bottom_width",
];
const CLIENT_GROUP_KEYS = [
  "chat.show_thinking", "chat.color_mode", "chat.theme", "chat.appearance",
  "chat.tool_display", "chat.thinking_display", "dock.bottom_width",
];
const SERVER_GROUP_KEYS = FOUR_GROUP_KEYS.filter((k) => !CLIENT_GROUP_KEYS.includes(k));

const fourGroupFixture = (): SettingGroup[] => {
  const page = (key: string, keys: string[]): SettingGroup =>
    group(
      key,
      key,
      keys.map((k) =>
        knob(k, k, k === "desktop.instances" ? [] : "v", {
          default: k === "desktop.instances" ? [] : "d",
          help: `help for ${k}`,
        }),
      ),
    );
  return [
    page("updates", ["updates.channel", "updates.auto_check", "updates.auto_update", "updates.managed"]),
    page("store", ["store.db_path"]),
    page("sessions", ["sessions.retention_days", "sessions.summarize_after_hours"]),
    page("trust", [
      "trust.approval.mode", "trust.approval.policy_file", "trust.approval.monitor",
      "trust.approval.judge_fail_closed", "trust.verdict.timeout_s", "trust.levels_file",
    ]),
    page("server", [
      "server.port", "server.default_workspace", "server.bind", "server.run_timeout",
      "server.cron_heartbeat_timeout",
    ]),
    page("shell", ["shell"]),
    page("logging", ["logging.enabled", "logging.file"]),
    page("tools", ["compaction.max_tool_output", "compaction.max_tool_result_tokens"]),
    page("runtime", ["http_timeout"]),
    page("desktop", [
      "desktop.instances", "desktop.start_minimized", "desktop.minimize_to_tray",
      "desktop.close_to_tray",
    ]),
    page("chat", [
      "chat.show_thinking", "chat.color_mode", "chat.theme", "chat.appearance",
      "chat.tool_display", "chat.thinking_display",
    ]),
    page("dock", ["dock.bottom_width"]),
  ];
};

test("every row of the four groups is marked person or technical, and the mark table names exactly those rows", () => {
  assert.deepEqual(Object.keys(ROW_MARKS).sort(), [...FOUR_GROUP_KEYS].sort());
  for (const key of FOUR_GROUP_KEYS) {
    const mark = ROW_MARKS[key];
    assert.ok(mark === "person" || mark === "technical", `${key} carries one mark`);
  }
  // the marks are the two named sets; each row lands in exactly one of them
  const technical = FOUR_GROUP_KEYS.filter((k) => ROW_MARKS[k] === "technical");
  const person = FOUR_GROUP_KEYS.filter((k) => ROW_MARKS[k] === "person");
  assert.deepEqual([...technical, ...person].sort(), [...FOUR_GROUP_KEYS].sort(), "every row is in one set");
  assert.ok(technical.includes("compaction.max_tool_output"), "a result limit is a technical row");
  assert.ok(technical.includes("compaction.max_tool_result_tokens"), "a result limit is a technical row");
  assert.equal(isTechnicalRow(knob("store.db_path", "Database file")), true);
  assert.equal(isTechnicalRow(knob("server.port", "Port")), false);
  assert.equal(isTechnicalRow(knob("unmarked.row", "Unmarked")), false, "a row without a mark shows");
});

test("every row of the four groups carries a plain name, a line of help and a default", () => {
  const goSettings = readFileSync(`${root}/../cmd/omega/settings.go`, "utf8");
  for (const key of SERVER_GROUP_KEYS) {
    const at = goSettings.indexOf(`Key: "${key}",`);
    assert.ok(at > 0, `${key} stands in cmd/omega/settings.go`);
    const next = goSettings.indexOf("{Key:", at + 1);
    const chunk = goSettings.slice(at, next > at ? next : at + 900);
    const name = chunk.match(/Label: "([^"]+)"/);
    assert.ok(name && name[1]!.trim().length > 0, `${key}: plain name`);
    assert.notEqual(name![1], key, `${key}: the name is a plain name, not the key`);
    assert.doesNotMatch(name![1]!, /_/, `${key}: the plain name has no key spelling`);
    const help = chunk.match(/Help:\s*"([^"]+)"/);
    assert.ok(help && help[1]!.trim().length > 0, `${key}: one line of help`);
    assert.match(help![1]!, /\.$/, `${key}: the help is one line`);
    assert.match(chunk, /Default:/, `${key}: a default rides the row`);
  }
  // the client rows live in SettingsTab.vue: each literal carries name, help and default
  for (const key of CLIENT_GROUP_KEYS) {
    const at = tab.indexOf(`key: "${key}"`);
    assert.ok(at > 0, `${key} stands in SettingsTab.vue`);
    const chunk = tab.slice(at, at + 700);
    assert.match(chunk, /label:\s*"/, `${key}: plain name`);
    assert.match(chunk, /help:\s*/, `${key}: line of help`);
    assert.match(chunk, /default:\s*/, `${key}: default`);
  }
  // the template draws name, key (only with Technical info on), help, default and reset
  assert.match(tab, /<span class="setting-name">\{\{ knob\.label \}\}<\/span>/);
  assert.match(tab, /<span v-if="technicalInfo" class="setting-key">\{\{ knob\.key \}\}<\/span>/);
  assert.match(tab, /<p v-if="knob\.help" class="setting-help">\{\{ knob\.help \}\}<\/p>/);
  assert.match(tab, /v-if="knobHasDefault\(knob\.default\)" class="setting-default">default \{\{ formatDefault\(knob\.default\) \}\}/);
});

test("Technical info off hides every technical row; on shows all rows; the group count follows", () => {
  const nav = buildNav(withSubgroups(fourGroupFixture()));
  const off = { technical: false, isTechnical: isTechnicalRow };
  const on = { technical: true, isTechnical: isTechnicalRow };
  const keysOf = (doc: ReturnType<typeof documentFor>) =>
    doc.flatMap((s) => s.blocks.flatMap((b) => b.knobs.map((k) => k.key)));
  const shownOff = keysOf(documentFor(nav, { visibility: off }));
  const shownOn = keysOf(documentFor(nav, { visibility: on }));
  const personRows = FOUR_GROUP_KEYS.filter((k) => ROW_MARKS[k] === "person");
  const technicalRows = FOUR_GROUP_KEYS.filter((k) => ROW_MARKS[k] === "technical");
  assert.equal(shownOff.length, personRows.length, "Technical info off shows the person rows");
  assert.ok(shownOff.every((k) => ROW_MARKS[k] === "person"), "no technical row shows while the switch is off");
  assert.equal(shownOn.length, FOUR_GROUP_KEYS.length, "Technical info on shows every row of the four groups");
  assert.equal(new Set(shownOn).size, FOUR_GROUP_KEYS.length, "every row shows once");
  assert.equal(shownOff.length + technicalRows.length, shownOn.length, "the switch hides exactly the technical rows");
  // the counts beside the groups: off / total, then on / total
  const byId = Object.fromEntries(OMEGA_GROUPS.map((g) => [g.id, g]));
  assert.deepEqual(groupTally(byId["updates"]!, nav, {}, off), { shown: 3, total: 4 });
  assert.deepEqual(groupTally(byId["data"]!, nav, {}, off), { shown: 2, total: 3 });
  assert.deepEqual(groupTally(byId["safety"]!, nav, {}, off), { shown: 3, total: 6 });
  // the system group counts its own pages row by row, so a new page moves the count
  const systemRows = byId["system"]!.pages.flatMap(
    (id) => nav.find((c) => c.id === id)?.knobs ?? [],
  );
  assert.deepEqual(groupTally(byId["system"]!, nav, {}, on), {
    shown: systemRows.length,
    total: systemRows.length,
  });
  assert.deepEqual(groupTally(byId["system"]!, nav, {}, off), {
    shown: systemRows.filter((k) => rowShown(k, off)).length,
    total: systemRows.length,
  });
  assert.ok(
    byId["system"]!.pages.includes("tools"),
    "the tool result limits sit on their own page of the system group",
  );
  // a page's row count reads the same switch
  assert.deepEqual(
    groupPages(byId["data"]!, nav, {}, off).map((p) => p.count),
    [0, 2],
    "store has only a technical row (0 while off); sessions holds two person rows",
  );
  assert.deepEqual(groupPages(byId["data"]!, nav, {}, on).map((p) => p.count), [1, 2]);
  // rowShown: off hides technical, on shows, no mark shows
  assert.equal(rowShown(knob("store.db_path", "Database file"), off), false);
  assert.equal(rowShown(knob("store.db_path", "Database file"), on), true);
  assert.equal(rowShown(knob("server.port", "Port"), off), true);
  // the pane feeds the ONE visibility to the document and to the tally
  assert.match(tab, /visibility: rowVisibility\.value,/);
  assert.match(tab, /groupPages\(group, nav\.value, groupCounts\.value, rowVisibility\.value\)/);
});

test("the search finds a hidden technical row by its plain name and by its technical key", () => {
  const groups = [
    group("updates", "updates", [
      knob("updates.managed", "Who installs updates", "auto", { help: "Auto lets a release build update itself." }),
      knob("updates.channel", "Update channel", "stable", { help: "Stable gets finished releases." }),
    ]),
    group("store", "store", [
      knob("store.db_path", "Database file", "omega.db", { help: "The SQLite file that holds your chats." }),
    ]),
  ];
  assert.equal(ROW_MARKS["updates.managed"], "technical");
  assert.equal(ROW_MARKS["store.db_path"], "technical");
  // by plain name (technical row, hidden while the switch is off)
  const byName = filterSettingRows(groups, "who installs");
  assert.deepEqual(byName.flatMap((g) => g.knobs.map((k) => k.key)), ["updates.managed"]);
  // by technical key
  const byKey = filterSettingRows(groups, "store.db_path");
  assert.deepEqual(byKey.flatMap((g) => g.knobs.map((k) => k.key)), ["store.db_path"]);
  const byKey2 = filterSettingRows(groups, "updates.managed");
  assert.deepEqual(byKey2.flatMap((g) => g.knobs.map((k) => k.key)), ["updates.managed"]);
  // the column lists the hit and names its place
  const nav = buildNav(withSubgroups(groups));
  const hits = columnHits(filterSettingRows(groups, "database file"), nav, () => "Data");
  assert.equal(hits.length, 1);
  assert.equal(hits[0]!.key, "store.db_path");
  assert.equal(hits[0]!.label, "Database file");
  assert.equal(hits[0]!.page, "store");
  // the pane searches with the key-aware matcher and a technical hit turns the switch on
  assert.match(tab, /filterSettingRows\(allGroups\.value, query\.value\)/);
  assert.match(tab, /if \(knob && isTechnicalRow\(knob\)\) setTechnicalInfo\(true\);/);
});

test("the default line formats every default shape; empty is the word empty", () => {
  assert.equal(formatDefault(""), "empty");
  assert.equal(formatDefault("omega.db"), "omega.db");
  assert.equal(formatDefault(true), "on");
  assert.equal(formatDefault(false), "off");
  assert.equal(formatDefault(90), "90");
  assert.equal(formatDefault(0), "0");
  assert.equal(formatDefault([]), "none");
  assert.equal(formatDefault(null), "");
  assert.equal(formatDefault(undefined), "");
});

test("a row at its default shows a grey reset that does nothing; a changed row resets to the default", () => {
  // the reset is shown for every row with a default; it is disabled (and the handler
  // guards) while the value equals the default
  assert.match(tab, /const canReset = \(_group: SettingGroup, knob: SettingKnob\): boolean =>\s*knobHasDefault\(knob\.default\);/);
  assert.match(tab, /:disabled="!isModified\(owner\(knob\), knob\)"/);
  assert.match(tab, /v-if="canReset\(owner\(knob\), knob\)"\s*class="setting-reset"/);
  assert.match(tab, /function resetKnob\(group: SettingGroup, knob: SettingKnob\) \{\s*if \(!knobHasDefault\(knob\.default\)\) return;\s*if \(!isModified\(group, knob\)\) return;/);
  assert.match(tab, /const def = knob\.default;[\s\S]{0,260}writeDraft\(knob\.key, def\);/);
  // a changed value differs from the default; a value at the default does not
  const port = knob("server.port", "Port", 9000, { default: 8099, type: "number" });
  assert.equal(knobDiffersFromDefault(9000, port.default), true);
  assert.equal(knobDiffersFromDefault(8099, port.default), false);
  assert.equal(knobDiffersFromDefault("", ""), false);
});

test("server.bind says in one line that it is kept in config.yaml and its control is disabled", () => {
  assert.deepEqual(Object.keys(READONLY_ROWS), ["server.bind"]);
  assert.equal(rowReadonly("server.bind"), true);
  assert.equal(rowReadonly("server.port"), false);
  assert.ok(rowReadonlyNote("server.bind").length > 0);
  assert.match(rowReadonlyNote("server.bind"), /config\.yaml/);
  assert.match(tab, /:disabled="rowReadonly\(knob\.key\)"/);
  assert.match(tab, /v-if="rowReadonly\(knob\.key\)" class="setting-readonly">\{\{ rowReadonlyNote\(knob\.key\) \}\}/);
});
