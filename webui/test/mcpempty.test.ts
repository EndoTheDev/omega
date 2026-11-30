// omega webui: the mcp tab's designed empty state. The composition-test convention:
// the node suite never compiles the SFC - it pins the pure copy module and the source
// wiring (the structure the SFC must render when the servers list is empty).
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import { ICONS } from "../app/composables/icons.ts";
import { MCP_EMPTY_HINT, MCP_EMPTY_TEXT } from "../../harness/mcp/ui/emptyState.ts";

// module UI source lives at the repo root (webui/test is three levels under it)
const root = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");
const read = (...p: string[]) => readFileSync(join(...p), "utf8");

test("the mcp empty-state copy is the designed voice: headline + activation hint", () => {
  assert.equal(MCP_EMPTY_TEXT, "no MCP servers configured");
  assert.ok(MCP_EMPTY_HINT.includes("mcp.yaml"), "the hint names the config file");
  assert.ok(MCP_EMPTY_HINT.includes("add one"), "the hint names the editor's add affordance");
  assert.ok(MCP_EMPTY_HINT.includes("+ tool"), "the hint points at the band's +");
  assert.ok(MCP_EMPTY_HINT.includes("connect external tools"), "the hint says what activating does");
  assert.ok(
    !MCP_EMPTY_HINT.includes("MCP_SERVERS"),
    "the env-var branch is gone by design - the copy mirrors the cron panel's + voice",
  );
});

test("McpServers renders the empty-state pattern only when the servers list is empty", () => {
  const src = read(root, "harness", "mcp", "ui", "McpServers.vue");
  const gate = src.indexOf("rows.length === 0 && !query.trim()");
  const empty = src.indexOf('class="mcp-empty"');
  assert.ok(gate > 0 && empty > gate, "the empty state is the branch off the empty, unfiltered listing");
  // a query that hides all rows is a SEARCH MISS, not the configured-empty state.
  const miss = src.indexOf("no matching servers");
  assert.ok(miss > empty, "the search miss is NOT the activation empty state");
  const emptyChunk = src.slice(empty, miss);
  assert.ok(!emptyChunk.includes("no matching servers"), "the empty chunk never absorbs the search miss");
  assert.ok(src.includes('name="mcp"'), "the glyph rides the iconset's mcp name");
  assert.ok(src.includes("MCP_EMPTY_TEXT"), "the headline rides the constant");
  assert.ok(src.includes("MCP_EMPTY_HINT"), "the hint rides the constant");
  assert.ok(src.includes('from "./emptyState"'), "the copy module is the empty state's home");
  assert.ok(!/<button/i.test(emptyChunk), "no CTA button in the empty state");
});

test("the empty state is centered in the panel body via the component's own styles", () => {
  const src = read(root, "harness", "mcp", "ui", "McpServers.vue");
  assert.ok(src.includes(".mcp-body"), "the tab's scroll body is the centering context");
  assert.ok(src.includes("overflow-y: auto"), "the body is the scrollport (the band never scrolls with it)");
  assert.match(src, /\.mcp-body\s*\{[^}]*display:\s*flex/, "the body is a flex column so the empty state can fill it");
  assert.match(src, /\.mcp-body\s*\{[^}]*flex-direction:\s*column/, "the body stacks the empty state");
  assert.match(src, /\.mcp-empty\s*\{[^}]*justify-content:\s*center/, "vertical centering is on the empty branch");
  assert.match(src, /\.mcp-empty\s*\{[^}]*align-items:\s*center/, "horizontal centering is on the empty branch");
  assert.match(src, /\.mcp-empty\s*\{[^}]*text-align:\s*center/, "the wrapped hint reads centered");
  assert.ok(src.includes("var(--text-dim"), "the dim colors ride the shell variables (both themes)");
});

test("the empty-state copy no longer lives in the row model", () => {
  const rows = read(root, "harness", "mcp", "ui", "serverRows.ts");
  assert.ok(!rows.includes("MCP_EMPTY_TEXT"), "the headline moved to the pure copy module");
  assert.ok(!rows.includes("MCP_EMPTY_HINT"), "the hint moved to the pure copy module");
  assert.ok(rows.includes("MCP_DETAIL_NOTE"), "the row detail note stays row detail, not empty state");
});

test("the mcp glyph is the iconset's mcp name (the membership law)", () => {
  assert.ok(ICONS["mcp"], "mcp is a registered iconset name");
});
