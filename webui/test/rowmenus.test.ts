// omega webui: the row right-click menus - sessions, agents, crons - and their empty-space
// menus.
//
// RULING: EXISTING VERBS ONLY. Each builder offers exactly the verbs the tree already
// carries, and a verb that cannot act on its row is ABSENT (never a dead row): Stop needs a
// live run, Sleep needs an awake agent, Run now/Stop run need the live-fire mark, Delete
// needs a home the delete route owns, and the locked default agent carries no delete at
// all. A row starts with its live verb or its edit door (Run now/Stop run then Edit on crons,
// Edit on agents); the list's empty space offers the surface's new door. The browser half is
// recipe 117.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import {
  sessionEmptyMenuItems,
  sessionMenuItems,
} from "../../harness/store/ui/sessionMenu.ts";
import {
  agentEmptyMenuItems,
  agentMenuItems,
} from "../../harness/agents/ui/agentMenu.ts";
import {
  cronEmptyMenuItems,
  cronMenuItems,
} from "../../harness/cron/ui/cronMenu.ts";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");
const read = (...p: string[]) => readFileSync(join(root, ...p), "utf8");

function ids(entries: readonly unknown[]): string[] {
  return entries.map((e) => (e as { id?: string }).id ?? "separator");
}

function calls() {
  const log: string[] = [];
  return {
    log,
    rename: () => log.push("rename"),
    branch: () => log.push("branch"),
    exportSession: () => log.push("export"),
    copyId: () => log.push("copy"),
    archive: () => log.push("archive"),
    remove: () => log.push("delete"),
    stop: () => log.push("stop"),
  };
}

describe("session rows: Rename, Branch, Export, Copy id, Archive, Delete, Stop", () => {
  it("offers the stable verbs on an idle row, and no New session or Stop", () => {
    const d = calls();
    const items = sessionMenuItems({ id: "s1", running: false, archived: false }, d);
    assert.deepEqual(ids(items), [
      "session:rename",
      "separator",
      "session:branch",
      "session:export",
      "session:copy-id",
      "separator",
      "session:archive",
      "session:delete",
    ]);
    for (const item of items) if ((item as { id?: string }).id) (item as { run: () => void }).run();
    assert.deepEqual(d.log, ["rename", "branch", "export", "copy", "archive", "delete"]);
  });

  it("reads Unarchive on an archived row - the verb follows the state", () => {
    const items = sessionMenuItems({ id: "s1", running: false, archived: true }, calls());
    const row = items.find((e) => (e as { id?: string }).id === "session:archive") as {
      label: string;
    };
    assert.equal(row.label, "Unarchive");
  });

  it("Copy id is client-side and not destructive", () => {
    const log: string[] = [];
    const items = sessionMenuItems(
      { id: "s_42", running: false },
      {
        rename: () => {},
        branch: () => {},
        exportSession: () => {},
        copyId: () => log.push("copy s_42"),
        archive: () => {},
        remove: () => {},
        stop: () => {},
      },
    );
    const row = items.find((e) => (e as { id?: string }).id === "session:copy-id") as {
      label: string;
      run: () => void;
      danger?: boolean;
    };
    assert.equal(row.label, "Copy id");
    assert.equal(row.danger, undefined, "a copy is not destructive");
    row.run();
    assert.deepEqual(log, ["copy s_42"], "the row is the row's own copy path");
  });

  it("Delete is destructive; Stop rides the live row only", () => {
    const idle = sessionMenuItems({ id: "s1", running: false }, calls());
    const del = idle.find((e) => (e as { id?: string }).id === "session:delete") as {
      danger?: boolean;
    };
    assert.equal(del.danger, true, "a delete wears the danger color");

    const d = calls();
    const items = sessionMenuItems({ id: "s1", running: true }, d);
    assert.deepEqual(ids(items).slice(-2), ["separator", "session:stop"]);
    const stop = items[items.length - 1] as { danger?: boolean; run: () => void };
    assert.equal(stop.danger, true, "a stop wears the danger color");
    stop.run();
    assert.deepEqual(d.log, ["stop"]);
  });

  it("the sidebar's empty space offers one row: New session", () => {
    const log: string[] = [];
    const items = sessionEmptyMenuItems({ newSession: () => log.push("new") });
    assert.deepEqual(ids(items), ["session:new"]);
    assert.deepEqual(
      items.map((e) => (e as { label?: string }).label),
      ["New session"],
    );
    for (const item of items) (item as { run?: () => void }).run?.();
    assert.deepEqual(log, ["new"]);
  });

  it("the new chats list's empty space offers New agent, New session, New ephemeral chat", () => {
    const log: string[] = [];
    const items = sessionEmptyMenuItems({
      newAgent: () => log.push("new-agent"),
      newSession: () => log.push("new"),
      ephemeral: () => log.push("ephemeral"),
    });
    assert.deepEqual(ids(items), ["session:new-agent", "session:new", "session:new-ephemeral"]);
    assert.deepEqual(
      items.map((e) => (e as { label?: string }).label),
      ["New agent", "New session", "New ephemeral chat"],
    );
    for (const item of items) (item as { run?: () => void }).run?.();
    assert.deepEqual(log, ["new-agent", "new", "ephemeral"]);
  });
});

