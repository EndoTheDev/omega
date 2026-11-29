<template>
  <!--
    Named provider instances. The list REPLACES the server's list on save. Four fields
    per row: name, type, host, api key. The host is free text - the operator decides what
    endpoint a row names, in whatever shape they use. The key is write-only: the stored
    secret never comes back, the cell renders the wire's mask, a typed value overwrites
    it, and an empty cell keeps it. The row named "default" is the primary and never
    leaves the list; a removed instance strands its sessions - their next send fails
    loudly, never a silent fallback.
  -->
  <div class="providers-editor">
    <p class="provider-hint">
      every provider is a named instance: a name, its type, a host and an
      api key - the model pickers (chat picker and the slot knobs below)
      group that endpoint's models under its name. the host is free text:
      whatever you type is the endpoint omega calls. the api key is
      write-only - a saved key renders masked, typing a new one replaces
      it, an empty cell keeps it.
      the row named "default" is the provider the agent serves: it may not
      be renamed or removed here (edit config.yaml), its type is yours to
      change
    </p>
    <div
      v-for="(inst, i) in rows"
      :key="i"
      class="provider-row"
      :data-instance="inst.name || undefined">
      <div class="provider-row-fields">
        <label class="provider-cell">
          <span>name</span>
          <input
            class="setting-input"
            type="text"
            autocomplete="off"
            spellcheck="false"
            placeholder="my-ollama"
            :value="inst.name"
            :readonly="isPrimary(inst)"
            :aria-label="`instance ${i + 1} name`"
            @input="setRow(i, 'name', ($event.target as HTMLInputElement).value)" />
        </label>
        <label class="provider-cell">
          <span>type</span>
          <BandSelect
            class="setting-select"
            :model-value="inst.type"
            :options="types"
            label="instance type"
            drop="down"
            @update:model-value="setRow(i, 'type', $event)" />
        </label>
        <!-- free text, no validation wall and no scheme forcing: the operator decides
             what the endpoint is, omega calls whatever the row names -->
        <label class="provider-cell provider-host">
          <span>host</span>
          <input
            class="setting-input"
            type="text"
            autocomplete="off"
            spellcheck="false"
            placeholder="host or url"
            :value="inst.host"
            :aria-label="`instance ${i + 1} host`"
            @input="setRow(i, 'host', ($event.target as HTMLInputElement).value)" />
        </label>
        <!-- WRITE-ONLY: the wire carries only the mask, focus selects it so the first
             keystroke replaces the secret instead of appending to the dots, and an empty
             cell submits "" - the server's keep path -->
        <label class="provider-cell">
          <span>api key</span>
          <input
            class="setting-input"
            type="password"
            autocomplete="new-password"
            spellcheck="false"
            placeholder="type a key"
            :value="inst.api_key"
            :aria-label="`instance ${i + 1} api key`"
            @focus="selectMasked"
            @input="setRow(i, 'api_key', ($event.target as HTMLInputElement).value)" />
        </label>
        <button
          class="provider-remove"
          type="button"
          :disabled="isPrimary(inst)"
          :aria-label="`remove instance ${inst.name || i + 1}`"
          @click="removeRow(i)">
          remove
        </button>
      </div>
    </div>
    <button
      class="provider-add"
      type="button"
      @click="addRow">
      add instance
    </button>
    <p class="provider-add-note">
      a new instance saves with whatever its row carries - name, type, host
      and key ride together
    </p>
  </div>
</template>

<script setup lang="ts">
  import { computed } from "vue";
  import type { SettingKnob, ProviderInstanceRow } from "~/composables/omega";
  // THE shared listbox - never a native select popup (OS chrome over the panes)
  import BandSelect from "../ui/BandSelect.vue";

  const props = defineProps<{
    knob: SettingKnob;
    value: ProviderInstanceRow[];
  }>();

  const emit = defineEmits<{
    (e: "update", value: ProviderInstanceRow[]): void;
  }>();

  const types: { value: string; label: string }[] = [
    { value: "ollama", label: "ollama" },
    { value: "openai", label: "openai" },
    { value: "anthropic", label: "anthropic" },
  ];

  const rows = computed<ProviderInstanceRow[]>(() => props.value ?? []);

  // The primary is the row named "default": its name is the contract, and the server
  // refuses a list without it.
  const PRIMARY = "default";
  const isPrimary = (row: ProviderInstanceRow): boolean => row.name === PRIMARY;

  // The wire's secret marker (cmd/omega's maskedSecret): the server never sends the
  // plain key, so a stored row's api_key IS this string and the cell renders it as dots.
  const MASKED_KEY = "****";

  // Focus selects the mask, so the first keystroke replaces the stored secret instead of
  // appending to the dots. A typed value is left alone.
  function selectMasked(event: Event) {
    const el = event.target as HTMLInputElement;
    if (el.value === MASKED_KEY) el.select();
  }

  function setRow(i: number, key: keyof ProviderInstanceRow, value: string) {
    if (key === "name" && isPrimary(rows.value[i]!)) return;
    emit(
      "update",
      rows.value.map((row, j) => (j === i ? { ...row, [key]: value } : row)),
    );
  }

  function addRow() {
    emit("update", [
      ...rows.value,
      { name: "", type: "openai", host: "", api_key: "" },
    ]);
  }

  function removeRow(i: number) {
    if (isPrimary(rows.value[i]!)) return;
    emit(
      "update",
      rows.value.filter((_, j) => j !== i),
    );
  }
</script>

<style scoped>
  .providers-editor {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    max-width: 100%;
  }

  .provider-hint {
    margin: 0;
    font-size: 11px;
    color: var(--text-dim);
  }

  .provider-row-fields {
    display: grid;
    grid-template-columns: minmax(6rem, 1fr) minmax(6rem, min-content) minmax(8rem, 1.4fr) minmax(6rem, 1fr) min-content;
    gap: 0.4rem;
    align-items: end;
    padding-right: 0.25rem;
  }

  .provider-cell {
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
    min-width: 0;
  }

  .provider-cell span {
    font-size: 0.72em;
    opacity: 0.6;
  }

  .provider-cell :deep(.setting-input),
  .provider-cell :deep(.setting-select) {
    max-width: 100%;
  }

  .provider-add-note {
    margin: 0;
    font-size: 11px;
    color: var(--text-dim);
    max-width: 42ch;
  }

  .provider-remove,
  .provider-add {
    border: 1px solid var(--border, rgba(128, 128, 128, 0.35));
    background: transparent;
    color: inherit;
    border-radius: 6px;
    padding: 0.25rem 0.55rem;
    font-size: 0.8em;
    cursor: pointer;
  }

  .provider-remove:hover {
    color: var(--danger, #c0392b);
  }

  .provider-add {
    align-self: flex-start;
  }
</style>
