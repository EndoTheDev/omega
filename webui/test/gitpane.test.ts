// omega webui: unit tests for the git pane.
// Three layers, matching the house patterns:
//   gitdiff.ts   - the porcelain code -> status letter read and the unified-diff
//                  parser the hunk chrome binds to (pure, imported directly);
//   dockables.ts - the pane's registration (class -> zone, no close affordance);
//   GitPane.vue  - the source contract: the two read routes, the session seam, the
//                  narrow wiring, and no mutating verb.
// Run: node --test webui/test/ (node >= 23 runs TS natively)
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

import { hunksOf, parseUnifiedDiff, statusOf } from "../../harness/files/ui/gitdiff.ts";
import {
  DOCK_COMPONENTS,
  dockableOf,
  isClosableTab,
  zonesOf,
} from "../app/composables/dockables.ts";

const here = dirname(fileURLToPath(import.meta.url));
const root = join(here, "..", "..");
const read = (...parts: string[]): string => readFileSync(join(root, ...parts), "utf8");

// statusOf: the porcelain XY read -----------------------------------------

test("statusOf reads each porcelain code as one letter and one kind", () => {
  const cases: Array<[string, string, string]> = [
    [" M", "M", "modified"],
    ["M ", "M", "modified"],
    ["MM", "M", "modified"],
    ["A ", "A", "added"],
    [" D", "D", "deleted"],
    ["R ", "R", "renamed"],
    ["RM", "R", "renamed"],
    ["C ", "C", "renamed"],
    ["??", "U", "untracked"],
    ["UU", "C", "conflict"],
    ["AA", "C", "conflict"],
  ];
  for (const [code, letter, kind] of cases) {
    const mark = statusOf(code);
    assert.equal(mark.letter, letter, `${code}: letter`);
    assert.equal(mark.kind, kind, `${code}: kind`);
  }
});

test("statusOf never prints a blank letter for a thin or empty code", () => {
  for (const code of ["", " ", "M"]) {
    assert.match(statusOf(code).letter, /^[A-Z]$/, `${JSON.stringify(code)}: one capital`);
  }
});

// parseUnifiedDiff: hunk ranges and line numbering -------------------------

const MODIFIED = [
  "diff --git a/src/a.ts b/src/a.ts",
  "index 1111111..2222222 100644",
  "--- a/src/a.ts",
  "+++ b/src/a.ts",
  "@@ -1,3 +1,4 @@ export function run()",
  " const one = 1;",
  "-const two = 2;",
  "+const two = 22;",
  "+const three = 3;",
  " return one;",
  "",
].join("\n");

test("parseUnifiedDiff reads the hunk header into its ranges and section", () => {
  const files = parseUnifiedDiff(MODIFIED);
  assert.equal(files.length, 1);
  assert.equal(files[0]!.newPath, "src/a.ts");
  const [hunk] = files[0]!.hunks;
  assert.ok(hunk, "one hunk");
  assert.equal(hunk.oldStart, 1);
  assert.equal(hunk.oldCount, 3);
  assert.equal(hunk.newStart, 1);
  assert.equal(hunk.newCount, 4);
  assert.equal(hunk.section, "export function run()");
  assert.match(hunk.header, /^@@ -1,3 \+1,4 @@/);
});

test("parseUnifiedDiff numbers every line on its own side", () => {
  const [hunk] = hunksOf(parseUnifiedDiff(MODIFIED));
  assert.ok(hunk);
  assert.deepEqual(
    hunk.lines.map((l) => [l.kind, l.oldNo, l.newNo, l.text]),
    [
      ["ctx", 1, 1, "const one = 1;"],
      ["del", 2, null, "const two = 2;"],
      ["add", null, 2, "const two = 22;"],
      ["add", null, 3, "const three = 3;"],
      ["ctx", 3, 4, "return one;"],
    ],
  );
});

test("parseUnifiedDiff keeps several hunks of one file apart", () => {
  const body = [
    "diff --git a/x.txt b/x.txt",
    "--- a/x.txt",
    "+++ b/x.txt",
    "@@ -1 +1 @@",
    "-a",
    "+b",
    "@@ -20,2 +20,2 @@ tail",
    " keep",
    "-old",
    "+new",
    "",
  ].join("\n");
  const [file] = parseUnifiedDiff(body);
  assert.equal(file!.hunks.length, 2);
  assert.equal(file!.hunks[1]!.oldStart, 20);
  assert.equal(file!.hunks[1]!.section, "tail");
  assert.equal(file!.hunks[1]!.lines.length, 3);
});

