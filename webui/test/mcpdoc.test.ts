// omega webui: the mcp panel's CREATE path and the row menu's `edit as yaml`. The node
// suite never compiles the SFC, so the panel side is pinned as source (the
// composition-test convention) and the + -> form -> save round trip runs against the
// real helpers the panel calls.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import { uniqueServerName } from "../../harness/mcp/ui/serversDocument.ts";
import { draftToBody, emptyDraft, saveMcpServer } from "../../harness/mcp/ui/edit.ts";
import { mcpMenuItems, type McpMenuDeps } from "../../harness/mcp/ui/mcpMenu.ts";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");
const read = (...p: string[]) => readFileSync(join(root, ...p), "utf8");
const panel = (): string => read("harness", "mcp", "ui", "McpServers.vue");

test("uniqueServerName: the create draft starts on a free name", () => {
  assert.equal(uniqueServerName([]), "new-server");
  assert.equal(uniqueServerName([{ name: "new-server" }]), "new-server-2");
  assert.equal(
    uniqueServerName([{ name: "new-server" }, { name: "new-server-2" }]),
    "new-server-3",
  );
});

test("the panel's + opens the entry form in create mode - never the yaml editor", () => {
  const src = panel();
  assert.match(
    src,
    /aria-label="add mcp server"[\s\S]{0,120}@click="startNew"/,
    "the + fires the creator",
  );
  assert.match(
    src,
    /function startNew\(\)[\s\S]*?creating: true, draft: emptyDraft\(uniqueServerName\(rows\.value\)\)/,
    "an empty draft under a free name",
  );
  assert.ok(!src.includes("withServer"), "the text-splice creator is gone");
  assert.ok(!/openConfigDocument\("mcp",/.test(src), "no create path opens the yaml editor with a draft");
  assert.match(src, /openYaml: \(\) => openConfigDocument\("mcp"\)/, "edit as yaml stays on the row menu, no draft");
  assert.ok(src.includes(':disabled="!docWritable"'), "a read-only source disables the +");
});

test("the creator's round trip: an empty draft saves through POST /mcp/save", async () => {
  const draft = emptyDraft("probe");
  draft.command = "/bin/echo";
  const { body, error } = draftToBody(draft);
  assert.equal(error, "");
  assert.ok(body, "a valid draft produces a save body");
  assert.deepEqual(body, { name: "probe", command: "/bin/echo" });

  const calls: { url: string; method: string; body?: string }[] = [];
  const savedFetch = globalThis.fetch;
  globalThis.fetch = (async (url: RequestInfo | URL, init?: RequestInit) => {
    calls.push({
      url: String(url),
      method: init?.method ?? "GET",
      body: init?.body == null ? undefined : String(init.body),
    });
    return new Response(
      JSON.stringify({ source: "mcp.yaml", servers: [{ name: "probe", transport: "stdio", connected: false }] }),
      { status: 200 },
    );
  }) as typeof globalThis.fetch;
  try {
    const rep = await saveMcpServer(body);
    assert.equal(calls.length, 1, "one round trip: the + -> form -> save path");
    assert.equal(calls[0].url, "/mcp/save", "the create posts the structured save route");
    assert.equal(calls[0].method, "POST");
    assert.equal(rep.servers?.[0]?.name, "probe", "the fresh listing carries the created entry");
  } finally {
    globalThis.fetch = savedFetch;
  }
});

test("the + sits in the band beside refresh, the cron tab's placement", () => {
  const src = panel();
  assert.match(src, /<TabBand[\s\S]*?aria-label="refresh mcp servers"[\s\S]*?aria-label="add mcp server"/);
  assert.match(src, /aria-label="add mcp server"[\s\S]{0,160}<Icon\s+name="plus"/, "the plus glyph");
  assert.match(src, /:disabled="!docWritable"/, "no document, no add");
});

test("a writable=false document disables the + and prints the honest hint", () => {
  const src = panel();
  assert.match(src, /const docWritable = computed\(\(\) => doc\.value\?\.writable === true\)/);
  assert.match(src, /return view\.caption \|\| view\.readOnlyHint/, "the source's own refusal, else the spec line");
  assert.match(src, /v-if="docHint"\s+class="mcp-doc-hint"/, "the hint is a rendered line, not a tooltip alone");
  assert.match(src, /function startNew\(\)[^]*?!docWritable\.value\) return;/, "the click is gated too");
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
