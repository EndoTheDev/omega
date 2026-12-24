<template>
  <KitDialog
    :open="true"
    inline
    :modal="false"
    @close="$emit('close')">
    <template #surface="sp">
      <aside
        v-bind="sp.props"
        class="drawer"
        aria-modal="false">
        <header class="drawer-head">
      <BandButton
        v-if="prevStatus"
        class="icon-btn"
        :label="`move to ${prevStatus}`"
        @click="$emit('move', prevStatus)">◀</BandButton>
      <!-- the status selector is the shared KitSelect listbox. -->
      <KitSelect
        class="drawer-status"
        :model-value="task.status"
        :options="statusOptions"
        label="task status"
        drop="down"
        @update:model-value="$emit('move', $event)" />
      <BandButton
        v-if="nextStatus"
        class="icon-btn"
        :label="`move to ${nextStatus}`"
        @click="$emit('move', nextStatus)">▶</BandButton>
      <BandButton
        class="icon-btn drawer-close"
        label="close"
        @click="$emit('close')">✕</BandButton>
    </header>

    <div
      v-if="!editingTitle"
      class="drawer-title-row">
      <h3 class="drawer-title">{{ task.title }}</h3>
      <BandButton
        class="icon-btn drawer-edit"
        label="edit title"
        @click="beginTitleEdit">✎</BandButton>
    </div>
    <form
      v-else
      class="drawer-edit-form"
      @submit.prevent="saveTitle">
      <KitInput
        ref="titleEl"
        v-model="titleDraft"
        class="drawer-edit-input"
        aria-label="edit title"
        @keydown.esc.prevent="cancelTitleEdit" />
      <BandButton
        type="submit"
        class="drawer-save"
        label="save"
        :disabled="!titleDraft.trim()">save</BandButton>
      <BandButton
        class="drawer-cancel"
        label="cancel"
        @click="cancelTitleEdit">cancel</BandButton>
    </form>

    <div class="drawer-meta">
      <KitSelect
        class="drawer-priority"
        :model-value="task.priority"
        :options="priorityOptions()"
        label="priority (higher = more urgent)"
        drop="down"
        @update:model-value="$emit('save', { priority: $event })" />
      <span
        v-if="task.assignee"
        class="drawer-assignee">@{{ task.assignee }}</span>
      <span class="drawer-age">{{ age(task.created_at) }}</span>
      <BandButton
        v-if="task.session_id"
        class="drawer-session"
        label="open the linked conversation"
        @click="$emit('open-session', task.session_id)">
        ↗ transcript
      </BandButton>
    </div>

    <form
      v-if="editingBody"
      class="drawer-edit-body"
      @submit.prevent="saveBody">
      <KitTextarea
        ref="bodyEl"
        v-model="bodyDraft"
        class="drawer-edit-input drawer-body-input"
        aria-label="edit body"
        @keydown.esc.prevent="cancelBodyEdit" />
      <div class="drawer-body-actions">
        <BandButton
          type="submit"
          class="drawer-save"
          label="save">save</BandButton>
        <BandButton
          class="drawer-cancel"
          label="cancel"
          @click="cancelBodyEdit">cancel</BandButton>
      </div>
    </form>
    <pre
      v-else-if="task.body"
      class="drawer-body"
      title="click to edit the body"
      @click="beginBodyEdit">{{ task.body }}</pre>
    <p
      v-else
      class="drawer-empty drawer-empty-edit"
      title="click to add a body"
      @click="beginBodyEdit">no body (click to edit)</p>

    <div class="drawer-events">
      <p class="panel-title">events</p>
      <ol
        v-if="events.length"
        class="event-list">
        <li
          v-for="e in events"
          :key="e.id"
          class="event-row">
          <span class="event-kind">{{ e.kind }}</span>
          <span
            v-if="e.detail"
            class="event-detail">{{ e.detail }}</span>
          <span class="event-age">{{ age(e.created_at) }}</span>
        </li>
      </ol>
      <p
        v-else
        class="drawer-empty">no events</p>
    </div>

    <div class="drawer-comments">
      <p class="panel-title">comments</p>
      <ol
        v-if="comments.length"
        class="comment-list">
        <li
          v-for="c in comments"
          :key="c.id"
          class="comment-row">
          <span class="comment-author">@{{ c.author }}</span>
          <p class="comment-body">{{ c.body }}</p>
        </li>
      </ol>
      <p
        v-else
        class="drawer-empty">no comments</p>
      <form
        class="comment-form"
        @submit.prevent="$emit('comment', commentDraft), (commentDraft = '')">
        <KitInput
          v-model="commentDraft"
          class="comment-input"
          placeholder="add comment"
          aria-label="add comment" />
        <BandButton
          class="comment-send"
          label="reply"
          :disabled="!commentDraft.trim()"
          @click="$emit('comment', commentDraft), (commentDraft = '')">
          reply
        </BandButton>
      </form>
    </div>

    <!-- the card DELETE rides the drawer, never the board canvas: a destructive act must not
         sit one stray click away on the grid. There is deliberately NO undo. -->
        <div class="drawer-danger">
          <BandButton
            v-if="!confirmingDelete"
            class="drawer-delete"
            label="delete this card"
            @click="armDelete">
            delete card
          </BandButton>
          <KitAlertDialog
            :open="confirmingDelete"
            aria-label="confirm card delete"
            actions-class="drawer-confirm-actions"
            @cancel="disarmDelete">
            <template #body>
              <p class="drawer-confirm-text">{{ deleteConfirmLabel }}</p>
            </template>
            <template #actions>
              <BandButton
                class="drawer-delete armed"
                label="delete"
                @click="confirmDelete">
                delete
              </BandButton>
              <BandButton
                class="drawer-cancel"
                label="keep"
                @click="disarmDelete">
                keep
              </BandButton>
            </template>
          </KitAlertDialog>
        </div>
      </aside>
    </template>
  </KitDialog>
