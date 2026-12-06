// omega webui: unit tests for the EXTENSIONS inspector tab's pure row model.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import {
  extensionsRows,
  extensionsSummary,
  type PanelRef,
} from "../app/components/shell/extensionsRows.ts";
import type { OmegaExtension, ModuleRow } from "../app/composables/omega.ts";

function ext(name: string, over: Partial<OmegaExtension> = {}): OmegaExtension {
  return {
    name,
    commands: 1,
    seams: ["tools"],
    tool_names: ["tool_a", "tool_b"],
    command_names: ["/cmd"],
    ...over,
  };
}

function mod(name: string, over: Partial<ModuleRow> = {}): ModuleRow {
  return { name, state: "mounted", toggleable: true, ...over };
}

const PANELS: PanelRef[] = [
  { module: "cron", title: "Cron" },
  { module: "kanban", title: "Kanban" },
];

describe("extensionsRows", () => {
  it("preserves payload order (mount order) and maps fields", () => {
    const payload = [ext("logging"), ext("agent-loop"), ext("cron")];
    const rows = extensionsRows(payload, PANELS, [], new Map([["logging", 2]]));
    assert.deepEqual(
      rows.map((r) => r.name),
      ["logging", "agent-loop", "cron"],
    );
    assert.equal(rows[0].tools, 2);
    assert.equal(rows[0].commands, 1);
    assert.deepEqual(rows[0].seams, ["tools"]);
  });

  it("reads the per-module tool count from the registry payload, not the listing", () => {
    const counts = new Map([
      ["skills", 3],
      ["files", 4],
    ]);
    const rows = extensionsRows(
      [ext("skills", { tool_names: ["skills"] }), ext("files")],
      [],
      [],
      counts,
    );
    assert.equal(rows[0].tools, 3, "the registry row count is the rendered number");
    assert.equal(rows[1].tools, 4);
  });

  it("a module the registry does not name counts zero tools", () => {
    const rows = extensionsRows([ext("skills")], [], [], new Map([["other", 1]]));
    assert.equal(rows[0].tools, 0);
  });

  it("carries the expansion detail verbatim (tools, commands)", () => {
    // THE component contract: a seeded module's expanded row lists exactly these names.
    const rows = extensionsRows(
      [ext("skills", {
        commands: 1,
        tool_names: ["skills"],
        command_names: ["/skills"],
      })],
      [],
      [],
    );
    assert.deepEqual(rows[0].toolNames, ["skills"]);
    assert.deepEqual(rows[0].commandNames, ["/skills"]);
  });

  it("folds missing name arrays to empty (pre-t_210a0d19 host)", () => {
    const rows = extensionsRows(
      [ext("old", { tool_names: undefined, command_names: undefined })],
      [],
      [],
    );
    assert.deepEqual(rows[0].toolNames, []);
    assert.deepEqual(rows[0].commandNames, []);
  });

  it("empty description carries an empty string (omitted on the wire)", () => {
    const rows = extensionsRows(
      [ext("mystery", { description: undefined })],
      [],
      [],
    );
    assert.equal(rows[0].description, "");
    assert.equal(rows[0].hasUi, false);
  });

  it("null seams on the wire become an empty array", () => {
    const rows = extensionsRows(
      [ext("weird", { seams: null as unknown as string[] })],
      [],
      [],
    );
    assert.deepEqual(rows[0].seams, []);
  });

  it("derives has-ui and the panel list from the composition manifest", () => {
    const payload = [ext("cron"), ext("provider"), ext("kanban")];
    const rows = extensionsRows(payload, PANELS, []);
    assert.equal(rows[0].hasUi, true); // cron ships ui/dockable.json
    assert.deepEqual(rows[0].panels, ["Cron"]);
    assert.equal(rows[1].hasUi, false); // provider has no panel
    assert.deepEqual(rows[1].panels, []);
    assert.equal(rows[2].hasUi, true);
    assert.deepEqual(rows[2].panels, ["Kanban"]);
  });

  it("merges the registry introspection: live state + toggle + dependents", () => {
    const rows = extensionsRows(
      [ext("kanban"), ext("store"), ext("http_channel")],
      [],
      [
        mod("kanban", { dependents: ["cron"] }),
        mod("store", { toggleable: false }),
      ],
    );
    // a module both endpoints know: ONE row, the registry's lifecycle
    assert.equal(rows.filter((r) => r.name === "kanban").length, 1);
    assert.equal(rows[0].state, "mounted");
    assert.equal(rows[0].toggleable, true);
    assert.deepEqual(rows[0].dependents, ["cron"]);
    assert.equal(rows[1].state, "mounted");
    assert.equal(rows[1].toggleable, false);
    // a module the introspection never lists = the shell ring (tier law)
    assert.equal(rows[2].state, "shell");
    assert.equal(rows[2].toggleable, false);
  });

  it("appends disabled modules the inventory never listed - one row, zero detail", () => {
    const rows = extensionsRows(
      [ext("kanban")],
      [],
      [mod("kanban"), mod("cron", { state: "disabled" })],
    );
    assert.equal(rows.length, 2);
    assert.equal(rows[0].name, "kanban");
    assert.equal(rows[0].state, "mounted");
    assert.equal(rows[1].name, "cron");
    assert.equal(rows[1].state, "disabled");
    assert.equal(rows[1].tools, 0);
    assert.deepEqual(rows[1].toolNames, []); // nothing mounted to expand
    assert.deepEqual(rows[1].commandNames, []);
    assert.equal(rows[1].toggleable, true);
  });

  it("empty payloads render zero rows - the honest empty state", () => {
    assert.equal(extensionsRows([], [], []).length, 0);
  });

  it("a disabled-only load still rows (the cockpit must show the off switch)", () => {
    const rows = extensionsRows([], [], [mod("cron", { state: "disabled" })]);
    assert.equal(rows.length, 1);
    assert.equal(rows[0].state, "disabled");
  });
});

describe("extensionsSummary", () => {
  it("counts modules, tools, and commands across the load", () => {
    const rows = extensionsRows(
      [ext("a", { commands: 2 }), ext("b", { commands: 0 })],
      [],
      [],
      new Map([
        ["a", 3],
        ["b", 1],
      ]),
    );
    assert.equal(extensionsSummary(rows), "2 modules - 4 tools, 2 commands");
  });

  it("singularizes one module", () => {
    const rows = extensionsRows([ext("a")], [], [], new Map([["a", 2]]));
    assert.equal(extensionsSummary(rows), "1 module - 2 tools, 1 command");
  });

  it("disabled rows contribute zero tools (nothing is mounted)", () => {
    const rows = extensionsRows(
      [ext("a")],
      [],
      [mod("a"), mod("off", { state: "disabled" })],
      new Map([
        ["a", 2],
        ["off", 3],
      ]),
    );
    assert.equal(extensionsSummary(rows), "2 modules - 2 tools, 1 command");
  });
});