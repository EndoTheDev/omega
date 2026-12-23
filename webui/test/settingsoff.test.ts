// omega webui: an entry whose module is OFF - greyed with an off mark in the nav, one
// line + one switch on its page, the rows read-only, and an entry no module owns
// untouched. The module state is the shared store (GET /modules), never a second copy.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import {
  buildNav,
  documentFor,
  moduleOffName,
} from "../app/components/settings/settingsNav.ts";
import {
  normalizeSettingsPayload,
  type SettingGroup,
  type SettingKnob,
} from "../app/composables/omega.ts";

const root = join(dirname(fileURLToPath(import.meta.url)), "..", "..");
const read = (p: string) => readFileSync(join(root, p), "utf8");
const pane = read("webui/app/components/settings/SettingsTab.vue");
const navSource = read("webui/app/components/settings/settingsNav.ts");

const knob = (key: string): SettingKnob => ({ key, label: key, type: "text", value: "" });
const group = (key: string, module?: string): SettingGroup => ({
  key,
  label: key,
  knobs: [knob(`${key}.one`)],
  ...(module ? { module } : {}),
});

const trust = () => group("trust", "trust");
const chat = () => group("chat");

// the wire names the module ------------------------------------------

test("a group's module rides the wire; a junk one drops", () => {
  const out = normalizeSettingsPayload({
    groups: [
      { key: "compaction", label: "compaction", knobs: [knob("compaction.enabled")], module: "compactor" },
      { key: "logging", label: "logging", knobs: [knob("logging.enabled")] },
      { key: "odd", label: "odd", knobs: [knob("odd.one")], module: 7 },
      { key: "empty", label: "empty", knobs: [knob("empty.one")], module: "" },
    ],
  });
  const byKey = new Map(out.groups.map((g) => [g.key, g]));
  // the group key and the module name differ for compaction: the wire carries compactor
  assert.equal(byKey.get("compaction")?.module, "compactor");
  // no module field at all: the entry is not module-owned (logging's logger is always on)
  assert.equal("module" in (byKey.get("logging") ?? {}), false);
  assert.equal("module" in (byKey.get("odd") ?? {}), false);
  assert.equal("module" in (byKey.get("empty") ?? {}), false);
});

// the nav and the document carry it ----------------------------------

test("the nav and the document carry a group's module; an unowned entry carries none", () => {
  const nav = buildNav([trust(), chat()]);
  assert.equal(nav[0].module, "trust");
  assert.equal("module" in nav[1], false);

  const sections = documentFor(nav);
  assert.equal(sections[0].module, "trust");
  assert.equal("module" in sections[1], false);
});

// the off mark -------------------------------------------------------

test("the off mark answers only for an owned module the known state reports off", () => {
  const off = new Set(["trust"]);
  assert.equal(moduleOffName("trust", off, true), "trust");
  // an unreconciled state claims nothing: the cache alone never greys an entry
  assert.equal(moduleOffName("trust", off, false), "");
  assert.equal(moduleOffName("memory", off, true), "");
  // an entry no module owns is untouched in every state
  assert.equal(moduleOffName(undefined, off, true), "");
});

// the pane's wiring --------------------------------------------------

test("the pane reads the ONE module store and refreshes it when it opens", () => {
  assert.match(
    pane,
    /import \{\s*commitModuleToggle,\s*loadModules,\s*moduleRows,\s*modulesKnown,\s*modulesOff,?\s*\} from "~\/composables\/moduleState";/,
  );
  assert.match(
    pane,
    /import \{\s*moduleLabel,\s*sortModuleRows\s*\} from "\.\.\/shell\/extensionsRows";/,
    "the column rows and order read the shell's one row model",
  );
  // opening the pane re-reads the module list, so a switch made in another window is true
  assert.match(pane, /onMounted\(\(\) => \{[\s\S]*?void loadModules\(\)\.catch\(\(\) => \{\}\);/);
  // the nav and the page answer through the SAME helper, fed by the store
  assert.match(
    pane,
    /const catOff = \(cat: NavCategory\): string =>\s*moduleOffName\(cat\.module, modulesOff\.value, modulesKnown\.value\)/,
  );
  assert.match(
    pane,
    /const sectionOff = \(section: DocSection\): string =>\s*moduleOffName\(section\.module, modulesOff\.value, modulesKnown\.value\)/,
  );
  assert.match(navSource, /export function moduleOffName\(/);
});

test("an off module row is greyed on the Modules page", () => {
  const section = read("webui/app/components/settings/ModulesSection.vue");
  assert.match(section, /'module-off': row\.state === 'disabled'/);
  assert.match(section, /\.extension-row\.module-off \.extension-name \{/);
});

test("the page of an off module is one line and one switch", () => {
  assert.match(pane, /v-if="sectionOff\(section\)"/);
  assert.match(pane, /The \{\{ sectionOff\(section\) \}\} module is off\./);
  assert.match(pane, /@click="enableModule\(sectionOff\(section\)\)"/);
  // the button commits the module toggle - the modules section's own write path
  assert.match(pane, /await commitModuleToggle\(name, true\);/);
  assert.match(pane, /if \(moduleBusy\.value !== null\) return;/);
});

test("no editor renders while the module is off", () => {
  // the off line is the v-if arm; every row (the blocks loop) lives in the v-else arm,
  // so the stored values are never edited and no settings write can be sent
  assert.match(
    pane,
    /v-if="sectionOff\(section\)"[\s\S]*?<template v-else>[\s\S]*?v-for="block in section\.blocks"/,
  );
});

test("an entry no module owns is untouched", () => {
  // the nav's off class is bound to the helper, which answers "" without a module, so a
  // chat/dock/developer row carries neither the grey nor the mark
  const nav = buildNav([chat()]);
  assert.equal(moduleOffName(nav[0].module, new Set(["chat"]), true), "");
  assert.doesNotMatch(pane, /off: !!/);
  assert.doesNotMatch(pane, /modulesOff\.value\.has\(cat\./);
});
