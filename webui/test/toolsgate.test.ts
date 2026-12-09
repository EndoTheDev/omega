// omega webui: the tools module's master cut on the SETTINGS rows.
//
// The loop's four built-ins are the tools module's charge: the settings row lists them
// under that module, marked "always on while the module is on", with no individual toggle.
// The row's own tool count stays the module's own tools - the built-ins ride the payload's
// separate array, so they never inflate the count. Off, /tool-registry names no built-in
// and the marker line does not render. Structural source assertions: no DOM in this suite.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

const root = fileURLToPath(new URL("..", import.meta.url));
const read = (rel: string) => readFileSync(`${root}/${rel}`, "utf8");

const section = read("app/components/settings/ModulesSection.vue");

test("the settings row carries the built-ins, read off the registry payload", () => {
  assert.match(
    section,
    /const registry = await fetchToolRegistry\(\)/,
    "the one registry payload is the built-ins' source",
  );
  assert.match(
    section,
    /builtins\.value = \(registry\.builtins \?\? \[\]\)\.map/,
    "the payload's built-ins land in the row model",
  );
  assert.match(
    section,
    /module: b\.module \?\? "tools"/,
    "the owning module rides the built-in row, defaulting to the tools switch",
  );
});

test("the built-ins render under the module that owns them, marked always on", () => {
  assert.match(
    section,
    /builtinNamesFor\(row\.name\)/,
    "the row asks for its own built-ins, never a global tail",
  );
  assert.match(
    section,
    /v-if="builtinNamesFor\(row\.name\)\.length"/,
    "no built-ins, no row: off, the marker line disappears",
  );
  assert.match(
    section,
    /always on while the module is on/,
    "the marker states the condition in so many words",
  );
});

test("the built-ins carry no individual toggle", () => {
  const start = section.indexOf("builtins");
  assert.ok(start > 0, "the built-ins line renders");
  const block = section.slice(start - 400, section.indexOf("commands", start));
  assert.equal(block.includes("<TogglePill"), false, "no pill on a built-in line");
  assert.equal(block.includes("@click"), false, "nothing on the line is clickable");
});

test("the module row's tool count stays the module's own tools", () => {
  assert.match(
    section,
    /registry\.modules\.map\(\(m\) => \[m\.name, m\.tools\?\.length \?\? 0\]/,
    "the count is the module's own tool rows, never the built-ins array",
  );
  const countLine = section.match(/toolCounts\.value = new Map\([\s\S]*?\);/)?.[0] ?? "";
  assert.ok(countLine.length > 0, "the count assignment renders");
  assert.equal(countLine.includes("builtins"), false, "the built-ins never feed the count");
});
