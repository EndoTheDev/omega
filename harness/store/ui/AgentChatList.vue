<template>
  <div
    ref="rootEl"
    class="agentchat"
    :class="{ stacked }"
    @contextmenu="onListMenu">
    <TabBand title="Chats">
      <div class="band-search">
        <SearchInput
          v-model="query"
          placeholder="Search chats" />
      </div>
    </TabBand>
    <div class="agentchat-newbar">
      <button
        class="agentchat-new"
        type="button"
        :class="{ 'door-dimmed': plusDimmed(DefaultAgentName) }"
        :aria-disabled="plusDimmed(DefaultAgentName) || undefined"
        :tabindex="plusDimmed(DefaultAgentName) ? -1 : undefined"
        title="New chat"
        @click="newChat(DefaultAgentName)">
        New
      </button>
      <button
        class="agentchat-new-caret"
        type="button"
        aria-label="New chat options"
        aria-haspopup="menu"
        :aria-expanded="newMenuOpen"
        title="New chat options"
        @click.stop="toggleNewMenu">
        <Icon
          class="agentchat-chevron-icon"
          :class="{ open: newMenuOpen }"
          name="chevron-down"
          :size="12" />
      </button>
      <ul
        v-if="newMenuOpen"
        ref="newMenuEl"
        class="agentchat-newmenu"
        role="menu">
        <li role="none">
          <button
            type="button"
            role="menuitem"
            class="agentchat-newmenu-item"
            @click="pickNew(DefaultAgentName)">
            New chat
          </button>
        </li>
        <li
          v-for="a in otherAgents"
          :key="a.name"
          role="none">
          <button
            type="button"
            role="menuitem"
            class="agentchat-newmenu-item"
            @click="pickNew(a.name)">
            New chat with {{ a.name }}
          </button>
        </li>
        <li role="none">
          <button
            type="button"
            role="menuitem"
            class="agentchat-newmenu-item"
            @click="pickEphemeral">
            New ephemeral chat
          </button>
        </li>
      </ul>
    </div>
    <ul class="agentchat-list">
      <li
        v-if="storeOff"
        class="sessions-off"
        role="status">
        Sessions are not saved - the store module is off.
      </li>
      <template v-else>
        <li
          v-if="notice"
          class="agentchat-notice"
          role="status">
          {{ notice }}
        </li>
        <li
          v-if="loadError"
          class="agentchat-status settings-error">{{ loadError }}</li>
        <li
          v-else-if="loading && groups.length === 0 && pinnedChats.length === 0"
          class="agentchat-status">loading…</li>
        <li
          v-else-if="groups.length === 0 && pinnedChats.length === 0"
          class="agentchat-empty">{{ hitIds ? "no matching sessions" : "no agents registered" }}</li>
        <li
          v-if="pinnedChats.length > 0"
          class="agentchat-pinned">
          <div class="agentchat-pinned-head">
            <button
              class="agentchat-chevron"
              type="button"
              :aria-label="pinnedShown ? 'Collapse Pinned' : 'Expand Pinned'"
              :aria-expanded="pinnedShown"
              @click.stop="togglePinned">
              <Icon
                class="agentchat-chevron-icon"
                :class="{ open: pinnedShown }"
                name="chevron-down"
                :size="12" />
            </button>
            <span class="agentchat-pinned-title">Pinned</span>
          </div>
          <ul
            v-if="pinnedShown"
            class="agentchat-chats">
            <li
              v-for="c in pinnedChats"
              :key="c.id"
              class="agentchat-chat agentchat-pinned-row"
              :class="{ active: c.id === activeId, archived: c.archived, pinned: c.pinned }"
              :data-session="c.id"
              :aria-describedby="hoverDescLink(c)"
              @click="openChat(c.id)"
              @contextmenu="onChatMenu($event, c, c.agent)"
              @mouseenter="showHover(c.id, $event)"
              @mouseleave="clearHover(c.id)"
              @focusin="showHover(c.id, $event)"
              @focusout="clearHover(c.id)">
              <button
                class="agentchat-pin"
                :class="{ pinned: c.pinned }"
                :aria-label="c.pinned ? 'Unpin session' : 'Pin session'"
                :title="c.pinned ? 'Unpin session' : 'Pin session'"
                @click.stop="togglePin(c, c.agent)">
                <Icon
                  name="star"
                  :size="12" />
              </button>
              <input
                v-if="renamingId === c.id"
                class="agentchat-rename"
                aria-label="Rename session"
                v-model="renameDraft"
                autofocus
                @click.stop
                @keyup.enter="commitRename(c, c.agent)"
                @keyup.esc="renamingId = ''"
                @blur="commitRename(c, c.agent)" />
              <span
                v-else
                class="agentchat-chat-title">{{ chatTitle(c) }}</span>
              <span class="agentchat-chat-agent">{{ c.agent }}</span>
              <span
                v-if="agentActingModeByName(c.agent)"
                class="agentchat-acting"
                :title="`acting mode: ${agentActingModeLabel(agentActingModeByName(c.agent) as ActingMode)}`">{{ agentActingModeByName(c.agent) }}</span>
              <span
                v-if="chatAge(c)"
                class="agentchat-chat-time">{{ chatAge(c) }}</span>
              <span
                v-if="hoverId === c.id && chatDescription(c)"
                :id="hoverDescId(c)"
                class="agentchat-chat-hover"
                :class="{ above: hoverAbove }"
                role="tooltip">{{ chatDescription(c) }}</span>
            </li>
          </ul>
        </li>
        <template
          v-for="group in groups"
          :key="group.agent.name">
          <li
            class="agentchat-agent"
            :class="{ open: chatsShown(group.agent.name) }"
            :data-agent="group.agent.name">
            <div
              class="agentchat-row"
              role="button"
              tabindex="0"
              @click="openAgentChat(group.agent.name)"
              @keydown.enter="onAgentRowKey($event, group.agent.name)"
              @keydown.space.prevent="onAgentRowKey($event, group.agent.name)"
              @contextmenu="onAgentMenu($event, group.agent)">
              <button
                class="agentchat-chevron"
                :aria-label="chatsShown(group.agent.name) ? `Collapse ${group.agent.name}` : `Expand ${group.agent.name}`"
                :aria-expanded="chatsShown(group.agent.name)"
                @click.stop="toggleAgent(group.agent.name)">
                <Icon
                  class="agentchat-chevron-icon"
                  :class="{ open: chatsShown(group.agent.name) }"
                  name="chevron-down"
                  :size="12" />
              </button>
              <span class="agentchat-name">{{ group.agent.name }}</span>
              <span
                class="agentchat-acting"
                :title="`acting mode: ${agentActingModeLabel(agentActingModeOf(group.agent))}`">{{ agentActingModeOf(group.agent) }}</span>
              <span
                v-if="group.agent.name === DefaultAgentName"
                class="agentchat-main-badge"
                title="the main agent - the home at the daemon's root">main</span>
              <span class="agentchat-desc">{{ agentDescriptionText(group.agent) }}</span>
              <button
                class="icon-btn agentchat-plus"
                :class="{ 'door-dimmed': plusDimmed(group.agent.name) }"
                :aria-disabled="plusDimmed(group.agent.name) || undefined"
                :tabindex="plusDimmed(group.agent.name) ? -1 : undefined"
                :title="`New chat with ${group.agent.name}`"
                :aria-label="`New chat with ${group.agent.name}`"
                @click.stop="newChat(group.agent.name)">
                <Icon
                  name="plus"
                  :size="13" />
              </button>
              <button
                class="icon-btn agentchat-menu"
                title="Agent menu"
                aria-label="Agent menu"
                @click.stop="onAgentMenu($event, group.agent)">
                …
              </button>
            </div>
            <div
              v-if="confirmDelete === group.agent.name"
              class="agentchat-confirm"
              @click.stop>
              <p class="agentchat-confirm-text">{{ deleteConfirmText(group.agent) }}</p>
              <div class="agentchat-confirm-actions">
                <button
                  type="button"
                  class="agentchat-confirm-go"
                  :disabled="deleting === group.agent.name"
                  @click.stop="deleteAgent(group.agent.name)">
                  {{ deleting === group.agent.name ? "deleting…" : "delete the home" }}
                </button>
                <button
                  type="button"
                  class="agentchat-confirm-cancel"
                  @click.stop="confirmDelete = ''">
                  cancel
                </button>
              </div>
            </div>
            <p
              v-if="rowMsg[group.agent.name]"
              class="agentchat-rowmsg">{{ rowMsg[group.agent.name] }}</p>
            <ul
              v-if="chatsShown(group.agent.name)"
              class="agentchat-chats">
              <li
                v-if="group.chats.length === 0"
                class="agentchat-nochats">no chats yet</li>
              <template v-else>
                <li
                  v-for="c in visibleChats(group)"
                  :key="c.id"
                  class="agentchat-chat"
                  :class="{ active: c.id === activeId, archived: c.archived, pinned: c.pinned }"
                  :data-session="c.id"
                  :aria-describedby="hoverDescLink(c)"
                  @click="openChat(c.id)"
                  @contextmenu="onChatMenu($event, c, group.agent.name)"
                  @mouseenter="showHover(c.id, $event)"
                  @mouseleave="clearHover(c.id)"
                  @focusin="showHover(c.id, $event)"
                  @focusout="clearHover(c.id)">
                  <button
                    class="agentchat-pin"
                    :class="{ pinned: c.pinned }"
                    :aria-label="c.pinned ? 'Unpin session' : 'Pin session'"
                    :title="c.pinned ? 'Unpin session' : 'Pin session'"
                    @click.stop="togglePin(c, group.agent.name)">
                    <Icon
                      name="star"
                      :size="12" />
                  </button>
                  <input
                    v-if="renamingId === c.id"
                    class="agentchat-rename"
                    aria-label="Rename session"
                    v-model="renameDraft"
                    autofocus
                    @click.stop
                    @keyup.enter="commitRename(c, group.agent.name)"
                    @keyup.esc="renamingId = ''"
                    @blur="commitRename(c, group.agent.name)" />
                  <span
                    v-else
                    class="agentchat-chat-title">{{ chatTitle(c) }}</span>
                  <button
                    class="agentchat-archive"
                    :aria-label="c.archived ? 'Unarchive session' : 'Archive session'"
                    :title="c.archived ? 'Unarchive session' : 'Archive session'"
                    @click.stop="toggleArchive(c, group.agent.name)">
                    <Icon
                      :name="c.archived ? 'unarchive' : 'archive'"
                      :size="12" />
                  </button>
                  <span
                    v-if="chatAge(c)"
                    class="agentchat-chat-time">{{ chatAge(c) }}</span>
                  <span
                    v-if="hoverId === c.id && chatDescription(c)"
                    :id="hoverDescId(c)"
                    class="agentchat-chat-hover"
                    :class="{ above: hoverAbove }"
                    role="tooltip">{{ chatDescription(c) }}</span>
                </li>
                <li
                  v-if="hasMoreChats(group)"
                  class="agentchat-more-row">
                  <button
                    class="agentchat-more"
                    @click.stop="showMore(group.agent.name)">
                    Show 5 more
                  </button>
                </li>
                <li
                  v-if="hasLessChats(group)"
                  class="agentchat-more-row">
                  <button
                    class="agentchat-more"
                    @click.stop="showLess(group.agent.name)">
                    Show 5 less
                  </button>
                </li>
              </template>
            </ul>
          </li>
        </template>
        <li
          v-if="archivedChats.length > 0"
          class="agentchat-archived-toggle-row">
          <button
            type="button"
            class="agentchat-archived-toggle"
            :aria-expanded="archivedShown"
            @click.stop="toggleArchived">
            Show archived chats ({{ archivedChats.length }})
          </button>
        </li>
        <li
          v-if="archivedShown && archivedChats.length > 0"
          class="agentchat-archived">
          <div class="agentchat-archived-head">Archived</div>
          <ul class="agentchat-chats">
            <li
              v-for="c in archivedChats"
              :key="c.id"
              class="agentchat-chat agentchat-archived-row"
              :class="{ active: c.id === activeId, archived: true, pinned: c.pinned }"
              :data-session="c.id"
              :aria-describedby="hoverDescLink(c)"
              @click="openChat(c.id)"
              @contextmenu="onChatMenu($event, c, c.agent)"
              @mouseenter="showHover(c.id, $event)"
              @mouseleave="clearHover(c.id)"
              @focusin="showHover(c.id, $event)"
              @focusout="clearHover(c.id)">
              <button
                class="agentchat-pin"
                :class="{ pinned: c.pinned }"
                :aria-label="c.pinned ? 'Unpin session' : 'Pin session'"
                :title="c.pinned ? 'Unpin session' : 'Pin session'"
                @click.stop="togglePin(c, c.agent)">
                <Icon
                  name="star"
                  :size="12" />
              </button>
              <span
                class="agentchat-chat-title">{{ chatTitle(c) }}</span>
              <span class="agentchat-chat-agent">{{ c.agent }}</span>
              <button
                class="agentchat-archive"
                aria-label="Unarchive session"
                title="Unarchive session"
                @click.stop="toggleArchive(c, c.agent)">
                <Icon
                  name="unarchive"
                  :size="12" />
              </button>
              <span
                v-if="chatAge(c)"
                class="agentchat-chat-time">{{ chatAge(c) }}</span>
              <span
                v-if="hoverId === c.id && chatDescription(c)"
                :id="hoverDescId(c)"
                class="agentchat-chat-hover"
                :class="{ above: hoverAbove }"
                role="tooltip">{{ chatDescription(c) }}</span>
            </li>
          </ul>
        </li>
      </template>
    </ul>
  </div>
