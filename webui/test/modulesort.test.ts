// omega webui: ONE ORDER EVERYWHERE.
//
// The module list leads with the always-on rows (the wire's toggleable flag), then the
// switchable rows, each block name-ascending. Every other registry list sorts by its own
// name with the SAME compare: plain code point, never a locale compare - so "Alpha" leads
// "beta" and the order is the same on every machine.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import {
  compareModuleRows,
  extensionsRows,
  sortModuleRows,
} from "../app/components/shell/extensionsRows.ts";
import { toolGroups } from "../../harness/tools/ui/toolRows.ts";
import type { ModuleRow, OmegaExtension } from "../app/composables/omega.ts";

const root = fileURLToPath(new URL("..", import.meta.url));

const ext = (name: string): OmegaExtension =>
  ({
    name,
    description: "",
    commands: 0,
    seams: [],
    tool_names: [],
    command_names: [],
  }) as OmegaExtension;

const mod = (
  name: string,
  toggleable: boolean,
  state: "mounted" | "disabled" = "mounted",
): ModuleRow => ({ name, state, toggleable, dependents: [] });

// the lane's mounted inventory in MOUNT order: dependency order, never alphabetical
const MOUNTED = [
  ext("observability"),
  ext("agent-loop"),
  ext("provider"),
  ext("store"),
  ext("skills"),
  ext("prompt"),
  ext("kanban"),
  ext("browser"),
  ext("server"),
];

// GET /modules, tier flags as the lane serves them
const MODULES = [
  mod("store", true),
  mod("kanban", true),
  mod("agent-loop", false),
  mod("browser", true),
  mod("server", false),
  mod("skills", true),
  mod("provider", false),
  mod("prompt", false),
  mod("observability", false),
];

const ORDER = [
  "agent-loop",
  "observability",
  "prompt",
  "provider",
  "server",
  "browser",
  "kanban",
  "skills",
  "store",
];

test("the compare is plain code point, never a locale compare", () => {
  const rows = sortModuleRows([
    { name: "zeta", toggleable: true },
    { name: "Alpha", toggleable: true },
    { name: "beta", toggleable: true },
    { name: "Zeta", toggleable: true },
  ]);
  assert.deepEqual(
    rows.map((r) => r.name),
    ["Alpha", "Zeta", "beta", "zeta"],
    "upper case sorts before lower case: a locale compare would answer Alpha, beta, Zeta, zeta",
  );
  assert.ok(compareModuleRows({ name: "Zeta", toggleable: true }, { name: "beta", toggleable: true }) < 0);
  assert.ok(compareModuleRows({ name: "beta", toggleable: true }, { name: "beta", toggleable: true }) === 0);
});

test("the always-on block leads, each block name-ascending", () => {
  const rows = sortModuleRows([
    { name: "kanban", toggleable: true },
    { name: "server", toggleable: false },
    { name: "web", toggleable: true },
    { name: "agent-loop", toggleable: false },
    { name: "provider", toggleable: false },
    { name: "browser", toggleable: true },
  ]);
  assert.deepEqual(
    rows.map((r) => r.name),
    ["agent-loop", "provider", "server", "browser", "kanban", "web"],
  );
});

test("the settings rows read the order GET /modules serves", () => {
  const rows = sortModuleRows(extensionsRows(MOUNTED, [], MODULES));
  assert.deepEqual(rows.map((r) => r.name), ORDER);
});

test("a toggled-off row keeps its slot", () => {
  const off = MODULES.map((m) =>
    m.name === "browser" ? { ...m, state: "disabled" as const } : m,
  );
  const rows = sortModuleRows(extensionsRows(MOUNTED, [], off));
  assert.deepEqual(rows.map((r) => r.name), ORDER);
});

test("an unmounted module lands in its alphabetical slot, not the tail", () => {
  const rows = sortModuleRows(
    extensionsRows(
      [ext("kanban"), ext("skills")],
      [],
      [mod("kanban", true), mod("skills", true), mod("cron", true, "disabled")],
    ),
  );
  assert.deepEqual(rows.map((r) => r.name), ["cron", "kanban", "skills"]);
});

test("the settings section applies the one order after the merge", () => {
  const section = readFileSync(`${root}app/components/settings/ModulesSection.vue`, "utf8");
  assert.match(
    section,
    /sortModuleRows\(\s*extensionsRows\(/,
    "the merged rows run through the shared comparator, not a second order",
  );
});

test("the tools tab sorts its groups and their rows by the same rule", () => {
  const groups = toolGroups({
    modules: [
      { name: "zeta", tools: [{ name: "zeta.b", description: "" }, { name: "zeta.A", description: "" }] },
      { name: "Alpha", tools: [{ name: "Alpha.x", description: "" }] },
    ],
  });
  assert.deepEqual(groups.map((g) => g.name), ["Alpha", "zeta"]);
  assert.deepEqual(groups[1]!.tools.map((t) => t.name), ["zeta.A", "zeta.b"]);
});
