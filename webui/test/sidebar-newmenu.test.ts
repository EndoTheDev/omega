// omega webui: source-check for the left bar's new-chat doors. The merged agents-and-chats
// list replaced the old chats list: the split "+ New Session" button and its caret type
// picker are gone, and the new-chat door is the agent row's plus (the main agent's plus is
// the shell's new-conversation intent) beside the empty-space menu's New session row.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath, URL } from "node:url";

const root = fileURLToPath(new URL("..", import.meta.url));
const src = (p: string): string => readFileSync(`${root}${p}`, "utf8");

const sidebar = src("../harness/store/ui/AppSidebar.vue");
const list = src("../harness/store/ui/AgentChatList.vue");
const app = src("app/app.vue");

describe("the left bar's new-chat doors (the merged list)", () => {
  it("every agent row carries its own plus, named for that agent", () => {
    assert.match(list, /class="icon-btn agentchat-plus"/, "the plus is on the row");
    assert.match(list, /:title="`New chat with \$\{group\.agent\.name\}`"/, "the tooltip names the agent");
    assert.match(list, /:aria-label="`New chat with \$\{group\.agent\.name\}`"/, "the reader name matches");
    assert.match(list, /@click\.stop="newChat\(group\.agent\.name\)"/, "the click never opens the agent row");
    assert.equal((list.match(/class="icon-btn agentchat-plus"/g) ?? []).length, 1, "one plus per row");
  });

  it("the main agent's plus is the shell's new-conversation intent", () => {
    assert.match(
      list,
      /async function newChat\(name: string\): Promise<void> \{\s*if \(name === DefaultAgentName\) \{\s*emit\("new"\);\s*return;/,
      "the main plus emits the sidebar's new intent",
    );
    assert.match(list, /const path = `\/agents\/\$\{encodeURIComponent\(name\)\}\/sessions`/, "a named agent mints its own session");
    assert.match(list, /emit\("open", id\)/, "the minted chat opens from its row");
  });

  it("the empty space's menu carries New session on the same intent", () => {
    assert.match(
      list,
      /sessionEmptyMenuItems\(\{\s*newAgent: \(\) => openAgentForm\(""\),\s*newSession: \(\) => emit\("new"\),\s*\}\)/,
      "the empty-space New session emits the new intent",
    );
    assert.match(sidebar, /new: \(\) => emit\("new"\)/, "the shell forwards the intent up");
    assert.match(app, /@new="openChatTab\(null\)"/, "the shell's new intent opens a fresh chat tab");
  });

  it("the old split button, its caret picker and the Ephemeral entry are gone", () => {
    assert.doesNotMatch(sidebar, /\+ New Session/, "no split button body");
    assert.doesNotMatch(sidebar, /newMenuEntries/, "no caret type picker");
    assert.doesNotMatch(sidebar, /new-ephemeral/, "no ephemeral emit");
    assert.doesNotMatch(app, /@new-ephemeral/, "the shell binds no ephemeral door");
    assert.doesNotMatch(list, /ephemeral/i, "no ephemeral entry in the merged list");
  });
});
