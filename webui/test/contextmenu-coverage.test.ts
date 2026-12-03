// omega webui: the CONTENT surfaces' right-click grammar - the message verbs, the
// selection, code block, link, image, input and empty-chat rows, and the wiring that puts
// each one on its surface. The browser half is the journeys suite; this file is the
// pure-row pin.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import {
  codeExtension,
  codeMenuItems,
  emptyChatMenuItems,
  imageExtension,
  imageMenuItems,
  inputMenuItems,
  isSelectionDrag,
  linkMenuItems,
  messageMenuItems,
  selectionMenuItems,
  type ImageMenuDeps,
  type InputMenuDeps,
  type LinkMenuDeps,
  type MessageMenuDeps,
} from "../app/composables/contentMenus.ts";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");
const read = (...p: string[]) => readFileSync(join(root, ...p), "utf8");

function ids(entries: readonly unknown[]): string[] {
  return entries.map((e) => (e as { id?: string }).id ?? "separator");
}

function labels(entries: readonly unknown[]): string[] {
  return entries
    .filter((e) => (e as { id?: string }).id !== undefined)
    .map((e) => (e as { label: string }).label);
}

function messageDeps(over: Partial<MessageMenuDeps> = {}): MessageMenuDeps {
  return {
    canQuote: true,
    canBranch: true,
    canContinue: false,
    canEdit: false,
    copy: () => {},
    quote: () => {},
    branch: () => {},
    resume: () => {},
    edit: () => {},
    ...over,
  };
}

describe("the message surface: copy, quote reply, branch, continue, edit", () => {
  it("offers the grilled list in order on a finished assistant response", () => {
    const items = messageMenuItems(messageDeps({ canContinue: true }));
    assert.deepEqual(ids(items), [
      "message:copy",
      "message:quote",
      "separator",
      "message:branch",
      "message:continue",
    ]);
    assert.deepEqual(labels(items), [
      "Copy",
      "Quote reply",
      "Branch from here",
      "Continue",
    ]);
  });

  it("reads Edit on a USER turn and never Continue there", () => {
    const items = messageMenuItems(
      messageDeps({ canContinue: false, canEdit: true, canQuote: true }),
    );
    assert.deepEqual(ids(items), [
      "message:copy",
      "message:quote",
      "separator",
      "message:branch",
      "message:edit",
    ]);
    assert.equal(labels(items).includes("Continue"), false);
  });

  it("keeps a verb off the list when it cannot act", () => {
    const bare = messageMenuItems(
      messageDeps({
        canQuote: false,
        canBranch: false,
        canContinue: false,
        canEdit: false,
      }),
    );
    assert.deepEqual(ids(bare), ["message:copy"], "nothing fireable beyond a copy");
    assert.deepEqual(labels(bare), ["Copy"]);
  });

  it("runs the row it names", () => {
    const log: string[] = [];
    const items = messageMenuItems(
      messageDeps({
        canContinue: true,
        canEdit: true,
        copy: () => log.push("copy"),
        quote: () => log.push("quote"),
        branch: () => log.push("branch"),
        resume: () => log.push("continue"),
        edit: () => log.push("edit"),
      }),
    );
    for (const item of items) {
      const row = item as { run?: () => void };
      row.run?.();
    }
    assert.deepEqual(log, ["copy", "quote", "branch", "continue", "edit"]);
  });
});

describe("the selection surface: copy, ask about this", () => {
  it("offers the quote only where a composer can take it", () => {
    const withAsk = selectionMenuItems({ text: "picked", copy: () => {}, ask: () => {} });
    assert.deepEqual(labels(withAsk), ["Copy", "Ask about this"]);
    const bare = selectionMenuItems({ text: "picked", copy: () => {} });
    assert.deepEqual(labels(bare), ["Copy"], "no composer, no ask row");
  });
});

describe("the code block surface: copy, save as file", () => {
  it("offers both block verbs", () => {
    assert.deepEqual(labels(codeMenuItems({ language: "go", source: "x := 1" })), [
      "Copy",
      "Save as file",
    ]);
  });

  it("maps the fence language to a file extension", () => {
    assert.equal(codeExtension("go"), "go");
    assert.equal(codeExtension("golang"), "go");
    assert.equal(codeExtension("JavaScript"), "js");
    assert.equal(codeExtension(""), "txt");
    assert.equal(codeExtension("klingon"), "txt", "an unknown fence lands as text");
  });
});

describe("the link surface: open in a new tab, copy link", () => {
  it("offers both and runs open", () => {
    let opened = 0;
    const deps: LinkMenuDeps = { href: "https://example.com/x", open: () => { opened++; } };
    const items = linkMenuItems(deps);
    assert.deepEqual(labels(items), ["Open in new tab", "Copy link"]);
    (items[0] as { run: () => void }).run();
    assert.equal(opened, 1);
  });
});

