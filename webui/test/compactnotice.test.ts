// omega webui: the compact's chat lines and the terminal/log lines are ONE wording.
// The server decides both (agent.CompactSay); the chat must not invent its own phrasing,
// so the client constants are pinned to the Go source, and the render is pinned to show
// them IN the transcript (never only in the status line the activity text hides).
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

import {
  COMPACT_FAILED_LINE,
  COMPACT_START_LINE,
  COMPACT_STATE_DONE,
  COMPACT_WAITING_LINE,
} from "../app/composables/commands.ts";

const here = dirname(fileURLToPath(import.meta.url));
const goCompact = readFileSync(join(here, "../../agent/sessioncompact.go"), "utf8");
const chatTab = readFileSync(join(here, "../app/components/ChatTab.vue"), "utf8");

describe("the compact's four lines: one wording across the two surfaces", () => {
  it("the start line is the server's own phrase", () => {
    assert.ok(
      goCompact.includes(`Text:  "${COMPACT_START_LINE}"`),
      `${COMPACT_START_LINE} must be the phrase agent.CompactStartWords words`,
    );
  });

  it("the failed line is the server's own phrase", () => {
    assert.ok(
      goCompact.includes(`Text:  "${COMPACT_FAILED_LINE}"`),
      `${COMPACT_FAILED_LINE} must be the phrase agent.CompactFailedWords words`,
    );
  });

  it("done and skipped are the server's, never re-derived in the client", () => {
    assert.match(goCompact, /"Done: from %d to %d tokens, %d messages folded"/);
    assert.ok(goCompact.includes(`"Skipped: " + compactSkipReason`), "one skipped wording");
    // the client renders the answer text verbatim: no local sprintf of the numbers
    assert.ok(COMPACT_STATE_DONE === "done");
    assert.match(COMPACT_WAITING_LINE, /Waiting for the compact/);
  });
});

describe("the compact lines live IN the chat", () => {
  it("the transcript renders them, ahead of the activity line", () => {
    const notices = chatTab.indexOf('class="compact-line"');
    const activity = chatTab.indexOf('class="activity-line"');
    assert.ok(notices > -1, "ChatTab renders the notice rows");
    assert.ok(activity > -1, "ChatTab still renders the activity line");
    assert.ok(notices < activity, "the compact lines precede the activity line");
  });

  it("each state carries its own class so the failed line can be tinted", () => {
    assert.match(chatTab, /:class="'compact-' \+ notice\.state"/);
  });

  it("the status line cannot hide them - they are not one of its branches", () => {
    const block = chatTab.slice(
      chatTab.indexOf('v-for="notice in notices"'),
      chatTab.indexOf('class="activity-line"'),
    );
    assert.doesNotMatch(block, /v-else-if="statusLine"/, "the notices are never the status line");
  });
});