test("parseUnifiedDiff reads a new file (the untracked lane) as additions only", () => {
  const body = [
    "diff --git a/fresh.txt b/fresh.txt",
    "new file mode 100644",
    "index 0000000..1111111",
    "--- /dev/null",
    "+++ b/fresh.txt",
    "@@ -0,0 +1,2 @@",
    "+one",
    "+two",
    "",
  ].join("\n");
  const [file] = parseUnifiedDiff(body);
  assert.equal(file!.oldPath, "");
  assert.equal(file!.newPath, "fresh.txt");
  assert.deepEqual(file!.hunks[0]!.lines.map((l) => l.kind), ["add", "add"]);
  assert.deepEqual(file!.hunks[0]!.lines.map((l) => l.newNo), [1, 2]);
});

test("parseUnifiedDiff survives an empty body and the no-newline marker", () => {
  assert.deepEqual(parseUnifiedDiff(""), []);
  const body = [
    "diff --git a/x b/x",
    "--- a/x",
    "+++ b/x",
    "@@ -1 +1 @@",
    "-a",
    "\\ No newline at end of file",
    "+b",
    "\\ No newline at end of file",
    "",
  ].join("\n");
  const [hunk] = hunksOf(parseUnifiedDiff(body));
  assert.deepEqual(hunk!.lines.map((l) => l.kind), ["del", "add"]);
});

test("hunksOf flattens every file's hunks in order", () => {
  const two = [
    "diff --git a/a b/a",
    "--- a/a",
    "+++ b/a",
    "@@ -1 +1 @@",
    "-a",
    "+A",
    "diff --git a/b b/b",
    "--- a/b",
    "+++ b/b",
    "@@ -5 +5 @@",
    "-b",
    "+B",
    "",
  ].join("\n");
  const hunks = hunksOf(parseUnifiedDiff(two));
  assert.equal(hunks.length, 2);
  assert.equal(hunks[0]!.oldStart, 1);
  assert.equal(hunks[1]!.oldStart, 5);
});

// the registry entry ------------------------------------------------------

test("the git pane is a pinned secondary-sidebar singleton, never closable", () => {
  assert.ok((DOCK_COMPONENTS as readonly string[]).includes("git"), "in the openable universe");
  const entry = dockableOf("git");
  assert.equal(entry.class, "secondary-sidebar", "the class law's home");
  assert.equal(entry.area, "right", "area is DERIVED from the class");
  assert.equal(entry.policy, "singleton", "one git view per page");
  assert.equal(isClosableTab("git"), false, "a pinned strip tab carries no X");
  assert.ok(zonesOf("git").includes("main"), "the user may drag it into the main pane for width");
});

// GitPane.vue: the source contract ---------------------------------------

test("the pane reads exactly the two read routes under the session root law", () => {
  const src = read("harness", "files", "ui", "GitPane.vue");
  assert.match(src, /fetch\("\/files\/git\/status" \+ sessionQuery\.value\)/, "the status read");
  assert.match(src, /fetch\("\/files\/git\/diff" \+ query\)/, "the diff read");
  assert.match(src, /inject\(FOCUSED_SESSION_KEY, null\)/, "the focused session rides the injection");
  assert.match(src, /encodeURIComponent\(path\)/, "a path is encoded, never pasted raw");
});

test("the pane carries no mutating verb: the terminal owns commit and push", () => {
  const src = read("harness", "files", "ui", "GitPane.vue");
  assert.doesNotMatch(src, /method:\s*["'](POST|PUT|PATCH|DELETE)["']/, "no write method");
  assert.doesNotMatch(src, /\/files\/git\/(stage|commit|push|pull|checkout)/, "no git verb route");
  assert.match(src, /binary file - no text diff/, "the binary placeholder is named, not decoded");
});

test("the pane ships the module-UI narrow wiring and the hunk chrome", () => {
  const src = read("harness", "files", "ui", "GitPane.vue");
  assert.match(src, /:class="\{ narrow \}"/);
  assert.match(src, /ref="rootEl"/);
  assert.match(src, /useNarrow\(rootEl\)/);
  // the diff renders per HUNK, each with its own header band
  assert.match(src, /class="git-hunk"/);
  assert.match(src, /class="git-hunk-head"/);
  assert.match(src, /v-for="\(hunk, i\) in hunks"/);
  assert.match(src, /\.git-pane\.narrow \.git-line \{/, "its narrow rules ship scoped");
});

test("app.vue binds the pane's outlet to the module's component", () => {
  const app = read("webui", "app", "app.vue");
  assert.match(app, /import GitPane from "\.\.\/\.\.\/harness\/files\/ui\/GitPane\.vue"/);
  assert.match(app, /<template #pane-git>[\s\S]*?<GitPane/);
});
