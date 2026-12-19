// omega webui: store off means unsaved chat. With the store module off a new chat is the
// existing unsaved chat (the ephemeral lane), the tab is marked not saved with its limits,
// and the session list shows one notice in place of the rows. The dock half is exercised
// on a real tree; the three surfaces (app.vue, ChatTab.vue, AppSidebar.vue) are pinned
// against their source, the house shape for template-only wiring.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath, URL } from "node:url";

import {
  assignChatKeys,
  firstDraftChatTab,
  firstUnsavedChatTab,
  makePane,
  makeSplit,
  nextTabKey,
  openTab,
  setTabSessionRef,
  type DockNode,
} from "../app/composables/dock.ts";
import { createChatHost, type ChatHost } from "../app/composables/chat.ts";

const webui = fileURLToPath(new URL("..", import.meta.url));
const repo = fileURLToPath(new URL("../..", import.meta.url));
const src = (p: string): string => readFileSync(`${webui}${p}`, "utf8");
const appSrc = src("/app/app.vue");
const chatTabSrc = src("/app/components/ChatTab.vue");
const sidebarSrc = readFileSync(`${repo}/harness/store/ui/AppSidebar.vue`, "utf8");
const listSrc = readFileSync(`${repo}/harness/store/ui/AgentChatList.vue`, "utf8");

describe("firstUnsavedChatTab: the store-off new-chat door", () => {
  // sidebar | chat, chat keyed: the shipped default tree shape
  function tree(): DockNode {
    return assignChatKeys(
      makeSplit("row", [makePane("sidebar", 240), makePane("chat")]),
    );
  }
  function chatPaneId(tree: DockNode): string {
    return (tree as { children: DockNode[] }).children[1]!.id;
  }

  it("a fresh draft chat tab is the unsaved chat", () => {
    const t = tree();
    const found = firstUnsavedChatTab(t);
    assert.ok(found, "the default draft tab counts");
    assert.equal(found!.tab.sessionRef, undefined);
    assert.equal(found!.paneId, chatPaneId(t));
  });

  it("a saved session tab is NOT the unsaved chat", () => {
    const t = tree();
    const draft = firstDraftChatTab(t)!;
    const saved = setTabSessionRef(t, draft.tab.key!, "s-42");
    assert.equal(firstUnsavedChatTab(saved), null, "a bound session has a row to save into");
  });

  it("an ephemeral tab is found beside a saved one, bound eph- id included", () => {
    const t = tree();
    const paneId = chatPaneId(t);
    // bind the default draft to a saved session, then open the ephemeral tab beside it
    const draft = firstDraftChatTab(t)!;
    let saved = setTabSessionRef(t, draft.tab.key!, "s-42");
    saved = openTab(saved, paneId, {
      component: "chat",
      sessionRef: "ephemeral",
      key: nextTabKey(),
    });
    const found = firstUnsavedChatTab(saved);
    assert.ok(found);
    assert.equal(found!.tab.sessionRef, "ephemeral");
    assert.equal(found!.index, 1, "the saved tab is not the unsaved chat");

    const bound = setTabSessionRef(saved, found!.tab.key!, "eph-abc123");
    const after = firstUnsavedChatTab(bound);
    assert.ok(after, "the server-minted eph- id keeps the unsaved binding");
    assert.equal(after!.tab.sessionRef, "eph-abc123");
  });
});

describe("AppSidebar: one notice in place of the rows", () => {
  it("the store-off prop is declared on the panel", () => {
    assert.match(sidebarSrc, /storeOff\?:\s*boolean/, "the panel takes the store state");
  });

  it("the list is gated off and the notice carries the ruled sentence", () => {
    assert.match(
      listSrc,
      /<ul class="agentchat-list">[\s\S]{0,200}?v-if="storeOff"[\s\S]{0,200}?Sessions are not saved - the store module is off\./,
      "the one line names the reason, inside the list's scrollport",
    );
    assert.match(
      listSrc,
      /<\/li>\s*<template v-else>/,
      "rows and notice are exclusive",
    );
  });
});