</template>

<script setup lang="ts">
  import { computed, onMounted, onUnmounted, reactive, ref, watch } from "vue";
  import Icon from "~/components/ui/Icon.vue";
  import TabBand from "~/components/ui/TabBand.vue";
  import { copyText } from "~/composables/clipboard";
  import { emitLocalToast } from "~/composables/canvas";
  import { openContextMenu, type ContextMenuEntry } from "~/composables/contextMenu";
  import {
    archiveSession,
    commitSessionRename,
    createRenderScheduler,
    exportSessionUrl,
    pinSession,
    renameSession,
    searchSessions,
    SESSION_SEARCH_DEBOUNCE_MS,
    stopSessionRun,
  } from "~/composables/omega";
  import type { Session } from "~/composables/omega";
  import {
    AGENT_FORM_OPEN_EVENT,
    AGENTS_CHANGED_EVENT,
    SESSION_DESCRIPTION_EVENT,
    SESSION_TITLE_EVENT,
    agentActingModeLabel,
    agentActingModeOf,
    agentChatRows,
    agentChatsHaveLess,
    agentChatsHaveMore,
    agentDeleteConfirm,
    agentDescriptionText,
    agentSessionDescription,
    agentSessionTitle,
    applySessionDescription,
    applySessionTitle,
    archivedAgentChats,
    DefaultAgentName,
    mainAgentChatRows,
    orderAgentChatGroups,
    pinnedAgentChats,
    visibleAgentChats,
    type ActingMode,
    type AgentChatGroup,
    type AgentChatRow,
    type OmegaAgent,
    type OmegaAgentSession,
    type PinnedAgentChat,
    agentActivityText,
  } from "../../agents/ui/agentsRows";
  import { agentMenuItems } from "../../agents/ui/agentMenu";
  import { rowStatus, type OmegaWakeRow } from "../../agents/ui/wakeRows";
  import { PANEL_JSON_HEADERS, readPanelJSON } from "../../agents/ui/panelJson";
  import { sessionEmptyMenuItems, sessionMenuItems } from "./sessionMenu";

  const props = defineProps<{
    sessions: Session[];
    activeId: string | null;
    streamingIds: ReadonlySet<string>;
    open: boolean;
    draftFocused?: boolean;
    /** the store module is off: the list shows the not-saved notice, never rows. */
    storeOff?: boolean;
  }>();

  const emit = defineEmits<{
    (e: "open", id: string): void;
    (e: "new"): void;
    (e: "ephemeral"): void;
    (e: "pin", id: string, pinned: boolean): void;
    (e: "archive", id: string, archived: boolean): void;
    (e: "branch", id: string): void;
    (e: "rename", id: string, label: string): void;
    (e: "remove", id: string): void;
  }>();

  const agents = ref<OmegaAgent[]>([]);
  const roster = ref<OmegaWakeRow[]>([]);
  const agentChats = reactive<Record<string, OmegaAgentSession[]>>({});
  const loading = ref(false);
  const loaded = ref(false);
  const loadError = ref("");
  const notice = ref("");
  const rowMsg = reactive<Record<string, string>>({});
  const creatingFor = ref("");
  const confirmDelete = ref("");
  const deleting = ref("");

  // optimistic flags for the named agent's own rows (the shell's sessions list cannot echo them back)
  interface ChatOverride {
    pinned?: boolean;
    archived?: boolean;
    label?: string;
  }
  const overrides = reactive<Record<string, ChatOverride>>({});

  function applyOverride(row: AgentChatRow): AgentChatRow {
    const o = overrides[row.id];
    if (!o) return row;
    return {
      ...row,
      ...(o.label !== undefined ? { label: o.label } : {}),
      ...(o.pinned !== undefined ? { pinned: o.pinned } : {}),
      ...(o.archived !== undefined ? { archived: o.archived } : {}),
    };
  }

  function chatsFor(name: string): AgentChatRow[] {
    const rows =
      name === DefaultAgentName
        ? mainAgentChatRows(props.sessions)
        : agentChatRows(agentChats[name] ?? [], props.sessions);
    return rows.map(applyOverride);
  }

  /** the roster row's acting mode, or null until the agent list loads. */
  function agentActingModeByName(name: string): ActingMode | null {
    const row = agents.value.find((a) => a.name === name);
    return row ? agentActingModeOf(row) : null;
  }

  const orderedGroups = computed<AgentChatGroup[]>(() =>
    orderAgentChatGroups(
      agents.value.map((agent) => ({ agent, chats: chatsFor(agent.name) })),
    ),
  );

  /** a pinned chat stands in the top group only: every agent's pinned rows, newest first. */
  const pinnedChats = computed<PinnedAgentChat[]>(() => {
    const rows = pinnedAgentChats(orderedGroups.value);
    const hits = hitIds.value;
    if (hits === null) return rows;
    const wanted = new Set(hits);
    return rows.filter((c) => wanted.has(c.id));
  });

  const groups = computed<AgentChatGroup[]>(() => {
    const hits = hitIds.value;
    const wanted = hits === null ? null : new Set(hits);
    return orderedGroups.value
      .map((g) => ({
        agent: g.agent,
        chats: g.chats.filter(
          (c) => !c.pinned && !c.archived && (wanted === null || wanted.has(c.id)),
        ),
      }))
      .filter((g) => wanted === null || g.chats.length > 0);
  });

  /** the archived chats across every agent, newest first; shown only behind the toggle line. */
  const archivedChats = computed<PinnedAgentChat[]>(() => {
    const rows = archivedAgentChats(orderedGroups.value);
    const hits = hitIds.value;
    if (hits === null) return rows;
    const wanted = new Set(hits);
    return rows.filter((c) => wanted.has(c.id));
  });
  const archivedShown = ref(false);
  function toggleArchived(): void {
    archivedShown.value = !archivedShown.value;
  }

  /** a search forces the Pinned group open; otherwise its own arrow decides. */
  const pinnedOpen = ref(true);
  const pinnedShown = computed(() => pinnedOpen.value || hitIds.value !== null);
  function togglePinned(): void {
    pinnedOpen.value = !pinnedOpen.value;
  }

  // the band search: the debounced FTS read the old chats list ran, narrowed onto the rows
  // the store still holds (hitIds null = no active search).
  const query = ref("");
  const hitIds = ref<string[] | null>(null);
  let searchSeq = 0;
  const searchScheduler = createRenderScheduler(
    (q) => void runSearch(q),
    SESSION_SEARCH_DEBOUNCE_MS,
  );
  async function runSearch(q: string): Promise<void> {
    const seq = ++searchSeq;
    try {
      const hits = await searchSessions(q);
      if (seq === searchSeq) hitIds.value = hits.map((h) => h.id);
    } catch {
      if (seq === searchSeq) hitIds.value = null;
    }
  }
  watch(query, (q) => {
    const term = q.trim();
    if (!term) {
      searchSeq++;
      searchScheduler.cancel();
      hitIds.value = null;
      return;
    }
    searchScheduler.schedule(term);
  });

  // the band stacks its search row below the title when the list narrows: measured on the
  // list's own box, never a breakpoint guess.
  const BAND_STACK_PX = 190;
  const rootEl = ref<HTMLElement | null>(null);
  const stacked = ref(false);
  let bandObserver: ResizeObserver | null = null;

  // the agent owning the chat that is open: the main list rows carry no agent, so they sit under main
  const activeAgent = computed<string>(() => {
    const id = props.activeId;
    if (!id) return "";
    if (props.sessions.some((s) => s.id === id)) return DefaultAgentName;
    for (const [name, rows] of Object.entries(agentChats)) {
      if (rows.some((s) => s.id === id)) return name;
    }
    return "";
  });

  const opened = ref<string[]>([]);
  function isOpen(name: string): boolean {
    return name === activeAgent.value || opened.value.includes(name);
  }
  /** a search shows the matching groups' chats even under a closed agent; a cleared query
   *  falls back to the agent's own open state. */
  function chatsShown(name: string): boolean {
    return hitIds.value !== null || isOpen(name);
  }
  function toggleAgent(name: string): void {
    // the agent of the open chat is always open
    if (name === activeAgent.value) return;
    const next = new Set(opened.value);
    if (next.has(name)) next.delete(name);
    else next.add(name);
    opened.value = [...next];
  }
  watch(
    activeAgent,
    (name) => {
      if (name) opened.value = [name];
    },
    { immediate: true },
  );

  const pagesByAgent = reactive<Record<string, number>>({});
  function pagesOf(name: string): number {
    return pagesByAgent[name] ?? 1;
  }
  function visibleChats(group: AgentChatGroup): AgentChatRow[] {
    return visibleAgentChats(group.chats, pagesOf(group.agent.name));
  }
  function hasMoreChats(group: AgentChatGroup): boolean {
    return agentChatsHaveMore(group.chats, pagesOf(group.agent.name));
  }
  function hasLessChats(group: AgentChatGroup): boolean {
    return agentChatsHaveLess(group.chats, pagesOf(group.agent.name));
  }
  function showMore(name: string): void {
    pagesByAgent[name] = pagesOf(name) + 1;
  }
  function showLess(name: string): void {
    pagesByAgent[name] = Math.max(1, pagesOf(name) - 1);
  }

  function openChat(id: string): void {
    if (!id) return;
    emit("open", id);
  }

  /** the agent's newest visible chat, pinned or not; a group with no visible chat starts one. */
  function openAgentChat(name: string): void {
    const chats = orderedGroups.value.find((g) => g.agent.name === name)?.chats ?? [];
    const newest = chats.find((c) => !c.archived);
    if (newest) openChat(newest.id);
    else void newChat(name);
  }

  /** the row is the keyboard door to the newest chat; its own buttons keep their keys. */
  function onAgentRowKey(e: KeyboardEvent, name: string): void {
    if ((e.target as HTMLElement | null)?.closest?.("button")) return;
    openAgentChat(name);
  }

  function chatTitle(c: AgentChatRow): string {
    return agentSessionTitle({ id: c.id, label: c.label });
  }

  /** the chat's short description, "" until one is made: the row's hover bubble reads it. */
  function chatDescription(c: AgentChatRow): string {
    return agentSessionDescription({ description: c.description });
  }

  // the row under the resting mouse or the focus: its description renders in a bubble
  // over the list, and the row points at it with aria-describedby while it shows.
  const hoverId = ref("");
  const hoverAbove = ref(false);
  // a row closer than this to the list's bottom edge flips the bubble above: the scroll
  // container clips anything below it.
  const HOVER_FLIP_PX = 72;
  function hoverDescId(c: AgentChatRow): string {
    return `agentchat-chat-desc-${c.id}`;
  }
  function hoverDescLink(c: AgentChatRow): string | undefined {
    return hoverId.value === c.id && chatDescription(c) ? hoverDescId(c) : undefined;
  }
  function showHover(id: string, ev?: Event): void {
    hoverId.value = id;
    hoverAbove.value = false;
    const row = (ev?.currentTarget as HTMLElement | null) ?? null;
    const list = row?.closest?.(".agentchat-list") as HTMLElement | null;
    if (!row || !list) return;
    const clearance = list.getBoundingClientRect().bottom - row.getBoundingClientRect().bottom;
    hoverAbove.value = clearance < HOVER_FLIP_PX;
  }
  function clearHover(id: string): void {
    if (hoverId.value !== id) return;
    hoverId.value = "";
    hoverAbove.value = false;
  }

  /** the new-conversation dim: the main agent's plus is the left bar's new-chat door, and
   *  while the draft conversation has the focus it dims instead of duplicating the tab. */
  function plusDimmed(name: string): boolean {
    return !!props.draftFocused && name === DefaultAgentName;
  }
  function chatAge(c: AgentChatRow): string {
    return agentActivityText(c.updated_at ?? c.created_at);
  }
  function deleteConfirmText(a: OmegaAgent): string {
    return agentDeleteConfirm(a.name, a.session_count);
  }

  function rosterOf(name: string): OmegaWakeRow | null {
    return roster.value.find((r) => r.name === name) ?? null;
  }
  function isAwake(name: string): boolean {
    const r = rosterOf(name);
    return !!r && rowStatus(r) !== "sleeping";
  }

  function openAgentForm(name: string): void {
    window.dispatchEvent(new CustomEvent(AGENT_FORM_OPEN_EVENT, { detail: { name } }));
  }

  function rowMenuFor(a: OmegaAgent): ContextMenuEntry[] {
    return agentMenuItems(
      { name: a.name, deletable: a.name !== DefaultAgentName, awake: isAwake(a.name) },
      {
        edit: () => openAgentForm(a.name),
        stop: () => void sleepAgent(a.name),
        remove: () => {
          confirmDelete.value = a.name;
        },
      },
    );
  }

  function onAgentMenu(e: MouseEvent, a: OmegaAgent): void {
    e.preventDefault();
    e.stopPropagation();
    void openContextMenu(e.clientX, e.clientY, rowMenuFor(a));
  }

  async function newChat(name: string): Promise<void> {
    if (name === DefaultAgentName) {
      emit("new");
      return;
    }
    if (creatingFor.value) return;
    creatingFor.value = name;
    notice.value = "";
    try {
      const path = `/agents/${encodeURIComponent(name)}/sessions`;
      const res = await fetch(path, {
        method: "POST",
        headers: { ...PANEL_JSON_HEADERS, "content-type": "application/json" },
        body: "{}",
      });
      const sess = await readPanelJSON<{ id?: string }>(path, res);
      const id = sess.id ?? "";
      if (!id) throw new Error("the new chat came back without an id");
      await loadAgentChats(name);
      emit("open", id);
    } catch (e) {
      notice.value = `new chat with ${name} failed: ${e instanceof Error ? e.message : String(e)}`;
    } finally {
      creatingFor.value = "";
    }
  }

  // the New button's list: the main chat first, one row per other agent, then the ephemeral tab.
  const newMenuOpen = ref(false);
  const newMenuEl = ref<HTMLElement | null>(null);
  const otherAgents = computed(() => agents.value.filter((a) => a.name !== DefaultAgentName));
  function toggleNewMenu(): void {
    newMenuOpen.value = !newMenuOpen.value;
  }
  function closeNewMenu(): void {
    newMenuOpen.value = false;
  }
  function pickNew(name: string): void {
    closeNewMenu();
    void newChat(name);
  }
  function pickEphemeral(): void {
    closeNewMenu();
    emit("ephemeral");
  }
  function onNewMenuKey(e: KeyboardEvent): void {
    if (e.key === "Escape") closeNewMenu();
  }
  function onNewMenuOutside(e: MouseEvent): void {
    if (!newMenuOpen.value) return;
    const target = e.target as Node | null;
    if (target && newMenuEl.value?.contains(target)) return;
    closeNewMenu();
  }

  async function loadRoster(): Promise<void> {
    try {
      const res = await fetch("/agents/roster", { headers: PANEL_JSON_HEADERS });
      const rows = await readPanelJSON<OmegaWakeRow[]>("/agents/roster", res);
      roster.value = Array.isArray(rows) ? rows : [];
    } catch {
      roster.value = [];
    }
  }

  async function loadAgentChats(name: string): Promise<void> {
    if (name === DefaultAgentName) return;
    const path = `/agents/${encodeURIComponent(name)}/sessions`;
    try {
      const res = await fetch(path, { headers: PANEL_JSON_HEADERS });
      const rows = await readPanelJSON<OmegaAgentSession[]>(path, res);
      agentChats[name] = Array.isArray(rows) ? rows : [];
    } catch (e) {
      // the last known rows stay: a failed read must not read as an agent without chats
      rowMsg[name] = `chats failed to load: ${e instanceof Error ? e.message : String(e)}`;
    }
  }

  async function load(quiet = false): Promise<void> {
    if (props.storeOff) {
      loaded.value = true;
      return;
    }
    if (!quiet) loading.value = true;
    loadError.value = "";
    try {
      const res = await fetch("/agents", { headers: PANEL_JSON_HEADERS });
      const rows = await readPanelJSON<OmegaAgent[]>("/agents", res);
      agents.value = Array.isArray(rows) ? rows : [];
      await Promise.all([
        loadRoster(),
        ...agents.value
          .filter((a) => a.name !== DefaultAgentName)
          .map((a) => loadAgentChats(a.name)),
      ]);
    } catch (e) {
      loadError.value = e instanceof Error ? e.message : String(e);
    } finally {
      loading.value = false;
      loaded.value = true;
    }
  }

  async function sleepAgent(name: string): Promise<void> {
    try {
      const path = `/agents/${encodeURIComponent(name)}/sleep`;
      const res = await fetch(path, { method: "POST", headers: PANEL_JSON_HEADERS });
      if (!res.ok) throw new Error(`sleep ${name} answered ${res.status}`);
    } catch (e) {
      rowMsg[name] = `sleep failed: ${e instanceof Error ? e.message : String(e)}`;
      return;
    }
    rowMsg[name] = "sleep sent";
    await loadRoster();
  }

  function agentSessionReceipt(n?: number): string {
    if (!Number.isFinite(n) || (n ?? 0) <= 0) return "no sessions were stored";
    return n === 1 ? "1 session went with it" : `${n} sessions went with it`;
  }

  async function deleteAgent(name: string): Promise<void> {
    if (deleting.value) return;
    deleting.value = name;
    rowMsg[name] = "";
    try {
      const path = `/agents/${encodeURIComponent(name)}`;
      const res = await fetch(path, { method: "DELETE", headers: PANEL_JSON_HEADERS });
      const receipt = await readPanelJSON<{ sessions?: number }>(path, res);
      confirmDelete.value = "";
      delete agentChats[name];
      await load();
      notice.value = `deleted ${name}'s home - ${agentSessionReceipt(receipt.sessions)}`;
      window.dispatchEvent(new CustomEvent(AGENTS_CHANGED_EVENT));
    } catch (e) {
      rowMsg[name] = e instanceof Error ? e.message : String(e);
    } finally {
      deleting.value = "";
    }
  }

  async function togglePin(c: AgentChatRow, agent: string): Promise<void> {
    const target = !c.pinned;
    if (agent === DefaultAgentName) {
      emit("pin", c.id, target);
      return;
    }
    // the shell's sessions list holds only main rows; a named row flips here and reverts on a refused PATCH
    overrides[c.id] = { ...overrides[c.id], pinned: target };
    try {
      await pinSession(c.id, target);
    } catch (e) {
      overrides[c.id] = { ...overrides[c.id], pinned: !target };
      rowMsg[agent] = `pin failed: ${e instanceof Error ? e.message : String(e)}`;
    }
  }

  async function toggleArchive(c: AgentChatRow, agent: string): Promise<void> {
    const target = !c.archived;
    if (agent === DefaultAgentName) {
      emit("archive", c.id, target);
      return;
    }
    overrides[c.id] = { ...overrides[c.id], archived: target };
    try {
      await archiveSession(c.id, target);
    } catch (e) {
      overrides[c.id] = { ...overrides[c.id], archived: !target };
      rowMsg[agent] = `archive failed: ${e instanceof Error ? e.message : String(e)}`;
    }
  }

  const renamingId = ref("");
  const renameDraft = ref("");
  function startRename(c: AgentChatRow): void {
    renamingId.value = c.id;
    renameDraft.value = c.label || "";
  }
  async function commitRename(c: AgentChatRow, agent: string): Promise<void> {
    if (renamingId.value !== c.id) return;
    renamingId.value = "";
    const label = commitSessionRename(renameDraft.value, c.label);
    if (label === null) return;
    if (agent === DefaultAgentName) {
      emit("rename", c.id, label);
      return;
    }
    overrides[c.id] = { ...overrides[c.id], label };
    try {
      await renameSession(c.id, label);
      // the shell's pushed-title map follows the manual rename too
      window.dispatchEvent(
        new CustomEvent(SESSION_TITLE_EVENT, { detail: { id: c.id, title: label } }),
      );
    } catch (e) {
      overrides[c.id] = { ...overrides[c.id], label: c.label };
      rowMsg[agent] = `rename failed: ${e instanceof Error ? e.message : String(e)}`;
    }
  }

  async function copySessionId(id: string): Promise<void> {
    const ok = await copyText(id);
    emitLocalToast({
      id: 0,
      kind: "chat",
      source_id: "session-copy",
      title: ok ? `copied session id ${id}` : "copy failed - clipboard unavailable",
      verdict: ok ? "ok" : "failed",
      created_at: new Date().toISOString(),
      read: true,
    });
  }

  function exportSession(id: string): void {
    const a = document.createElement("a");
    a.href = exportSessionUrl(id);
    a.download = id + ".jsonl";
    a.rel = "noopener";
    document.body.appendChild(a);
    a.click();
    a.remove();
  }

  async function stopSession(id: string): Promise<void> {
    try {
      await stopSessionRun(id);
    } catch (e) {
      emitLocalToast({
        id: 0,
        kind: "chat",
        source_id: "session-stop",
        title: `stop failed: ${e instanceof Error ? e.message : String(e)}`,
        verdict: "failed",
        created_at: new Date().toISOString(),
        read: true,
      });
    }
  }

  function onChatMenu(e: MouseEvent, c: AgentChatRow, agent: string): void {
    e.preventDefault();
    e.stopPropagation();
    void openContextMenu(
      e.clientX,
      e.clientY,
      sessionMenuItems(
        { id: c.id, running: props.streamingIds.has(c.id) || !!c.running, archived: !!c.archived },
        {
          rename: () => startRename(c),
          branch: () => emit("branch", c.id),
          exportSession: () => exportSession(c.id),
          copyId: () => void copySessionId(c.id),
          archive: () => toggleArchive(c, agent),
          remove: () => emit("remove", c.id),
          stop: () => void stopSession(c.id),
        },
      ),
    );
  }

  // the empty space's right-click: inside the list, off every row and control, three rows -
  // the agents' create form, the sidebar's own new-chat intent, and the ephemeral chat.
  function onListMenu(e: MouseEvent): void {
    const target = e.target as Element | null;
    if (!target?.closest?.(".agentchat-list")) return;
    if (
      target.closest(
        ".agentchat-pinned, .agentchat-archived, .agentchat-agent, .agentchat-chat, button, input, a, .sessions-off",
      )
    )
      return;
    e.preventDefault();
    void openContextMenu(
      e.clientX,
      e.clientY,
      sessionEmptyMenuItems({
        newAgent: () => openAgentForm(""),
        newSession: () => emit("new"),
        ephemeral: () => emit("ephemeral"),
      }),
    );
  }

  function onAgentsChanged(): void {
    void load(true);
  }

  // the shell's title push: an agent home's session rows are loaded here, so the row takes
  // the arrived title in place, with no second load. The main agent's rows come from the
  // shell's own sessions list, already updated by the same frame.
  function onSessionTitle(e: Event): void {
    const d = (e as CustomEvent).detail as { id?: unknown; title?: unknown } | null;
    const id = typeof d?.id === "string" ? d.id : "";
    const title = typeof d?.title === "string" ? d.title.trim() : "";
    if (!id || !title) return;
    for (const name of Object.keys(agentChats)) {
      agentChats[name] = applySessionTitle(agentChats[name], id, title);
    }
  }

  // the shell's description push: an agent home's rows take the arrived description in
  // place, no second load; the main agent's rows come from the shell's own sessions list.
  function onSessionDescription(e: Event): void {
    const d = (e as CustomEvent).detail as { id?: unknown; description?: unknown } | null;
    const id = typeof d?.id === "string" ? d.id : "";
    const description = typeof d?.description === "string" ? d.description.trim() : "";
    if (!id || !description) return;
    for (const name of Object.keys(agentChats)) {
      agentChats[name] = applySessionDescription(agentChats[name], id, description);
    }
  }

  onMounted(() => {
    window.addEventListener(AGENTS_CHANGED_EVENT, onAgentsChanged);
    window.addEventListener(SESSION_TITLE_EVENT, onSessionTitle);
    window.addEventListener(SESSION_DESCRIPTION_EVENT, onSessionDescription);
    document.addEventListener("keydown", onNewMenuKey);
    document.addEventListener("click", onNewMenuOutside);
    if (!props.storeOff) void load();
    else loaded.value = true;
    const node = rootEl.value;
    if (!node || typeof ResizeObserver === "undefined") return;
    bandObserver = new ResizeObserver((entries) => {
      const pending = entries
        .map((e) => [e.target as HTMLElement, Math.round(e.contentRect.width)] as const)
        .filter(([, w]) => w > 0); // unmounted measure noise never flips the class
      if (pending.length === 0) return;
      requestAnimationFrame(() => {
        for (const [n, w] of pending) {
          if (rootEl.value === n) stacked.value = w < BAND_STACK_PX;
        }
      });
    });
    bandObserver.observe(node);
    const w = node.clientWidth;
    if (w > 0) stacked.value = w < BAND_STACK_PX;
  });
  onUnmounted(() => {
    window.removeEventListener(AGENTS_CHANGED_EVENT, onAgentsChanged);
    window.removeEventListener(SESSION_TITLE_EVENT, onSessionTitle);
    window.removeEventListener(SESSION_DESCRIPTION_EVENT, onSessionDescription);
    document.removeEventListener("keydown", onNewMenuKey);
    document.removeEventListener("click", onNewMenuOutside);
    bandObserver?.disconnect();
    bandObserver = null;
    searchScheduler.cancel();
  });
  watch(
    () => props.storeOff,
    (off) => {
      if (!off) void load(true);
    },
  );