describe("agent rows: Edit agent, Sleep, Delete", () => {
  it("offers Edit agent first, Sleep while awake, and Delete for a real agent", () => {
    const log: string[] = [];
    const items = agentMenuItems(
      { name: "scout", deletable: true, awake: true },
      {
        edit: () => log.push("edit"),
        stop: () => log.push("sleep"),
        remove: () => log.push("delete"),
      },
    );
    assert.deepEqual(ids(items), [
      "agent:edit",
      "separator",
      "agent:stop",
      "separator",
      "agent:delete",
    ]);
    assert.equal((items[0] as { label: string }).label, "Edit agent");
    for (const item of items) (item as { run?: () => void }).run?.();
    assert.deepEqual(log, ["edit", "sleep", "delete"]);
  });

  it("drops Sleep on a sleeping agent - the verb cannot act", () => {
    const items = agentMenuItems(
      { name: "scout", deletable: true, awake: false },
      { edit: () => {}, stop: () => {}, remove: () => {} },
    );
    assert.deepEqual(ids(items), ["agent:edit", "separator", "agent:delete"]);
  });

  it("never offers Delete on the locked default agent, and no New agent in the row", () => {
    const items = agentMenuItems(
      { name: "main", deletable: false },
      { edit: () => {}, stop: () => {}, remove: () => {} },
    );
    assert.deepEqual(ids(items), ["agent:edit"]);
  });

  it("the agents list's empty space offers one row: New agent", () => {
    const log: string[] = [];
    const items = agentEmptyMenuItems({ newAgent: () => log.push("new") });
    assert.deepEqual(ids(items), ["agent:new"]);
    assert.deepEqual(
      items.map((e) => (e as { label?: string }).label),
      ["New agent"],
    );
    for (const item of items) (item as { run?: () => void }).run?.();
    assert.deepEqual(log, ["new"]);
  });
});

