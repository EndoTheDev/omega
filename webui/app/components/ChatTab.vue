<template>
  <main class="chat pane">
    <!--
      wrap owns the pill's absolute placement AND the vertical stack: the column keeps the
      scrollport full-pane-width and parks the activity/status line below it, above the
      composer. ONE scrollport, always: the live pin is a STICKY row, and the append follow
      is gated on the pinned flag.
    -->
    <div class="messages-wrap">
      <div
        class="messages"
        :class="{ stacked: appearance === 'stacked' }"
        ref="messagesEl"
        @scroll="onScroll"
        @contextmenu="onChatContextMenu">
        <p
          v-if="transcriptItems.length === 0"
          class="empty">
          say something to
          <span class="brand">Ωmega</span>
        </p>
        <template v-if="appearance === 'stacked'">
          <!-- a run is one block's subtree: runs never span blocks -->
          <template
            v-for="block in groupedBlocks"
            :key="blockKey(block)">
            <div
              v-if="blockDay(block)"
              class="day-divider">{{ blockDay(block) }}</div>
            <div class="msg-block">
              <template
                v-for="(entry, index) in block"
                :key="entryKey(entry)">
                <ToolGroup
                  v-if="isToolRun(entry)"
                  :items="entry.items"
                  :gate-cards="entry.items.map(gateCardForItem)"
                  :session-id="sessionId"
                  :fold-key="groupFoldKey(entry.items)"
                  :live="busy" />
                <RoundFold
                  v-else-if="isRoundFold(entry) || isRoundStep(entry)"
                  :entry="entry"
                  :session-id="sessionId" />
                <div
                  v-else-if="pinnedSlot(block, index)"
                  class="live-pin">
                  <ChatItem
                    :item="entry"
                    :gate-card="gateCardForItem(entry)"
                    :session-id="sessionId"
                    :fold-key="rowFoldKey(entry)"
                    :show-thinking="showThinking"
                    :prev-id="entryPrevId(entry)"
                    @select="onSelect"
                    @fork="onFork"
                    @quote="onQuote"
                    @continue="onContinue"
                    @edit="onEdit" />
                </div>
                <ChatItem
                  v-else
                  :item="entry"
                  :variant="variantOfItem(entry)"
                  :retryable="retryableOfItem(entry)"
                  :gate-card="gateCardForItem(entry)"
                  :session-id="sessionId"
                  :fold-key="rowFoldKey(entry)"
                  :show-thinking="showThinking"
                  :prev-id="entryPrevId(entry)"
                  @select="onSelect"
                  @fork="onFork"
                  @retry="onRetry"
                  @quote="onQuote"
                  @continue="onContinue"
                  @edit="onEdit" />
              </template>
            </div>
          </template>
        </template>
        <template v-else>
          <template
            v-for="entry in groupedTranscript"
            :key="entryKey(entry)">
            <div
              v-if="entryDay(entry)"
              class="day-divider">{{ entryDay(entry) }}</div>
            <ToolGroup
              v-if="isToolRun(entry)"
              :items="entry.items"
              :gate-cards="entry.items.map(gateCardForItem)"
              :session-id="sessionId"
              :fold-key="groupFoldKey(entry.items)"
              :live="busy" />
            <RoundFold
              v-else-if="isRoundFold(entry) || isRoundStep(entry)"
              :entry="entry"
              :session-id="sessionId" />
            <ChatItem
              v-else
              :item="entry"
              :variant="variantOfItem(entry)"
              :retryable="retryableOfItem(entry)"
              :gate-card="gateCardForItem(entry)"
              :session-id="sessionId"
              :fold-key="rowFoldKey(entry)"
              :show-thinking="showThinking"
              :prev-id="entryPrevId(entry)"
              @select="onSelect"
              @fork="onFork"
              @retry="onRetry"
              @quote="onQuote"
              @continue="onContinue"
              @edit="onEdit" />
          </template>
        </template>
        <!-- the ONE live compact block. It sits at the transcript's tail - where the durable
             compress step lands - and leaves the moment that step is in the rows, so the two
             never show together. -->
        <CompactBlock
          v-if="liveCompact"
          :key="liveCompact.id"
          :status="liveCompact.state"
          :text="liveCompact.text"
          :summary="liveCompact.summary"
          :file="liveCompact.file"
          :live="liveCompact.state === COMPACT_STATE_START"
          :final-ms="liveCompactMs" />
        <GateCard
          v-for="card in sessionGateBinding.standalone"
          :key="card.id"
          :card="card"
          :session-id="sessionId ?? undefined" />
      </div>
      <div
        v-for="row in waiting"
        :key="row.id"
        class="compact-waiting">{{ row.text }}</div>
      <div
        v-if="activityText"
        class="activity-line">{{ activityText }}</div>
      <div
        v-else-if="statusLine"
        class="status-line">{{ statusLine }}</div>
      <BandButton
        v-if="jumpPill"
        class="jump-live"
        label="jump to live"
        @click="jumpToLive">
        ⌄ live
      </BandButton>
    </div>

    <!-- the visible queue: sends parked for the live turn, in delivery order, deletable
         until the boundary takes them. A delivered row becomes an ordinary user message -
         the transcript carries no badge. -->
    <div
      v-if="queued.length"
      class="steer-queue">
      <div
        v-for="row in queued"
        :key="row.id"
        class="steer-row">
        <span class="steer-text">{{ row.content }}</span>
        <BandButton
          class="steer-del"
          label="remove from the queue"
          title="remove from the queue"
          @click="onQueueDelete(row.id)">×</BandButton>
      </div>
    </div>
    <div
      v-if="hintText"
      class="send-hint">{{ hintText }}</div>
    <div
      v-if="notSavedNotice"
      class="not-saved"
      role="status">{{ notSavedNotice }}</div>
    <div
      v-if="showResumeLine"
      class="resume-line"
      role="status">
      <span class="resume-text">{{ RESTART_CUT_LINE }}</span>
      <BandButton
        class="resume-continue"
        :label="CONTINUE_LABEL"
        :disabled="continueBusy"
        @click="onResumeContinue">{{ CONTINUE_LABEL }}</BandButton>
    </div>

    <AppComposer
      ref="composerEl"
      v-model:draft="draft"
      :model="modelValue"
      :models="models"
      :groups="groups"
      :busy="busy"
      :thinking="thinking"
      :attachments="state.attachments"
      :files="state.files"
      :fork-anchor="forkAnchor"
      :history="recallHistory"
      @clear-fork="host.setFork(stateKey, null)"
      @update:model="onModelChange"
      @update:thinking="emit('update:thinking', $event)"
      @refresh-models="emit('refresh-models')"
      @send="onSend"
      @cancel="host.cancel(stateKey)"
      @attach-files="(imgs: never[]) => host.attachFiles(stateKey, imgs)"
      @attach-file-refs="(files: File[]) => host.attachFileRefs(stateKey, files)"
      @remove-attachment="(i: number) => host.removeAttachment(stateKey, i)"
      @remove-file-attachment="(i: number) => host.removeFileAttachment(stateKey, i)"
      @attach-url="(u: string) => host.attachUrl(stateKey, u)" />

    <ModelSwitchDialog
      v-if="pendingSwitch"
      :model="pendingSwitch.value"
      :tokens="pendingSwitch.tokens"
      :window="pendingSwitch.window"
      :loss="pendingSwitch.loss"
      :busy="switchBusy"
      :error="switchError"
      :notice="switchNotice"
      @compact="chooseModelSwitch('compact')"
      @anyway="chooseModelSwitch('anyway')"
      @cancel="closeModelSwitch" />
  </main>