describe("the image surface: copy, open, save", () => {
  it("offers the three image verbs", () => {
    const deps: ImageMenuDeps = { src: "data:image/png;base64,AAAA", open: () => {} };
    assert.deepEqual(labels(imageMenuItems(deps)), ["Copy image", "Open", "Save"]);
    assert.equal(imageExtension("data:image/jpeg;base64,AAAA"), "jpg");
    assert.equal(imageExtension("data:image/svg+xml;charset=utf-8,<svg/>"), "svg");
    assert.equal(imageExtension("blob:http://x/y"), "png");
  });
});

describe("the input surface: cut, copy, paste, select all", () => {
  it("disables the two selection verbs with nothing selected", () => {
    const deps: InputMenuDeps = {
      hasSelection: false,
      cut: () => {},
      copy: () => {},
      paste: () => {},
      selectAll: () => {},
    };
    const items = inputMenuItems(deps);
    assert.deepEqual(ids(items), ["input:cut", "input:copy", "input:paste", "separator", "input:select-all"]);
    assert.equal((items[0] as { disabled?: boolean }).disabled, true);
    assert.equal((items[1] as { disabled?: boolean }).disabled, true);
    assert.equal((items[2] as { disabled?: boolean }).disabled, undefined);
  });

  it("lights cut and copy once a selection exists", () => {
    const items = inputMenuItems({
      hasSelection: true,
      cut: () => {},
      copy: () => {},
      paste: () => {},
      selectAll: () => {},
    });
    assert.equal((items[0] as { disabled?: boolean }).disabled, false);
    assert.equal((items[1] as { disabled?: boolean }).disabled, false);
  });
});

describe("the empty chat area: new session, paste", () => {
  it("offers the two area verbs", () => {
    assert.deepEqual(labels(emptyChatMenuItems({ newSession: () => {}, paste: () => {} })), [
      "New session",
      "Paste",
    ]);
  });
});

describe("the selection-drag kill law", () => {
  it("reads a held left button as a drag, never a menu request", () => {
    assert.equal(isSelectionDrag({ buttons: 1 }), true);
    assert.equal(isSelectionDrag({ buttons: 3 }), true, "left+a button is still the drag");
    assert.equal(isSelectionDrag({ buttons: 2 }), false, "a bare right-press opens the menu");
    assert.equal(isSelectionDrag({ buttons: 0 }), false);
  });
});

describe("wiring: every content surface registers through the one service", () => {
  it("ChatMessage resolves selection, link, code, image and message", () => {
    const vue = read("webui/app/components/chat/ChatMessage.vue");
    assert.match(vue, /@contextmenu="onContextMenu"/);
    assert.match(vue, /inject\(CONTEXT_MENU_KEY, null\)/);
    assert.match(vue, /selectionMenuItems\(/);
    assert.match(vue, /linkMenuItems\(/);
    assert.match(vue, /codeMenuItems\(/);
    assert.match(vue, /imageMenuItems\(/);
    assert.match(vue, /messageMenuItems\(/);
  });

  it("ChatTab owns the empty area and the draft-bound verbs", () => {
    const vue = read("webui/app/components/ChatTab.vue");
    assert.match(vue, /@contextmenu="onChatContextMenu"/);
    assert.match(vue, /emptyChatMenuItems\(/);
    assert.match(vue, /function onQuote\(/);
    assert.match(vue, /function onContinue\(/);
    assert.match(vue, /function onEdit\(/);
    assert.match(vue, /host\.setFork\(stateKey, prev\)/);
    assert.match(vue, /host\.replayFork\(stateKey, messageId/);
  });

  it("AppComposer answers its own field", () => {
    const vue = read("webui/app/components/chat/AppComposer.vue");
    assert.match(vue, /@contextmenu="onContextMenu"/);
    assert.match(vue, /inputMenuItems\(/);
    assert.match(vue, /menuable: false/, "the URL chip keeps its own rows");
  });

  it("ReferencePill carries the reference verbs", () => {
    const vue = read("webui/app/components/chat/ReferencePill.vue");
    assert.match(vue, /@contextmenu="onContextMenu"/);
    assert.match(vue, /id: "pill:copy"/);
  });

  it("the one menu window installs the window-level fallback", () => {
    const vue = read("webui/app/components/ui/ContextMenu.vue");
    assert.match(vue, /installContentMenuFallback\(\)/);
  });

  it("the desktop window turns WebView2's own menu off", () => {
    const go = read("cmd/omega/desktop_windows.go");
    assert.match(go, /options\.DefaultContextMenuDisabled = true/);
  });

  it("the chat channel resumes an assistant fork with no new message", () => {
    const go = read("agent/api/server.go");
    assert.match(go, /CONTINUE: an assistant-point fork with nothing to send resumes the turn/);
    assert.match(go, /req\.branchParent = req\.Fork/);
  });
});