describe("cron rows: Run now or Stop run, Edit scheduled job, Edit as yaml, Pause or Resume, Delete", () => {
  const deps = (log?: string[]) => ({
    editJob: () => log?.push("edit-job"),
    runNow: () => log?.push("run"),
    stopRun: () => log?.push("stop"),
    editYaml: () => log?.push("edit"),
    toggle: () => log?.push("toggle"),
    remove: () => log?.push("delete"),
  });

  it("offers Run now first on an idle job and Stop run first on a live one, then Edit scheduled job", () => {
    const idle = cronMenuItems({ name: "digest", enabled: true }, deps());
    assert.equal((idle[0] as { id?: string }).id, "cron:run-now");
    assert.equal((idle[0] as { label: string }).label, "Run now");
    assert.equal((idle[1] as { id?: string }).id, "cron:edit");
    assert.equal((idle[1] as { label: string }).label, "Edit scheduled job");
    const live = cronMenuItems({ name: "digest", enabled: true, running: true }, deps());
    assert.equal((live[0] as { id?: string }).id, "cron:stop-run");
    assert.equal((live[0] as { label: string }).label, "Stop run");
    assert.equal((live[0] as { danger?: boolean }).danger, true, "a stop wears the danger color");
    assert.equal((live[1] as { id?: string }).id, "cron:edit");
  });

  it("carries Edit as yaml on every row, live or idle, main or agent-owned", () => {
    for (const job of [
      { name: "digest", enabled: true },
      { name: "digest", enabled: true, running: true },
      { name: "wake", enabled: true, agent_owned: true },
    ]) {
      const row = cronMenuItems(job, deps()).find(
        (e) => (e as { id?: string }).id === "cron:edit-yaml",
      ) as { label: string } | undefined;
      assert.equal(row?.label, "Edit as yaml", `no Edit as yaml on ${JSON.stringify(job)}`);
    }
  });

  it("reads Pause on an enabled job and Resume on a paused one", () => {
    const enabled = cronMenuItems({ name: "digest", enabled: true }, deps());
    assert.equal((enabled[3] as { label: string }).label, "Pause");
    const paused = cronMenuItems({ name: "digest", enabled: false }, deps());
    assert.equal((paused[3] as { label: string }).label, "Resume");
  });

  it("wires the row's own edit, run, yaml, toggle and delete writers", () => {
    const log: string[] = [];
    const items = cronMenuItems({ name: "digest", enabled: true }, deps(log));
    assert.deepEqual(ids(items), [
      "cron:run-now",
      "cron:edit",
      "cron:edit-yaml",
      "cron:toggle",
      "separator",
      "cron:delete",
    ]);
    for (const item of items) (item as { run?: () => void }).run?.();
    assert.deepEqual(log, ["run", "edit-job", "edit", "toggle", "delete"]);
  });

  it("hides Delete on an agent-owned job - that file is not main's to delete", () => {
    const items = cronMenuItems(
      { name: "wake", enabled: true, agent_owned: true },
      deps(),
    );
    assert.deepEqual(ids(items), ["cron:run-now", "cron:edit", "cron:edit-yaml", "cron:toggle"]);
  });

  it("the cron list's empty space offers one row: New scheduled job", () => {
    const log: string[] = [];
    const items = cronEmptyMenuItems({ newJob: () => log.push("new") });
    assert.deepEqual(ids(items), ["cron:new"]);
    assert.deepEqual(
      items.map((e) => (e as { label?: string }).label),
      ["New scheduled job"],
    );
    for (const item of items) (item as { run?: () => void }).run?.();
    assert.deepEqual(log, ["new"]);
  });
});