</template>

<script setup lang="ts">
  // ONE chat tab: the transcript renders FROM the canvas view-model (panel snapshot +
  // deltas, item-mapped with identity so a repaint does not remount the pane); the state
  // keeps the composer transport side (draft, chips, variants).
  import { computed, inject, nextTick, onBeforeUnmount, onMounted, provide, ref, watch } from "vue";
  import {
    CHAT_FOLD_PINS_KEY,
    CHAT_HOST_KEY,
    EPHEMERAL_DRAFT_REF,
    activityPhase,
    createCanvasTranscript,
    findMessageItem,
    sendHint,
    sentUserTexts,
    type ChatFoldPins,
    type ChatViewState,
  } from "../composables/chat";
  import {
    COMPOSER_FOCUS_KEY,
    focusDelivers,
    type ComposerFocusSignal,
  } from "../composables/focus";
  import {
    createElapsedMeter,
    type ElapsedMeter,
    createItemKeySource,
    bindGateQuestions,
    pillVisible,
    resumesFollow,
    normalizeChatPayload,
    lastUserText,
    liveRunSlice,
    scrollFlushTick,
    splitBlocks,
    thinkingLevelWire,
    transcriptHasPending,
    variantAnchors,
    fetchSessionContext,
    fetchCutRun,
    cutRunLineVisible,
    RESTART_CUT_LINE,
    CONTINUE_LABEL,
    type Appearance,
    type Session,
    type TranscriptItem,
    type VariantBlock,
    type ModelProviderSection,
    type ToolItem,
  } from "../composables/omega";
  import {
    closeModelSwitchDialog,
    openModelSwitchDialog,
    planModelSwitch,
    runModelSwitchChoice,
    type ModelSwitchPlan,
    type ModelSwitchChoice,
  } from "../composables/modelSwitch";
  import { dispatchCommand, COMPACT_START_LINE, COMPACT_STATE_DONE, COMPACT_STATE_START } from "../composables/commands";
  import { pushCompactNotice, retireCompactFromRows } from "../composables/chat";
  import {
    codeMenuItems,
    emptyChatMenuItems,
    isSelectionDrag,
    selectedText,
    selectionInside,
    selectionMenuItems,
  } from "../composables/contentMenus";
  import { closeContextMenu, CONTEXT_MENU_KEY, type ContextMenuEntry } from "../composables/contextMenu";
  import { copyText, readClipboardText } from "../composables/clipboard";
  import { DOCK_CHAT_OPEN_KEY, type DockTab } from "../composables/dock";
  import { isToolRun, foldAddress } from "../composables/toolGroup";
  import { foldRounds, isRoundFold, isRoundStep, type RoundEntry } from "../composables/roundFold";
  import { stripDayStamp, userDayStamp } from "../composables/datestamp";
  import { modulesOff } from "../composables/moduleState";
  import { pendingVerdictList, refreshNotifications } from "./shell/notificationFeed";
  import AppComposer from "./chat/AppComposer.vue";
  import ChatItem from "./ChatItem.vue";
  import CompactBlock from "./chat/CompactBlock.vue";
  import GateCard from "./chat/GateCard.vue";
  import BandButton from "./ui/BandButton.vue";
  import ModelSwitchDialog from "./chat/ModelSwitchDialog.vue";
  import RoundFold from "./chat/RoundFold.vue";
  import ToolGroup from "./chat/ToolGroup.vue";

  const props = defineProps<{
    tab: DockTab;
    showThinking: boolean;
    model: string;
    models: string[];
    groups: ModelProviderSection[];
    session?: Session | null;
    thinking: string;
    appearance: Appearance;
  }>();

  const emit = defineEmits<{
    (e: "update:model", value: string): void;
    (e: "update:thinking", value: string): void;
    (e: "refresh-models"): void;
  }>();

  const host = inject(CHAT_HOST_KEY)!;

  const stateKey = props.tab.key ?? "";
  // the tab owns the binding: unsaved (no sessionRef) -> composer-first.
  const sessionId = computed(() =>
    props.tab.sessionRef === EPHEMERAL_DRAFT_REF ? null : props.tab.sessionRef ?? null,
  );
  // The store module off is fully off, so a fresh chat is the unsaved chat. The bit is
  // one-way (chat.ts ensureState): a store that returns mid-chat never writes this
  // conversation silently - the next new chat is the saved one.
  const storeOff = computed(() => modulesOff.value.has("store"));
  // the ephemeral bit: the draft marker, a bound `eph-` id, or a fresh chat while the
  // store is off - a reload re-mints the state, so the no-persist contract rides the binding
  const isEphemeral =
    props.tab.sessionRef === EPHEMERAL_DRAFT_REF ||
    (props.tab.sessionRef?.startsWith("eph-") ?? false) ||
    (storeOff.value && !props.tab.sessionRef);

  // ensure BEFORE the computeds read the map: setup runs pre-render
  host.ensureState(stateKey, sessionId.value, isEphemeral || undefined);
  const state = computed(() => host.states.get(stateKey));

  // The store going off CLAIMS a mounted draft: an unbound chat that never sent becomes
  // the unsaved chat in place, exactly the state a tab minted after the switch gets - the
  // marker shows, the send is the ephemeral request, and no workspace intent rides it.
  // A tab bound to a saved session is NOT claimed; its sends are refused by name instead.
  watch(
    () => storeOff.value && !sessionId.value,
    (claim) => {
      if (claim) host.ensureState(stateKey, null, true);
    },
  );

  // THE unsaved marker and its limits, one line above the composer: the user meets the
  // limits here instead of discovering them (no retry/fork, no list row, gone at restart).
  const notSavedNotice = computed(() => {
    if (state.value?.ephemeral) {
      return "not saved - this chat is not stored. Retry and fork are not available, the session list has no row for it, and it is gone when the app restarts.";
    }
    if (storeOff.value && sessionId.value) {
      return "not saved while the store module is off - new messages are refused. The conversation on screen stays; turn the store on to continue it.";
    }
    return "";
  });

  // The tab's VIEW record lives on the store record (ChatState.view), never in this
  // instance and never behind <KeepAlive>: DockPane renders ONE outlet for the ACTIVE tab,
  // a closed tab must not keep its DOM alive, and no cache survives a reload, a session
  // rebind or the DnD re-key. Small by construction - the panel's honest window is 40 rows
  // (agent/api/chat_panel.go). Faces wired here: the scroll place + follow latch, the fold
  // pins (CHAT_FOLD_PINS_KEY), the activity phase anchor.
  function viewRecord(): ChatViewState | null {
    return state.value?.view ?? null;
  }
  // the fold pins the rows reach through inject, keyed by the row's durable address
  // (toolGroup.ts foldAddress)
  const foldPins: ChatFoldPins = {
    get: (key) => viewRecord()?.folds.get(key),
    set: (key, open) => {
      const view = viewRecord();
      if (view) view.folds.set(key, open);
    },
  };
  provide(CHAT_FOLD_PINS_KEY, foldPins);
  function rowFoldKey(item: TranscriptItem): string | undefined {
    return item.kind === "tool" ? foldAddress(item) : undefined;
  }
  // the container is keyed by its HEAD row (entryKey below), so the group pin rides that
  // same head: a growing run keeps both the element and the reader's pin
  function groupFoldKey(items: ToolItem[]): string | undefined {
    const head = items[0];
    const address = head ? foldAddress(head) : undefined;
    return address ? `group:${address}` : undefined;
  }

  // The pinned model belongs to the SESSION: reopening restores what it last used, and the
  // app PATCHes the row on our emit. The workspace pin lives in the status bar (app.vue).
  const modelValue = ref(props.session?.model || props.model);
  function restorePins() {
    const pinnedModel = props.session?.model ?? "";
    if (sessionId.value) {
      if (pinnedModel) modelValue.value = pinnedModel;
    } else {
      modelValue.value = props.model;
    }
  }
  watch(
    () => [sessionId.value, props.session?.model ?? ""] as const,
    restorePins,
  );
  watch(
    () => props.model,
    (m) => {
      if (!sessionId.value || !props.session?.model) modelValue.value = m;
    },
  );
  // The model-switch guard: a pick whose target window is smaller than the live context is
  // a BLOCKING decision (compact and switch / switch anyway / cancel). Every pick that fits
  // applies exactly as it always did. The numbers come from the server's own estimate, never
  // a client-side guess, so the dialog can never quote a figure the compactor disagrees with.
  interface PendingSwitch {
    value: string;
    tokens: number;
    window: number;
    loss: number;
  }
  const pendingSwitch = ref<PendingSwitch | null>(null);
  const switchBusy = ref(false);
  const switchError = ref("");
  const switchNotice = ref("");
  let switchProbeSeq = 0;

  function applyModel(v: string) {
    modelValue.value = v;
    emit("update:model", v);
  }

  async function onModelChange(v: string) {
    if (v === modelValue.value) return;
    const id = sessionId.value;
    if (!id) {
      applyModel(v);
      return;
    }
    // one probe per pick; a later pick supersedes an in-flight one
    const seq = ++switchProbeSeq;
    let plan: ModelSwitchPlan = { kind: "apply" };
    try {
      plan = planModelSwitch(await fetchSessionContext(id, v));
    } catch {
      // an unmeasured pick applies: nothing was measured, nothing is lost
      plan = { kind: "apply" };
    }
    if (seq !== switchProbeSeq) return;
    if (plan.kind === "apply") {
      applyModel(v);
      return;
    }
    switchError.value = "";
    switchNotice.value = "";
    pendingSwitch.value = {
      value: v,
      tokens: plan.tokens,
      window: plan.window,
      loss: plan.loss,
    };
    openModelSwitchDialog();
  }

  function closeModelSwitch() {
    pendingSwitch.value = null;
    switchError.value = "";
    switchNotice.value = "";
    closeModelSwitchDialog();
  }

  async function chooseModelSwitch(choice: ModelSwitchChoice) {
    if (!pendingSwitch.value || switchBusy.value) return;
    switchBusy.value = true;
    switchError.value = "";
    switchNotice.value = "";
    const target = pendingSwitch.value.value;
    const result = await runModelSwitchChoice(choice, {
      compact: async () => {
        const id = sessionId.value;
        if (!id) throw new Error("no session to compact");
        if (state.value) pushCompactNotice(state.value, COMPACT_STATE_START, COMPACT_START_LINE);
        const res = await dispatchCommand("/compact", "", id);
        // The server's report IS the line: a skip, a done or a failure, never assumed done.
        const compactState = res.compact?.state ?? COMPACT_STATE_DONE;
        if (state.value) {
          pushCompactNotice(state.value, compactState, res.text ?? "", {
            summary: res.compact?.summary,
            file: res.compact?.file,
          });
        }
        // a recorded compact is a row in the session: read it into this open chat now
        if (compactState === COMPACT_STATE_DONE) await host.refreshCompactRows(stateKey);
        return res.text ?? "";
      },
      // the compact's answer lands in the pane's status line BEFORE the switch emits
      report: (line) => {
        if (state.value) {
          state.value.statusLine = line || "compacted this conversation";
        }
      },
      // a compact that folded nothing still answers - read the context again
      // so the switch is HELD instead of truncating silently
      probe: async () => {
        const id = sessionId.value;
        if (!id) return null;
        try {
          return await fetchSessionContext(id, target);
        } catch {
          return null;
        }
      },
      apply: () => applyModel(target),
    });
    switchBusy.value = false;
    if (!result.applied) {
      if (result.error) {
        switchError.value = `compact failed: ${result.error}`;
        return;
      }
      if (result.stillOver) {
        pendingSwitch.value = {
          value: target,
          tokens: result.stillOver.tokens,
          window: result.stillOver.window,
          loss: result.stillOver.loss,
        };
        switchNotice.value = "the compact freed too little - the context still overflows. switch anyway accepts the loss, or cancel.";
        return;
      }
    }
    closeModelSwitch();
  }
  onBeforeUnmount(() => {
    // an unmounted pane gives back only its own gate slot - another tab's dialog may be up
    if (pendingSwitch.value) closeModelSwitchDialog();
  });

  const canvasTranscript = createCanvasTranscript();
  const panelPayload = computed(() => {
    const panel = host.chatPanel();
    if (!panel) return null;
    return normalizeChatPayload(panel.payload);
  });
  const panelMatches = computed(
    () => !!panelPayload.value && panelPayload.value.session === sessionId.value,
  );
  const canvasItems = computed(() => {
    if (!(panelMatches.value && panelPayload.value)) return null;
    return canvasTranscript.apply(panelPayload.value);
  });
  // the live chip tail is read AT THE ROW (ToolCallLine, keyed by call id); this projection
  // is PURE, so a landed chunk repaints one row and never re-derives the transcript.
  const restoreItems = computed(() => state.value?.restored ?? []);
  const transcriptItems = computed(() => canvasItems.value ?? restoreItems.value);
  // the composer's arrow-up recall reads this chat's own sent messages from the
  // transcript already in memory - no new persistence, no cross-chat history.
  const recallHistory = computed(() => sentUserTexts(transcriptItems.value));
  const statusLine = computed(() => state.value?.statusLine ?? "");
  const itemKey = createItemKeySource();
  const blocks = computed(() => splitBlocks(transcriptItems.value));
  // the outer key rides the block's first ENTRY.
  function blockKey(block: RoundEntry[]): number {
    const first = block[0];
    return first ? entryKey(first) : -1;
  }
  const draft = computed({
    get: () => state.value?.draft ?? "",
    set: (v: string) => {
      if (state.value) state.value.draft = v;
    },
  });

  // composer busy = the PER-SESSION run slot.
  const busy = computed(() => {
    const id = sessionId.value;
    if (id) return host.busyAll.value.has(id);
    return host.busyKeys.value.has(stateKey);
  });

  // The steer queue the surface renders, and what the next send will do. A SLEEPING agent
  // is an idle session still holding unsettled calls (a yielded turn): a send wakes it now
  // rather than waiting for the wake turn.
  const queued = computed(() => state.value?.queued ?? []);
  // The compact block the tab shows. While the compact runs it is the live instance at the
  // transcript's tail; once the store's compress step is in the rows that row takes the
  // block over in its own place, drawn by the same component - one compact, one block.
  const liveCompact = computed(() =>
    liveCompactOf(state.value?.compact ?? null, transcriptItems.value),
  );
  // The restart lane's Continue line: the server's read-only cut-run answer for this chat.
  // An ephemeral chat never asks and never shows it.
  const cutRun = ref(false);
  const continueBusy = ref(false);
  const showResumeLine = computed(() =>
    cutRunLineVisible(cutRun.value, isEphemeral || !!state.value?.ephemeral, !!sessionId.value),
  );
  async function refreshCutRun(): Promise<void> {
    const id = sessionId.value;
    if (!id || isEphemeral || state.value?.ephemeral) {
      cutRun.value = false;
      return;
    }
    try {
      const cut = await fetchCutRun(id);
      if (sessionId.value === id) cutRun.value = cut;
    } catch {
      // the read is advisory: a fault leaves the line as it was
    }
  }
  watch(
    sessionId,
    (id) => {
      if (!id) {
        cutRun.value = false;
        return;
      }
      void refreshCutRun();
    },
    { immediate: true },
  );
  // a run's end is when a restart cut can appear (a reload, a wake) or disappear (Continue ran)
  watch(busy, (live) => {
    if (!live) void refreshCutRun();
  });
  async function onResumeContinue(): Promise<void> {
    if (continueBusy.value) return;
    continueBusy.value = true;
    try {
      if (await host.continueRun(stateKey)) cutRun.value = false;
      else await refreshCutRun();
    } finally {
      continueBusy.value = false;
    }
  }

  // the canvas panel carries the store's rows without a load: latch the live block dead as
  // soon as its twin is drawn there, so a window that slides the row out cannot bring it back.
  watch([transcriptItems, () => state.value?.compact?.summary], ([items]) => {
    if (state.value) retireCompactFromRows(state.value, items);
  });
  // the done moment's total: from the notice that opened the block to the one that closed it
  const liveCompactMs = computed(() => {
    const c = state.value?.compact;
    return c && c.closedAt != null ? c.closedAt - c.openedAt : undefined;
  });
  const waiting = computed(() => state.value?.waiting ?? []);
  const sleeping = computed(() => !busy.value && transcriptHasPending(transcriptItems.value));
  const hintText = computed(() =>
    sendHint({ busy: busy.value, sleeping: sleeping.value, hasDraft: draft.value.trim() !== "" }),
  );
  function onQueueDelete(id: string) {
    void host.deleteQueued(stateKey, id);
  }
  const canRetry = computed(
    // ephemeral: nothing persisted to replay, so the affordance never renders
    () =>
      !busy.value &&
      sessionId.value !== null &&
      lastUserText(transcriptItems.value) !== null &&
      !state.value?.ephemeral,
  );

  // the retry affordance lives on the message action row. BOTH signals are derived here:
  // the run must be idle (canRetry), and the item must be the NEWEST assistant response.
  const lastAssistantId = computed(() => {
    const items = transcriptItems.value;
    for (let i = items.length - 1; i >= 0; i--) {
      const it = items[i]!;
      if (it.kind === "message" && it.role === "assistant") return it.id ?? null;
    }
    return null;
  });
  function retryableOfItem(item: TranscriptItem): boolean {
    return (
      canRetry.value &&
      item.kind === "message" &&
      item.role === "assistant" &&
      !!item.id &&
      item.id === lastAssistantId.value
    );
  }

  const liveRun = computed(() => liveRunSlice(transcriptItems.value));
  const liveLayout = computed(
    () =>
      props.appearance === "stacked" &&
      busy.value &&
      liveRun.value.user !== null,
  );
  // the head row of the LAST block while that block is the live turn. Every other row
  // renders in flow, so the scrollport keeps the full history: a mid-stream scroll-up
  // reaches it, where rendering the run body alone made scrollTop 0 the top of the world.
  function pinnedSlot(block: RoundEntry[], index: number): boolean {
    if (!liveLayout.value || index !== 0) return false;
    return block === groupedBlocks.value[groupedBlocks.value.length - 1];
  }

  const sessionGateBinding = computed(() =>
    bindGateQuestions(transcriptItems.value, pendingVerdictList.value, sessionId.value ?? null),
  );
  const gateByItem = computed(() => {
    const m = new Map<TranscriptItem, NonNullable<ReturnType<typeof bindGateQuestions>["assigned"][number]["card"]>>();
    for (const a of sessionGateBinding.value.assigned) m.set(a.item, a.card);
    return m;
  });
  function gateCardForItem(item: TranscriptItem) {
    return gateByItem.value.get(item) ?? null;
  }

  // the feed is pulled on EVENT HINTS, never on a timer
  watch(busy, (live) => {
    if (live) void refreshNotifications();
  });
  // a standalone gate card mounts at the tail OUTSIDE the transcript: its height is
  // growth the RO must see
  watch(
    () => sessionGateBinding.value.standalone.length,
    () => nextTick(resizeContentRO),
  );

  // one elapsed meter per phase stretch, recreated on the phase swap: the counter restarts
  // on the event that ended one phase and began the next, with a running tool's initialMs.
  const activity = computed(() => activityPhase(transcriptItems.value, busy.value));
  const tickLabel = ref("");
  const activityText = computed(() => {
    const a = activity.value;
    if (!a) return "";
    return tickLabel.value ? `${a.label} · ${tickLabel.value}` : a.label;
  });
  let tick: ElapsedMeter | null = null;

  // THE PHASE ANCHOR IS STORED: the line narrates the RUN and a dock-tab switch unmounts this
  // pane, so the clock must survive it. The anchor (run, phase, startedAt) lives on the tab's
  // view record; a mount into the SAME run's SAME phase resumes, anything else mints fresh -
  // the run counter and the phase key block a stale resume.
  function startActivityMeter(a: ReturnType<typeof activityPhase>): void {
    if (tick) {
      tick.stop();
      tick = null;
    }
    tickLabel.value = "";
    const view = viewRecord();
    if (!a) {
      if (view) view.activity = null;
      return;
    }
    const st = state.value;
    let consumed = a.initialMs ?? 0;
    const stored = view?.activity;
    if (view && stored && st && stored.run === st.runSeq && stored.key === a.key) {
      // the same stretch, seen by a pane that had unmounted: count on
      consumed = Math.max(0, Date.now() - stored.startedAt);
    }
    if (view && st) view.activity = { run: st.runSeq, key: a.key, startedAt: Date.now() - consumed };
    tick = createElapsedMeter(
      (label) => (tickLabel.value = label),
      undefined,
      undefined,
      consumed,
    );
    tick.start();
  }
  watch(
    () => activity.value?.key ?? "",
    () => startActivityMeter(activity.value),
    { immediate: true },
  );
  onBeforeUnmount(() => tick?.stop());

  const messagesEl = ref<HTMLElement | null>(null);
  const pinned = ref(true);
  const jumpPill = ref(false);
  // the scroller's height at the LAST scroll event, plus the scrollTop OUR last follow
  // write landed at (the browser clamps it) - the follow-write sentinel. RO callbacks never
  // touch the height: a fold's clamped arrival at the bottom fires its scroll event with
  // this value still pre-fold, so that event reads as layout, not as a user scroll.
  let lastScrollHeight = 0;
  let followWrite = -1;

  // the transcript has ONE scroll writer: the follow.

  let contentRO: ResizeObserver | null = null;
  const roTargets = new WeakSet<HTMLElement>();

  function resizeContentRO(): void {
    const el = messagesEl.value;
    if (!el) return;
    if (typeof ResizeObserver === "undefined") return;
    if (contentRO === null) contentRO = new ResizeObserver(onContentResize);
    // the container itself: a pane drag or the wrap reflow changes the box height
    if (!roTargets.has(el)) {
      roTargets.add(el);
      contentRO.observe(el);
    }
    for (const child of Array.from(el.children)) {
      if (roTargets.has(child)) continue;
      roTargets.add(child);
      contentRO.observe(child);
    }
  }

  function onContentResize(): void {
    const el = messagesEl.value;
    if (!el) return;
    scrollDown();
    jumpPill.value = pillVisible(el.scrollTop, el.clientHeight, el.scrollHeight);
  }

  onBeforeUnmount(() => {
    // the reader's place leaves with the pane; write it back one last time, since a switch
    // can land between the last scroll event and the unmount
    recordScroll();
    contentRO?.disconnect();
    contentRO = null;
  });

  function onScroll() {
    const el = messagesEl.value;
    if (!el) return;
    if (followWrite >= 0 && el.scrollTop === followWrite) {
      followWrite = -1;
      lastScrollHeight = el.scrollHeight;
      jumpPill.value = pillVisible(el.scrollTop, el.clientHeight, el.scrollHeight);
      recordScroll();
      return;
    }
    followWrite = -1;
    pinned.value = resumesFollow(
      pinned.value,
      lastScrollHeight,
      el.scrollTop,
      el.clientHeight,
      el.scrollHeight,
    );
    lastScrollHeight = el.scrollHeight;
    jumpPill.value = pillVisible(el.scrollTop, el.clientHeight, el.scrollHeight);
    recordScroll();
  }

  // The scrollport is per INSTANCE (two panes may render one session) but the reader's PLACE
  // is per TAB: a switch unmounts this component, so each scroll event writes the position and
  // the follow latch to the tab's view record, and the remount reads them back.
  function recordScroll(): void {
    const el = messagesEl.value;
    const view = viewRecord();
    if (!el || !view) return;
    view.scrollTop = el.scrollTop;
    view.followPinned = pinned.value;
  }

  function restoreScroll(): void {
    const el = messagesEl.value;
    const view = viewRecord();
    if (!el || !view) return;
    // the shrink-clamp guard's fuel (resumesFollow) is the height BEFORE the restore write,
    // else the restore's own scroll event reads as a reader decision (the followWrite law)
    lastScrollHeight = el.scrollHeight;
    pinned.value = view.followPinned;
    jumpPill.value = pillVisible(el.scrollTop, el.clientHeight, el.scrollHeight);
    if (view.followPinned) {
      // a followed pane LIVES at the tail: the stored offset went stale while it was away
      scrollDown();
      return;
    }
    const max = Math.max(el.scrollHeight - el.clientHeight, 0);
    const target = Math.min(Math.max(view.scrollTop, 0), max);
    if (Math.abs(el.scrollTop - target) < 1) return;
    el.scrollTop = target;
    // OUR write, not a reader scroll: followWrite absorbs the event it raises
    followWrite = el.scrollTop;
    jumpPill.value = pillVisible(el.scrollTop, el.clientHeight, el.scrollHeight);
  }

  // a run starting: the send path lands the reader at the tail and re-arms.
  watch(liveLayout, (live) => {
    if (!live) return;
    pinned.value = true;
    jumpPill.value = false;
    scrollDown();
    nextTick(resizeContentRO);
  });

  function scrollDown(force = false) {
    if (force) pinned.value = true;
    // rAF only while the document can paint; a hidden document never fires rAF.
    const tick = scrollFlushTick(document.hidden);
    (
      tick === "raf" ? requestAnimationFrame : (fn: () => void) => setTimeout(fn, 0)
    )(() => {
      const el = messagesEl.value;
      if (!el) return;
      if (!force && !pinned.value) return;
      const target = Math.max(el.scrollHeight - el.clientHeight, 0);
      if (el.scrollTop >= target - 1) return;
      el.scrollTop = el.scrollHeight;
      followWrite = el.scrollTop;
    });
  }

  function jumpToLive() {
    jumpPill.value = false;
    scrollDown(true);
  }

  // the painted transcript changed: follow the tail, then re-prime the RO targets. The pinned
  // flag moves only on real scroll events, never after an append (the scroll-pinning law).
  watch(transcriptItems, () => {
    scrollDown();
    nextTick(resizeContentRO);
  });

  function onSend() {
    const text = draft.value.trim();
    if (!text) return;
    const fork = forkAnchor.value;
    // slash commands run locally and never hit the agent.
    if (text.startsWith("/")) {
      draft.value = "";
      void host.command(stateKey, text, {
        model: modelValue.value,
        thinking: thinkingLevelWire(props.thinking),
        fork: fork ?? undefined,
      });
      return;
    }
    draft.value = "";
    // the fork anchor is consumed here and rides a validated target; a stale one degrades
    // to a plain send (the next send is plain until the chip is armed again)
    if (fork) host.setFork(stateKey, null);
    host.submit(stateKey, text, modelValue.value, thinkingLevelWire(props.thinking), fork ?? undefined);
  }
  function onRetry() {
    void host.retry(stateKey);
  }

  const variantAnchorMap = computed(() =>
    variantAnchors(transcriptItems.value, state.value?.variants),
  );
  function variantOfItem(item: TranscriptItem): VariantBlock | null {
    const st = state.value;
    if (!st?.variants?.length) return null;
    const id =
      item.kind === "message" || item.kind === "thinking" || item.kind === "tool" ?
        item.id
      : undefined;
    if (!id) return null;
    return variantAnchorMap.value.get(id) ?? null;
  }

  // A finished round with two or more steps folds them into one grey line (the steps
  // open on a click); a round with one step makes no line and the step stands as one;
  // a round with a waiting question or a branch anchor on a step stays in flow, and the
  // live round renders exactly as it always did. The boundary is the turn-total law's:
  // a round opens at a user row and ends at the answer that carries its turn total.
  function roundOptions() {
    return {
      showThinking: props.showThinking,
      hasVariant: (item: TranscriptItem) => variantOfItem(item) !== null,
      hasGateCard: (item: TranscriptItem) => gateCardForItem(item) !== null,
    };
  }
  const groupedTranscript = computed(() => foldRounds(transcriptItems.value, roundOptions()));
  const groupedBlocks = computed(() =>
    blocks.value.map((block) => foldRounds(block, roundOptions())),
  );
  // entry keys ride ITEM identity.
  function entryKey(entry: RoundEntry): number {
    if (isRoundFold(entry) || isRoundStep(entry)) {
      const first = isRoundFold(entry) ? entry.steps[0] : entry.step;
      if (!first) return itemKey(entry);
      return isToolRun(first) ? itemKey(first.items[0]!) : itemKey(first);
    }
    return isToolRun(entry) ? itemKey(entry.items[0]!) : itemKey(entry);
  }

  // The day divider's datum IS the wire's stamp: one stamped user message opens each
  // day, so the divider rides that row (flat) or its block's head entry (stacked). Row
  // timestamps are never a second source of truth.
  function entryDay(entry: RoundEntry | undefined): string | null {
    if (!entry || isToolRun(entry) || isRoundFold(entry) || isRoundStep(entry)) return null;
    if (entry.kind !== "message" || entry.role !== "user") return null;
    return userDayStamp(entry.content);
  }
  function blockDay(block: RoundEntry[]): string | null {
    return entryDay(block[0]);
  }

  function onSelect(messageId: string, index: number) {
    void host.selectVariant(stateKey, messageId, index);
  }
  // fork (and every gesture that replays or re-arms a persisted point) needs the store
  // tree an unsaved chat never has: refuse it here with the reason, where the user clicks.
  function refuseUnsaved(action: string): boolean {
    if (!state.value?.ephemeral) return false;
    state.value.statusLine = `${action} is not available on an unsaved chat`;
    return true;
  }
  function onFork(messageId: string) {
    if (refuseUnsaved("fork")) return;
    // a USER target reruns that turn immediately (replay semantics, native /chat fork).
    const target = findMessageItem(transcriptItems.value, messageId);
    if (!target) return;
    if (target.role === "user") {
      void host.replayFork(stateKey, messageId, modelValue.value, thinkingLevelWire(props.thinking));
      return;
    }
    host.setFork(stateKey, messageId);
  }

  // --- the content surfaces ---------------------------------------------------

  const contextMenu = inject(CONTEXT_MENU_KEY, null);
  const openChat = inject(DOCK_CHAT_OPEN_KEY, null);

  /** id -> the row before it on the active path (a fork/edits branch point) */
  const prevIds = computed(() => {
    const map = new Map<string, string>();
    let prev: string | undefined;
    for (const item of transcriptItems.value) {
      if (!item.id) continue;
      if (prev) map.set(item.id, prev);
      prev = item.id;
    }
    return map;
  });
  function entryPrevId(entry: RoundEntry): string | undefined {
    return isToolRun(entry) || isRoundFold(entry) || isRoundStep(entry)
      ? undefined
      : prevIds.value.get(entry.id ?? "");
  }

  function openRows(rows: readonly ContextMenuEntry[], at: MouseEvent): void {
    if (!contextMenu) return;
    if (contextMenu.open(rows, at)) at.preventDefault();
  }

  function focusComposer(): void {
    void nextTick(() => composerEl.value?.focus());
  }

  /** quote into the draft: a markdown block the next send carries */
  function onQuote(text: string): void {
    const body = text.trim();
    if (!body) return;
    const quoted = body.split("\n").map((line) => "> " + line).join("\n");
    const current = draft.value.replace(/\s+$/, "");
    draft.value = current ? current + "\n\n" + quoted + "\n\n" : quoted + "\n\n";
    focusComposer();
  }

  /** continue: a fork at an assistant response with nothing to send resumes it */
  function onContinue(messageId: string): void {
    if (refuseUnsaved("continue")) return;
    void host.replayFork(stateKey, messageId, modelValue.value, thinkingLevelWire(props.thinking));
  }

  /** edit: the USER text loads into the draft and the fork arms at the row before it */
  function onEdit(messageId: string): void {
    if (refuseUnsaved("editing a message")) return;
    const target = findMessageItem(transcriptItems.value, messageId);
    if (!target || target.role !== "user") return;
    const prev = prevIds.value.get(messageId);
    if (!prev) return;
    draft.value = stripDayStamp(target.content);
    host.setFork(stateKey, prev);
    focusComposer();
  }

  async function pasteIntoDraft(): Promise<void> {
    const text = await readClipboardText();
    if (!text) return;
    draft.value = draft.value + text;
    focusComposer();
  }

  function onChatContextMenu(e: MouseEvent): void {
    if (e.defaultPrevented) return;
    if (isSelectionDrag(e)) {
      e.preventDefault();
      closeContextMenu();
      return;
    }
    const target = e.target instanceof Element ? e.target : null;
    if (selectionInside(messagesEl.value)) {
      const text = selectedText();
      openRows(
        selectionMenuItems({
          text,
          copy: () => void copyText(text),
          ask: () => onQuote(text),
        }),
        e,
      );
      return;
    }
    // tool output is content, not a message: it copies like a code block
    const tool = target?.closest(".toolgroup, .toolcall, .roundfold");
    if (tool) {
      const source = (tool.textContent ?? "").trim();
      openRows(codeMenuItems({ language: "text", source }), e);
      return;
    }
    if (target?.closest(".msg")) return;
    // only the chat's own blank area (the scrollport, its placeholder, a block's padding) -
    // a day divider or a verdict card is chrome, not an invitation to start a session
    const blank =
      target === messagesEl.value ||
      !!target?.classList.contains("empty") ||
      !!target?.classList.contains("msg-block");
    if (!blank) return;
    openRows(
      emptyChatMenuItems({ newSession: () => openChat?.(null, null), paste: () => void pasteIntoDraft() }),
      e,
    );
  }

  // the anchor renders in the composer chip only while its target stays rendered (a
  // refetch swap retires it silently)
  const forkAnchor = computed(() => {
    const id = state.value?.forkFrom;
    if (!id) return null;
    return findMessageItem(transcriptItems.value, id) ? id : null;
  });

  // composer auto-focus: each pane renders only its ACTIVE tab, so the instance whose state
  // key matches the request is by construction the visible one - hidden tabs never match.
  const composerEl = ref<{ focus: () => void } | null>(null);
  const focusSignal = inject<ComposerFocusSignal | null>(COMPOSER_FOCUS_KEY, null);
  function deliverFocus() {
    if (focusDelivers(focusSignal!, stateKey)) composerEl.value?.focus();
  }
  if (focusSignal) {
    watch(
      () => [focusSignal.focusKey.value, focusSignal.seq.value] as const,
      deliverFocus,
      { flush: "sync" },
    );
  }

  onMounted(async () => {
    // scroll wiring stays the template's @scroll: it re-binds on every branch swap, where an
    // onMounted listener would die with the first swap and leave the column deaf. The
    // restored view comes FIRST - the latch it sets is what the RO registration fire reads,
    // so priming never forces a mount-time jump and a parked reader stays put.
    nextTick(() => {
      restoreScroll();
      resizeContentRO();
    });
    // pending selection focus for a tab minted after the request (new-chat open path)
    if (focusSignal && focusSignal.focusKey.value !== null) deliverFocus();
    if (sessionId.value) host.load(stateKey, sessionId.value);
    // an ephemeral binding dies with the server that minted it: a 404 at mount means the
    // record is gone, so the tab drops the dead id and the next send mints a fresh one.
    const boundEph = isEphemeral ? sessionId.value : null;
    if (boundEph) {
      void fetch(`/sessions/${encodeURIComponent(boundEph)}/transcript`)
        .then((r) => {
          if (r.status !== 404) return;
          const st = host.states.get(stateKey);
          if (st && st.sessionId === boundEph) st.sessionId = null;
        })
        .catch(() => {
          // the probe is advisory: a fault leaves the binding as it was, the send decides
        });
    }
  });

  watch(sessionId, (id) => {
    if (!id) return;
    if (!host.states.get(stateKey)?.loaded) host.load(stateKey, id);
  });

  watch(
    () => sessionId.value ? host.busyAll.value.has(sessionId.value) : false,
    (live) => {
      if (!live) return;
      const st = host.states.get(stateKey);
      // a run this tab never subscribed.
      if (!st || st.attached || host.busyKeys.value.has(stateKey)) return;
      if (!st.loaded) {
        host.load(stateKey, sessionId.value!);
        return;
      }
      host.attach(stateKey);
    },
  );
