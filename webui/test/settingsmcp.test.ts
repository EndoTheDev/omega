// omega webui: the MCP settings section - the rows the document yields, the `add server`
// splice, and the wiring that keeps the tab on the shared editor and the capsule's own
// file. The host round trip (document -> mcp.yaml -> document) is pinned in Go:
// harness/mcp/rawdoc_test.go.
import { test } from "node:test";
import assert from "node:assert/strict";
import { existsSync, readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { parse } from "yaml";

import {
  documentRows,
  rowsFromValue,
  uniqueServerName,
  withServer,
} from "../../harness/mcp/ui/serversDocument.ts";
import {
  MCP_CATEGORY,
  buildNav,
  categoryCount,
  documentFor,
  mcpNavCategory,
} from "../app/components/settings/settingsNav.ts";

const root = fileURLToPath(new URL("../..", import.meta.url));
const read = (rel: string) => readFileSync(`${root}/${rel}`, "utf8");

const sectionSource = read("harness/mcp/ui/ServersSettings.vue");
const settingsTab = read("webui/app/components/settings/SettingsTab.vue");

const DOC = [
  "# operator note",
  "servers:",
  "  - name: docs",
  "    url: http://127.0.0.1:27123/mcp/",
  "  - name: files",
  "    command: npx",
  "    args:",
  "      - -y",
  "      - some-server",
  "    enabled: false",
  "",
].join("\n");

// --- the rows --------------------------------------------------------------------

test("rowsFromValue names each server's transport and toggle", () => {
  assert.deepEqual(rowsFromValue(parse(DOC)), [
    { name: "docs", transport: "http", enabled: true },
    { name: "files", transport: "stdio", enabled: false },
  ]);
});

test("a document with no servers list has no rows - the editor still shows the text", () => {
  for (const doc of [null, {}, { servers: 5 }, { servers: "nope" }, []]) {
    assert.deepEqual(rowsFromValue(doc), []);
  }
});

test("an entry with neither command nor url is listed as such, never dropped", () => {
  assert.deepEqual(rowsFromValue({ servers: [{ name: "half" }, { command: 5 }] }), [
    { name: "half", transport: "none", enabled: true },
    { name: "(unnamed)", transport: "none", enabled: true },
  ]);
});

test("documentRows parses the edited text; a broken document has no list yet", async () => {
  assert.deepEqual((await documentRows(DOC)).map((row) => row.name), ["docs", "files"]);
  assert.deepEqual(await documentRows("servers: [\n  - half"), []);
  assert.deepEqual(await documentRows("   "), []);
});

// --- the add splice --------------------------------------------------------------

test("add appends an entry to the servers list the document already has", () => {
  const spliced = withServer(DOC, "new-server");
  assert.equal(spliced.added, true);
  const doc = parse(spliced.text) as { servers: { name: string }[] };
  assert.deepEqual(
    doc.servers.map((entry) => entry.name),
    ["docs", "files", "new-server"],
    "the new entry lands inside the list, after the last one",
  );
  assert.match(spliced.text, /# operator note/, "the operator's comment survives the splice");
});

test("the spliced entry is unsaved text the editor carries, not a written entry", () => {
  const spliced = withServer(DOC, "new-server");
  assert.match(spliced.text, /# command: npx -y <package>/, "the stdio shape is offered as a comment");
  assert.match(spliced.text, /# url: http:\/\/127\.0\.0\.1:27123\/mcp\//, "and so is the http one");
  assert.ok(!/- name: new-server[\s\S]*\n {4}command: [^#]/.test(spliced.text), "no guess is written as a field");
});

test("add on an empty editor starts the document", () => {
  const started = withServer("", "first");
  assert.equal(started.added, true);
  assert.deepEqual((parse(started.text) as { servers: { name: string }[] }).servers, [
    { name: "first" },
  ]);
});

test("add on a document with other keys appends the servers list at the end", () => {
  const spliced = withServer("other: 1\n", "first");
  const doc = parse(spliced.text) as { other: number; servers: { name: string }[] };
  assert.equal(doc.other, 1, "the existing key is untouched");
  assert.deepEqual(doc.servers, [{ name: "first" }]);
});

test("add rewrites an empty flow list into the block it can splice into", () => {
  const spliced = withServer("servers: []\n", "first");
  assert.equal(spliced.added, true);
  assert.deepEqual((parse(spliced.text) as { servers: { name: string }[] }).servers, [
    { name: "first" },
  ]);
});

test("add refuses a flow list that already carries entries - a splice would guess", () => {
  const text = "servers: [{name: a}]\n";
  const spliced = withServer(text, "b");
  assert.equal(spliced.added, false);
  assert.equal(spliced.text, text, "the document is left exactly as the user wrote it");
  assert.match(String(spliced.fault), /flow-style/);
});

test("a second add never reuses a name the document carries", () => {
  assert.equal(uniqueServerName([]), "new-server");
  assert.equal(uniqueServerName([{ name: "new-server" }]), "new-server-2");
  assert.equal(
    uniqueServerName([{ name: "new-server" }, { name: "new-server-2" }]),
    "new-server-3",
  );
});

test("an edit round-trips: the spliced entry reads back as a row", async () => {
  const name = uniqueServerName(await documentRows(DOC));
  const spliced = withServer(DOC, name);
  const rows = await documentRows(spliced.text);
  assert.equal(rows.at(-1)?.name, "new-server");
  assert.equal(rows.at(-1)?.transport, "none", "a skeleton carries no transport until it is filled in");
});

// --- the section's wiring --------------------------------------------------------

test("the section edits through the shared YAML editor, never a textarea of its own", () => {
  assert.match(
    sectionSource,
    /import YamlEditor from "\.\.\/\.\.\/\.\.\/webui\/app\/components\/settings\/YamlEditor\.vue"/,
  );
  assert.match(sectionSource, /<YamlEditor/);
  assert.match(sectionSource, /:writer="writer"/, "the writer is the editor's only door out");
  assert.ok(
    !/<textarea/.test(sectionSource),
    "the editor is the component - the tab adds no second text surface",
  );
  assert.ok(
    !/saveYamlText/.test(sectionSource),
    "the shared path parse-checks inside the component, never twice",
  );
});

test("the save path is the capsule's own document route", () => {
  assert.match(sectionSource, /fetch\("\/mcp\/yaml"/, "the read and the write name the file door");
  assert.match(sectionSource, /method: "PUT"/);
  assert.match(sectionSource, /function saveDocument\(/, "one writer for the tab");
});

test("the tab lists what the file holds and names where it lives", () => {
  assert.match(sectionSource, /documentRows\(text\.value\)/, "the rows come from the edited document");
  assert.match(sectionSource, /emit\("count", rows\.value\.length\)/, "the nav prints the live row count");
  assert.match(sectionSource, /\$\{doc\.source\} - \$\{doc\.path\}/, "the caption names the resolved file");
  assert.match(sectionSource, /v-for="row in rows"/, "one row per configured server");
});

test("a source the tab cannot write renders read-only, with the reason", () => {
  assert.match(sectionSource, /const writer = computed\(\(\) => \(writable\.value \? saveDocument : null\)\);/);
  assert.match(sectionSource, /if \(doc\.reason\) return doc\.reason;/, "the refusal is the caption");
  assert.match(sectionSource, /:disabled="!writable"/, "add is refused on a read-only source");
});

test("add goes through the editor as an EDIT, so the spliced entry stays unsaved", () => {
  assert.match(sectionSource, /withServer\(text\.value, uniqueServerName\(rows\.value\)\)/);
  assert.match(sectionSource, /editorEl\.value\?\.applyText\(result\.text\)/);
  assert.ok(
    !/text\.value = result\.text/.test(sectionSource),
    "writing the model directly reads as a refetch and would call the splice saved",
  );
});

// --- the pane --------------------------------------------------------------------

test("the settings nav carries the MCP entry as a jump target, not a knob block", () => {
  assert.equal(MCP_CATEGORY, "mcp");
  const category = mcpNavCategory(3);
  assert.equal(category.id, MCP_CATEGORY);
  assert.equal(category.label, "mcp");
  assert.equal(category.flat, true);
  assert.deepEqual(category.knobs, []);
  assert.deepEqual(category.subgroups, []);
  assert.equal(categoryCount(mcpNavCategory(3)), 3, "the nav prints the live server count");

  const nav = buildNav([
    {
      key: "provider",
      label: "provider",
      knobs: [{ key: "provider.host", label: "host", type: "text" as const, value: "" }],
    },
  ]);
  const sections = documentFor([mcpNavCategory(2), ...nav]);
  assert.ok(!sections.some((section) => section.id === MCP_CATEGORY), "no knob section for mcp");
  assert.deepEqual(sections.map((section) => section.id), ["provider"]);
});

test("the settings pane mounts the section and appends its nav entry", () => {
  assert.match(
    settingsTab,
    /import McpServersSection from "\.\.\/\.\.\/\.\.\/\.\.\/harness\/mcp\/ui\/ServersSettings\.vue"/,
  );
  assert.match(
    settingsTab,
    /class="settings-category settings-mcp-category"[\s\S]{0,120}data-section="mcp"/,
    "the section carries the category + data-section the spy and the clamp read",
  );
  assert.match(settingsTab, /v-if="mcpShown"/, "one truth for the section's visibility");
  assert.match(settingsTab, /mcpNavCategory\(mcpCount\.value\)/, "the nav entry follows the live count");
  assert.match(settingsTab, /<McpServersSection[^>]*:narrow="narrow"/, "the pane passes its measurement down");
  assert.match(settingsTab, /@count="mcpCount = \$event"/, "the section reports its row count");
});

test("the mcp section follows the pane's own filter and spy", () => {
  assert.match(settingsTab, /const mcpShown = computed\(/);
  assert.match(settingsTab, /\.\.\.\(mcpShown\.value \? \[MCP_CATEGORY\] : \[\]\)/, "the spy walks it");
  assert.match(
    settingsTab,
    /totalCount === 0 && !modulesShown && !mcpShown/,
    "the empty state accounts for the document section",
  );
  assert.match(
    settingsTab,
    /id === MCP_CATEGORY && !mcpShown\.value/,
    "a filtered-away section is not a jump target",
  );
});

// --- where the section lives ------------------------------------------------------

test("the tab is capsule UI: the shell's components dir stays noun-free", () => {
  assert.ok(
    existsSync(`${root}/harness/mcp/ui/ServersSettings.vue`),
    "a capsule's view lives in harness/<name>/ui/",
  );
  assert.ok(
    !existsSync(`${root}/webui/app/components/settings/McpServersSection.vue`),
    "no capsule-named view squats in the shell (webui/test/capsule-noun.test.ts)",
  );
  assert.match(
    settingsTab,
    /import McpServersSection from "\.\.\/\.\.\/\.\.\/\.\.\/harness\/mcp\/ui\/ServersSettings\.vue"/,
    "the pane mounts the capsule's own component",
  );
});
