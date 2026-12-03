// omega webui: the post-turn files-changed notice.
//
// Three layers, matching the house patterns:
//   runfiles.ts  - the record -> row mapping and the path rules (pure);
//   the two render paths - the canvas paint and the restore builder both append ONE row
//                  at the tail from the server's record, never from tool text, and the
//                  row is absent at N=0;
//   the components - ChatItem mounts the row, RunNotice is the row, GitPane narrows
//                  its list to the notice's scope.
// Run: node --test test/ (node >= 23 runs TS natively)
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

import { createCanvasTranscript } from "../app/composables/chat.ts";
import { createRestoreTranscript } from "../app/composables/omega.ts";
import type { ChatPayloadWire, ChatRowWire, FilesItem } from "../app/composables/omega.ts";
import {
  filesChangedLabel,
  filesNoticeItem,
  runPaths,
  samePaths,
} from "../app/composables/runfiles.ts";

const here = dirname(fileURLToPath(import.meta.url));
const root = join(here, "..");
const read = (...parts: string[]): string => readFileSync(join(root, ...parts), "utf8");

function userRow(id: string, content: string): ChatRowWire {
  return {
    id,
    role: "user",
    status: "complete",
    blocks: [{ type: "text", content }],
  };
}

function answerRow(id: string, content: string): ChatRowWire {
  return {
    id,
    role: "assistant",
    status: "complete",
    blocks: [{ type: "text", content }],
  };
}

const payload = (rows: ChatRowWire[], files?: string[]): ChatPayloadWire => ({
  session: "s1",
  rows,
  ...(files ? { files } : {}),
});

// the record's path rules -------------------------------------------------

test("runPaths keeps workspace-relative paths and drops what the diff route cannot take", () => {
  assert.deepEqual(
    runPaths(["src/a.ts", "docs/b.md", "src/a.ts", "", "  ", "/etc/passwd", "C:/x.txt", "../up.txt", "./c.ts", "a//b"]),
    ["src/a.ts", "docs/b.md", "c.ts"],
  );
  assert.deepEqual(runPaths("not an array"), []);
  assert.deepEqual(runPaths(null), []);
});

test("filesChangedLabel: one file, N files", () => {
  assert.equal(filesChangedLabel(1), "1 file changed");
  assert.equal(filesChangedLabel(2), "2 files changed");
  assert.equal(filesChangedLabel(0), "0 files changed");
});

test("filesNoticeItem: a row for a non-empty record, none for empty or malformed", () => {
  assert.deepEqual(filesNoticeItem(["a.ts", "b.ts"]), { kind: "files", files: ["a.ts", "b.ts"] });
  assert.equal(filesNoticeItem([]), null);
  assert.equal(filesNoticeItem(undefined), null);
  assert.equal(filesNoticeItem(["/abs.ts", "../up.ts"]), null);
});

test("samePaths compares the record element-wise (the paint-stability gate)", () => {
  assert.equal(samePaths(["a", "b"], ["a", "b"]), true);
  assert.equal(samePaths(["a"], ["a", "b"]), false);
  assert.equal(samePaths(["a", "b"], ["b", "a"]), false);
});

// the canvas paint: the live surface -------------------------------------

test("canvas paint: N>0 appends exactly one notice row at the tail", () => {
  const t = createCanvasTranscript();
  const items = t.apply(payload([userRow("m1", "write it"), answerRow("m2", "done")], ["a.ts", "b.ts"]));
  const notice = items[items.length - 1] as FilesItem;
  assert.equal(items.length, 3);
  assert.equal(notice.kind, "files");
  assert.deepEqual(notice.files, ["a.ts", "b.ts"]);
});

test("canvas paint: no row at N=0, and the row leaves when a later payload carries none", () => {
  const t = createCanvasTranscript();
  const rows = [userRow("m1", "read it"), answerRow("m2", "done")];
  const before = t.apply(payload(rows));
  assert.equal(before.some((it) => it.kind === "files"), false);

  const withFiles = t.apply(payload(rows, ["a.ts"]));
  assert.equal((withFiles[withFiles.length - 1] as FilesItem).kind, "files");

  const after = t.apply(payload(rows));
  assert.equal(after.some((it) => it.kind === "files"), false);
});

test("canvas paint: a delta repaint keeps the notice's object (no remount)", () => {
  const t = createCanvasTranscript();
  const first = t.apply(payload([userRow("m1", "q")], ["a.ts", "b.ts"]));
  const second = t.apply(payload([userRow("m1", "q")], ["a.ts", "b.ts"]));
  assert.equal(second[second.length - 1], first[first.length - 1]);
});

// the restore path: the reload surface -----------------------------------

const wire = [
  { kind: "user" as const, id: "m1", content: "q" },
  { kind: "message" as const, id: "m2", content: "done" },
];

test("restore: the transcript's files field appends the notice, and clears with it", () => {
  const t = createRestoreTranscript();
  const withFiles = t.apply(wire, "s1", ["src/a.ts", "src/b.ts"]);
  const notice = withFiles[withFiles.length - 1] as FilesItem;
  assert.equal(notice.kind, "files");
  assert.deepEqual(notice.files, ["src/a.ts", "src/b.ts"]);
  assert.equal(filesChangedLabel(notice.files.length), "2 files changed");

  const without = t.apply(wire, "s1", []);
  assert.equal(without.some((it) => it.kind === "files"), false);
});

test("restore: a refetch keeps the notice's object and rewrites only a changed record", () => {
  const t = createRestoreTranscript();
  const first = t.apply(wire, "s1", ["a.ts", "b.ts"]);
  const second = t.apply(wire, "s1", ["a.ts", "b.ts"]);
  assert.equal(second[second.length - 1], first[first.length - 1]);

  const third = t.apply(wire, "s1", ["a.ts"]);
  assert.equal(third[third.length - 1], first[first.length - 1]);
  assert.deepEqual((third[third.length - 1] as FilesItem).files, ["a.ts"]);
});

// the components' contract ----------------------------------------------

test("ChatItem mounts the notice for the files kind", () => {
  const source = read("app", "components", "ChatItem.vue");
  assert.match(source, /item\.kind === 'files'/);
  assert.match(source, /<RunNotice/);
});

test("RunNotice: the count line, the view-diff button, and the one door into the pane", () => {
  const source = read("app", "components", "chat", "RunNotice.vue");
  assert.match(source, /filesChangedLabel/);
  assert.match(source, /view diff/);
  assert.match(source, /openGitScope\(props\.session, props\.files\)/);
  // no diff is rendered here: the pane is the one diff view
  assert.doesNotMatch(source, /files\/git\/diff/);
});

test("GitPane narrows its changed-path list to the notice's run scope", () => {
  const source = read("..", "harness", "files", "ui", "GitPane.vue");
  assert.match(source, /useGitScope/);
  assert.match(source, /visibleFiles/);
  assert.match(source, /s\.session !== session/, "a scope for another session is ignored");
  assert.match(source, /keep\.map/, "scoped rows come from the run's own record, not the status list");
  assert.match(source, /f\.code === "\?\?"/, "an untracked directory's collapse still marks its files");
  assert.match(source, /selectable: false/, "a path the tree no longer marks is not clickable");
  assert.match(source, /:disabled="f\.selectable === false"/);
});
