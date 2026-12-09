// omega webui: the two settings rows the module renames produced - the API server row
// reads "API server" with no switch, the web row keeps its switch.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import {
  extensionsRows,
  moduleLabel,
} from "../app/components/shell/extensionsRows.ts";
import type { ModuleRow, OmegaExtension } from "../app/composables/omega.ts";

const root = fileURLToPath(new URL("..", import.meta.url));

const ext = (name: string): OmegaExtension =>
  ({
    name,
    description: "",
    tools: 0,
    commands: 0,
    tool_names: [],
    command_names: [],
    seams: [],
  }) as OmegaExtension;

const mod = (name: string, toggleable: boolean): ModuleRow => ({
  name,
  state: "mounted",
  toggleable,
  dependents: [],
});

test("moduleLabel maps the server id to its display name and leaves others alone", () => {
  assert.equal(moduleLabel("server"), "API server");
  assert.equal(moduleLabel("web"), "web");
  assert.equal(moduleLabel("kanban"), "kanban");
});

test("the module list renders the API server row without a switch", () => {
  const rows = extensionsRows(
    [ext("server"), ext("web")],
    [],
    [mod("server", false), mod("web", true)],
  );
  const server = rows.find((r) => r.name === "server");
  assert.ok(server, "the server row is missing");
  assert.equal(server!.label, "API server");
  assert.equal(server!.name, "server", "the wire id stays canonical");
  assert.equal(server!.toggleable, false, "no switch on the always-on row");
});

test("the web row keeps its switch", () => {
  const rows = extensionsRows(
    [ext("server"), ext("web")],
    [],
    [mod("server", false), mod("web", true)],
  );
  const web = rows.find((r) => r.name === "web");
  assert.ok(web, "the web row is missing");
  assert.equal(web!.label, "web");
  assert.equal(web!.toggleable, true);
});

test("the settings section renders row.label, never the raw id", () => {
  const section = readFileSync(
    `${root}app/components/settings/ModulesSection.vue`,
    "utf8",
  );
  assert.match(section, /row\.label/, "the row name renders the display label");
});
