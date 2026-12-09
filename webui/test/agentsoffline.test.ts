// omega webui: the agents panel reads /agents with no module switch in the way.
//
// The bug: with the continuous module off, /agents answered the app's own page
// (200, text/html), and the panel parsed it - `Unexpected token '<'`. The tests
// below feed that exact response to the read helper; no switch, no server.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath, URL } from "node:url";
import {
  failureLine,
  moduleOff,
  PANEL_JSON_HEADERS,
  PanelReadError,
  readPanelJSON,
} from "../../harness/continuous/ui/panelJson.ts";

const root = fileURLToPath(new URL("..", import.meta.url));
const panel = readFileSync(`${root}../harness/continuous/ui/AgentsPanel.vue`, "utf8");

function appPage(): Response {
  return new Response("<!DOCTYPE html><html><body>the app</body></html>", {
    status: 200,
    headers: { "content-type": "text/html; charset=utf-8" },
  });
}

function modules(state: string): Array<{ name: string; state: string }> {
  return [{ name: "continuous", state }];
}

describe("the agents panel with the continuous module off", () => {
  it("voices the page answer as the module being off, never as data", async () => {
    await assert.rejects(
      () => readPanelJSON("/agents", appPage(), modules("disabled")),
      (err: unknown) => {
        assert.ok(err instanceof PanelReadError);
        assert.equal(err.message, "the continuous module is off");
        return true;
      },
    );
  });

  it("shows the server's message when the module is on and the route is missing", async () => {
    const res = new Response(JSON.stringify({ error: "no route: /agents" }), {
      status: 404,
      headers: { "content-type": "application/json" },
    });
    await assert.rejects(
      () => readPanelJSON("/agents", res, modules("mounted")),
      (err: unknown) => err instanceof PanelReadError && err.message === "no route: /agents",
    );
  });

  it("never renders raw HTML as the line", () => {
    const line = failureLine("/agents", 200, "<!DOCTYPE html><html>", modules("mounted"));
    assert.equal(line, "/agents answered 200");
    assert.ok(!line.includes("<"));
  });

  it("reads the module state off the /modules row, never a guess", () => {
    assert.equal(moduleOff(modules("disabled"), "continuous"), true);
    assert.equal(moduleOff(modules("mounted"), "continuous"), false);
    assert.equal(moduleOff([], "continuous"), false);
  });

  it("returns the parsed body when the answer is JSON data", async () => {
    const res = new Response(JSON.stringify([{ name: "scout" }]), {
      status: 200,
      headers: { "content-type": "application/json" },
    });
    assert.deepEqual(await readPanelJSON("/agents", res, modules("mounted")), [
      { name: "scout" },
    ]);
  });
});

describe("the agents panel source", () => {
  it("parses no body straight off a response", () => {
    assert.ok(!/res\.json\(\)/.test(panel), "the panel still calls res.json() unguarded");
  });

  it("reads through the guard and asks the shell for JSON", () => {
    assert.ok(panel.includes("readPanelJSON<"), "the panel does not read through readPanelJSON");
    assert.ok(panel.includes("PANEL_JSON_HEADERS"), "the panel does not send the JSON accept");
  });

  it("sends headers on every fetch", () => {
    const calls = panel.split("fetch(").slice(1);
    assert.ok(calls.length > 0, "no fetch calls found");
    for (const call of calls) {
      assert.ok(call.slice(0, 240).includes("headers:"), `a fetch omits headers: ${call.slice(0, 60)}`);
    }
  });
});

// PANEL_JSON_HEADERS is the wire contract the Go 404 split answers to.
describe("the JSON accept header", () => {
  it("names application/json and no page type", () => {
    assert.equal(PANEL_JSON_HEADERS.accept, "application/json");
  });
});
