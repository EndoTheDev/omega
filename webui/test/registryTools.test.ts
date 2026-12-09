// omega webui: the TOOLS tab - the tool-first panel model.
//
// The panel is built from ONE payload (GET /tool-registry): modules are group headers,
// their tools list under them with the live registry description, and the loop's
// built-ins ride a read-only tail group. These tests run the pure model; the rendered
// result - counts, collapse, search, the not-offered marker - is journey 114's job.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import {
  builtinRows,
  isGroupOpen,
  MODULE_ONE_LINERS,
  moduleToggleTargets,
  toolGroups,
  type RegistryWire,
} from "../../harness/tools/ui/toolRows.ts";
import { filterToolGroups, matchCount } from "../../harness/tools/ui/search.ts";
import { registryNote } from "../app/composables/omega.ts";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");
const toolsSrc = readFileSync(join(root, "harness", "tools", "ui", "ToolsList.vue"), "utf8");

const payload = (): RegistryWire => ({
  modules: [
    {
      name: "terminal",
      description: "shell: the agent's shell tool family",
      enabled: true,
      toggleable: true,
      tools: [
        { name: "shell.run", description: "run a command", offered: true },
        { name: "shell.kill", description: "kill a shell", offered: true },
      ],
    },
    {
      name: "files",
      description: "Files: the consolidated file tool",
      enabled: true,
      toggleable: true,
      tools: [
        { name: "files.write", description: "write a file", offered: true },
        { name: "files.read", description: "read a file", offered: true },
        { name: "files.batch", description: "atomic batch", offered: false },
      ],
    },
    // a mounted module with no tools is not a tool group
    { name: "browser", description: "browser: the web pane", enabled: true, toggleable: true, tools: [] },
  ],
  builtins: [
    { name: "toolcalls.wait", description: "wait for background calls", module: "tools" },
    { name: "toolcalls.get", description: "read one tool call", module: "tools" },
  ],
});

test("groups are module headers, name-sorted, with their live tool count", () => {
  const groups = toolGroups(payload());
  assert.deepEqual(groups.map((g) => g.name), ["files", "terminal"], "modules sort by name");
  const files = groups[0]!;
  assert.equal(files.count, 3, "the header carries the live tool count");
  assert.equal(files.tools.length, files.count);
  assert.equal(groups.some((g) => g.name === "browser"), false, "a module with no tools renders no group");
});

test("tools list alphabetically inside their module (the prompt's order)", () => {
  const files = toolGroups(payload())[0]!;
  assert.deepEqual(files.tools.map((t) => t.name), ["files.batch", "files.read", "files.write"]);
});

test("the group header's line is an authored one-liner, never the payload's module text", () => {
  const groups = toolGroups(payload());
  const files = groups.find((g) => g.name === "files")!;
  assert.equal(files.description, MODULE_ONE_LINERS.files);
  assert.notEqual(files.description, "Files: the consolidated file tool", "the registry sentence is not the panel's voice");
  const terminal = groups.find((g) => g.name === "terminal")!;
  assert.equal(terminal.description, MODULE_ONE_LINERS.terminal);
  // a module the map does not know still gets a line: the payload's own description
  const extra = toolGroups({
    modules: [{ name: "unmapped", description: "a new module", tools: [{ name: "unmapped.x", description: "x", offered: true }] }],
  });
  assert.equal(extra[0]!.description, "a new module");
});

test("no one-liner borrows a tool description", () => {
  // the authored map is the panel's own voice: a tool row's text never doubles as the
  // group header's subtitle (the hand-kept, borrowed-text shape this card deleted)
  const tools = toolGroups(payload()).flatMap((g) => g.tools.map((t) => t.description));
  for (const [name, line] of Object.entries(MODULE_ONE_LINERS)) {
    assert.ok(line.trim().length > 0, `${name}: the one-liner is authored`);
    assert.equal(tools.includes(line), false, `${name}: the one-liner is not a tool description`);
  }
});

