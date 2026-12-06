// omega webui: the TOOLS tab renders the registry payload as the model sees it.
//
// The old panel filtered origin=mcp entries out of GET /tools ("MCP shows in the MCP tab
// alone"). The tool-first panel reads GET /tool-registry instead: its modules array is the
// model-facing inventory, and every tool the agent can be offered lists under the module
// that registered it - MCP-registered tools included, under the mcp module. A client-side
// origin filter would hide a tool the model can actually call, so this pins that the
// grouping never re-filters the payload.
import { test } from "node:test";
import assert from "node:assert/strict";

import { toolGroups, type RegistryWire } from "../../harness/tools/ui/toolRows.ts";

test("every payload tool lands in a group, whatever registered it", () => {
  const wire: RegistryWire = {
    modules: [
      {
        name: "files",
        tools: [
          { name: "files.read", description: "read a file", offered: true },
          { name: "files.write", description: "write a file", offered: true },
        ],
      },
      {
        name: "mcp",
        tools: [
          { name: "sequential-thinking.sequentialthinking", description: "think in steps", offered: true },
          { name: "proof.echo", description: "server-qualified mcp tool", offered: true },
        ],
      },
    ],
  };
  const names = toolGroups(wire).flatMap((g) => g.tools.map((t) => t.name));
  assert.deepEqual(names, [
    "files.read",
    "files.write",
    "proof.echo",
    "sequential-thinking.sequentialthinking",
  ]);
  assert.deepEqual(
    toolGroups(wire).map((g) => g.name),
    ["files", "mcp"],
    "the mcp module is a group like any other",
  );
});

test("the grouping is a pure projection: no mutation, no re-sorting of the wire objects", () => {
  const wire: RegistryWire = {
    modules: [
      { name: "delegate", tools: [{ name: "delegate.task", description: "spawn", offered: true }] },
    ],
  };
  const before = JSON.stringify(wire);
  toolGroups(wire);
  assert.equal(JSON.stringify(wire), before);
});
