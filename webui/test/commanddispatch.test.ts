// omega webui: the palette's dispatch contract.
// Two laws, both behavioural - the host is the real chat host with the
// wire stubbed:
// the invoking tab's session rides the dispatch body, so a
//     session-scoped command (/export, /search) acts on the tab
//     the operator typed in - and the shell verbs (/new /resume
//     /branch /label) never touch the wire at all;
// what the status line shows is the SERVER's answer - a refusal
//     arrives in its own words, and a table answer that opens with a
//     blank line still shows its header line instead of nothing.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import { createChatHost, type ChatHostDeps } from "../app/composables/chat.ts";
import { SHELL_COMMAND_NAMES, WEBUI_SHELL_COMMANDS } from "../app/composables/commands.ts";
import {
  allNodes,
  createDock,
  findComponentTab,
  findEdgePane,
  isPane,
  type DockNode,
} from "../app/composables/dock.ts";

class MemoryStorage {
  private m = new Map<string, string>();
  getItem(k: string): string | null {
    return this.m.get(k) ?? null;
  }
  setItem(k: string, v: string): void {
    this.m.set(k, String(v));
  }
  removeItem(k: string): void {
    this.m.delete(k);
  }
  get length(): number {
    return this.m.size;
  }
  key(i: number): string | null {
    return [...this.m.keys()][i] ?? null;
  }
}

function countComponent(tree: DockNode, component: string): number {
  let n = 0;
  for (const node of allNodes(tree)) {
    if (isPane(node)) n += node.tabs.filter((t) => t.component === component).length;
  }
  return n;
}


function deps(over: Partial<ChatHostDeps> = {}): ChatHostDeps {
  return {
    setTabSessionRef: () => {},
    refreshSessions: () => {},
    sessionRow: () => undefined,
    markRead: () => {},
    isFocused: () => false,
    ...over,
  };
}

type Captured = { url: string; body: Record<string, unknown> | null };

function stubFetch(reply: () => Response): { calls: Captured[]; restore: () => void } {
  const saved = globalThis.fetch;
  const calls: Captured[] = [];
  globalThis.fetch = (async (input: unknown, init?: { body?: unknown }) => {
    calls.push({
      url: String(input),
      body: init?.body ? (JSON.parse(String(init.body)) as Record<string, unknown>) : null,
    });
    return reply();
  }) as typeof fetch;
  return { calls, restore: () => (globalThis.fetch = saved) };
}

const json = (body: unknown, status = 200): Response =>
  new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });

