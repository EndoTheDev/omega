// omega webui: the mcp panel as mcp.yaml's config home - the "+" splice and the row menu's
// `edit as yaml`. The node suite never compiles the SFC, so the panel side is pinned as
// source (the composition-test convention) and the splice itself runs against the real
// helpers the panel calls.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import { uniqueServerName, withServer } from "../../harness/mcp/ui/serversDocument.ts";
import { mcpMenuItems, type McpMenuDeps } from "../../harness/mcp/ui/mcpMenu.ts";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");
const read = (...p: string[]) => readFileSync(join(root, ...p), "utf8");
const panel = (): string => read("harness", "mcp", "ui", "McpServers.vue");

test("the splice appends the skeleton and keeps the file's own text", () => {
  const doc = "servers:\n  - name: echo\n    command: /bin/echo\n";
  const spliced = withServer(doc, uniqueServerName([{ name: "echo" }]));
  assert.equal(spliced.added, true);
  assert.ok(spliced.text.startsWith(doc), "the operator's entries and order survive the add");
  assert.ok(spliced.text.includes("- name: new-server"), "the skeleton carries the unique name");
  assert.ok(!spliced.text.includes("new-server-2"), "the first free name wins");
});

test("the panel's + splices the file's current text and hands it to the ONE door, unsaved", () => {
  const src = panel();
  assert.match(src, /fetchConfigDocument\("mcp"\)/, "the current document is read at the click");
  assert.match(
    src,
    /withServer\(fresh\.text, uniqueServerName\(await documentRows\(fresh\.text\)\)\)/,
    "the splice rides the document helpers - never a re-serialize",
  );
  assert.match(src, /openConfigDocument\("mcp", spliced\.text\)/, "the spliced text rides the open door");
  assert.ok(!src.includes("PUT"), "the panel never writes the file - the tab's editor is the only writer");
});

test("the + sits in the band beside refresh, the cron tab's placement", () => {
  const src = panel();
  assert.match(src, /<TabBand[\s\S]*?aria-label="refresh mcp servers"[\s\S]*?aria-label="add mcp server"/);
  assert.match(src, /aria-label="add mcp server"[\s\S]{0,160}<Icon\s+name="plus"/, "the plus glyph");
  assert.match(src, /:disabled="!docWritable \|\| addBusy"/, "no document, no add");
});

test("a writable=false document disables the + and prints the honest hint", () => {
  const src = panel();
  assert.match(src, /const docWritable = computed\(\(\) => doc\.value\?\.writable === true\)/);
  assert.match(src, /return view\.caption \|\| view\.readOnlyHint/, "the source's own refusal, else the spec line");
  assert.match(src, /v-if="docHint"\s+class="mcp-doc-hint"/, "the hint is a rendered line, not a tooltip alone");
  assert.match(src, /async function addServer\(\)[\s\S]*?!docWritable\.value\) return;/, "the click is gated too");
});

test("the row menu carries edit as yaml and opens the document with no draft", () => {
  const log: string[] = [];
  const deps: McpMenuDeps = {
    open: () => log.push("open"),
    edit: () => log.push("edit"),
    openYaml: () => log.push("openYaml"),
    toggle: () => log.push("toggle"),
    remove: () => log.push("remove"),
  };
  const row = mcpMenuItems({ enabled: true }, deps).find(
    (e) => (e as { id?: string }).id === "mcp:yaml",
  ) as { label: string; run: () => void };
  assert.equal(row.label, "edit as yaml");
  row.run();
  assert.deepEqual(log, ["openYaml"]);
  const src = panel();
  assert.match(src, /openYaml: \(\) => openConfigDocument\("mcp"\)/, "the row opens mcp.yaml");
  assert.ok(
    !/openYaml: \(\) => openConfigDocument\("mcp",/.test(src),
    "no draft: a read-only document still opens, read-only",
  );
  assert.match(src, /@contextmenu="onRowMenu\(\$event, s\)"/, "right-click is the row menu's trigger");
});