test("offered: a tool the config disables is marked, and the group toggle goes off only when all are", () => {
  const groups = toolGroups(payload());
  const files = groups.find((g) => g.name === "files")!;
  assert.equal(files.tools.find((t) => t.name === "files.batch")!.offered, false);
  assert.equal(files.tools.find((t) => t.name === "files.read")!.offered, true);
  assert.equal(files.off, false, "one offered tool keeps the module toggle on");

  const allOff = toolGroups({
    modules: [
      { name: "web", tools: [
        { name: "web.fetch", description: "fetch", offered: false },
        { name: "web.search", description: "search", offered: false },
      ] },
    ],
  });
  assert.equal(allOff[0]!.off, true, "every tool unoffered = the module toggle is off");
});

test("collapsed by default: a group opens on click, and every group opens under a search", () => {
  assert.equal(isGroupOpen("files", [], ""), false, "no click, no search: shut");
  assert.equal(isGroupOpen("files", ["files"], ""), true, "the click opens it");
  assert.equal(isGroupOpen("files", [], "read"), true, "a search reveals its matches without a click");
});

test("search matches tool name or description, hides a group with no match, and counts the matches", () => {
  const groups = toolGroups(payload());
  const byName = filterToolGroups(groups, "SHELL");
  assert.deepEqual(byName.map((g) => g.name), ["terminal"], "name match is case-insensitive");
  const byDesc = filterToolGroups(groups, "atomic batch");
  assert.deepEqual(byDesc.map((g) => g.name), ["files"], "description match");
  assert.deepEqual(byDesc[0]!.tools.map((t) => t.name), ["files.batch"], "the group carries only the matching tools");
  assert.equal(byDesc[0]!.count, 3, "the header keeps the live tool count");
  assert.equal(matchCount(byDesc), 1, "the search shows a match count");
  assert.deepEqual(filterToolGroups(groups, "zzz"), [], "a group with no matching tool hides");
  assert.equal(matchCount(groups), 5, "an empty query counts every loaded tool");
});

test("the built-ins ride the payload as a name-sorted, toggle-free tail group", () => {
  const builtins = builtinRows(payload());
  assert.deepEqual(builtins.map((b) => b.name), ["toolcalls.get", "toolcalls.wait"]);
  assert.equal(builtins.length, 2);
  assert.deepEqual(builtins.map((b) => b.module), ["tools", "tools"], "the switch that owns them rides the row");
  // built-ins are not a module group: no toggle targets
  assert.equal(toolGroups(payload()).some((g) => g.name === "agent runtime"), false);
  assert.equal(toolGroups(payload()).some((g) => g.name === "tools"), false, "the built-ins are the tail group, never a module group");
});

test("the module toggle fans out to every exact tool name the group owns", () => {
  const files = toolGroups(payload()).find((g) => g.name === "files")!;
  assert.deepEqual(moduleToggleTargets(files), ["files.batch", "files.read", "files.write"]);
});

test("every tool the payload lists renders: the registry payload is the truth", () => {
  // GET /tool-registry already excludes nothing; a client-side re-filter (the retired
  // origin heuristic) would hide a tool the model is offered.
  const wire: RegistryWire = {
    modules: [
      { name: "mcp", tools: [{ name: "server.thing", description: "an mcp tool", offered: true }] },
      { name: "files", tools: [{ name: "files.read", description: "read", offered: true }] },
    ],
  };
  assert.deepEqual(
    toolGroups(wire).flatMap((g) => g.tools.map((t) => t.name)),
    ["files.read", "server.thing"],
  );
});

test("arming a module disable names the tool-list consequence; enable is silent", () => {
  assert.equal(registryNote("tools", false), "absent from the agent tool list");
  assert.equal(registryNote("tools", true), "");
});

// the SFC wire pins (no DOM in this suite)