</template>

<script setup lang="ts">
  import { computed, nextTick, ref, watch } from "vue";
  import BandButton from "~/components/ui/BandButton.vue";
  import KitAlertDialog from "~/components/ui/KitAlertDialog.vue";
  import KitDialog from "~/components/ui/KitDialog.vue";
  import KitInput from "~/components/ui/KitInput.vue";
  import KitSelect from "~/components/ui/KitSelect.vue";
  import KitTextarea from "~/components/ui/KitTextarea.vue";
  import {
    BOARD_STATUSES as STATUSES,
    age,
    priorityOptions,
    step,
    type BoardComment,
    type BoardEvent,
    type BoardTask,
  } from "./boardLogic";

  const props = defineProps<{
    task: BoardTask;
    comments: BoardComment[];
    events: BoardEvent[];
  }>();

  const emit = defineEmits<{
    (e: "move", status: string): void;
    (e: "save", patch: { title?: string; body?: string; priority?: number }): void;
    (e: "comment", body: string): void;
    (e: "delete"): void;
    (e: "open-session", id: string): void;
    (e: "close"): void;
  }>();

  // a stale comment draft or edit must not leak between tasks: a new task resets both.
  const commentDraft = ref("");
  watch(
    () => props.task.id,
    () => {
      commentDraft.value = "";
      cancelTitleEdit();
      cancelBodyEdit();
      disarmDelete();
    },
  );
  watch(
    () => props.task.title,
    // a title saved by any route (this drawer, the tool, another pane) must not leave the
    // title editor open on a stale draft.
    () => {
      if (editingTitle.value) cancelTitleEdit();
    },
  );

  // arrow moves step the status sequence; at the edges the buttons do not render (step returns null).
  const prevStatus = computed(() => step(props.task.status, -1));
  const nextStatus = computed(() => step(props.task.status, +1));

  const statusOptions = computed(() =>
    STATUSES.map((s) => ({ value: s, label: s })),
  );

  const editingTitle = ref(false);
  const titleDraft = ref("");
  const titleEl = ref<{ focus: () => void } | null>(null);
  function beginTitleEdit() {
    titleDraft.value = props.task.title;
    editingTitle.value = true;
    void nextTick(() => titleEl.value?.focus());
  }
  function cancelTitleEdit() {
    editingTitle.value = false;
    titleDraft.value = "";
  }
  function saveTitle() {
    // the draft is captured BEFORE the editor closes (cancel empties it)
    const title = titleDraft.value.trim();
    if (!title || title === props.task.title) {
      cancelTitleEdit();
      return;
    }
    cancelTitleEdit();
    emit("save", { title });
  }

  const editingBody = ref(false);
  const bodyDraft = ref("");
  const bodyEl = ref<{ focus: () => void } | null>(null);
  function beginBodyEdit() {
    bodyDraft.value = props.task.body;
    editingBody.value = true;
    disarmDelete(); // an armed confirm dies when the drawer turns to editing
    void nextTick(() => bodyEl.value?.focus());
  }
  function cancelBodyEdit() {
    editingBody.value = false;
    bodyDraft.value = "";
  }
  function saveBody() {
    const body = bodyDraft.value; // captured BEFORE the editor closes
    if (body === props.task.body) {
      cancelBodyEdit();
      return;
    }
    cancelBodyEdit();
    emit("save", { body });
  }

  // armed delete: no undo anywhere - the tool layer cannot resurrect a deleted card.
  const confirmingDelete = ref(false);
  let disarmTimer: ReturnType<typeof setTimeout> | undefined;
  const deleteConfirmLabel = computed(
    () => `delete ${props.task.id} - ${props.task.title}?`,
  );
  function disarmDelete() {
    confirmingDelete.value = false;
    if (disarmTimer) {
      clearTimeout(disarmTimer);
      disarmTimer = undefined;
    }
  }
  function armDelete() {
    confirmingDelete.value = true;
    if (disarmTimer) clearTimeout(disarmTimer);
    // disarm on timeout: the confirm lands only while the warning still shows
    disarmTimer = setTimeout(disarmDelete, 6000);
  }
  function confirmDelete() {
    disarmDelete();
    emit("delete");
  }
