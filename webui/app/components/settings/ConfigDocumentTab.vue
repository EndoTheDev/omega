<template>
  <!-- one config document, one editor: the tab IS mcp.yaml / crons.yaml as text, read from
       and written through the capsule's raw-document door -->
  <div
    ref="rootEl"
    class="config-document"
    :class="{ narrow }">
    <p
      v-if="caption"
      class="config-document-caption"
      :title="caption">{{ caption }}</p>
    <p
      v-if="loadError"
      class="config-document-error"
      role="alert">{{ loadError }}</p>
    <template v-else-if="loaded">
      <p
        v-if="!writable"
        class="config-document-readonly">{{ readOnlyHint }}</p>
      <div class="config-document-editor">
        <YamlEditor
          ref="editorEl"
          v-model="text"
          :label="spec.file"
          :writer="writer"
          :hint="editorHint"
          @saved="onSaved" />
      </div>
    </template>
    <p
      v-else
      class="panel-status">
      loading
    </p>
  </div>
</template>

<script setup lang="ts">
  import { computed, nextTick, onMounted, ref, watch } from "vue";
  import { useNarrow } from "../../composables/narrow";
  import YamlEditor from "./YamlEditor.vue";
  import {
    CONFIG_DOCUMENTS,
    configDocumentDraftRev,
    configDocumentView,
    fetchConfigDocument,
    saveConfigDocument,
    takeConfigDocumentDraft,
    type ConfigDocument,
    type ConfigDocumentWire,
  } from "../../composables/configDocument";

  const props = defineProps<{ doc: ConfigDocument }>();

  const rootEl = ref<HTMLElement | null>(null);
  const narrow = useNarrow(rootEl);

  const spec = computed(() => CONFIG_DOCUMENTS[props.doc]);
  const text = ref("");
  const caption = ref("");
  const writable = ref(false);
  const readOnlyHint = ref("");
  const loaded = ref(false);
  const loadError = ref<string | null>(null);
  // the editor decides what "unsaved" means, so a draft enters through its own seam
  const editorEl = ref<{ applyText: (next: string) => void } | null>(null);

  // reactive: the document arrives AFTER setup, so a plain const would pin the editor
  // read-only for the life of the tab
  const writer = computed(() =>
    writable.value ? (value: string) => saveConfigDocument(props.doc, value) : null,
  );
  const editorHint = computed(() =>
    writable.value ? spec.value.saveHint : spec.value.readOnlyHint,
  );

  function adopt(wire: ConfigDocumentWire): void {
    const view = configDocumentView(spec.value, wire);
    text.value = view.text;
    caption.value = view.caption;
    writable.value = view.writable;
    readOnlyHint.value = view.readOnlyHint;
  }

  async function load(): Promise<void> {
    try {
      adopt(await fetchConfigDocument(props.doc));
      loaded.value = true;
      // the editor mounts on the loaded flag; the draft lands after it exists, through
      // applyText, so the editor keeps the file's text as its baseline and reads unsaved
      await nextTick();
      applyDraft();
    } catch (err) {
      loadError.value = err instanceof Error ? err.message : String(err);
    }
  }

  /** applyDraft mounts the text a caller handed through the door (the mcp panel's "+")
      as an UNSAVED edit: the tab opens on the file's own text, the splice rides dirty.
      The draft is taken once and held until the editor exists (a tick can land between
      the load settling and the editor's mount). */
  let holdDraft: string | undefined;
  function applyDraft(): void {
    if (holdDraft === undefined) {
      const parked = takeConfigDocumentDraft(props.doc);
      if (parked === undefined) return;
      holdDraft = parked;
    }
    if (!loaded.value) return;
    // a read-only document has no edit to mount - the draft dies with the refusal
    if (!writable.value) {
      holdDraft = undefined;
      return;
    }
    if (!editorEl.value) return;
    editorEl.value.applyText(holdDraft);
    holdDraft = undefined;
  }

  // the draft lands when all three hold: the door ticked, the document loaded, the editor
  // is mounted. A live tab is focused, never remounted, so only this tick reaches it.
  watch([configDocumentDraftRev, loaded, editorEl], () => applyDraft());

  /** onSaved adopts the document as the file now reads it, so the next edit is measured
      against what actually landed. */
  function onSaved(value: unknown): void {
    const wire = value as ConfigDocumentWire | null;
    if (wire && typeof wire.text === "string") adopt(wire);
  }

  onMounted(() => {
    void load();
  });
</script>

<style scoped>
  .config-document {
    display: flex;
    flex-direction: column;
    gap: 8px;
    min-width: 0;
    height: 100%;
    overflow: auto;
    padding: 10px 12px 12px;
  }
  .config-document-caption {
    margin: 0;
    overflow: hidden;
    color: var(--text-dim);
    font-family: var(--mono);
    font-size: 10.5px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .config-document.narrow .config-document-caption {
    overflow-wrap: anywhere;
    white-space: normal;
  }
  .config-document-readonly {
    margin: 0;
    color: var(--text-dim);
    font-size: 11px;
  }
  .config-document-error {
    margin: 0;
    overflow: hidden;
    color: var(--err, var(--accent));
    font-size: 11px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .config-document.narrow .config-document-error {
    overflow-wrap: anywhere;
    white-space: normal;
  }
  .config-document-editor {
    min-width: 0;
  }
  .config-document-editor :deep(.yaml-editor-text) {
    min-height: 60vh;
  }
</style>
