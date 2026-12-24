// omega webui: the merged agents-and-chats list (card 1). Every agent is one row that
// opens to its chats; the main agent owns the chats that carry no agent.
//
// Pure half: the join (two stores on session id), the newest-first order, the last-use
// agent order and the five-then-"show more" page. Mounted half: the component renders the
// rows, opens a chat from every place, starts a new chat from the plus, and keeps the
// open chat's agent open after a reload.
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { createRenderer, defineComponent, h, nextTick, ssrContextKey } from "vue";
import vue from "@vitejs/plugin-vue";
import { createServer, type ViteDevServer } from "vite";

import {
  AGENTS_CHANGED_EVENT,
  AGENT_CHATS_PAGE,
  AGENT_FORM_OPEN_EVENT,
  CRON_CHAT_LABEL_PREFIX,
  SESSION_DESCRIPTION_EVENT,
  SESSION_TITLE_EVENT,
  agentChatRows,
  agentChatsHaveLess,
  agentChatsHaveMore,
  agentSessionDescription,
  agentSessionTitle,
  applySessionDescription,
  applySessionTitle,
  archivedAgentChats,
  DefaultAgentName,
  isCronChatLabel,
  mainAgentChatRows,
  newestAgentChats,
  orderAgentChatGroups,
  pinnedAgentChats,
  sessionDescriptionFromFrame,
  sessionTitleFromFrame,
  visibleAgentChats,
  type AgentChatGroup,
  type AgentChatRow,
  type OmegaAgent,
  type OmegaAgentSession,
  type PinnedAgentChat,
} from "../../harness/agents/ui/agentsRows.ts";
import { agentMenuItems } from "../../harness/agents/ui/agentMenu.ts";
import { sessionMenuItems } from "../../harness/store/ui/sessionMenu.ts";
import { SESSION_SEARCH_DEBOUNCE_MS } from "../app/composables/omega.ts";
import { waitingCronChats } from "../../harness/cron/ui/waiting.ts";
import { chatTabTitle } from "../app/composables/dockables.ts";

const root = fileURLToPath(new URL("..", import.meta.url));
const repoRoot = fileURLToPath(new URL("../..", import.meta.url));
const src = (p: string): string => readFileSync(`${root}${p}`, "utf8");
const listSrc = src("../harness/store/ui/AgentChatList.vue");
const sidebarSrc = src("../harness/store/ui/AppSidebar.vue");
const appSrc = src("app/app.vue");

const at = (iso: string) => `2026-12-19T${iso}:00Z`;

const scoutSessions: OmegaAgentSession[] = Array.from({ length: 13 }, (_, i) => {
  const n = i + 1;
  const hh = String(n).padStart(2, "0");
  return {
    id: `sc-${n}`,
    label: `scout ${n}`,
    updated_at: at(`${hh}:00`),
    created_at: at("00:00"),
  };
});

const mainSessions = [
  {
    id: "m-old",
    label: "main old",
    created_at: "2026-12-18T08:00:00Z",
    updated_at: "2026-12-18T10:00:00Z",
    message_count: 2,
    pinned: false,
    archived: false,
  },
  {
    id: "m-new",
    label: "main new",
    created_at: "2026-12-18T08:00:00Z",
    updated_at: "2026-12-18T11:00:00Z",
    message_count: 4,
    pinned: true,
    archived: false,
  },
];

const AGENTS: OmegaAgent[] = [
  {
    name: "default",
    dir: "/home/x/.omega",
    description: "main home",
    session_count: 2,
    skill_count: 0,
    memory_size: 0,
  },
  {
    name: "scout",
    dir: "/home/x/.omega/agents/scout",
    description: "patrols",
    session_count: 13,
    skill_count: 0,
    memory_size: 0,
  },
  {
    name: "idle",
    dir: "/home/x/.omega/agents/idle",
    description: "rests",
    session_count: 0,
    skill_count: 0,
    memory_size: 0,
  },
];

// the pure half ------------------------------------------------------

describe("the merged list, pure: join, order, page", () => {
  it("joins a named agent's rows with the main store rows on session id", () => {
    const rows = agentChatRows(
      [{ id: "own-1", created_at: at("01:00"), label: "own" }],
      [{ id: "own-1", pinned: true, archived: true, running: true, label: "main label" }],
    );
    assert.deepEqual(rows, [
      {
        id: "own-1",
        label: "own",
        created_at: at("01:00"),
        updated_at: undefined,
        message_count: undefined,
        pinned: true,
        archived: true,
        running: true,
      },
    ]);
  });

  it("orders chats newest first, updated_at winning and created_at standing in", () => {
    const rows = newestAgentChats([
      { id: "a", updated_at: at("01:00"), pinned: false, archived: false, running: false },
      { id: "b", created_at: at("05:00"), pinned: false, archived: false, running: false },
      { id: "c", updated_at: at("03:00"), created_at: at("09:00"), pinned: false, archived: false, running: false },
      { id: "d", pinned: false, archived: false, running: false },
    ]);
    assert.deepEqual(rows.map((r) => r.id), ["b", "c", "a", "d"]);
  });

  it("main agent owns the rows with no agent, pinned and archived intact", () => {
    const rows = mainAgentChatRows(mainSessions);
    assert.deepEqual(rows.map((r) => r.id), ["m-new", "m-old"]);
    assert.equal(rows[0]!.pinned, true);
  });

  it("agents with chats come first by last use, idle agents follow in roster order", () => {
    const g = (name: string, chats: AgentChatRow[]): AgentChatGroup => ({
      agent: { name, dir: "/x", session_count: chats.length, skill_count: 0, memory_size: 0 },
      chats,
    });
    const row = (id: string, updated_at?: string): AgentChatRow => ({
      id,
      updated_at,
      pinned: false,
      archived: false,
      running: false,
    });
    const groups = orderAgentChatGroups([
      g("main", [row("m", "2026-12-18T11:00:00Z")]),
      g("idle-a", []),
      g("scout", [row("s1", "2026-12-18T12:00:00Z")]),
      g("idle-b", []),
      g("busy", [row("b1", "2026-12-18T09:00:00Z")]),
    ]);
    assert.deepEqual(groups.map((x) => x.agent.name), [
      "scout",
      "main",
      "busy",
      "idle-a",
      "idle-b",
    ]);
  });

  it("13 chats walk five at a time: Show 5 more to 10 then 13, Show 5 less back to 10 then 5", () => {
    const chats = mainAgentChatRows(
      Array.from({ length: 13 }, (_, i) => ({
        id: `c-${i}`,
        created_at: at("00:00"),
        updated_at: at(`${String(i).padStart(2, "0")}:00`),
      })),
    );
    assert.equal(AGENT_CHATS_PAGE, 5);
    assert.equal(visibleAgentChats(chats, 1).length, 5);
    assert.equal(agentChatsHaveMore(chats, 1), true);
    assert.equal(agentChatsHaveLess(chats, 1), false, "five shown: no Show 5 less line");
    assert.equal(visibleAgentChats(chats, 2).length, 10);
    assert.equal(agentChatsHaveMore(chats, 2), true);
    assert.equal(agentChatsHaveLess(chats, 2), true);
    assert.equal(visibleAgentChats(chats, 3).length, 13, "clamped to the list, not 15");
    assert.equal(agentChatsHaveMore(chats, 3), false, "all shown: Show 5 more goes away");
    assert.equal(agentChatsHaveLess(chats, 3), true);
    assert.equal(visibleAgentChats(chats, 2).length, 10, "Show 5 less gives ten back");
    assert.equal(visibleAgentChats(chats, 1).length, 5);
    assert.equal(agentChatsHaveLess(chats, 1), false, "back at five: Show 5 less goes away");
    const five = chats.slice(0, 5);
    assert.equal(visibleAgentChats(five, 1).length, 5);
    assert.equal(agentChatsHaveMore(five, 1), false);
    assert.equal(agentChatsHaveLess(five, 1), false, "five or fewer: no line at all");
  });

  it("a title frame feeds the row and the tab at once, no new load (SPEC 5)", () => {
    const rows = mainAgentChatRows([{ id: "m-un", created_at: at("00:00") }]);
    assert.equal(agentSessionTitle(rows[0]!), "New chat", "an untitled chat is New chat, never a cut id");
    const frame = sessionTitleFromFrame("m-un", { session_id: "m-un", title: "deploy notes" });
    assert.deepEqual(frame, { id: "m-un", title: "deploy notes" });
    assert.equal(sessionTitleFromFrame("m-un", { session_id: "m-un", title: "  " }), null, "an empty title is no frame");
    assert.equal(sessionTitleFromFrame("m-un", null), null, "a malformed payload is no frame");
    const next = applySessionTitle(rows, frame!.id, frame!.title);
    assert.equal(agentSessionTitle(next[0]!), "deploy notes", "the row takes the arrived title");
    assert.equal(chatTabTitle(undefined, frame!.title), "deploy notes", "the tab takes the arrived title");
    assert.equal(chatTabTitle(undefined), "New chat", "an untitled chat tab is New chat, never an id prefix");
    // provisional then final: the last frame wins
    const final = sessionTitleFromFrame("m-un", { session_id: "m-un", title: "final title" });
    const again = applySessionTitle(next, final!.id, final!.title);
    assert.equal(agentSessionTitle(again[0]!), "final title");
    assert.equal(chatTabTitle(undefined, final!.title), "final title");
  });

  it("a title frame updates a secondary agent's own rows the same way", () => {
    const own: OmegaAgentSession[] = [{ id: "sc-1", updated_at: at("01:00") }];
    const rows = agentChatRows(own, []);
    assert.equal(agentSessionTitle(rows[0]!), "New chat");
    const frame = sessionTitleFromFrame("sc-1", { session_id: "sc-1", title: "scout title" });
    const next = applySessionTitle(rows, frame!.id, frame!.title);
    assert.equal(agentSessionTitle(next[0]!), "scout title");
  });

  it("pinned chats gather from every agent newest first, each row naming its agent", () => {
    const g = (name: string, chats: AgentChatRow[]): AgentChatGroup => ({
      agent: { name, dir: "/x", session_count: chats.length, skill_count: 0, memory_size: 0 },
      chats,
    });
    const row = (id: string, updated_at: string, pinned: boolean): AgentChatRow => ({
      id,
      updated_at,
      pinned,
      archived: false,
      running: false,
    });
    const rows = pinnedAgentChats([
      g("main", [row("m-pin", "2026-12-18T11:00:00Z", true), row("m-plain", "2026-12-18T09:00:00Z", false)]),
      g("scout", [row("s-pin-new", "2026-12-18T12:00:00Z", true), row("s-pin-old", "2026-12-18T10:00:00Z", true)]),
    ]);
    assert.deepEqual(
      rows.map((r) => [r.id, r.agent]),
      [
        ["s-pin-new", "scout"],
        ["m-pin", "main"],
        ["s-pin-old", "scout"],
      ],
    );
  });

  it("archived chats gather from every agent; an archived pinned chat stands in Archived only", () => {
    const g = (name: string, chats: AgentChatRow[]): AgentChatGroup => ({
      agent: { name, dir: "/x", session_count: chats.length, skill_count: 0, memory_size: 0 },
      chats,
    });
    const row = (id: string, updated_at: string, flags: { pinned?: boolean; archived?: boolean }): AgentChatRow => ({
      id,
      updated_at,
      pinned: !!flags.pinned,
      archived: !!flags.archived,
      running: false,
    });
    const groups = [
      g("main", [
        row("m-arch", "2026-12-18T11:00:00Z", { archived: true }),
        row("m-both", "2026-12-18T12:00:00Z", { pinned: true, archived: true }),
        row("m-live", "2026-12-18T09:00:00Z", { pinned: true }),
      ]),
      g("scout", [row("s-arch", "2026-12-18T13:00:00Z", { archived: true })]),
    ];
    assert.deepEqual(
      archivedAgentChats(groups).map((r) => [r.id, r.agent]),
      [
        ["s-arch", "scout"],
        ["m-both", "main"],
        ["m-arch", "main"],
      ],
    );
    assert.deepEqual(
      pinnedAgentChats(groups).map((r) => r.id),
      ["m-live"],
      "an archived pinned chat is not in Pinned",
    );
  });
});