test("ToolsList reads the ONE registry payload and keeps the fold seam for the toggle", () => {
  assert.ok(toolsSrc.includes('fetch("/tool-registry")'), "the panel reads the registry payload");
  assert.ok(!toolsSrc.includes('fetch("/tools'), "the old /tools inventory read is gone");
  assert.ok(toolsSrc.includes("/disabled/tools"), "the toggle PUTs the tools namespace");
  assert.ok(toolsSrc.includes("status === 501") && toolsSrc.includes("toggleable.value = false"), "a missing seam renders read-only");
  assert.ok(!toolsSrc.includes("composables/omega"), "no shell client dependency - module UI carries its own wiring");
});

test("the panel is tool-first: header count, expander, tool rows, no per-tool toggle", () => {
  assert.ok(toolsSrc.includes("const open = ref<string[]>([])"), "the collapse state starts empty (collapsed by default)");
  assert.ok(toolsSrc.includes("tool-group-count"), "the header renders the live tool count");
  assert.ok(toolsSrc.includes("tool-row-name"), "each tool is its own row");
  assert.ok(toolsSrc.includes("tool-row-marker"), "a disabled tool wears the muted marker");
  assert.equal((toolsSrc.match(/<TogglePill/g) ?? []).length, 1, "exactly ONE toggle face, on the group header");
  // the pill sits in the group head, above the tool rows
  const pillAt = toolsSrc.indexOf("<TogglePill");
  const rowsAt = toolsSrc.indexOf('class="tool-rows"');
  assert.ok(pillAt > 0 && pillAt < rowsAt, "the toggle is the header's control, never a tool's");
  assert.ok(toolsSrc.includes("moduleToggleTargets"), "one click fans the module toggle out to its tools");
  assert.ok(toolsSrc.includes('from "./toolRows"'), "the model lives in the pure helper");
});

test("the built-ins group is read-only: no pill and no expander in its section", () => {
  const start = toolsSrc.indexOf("builtin-group");
  assert.ok(start > 0, "the built-ins section renders");
  const section = toolsSrc.slice(start, toolsSrc.indexOf("</section>", start));
  assert.equal(section.includes("<TogglePill"), false, "built-ins are always on - nothing to toggle");
  assert.equal(section.includes("tool-group-expander"), false, "built-ins are listed, not collapsed");
  assert.ok(section.includes("builtinModule"), "the group header is the module the payload names");
  assert.ok(section.includes("always on while the module is on"), "the marker states the condition");
  assert.ok(section.includes("tool-row-name"), "each built-in is a row");
});

// regression: the count is a fact of the payload, not of the visible slice. A search
// that shrank the header would relabel the module as having fewer tools than it owns.
test("search narrows the rows, never the header count", () => {
  const groups = toolGroups(payload());
  const out = filterToolGroups(groups, "write");
  assert.equal(out[0]!.count, 3);
  assert.equal(out[0]!.tools.length, 1);
});

test("a module off in config carries its state, so the pill cannot pretend to enable it", () => {
  const off = toolGroups({
    modules: [
      {
        name: "mcp",
        enabled: false,
        toggleable: true,
        tools: [{ name: "mcp.thing", description: "an mcp tool", offered: false }],
      },
    ],
  });
  assert.equal(off[0]!.enabled, false, "the config state rides the group");
  assert.equal(off[0]!.off, true, "every tool is unoffered");
  // a payload without the key stays enableable (the fold is the only switch)
  assert.equal(toolGroups(payload())[0]!.enabled, true);
  // the pill is disabled on a config-off module and names the real door
  assert.ok(toolsSrc.includes("busy !== null || !g.enabled"), "the pill is disabled, not a no-op");
  assert.ok(toolsSrc.includes("settings > modules"), "the pill names where the module switch lives");
  assert.ok(toolsSrc.includes("!group.enabled"), "the toggle and its menu refuse a config-off module");
});
