<template>
  <div class="yaml-editor">
    <div class="yaml-editor-head">
      <span class="yaml-editor-label">{{ label }}</span>
      <span v-if="dirty" class="yaml-editor-dirty">unsaved</span>
    </div>
    <KitTextarea
      class="yaml-editor-text"
      :model-value="modelValue"
      :aria-label="label"
      :read-only="!writer"
      rows="12"
      spellcheck="false"
      autocomplete="off"
      @update:model-value="onValue"
      @keydown.ctrl.enter.prevent="save"
      @keydown.meta.enter.prevent="save" />
    <p v-if="error" class="yaml-editor-error" role="alert" :title="error">{{ error }}</p>
    <div v-if="writer" class="yaml-editor-actions">
      <BandButton
        class="yaml-editor-save"
        label="save"
        :disabled="busy || !dirty"
        @click="save">{{ busy ? "saving…" : "save" }}</BandButton>
      <BandButton
        class="yaml-editor-revert"
        label="revert"
        :disabled="busy || !dirty"
        @click="revert">revert</BandButton>
      <span class="yaml-editor-hint">{{ hint }}</span>
    </div>
  </div>
</template>

<script setup lang="ts">
  import { computed, ref, watch } from "vue";
  import { saveYamlText, type YamlWriter } from "../../composables/yaml";
  import BandButton from "../ui/BandButton.vue";
  import KitTextarea from "../ui/KitTextarea.vue";

  const props = withDefaults(
    defineProps<{
      /** the YAML text this editor shows; the parent owns it */
      modelValue: string;
      /** the editor's name - the textarea's own label */
      label?: string;
      /** the one door out; omitted, the editor is a viewer with no save affordance */
      writer?: YamlWriter | null;
      hint?: string;
    }>(),
    { label: "yaml", writer: null, hint: "ctrl+enter saves (cmd+enter on mac)" },
  );

  const emit = defineEmits<{
    "update:modelValue": [text: string];
    /** the writer's answer after a save the parse check let through */
    saved: [value: unknown];
  }>();

  const busy = ref(false);
  const error = ref<string | null>(null);
  // the document as the editor believes it is on disk; dirty is measured against it
  const baseline = ref(props.modelValue);
  // the last text this editor emitted - a change that is not it came from outside
  let emitted = props.modelValue;

  const dirty = computed(() => props.modelValue !== baseline.value);

  function onValue(text: string) {
    emitted = text;
    emit("update:modelValue", text);
  }

  watch(
    () => props.modelValue,
    (text) => {
      // our own edit echoing back is not a new baseline; a document the parent replaced
      // after a save (or a refetch) is, and it retires the old error with it
      if (text === emitted) return;
      emitted = text;
      baseline.value = text;
      error.value = null;
    },
  );

  async function save() {
    if (!props.writer || busy.value || !dirty.value) return;
    // the document in flight: the baseline is what the writer took, so keystrokes
    // typed during the round-trip stay dirty instead of being called saved
    const text = props.modelValue;
    busy.value = true;
    error.value = null;
    const result = await saveYamlText(text, props.writer);
    error.value = result.line;
    if (result.saved) {
      baseline.value = text;
      emit("saved", result.value);
    }
    busy.value = false;
  }

  function revert() {
    emitted = baseline.value;
    error.value = null;
    emit("update:modelValue", baseline.value);
  }

  // applyText replaces the document as an EDIT: the baseline stays what the file holds,
  // so the change is dirty and the next save carries it. A tab that splices text in (the
  // mcp section's add) uses this - writing modelValue directly reads as a refetch above.
  function applyText(next: string) {
    emitted = next;
    emit("update:modelValue", next);
  }

  // a tab that saves the whole document at once drives this instead of the button
  defineExpose({ save, revert, applyText, dirty, error, busy });
</script>

<style scoped>
  .yaml-editor {
    display: flex;
    flex-direction: column;
    gap: 6px;
    min-width: 0;
  }
  .yaml-editor-head {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }
  .yaml-editor-label {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    color: var(--text-dim);
    font-family: var(--mono);
    font-size: 11px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .yaml-editor-dirty {
    flex: none;
    color: var(--accent);
    font-size: 10.5px;
  }
  .yaml-editor-text {
    width: 100%;
    min-height: 180px;
    margin: 0;
    padding: 8px;
    border: 1px solid var(--stroke);
    border-radius: 6px;
    background: var(--z0);
    color: var(--text);
    font-family: var(--mono);
    font-size: 12px;
    line-height: 1.45;
    tab-size: 2;
    resize: vertical;
  }
  .yaml-editor-text:focus-visible {
    outline: 1px solid var(--accent);
    outline-offset: -1px;
  }
  /* one fault is one ROW: the full sentence rides the row's title */
  .yaml-editor-error {
    margin: 0;
    overflow: hidden;
    color: var(--err, var(--accent));
    font-size: 11px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .yaml-editor-actions {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .yaml-editor-actions > button {
    flex: none;
    min-width: 88px;
    padding: 3px 10px;
    border: 1px solid var(--stroke);
    border-radius: var(--r-chip);
    background: var(--z1);
    color: var(--text);
    font: inherit;
    font-size: 11px;
    cursor: pointer;
  }
  .yaml-editor-actions > button:hover:not(:disabled):not([aria-disabled="true"]) {
    border-color: var(--accent);
  }
  .yaml-editor-actions > button:disabled,
  .yaml-editor-actions > button[aria-disabled="true"] {
    color: var(--text-dim);
    cursor: default;
  }
  .yaml-editor-hint {
    margin-left: auto;
    color: var(--text-dim);
    font-size: 10.5px;
  }
</style>
