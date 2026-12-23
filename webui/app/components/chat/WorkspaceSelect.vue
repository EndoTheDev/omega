<template>
  <!--
    Session workspace picker: the chip rides the same interactive treatment as its row
    neighbors (.model-chip: full contrast, chevron, shared narrow squeeze) and shows the
    CURRENT workspace value - "no workspace" is the empty state, never the static word.
  -->
  <div class="ws-select">
    <BandButton
      class="ws-btn"
      :class="variant === 'bar' ? 'ws-bar-btn' : 'model-chip'"
      :label="browseLabel || baseName || 'no workspace'"
      :title="btnTitle"
      :aria-expanded="open"
      @click="toggle">
      <span
        v-if="browseLabel"
        class="chip-name">{{ browseLabel }}</span>
      <span
        v-else-if="workspace"
        class="chip-name">{{ baseName }}</span>
      <span
        v-else
        class="chip-name ws-unset">no workspace</span>
      <span
        class="chev"
        aria-hidden="true">▾</span>
    </BandButton>
    <div
      v-if="open"
      class="ws-pop">
      <div class="ws-pop-head">
        <span
          class="ws-crumb"
          :title="current.path">{{ current.path || "/" }}</span>
        <BandButton
          v-if="current.parent"
          class="ws-up"
          label="parent directory"
          title="parent directory"
          @click="go(current.parent)">&uarr;</BandButton>
        <BandButton
          class="ws-close"
          label="close the workspace picker"
          title="close the workspace picker"
          @click="toggle">×</BandButton>
      </div>
      <div class="ws-dirs">
        <BandButton
          v-for="d in listing?.dirs ?? []"
          :key="d.path"
          class="ws-dir"
          :label="d.name"
          :title="d.path"
          @click="go(d.path)">{{ d.name }}<span class="ws-slash">/</span></BandButton>
        <p
          v-if="listing && !listing.dirs.length"
          class="ws-empty">no visible subdirectories</p>
        <p
          v-if="error"
          class="ws-error">{{ error }}</p>
      </div>
      <div class="ws-apply-row">
        <BandButton
          class="ws-apply"
          :label="`use ${current.path || '/'}`"
          @click="applyCurrent">use {{ current.path || "/" }}</BandButton>
        <BandButton
          v-if="workspace"
          class="ws-clear"
          label="clear"
          @click="clear">clear</BandButton>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
  import { computed, onBeforeUnmount, onMounted, ref } from "vue";
  import BandButton from "../ui/BandButton.vue";
  import { browseWorkspaces, type WorkspaceListing } from "../../composables/omega";

  const props = defineProps<{
    workspace?: string;
    browseLabel?: string;
    variant?: "composer" | "bar";
  }>();

  const emit = defineEmits<{
    (e: "update:workspace", value: string): void;
  }>();

  const open = ref(false);
  const listing = ref<WorkspaceListing | null>(null);
  const error = ref("");

  const baseName = computed(() => {
    const p = props.workspace ?? "";
    return p.split("/").filter(Boolean).pop() ?? p;
  });

  const btnTitle = computed(() =>
    props.browseLabel
      ? "browse for the default workspace folder"
      : props.workspace
        ? `workspace: ${props.workspace}`
        : "pick the working folder",
  );

  function toggle() {
    open.value = !open.value;
    if (open.value) {
      go(props.workspace || "/");
    }
  }

  async function go(path: string) {
    error.value = "";
    try {
      listing.value = await browseWorkspaces(path === "/" ? undefined : path);
    } catch (e) {
      error.value = e instanceof Error ? e.message : String(e);
    }
  }

  const current = computed<WorkspaceListing>(
    () => listing.value ?? { path: "", parent: "", dirs: [] },
  );

  function applyCurrent() {
    if (!current.value.path) {
      error.value = "pick a directory first";
      return;
    }
    emit("update:workspace", current.value.path);
    open.value = false;
  }

  function clear() {
    emit("update:workspace", "");
    open.value = false;
  }

  function onDocClick(e: MouseEvent) {
    if (!open.value) return;
    if (!(e.target instanceof Element) || !e.target.closest(".ws-select")) {
      open.value = false;
    }
  }
  onMounted(() => document.addEventListener("mousedown", onDocClick));
  onBeforeUnmount(() => document.removeEventListener("mousedown", onDocClick));
</script>

<style scoped>
  .ws-select {
    position: relative;
  }
  /*
   * the chip borrows the global.model-chip treatment.
   */
  .ws-unset {
    opacity: 0.55;
    font-style: italic;
  }
  .ws-pop {
    position: absolute;
    bottom: calc(100% + 10px);
    left: 0;
    z-index: 30;
    width: 320px;
    max-height: 280px;
    display: flex;
    flex-direction: column;
    background: var(--z2, #26262a);
    border: 1px solid var(--stroke, #2e2e31);
    border-radius: 8px;
    padding: 8px;
    gap: 6px;
    box-shadow: var(--shadow-2, 0 8px 30px rgba(0, 0, 0, 0.5));
    overflow: hidden;
  }
  .ws-pop-head {
    display: flex;
    align-items: center;
    gap: 4px;
    padding-bottom: 4px;
    border-bottom: 1px solid var(--stroke, #2e2e31);
  }
  .ws-crumb {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 11px;
    color: var(--text, #e8e8ea);
    opacity: 0.95;
    font-family: var(--mono, monospace);
  }
  .ws-dirs {
    min-height: 0;
    overflow: auto;
    flex: 1;
    display: flex;
    flex-direction: column;
    gap: 1px;
    padding: 2px 2px;
  }
  .ws-dir {
    display: inline-flex;
    align-items: center;
    justify-content: flex-start;
    background: none;
    border: none;
    cursor: pointer;
    text-align: left;
    font: inherit;
    font-size: 12px;
    padding: 4px 8px;
    border-radius: 4px;
    color: inherit;
  }
  .ws-dir:hover {
    background: rgba(255, 255, 255, 0.08);
  }
  .ws-slash {
    opacity: 0.6;
  }
  .ws-empty {
    font-size: 11px;
    color: var(--text-dim, #9a9ba1);
    padding: 4px 8px;
    margin: 0;
  }
  .ws-error {
    font-size: 11px;
    color: #e66;
    padding: 4px 8px;
    margin: 0;
  }
  .ws-apply-row {
    display: flex;
    gap: 6px;
    align-items: center;
    padding-top: 6px;
    border-top: 1px solid var(--stroke, #2e2e31);
  }
  .ws-apply,
  .ws-clear,
  .ws-close,
  .ws-up {
    background: none;
    border: 1px solid var(--stroke, #2e2e31);
    border-radius: 5px;
    cursor: pointer;
    font: inherit;
    font-size: 11px;
    padding: 4px 9px;
    color: inherit;
  }
  .ws-apply {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .ws-apply:hover:not(:disabled):not([aria-disabled="true"]),
  .ws-clear:hover:not(:disabled):not([aria-disabled="true"]),
  .ws-up:hover:not(:disabled):not([aria-disabled="true"]) {
    background: none;
    border-color: var(--text-dim, #9a9ba1);
    color: var(--text, #e8e8ea);
  }
  .ws-close {
    flex: none;
    font-size: 12px;
    line-height: 1;
    padding: 3px 8px;
    color: var(--text-dim, #9a9ba1);
  }
  .ws-close:hover:not(:disabled):not([aria-disabled="true"]) {
    background: none;
    color: var(--text, #e8e8ea);
    border-color: var(--text-dim, #9a9ba1);
  }
  .ws-bar-btn[aria-disabled="true"] {
    opacity: 0.75;
    cursor: default;
  }
</style>