describe("app.vue: the store-off new-chat wiring", () => {
  it("the store state is the module store's own off set", () => {
    assert.match(
      appSrc,
      /const storeOff = computed\(\(\) => modulesOff\.value\.has\("store"\)\)/,
      "one source: the module-state store",
    );
  });

  it("both sidebar panes receive the store state", () => {
    const bindings = appSrc.match(/:store-off="storeOff"/g) ?? [];
    assert.equal(bindings.length, 2, "desktop + mobile sessions pane");
  });

  it("a new chat with the store off routes to the unsaved chat", () => {
    const open = appSrc.match(/function openChatTab\([\s\S]*?\n  \}\n/)?.[0] ?? "";
    assert.match(
      open,
      /if \(!sessionId && storeOff\.value\) \{\s*openUnsavedChat\(\);/,
      "the null open is the unsaved chat while the store is off",
    );
    assert.match(
      appSrc,
      /function openUnsavedChat\(\)[\s\S]*?dock\.firstUnsavedChatTab\(\)/,
      "the one-unsaved-chat law: focus before minting",
    );
  });

  it("the ephemeral tab chip reads not saved", () => {
    assert.match(appSrc, /return "not saved";/, "the tab marker");
    assert.doesNotMatch(appSrc, /return "ephemeral";/, "the old label is gone");
  });

  it("the store switch never needs a restart: the list follows the off set", () => {
    assert.match(
      appSrc,
      /watch\(storeOff, \(off\) => \{\s*if \(off\) sessions\.value = \[\];\s*else void refreshSessions\(\);/,
      "off empties to the notice, on re-reads the rows",
    );
  });
});

describe("a draft mounted across the off switch", () => {
  // the exact shape createChatHost is handed by app.vue, minus the surfaces a claim never touches
  function host(defaultWorkspace = ""): ChatHost {
    return createChatHost({
      setTabSessionRef: () => {},
      refreshSessions: () => {},
      sessionRow: () => undefined,
      markRead: () => {},
      isFocused: () => false,
      defaultWorkspace: () => defaultWorkspace,
    });
  }

  it("starts as a saved draft: not ephemeral, the default workspace pinned", () => {
    const h = host("D:/work");
    const draft = h.ensureState("tab-1", null);
    assert.equal(draft.ephemeral, false, "store on: a plain draft saves");
    assert.equal(draft.workspaceIntent, "D:/work", "the default workspace rides the create");
  });

  it("the store going off claims it: ephemeral, still unbound, no workspace intent sent", () => {
    const h = host("D:/work");
    const draft = h.ensureState("tab-1", null);
    // ChatTab's claim: the watcher fires on the switch, not on a remount
    h.ensureState("tab-1", null, true);
    assert.equal(draft.ephemeral, true, "the marker and the ephemeral send follow the switch");
    assert.equal(draft.sessionId, null, "still unbound until the first send mints the eph- id");
    // submit's workspace gate: an ephemeral state never rides the create (the 400 shape)
    const ws = !draft.sessionId && !draft.ephemeral ? draft.workspaceIntent : "";
    assert.equal(ws, "", "the default workspace does not ride an ephemeral send");
  });

  it("the bit never flips back: a remount with the store on keeps it unsaved", () => {
    const h = host();
    const draft = h.ensureState("tab-1", null);
    h.ensureState("tab-1", null, true);
    // a remount passes `isEphemeral || undefined`, and a fresh draft is not ephemeral
    h.ensureState("tab-1", null, undefined);
    assert.equal(draft.ephemeral, true, "nothing typed into an unsaved chat is written silently");
  });

  it("a saved session is not claimed: its own id keeps it on the refusal lane", () => {
    const h = host();
    const saved = h.ensureState("tab-2", "s-42");
    assert.equal(saved.ephemeral, false);
    // the claim only fires for an unbound chat, so a saved tab never reaches this call
    assert.equal(saved.sessionId, "s-42", "the store-off saved tab is refused by name instead");
  });

  it("ChatTab carries the claim watcher on the switch, not only on mount", () => {
    assert.match(
      chatTabSrc,
      /watch\(\s*\(\) => storeOff\.value && !sessionId\.value,[\s\S]{0,160}?host\.ensureState\(stateKey, null, true\);/,
      "a mounted draft joins the unsaved lane when the store goes off",
    );
    assert.match(
      chatTabSrc,
      /storeOff\.value && !props\.tab\.sessionRef\)/,
      "the at-mount draft rides the same lane",
    );
  });

  it("the chip reads the claimed bit, so an unnamed draft never shows new chat as unsaved", () => {
    assert.match(
      appSrc,
      /if \(!tab\.sessionRef\) \{[\s\S]{0,240}?const st = tab\.key \? host\.states\.get\(tab\.key\) : undefined;\s*return st\?\.ephemeral \? "not saved" : "new chat";/,
      "the chip and the marker agree before the first send binds the eph- id",
    );
  });

  it("submit's workspace gate is the ephemeral bit, not the binding", () => {
    const chatSrc = src("/app/composables/chat.ts");
    assert.match(
      chatSrc,
      /const ws = !st\.sessionId && !st\.ephemeral \? st\.workspaceIntent : "";/,
      "no workspace intent rides an ephemeral send",
    );
  });
});

describe("ChatTab: the not-saved marker and the limits", () => {
  it("a fresh chat while the store is off is the ephemeral chat", () => {
    assert.match(
      chatTabSrc,
      /\(storeOff\.value && !props\.tab\.sessionRef\)/,
      "the store-off draft rides the existing ephemeral lane",
    );
  });

  it("the marker names not saved and lists the limits where the user meets them", () => {
    assert.match(chatTabSrc, /v-if="notSavedNotice"/, "the marker renders");
    assert.match(chatTabSrc, /not saved - this chat is not stored\./, "the ephemeral marker");
    assert.match(chatTabSrc, /Retry and fork are not available/, "the replay limits");
    assert.match(chatTabSrc, /gone when the app restarts/, "the restart limit");
    assert.match(
      chatTabSrc,
      /not saved while the store module is off - new messages are refused\./,
      "a saved tab while the store is off says what happens to new messages",
    );
  });

  it("fork, continue and edit are refused on an unsaved chat with the reason", () => {
    assert.match(
      chatTabSrc,
      /function refuseUnsaved\(action: string\): boolean \{[\s\S]*?statusLine = `\$\{action\} is not available on an unsaved chat`;/,
      "the refusal lands on the status line",
    );
    const refused = chatTabSrc.match(/if \(refuseUnsaved\("[^"]+"\)\) return;/g) ?? [];
    assert.equal(refused.length, 3, "onFork, onContinue, onEdit");
  });

  it("retry keeps its client-side refusal for an ephemeral state", () => {
    assert.match(chatTabSrc, /!state\.value\?\.ephemeral,/, "canRetry never arms");
  });

  it("a dead ephemeral binding is dropped at mount so the next send re-mints", () => {
    assert.match(
      chatTabSrc,
      /if \(r\.status !== 404\) return;[\s\S]{0,160}st\.sessionId = null;/,
      "a restarted host leaves a usable tab, not a dead id",
    );
  });
});
