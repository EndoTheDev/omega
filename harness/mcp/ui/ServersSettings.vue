<template>
  <!-- the document is the source of truth: this tab lists what the file holds and hands
       the whole text to one editor - no field is hidden, reordered or renamed here -->
  <div class="settings-mcp" :class="{ narrow: narrow }">
    <p v-if="caption" class="settings-mcp-caption">{{ caption }}</p>
    <p v-if="loadError" class="settings-mcp-error" role="alert">{{ loadError }}</p>
    <template v-else-if="loaded">
      <ul v-if="rows.length" class="settings-mcp-rows">
        <li v-for="row in rows" :key="row.name" class="settings-mcp-row">
          <span class="settings-mcp-name">{{ row.name }}</span>
          <span class="settings-mcp-transport">{{ row.transport }}</span>
          <span v-if="!row.enabled" class="settings-mcp-off">disabled</span>
        </li>
      </ul>
      <p v-else class="settings-mcp-empty">no servers configured</p>
      <p v-if="addFault" class="settings-mcp-error" role="alert">{{ addFault }}</p>
      <div class="settings-mcp-actions">
        <button
          class="settings-mcp-add"
          type="button"
          :disabled="!writable"
          @click="addServer">
          add server
        </button>
        <span class="settings-mcp-hint">{{ actionHint }}</span>
      </div>
      <div ref="editorWrap" class="settings-mcp-editor">
        <YamlEditor
          ref="editorEl"
          v-model="text"
          :label="editorLabel"
          :writer="writer"
          hint="ctrl+enter saves; the bridge reloads on save"
          @saved="onSaved" />
      </div>
    </template>
    <p v-else class="panel-status">loading</p>
  </div>
</template>

<script setup lang="ts">
  import { computed, nextTick, onMounted, ref, watch } from "vue";
  import YamlEditor from "../../../webui/app/components/settings/YamlEditor.vue";
  import {
    documentRows,
    uniqueServerName,
    withServer,
    type McpDocumentRow,
  } from "./serversDocument";

  /** the wire body of GET/PUT /mcp/yaml (harness/mcp/rawdoc.go) */
  interface RawDocumentWire {
    path: string;
    source: string;
    writable: boolean;
    reason?: string;
    text: string;
  }

  defineProps<{ narrow?: boolean }>();

  const emit = defineEmits<{
    (e: "count", count: number): void;
  }>();

  const text = ref("");
  const rows = ref<McpDocumentRow[]>([]);
  const meta = ref<RawDocumentWire | null>(null);
  const loaded = ref(false);
  const loadError = ref<string | null>(null);
  const addFault = ref<string | null>(null);
  const editorWrap = ref<HTMLElement | null>(null);

  const writable = computed(() => meta.value?.writable === true);
  const editorLabel = computed(() => "mcp.yaml");
  const caption = computed(() => {
    const doc = meta.value;
    if (!doc) return "";
    if (doc.reason) return doc.reason;
    return doc.path ? `${doc.source} - ${doc.path}` : "";
  });
  const actionHint = computed(() =>
    writable.value
      ? "splices a skeleton entry into the document - save it once it is filled in"
      : "read only: the live servers come from a source this tab cannot write",
  );

  // reactive: the document arrives AFTER setup, so a plain const would pin the editor
  // read-only for the life of the tab
  const writer = computed(() => (writable.value ? saveDocument : null));

  /** saveDocument is the editor's only door out: the shared save path parse-checks the
      text before this runs, and a refusal comes back as one line. */
  async function saveDocument(value: string): Promise<RawDocumentWire> {
    const res = await fetch("/mcp/yaml", {
      method: "PUT",
      headers: { "Content-Type": "text/yaml" },
      body: value,
    });
    if (!res.ok) {
      const sentence = (await res.text()).trim().split("\n")[0];
      throw new Error(sentence || `PUT /mcp/yaml: ${res.status}`);
    }
    return (await res.json()) as RawDocumentWire;
  }

  async function refreshRows() {
    rows.value = await documentRows(text.value);
    emit("count", rows.value.length);
  }

  async function load() {
    try {
      const res = await fetch("/mcp/yaml", { cache: "no-store" });
      if (!res.ok) {
        const sentence = (await res.text()).trim().split("\n")[0];
        throw new Error(sentence || `GET /mcp/yaml: ${res.status}`);
      }
      const doc = (await res.json()) as RawDocumentWire;
      meta.value = doc;
      text.value = doc.text;
      loaded.value = true;
      await refreshRows();
    } catch (err) {
      loadError.value = err instanceof Error ? err.message : String(err);
    }
  }

  // the list follows the edit, not the keystroke: a parse per character would jank a
  // long document for a summary the user reads after the fact
  let rowTimer: ReturnType<typeof setTimeout> | undefined;
  watch(text, () => {
    if (rowTimer) clearTimeout(rowTimer);
    rowTimer = setTimeout(() => void refreshRows(), 200);
  });

  /** onSaved adopts the document as the file now reads it (masks back on), so the next
      edit is measured against what actually landed. */
  function onSaved(value: unknown) {
    const doc = value as RawDocumentWire | null;
    if (doc && typeof doc.text === "string") {
      meta.value = doc;
      text.value = doc.text;
    }
    addFault.value = null;
    void refreshRows();
  }

  function addServer() {
    const result = withServer(text.value, uniqueServerName(rows.value));
    if (!result.added) {
      addFault.value = result.fault ?? null;
      return;
    }
    addFault.value = null;
    // an EDIT, so the spliced entry stays unsaved until the user saves it
    editorEl.value?.applyText(result.text);
    void nextTick(() => editorWrap.value?.querySelector("textarea")?.focus());
  }

  const editorEl = ref<{ applyText: (next: string) => void } | null>(null);

  onMounted(() => {
    void load();
  });
