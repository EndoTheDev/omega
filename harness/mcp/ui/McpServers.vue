<template>
  <section
    ref="rootEl"
    class="mcp-list"
    :class="{ narrow: narrow }">
    <TabBand title="MCP">
      <div class="band-search">
        <SearchInput
          v-model="query"
          placeholder="Search MCP servers" />
      </div>
      <BandButton
        class="band-tool"
        label="refresh mcp servers"
        title="refresh"
        icon="refresh"
        :icon-size="13"
        :disabled="reloading"
        @click="reload" />
      <BandButton
        class="band-tool"
        label="add mcp server"
        :title="addTitle"
        icon="plus"
        :icon-size="13"
        :disabled="!docWritable"
        @click="startNew" />
    </TabBand>
    <div class="mcp-body">
    <!--
      THE ENTRY FORM: the band's + opens it in create mode, the row menu's Edit opens it
      on the whole entry off GET /mcp/servers. One write face for both - POST /mcp/save,
      the route `omega mcp add|edit` already rides - so the yaml editor is never the
      create path.
    -->
    <div
      v-if="editor"
      class="mcp-editor">
      <p class="mcp-editor-title">{{ editor.creating ? "add mcp server" : `edit ${editor.draft.name}` }}</p>
      <label class="mcp-editor-field">
        <span class="mcp-editor-label">name</span>
        <KitInput
          v-model="editor.draft.name"
          :read-only="!editor.creating"
          class="mcp-editor-input" />
      </label>
      <label
        v-if="editor.creating"
        class="mcp-editor-field">
        <span class="mcp-editor-label">transport</span>
        <KitSelect
          v-model="editor.draft.transport"
          :options="TRANSPORT_OPTIONS"
          label="transport"
          drop="down" />
      </label>
      <template v-if="editor.draft.transport === 'stdio'">
        <label class="mcp-editor-field">
          <span class="mcp-editor-label">command</span>
          <KitInput
            v-model="editor.draft.command"
            class="mcp-editor-input" />
        </label>
        <label class="mcp-editor-field">
          <span class="mcp-editor-label">args (one per line)</span>
          <KitTextarea
            v-model="editor.draft.args"
            class="mcp-editor-input"
            rows="2" />
        </label>
        <label class="mcp-editor-field">
          <span class="mcp-editor-label">env (KEY=VALUE per line)</span>
          <KitTextarea
            v-model="editor.draft.env"
            class="mcp-editor-input"
            rows="2" />
        </label>
      </template>
      <template v-else>
        <label class="mcp-editor-field">
          <span class="mcp-editor-label">url</span>
          <KitInput
            v-model="editor.draft.url"
            class="mcp-editor-input" />
        </label>
        <label class="mcp-editor-field">
          <span class="mcp-editor-label">headers (key: value per line)</span>
          <KitTextarea
            v-model="editor.draft.headers"
            class="mcp-editor-input"
            rows="2" />
        </label>
      </template>
      <p
        v-if="editorError"
        class="mcp-detail-error">{{ editorError }}</p>
      <div class="mcp-editor-actions">
        <BandButton
          class="mcp-editor-save"
          :label="editor.creating ? 'add server' : 'save entry'"
          :disabled="busy !== null"
          @click="saveEditor">
          {{ editor.creating ? "add server" : "save entry" }}
        </BandButton>
        <BandButton
          class="mcp-editor-cancel"
          label="cancel"
          @click="cancelEditor">cancel</BandButton>
      </div>
    </div>
    <p
      v-if="docHint"
      class="mcp-doc-hint">{{ docHint }}</p>
    <p
      v-if="error"
      class="panel-status">
      {{ error }}
    </p>
    <p
      v-else-if="!loaded"
      class="panel-status">
      loading
    </p>
    <div
      v-else-if="rows.length === 0 && !query.trim()"
      class="mcp-empty">
      <Icon
        class="mcp-empty-icon"
        name="mcp"
        :size="20" />
      <p class="mcp-empty-text">{{ MCP_EMPTY_TEXT }}</p>
      <p class="mcp-empty-hint">{{ MCP_EMPTY_HINT }}</p>
    </div>
    <template v-else>
      <!--
        the row anatomy law - the filter HIDES rows, it never changes their shape.
      -->
      <p
        v-if="visibleRows.length === 0"
        class="panel-status mcp-none-matches">
        no matching servers
      </p>
      <ul class="mcp-rows">
        <li
          v-for="s in visibleRows"
          :key="rowKey(s)"
          class="mcp-row reg-row"
          :class="{ 'mcp-off': !serverEnabled(s) }"
          @contextmenu="onRowMenu($event, s)">
          <div class="mcp-row-main reg-row-head">
            <div class="reg-row-main">
              <span
                class="mcp-name reg-row-name"
                :title="s.name">{{ s.name }}</span>
              <span class="mcp-sub reg-row-sub">
                <span
                  v-if="s.transport"
                  class="mcp-pill"
                  title="transport">{{ s.transport }}</span>
                <span
                  class="mcp-state"
                  :title="statusLabel(s)">
                  <span
                    class="mcp-dot"
                    :class="`mcp-dot-${statusDot(s)}`"></span>
                  <span class="mcp-state-label">{{ statusLabel(s) }}</span>
                </span>
              </span>
            </div>
            <TogglePill
              class="reg-row-ctrl"
              :state="serverEnabled(s)"
              :disabled="busy !== null"
              :label="`${serverEnabled(s) ? 'disable' : 'enable'} ${s.name}`"
              @click="onToggle(s)" />
          </div>
          <p
            v-if="s.url || s.command"
            class="mcp-target"
            :title="s.url || s.command">
            {{ s.url || s.command }}
          </p>
          <!--
            tool CHIPS: wrapped inline pills - never the shredded zero-width columns.
          -->
          <div
            v-if="s.tools && s.tools.length"
            class="mcp-tools">
            <span
              v-for="t in s.tools"
              :key="t"
              class="mcp-tool"
              :title="t">{{ t }}</span>
          </div>
          <p
            v-else-if="serverEnabled(s)"
            class="mcp-none">
            no tools discovered
          </p>
          <!--
            THE ROW DETAIL (the menu's Open): the recorded failure in full - the state
            label ellipsizes it - and the delete arm. The entry form is the panel's one
            editor, above the rows.
          -->
          <div
            v-if="openName === s.name"
            class="mcp-detail">
            <p class="mcp-detail-note">{{ MCP_DETAIL_NOTE }}</p>
            <p
              v-if="s.error"
              class="mcp-detail-error">{{ s.error }}</p>
            <div
              v-if="confirming === s.name"
              class="mcp-confirm">
              <p class="mcp-confirm-text">
                delete {{ s.name }}? its mcp.yaml entry goes, and its connections close
              </p>
              <BandButton
                class="mcp-confirm-go"
                label="delete"
                :disabled="busy !== null"
                @click="removeServer(s)">delete</BandButton>
              <BandButton
                class="mcp-confirm-cancel"
                label="cancel"
                @click="confirming = ''">cancel</BandButton>
            </div>
          </div>
        </li>
      </ul>
    </template>
    </div>
  </section>
</template>

<script setup lang="ts">
  import { computed, onBeforeUnmount, onMounted, ref } from "vue";
  import BandButton from "~/components/ui/BandButton.vue";
  import KitInput from "~/components/ui/KitInput.vue";
  import KitSelect from "~/components/ui/KitSelect.vue";
  import KitTextarea from "~/components/ui/KitTextarea.vue";
  import { isNarrowWidth } from "./narrow";
  import { reloadMcpServers } from "./reload";
  import { deleteMcpServer } from "./remove";
  import { setMcpServerEnabled } from "./toggle";
  import { emptyDraft, draftOf, draftToBody, saveMcpServer, type McpDraft } from "./edit";
  import { openContextMenu } from "~/composables/contextMenu";
  import {
    CONFIG_DOCUMENTS,
    configDocumentView,
    fetchConfigDocument,
    openConfigDocument,
    type ConfigDocumentWire,
  } from "~/composables/configDocument";
  import { mcpMenuItems } from "./mcpMenu";
  import { uniqueServerName } from "./serversDocument";
  // the empty-state copy lives in its own PURE module.
  import { MCP_EMPTY_HINT, MCP_EMPTY_TEXT } from "./emptyState";
  import {
    MCP_DETAIL_NOTE,
    serverEnabled,
    serverRows,
    statusDot,
    statusLabel,
    type McpServerWire,
    type McpStatusWire,
  } from "./serverRows";
  import { filterMcpServers } from "./search";

  // Module-owned UI: the inspector's MCP tab content, sourced from GET /mcp/servers and
  // shipped by the mcp module itself (harness/mcp/ui/) through the module-UI composition.
  // Self-contained wiring (module UI carries its own wiring, the narrow.ts copy law). The
  // wire's `source` field is unread here; it stays for the helpers' contracts.
  const TRANSPORT_OPTIONS = [
    { value: "stdio", label: "stdio (command)" },
    { value: "http", label: "http (url)" },
  ];
  const rows = ref<McpServerWire[]>(serverRows({}));
  const loaded = ref(false);
  const error = ref("");
  const reloading = ref(false);

  // the in-band search - CLIENT-SIDE on the loaded listing (no new backend route). The
  // toggle still writes by exact server name, so a row hidden by the query keeps its
  // write target intact (the write path never routes through the filter).
  const query = ref("");
  const visibleRows = computed(() => filterMcpServers(rows.value, query.value));

  async function load(): Promise<void> {
    const res = await fetch("/mcp/servers");
    if (!res.ok) throw new Error(`GET /mcp/servers: ${res.status}`);
    const rep: McpStatusWire = await res.json();
    rows.value = serverRows(rep);
  }

  // the document half: the panel is mcp.yaml's home, so one read tells it whether the "+"
  // can write (and, when it cannot, the source's own sentence says why)
  const doc = ref<ConfigDocumentWire | null>(null);
  const docFault = ref("");

  const docWritable = computed(() => doc.value?.writable === true);
  const docView = computed(() =>
    doc.value ? configDocumentView(CONFIG_DOCUMENTS.mcp, doc.value) : null,
  );
  /** the one honest line under the band: the refusal when the door is shut, else "" */
  const docHint = computed(() => {
    if (docFault.value) return docFault.value;
    const view = docView.value;
    if (!view || view.writable) return "";
    return view.caption || view.readOnlyHint;
  });
  const addTitle = computed(() => {
    if (docWritable.value) return "add mcp server";
    if (!doc.value) return docHint.value || "reading mcp.yaml";
    return docHint.value || "mcp.yaml is read only";
  });

  async function loadDocument(): Promise<void> {
    try {
      doc.value = await fetchConfigDocument("mcp");
      docFault.value = "";
    } catch (e) {
      docFault.value = e instanceof Error ? e.message : String(e);
    }
  }

  // THE ONE ENTRY FORM: the band's + opens it on an empty draft, a row's Edit opens it
  // on the whole wire entry. Both save through POST /mcp/save - the yaml editor is never
  // the create path.
  const editor = ref<{ creating: boolean; draft: McpDraft } | null>(null);
  const editorError = ref("");

  // the per-server toggle POSTs /mcp/toggle: ONE click commits. busy holds the
  // committing row's name so a stacked double-click cannot overlap writes.
  const busy = ref<string | null>(null);

  // the row detail (the menu's Open) is one at a time; `confirming` is the delete arm
  // that detail carries, so a delete is never one click from a menu row.
  const openName = ref("");
  const confirming = ref("");

  function openDetail(s: McpServerWire) {
    openName.value = openName.value === s.name ? "" : s.name;
    confirming.value = "";
  }

  /** The "+": the create form. The draft starts on a name the listing does not carry,
      and the save is the schema-checked POST /mcp/save. */
  function startNew() {
    if (!docWritable.value) return;
    editor.value = { creating: true, draft: emptyDraft(uniqueServerName(rows.value)) };
    editorError.value = "";
  }

  function startEdit(s: McpServerWire) {
    confirming.value = "";
    editor.value = { creating: false, draft: draftOf(s) };
    editorError.value = "";
  }

  function cancelEditor() {
    editor.value = null;
    editorError.value = "";
  }

  /** The form's one write: POST /mcp/save answers the fresh listing, so the panel
      re-renders from server truth. A refusal keeps the draft (and its message) on screen. */
  async function saveEditor(): Promise<void> {
    if (busy.value !== null || !editor.value) return;
    const { body, error: problem } = draftToBody(editor.value.draft);
    if (!body) {
      editorError.value = problem;
      return;
    }
    busy.value = editor.value.draft.name;
    try {
      rows.value = serverRows(await saveMcpServer(body));
      error.value = "";
      cancelEditor();
    } catch (e) {
      editorError.value = e instanceof Error ? e.message : String(e);
    } finally {
      busy.value = null;
    }
  }

  function onToggle(s: McpServerWire) {
    if (busy.value !== null) return;
    apply(s);
  }

  /** THE ROW MENU: Open unfolds the detail, Edit opens the entry form, edit as yaml opens
      the document tab, Enable/Disable IS the pill, Delete arms the detail's one confirm. */
  function onRowMenu(e: MouseEvent, s: McpServerWire) {
    const items = mcpMenuItems(
      { enabled: serverEnabled(s) },
      {
        open: () => openDetail(s),
        edit: () => startEdit(s),
        openYaml: () => openConfigDocument("mcp"),
        toggle: () => onToggle(s),
        remove: () => {
          cancelEditor();
          openName.value = s.name;
          confirming.value = s.name;
        },
      },
    );
    if (items.length === 0) return;
    e.preventDefault();
    void openContextMenu(e.clientX, e.clientY, items);
  }

  // removeServer is the detail's confirm: POST /mcp/delete answers the fresh listing,
  // so the panel re-renders from server truth and never from its own guess.
  async function removeServer(s: McpServerWire): Promise<void> {
    if (busy.value !== null) return;
    busy.value = s.name;
    try {
      rows.value = serverRows(await deleteMcpServer(s.name));
      openName.value = "";
      confirming.value = "";
      error.value = "";
    } catch (e) {
      error.value = e instanceof Error ? e.message : String(e);
    } finally {
      busy.value = null;
    }
  }

  async function apply(s: McpServerWire) {
    const target = !serverEnabled(s);
    busy.value = s.name;
    try {
      const rep = await setMcpServerEnabled(s.name, target);
      rows.value = serverRows(rep);
      error.value = "";
    } catch (e) {
      error.value = e instanceof Error ? e.message : String(e);
    } finally {
      busy.value = null;
    }
  }

  function rowKey(s: McpServerWire): string {
    return s.name;
  }

  // the refresh: POST the reload route, then show the fresh listing. A failure lands on
  // the panel's existing error line; the previous rows stand (server truth never fakes
  // a swap).
  async function reload(): Promise<void> {
    if (reloading.value) return;
    reloading.value = true;
    try {
      const rep = await reloadMcpServers();
      rows.value = serverRows(rep);
      error.value = "";
    } catch (e) {
      error.value = e instanceof Error ? e.message : String(e);
    } finally {
      reloading.value = false;
    }
  }

  const rootEl = ref<HTMLElement | null>(null);
  const narrow = ref(false);
  let resizeObs: ResizeObserver | null = null;
  onMounted(() => {
    if (typeof ResizeObserver === "undefined" || !rootEl.value) return;
    // (same rAF deferral as the shell's useNarrow: the flip changes the
    // observed layout itself, so the callback must not mutate this frame)
    resizeObs = new ResizeObserver((entries) => {
      const pending = entries
        .map((e) => Math.round(e.contentRect.width))
        .filter((w) => w > 0);
      if (pending.length === 0) return;
      requestAnimationFrame(() => {
        if (resizeObs === null) return;
        for (const w of pending) narrow.value = isNarrowWidth(w);
      });
    });
    resizeObs.observe(rootEl.value);
    // mount measures NOW: a tab remount in place produces no further
    // resize entry, so the class must not wait for the next width
    // change (the shell's useNarrow does the same on mount)
    narrow.value = isNarrowWidth(Math.round(rootEl.value.getBoundingClientRect().width));
  });
  onBeforeUnmount(() => {
    resizeObs?.disconnect();
    resizeObs = null;
  });

  onMounted(async () => {
    void loadDocument();
    try {
      await load();
      error.value = "";
    } catch (e) {
      error.value = e instanceof Error ? e.message : String(e);
    }
    loaded.value = true;
  });
</script>

<style scoped>
  /*
   * the root stops being a flat scroll child - the TabBand stays fixed, the body owns
   * the scroll (structurally, never sticky).
   */
  .mcp-list {
    flex: 1;
    min-height: 0;
    min-width: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }
  .mcp-body {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    overflow-x: hidden;
    padding: 4px 12px 14px;
    display: flex;
    flex-direction: column;
    box-sizing: border-box;
  }
  .panel-status {
    font-size: 11px;
    opacity: 0.6;
  }
  /* the document line: the read-only refusal (or a splice fault) under the band */
  .mcp-doc-hint {
    margin: 0 0 4px;
    font-size: 10.5px;
    opacity: 0.6;
    overflow-wrap: anywhere;
  }
  .mcp-empty {
    flex: 1;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 2px;
    padding: 24px 12px;
    text-align: center;
  }
  .mcp-empty-icon {
    color: var(--text-dim, #8a8a92);
    opacity: 0.8;
    margin-bottom: 6px;
  }
  .mcp-empty-text {
    margin: 0;
    font-size: 12.5px;
    opacity: 0.75;
  }
  .mcp-empty-hint {
    margin: 2px 0 0;
    font-size: 11px;
    color: var(--text-dim, #8a8a92);
  }
  .mcp-rows {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
  }
  .mcp-name {
    min-width: 0;
  }
  .mcp-pill {
    font-family: var(--mono);
    font-size: 9px;
    letter-spacing: 0.05em;
    text-transform: uppercase;
    line-height: 1.3;
    padding: 1px 6px;
    border: 1px solid color-mix(in srgb, currentcolor 25%, transparent);
    border-radius: var(--r-chip);
    opacity: 0.75;
    flex-shrink: 0;
  }
  .mcp-state {
    margin-left: auto;
    display: inline-flex;
    align-items: center;
    gap: 5px;
    min-width: 0;
    max-width: 100%;
    font-size: 11px;
    opacity: 0.7;
  }
  .mcp-state-label {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  /*
   * the status dot: --ok for a live connection, --err for a recorded failure, dim for
   * disabled/not connected - never color-only (the label rides beside it, the status
   * glyph law).
   */
  .mcp-dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    flex-shrink: 0;
  }
  .mcp-dot-ok {
    background: var(--ok);
  }
  .mcp-dot-err {
    background: var(--err);
  }
  .mcp-dot-off {
    background: var(--text-dim);
  }
  .mcp-target {
    margin: 0;
    font-size: 10.5px;
    opacity: 0.5;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .mcp-tools {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
    min-width: 0;
    margin-top: 3px;
  }
  .mcp-tool {
    font-family: var(--mono);
    font-size: 10.5px;
    line-height: 1.4;
    color: var(--text-dim);
    padding: 2px 7px;
    border: 1px solid color-mix(in srgb, currentcolor 15%, transparent);
    border-radius: var(--r-chip);
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .mcp-none {
    margin: 0;
    font-size: 10.5px;
    opacity: 0.5;
  }
  /* the row detail: the same left gutter as the target/chips, one hairline above */
  .mcp-detail {
    margin-top: 4px;
    padding-top: 4px;
    border-top: 1px solid color-mix(in srgb, currentcolor 10%, transparent);
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .mcp-detail-note {
    margin: 0;
    font-size: 10.5px;
    opacity: 0.55;
  }
  .mcp-detail-error {
    margin: 0;
    font-size: 10.5px;
    color: var(--err);
    overflow-wrap: anywhere;
  }
  .mcp-confirm {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
  }
  .mcp-confirm-text {
    margin: 0;
    font-size: 10.5px;
    opacity: 0.75;
  }
  .mcp-confirm-go,
  .mcp-confirm-cancel {
    font: inherit;
    font-size: 10.5px;
    color: inherit;
    background: none;
    border: 1px solid color-mix(in srgb, currentcolor 25%, transparent);
    border-radius: var(--r-chip);
    padding: 1px 8px;
    cursor: pointer;
  }
  .mcp-confirm-go:hover:not(:disabled):not([aria-disabled="true"]),
  .mcp-confirm-cancel:hover:not(:disabled):not([aria-disabled="true"]) {
    background: none;
  }
  /* the entry form: one field per line, the name and transport fixed (identity) */
  .mcp-editor {
    display: flex;
    flex-direction: column;
    gap: 4px;
    margin-bottom: 8px;
    padding: 6px 0 8px;
    border-bottom: 1px solid color-mix(in srgb, currentcolor 10%, transparent);
  }
  .mcp-editor-title {
    margin: 0;
    font-size: 11px;
    opacity: 0.7;
  }
  .mcp-editor-field {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-width: 0;
  }
  .mcp-editor-label {
    font-size: 10px;
    opacity: 0.55;
  }
  .mcp-editor-field .model-chip,
  .mcp-editor-input {
    font: inherit;
    font-family: var(--mono);
    font-size: 10.5px;
    color: inherit;
    background: color-mix(in srgb, currentcolor 5%, transparent);
    border: 1px solid color-mix(in srgb, currentcolor 20%, transparent);
    border-radius: var(--r-chip);
    padding: 2px 6px;
    min-width: 0;
    resize: vertical;
  }
  .mcp-editor-input[readonly] {
    opacity: 0.6;
  }
  .mcp-editor-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }
  .mcp-editor-save,
  .mcp-editor-cancel {
    font: inherit;
    font-size: 10.5px;
    color: inherit;
    background: none;
    border: 1px solid color-mix(in srgb, currentcolor 25%, transparent);
    border-radius: var(--r-chip);
    padding: 1px 8px;
    cursor: pointer;
  }
  .mcp-editor-save:hover:not(:disabled):not([aria-disabled="true"]),
  .mcp-editor-cancel:hover:not(:disabled):not([aria-disabled="true"]) {
    background: none;
  }
  .mcp-editor-save:disabled,
  .mcp-editor-save[aria-disabled="true"] {
    opacity: 0.4;
    cursor: default;
  }
  .mcp-editor-save {
    --band-tool-tone: var(--ok);
    color: var(--ok);
  }
  .mcp-confirm-go:disabled,
  .mcp-confirm-go[aria-disabled="true"] {
    opacity: 0.4;
    cursor: default;
  }
  .mcp-confirm-go {
    --band-tool-tone: var(--err);
    color: var(--err);
  }
  .mcp-off .mcp-name,
  .mcp-off .mcp-state {
    opacity: 0.55;
  }
  .mcp-off .mcp-tools {
    opacity: 0.45;
  }
  /*
   * narrow: the module-UI recipe - condensed chrome; the subtitle line truncates as one
   * (the state never wraps off the row); the chips keep their wrap+ellipsis law at any
   * width.
   */
  .mcp-list.narrow {
    padding: 0;
  }
  .mcp-list.narrow .mcp-body {
    padding: 4px 8px 10px;
  }
</style>