</script>

<style scoped>
  .chat.pane {
    position: relative;
  }
  /* the unsaved marker: one dim-warm line where the user meets the limits. */
  .not-saved {
    margin: 0 12px 4px;
    padding-left: 4px;
    font-size: 11.5px;
    color: var(--warn);
  }
  /* the restart line: one line over the composer with the Continue button. */
  .resume-line {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    margin: 0 12px 4px;
    padding: 6px 8px;
    border: 1px solid var(--stroke);
    border-radius: var(--r-card);
    background: var(--z1-raised);
    font-size: 12px;
    color: var(--text-dim);
  }
  .resume-continue {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: flex-start;
    padding: 3px 10px;
    border: 1px solid var(--stroke);
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--text);
    font: inherit;
    cursor: pointer;
  }
  .resume-continue:hover:not(:disabled):not([aria-disabled="true"]) {
    border-color: var(--accent);
    color: var(--accent);
    background: transparent;
  }
  .resume-continue:disabled,
  .resume-continue[aria-disabled="true"] {
    opacity: 0.5;
    cursor: default;
  }
  /* the loose chips keep their own paint over the kit button's band base */
  .jump-live {
    --band-tool-tone: var(--accent);
  }
  .jump-live:hover:not(:disabled):not([aria-disabled="true"]) {
    background: var(--z1-raised);
  }
  .steer-del {
    min-height: 0;
  }
  .steer-del:hover:not(:disabled):not([aria-disabled="true"]) {
    background: none;
    color: var(--text);
  }
</style>