// omega webui: the Terminal tab. Registry membership + the source-wiring greps (the
// composition-test convention): the tab is the terminal module's face -
// claim/stream/input/resize/kill ride the module's own routes, the pane never gates,
// and the outlet unmount drops the SSE, never the shell.
import { describe, it, test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import {
  DOCK_COMPONENTS,
  DOCKABLES,
  MENU_DOCKABLES,
  defaultHostTabs,
  dockableOf,
  isClosableTab,
  isLockedTab,
} from "../app/composables/dockables.ts";
import { ICONS } from "../app/composables/icons.ts";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");
const read = (...p: string[]) => readFileSync(join(...p), "utf8");

// the registry entry (the dock contract) --------------------------

test("terminal is a registered component: singleton, bottom home, unclosable", () => {
  assert.ok(
    (DOCK_COMPONENTS as readonly string[]).includes("terminal"),
    "the union carries it",
  );
  const d = dockableOf("terminal");
  assert.equal(d.title, "Terminal");
  assert.equal(d.icon, "terminal");
  assert.equal(d.policy, "singleton", "one terminal per pane - the pane owns its shell");
  assert.equal(d.area, "bottom", "the bottom panel is the home the registry reserved");
  assert.equal(d.defaultHome ?? d.area, "bottom", "a fresh bottom host seats it");
  assert.equal(d.closable, false, "unclosable like every pinned view");
  assert.ok(ICONS[d.icon], "the icon is an iconset name (the membership law)");
});

test("terminal moves freely: it is offered in the '+' menus and not locked", () => {
  assert.ok(MENU_DOCKABLES.includes("terminal"), "the '+' menu offers the tab");
  assert.equal(isLockedTab("terminal"), false, "pinned LOCATIONS, free CONTENT");
  assert.equal(isClosableTab("terminal"), false, "no hover-X on a pinned tab");
});

test("a fresh bottom host seats terminal (the t_67fc1905 reservation)", () => {
  const tabs = defaultHostTabs("bottom");
  assert.ok(
    tabs.includes("terminal"),
    `the bottom host's fresh strip should carry terminal, got ${tabs.join(", ")}`,
  );
});

test("the registry's every entry keeps its floor law (terminal = tool family)", () => {
  const d = DOCKABLES.find((x) => x.id === "terminal");
  assert.ok(d, "registry entry present");
  assert.equal(d.minPx, 128, "the tool family floor");
});

// the source wiring (the composition-test convention) -------------

const appVue = read(root, "webui/app/app.vue");
const tabVue = read(
  root,
  "harness/terminal/ui/TerminalTab.vue",
);

test("app.vue hosts the terminal outlet - any pane slot by union membership", () => {
  assert.match(appVue, /#pane-terminal/, "the dock slot template exists");
  assert.match(appVue, /:is="terminalTabView"/, "the outlet binds the tabs manifest's view (card t_617c2ad0)");
});

test("the pane claims (reattach-else-spawn) and never gates", () => {
  assert.match(
    tabVue,
    /const CLAIM = "\/terminal\/sessions"/,
    "the claim rides POST /terminal/sessions",
  );
  assert.match(
    tabVue,
    /fetch\(url, \{ method: "POST" \}\)/,
    "and the method is POST",
  );
  assert.doesNotMatch(
    tabVue.replace(/<style[\s\S]*?<\/style>/g, ""),
    /confirm|disabled[^-]|opt-in/i,
    "NO confirm-gate, NO opt-in - the owner's ruling",
  );
});

// the shell spawns in the RESOLVED workspace - the focused session's pinned root rides
// the claim as an ID (never a root), the server resolves the chain (session row,
// default knob, cwd).
test("the claim carries the focused session id (the spawn workspace law)", () => {
  assert.match(
    tabVue,
    /focusedSession\?: string \| null/,
    "the pane declares the focused-session prop",
  );
  assert.match(
    tabVue,
    /\?session=\$\{encodeURIComponent\(props\.focusedSession\)\}/,
    "the claim URL carries the session id, encoded",
  );
  assert.match(
    appVue,
    /:focused-session="focusedSessionId"/,
    "app.vue passes the focused chat tab's session id to the pane",
  );
  // the shell reads the id at CLAIM time only - a focus change never
  // re-roots a living shell (the pane never re-claims on prop change)
  assert.doesNotMatch(
    tabVue,
    /watch\(/,
    "no watcher re-claims when the focused session changes",
  );
});

test("the SSE pipe is the module's stream route, replay-first", () => {
  assert.match(tabVue, /\/terminal\/\$\{[^}]+\}\/stream/, "the stream route");
  assert.match(tabVue, /EventSource/, "SSE consumption");
  assert.match(tabVue, /"o"|"m"|"x"/, "the three frame kinds are handled");
});

test("keystrokes POST input, size POSTs resize, no raw bytes on the wire", () => {
  assert.match(tabVue, /\/terminal\/\$\{[^}]+\}\/input/, "the input route");
  assert.match(tabVue, /application\/octet-stream/, "raw octet frames, not JSON-quoted");
  assert.match(tabVue, /\/terminal\/\$\{[^}]+\}\/resize/, "the resize route");
  assert.match(tabVue, /t\.onData/, "xterm keystrokes feed the input");
});