</script>

<style scoped>
  .agentchat {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-height: 0;
    min-width: 0;
  }
  /* the narrow stack: below the drag wall the search drops under the title, full width
     (the shared 128px seat loses to the wrapper's 100%). */
  .agentchat.stacked :deep(.tab-band) {
    flex-wrap: wrap;
    row-gap: 4px;
    padding-bottom: 4px;
  }
  .agentchat.stacked :deep(.tab-band-actions) {
    width: 100%;
  }
  .agentchat.stacked .band-search {
    width: 100%;
  }
  .agentchat-list {
    list-style: none;
    margin: 0;
    padding: 4px 8px 12px;
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    overflow-x: hidden;
  }
  .agentchat-row {
    display: flex;
    align-items: center;
    gap: 4px;
    min-height: 28px;
    padding: 4px;
    border-radius: 6px;
    cursor: pointer;
  }
  .agentchat-row:hover {
    background: var(--z1-raised);
  }
  .agentchat-chevron {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 16px;
    padding: 0;
    background: none;
    border: 0;
    color: var(--text-dim);
    cursor: pointer;
  }
  .agentchat-chevron-icon {
    transition: transform 0.12s ease;
  }
  .agentchat-chevron-icon.open {
    transform: rotate(180deg);
  }
  .agentchat-name {
    flex: none;
    max-width: 50%;
    font-size: 12px;
    font-weight: 600;
    color: var(--text);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .agentchat-main-badge {
    flex: none;
    background: var(--z2);
    border-radius: 4px;
    color: var(--text-dim);
    font-size: 9px;
    letter-spacing: 0.04em;
    padding: 1px 5px;
    text-transform: lowercase;
  }
  .agentchat-acting {
    flex: none;
    background: var(--z2);
    border-radius: 4px;
    color: var(--text-dim);
    font-size: 9px;
    letter-spacing: 0.04em;
    padding: 1px 5px;
    text-transform: lowercase;
  }
  .agentchat-desc {
    flex: 1;
    min-width: 0;
    font-size: 10.5px;
    color: var(--text-dim);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .agentchat-plus,
  .agentchat-menu {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    min-width: 20px;
    padding: 2px 4px;
    background: none;
    border: 0;
    border-radius: 4px;
    color: var(--text-dim);
    font: inherit;
    line-height: 1;
    cursor: pointer;
  }
  .agentchat-plus:hover,
  .agentchat-menu:hover {
    background: var(--z2);
    color: var(--text);
  }
  /* the plus waits for the row's hover so the closed row reads as a name, not a toolbar. */
  .agentchat-plus {
    opacity: 0;
    transition: opacity 0.12s ease;
  }
  .agentchat-row:hover .agentchat-plus,
  .agentchat-row:focus-within .agentchat-plus {
    opacity: 1;
  }
  .agentchat-row:hover .agentchat-plus.door-dimmed,
  .agentchat-row:focus-within .agentchat-plus.door-dimmed {
    opacity: 0.4;
  }
  .agentchat-pinned-head {
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 4px 6px 2px;
    font-size: 10.5px;
    font-weight: 600;
    color: var(--text-dim);
  }
  .agentchat-archived-head {
    padding: 4px 6px 2px;
    font-size: 10.5px;
    font-weight: 600;
    color: var(--text-dim);
  }
  .agentchat-archived-toggle-row {
    padding: 2px 6px;
  }
  .agentchat-archived-toggle {
    background: none;
    border: 0;
    color: var(--text-dim);
    font: inherit;
    font-size: 11px;
    padding: 2px 0;
    text-decoration: underline dotted;
    cursor: pointer;
  }
  .agentchat-archived-toggle:hover {
    color: var(--text);
  }
  .agentchat-newbar {
    position: relative;
    flex: none;
    display: flex;
    gap: 4px;
    padding: 4px 8px 0;
  }
  .agentchat-new {
    flex: 1;
    min-width: 0;
    padding: 4px 8px;
    background: var(--z1-raised);
    border: 1px solid var(--stroke);
    border-radius: 6px;
    color: var(--text);
    font: inherit;
    font-size: 12px;
    font-weight: 600;
    cursor: pointer;
  }
  .agentchat-new:hover {
    background: var(--z2);
  }
  .agentchat-new-caret {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 22px;
    padding: 0;
    background: var(--z1-raised);
    border: 1px solid var(--stroke);
    border-radius: 6px;
    color: var(--text-dim);
    cursor: pointer;
  }
  .agentchat-new-caret:hover {
    background: var(--z2);
    color: var(--text);
  }
  .agentchat-newmenu {
    position: absolute;
    top: 100%;
    left: 8px;
    right: 8px;
    z-index: 20;
    list-style: none;
    margin: 4px 0 0;
    padding: 4px;
    background: var(--z1-raised);
    border: 1px solid var(--stroke);
    border-radius: 6px;
    box-shadow: var(--shadow-2);
  }
  .agentchat-newmenu-item {
    display: block;
    width: 100%;
    padding: 4px 6px;
    background: none;
    border: 0;
    border-radius: 4px;
    color: var(--text);
    font: inherit;
    font-size: 11.5px;
    text-align: left;
    cursor: pointer;
  }
  .agentchat-newmenu-item:hover {
    background: var(--z2);
  }
  .agentchat-chats {
    list-style: none;
    margin: 0 0 4px 14px;
    padding: 0;
  }
  .agentchat-chat {
    position: relative;
    display: flex;
    align-items: center;
    gap: 5px;
    min-height: 24px;
    padding: 3px 6px;
    border-radius: 6px;
    cursor: pointer;
  }
  /* the description bubble under the row while the mouse rests on it: the chat is
     found by what it was about without opening it. */
  .agentchat-chat-hover {
    position: absolute;
    left: 8px;
    right: 8px;
    top: calc(100% + 2px);
    z-index: 20;
    padding: 4px 8px;
    border: 1px solid var(--stroke);
    border-radius: 6px;
    background: var(--z1-raised);
    color: var(--text);
    font-size: 11px;
    line-height: 1.35;
    white-space: normal;
    pointer-events: none;
    box-shadow: var(--shadow-1);
  }
  /* a row near the list's bottom edge flips the bubble above it: the scroll container
     clips anything below the last row. */
  .agentchat-chat-hover.above {
    top: auto;
    bottom: calc(100% + 2px);
  }
  .agentchat-chat:hover,
  .agentchat-chat.active {
    background: var(--z1-raised);
  }
  .agentchat-chat.active .agentchat-chat-title {
    color: var(--accent);
  }
  .agentchat-chat.archived .agentchat-chat-title {
    color: var(--text-dim);
    font-style: italic;
  }
  .agentchat-pin,
  .agentchat-archive {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    padding: 0 2px;
    background: none;
    border: 0;
    color: var(--text-dim);
    cursor: pointer;
  }
  .agentchat-pin.pinned {
    color: var(--accent);
  }
  .agentchat-archive:hover {
    color: var(--text);
  }
  .agentchat-chat-title {
    flex: 1;
    min-width: 0;
    font-size: 11.5px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .agentchat-rename {
    flex: 1;
    min-width: 0;
    font: inherit;
    font-size: 11.5px;
    color: var(--text);
    background: var(--z1-raised);
    border: 1px solid var(--stroke);
    border-radius: 4px;
    padding: 1px 4px;
  }
  .agentchat-chat-agent {
    flex: none;
    max-width: 35%;
    font-size: 10px;
    color: var(--text-dim);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .agentchat-chat-time {
    flex: none;
    font-size: 10px;
    color: var(--text-dim);
  }
  .agentchat-more-row {
    padding: 2px 6px;
  }
  .agentchat-more {
    background: none;
    border: 0;
    color: var(--text-dim);
    font: inherit;
    font-size: 11px;
    padding: 2px 0;
    text-decoration: underline dotted;
    cursor: pointer;
  }
  .agentchat-more:hover {
    color: var(--text);
  }
  .agentchat-nochats,
  .agentchat-status,
  .agentchat-notice,
  .agentchat-empty {
    padding: 4px 8px;
    font-size: 11px;
    color: var(--text-dim);
  }
  /* the store-off notice takes the list's place: one dim line, no row affordance. */
  .sessions-off {
    margin: 8px 4px;
    padding: 0 0 0 4px;
    min-height: 0;
    cursor: default;
    font-size: 11.5px;
    color: var(--text-dim);
  }
  .agentchat-confirm {
    margin: 4px 0 6px 14px;
    padding: 6px;
    border: 1px solid var(--stroke);
    border-radius: 6px;
  }
  .agentchat-confirm-text {
    margin: 0 0 4px;
    font-size: 10.5px;
    color: var(--err);
  }
  .agentchat-confirm-actions {
    display: flex;
    gap: 6px;
  }
  .agentchat-confirm-go {
    background: none;
    border: 1px solid var(--err);
    border-radius: 6px;
    color: var(--err);
    font: inherit;
    font-size: 10px;
    padding: 3px 10px;
    cursor: pointer;
  }
  .agentchat-confirm-cancel {
    background: none;
    border: 1px solid var(--stroke);
    border-radius: 6px;
    color: var(--text-dim);
    font: inherit;
    font-size: 10px;
    padding: 3px 10px;
    cursor: pointer;
  }
  .agentchat-rowmsg {
    margin: 0 0 4px 14px;
    font-size: 10px;
    color: var(--text-dim);
  }
</style>
