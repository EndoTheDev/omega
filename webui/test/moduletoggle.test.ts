// omega webui: unit tests for the module toggle surface (v0.12 E2).
import { test } from "node:test";
import assert from "node:assert/strict";

import {
  normalizeModulesPayload,
  toggleNote,
  type ModuleRow,
} from "../app/composables/omega.ts";

const row = (over: Partial<ModuleRow>): ModuleRow => ({
  name: "kanban",
  state: "mounted",
  toggleable: true,
  ...over,
});

// normalizeModulesPayload: a malformed response never kills the panel

test("normalize keeps well-formed modules and refusals", () => {
  const out = normalizeModulesPayload({
    modules: [
      { name: "kanban", state: "mounted", toggleable: true, dependents: ["cron"] },
      { name: "store", state: "mounted", toggleable: false },
    ],
    refusals: [{ module: "kanban", predicate: "toggle.enable", err: "panicked: boom", at: "2026-10-27T00:00:00Z" }],
  });
  assert.equal(out.modules.length, 2);
  assert.equal(out.modules[0].dependents?.[0], "cron");
  assert.equal(out.refusals[0].err, "panicked: boom");
});

test("normalize drops nameless and junk entries", () => {
  const out = normalizeModulesPayload({
    modules: [null, "nope", { state: "mounted", toggleable: true }, { name: "", state: "mounted" }, { name: "cron", state: "weird" }],
    refusals: [null, { module: "kanban" }, { err: "no module" }],
  });
  assert.equal(out.modules.length, 1);
  assert.equal(out.modules[0].name, "cron");
  assert.equal(out.modules[0].state, "mounted");
  assert.equal(out.refusals.length, 0);
});

test("normalize tolerates junk root payloads", () => {
  for (const junk of [null, 42, "x", {}, { modules: "nope" }, { modules: [5] }]) {
    assert.deepEqual(normalizeModulesPayload(junk), { modules: [], refusals: [] });
  }
});

// toggleNote: the consequence carries Q3 and the tier law

test("disable with dependents names what goes down", () => {
  const m = row({ dependents: ["cron", "delegate"] });
  assert.equal(toggleNote(m, false), "this also disables: cron, delegate");
});

test("disable without dependents has no consequence to state", () => {
  assert.equal(toggleNote(row({}), false), "");
});

test("enable needs no confirm", () => {
  assert.equal(toggleNote(row({}), true), "");
});

test("not-toggleable states the always-on law instead", () => {
  const law = "kanban is always on - it is in the always-on tier and cannot be switched off";
  assert.equal(toggleNote(row({ toggleable: false }), false), law);
  assert.equal(toggleNote(row({ toggleable: false }), true), law);
});

// the merged trust module: ONE row, one switch, no approval/verdict twins

test("the merged module list carries one trust row and no approval/verdict rows", () => {
  const out = normalizeModulesPayload({
    modules: [
      { name: "trust", state: "mounted", toggleable: true, dependents: [] },
      { name: "terminal", state: "mounted", toggleable: true, dependents: [] },
    ],
    refusals: [],
  });
  const names = out.modules.map((m) => m.name);
  assert.ok(names.includes("trust"), "the trust row is the module's one row");
  assert.ok(!names.includes("approval"), "the old approval module row is gone");
  assert.ok(!names.includes("verdict"), "the old verdict module row is gone");
  assert.equal(out.modules.filter((m) => m.name === "trust").length, 1, "exactly one trust row");
});

test("the trust row takes the one-click toggle like any switchable module", () => {
  assert.equal(toggleNote(row({ name: "trust" }), true), "", "enable needs no confirm");
  assert.equal(
    toggleNote(row({ name: "trust", dependents: [] }), false),
    "",
    "off names no dependent it would strand",
  );
});