describe("palette dispatch: the tab's session rides the wire", () => {
  it("a bound tab sends its own session with the command", async () => {
    const wire = stubFetch(() =>
      json({ kind: "command", text: "[exported 0 messages to s-1.jsonl]" }),
    );
    try {
      const host = createChatHost(deps());
      host.ensureState("c1", "s-1");
      await host.command("c1", "/export");
      assert.equal(wire.calls.length, 1, "one dispatch, no agent round trip");
      assert.equal(wire.calls[0]!.url, "/commands/dispatch");
      assert.deepEqual(
        wire.calls[0]!.body,
        { name: "/export", args: "", session_id: "s-1" },
        "the body names the command and the tab's session",
      );
      assert.match(
        host.states.get("c1")!.statusLine,
        /exported 0 messages to s-1\.jsonl/,
        "the answer is the server's own text",
      );
    } finally {
      wire.restore();
    }
  });

  it("an unsaved tab sends no session - the args keep their own shape", async () => {
    const wire = stubFetch(() => json({ kind: "command", text: "\n NAME MSGS\n" }));
    try {
      const host = createChatHost(deps());
      host.ensureState("c1"); // no session bound yet
      await host.command("c1", "/tree");
      assert.deepEqual(
        wire.calls[0]!.body,
        { name: "/tree", args: "" },
        "no session_id key at all when the tab has none",
      );
    } finally {
      wire.restore();
    }
  });

  it("args ride through beside the session", async () => {
    const wire = stubFetch(() => json({ kind: "command", text: "[search: needle]" }));
    try {
      const host = createChatHost(deps());
      host.ensureState("c1", "s-1");
      await host.command("c1", "/search needle");
      assert.deepEqual(wire.calls[0]!.body, {
        name: "/search",
        args: "needle",
        session_id: "s-1",
      });
    } finally {
      wire.restore();
    }
  });

  // t_146d3133: /new /resume /branch /label are SHELL verbs - the pane is the shell's, so
  // the shell opens, branches and renames. Nothing about them belongs on this wire.
  it("the session verbs never reach the dispatch at all", async () => {
    const wire = stubFetch(() => json({ kind: "command", text: "should never be asked" }));
    const ran: string[] = [];
    try {
      const host = createChatHost(
        deps({
          runCommand: (_key, text) => {
            ran.push(text);
            return true;
          },
        }),
      );
      host.ensureState("c1", "s-1");
      for (const draft of ["/new", "/resume #1", "/branch", "/label mine"]) {
        await host.command("c1", draft);
      }
      assert.equal(wire.calls.length, 0, "no dispatch: the shell handled every one of them");
      assert.deepEqual(ran, ["/new", "/resume #1", "/branch", "/label mine"]);
    } finally {
      wire.restore();
    }
  });

  it("a refusal lands in the owner's words, never as an invented miss", async () => {
    const wire = stubFetch(() => new Response("command failed: no active session to export\n", { status: 500 }));
    try {
      const host = createChatHost(deps());
      host.ensureState("c1");
      await host.command("c1", "/export");
      const line = host.states.get("c1")!.statusLine;
      assert.match(line, /no active session to export/, "the server's refusal is what the operator reads");
      assert.doesNotMatch(line, /no handler/, "the client never manufactures a miss");
    } finally {
      wire.restore();
    }
  });

  it("a table answer opening with a blank line still shows its header", async () => {
    const wire = stubFetch(() =>
      json({ kind: "command", text: "\n  #    NAME      MSGS  SESSION ID\n  1    alpha        0  s-1\n" }),
    );
    try {
      const host = createChatHost(deps());
      host.ensureState("c1", "s-1");
      await host.command("c1", "/tree");
      const line = host.states.get("c1")!.statusLine;
      assert.ok(line.length > 0, "a blank status line reads as nothing happened");
      assert.match(line, /#\s+NAME/, "the first line that carries text is the header");
    } finally {
      wire.restore();
    }
  });

  it("an answer with no text reads as no answer, never as a fabricated done", async () => {
    // A command that answers with no text must say so: the client never invents a
    // completion. (/compact has its own line now - this pins the general command path.)
    const wire = stubFetch(() => json({ kind: "command" }));
    try {
      const host = createChatHost(deps());
      host.ensureState("c1", "s-1");
      await host.command("c1", "/tree");
      const line = host.states.get("c1")!.statusLine;
      assert.doesNotMatch(line, /done/, "the client never invents a completion");
      assert.match(line, /no answer/, "an empty answer says that it was empty");
    } finally {
      wire.restore();
    }
  });

  it("a compact's own report is what the operator reads", async () => {
    const wire = stubFetch(() =>
      json({
        kind: "command",
        text: "Done: from about 12000 to about 900 tokens, 24 messages folded, 2 kept unchanged.",
        compact: {
          state: "done",
          before: 12000,
          after: 900,
          folded: 24,
          summary: "the folded summary",
          file: "/tmp/folded-1.md",
        },
      }),
    );
    try {
      const host = createChatHost(deps());
      host.ensureState("c1", "s-1");
      await host.command("c1", "/compact");
      assert.deepEqual(wire.calls[0]!.body, {
        name: "/compact",
        args: "",
        session_id: "s-1",
      });
      const st = host.states.get("c1")!;
      assert.equal(st.compact?.state, "done", "the tab's ONE compact block settled");
      assert.equal(
        st.compact?.text,
        "Done: from about 12000 to about 900 tokens, 24 messages folded, 2 kept unchanged.",
        "the block carries the server's own answer",
      );
      assert.equal(st.compact?.summary, "the folded summary", "the opened block shows it");
      assert.equal(st.compact?.file, "/tmp/folded-1.md", "and the folded file");
      assert.equal(st.compacting, false, "the compact released the tab");
    } finally {
      wire.restore();
    }
  });

  it("a compact that fails mid-dispatch keeps the failed line in the chat", async () => {
    const wire = stubFetch(() => json({ error: "boom" }, 500));
    try {
      const host = createChatHost(deps());
      host.ensureState("c1", "s-1");
      await host.command("c1", "/compact");
      assert.equal(host.states.get("c1")!.compact?.text, "Compacting failed, your chat is unchanged");
    } finally {
      wire.restore();
    }
  });
});

// /logs is a shell verb whose whole effect is a DOCK fact: the Logs view is a bottom-home
// singleton (dockables.ts), so the door reveals a closed bottom shell and FOCUSES a live
// instance - a second /logs must never seat a second tab. The app half is a .vue case
// (node cannot import a SFC), so the wiring is pinned against the source and the dock
// contract is proven behaviourally on the store.
describe("/logs opens the logs tab", () => {
  const appVue = readFileSync(
    fileURLToPath(new URL("../app/app.vue", import.meta.url)),
    "utf8",
  );

  it("is one shell row, listed in the reference it belongs to", () => {
    const row = WEBUI_SHELL_COMMANDS.find((c) => c.name === "/logs");
    assert.ok(row, "the composer's slash palette lists /logs");
    assert.equal(row!.kind, "shell", "the shell opens a tab - no module is dispatched");
    assert.equal(row!.description, "open the logs tab");
    assert.ok(
      SHELL_COMMAND_NAMES.has("/logs"),
      "the host routes it to the app handler before any dispatch",
    );
  });

  it("never reaches the wire - the host hands it to the app's own runCommand", async () => {
    const wire = stubFetch(() => json({ kind: "command", text: "should never be asked" }));
    const ran: string[] = [];
    try {
      const host = createChatHost(
        deps({
          runCommand: (_key, text) => {
            ran.push(text);
            return true;
          },
        }),
      );
      host.ensureState("c1", "s-1");
      await host.command("c1", "/logs");
      assert.equal(wire.calls.length, 0, "opening a tab is not a command dispatch");
      assert.deepEqual(ran, ["/logs"]);
    } finally {
      wire.restore();
    }
  });

  it("the case opens the observability view through the palette's dockable door", () => {
    const at = appVue.indexOf('case "/logs"');
    assert.ok(at > 0, "runCommand's switch carries the /logs case");
    const arm = appVue.slice(at, at + 400);
    assert.match(
      arm,
      /paletteOpenDockable\("observability"\)/,
      "the Logs view id goes through the ONE dock door, never a hand-minted tab",
    );
    assert.match(arm, /return true/, "the case consumes the verb");
  });

  it("the store keeps ONE logs view: a closed bottom reveals it, a live one is focused", () => {
    const dock = createDock(new MemoryStorage() as unknown as Storage);
    const bottom = findEdgePane(dock.tree.value, "bottom");
    assert.ok(bottom, "a fresh boot plants the bottom shell");
    const seated = bottom!;
    const seat = seated.tabs.findIndex((t) => t.component === "observability");
    assert.ok(seat >= 0, "the bottom strip's default tabs seat the Logs view");

    dock.focus(seated.id, seat);
    const focused = findEdgePane(dock.tree.value, "bottom")!;
    assert.equal(
      focused.tabs[focused.active]!.component,
      "observability",
      "the door's focus step lands on the Logs tab",
    );

    // the closed shell: /logs reveals the bottom panel and the view returns with it
    dock.toggleBottom();
    assert.equal(findEdgePane(dock.tree.value, "bottom"), null, "the toggle closed the shell");
    dock.toggleBottom();
    const revived = findEdgePane(dock.tree.value, "bottom");
    assert.ok(revived, "the toggle revealed the shell again");
    assert.ok(findComponentTab(dock.tree.value, "observability"), "the Logs view comes back");

    // the singleton law: the live instance is FOCUSED, never duplicated
    assert.equal(countComponent(dock.tree.value, "observability"), 1);
    assert.equal(dock.openSingleton(revived!.id, "observability"), "focused");
    assert.equal(countComponent(dock.tree.value, "observability"), 1, "one Logs view, ever");
  });
});