</script>

<style scoped>
  .settings-mcp {
    display: flex;
    flex-direction: column;
    gap: 8px;
    min-width: 0;
  }
  .settings-mcp-caption {
    margin: 0;
    overflow: hidden;
    color: var(--text-dim);
    font-family: var(--mono);
    font-size: 10.5px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .settings-mcp.narrow .settings-mcp-caption {
    overflow-wrap: anywhere;
    white-space: normal;
  }
  .settings-mcp-rows {
    margin: 0;
    padding: 0;
    list-style: none;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .settings-mcp-row {
    display: flex;
    gap: 8px;
    align-items: baseline;
    min-width: 0;
    padding: 2px 0;
  }
  .settings-mcp-name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    font-family: var(--mono);
    font-size: 11.5px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .settings-mcp-transport,
  .settings-mcp-off,
  .settings-mcp-hint {
    flex: none;
    color: var(--text-dim);
    font-size: 10.5px;
  }
  .settings-mcp-transport {
    font-family: var(--mono);
  }
  .settings-mcp-empty {
    margin: 0;
    color: var(--text-dim);
    font-size: 11.5px;
  }
  .settings-mcp-actions {
    display: flex;
    gap: 8px;
    align-items: baseline;
    min-width: 0;
  }
  .settings-mcp-add {
    flex: none;
    padding: 2px 10px;
    border: 1px solid var(--stroke);
    border-radius: var(--r-chip);
    background: var(--z1);
    color: var(--text);
    font: inherit;
    font-size: 11px;
    cursor: pointer;
  }
  .settings-mcp-add:hover:not(:disabled) {
    border-color: var(--accent);
  }
  .settings-mcp-add:disabled {
    color: var(--text-dim);
    cursor: default;
  }
  .settings-mcp-hint {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .settings-mcp-error {
    margin: 0;
    overflow: hidden;
    color: var(--err, var(--accent));
    font-size: 11px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .settings-mcp-editor {
    min-width: 0;
  }
</style>