</script>

<style scoped>
  .drawer {
    position: absolute;
    inset: 0 0 0 auto;
    width: min(360px, 92%);
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 10px 12px;
    overflow-y: auto;
    background: var(--z1);
    border-left: 1px solid color-mix(in srgb, currentcolor 12%, transparent);
    box-shadow: -8px 0 24px rgba(0, 0, 0, 0.12);
    z-index: 5;
  }
  .drawer-head {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .drawer-title-row {
    display: flex;
    align-items: baseline;
    gap: 4px;
  }
  .drawer-edit {
    opacity: 0.4;
  }
  .drawer-edit:hover {
    opacity: 0.9;
  }
  .drawer-title {
    margin: 0;
    font-size: 15px;
    line-height: 1.3;
    overflow-wrap: anywhere;
  }
  .drawer-edit-form {
    display: flex;
    gap: 6px;
    align-items: stretch;
  }
  .drawer-edit-body {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .drawer-edit-input {
    flex: 1;
    min-width: 0;
    font: inherit;
    font-size: 12px;
    color: inherit;
    background: color-mix(in srgb, currentcolor 6%, transparent);
    border: 1px solid color-mix(in srgb, currentcolor 18%, transparent);
    border-radius: var(--r-card);
    padding: 5px 8px;
  }
  .drawer-body-input {
    min-height: 96px;
    resize: vertical;
  }
  .drawer-body-actions {
    display: flex;
    gap: 6px;
  }
  .drawer-save,
  .drawer-cancel {
    font: inherit;
    font-size: 11.5px;
    color: inherit;
    cursor: pointer;
    border: 1px solid color-mix(in srgb, currentcolor 18%, transparent);
    border-radius: var(--r-chip);
    background: none;
    padding: 3px 8px;
  }
  .drawer-save:disabled {
    opacity: 0.4;
    cursor: default;
  }
  /* armed delete: the drawer-level danger zone; the heavier border is the warning tint. */
  .drawer-danger {
    flex: none;
    margin-top: 8px;
    padding-top: 8px;
    border-top: 1px solid color-mix(in srgb, currentcolor 10%, transparent);
  }
  .drawer-delete {
    font: inherit;
    font-size: 11.5px;
    color: inherit;
    cursor: pointer;
    border: 1px solid color-mix(in srgb, currentcolor 18%, transparent);
    border-radius: var(--r-chip);
    background: none;
    padding: 3px 8px;
    opacity: 0.7;
  }
  .drawer-delete:hover {
    opacity: 1;
  }
  .drawer-delete.armed {
    opacity: 1;
    border-color: color-mix(in srgb, currentcolor 45%, transparent);
    font-weight: 600;
  }
  .drawer-confirm {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .drawer-confirm-text {
    margin: 0;
    font-size: 11.5px;
    line-height: 1.35;
    overflow-wrap: anywhere;
  }
  .drawer-confirm-actions {
    display: flex;
    gap: 6px;
  }
  .drawer-meta {
    display: flex;
    align-items: center;
    gap: 10px;
    font-size: 11px;
    opacity: 0.75;
  }
  .drawer-priority {
    flex: none;
  }
  .drawer-priority :deep(.model-chip) {
    background: transparent;
    font-size: 11.5px;
    padding: 2px 6px;
  }
  .drawer-age,
  .drawer-assignee {
    flex: none;
  }
  .drawer-session {
    border: none;
    background: none;
    color: inherit;
    font: inherit;
    font-size: 11px;
    cursor: pointer;
    text-decoration: underline;
    text-underline-offset: 2px;
  }
  .drawer-body {
    margin: 0;
    padding: 8px 10px;
    font-size: 12px;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    border: 1px solid color-mix(in srgb, currentcolor 10%, transparent);
    border-radius: var(--r-card);
    max-height: 40%;
    overflow-y: auto;
    cursor: text;
  }
  .drawer-empty {
    margin: 0;
    font-size: 11px;
    opacity: 0.5;
  }
  .drawer-empty-edit {
    cursor: text;
  }
  .panel-title {
    margin: 0 0 4px;
    font-size: 11px;
    font-weight: 600;
    letter-spacing: 0.04em;
    text-transform: uppercase;
    opacity: 0.5;
  }
  .event-list {
    margin: 0 0 8px;
    padding: 0;
    list-style: none;
    max-height: 132px;
    overflow-y: auto;
  }
  .event-row {
    display: flex;
    gap: 6px;
    align-items: baseline;
    padding: 3px 0;
    font-size: 10.5px;
    border-bottom: 1px solid color-mix(in srgb, currentcolor 6%, transparent);
  }
  .event-row:last-child {
    border-bottom: none;
  }
  .event-kind {
    flex: none;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.03em;
    opacity: 0.6;
  }
  .event-detail {
    flex: 1;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .event-age {
    flex: none;
    opacity: 0.45;
  }
  .comment-list {
    margin: 0 0 8px;
    padding: 0;
    list-style: none;
  }
  .comment-row {
    padding: 6px 0;
    border-bottom: 1px solid color-mix(in srgb, currentcolor 8%, transparent);
  }
  .comment-row:last-child {
    border-bottom: none;
  }
  .comment-author {
    font-size: 11px;
    opacity: 0.6;
  }
  .comment-body {
    margin: 2px 0 0;
    font-size: 12px;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .comment-form {
    display: flex;
    gap: 6px;
    margin-top: auto;
    padding-top: 6px;
  }
  .comment-input {
    flex: 1;
    font: inherit;
    font-size: 12px;
    color: inherit;
    background: color-mix(in srgb, currentcolor 6%, transparent);
    border: 1px solid color-mix(in srgb, currentcolor 15%, transparent);
    border-radius: var(--r-card);
    padding: 5px 8px;
  }
  .comment-send {
    font: inherit;
    font-size: 12px;
    color: inherit;
    cursor: pointer;
    border: 1px solid color-mix(in srgb, currentcolor 18%, transparent);
    border-radius: var(--r-chip);
    background: none;
  }
  .comment-send[aria-disabled="true"] {
    opacity: 0.4;
    cursor: default;
  }
  .icon-btn {
    border: none;
    background: none;
    color: inherit;
    cursor: pointer;
    font-size: 12px;
    padding: 2px 4px;
  }
  /* the status/priority selectors are the shared KitSelect chip. */
  .drawer-status {
    margin: 0 auto;
  }
  .drawer-status :deep(.model-chip) {
    background: transparent;
    font-size: 12px;
    padding: 2px 6px;
  }
</style>