describe("the wiring: each row surface registers into the ONE shared menu", () => {
  // the left bar's merged chats list owns the session rows and the agent rows (the old
  // chats list and the Agents tab are gone)
  const chatList = read("harness", "store", "ui", "AgentChatList.vue");
  const cron = read("harness", "cron", "ui", "CronJobs.vue");
  const list = read("webui", "app", "components", "RegistryList.vue");

  it("the chat row right-clicks into the session builder", () => {
    assert.match(chatList, /@contextmenu="onChatMenu\(\$event, c, group\.agent\.name\)"/);
    assert.match(chatList, /sessionMenuItems\(/);
    assert.match(chatList, /rename: \(\) => startRename\(c\)/, "Rename is the row's inline editor");
    assert.match(chatList, /archive: \(\) => toggleArchive\(c, agent\)/, "Archive is the row's own PATCH");
    assert.match(chatList, /remove: \(\) => emit\("remove", c\.id\)/, "Delete is the shell's confirm");
    assert.match(chatList, /copyId: \(\) => void copySessionId\(c\.id\)/, "Copy id rides the row's one copy path");
    assert.match(chatList, /stopSessionRun\(/);
  });

  it("the list's empty space right-clicks into the empty-space builder", () => {
    assert.match(chatList, /class="agentchat"[\s\S]{0,200}@contextmenu="onListMenu"/);
    assert.match(
      chatList,
      /sessionEmptyMenuItems\(\{\s*newAgent: \(\) => openAgentForm\(""\),\s*newSession: \(\) => emit\("new"\),\s*ephemeral: \(\) => emit\("ephemeral"\),\s*\}\)/,
      "the empty space offers New agent, New session, then New ephemeral chat",
    );
  });

  it("the agent row right-clicks into the agent builder", () => {
    assert.match(chatList, /@contextmenu="onAgentMenu\(\$event, group\.agent\)"/);
    assert.match(chatList, /agentMenuItems\(/);
    assert.match(chatList, /edit: \(\) => openAgentForm\(a\.name\)/, "Edit agent is the row's edit door");
    assert.match(chatList, /stop: \(\) => void sleepAgent\(a\.name\)/, "Sleep is the wake control");
    assert.match(list, /@contextmenu="onRowMenu\(\$event, r\)"/);
    assert.match(list, /props\.rowMenu\?\.\(r\)/);
  });

  it("the agent form pane carries no second list or menu (the roster half is gone)", () => {
    const panel = read("harness", "agents", "ui", "AgentsPanel.vue");
    assert.ok(!panel.includes("agentEmptyMenuItems"), "no empty-space menu in the form pane");
    assert.ok(!panel.includes("RegistryList"), "no roster list in the form pane");
  });

  it("the cron row right-clicks into the cron builder and shows the status dot", () => {
    assert.match(cron, /@contextmenu="onRowMenu\(\$event, j\)"/);
    assert.match(cron, /cronMenuItems\(/);
    assert.match(cron, /editJob: \(\) => openCronForm\(j\.name\)/, "Edit scheduled job is the row's pencil door");
    assert.match(
      cron,
      /runNow: \(\) => void applyRun\(j, triggerJob\)/,
      "Run now IS the settings section's instant trigger, never a second fire path",
    );
    assert.match(cron, /stopRun: \(\) => void applyRun\(j, \(job\) => stopCronRun\(cronKeyOf\(job\)\)\)/);
    assert.match(
      cron,
      /import \{ triggerJob, triggerLine \} from "\.\/settingsTrigger"/,
      "one fire path and one result voice: the settings section's own module",
    );
    assert.ok(!/runCronJobNow/.test(cron), "the row no longer reaches the run route itself");
    assert.match(
      cron,
      /editYaml: \(\) => openConfigDocument\("cron"\)/,
      "Edit as yaml opens the crons.yaml tab through the ONE config-document door",
    );
    assert.match(cron, /cron-dot-\$\{cronDotOf\(j\)\}/, "the row wears its last fire's dot");
  });

  it("the cron list's empty space right-clicks into the new-job builder", () => {
    assert.match(cron, /class="cron-body"[\s\S]{0,80}@contextmenu="onListMenu"/);
    assert.match(cron, /cronEmptyMenuItems\(\{ newJob: \(\) => openCronForm\(\) \}\)/);
  });

  it("the cron row prints the result line the settings section prints, one shape", () => {
    assert.match(cron, /\{\{ triggerLine\(j\) \}\}/, "the row prints the fire's outcome");
    assert.match(cron, /:class="`is-\$\{cronRowState\(j\)\}`"/, "and colors it by the same state");
  });

  it("a surface with no rows registered leaves the browser's menu alone", () => {
    assert.match(
      list,
      /const items = props\.rowMenu\?\.\(r\) \?\? \[\];[\s\S]*?if \(items\.length === 0\) return;/,
      "no rows = the native menu stays",
    );
  });
});