// the wiring pins ----------------------------------------------------

describe("the merged list wiring", () => {
  it("AppSidebar mounts AgentChatList as its only list - the switch is gone", () => {
    assert.match(sidebarSrc, /import AgentChatList from "\.\/AgentChatList\.vue"/);
    assert.doesNotMatch(sidebarSrc, /AGENT_CHAT_LIST_KEY/, "the stored switch key is gone");
    assert.doesNotMatch(sidebarSrc, /get\("agentchat"\)/, "no query flag brings the old list back");
    assert.match(sidebarSrc, /<AgentChatList/, "the merged list renders");
    assert.doesNotMatch(sidebarSrc, /<template v-else>/, "no old chats list branch survives");
    assert.match(sidebarSrc, /@open="forward\.open"/);
    assert.match(sidebarSrc, /@new="forward\.new"/);
    assert.match(sidebarSrc, /@ephemeral="forward\.ephemeral"/);
    assert.match(sidebarSrc, /@pin="forward\.pin"/);
    assert.match(sidebarSrc, /@archive="forward\.archive"/);
    assert.match(sidebarSrc, /@remove="forward\.remove"/);
  });

  it("a chat description rides the session row, the description frame and its window event (SPEC 1/4)", () => {
    assert.equal(agentSessionDescription({ description: "  what it is about  " }), "what it is about");
    assert.equal(agentSessionDescription({}), "", "a chat with no description reads empty");
    const rows = mainAgentChatRows([
      { id: "m-d", created_at: at("00:00"), description: "what the chat is about and what came out of it" },
    ]);
    assert.equal(rows[0]!.description, "what the chat is about and what came out of it", "the main row carries it");
    const joined = agentChatRows(
      [{ id: "own-d", created_at: at("00:00"), description: "own chat summary" }],
      [{ id: "known-d", created_at: at("00:00"), description: "known chat summary" }],
    );
    assert.equal(joined.find((r) => r.id === "own-d")!.description, "own chat summary");
    const frame = sessionDescriptionFromFrame("m-d", {
      session_id: "m-d",
      description: "what it is about",
    });
    assert.deepEqual(frame, { id: "m-d", description: "what it is about" });
    assert.equal(sessionDescriptionFromFrame("m-d", { session_id: "m-d", description: "  " }), null, "empty description is no frame");
    assert.equal(sessionDescriptionFromFrame("m-d", null), null, "malformed payload is no frame");
    const next = applySessionDescription(rows, frame!.id, frame!.description);
    assert.equal(next[0]!.description, "what it is about", "the matching row takes the arrived description");
    assert.equal(SESSION_DESCRIPTION_EVENT, "omega:session-description");
    const sockets = readFileSync(join(repoRoot, "agent", "api", "sockets.go"), "utf8");
    const m = sockets.match(/sessionDescriptionEvent\s*=\s*"([a-z_]+)"/);
    assert.ok(m, "agent/api declares the description event name");
    assert.equal(m![1], "session_description");
    assert.ok(
      sockets.includes("PublishEvent(TopicChat, sessionID, sessionDescriptionEvent"),
      "one frame on the existing chat topic",
    );
  });

  it("the shell and the list wire the description to the kit tooltip on the tab and the row", () => {
    assert.match(appSrc, /const SESSION_DESCRIPTION_EVENT_NAME = "session_description";/);
    assert.match(appSrc, /if \(event === SESSION_DESCRIPTION_EVENT_NAME\)/, "the chat listener branches on it");
    assert.match(appSrc, /provide\(DOCK_TAB_DESCRIPTION_KEY, \(tab\) => \{/, "the app provides the description resolver");
    assert.match(appSrc, /return chatTabDescription\(s\?\.description, pushedDescriptions\.value\[tab\.sessionRef\]\);/);
    assert.match(appSrc, /window\.dispatchEvent\(new CustomEvent\(SESSION_DESCRIPTION_EVENT, \{ detail: frame \}\)\);/);
    assert.match(listSrc, /window\.addEventListener\(SESSION_DESCRIPTION_EVENT, onSessionDescription\)/, "the list hears the push");
    assert.match(listSrc, /window\.removeEventListener\(SESSION_DESCRIPTION_EVENT, onSessionDescription\)/, "and unsubscribes on unmount");
    assert.match(listSrc, /agentChats\[name\] = applySessionDescription\(agentChats\[name\], id, description\)/);
    assert.match(listSrc, /import Tooltip from "~\/components\/ui\/Tooltip\.vue"/, "the row description rides the kit tooltip");
    assert.match(listSrc, /<Tooltip\s+:text="chatDescription\(c\)"\s+:disabled="!chatDescription\(c\)">/, "the row's tooltip text is its description");
    assert.doesNotMatch(listSrc, /agentchat-chat-hover|hoverDesc|showHover|role="tooltip"/, "the private hover bubble is gone");
    assert.doesNotMatch(listSrc, /:title="c\.id"/, "the raw chat id tooltip is gone");

    const pane = src("../webui/app/components/DockPane.vue");
    assert.doesNotMatch(pane, /dock-tab-description/, "the description line left the open chat");
    assert.match(pane, /const tabDescriptionFor = inject\(DOCK_TAB_DESCRIPTION_KEY, null\);/, "the pane still resolves the description");
    assert.match(pane, /function tabDescription\(tab: DockTab\): string \{[\s\S]{0,120}return tabDescriptionFor\?\.\(tab\) \?\? "";/, "per-tab description resolver");
    assert.match(pane, /description: tabDescription\(t\),/, "the strip entry carries the description");
    const strip = src("../webui/app/components/ui/TabStrip.vue");
    assert.match(strip, /import Tooltip from "\.\/Tooltip\.vue"/, "the tab strip uses the kit tooltip");
    assert.match(strip, /<Tooltip\s+:text="tab\.description \|\| ''"\s+side="bottom">/, "the tooltip sits under the chat name");
    assert.match(strip, /class="dock-tab-title-text">\{\{ tab\.title \}\}/);
  });

  it("app.vue keeps its two AppSidebar mounts - the list lives in the sidebar", () => {
    const mounts = appSrc.match(/<AppSidebar/g) ?? [];
    assert.equal(mounts.length, 2, "desktop + mobile drawer mounts unchanged");
    assert.doesNotMatch(appSrc, /AgentChatList/, "no second mount path");
  });

  it("the list uses the shared menu builders and the existing doors", () => {
    assert.match(listSrc, /import \{ agentMenuItems \} from "\.\.\/\.\.\/agents\/ui\/agentMenu"/);
    assert.match(listSrc, /import \{ sessionEmptyMenuItems, sessionMenuItems \} from "\.\/sessionMenu"/);
    assert.match(listSrc, /openContextMenu\(/, "both row menus ride the one shared surface");
    assert.match(listSrc, /@contextmenu="onAgentMenu\(\$event, group\.agent\)"/);
    assert.match(listSrc, /@contextmenu="onListMenu"/);
    assert.match(listSrc, /new CustomEvent\(AGENT_FORM_OPEN_EVENT, \{ detail: \{ name \} \}\)/);
    assert.match(listSrc, /`\/agents\/\$\{encodeURIComponent\(name\)\}\/sessions`/, "named plus posts a bound chat");
    assert.match(listSrc, /method: "POST"/);
    assert.match(listSrc, /emit\("new"\)/, "the main agent's plus is the sidebar's new intent");
    assert.match(listSrc, /newAgent: \(\) => openAgentForm\(""\)/, "New agent opens the agents create form");
    assert.match(listSrc, /Show 5 more/);
    assert.match(listSrc, /Show 5 less/);
    assert.match(listSrc, /v-if="hasLessChats\(group\)"/, "the less line is gated on more than one page shown");
    assert.match(listSrc, /visibleAgentChats\(group\.chats/);
    assert.match(listSrc, /<span class="agentchat-name">\{\{ group\.agent\.name \}\}<\/span>/, "the agent name is plain text");
    assert.match(listSrc, /class="agentchat-pinned"/, "the Pinned group stands in the list");
    assert.match(listSrc, /v-if="pinnedChats\.length > 0"/, "the Pinned group renders only with pinned chats");
    assert.match(listSrc, /class="agentchat-chat-agent">\{\{ c\.agent \}\}/, "a pinned row names its agent");
    assert.match(listSrc, /@click="openAgentChat\(group\.agent\.name\)"/, "a click on the agent row opens the newest chat");
    assert.match(listSrc, /\{\{ agentDescriptionText\(group\.agent\) \}\}/, "the closed row shows the description");
    assert.match(listSrc, /@click="openChat\(c\.id\)"/, "a chat row opens its chat");
    assert.match(listSrc, /@click\.stop="togglePin\(c, group\.agent\.name\)"/, "pin stays on the chat row");
    assert.match(listSrc, /@click\.stop="toggleArchive\(c, group\.agent\.name\)"/, "archive stays on the chat row");
    assert.match(listSrc, /@click\.stop="newChat\(group\.agent\.name\)"/, "the agent row carries the plus");
    assert.match(listSrc, /@click\.stop="toggleAgent\(group\.agent\.name\)"/, "only the arrow opens and closes the agent's chats");
  });

  it("the menus offered are the existing builders unchanged", () => {
    const agent = agentMenuItems(
      { name: "scout", deletable: true, awake: true },
      { edit: () => {}, stop: () => {}, remove: () => {} },
    ).map((e) => (e as { id?: string }).id ?? "separator");
    assert.deepEqual(agent, ["agent:edit", "separator", "agent:stop", "separator", "agent:delete"]);
    const chat = sessionMenuItems(
      { id: "s1", running: false, archived: false },
      {
        rename: () => {},
        branch: () => {},
        exportSession: () => {},
        copyId: () => {},
        archive: () => {},
        remove: () => {},
        stop: () => {},
      },
    ).map((e) => (e as { id?: string }).id ?? "separator");
    assert.deepEqual(chat, [
      "session:rename",
      "separator",
      "session:branch",
      "session:export",
      "session:copy-id",
      "separator",
      "session:archive",
      "session:delete",
    ]);
  });

  it("the shell and the list follow the session_title chat frame - no poll, no new topic", () => {
    assert.equal(SESSION_TITLE_EVENT, "omega:session-title");
    assert.ok(
      appSrc.includes('const SESSION_TITLE_EVENT_NAME = "session_title"'),
      "app.vue names the chat frame",
    );
    assert.match(appSrc, /if \(event === SESSION_TITLE_EVENT_NAME\)/, "the chat listener branches on it");
    assert.match(
      appSrc,
      /return chatTabTitle\(s\?\.label, pushedTitles\.value\[tab\.sessionRef\]\)/,
      "the open tab takes the pushed title",
    );
    assert.match(listSrc, /window\.addEventListener\(SESSION_TITLE_EVENT, onSessionTitle\)/, "the list hears the push");
    assert.match(
      listSrc,
      /agentChats\[name\] = applySessionTitle\(agentChats\[name\], id, title\)/,
      "an agent home's rows update in place",
    );
    // cross-language name agreement: the Go constant is the same event name
    const sockets = readFileSync(join(repoRoot, "agent", "api", "sockets.go"), "utf8");
    const m = sockets.match(/sessionTitleEvent\s*=\s*"([a-z_]+)"/);
    assert.ok(m, "agent/api declares the title event name");
    assert.equal(m![1], "session_title");
    assert.ok(
      sockets.includes("PublishEvent(TopicChat, sessionID, sessionTitleEvent"),
      "one frame on the existing chat topic",
    );
    assert.ok(!/TopicTitle|TopicSession\b/.test(sockets), "no new socket topic");
    // the list does not fetch in a loop for the title
    const handler = listSrc.slice(listSrc.indexOf("function onSessionTitle"), listSrc.indexOf("onMounted("));
    assert.ok(!handler.includes("load("), "the frame updates in place, never refetches");
    assert.ok(!handler.includes("fetch("), "the frame updates in place, never refetches");
    assert.match(
      appSrc,
      /pushed\[s\.id\] !== undefined \? \{ \.\.\.s, label: pushed\[s\.id\] \} : s/,
      "a refetch keeps the pushed title over the store's older label",
    );
    assert.match(listSrc, /renameDraft\.value = c\.label \|\| "";/, "the rename field never prefills an id");
  });
});

// the mounted half ---------------------------------------------------

interface HostNode {
  type: string;
  props: Record<string, unknown>;
  children: HostNode[];
  text: string;
  parent: HostNode | null;
}

function hostNode(type: string): HostNode {
  const node: HostNode = { type, props: {}, children: [], text: "", parent: null };
  // the foundation's tooltip binds to the trigger element; the minimal DOM methods it reads
  Object.assign(node, {
    getAttribute: () => null,
    setAttribute: () => {},
    hasAttribute: () => false,
    addEventListener: () => {},
    removeEventListener: () => {},
    contains: () => false,
    matches: () => false,
    closest: () => null,
    querySelector: () => null,
  });
  return node;
}

function findAll(node: HostNode, pred: (n: HostNode) => boolean): HostNode[] {
  const hit = pred(node) ? [node] : [];
  for (const c of node.children) hit.push(...findAll(c, pred));
  return hit;
}

function classList(node: HostNode): string[] {
  return typeof node.props.class === "string" ? node.props.class.split(/\s+/) : [];
}

function domText(node: HostNode): string {
  return [node.text, ...node.children.map(domText)].join("");
}

const renderer = createRenderer<HostNode, HostNode>({
  createElement: (type) => hostNode(type),
  createText: (text) => ({ ...hostNode("#text"), text }),
  createComment: (text) => ({ ...hostNode("#comment"), text }),
  setText: (node, text) => {
    node.text = text;
  },
  setElementText: (node, text) => {
    node.children = [];
    node.text = text;
  },
  insert: (child, parent, anchor) => {
    child.parent = parent;
    const at = anchor ? parent.children.indexOf(anchor) : -1;
    if (at < 0) parent.children.push(child);
    else parent.children.splice(at, 0, child);
  },
  remove: (child) => {
    const at = child.parent ? child.parent.children.indexOf(child) : -1;
    if (at >= 0) child.parent!.children.splice(at, 1);
  },
  parentNode: (node) => node.parent,
  nextSibling: (node) => {
    const at = node.parent ? node.parent.children.indexOf(node) : -1;
    return at >= 0 ? (node.parent!.children[at + 1] ?? null) : null;
  },
  patchProp: (node, key, _previous, next) => {
    node.props[key] = next;
  },
});

const ROW = "/@fs/" + repoRoot.replace(/\/$/, "") + "/harness/store/ui/AgentChatList.vue";

interface Call {
  url: string;
  method: string;
  body: string;
}

let server: ViteDevServer | null = null;

// Vite's default cacheDir is the shared node_modules/.vite, so parallel test
// files (and a live dev server on the same install) rewrite one dependency
// cache at once and a boot can wait on the optimizer forever. Each run gets a
// private dir, and the boot awaits are bounded so a wedge fails the test.
const BOOT_TIMEOUT_MS = 30_000;

function bounded<T>(what: string, run: Promise<T>): Promise<T> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const limit = new Promise<never>((_, reject) => {
    timer = setTimeout(
      () => reject(new Error(`${what} did not finish within ${BOOT_TIMEOUT_MS} ms`)),
      BOOT_TIMEOUT_MS,
    );
  });
  return Promise.race([run, limit]).finally(() => {
    clearTimeout(timer);
    run.catch(() => undefined);
  });
}

const viteCacheDir = mkdtempSync(join(tmpdir(), "omega-agentchatlist-vite-"));

// The mounted pass renders with the client renderer, so every SFC compiles for the
// client (the SSR transform emits only ssrRender and a mounted tree stays empty).
const vueBase = vue() as {
  name: string;
  transform: { handler: (code: string, id: string, opts: unknown) => unknown };
};
const vueOrig = vueBase.transform.handler;
vueBase.transform = {
  ...vueBase.transform,
  handler(code: string, id: string, opts: unknown) {
    const next = id.endsWith(".vue") ? { ...(opts as object), ssr: false } : opts;
    return vueOrig.call(this, code, id, next);
  },
};

let savedFetch: typeof globalThis.fetch;
let calls: Call[] = [];
let dispatched: { type: string; detail: unknown }[] = [];

// the component loads contextMenu through the vite module graph; read the SAME instance
// (a second node-side import would be a different ref and always read empty)
interface MenuStore {
  contextMenuEntries: { value: readonly { id?: string; run?: () => void }[] };
  closeContextMenu: () => void;
}
let menu: MenuStore;

interface RowState {
  loaded: boolean;
  loading: boolean;
  loadError: string;
  notice: string;
  groups: AgentChatGroup[];
  pinnedChats: PinnedAgentChat[];
  pinnedOpen: boolean;
  pinnedShown: boolean;
  togglePinned: () => void;
  archivedChats: PinnedAgentChat[];
  archivedShown: boolean;
  toggleArchived: () => void;
  otherAgents: OmegaAgent[];
  newMenuItems: () => { id?: string; label?: string; run?: () => void }[];
  openNewMenu: (ev?: MouseEvent) => void;
  pickNew: (name: string) => void;
  pickEphemeral: () => void;
  activeAgent: string;
  opened: string[];
  query: string;
  hitIds: string[] | null;
  isOpen: (name: string) => boolean;
  chatsShown: (name: string) => boolean;
  toggleAgent: (name: string) => void;
  showMore: (name: string) => void;
  showLess: (name: string) => void;
  visibleChats: (group: AgentChatGroup) => AgentChatRow[];
  hasMoreChats: (group: AgentChatGroup) => boolean;
  hasLessChats: (group: AgentChatGroup) => boolean;
  openChat: (id: string) => void;
  openAgentChat: (name: string) => void;
  onAgentRowKey: (e: KeyboardEvent, name: string) => void;
  newChat: (name: string) => Promise<void>;
  togglePin: (c: AgentChatRow, agent: string) => Promise<void>;
  toggleArchive: (c: AgentChatRow, agent: string) => Promise<void>;
  rowMsg: Record<string, string>;
  rowStatusClass: (c: AgentChatRow) => string;
  chatDescription: (c: AgentChatRow) => string;
  rowMenuFor: (a: OmegaAgent) => unknown[];
  onAgentMenu: (e: MouseEvent, a: OmegaAgent) => void;
  onChatMenu: (e: MouseEvent, c: AgentChatRow, agent: string) => void;
  onListMenu: (e: MouseEvent) => void;
  load: (quiet?: boolean) => Promise<void>;
  agentChats: Record<string, OmegaAgentSession[]>;
  roster: { name: string }[];
}

function json(payload: unknown, status = 200): Response {
  return new Response(JSON.stringify(payload), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

before(async () => {
  server = await bounded(
    "vite dev server boot",
    createServer({
      root: root.replace(/\/$/, ""),
      configFile: false,
      logLevel: "silent",
      plugins: [vueBase],
      cacheDir: viteCacheDir,
      optimizeDeps: { noDiscovery: true },
      server: { middlewareMode: true, hmr: false, fs: { allow: [repoRoot] } },
      appType: "custom",
      resolve: { alias: { "~": root.replace(/\/$/, "") + "/app" } },
    }),
  );
  menu = (await bounded(
    "vite ssrLoadModule of the context menu",
    server.ssrLoadModule("/app/composables/contextMenu.ts"),
  )) as MenuStore;
});

after(async () => {
  await server?.close();
  rmSync(viteCacheDir, { recursive: true, force: true });
});

function stubBrowser(): () => void {
  const g = globalThis as unknown as { window?: unknown; document?: unknown };
  const savedWindow = g.window;
  const savedDocument = g.document;
  g.window = {
    addEventListener: () => {},
    removeEventListener: () => {},
    innerHeight: 1000,
    dispatchEvent: (event: Event) => {
      dispatched.push({ type: event.type, detail: (event as CustomEvent).detail });
      return true;
    },
  };
  g.document = {
    addEventListener: () => {},
    removeEventListener: () => {},
    activeElement: null,
  };
  return () => {
    g.window = savedWindow;
    g.document = savedDocument;
  };
}

interface Emitted {
  name: string;
  args: unknown[];
}

async function mountList(props: {
  sessions?: {
    id: string;
    label?: string;
    description?: string;
    created_at: string;
    updated_at: string;
    message_count?: number;
    unread?: boolean;
    running?: boolean;
    pinned?: boolean;
    archived?: boolean;
  }[];
  agentRows?: Record<string, OmegaAgentSession[]>;
  activeId?: string | null;
  streamingIds?: ReadonlySet<string>;
  storeOff?: boolean;
  searchHits?: string[];
  fail?: (url: string, method: string) => boolean;
}): Promise<{
  state: RowState;
  root: HostNode;
  emitted: Emitted[];
  unmount: () => void;
}> {
  const Tab = (
    await bounded("vite ssrLoadModule of the agent chat list", server!.ssrLoadModule(ROW))
  ).default;
  savedFetch = globalThis.fetch;
  calls = [];
  dispatched = [];
  const emitted: Emitted[] = [];
  globalThis.fetch = (async (input: string | URL, init?: RequestInit) => {
    const url = String(input);
    const method = init?.method ?? "GET";
    calls.push({ url, method, body: typeof init?.body === "string" ? init.body : "" });
    if (props.fail?.(url, method)) return json({ error: "refused" }, 500);
    if (url.startsWith("/sessions/search")) {
      const q = new URL(url, "http://x").searchParams.get("q") ?? "";
      return json(q ? (props.searchHits ?? []).map((id) => ({ id })) : []);
    }
    if (url === "/agents") return json(AGENTS);
    if (url === "/agents/roster")
      return json([{ name: "scout", dir: "/x", skill_count: 0, memory_size: 0, unread: true }]);
    if (url === "/agents/scout/sessions" && method === "GET")
      return json(props.agentRows?.scout ?? scoutSessions);
    if (url === "/agents/idle/sessions" && method === "GET") return json(props.agentRows?.idle ?? []);
    if (url === "/agents/scout/sessions" && method === "POST")
      return json({ id: "new-scout-chat", agent: "scout" }, 201);
    if (url === "/agents/idle/sessions" && method === "POST")
      return json({ id: "new-idle-chat", agent: "idle" }, 201);
    if (url === "/agents/scout/sleep") return json({});
    return json({});
  }) as typeof globalThis.fetch;
  const restoreBrowser = stubBrowser();
  const listeners: Record<string, (payload: unknown[]) => void> = {
    onOpen: (...a) => emitted.push({ name: "open", args: a }),
    onNew: (...a) => emitted.push({ name: "new", args: a }),
    onEphemeral: (...a) => emitted.push({ name: "ephemeral", args: a }),
    onPin: (...a) => emitted.push({ name: "pin", args: a }),
    onArchive: (...a) => emitted.push({ name: "archive", args: a }),
    onBranch: (...a) => emitted.push({ name: "branch", args: a }),
    onRename: (...a) => emitted.push({ name: "rename", args: a }),
    onRemove: (...a) => emitted.push({ name: "remove", args: a }),
  };
  const parent = defineComponent({
    setup: () =>
      () =>
        h(Tab, {
          sessions: props.sessions ?? mainSessions,
          activeId: props.activeId ?? null,
          streamingIds: props.streamingIds ?? new Set<string>(),
          open: false,
          draftFocused: false,
          storeOff: props.storeOff ?? false,
          ...listeners,
        }),
  });
  const application = renderer.createApp(parent);
  application.provide(ssrContextKey, { modules: new Set<string>() });
  application.config.warnHandler = () => {};
  application.config.errorHandler = () => {};
  const rootNode = hostNode("#test");
  application.mount(rootNode);
  const state = (
    application._instance as unknown as {
      subTree: { component: { setupState: RowState } };
    }
  ).subTree.component.setupState;
  const start = Date.now();
  while (!state.loaded && Date.now() - start < 1000) {
    await new Promise((r) => setTimeout(r, 5));
    await nextTick();
  }
  await nextTick();
  await nextTick();
  return {
    state,
    root: rootNode,
    emitted,
    unmount: () => {
      application.unmount();
      globalThis.fetch = savedFetch;
      restoreBrowser();
    },
  };
}

function fakeEvent(): MouseEvent {
  return {
    clientX: 12,
    clientY: 12,
    preventDefault: () => {},
    stopPropagation: () => {},
  } as unknown as MouseEvent;
}

function fakeListTarget(insideRow: boolean): MouseEvent {
  const listEl = {};
  const target = {
    closest: (sel: string) => {
      if (sel === ".agentchat-list") return listEl;
      if (sel.includes(".agentchat-agent")) return insideRow ? {} : null;
      return null;
    },
  };
  return {
    target,
    clientX: 12,
    clientY: 12,
    preventDefault: () => {},
    stopPropagation: () => {},
  } as unknown as MouseEvent;
}

describe("the merged list, mounted", () => {
  it("an open chat's agent is open on load and after a reload; the others start closed", async () => {
    const first = await mountList({ activeId: "sc-2" });
    assert.deepEqual(
      first.state.groups.map((g) => g.agent.name),
      ["scout", "default", "idle"],
      "agents with chats first by last use, idle last",
    );
    assert.equal(first.state.isOpen("scout"), true, "the open chat's agent is open");
    assert.equal(first.state.isOpen("default"), false, "the other agents are closed");
    assert.equal(first.state.isOpen("idle"), false);
    assert.equal(first.state.activeAgent, "scout");
    assert.equal(
      first.state.groups.find((g) => g.agent.name === "scout")!.chats.length,
      13,
      "the open agent carries its chats",
    );
    first.unmount();

    const reloaded = await mountList({ activeId: "sc-2" });
    assert.equal(reloaded.state.isOpen("scout"), true, "after a reload the agent is still open");
    reloaded.unmount();
  });

  it("a chat without an agent sits under the main agent, and a pinned main chat stands in Pinned", async () => {
    const m = await mountList({ activeId: "m-new" });
    const main = m.state.groups.find((g) => g.agent.name === "default")!;
    assert.deepEqual(
      main.chats.map((c) => c.id),
      ["m-old"],
      "the unpinned GET /sessions row sits under main, newest first",
    );
    assert.deepEqual(
      m.state.pinnedChats.map((c) => [c.id, c.agent]),
      [["m-new", "default"]],
      "the pinned main chat stands in Pinned only",
    );
    assert.equal(m.state.isOpen("default"), true, "the open chat under main opens the main row");
    assert.equal(m.state.isOpen("scout"), false);
    m.state.openChat("m-old");
    assert.deepEqual(m.emitted.at(-1), { name: "open", args: ["m-old"] });
    m.unmount();
  });

  it("three pinned chats on two agents: Pinned holds all three newest first and the agent groups hold them no more", async () => {
    const scoutPinned: OmegaAgentSession[] = [
      { id: "sc-12", label: "scout pinned newest", updated_at: "2026-12-18T12:00:00Z", created_at: at("00:00"), pinned: true },
      { id: "sc-11", label: "scout pinned older", updated_at: "2026-12-18T10:00:00Z", created_at: at("00:00"), pinned: true },
      { id: "sc-10", label: "scout plain", updated_at: "2026-12-18T09:00:00Z", created_at: at("00:00") },
    ];
    const m = await mountList({ agentRows: { scout: scoutPinned }, activeId: "sc-10" });
    assert.deepEqual(
      m.state.pinnedChats.map((c) => [c.id, c.agent]),
      [
        ["sc-12", "scout"],
        ["m-new", "default"],
        ["sc-11", "scout"],
      ],
      "every agent's pinned chats gather in Pinned, newest first",
    );
    assert.equal(m.state.pinnedChats.every((c) => c.pinned), true, "every Pinned row carries the star");
    assert.deepEqual(
      m.state.groups.find((g) => g.agent.name === "scout")!.chats.map((c) => c.id),
      ["sc-10"],
      "scout's pinned chats leave its group",
    );
    assert.deepEqual(
      m.state.groups.find((g) => g.agent.name === "default")!.chats.map((c) => c.id),
      ["m-old"],
      "main's pinned chat leaves its group",
    );
    const pinnedAt = listSrc.indexOf('class="agentchat-pinned"');
    const firstAgentAt = listSrc.indexOf('class="agentchat-agent"');
    assert.ok(pinnedAt > 0 && firstAgentAt > 0 && pinnedAt < firstAgentAt, "Pinned stands before the first agent");
    assert.match(
      listSrc,
      /class="agentchat-pinned">\s*<div class="agentchat-pinned-head">\s*<BandButton\s+class="agentchat-chevron"[\s\S]{0,260}@click\.stop="togglePinned">[\s\S]{0,400}<span class="agentchat-pinned-title">Pinned<\/span>/,
      "the group is named Pinned and carries the same arrow as the agent rows",
    );
    const pinnedBlock = listSrc.slice(pinnedAt, listSrc.indexOf('<template\n          v-for="group in groups"'));
    assert.ok(!pinnedBlock.includes("agentchat-more") && !pinnedBlock.includes("Show 5"), "all pinned chats show, no Show 5 more line");
    assert.match(pinnedBlock, /class="agentchat-chat-agent">\{\{ c\.agent \}\}/, "each pinned row names its agent");
    m.unmount();
  });

  it("no pinned chat: the Pinned group does not render", async () => {
    const unpinned = mainSessions.map((s) => ({ ...s, pinned: false }));
    const m = await mountList({ sessions: unpinned, agentRows: { scout: [] }, activeId: null });
    assert.equal(m.state.pinnedChats.length, 0);
    assert.match(listSrc, /<li\s+v-if="pinnedChats\.length > 0"\s+class="agentchat-pinned">/, "the Pinned group is gated on pinned chats");
    m.unmount();
  });

  it("the Pinned group opens and closes from its own arrow (SPEC 1)", async () => {
    const m = await mountList({ activeId: "m-new" });
    assert.equal(m.state.pinnedOpen, true, "Pinned is open at the start");
    assert.equal(m.state.pinnedShown, true);
    assert.match(
      listSrc,
      /<div class="agentchat-pinned-head">\s*<BandButton\s+class="agentchat-chevron"[\s\S]{0,260}@click\.stop="togglePinned">[\s\S]{0,400}<span class="agentchat-pinned-title">Pinned<\/span>/,
      "the Pinned head carries the same chevron as the agent rows",
    );
    assert.match(listSrc, /<ul\s+v-if="pinnedShown"\s+class="agentchat-chats">/, "the pinned rows render only while shown");
    m.state.togglePinned();
    await nextTick();
    assert.equal(m.state.pinnedOpen, false, "the first click closes Pinned");
    assert.equal(m.state.pinnedShown, false, "the pinned rows fold away");
    m.state.togglePinned();
    await nextTick();
    assert.equal(m.state.pinnedOpen, true, "the second click opens Pinned again");
    assert.equal(m.state.pinnedShown, true);
    m.unmount();
  });

  it("two archived chats stay hidden behind the line and open in the Archived group (SPEC 2/3/4)", async () => {
    const sessions = [
      ...mainSessions,
      { id: "m-arch-a", label: "archived a", created_at: at("00:00"), updated_at: at("03:00"), message_count: 1, pinned: false, archived: true },
      { id: "m-arch-b", label: "archived b", created_at: at("00:00"), updated_at: at("04:00"), message_count: 1, pinned: false, archived: true },
    ];
    const m = await mountList({ sessions, activeId: null });
    assert.deepEqual(m.state.archivedChats.map((c) => c.id), ["m-arch-b", "m-arch-a"], "archived chats gather newest first");
    assert.equal(m.state.archivedShown, false, "archived chats are hidden by default");
    assert.equal(
      m.state.groups.find((g) => g.agent.name === "default")!.chats.some((c) => c.archived),
      false,
      "archived chats stay out of the agent group",
    );
    assert.equal(m.state.pinnedChats.some((c) => c.archived), false, "archived chats stay out of Pinned");
    assert.match(
      listSrc,
      /v-if="archivedChats\.length > 0"[\s\S]{0,520}Show archived chats \(\{\{ archivedChats\.length \}\}\)/,      "the line names the count",
    );
    assert.match(listSrc, /v-if="archivedChats\.length > 0"/, "no archived chat: the line is not shown");
    assert.match(
      listSrc,
      /v-if="archivedShown && archivedChats\.length > 0"[\s\S]{0,160}class="agentchat-archived"/,
      "the Archived group renders only after the click",
    );
    assert.match(listSrc, /class="agentchat-archived-head">Archived<\/div>/, "the group is named Archived");
    assert.match(
      listSrc,
      /v-for="c in archivedChats"[\s\S]{0,700}@click="openChat\(c\.id\)"/,
      "the Archived group renders a row per archived chat and opens it on click",
    );
    const groupsAt = listSrc.indexOf('v-for="group in groups"');
    const toggleAt = listSrc.indexOf('class="agentchat-archived-toggle-row"');
    assert.ok(groupsAt > 0 && toggleAt > groupsAt, "the line stands at the end of the list, after the agent groups");
    m.state.toggleArchived();
    await nextTick();
    assert.equal(m.state.archivedShown, true, "a click on the line shows the archived chats");
    assert.deepEqual(m.state.archivedChats.map((c) => c.id), ["m-arch-b", "m-arch-a"], "the Archived group holds both");
    m.state.toggleArchived();
    await nextTick();
    assert.equal(m.state.archivedShown, false, "a second click hides them again");
    m.unmount();

    const none = await mountList({ activeId: null });
    assert.equal(none.state.archivedChats.length, 0, "no archived chat: the count is zero");
    none.unmount();
  });

  it("a click on an archived row opens the chat like any other row (SPEC 5)", async () => {
    const sessions = [
      ...mainSessions,
      { id: "m-arch", label: "archived a", created_at: at("00:00"), updated_at: at("03:00"), message_count: 1, pinned: false, archived: true },
    ];
    const m = await mountList({ sessions, activeId: null });
    m.state.toggleArchived();
    await nextTick();
    const row = m.state.archivedChats.find((c) => c.id === "m-arch");
    assert.ok(row, "the archived chat is in the Archived group");
    m.state.openChat(row!.id);
    assert.deepEqual(m.emitted.at(-1), { name: "open", args: ["m-arch"] }, "the archived chat opens");
    m.unmount();
  });

  it("the tab reads Chats and the search field reads Search chats (SPEC 6)", () => {
    assert.match(listSrc, /<TabBand title="Chats">/, "the band carries the tab name Chats");
    assert.match(listSrc, /placeholder="Search chats"/, "the search field says Search chats");
  });

  it("the New button is one split button and its list rides the kit menu", async () => {
    const m = await mountList({ activeId: null });
    assert.deepEqual(m.state.otherAgents.map((a) => a.name), ["scout", "idle"], "every agent but the main one gets an entry");
    const bandChunk = listSrc.slice(listSrc.indexOf('<TabBand title="Chats">'), listSrc.indexOf("</TabBand>"));
    const splitAt = bandChunk.indexOf("<SplitButton");
    assert.ok(splitAt > bandChunk.indexOf('class="band-search"'), "the New button stands at the band's right end, after the search");
    const newbar = bandChunk.slice(splitAt);
    assert.match(newbar, /<SplitButton/, "the New button is the kit split button");
    assert.match(newbar, /text="New"/, "the button reads New");
    assert.match(newbar, /@primary="newChat\(DefaultAgentName\)"/, "a click on the left part starts the main agent's chat");
    assert.match(newbar, /@menu="openNewMenu"/, "the right part opens the list");
    assert.doesNotMatch(newbar, /agentchat-new-caret|agentchat-newmenu/, "no private caret button or private list remains");
    assert.doesNotMatch(listSrc, /class="agentchat-newbar"/, "the New button's own row is gone");

    menu.closeContextMenu();
    m.state.openNewMenu(fakeEvent());
    const items = menu.contextMenuEntries.value as unknown as { id?: string; label?: string; run?: () => void }[];
    assert.deepEqual(
      items.map((e) => e.id),
      ["chat:new", "chat:new-scout", "chat:new-idle", "chat:new-ephemeral"],
      "New chat, then one entry per other agent, then New ephemeral chat",
    );
    assert.deepEqual(
      items.map((e) => e.label),
      ["New chat", "New chat with scout", "New chat with idle", "New ephemeral chat"],
    );

    items[0]!.run!();
    assert.deepEqual(m.emitted.at(-1), { name: "new", args: [] }, "the main entry starts the main agent's chat");

    m.state.openNewMenu(fakeEvent());
    const scoutEntry = (menu.contextMenuEntries.value as unknown as { id?: string; run: () => void }[]).find((e) => e.id === "chat:new-scout")!;
    scoutEntry.run();
    for (let i = 0; i < 50; i++) {
      if (m.emitted.at(-1)?.args[0] === "new-scout-chat") break;
      await new Promise((r) => setTimeout(r, 10));
      await nextTick();
    }
    assert.ok(calls.some((c) => c.method === "POST" && c.url === "/agents/scout/sessions"), "the entry starts a chat with that agent");
    assert.deepEqual(m.emitted.at(-1), { name: "open", args: ["new-scout-chat"] }, "the new chat opens");

    m.state.openNewMenu(fakeEvent());
    const ephEntry = (menu.contextMenuEntries.value as unknown as { id?: string; run: () => void }[]).find((e) => e.id === "chat:new-ephemeral")!;
    ephEntry.run();
    await nextTick();
    assert.deepEqual(m.emitted.at(-1), { name: "ephemeral", args: [] }, "New ephemeral chat asks the shell for an ephemeral tab");
    menu.closeContextMenu();
    m.unmount();
  });

  it("the plus on an agent row stays in the row and rests hidden until hover (SPEC 10)", () => {
    assert.match(listSrc, /@click\.stop="newChat\(group\.agent\.name\)"/, "the plus stays on the row");
    assert.match(listSrc, /\.agentchat-plus\s*\{\s*opacity:\s*0;/m, "the plus rests hidden");
    assert.match(
      listSrc,
      /\.agentchat-row:hover\s+\.agentchat-plus,\s*\.agentchat-row:focus-within\s+\.agentchat-plus\s*\{\s*opacity:\s*1;/m,
      "the row's hover reveals its plus",
    );
  });

  it("a click on the agent row opens its newest chat and leaves the group as it was (PART E 1/4)", async () => {
    const m = await mountList({ activeId: null });
    const rowTag = listSrc.match(/<div\s+class="agentchat-row"[\s\S]{0,4000}?<\/div>/)?.[0] ?? "";
    assert.match(rowTag, /@click="openAgentChat\(group\.agent\.name\)"/, "a click anywhere on the row opens the newest chat");
    assert.ok(!rowTag.includes('@click="toggleAgent'), "the row itself never toggles the group");

    assert.equal(m.state.isOpen("default"), false);
    m.state.openAgentChat("default");
    assert.deepEqual(m.emitted.at(-1), { name: "open", args: ["m-new"] }, "the newest main chat opens");
    assert.equal(m.state.isOpen("default"), false, "the row click leaves a closed group closed");

    m.state.toggleAgent("scout");
    await nextTick();
    assert.equal(m.state.isOpen("scout"), true);
    m.state.openAgentChat("scout");
    assert.deepEqual(m.emitted.at(-1), { name: "open", args: ["sc-13"] }, "the newest scout chat opens");
    assert.equal(m.state.isOpen("scout"), true, "the row click leaves an open group open");
    m.unmount();
  });

  it("the arrow alone opens and closes an agent group, and opens no chat (PART E 2/3)", async () => {
    const m = await mountList({ activeId: null });
    const rowTag = listSrc.match(/<div\s+class="agentchat-row"[\s\S]{0,4000}?<\/div>/)?.[0] ?? "";
    assert.match(rowTag, /@click\.stop="toggleAgent\(group\.agent\.name\)"/, "the arrow toggles the group and stops the row");
    assert.match(rowTag, /<span class="agentchat-name">\{\{ group\.agent\.name \}\}<\/span>/, "the name is plain text with no click of its own");
    assert.ok(!/<button[^>]*class="agentchat-name"/.test(listSrc), "the name is no longer a button");

    const before = m.emitted.length;
    m.state.toggleAgent("idle");
    await nextTick();
    assert.equal(m.state.isOpen("idle"), true, "the arrow opens the group");
    assert.equal(m.emitted.length, before, "the arrow opens no chat");
    m.state.toggleAgent("idle");
    await nextTick();
    assert.equal(m.state.isOpen("idle"), false, "the arrow closes the group");
    assert.equal(m.emitted.length, before, "the arrow opens no chat");
    m.unmount();
  });

  it("an agent whose chats are all archived starts a new chat from its row (PART E 1)", async () => {
    const m = await mountList({
      activeId: null,
      agentRows: {
        scout: [
          {
            id: "sc-arch",
            label: "archived scout chat",
            created_at: at("00:00"),
            updated_at: at("05:00"),
            message_count: 1,
            pinned: false,
            archived: true,
          },
        ],
      },
    });
    const scout = m.state.groups.find((g) => g.agent.name === "scout")!;
    assert.equal(scout.chats.some((c) => c.id === "sc-arch"), false, "the archived row stays out of the visible group");
    m.state.openAgentChat("scout");
    for (let i = 0; i < 50; i++) {
      if (m.emitted.at(-1)?.args[0] === "new-scout-chat") break;
      await new Promise((r) => setTimeout(r, 10));
      await nextTick();
    }
    assert.ok(
      calls.some((c) => c.method === "POST" && c.url === "/agents/scout/sessions"),
      "an archived chat is not the agent's latest visible chat: a new chat starts",
    );
    assert.deepEqual(m.emitted.at(-1), { name: "open", args: ["new-scout-chat"] });
    m.unmount();
  });

  it("the agent row is the keyboard door to its newest chat; its own buttons keep their keys (PART E 3)", async () => {
    const rowTag = listSrc.match(/<div\s+class="agentchat-row"[\s\S]{0,4000}?<\/div>/)?.[0] ?? "";
    assert.match(rowTag, /role="button"/, "the row is a button to assistive tech");
    assert.match(rowTag, /tabindex="0"/, "the row takes keyboard focus");
    assert.match(rowTag, /@keydown\.enter="onAgentRowKey\(\$event, group\.agent\.name\)"/, "Enter opens the newest chat");
    assert.match(rowTag, /@keydown\.space\.prevent="onAgentRowKey\(\$event, group\.agent\.name\)"/, "Space opens the newest chat");

    const m = await mountList({ activeId: null });
    const before = m.emitted.length;
    m.state.onAgentRowKey(
      { target: { closest: () => null } } as unknown as KeyboardEvent,
      "default",
    );
    assert.deepEqual(m.emitted.at(-1), { name: "open", args: ["m-new"] }, "Enter on the row opens the newest chat");
    const afterRow = m.emitted.length;
    assert.ok(afterRow > before);
    m.state.onAgentRowKey(
      { target: { closest: () => ({ tagName: "BUTTON" }) } } as unknown as KeyboardEvent,
      "default",
    );
    assert.equal(m.emitted.length, afterRow, "a key on a button inside the row opens no chat");
    m.unmount();
  });

  it("a click on the name opens the newest chat, a chatless agent starts one, and the group state stays put", async () => {
    const m = await mountList({ activeId: "sc-6" });
    assert.equal(m.state.isOpen("scout"), true);
    assert.equal(m.state.isOpen("default"), false);
    assert.equal(m.state.isOpen("idle"), false);

    m.state.openAgentChat("scout");
    assert.deepEqual(m.emitted.at(-1), { name: "open", args: ["sc-13"] }, "the newest scout chat opens");
    assert.equal(m.state.isOpen("scout"), true, "the name click does not toggle the group");

    m.state.openAgentChat("default");
    assert.deepEqual(m.emitted.at(-1), { name: "open", args: ["m-new"] }, "the newest main chat opens, pinned or not");
    assert.equal(m.state.isOpen("default"), false, "the name click does not open a closed group");

    m.state.openAgentChat("idle");
    for (let i = 0; i < 50; i++) {
      if (m.emitted.at(-1)?.name === "open" && m.emitted.at(-1)?.args[0] === "new-idle-chat") break;
      await new Promise((r) => setTimeout(r, 10));
      await nextTick();
    }
    assert.ok(
      calls.some((c) => c.method === "POST" && c.url === "/agents/idle/sessions"),
      "an agent with no chat starts a new chat",
    );
    assert.deepEqual(m.emitted.at(-1), { name: "open", args: ["new-idle-chat"] });
    assert.equal(m.state.isOpen("idle"), false, "starting a chat does not toggle the group");

    m.state.toggleAgent("idle");
    assert.equal(m.state.isOpen("idle"), true, "the arrow still opens the group");
    m.state.toggleAgent("idle");
    assert.equal(m.state.isOpen("idle"), false, "the arrow still closes the group");
    m.unmount();
  });

  it("a named agent's chat opens from its row, and a click opens a closed agent", async () => {
    const m = await mountList({ activeId: "sc-6" });
    const scout = m.state.groups.find((g) => g.agent.name === "scout")!;
    assert.equal(scout.chats.length, 13);
    m.state.openChat("sc-1");
    assert.deepEqual(m.emitted.at(-1), { name: "open", args: ["sc-1"] });
    assert.equal(m.state.isOpen("idle"), false);
    m.state.toggleAgent("idle");
    assert.equal(m.state.isOpen("idle"), true, "a click on an agent row opens its chats");
    assert.equal(m.state.isOpen("scout"), true, "the open chat's agent stays open");
    m.state.toggleAgent("idle");
    assert.equal(m.state.isOpen("idle"), false, "a second click closes it");
    m.state.toggleAgent("scout");
    assert.equal(m.state.isOpen("scout"), true, "the open chat's agent cannot be closed");
    m.unmount();
  });

  it("the opened agent walks 13 chats five at a time: Show 5 more to 13, Show 5 less back to 5", async () => {
    const m = await mountList({ activeId: "sc-6" });
    const scout = m.state.groups.find((g) => g.agent.name === "scout")!;
    assert.deepEqual(
      m.state.visibleChats(scout).map((c) => c.id),
      ["sc-13", "sc-12", "sc-11", "sc-10", "sc-9"],
      "five newest chats show first",
    );
    assert.equal(m.state.hasMoreChats(scout), true);
    assert.equal(m.state.hasLessChats(scout), false, "five shown: no Show 5 less line");
    m.state.showMore("scout");
    await nextTick();
    assert.equal(m.state.visibleChats(scout).length, 10);
    assert.equal(m.state.hasMoreChats(scout), true, "three chats still hidden: the more line stays");
    assert.equal(m.state.hasLessChats(scout), true, "ten shown: Show 5 less appears");
    m.state.showMore("scout");
    await nextTick();
    assert.equal(m.state.visibleChats(scout).length, 13);
    assert.equal(m.state.hasMoreChats(scout), false, "all shown: Show 5 more goes away");
    assert.equal(m.state.visibleChats(scout).at(-1)!.id, "sc-1", "the seventh chat is the oldest one");
    assert.equal(m.state.hasLessChats(scout), true, "thirteen shown: Show 5 less still offered");
    m.state.showLess("scout");
    await nextTick();
    assert.equal(m.state.visibleChats(scout).length, 10, "Show 5 less gives ten back");
    assert.equal(m.state.hasLessChats(scout), true);
    m.state.showLess("scout");
    await nextTick();
    assert.equal(m.state.visibleChats(scout).length, 5);
    assert.equal(m.state.hasLessChats(scout), false, "back at five: Show 5 less goes away");
    assert.equal(m.state.hasMoreChats(scout), true, "and Show 5 more is back");
    assert.match(listSrc, /v-if="hasMoreChats\(group\)"/, "the show-more line is gated on the page");
    assert.match(listSrc, />\s*Show 5 more\s*</, "the more line reads Show 5 more");
    assert.match(listSrc, />\s*Show 5 less\s*</, "the less line reads Show 5 less");
    // an agent with five chats or fewer shows no line at all
    const idle = m.state.groups.find((g) => g.agent.name === "idle")!;
    assert.equal(m.state.hasMoreChats(idle), false);
    assert.equal(m.state.hasLessChats(idle), false);
    m.unmount();
  });

  it("a new chat starts from the plus of a named agent; the main plus is the new intent", async () => {
    const m = await mountList({ activeId: null });
    await m.state.newChat("scout");
    const post = calls.find((c) => c.method === "POST" && c.url === "/agents/scout/sessions");
    assert.ok(post, "the plus POSTs a chat bound to the agent");
    assert.deepEqual(m.emitted.at(-1), { name: "open", args: ["new-scout-chat"] });
    assert.equal(calls.some((c) => c.url === "/agents/default/sessions"), false, "main is never fetched");

    await m.state.newChat("default");
    assert.deepEqual(m.emitted.at(-1), { name: "new", args: [] });
    m.unmount();
  });

  it("pin and archive work on the chat rows of the new list", async () => {
    const m = await mountList({ activeId: "sc-6" });
    const mainNew = m.state.pinnedChats.find((c) => c.id === "m-new")!;
    m.state.togglePin(mainNew, "default");
    assert.deepEqual(m.emitted.at(-1), { name: "pin", args: ["m-new", false] });
    m.state.toggleArchive(mainNew, "default");
    assert.deepEqual(m.emitted.at(-1), { name: "archive", args: ["m-new", true] });

    const scout = m.state.groups.find((g) => g.agent.name === "scout")!;
    const sc = scout.chats.find((c) => c.id === "sc-6")!;
    await m.state.togglePin(sc, "scout");
    const pinCall = calls.find((c) => c.method === "PATCH" && c.url === "/sessions/sc-6");
    assert.ok(pinCall, "a named agent's row PATCHes its owning store");
    assert.equal(pinCall!.body, JSON.stringify({ pinned: true }));
    const pinned = m.state.pinnedChats.find((c) => c.id === "sc-6")!;
    assert.equal(pinned.pinned, true, "the named agent's row flips optimistically");
    assert.equal(pinned.agent, "scout", "the pinned row names its agent");
    assert.equal(
      m.state.groups.find((g) => g.agent.name === "scout")!.chats.some((c) => c.id === "sc-6"),
      false,
      "a pinned chat leaves its agent's group",
    );
    await m.state.toggleArchive(pinned, "scout");
    const arcCall = calls.filter((c) => c.method === "PATCH" && c.url === "/sessions/sc-6").at(-1);
    assert.equal(arcCall!.body, JSON.stringify({ archived: true }));
    const afterArchive = m.state.archivedChats.find((c) => c.id === "sc-6")!;
    assert.equal(afterArchive.archived, true, "the named agent's archive flips optimistically");
    assert.equal(m.state.pinnedChats.some((c) => c.id === "sc-6"), false, "an archived pinned chat leaves Pinned for Archived");
    await m.state.togglePin(afterArchive, "scout");
    assert.equal(
      m.state.pinnedChats.some((c) => c.id === "sc-6"),
      false,
      "unpin removes the chat from Pinned",
    );
    await m.state.toggleArchive({ ...afterArchive, pinned: false }, "scout");
    const returned = m.state.groups.find((g) => g.agent.name === "scout")!.chats.find((c) => c.id === "sc-6");
    assert.equal(returned?.pinned, false, "unarchive returns the chat to its agent's group");
    m.unmount();
  });

  it("a refused pin reverts the named agent's row and names the failure", async () => {
    const m = await mountList({
      activeId: "sc-6",
      fail: (url, method) => method === "PATCH" && url === "/sessions/sc-6",
    });
    const scout = m.state.groups.find((g) => g.agent.name === "scout")!;
    const sc = scout.chats.find((c) => c.id === "sc-6")!;
    await m.state.togglePin(sc, "scout");
    const after = m.state.groups.find((g) => g.agent.name === "scout")!.chats.find((c) => c.id === "sc-6")!;
    assert.equal(after.pinned, false, "the refused pin reverts to the previous state");
    assert.match(m.state.rowMsg.scout ?? "", /pin failed/);
    m.unmount();
  });

  it("a failed named-agent chats read keeps the last known rows and says so", async () => {
    let failScout = false;
    const m = await mountList({
      activeId: "sc-6",
      fail: (url) => failScout && url === "/agents/scout/sessions",
    });
    assert.equal(
      m.state.groups.find((g) => g.agent.name === "scout")!.chats.length,
      13,
      "the first read lands",
    );
    failScout = true;
    await m.state.load(true);
    const scout = m.state.groups.find((g) => g.agent.name === "scout")!;
    assert.equal(scout.chats.length, 13, "the last known rows stay on a failed read");
    assert.match(m.state.rowMsg.scout ?? "", /chats failed to load/);
    m.unmount();
  });

  it("the row menus and the empty-space menu stay in the new list", async () => {
    const m = await mountList({ activeId: "sc-6" });
    menu.closeContextMenu();
    const scoutAgent = AGENTS.find((a) => a.name === "scout")!;
    m.state.onAgentMenu(fakeEvent(), scoutAgent);
    const agentItems = menu.contextMenuEntries.value;
    assert.deepEqual(
      agentItems.map((e) => e.id ?? "separator"),
      ["agent:edit", "separator", "agent:stop", "separator", "agent:delete"],
    );
    agentItems[0]!.run!();
    assert.equal(dispatched.at(-1)?.type, AGENT_FORM_OPEN_EVENT, "Edit agent opens the form pane");
    assert.equal(AGENTS_CHANGED_EVENT, "omega:agents-changed");

    menu.closeContextMenu();
    const mainAgent = AGENTS.find((a) => a.name === "default")!;
    m.state.onAgentMenu(fakeEvent(), mainAgent);
    assert.deepEqual(
      menu.contextMenuEntries.value.map((e) => e.id ?? "separator"),
      ["agent:edit"],
      "the locked default offers no delete and no sleep",
    );

    menu.closeContextMenu();
    const scout = m.state.groups.find((g) => g.agent.name === "scout")!;
    m.state.onChatMenu(fakeEvent(), scout.chats[0]!, "scout");
    const chatItems = menu.contextMenuEntries.value;
    assert.deepEqual(
      chatItems.map((e) => e.id ?? "separator"),
      [
        "session:rename",
        "separator",
        "session:branch",
        "session:export",
        "session:copy-id",
        "separator",
        "session:archive",
        "session:delete",
      ],
    );
    const removeItem = chatItems.find((e) => e.id === "session:delete")!;
    removeItem.run!();
    assert.deepEqual(m.emitted.at(-1), { name: "remove", args: ["sc-13"] });

    menu.closeContextMenu();
    m.state.onListMenu(fakeListTarget(false));
    const emptyItems = menu.contextMenuEntries.value;
    assert.deepEqual(
      emptyItems.map((e) => e.id),
      ["session:new-agent", "session:new", "session:new-ephemeral"],
      "empty space opens New agent, then New session, then New ephemeral chat",
    );
    assert.deepEqual(
      emptyItems.map((e) => (e as { label?: string }).label),
      ["New agent", "New session", "New ephemeral chat"],
    );
    emptyItems[0]!.run!();
    assert.equal(dispatched.at(-1)?.type, AGENT_FORM_OPEN_EVENT, "New agent opens the agents create form");
    assert.deepEqual((dispatched.at(-1)?.detail as { name?: string }).name, "", "the create form gets an empty name");
    emptyItems[1]!.run!();
    assert.deepEqual(m.emitted.at(-1), { name: "new", args: [] });
    emptyItems[2]!.run!();
    assert.deepEqual(m.emitted.at(-1), { name: "ephemeral", args: [] }, "New ephemeral chat asks the shell for an ephemeral tab");

    menu.closeContextMenu();
    m.state.onListMenu(fakeListTarget(true));
    assert.equal(menu.contextMenuEntries.value.length, 0, "a right-click inside a row opens no list menu");
    m.unmount();
  });

  it("a search hit under a closed agent renders its chat; a cleared query restores the closed row", async () => {
    const m = await mountList({ activeId: "sc-6", searchHits: ["m-old"] });
    assert.equal(m.state.isOpen("default"), false, "the main row starts closed under the open scout chat");
    assert.equal(m.state.chatsShown("default"), false);

    m.state.query = "alpha";
    await new Promise((r) => setTimeout(r, SESSION_SEARCH_DEBOUNCE_MS + 100));
    await nextTick();
    await nextTick();
    assert.deepEqual(
      m.state.groups.map((g) => g.agent.name),
      ["default"],
      "the filter keeps only the hit's agent",
    );
    assert.equal(m.state.groups[0]!.chats.length, 1, "the group carries the hit chat");
    assert.equal(m.state.isOpen("default"), false, "the agent's own open state is still closed");
    assert.equal(m.state.chatsShown("default"), true, "a search shows the matching agent's chats");
    assert.match(
      listSrc,
      /v-if="chatsShown\(group\.agent\.name\)"[\s\S]{0,60}class="agentchat-chats"/,
      "the chats list renders while searching, under a closed agent",
    );
    assert.match(
      listSrc,
      /function chatsShown\(name: string\): boolean \{\s*return hitIds\.value !== null \|\| isOpen\(name\);/,
      "search forces the row open; no search leaves it to the agent's own state",
    );

    m.state.query = "";
    await nextTick();
    await nextTick();
    assert.equal(m.state.hitIds, null, "an empty query clears the search");
    assert.equal(m.state.chatsShown("default"), false, "a cleared query restores the closed row");
    m.unmount();
  });

  it("a search hit in a pinned chat shows in the Pinned group", async () => {
    const m = await mountList({ activeId: "sc-6", searchHits: ["m-new"] });
    m.state.query = "alpha";
    await new Promise((r) => setTimeout(r, SESSION_SEARCH_DEBOUNCE_MS + 100));
    await nextTick();
    await nextTick();
    assert.deepEqual(m.state.pinnedChats.map((c) => c.id), ["m-new"], "the pinned hit stands in Pinned");
    assert.deepEqual(m.state.groups.map((g) => g.agent.name), [], "no unpinned group holds it");
    m.unmount();
  });

  it("the description rides the kit tooltip over the row; the open chat has no line", async () => {
    const description = "Deploy notes: the nightly failed on a missing chmod; the chmod landed on the runner.";
    const sessions = [
      {
        id: "d-old",
        label: "deploy notes",
        description,
        created_at: "2026-12-18T08:00:00Z",
        updated_at: "2026-12-18T10:00:00Z",
        message_count: 2,
        pinned: false,
        archived: false,
      },
    ];
    const m = await mountList({ sessions, agentRows: { scout: [] }, activeId: "d-old" });
    const row = m.state.groups.find((g) => g.agent.name === "default")!.chats[0]!;
    assert.equal(m.state.chatDescription(row), description, "the row carries its description");
    assert.match(listSrc, /<Tooltip\s+:text="chatDescription\(c\)"\s+:disabled="!chatDescription\(c\)">/, "the row wraps its content in the kit tooltip");
    assert.match(listSrc, /chatDescription\(c\)/, "the tooltip text is the row's description");
    assert.doesNotMatch(listSrc, /agentchat-chat-hover|role="tooltip"|showHover|hoverId/, "no private bubble or hover state remains");
    assert.match(listSrc, /\.agentchat-chat:hover\s+\.agentchat-glyph-star,\s*\.agentchat-chat:focus-within\s+\.agentchat-glyph-star\s*\{\s*opacity:\s*1;/m, "the row's hover/focus turns the dot into the star by style");
    assert.match(listSrc, /\.agentchat-chat:hover\s+\.agentchat-archive,\s*\.agentchat-chat:focus-within\s+\.agentchat-archive\s*\{\s*opacity:\s*1;/m, "the archive icon shows on hover/focus");
    assert.match(listSrc, /@media \(hover: none\)\s*\{\s*\.agentchat-chat \.agentchat-glyph-dot\s*\{\s*opacity:\s*0;[\s\S]{0,300}\.agentchat-chat \.agentchat-archive\s*\{\s*opacity:\s*1;/, "a touch device shows the star and archive always");
    assert.match(listSrc, /<BandButton\s+class="agentchat-archive"/, "the archive icon is the kit's button");
    assert.match(listSrc, /class="agentchat-status agentchat-pin"/, "the status mark is the kit's button");
    m.unmount();
  });

  it("a cron chat never stands in the list and search never finds it", async () => {
    assert.equal(CRON_CHAT_LABEL_PREFIX, "cron:");
    assert.equal(isCronChatLabel("cron:backup"), true);
    assert.equal(isCronChatLabel("backup"), false);
    const sessions = [
      ...mainSessions,
      { id: "m-cron", label: "cron:backup", created_at: at("00:00"), updated_at: at("12:00"), message_count: 3, pinned: true, archived: false },
      { id: "m-cron-arch", label: "cron:nightly", created_at: at("00:00"), updated_at: at("12:30"), message_count: 1, pinned: false, archived: true },
    ];
    const rows = mainAgentChatRows(sessions);
    assert.equal(rows.some((r) => r.id === "m-cron" || r.id === "m-cron-arch"), false, "the pure join drops cron chats");
    const named = agentChatRows([{ id: "a-cron", label: "cron:job", updated_at: at("12:00") }], []);
    assert.equal(named.length, 0, "a named agent's own cron-labelled row drops too");

    // search hits include the cron id, but the list narrows onto its own rows, so nothing shows
    const m = await mountList({ sessions, activeId: null, searchHits: ["m-cron", "m-old"] });
    assert.equal(m.state.groups.some((g) => g.chats.some((c) => c.id === "m-cron")), false, "the cron chat is not in the groups");
    assert.equal(m.state.pinnedChats.some((c) => c.id === "m-cron"), false, "the cron chat is not in Pinned");
    m.state.query = "cron";
    await new Promise((r) => setTimeout(r, SESSION_SEARCH_DEBOUNCE_MS + 100));
    await nextTick();
    await nextTick();
    assert.deepEqual(
      m.state.groups.flatMap((g) => g.chats.map((c) => c.id)),
      ["m-old"],
      "search finds no cron chat, only the real chat it matched",
    );
    assert.equal(m.state.pinnedChats.length, 0, "no pinned cron chat appears");
    m.unmount();
  });

  it("the Cron panel counts the cron chats waiting for an operator answer", () => {
    const sessions = [
      { id: "s-cron-1", label: "cron:backup" },
      { id: "s-cron-2", label: "cron:nightly" },
      { id: "s-chat", label: "ordinary chat" },
    ];
    const cards = [
      { session_id: "s-cron-1" },
      { session_id: "s-cron-1" },
      { session_id: "s-cron-2" },
      { session_id: "s-chat" },
    ];
    assert.equal(waitingCronChats(cards, sessions), 2, "two distinct cron chats wait, never counting cards or ordinary chats");
    assert.equal(waitingCronChats([], sessions), 0, "no waiting card means no number");
    assert.equal(
      waitingCronChats([{ session_id: "s-chat" }], sessions),
      0,
      "an ordinary chat waiting is not a cron chat",
    );
    const cron = src("../harness/cron/ui/CronJobs.vue");
    assert.match(cron, /v-if="waitingCount > 0"/, "the number goes away when no chat waits");
    assert.match(cron, /class="cron-waiting"/, "the panel shows the small number");
    assert.match(cron, /fetch\("\/verdicts"\)/, "the count reads the pending cards");
    assert.match(cron, /fetch\("\/sessions\?archived=include"\)/, "the count reads the session labels");
    assert.match(cron, /waitingCronChats\(/, "the count uses the pure helper");
    assert.match(cron, /from "\.\/waiting"/, "the helper lives in the cron module's own pure file");
    assert.doesNotMatch(cron, /composables\/omega/, "module UI imports no shell client");
  });

  it("the status mark's color follows sessionRowStatus and unread passes through the join", async () => {
    const sessions = [
      { id: "st-idle", label: "idle", created_at: at("00:00"), updated_at: at("01:00"), pinned: false, archived: false },
      { id: "st-unread", label: "unread", created_at: at("00:00"), updated_at: at("02:00"), pinned: false, archived: false, unread: true },
    ];
    const m = await mountList({ sessions, agentRows: { scout: [] }, activeId: null, streamingIds: new Set(["st-idle"]) });
    const rows = m.state.groups.find((g) => g.agent.name === "default")!.chats;
    const idle = rows.find((r) => r.id === "st-idle")!;
    const unread = rows.find((r) => r.id === "st-unread")!;
    assert.equal(m.state.rowStatusClass(idle), "color-streaming", "a run that streams reads orange even without unread");
    assert.equal(m.state.rowStatusClass(unread), "color-unread", "unread reads blue");
    m.unmount();

    const plain = await mountList({ sessions, agentRows: { scout: [] }, activeId: "st-unread" });
    const active = plain.state.groups.find((g) => g.agent.name === "default")!.chats.find((r) => r.id === "st-unread")!;
    assert.equal(plain.state.rowStatusClass(active), "color-idle", "the open chat never reads unread");
    plain.unmount();
  });

  it("a mounted chat row reads its name, agent and status mark on the page", async () => {
    const m = await mountList({ activeId: "m-new" });
    const rows = findAll(m.root, (n) => classList(n).includes("agentchat-chat"));
    assert.ok(rows.length > 0, "the mounted list renders chat rows");
    const pinned = rows.find((r) => r.props["data-session"] === "m-new");
    assert.ok(pinned, "the pinned chat renders as a row");
    assert.match(domText(pinned!), /main new/, "the row shows its title");
    const titles = findAll(pinned!, (n) => classList(n).includes("agentchat-chat-title"));
    assert.equal(titles.length, 1, "the row carries one title");
    assert.equal(domText(titles[0]!), "main new");
    const marks = findAll(pinned!, (n) => classList(n).includes("agentchat-status"));
    assert.equal(marks.length, 1, "the row carries one status mark");
    const triggers = findAll(pinned!, (n) => classList(n).includes("kit-tooltip-trigger"));
    assert.equal(triggers.length, 1, "the row's content rides the one kit tooltip trigger");
    assert.match(domText(triggers[0]!), /main new/, "the title reaches the page inside the tooltip trigger");
    m.unmount();
  });
});