// The pane writes through its own writer (terminalInputWriter.ts): xterm input feeds the
// writer, never a fetch per event, and teardown drops the bytes that belong to a dying
// session before any POST can carry them.
test("keystrokes ride the pane writer - coalesced, ordered, dropped on teardown", () => {
  assert.match(
    tabVue,
    /import \{ createInputWriter \} from "\.\/terminalInputWriter"/,
    "the writer is the pane's one input path",
  );
  assert.match(
    tabVue,
    /t\.onData\(\(s\) => writer\.push\(s\)\)/,
    "xterm input feeds the writer, never a POST of its own",
  );
  assert.match(tabVue, /createInputWriter\(\{ send: postInput \}\)/, "the writer posts raw bytes");
  assert.doesNotMatch(tabVue, /onData\(\(s\) => void input\(s\)\)/, "no per-event POST survives");
  const kill = tabVue.slice(tabVue.indexOf("async function kill"));
  assert.match(kill.slice(0, 400), /writer\.reset\(\)/, "kill drops the pending burst");
  const unmount = tabVue.slice(tabVue.indexOf("onBeforeUnmount(() =>"));
  assert.match(unmount.slice(0, 200), /writer\.reset\(\)/, "the unmount drops it too");
});

test("the kill affordance is the module's DELETE route", () => {
  assert.match(tabVue, /method: "DELETE"/, "kill = DELETE /terminal/{id}");
  assert.match(tabVue, /kill terminal/, "the button exists by aria-label");
});

test("a dead claim names itself: the module's error text, not a generic line", () => {
  assert.match(
    tabVue,
    /claimFail/,
    "the claim failure text is kept (the refusal body, not a generic string)",
  );
  assert.match(
    tabVue,
    /parsed\.error/,
    "the refusal body's error field is parsed out",
  );
  assert.match(
    tabVue,
    /claimFail \|\| "the terminal module did not answer the claim"/,
    "the generic line is the fallback, never the first answer",
  );
});

test("the outlet unmount drops the SSE, never the shell", () => {
  const unmount = tabVue.slice(tabVue.indexOf("onBeforeUnmount"));
  assert.match(unmount, /closeStream\(\)/, "the SSE closes on unmount");
  assert.doesNotMatch(
    unmount.slice(0, 200),
    /\/terminal\/[^"]*",\s*\{\s*method: "DELETE"/,
    "no DELETE rides the unmount - the pty idles for the reattach",
  );
  assert.match(
    tabVue,
    /onBeforeUnmount[\s\S]*closeStream[\s\S]*\}/,
    "stream teardown happens in the unmount hook",
  );
});

// the flex shrink guard ---------------------------- The pane root renders.
describe("the terminal pane can shrink under its xterm (t_5b269761)", () => {
  const rule = (name: string) => {
    const m = tabVue.match(new RegExp(`\\.${name}\\s*\\{([^}]*)\\}`));
    assert.ok(m, `.${name} rule exists`);
    return m[1];
  };

  it("the tab root carries min-width: 0 - no min-content floor", () => {
    const pane = rule("terminal-pane");
    assert.match(pane, /min-width:\s*0/, "the flex shrink guard");
    assert.doesNotMatch(pane, /min-width:\s*[0-9]+px/, "no px floor on the pane");
  });

  it("both guards clip - the stale grid never paints over the divider", () => {
    assert.match(rule("terminal-pane"), /overflow:\s*hidden/, "the pane clips");
    assert.match(
      rule("terminal-host"),
      /overflow:\s*hidden/,
      "the host clips until the ResizeObserver refit lands",
    );
    assert.match(
      rule("terminal-host"),
      /min-width:\s*0/,
      "the host reports the pane's real width to fit(), not its grid's",
    );
  });

  it("the refit path survives: the observer still drives fit()", () => {
    assert.match(tabVue, /new ResizeObserver\(/, "the host is observed");
    assert.match(tabVue, /observer\.observe\(host\.value\)/, "observed on the host box");
    assert.match(tabVue, /f\.fit\(\)/, "the fit addon refits on every size change");
  });

  it("the toolbar glyphs keep their fill-free hover over the kit hover", () => {
    assert.match(
      tabVue,
      /\.terminal-btn:hover:not\(:disabled\):not\(\[aria-disabled="true"\]\)\s*\{[^}]*background:\s*none/,
      "at base the glyphs had no hover fill; the kit hover (0,4,0) would add one",
    );
  });
});