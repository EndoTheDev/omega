<template>
  <!--
    THE KIT SUGGESTIONS FIELD: the foundation's Autocomplete (the text is the value).
    Typing filters the given options, the list opens while it has choices and closes on
    Escape or a pick; picking fills the field with the option's value. The options are
    data, so a field with no options is still a plain text field (a search that filters
    the host's own list).
  -->
  <Autocomplete
    :model-value="modelValue"
    :items="kitItems"
    :open-on-focus="openOnFocus"
    :loop="loop"
    :disabled="disabled"
    @update:model-value="onUpdate">
    <AutocompleteInput
      ref="control"
      v-bind="$attrs"
      class="kit-autocomplete-input" />
    <AutocompleteContent
      v-if="options.length"
      class="kit-autocomplete-pop"
      :side="side"
      :side-offset="4">
      <template #default="{ state }">
        <AutocompleteList class="kit-autocomplete-list">
          <ul class="kit-autocomplete-rows">
            <AutocompleteItem
              v-for="row in rowsOf(state.items)"
              :key="row.value"
              :value="row.value"
              :label="row.label"
              :disabled="row.disabled">
              <template #render="sp">
                <li
                  v-bind="sp.props"
                  class="kit-autocomplete-row">
                  <span class="kit-autocomplete-label">{{ row.label }}</span>
                  <span
                    v-if="row.hint"
                    class="kit-autocomplete-hint">{{ row.hint }}</span>
                </li>
              </template>
            </AutocompleteItem>
          </ul>
          <AutocompleteEmpty class="kit-autocomplete-empty">{{ emptyText }}</AutocompleteEmpty>
        </AutocompleteList>
      </template>
    </AutocompleteContent>
  </Autocomplete>
</template>

<script setup lang="ts">
  import { computed, ref } from "vue";
  import {
    Autocomplete,
    AutocompleteContent,
    AutocompleteEmpty,
    AutocompleteInput,
    AutocompleteItem,
    AutocompleteList,
  } from "@ui-sdk/vue/autocomplete";

  defineOptions({ inheritAttrs: false });

  /** one suggestion; a bare string is its own value and label */
  interface KitAutocompleteOption {
    value: string;
    label?: string;
    hint?: string;
    keywords?: string[];
    disabled?: boolean;
  }

  interface KitItem {
    value: string;
    label: string;
    keywords: string[];
    disabled?: boolean;
  }

  interface Row {
    value: string;
    label: string;
    hint: string;
    keywords: string[];
    disabled: boolean;
  }

  const props = withDefaults(
    defineProps<{
      modelValue?: string;
      /** the suggestions offered while typing; none keeps the field plain */
      items?: (string | KitAutocompleteOption)[];
      /** opens the suggestions on focus, before anything is typed */
      openOnFocus?: boolean;
      /** the line shown when the filter matches nothing */
      emptyText?: string;
      side?: "top" | "right" | "bottom" | "left";
      loop?: boolean;
      disabled?: boolean;
    }>(),
    {
      modelValue: "",
      items: () => [],
      openOnFocus: false,
      emptyText: "no matches",
      side: "bottom",
      loop: true,
      disabled: false,
    },
  );

  const emit = defineEmits<{
    (e: "update:modelValue", value: string): void;
  }>();

  const control = ref<{ $el?: HTMLElement | null } | null>(null);

  const options = computed<KitAutocompleteOption[]>(() =>
    props.items.map((item) =>
      typeof item === "string" ? { value: item, label: item } : item,
    ),
  );

  // the kit's filter reads `label` and `keywords` only; the value and the hint
  // must still match, as the hand-drawn value-or-hint filter did.
  const kitItems = computed<KitItem[]>(() =>
    options.value.map((option) => {
      const label = option.label ?? option.value;
      const keywords = [option.value, option.hint ?? "", ...(option.keywords ?? [])].filter(
        (word, index, all) => word.length > 0 && all.indexOf(word) === index,
      );
      return option.disabled
        ? { value: option.value, label, keywords, disabled: true }
        : { value: option.value, label, keywords };
    }),
  );

  const hintOf = computed(() => {
    const map = new Map<string, string>();
    for (const option of options.value) {
      if (option.hint) map.set(option.value, option.hint);
    }
    return map;
  });

  function rowsOf(entries: readonly unknown[] | undefined): Row[] {
    const rows: Row[] = [];
    for (const entry of entries ?? []) {
      if (typeof entry === "string") {
        rows.push({
          value: entry,
          label: entry,
          hint: hintOf.value.get(entry) ?? "",
          keywords: [entry],
          disabled: false,
        });
        continue;
      }
      if (!entry || typeof entry !== "object") continue;
      const item = entry as {
        value?: unknown;
        label?: unknown;
        keywords?: unknown;
        disabled?: boolean;
      };
      if (item.value === undefined) continue;
      const value = String(item.value);
      rows.push({
        value,
        label: typeof item.label === "string" ? item.label : value,
        hint: hintOf.value.get(value) ?? "",
        keywords: Array.isArray(item.keywords) ? item.keywords.map(String) : [],
        disabled: !!item.disabled,
      });
    }
    return rows;
  }

  function onUpdate(value: string) {
    emit("update:modelValue", value);
  }

  function element(): HTMLInputElement | null {
    return (control.value?.$el as HTMLInputElement | null) ?? null;
  }

  function focus() {
    element()?.focus();
  }

  function contains(node: Node | null) {
    return !!node && !!element()?.contains(node);
  }

  defineExpose({ focus, contains });
</script>

<style scoped>
  .kit-autocomplete-pop {
    min-width: 200px;
    max-height: 216px;
    overflow-y: auto;
    margin: 0;
    padding: 4px;
    background: var(--z2);
    border: 1px solid var(--stroke);
    border-radius: var(--r-card);
    box-shadow: var(--shadow-2);
  }
  .kit-autocomplete-rows {
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .kit-autocomplete-row {
    display: flex;
    align-items: baseline;
    gap: 6px;
    padding: 6px 10px;
    border-radius: var(--r-chip);
    color: var(--text-dim);
    font-size: 12px;
    cursor: pointer;
    white-space: nowrap;
  }
  .kit-autocomplete-row[data-highlighted],
  .kit-autocomplete-row:hover {
    background: var(--z1-raised);
    color: var(--text);
  }
  .kit-autocomplete-row[data-disabled] {
    opacity: 0.55;
    cursor: default;
  }
  .kit-autocomplete-row[aria-selected="true"] {
    color: var(--accent);
  }
  .kit-autocomplete-hint {
    font-size: 10px;
    font-style: italic;
    opacity: 0.8;
  }
  .kit-autocomplete-empty {
    padding: 6px 10px;
    color: var(--text-dim);
    font-size: 12px;
  }
</style>
