<template>
  <!--
    THE KIT LIST TO CHOOSE FROM: the foundation's Select behind omega's chip seat. The
    options are the host's `{value, label, cls?}` rows; the kit owns the trigger, the
    popup, the listbox roles and the keyboard. The chips, rows and popup paint are
    omega's tokens (model-chip, model-pop, model-list) so the look stays the look.
  -->
  <div
    class="model-select band-select kit-select"
    :class="{ up: drop === 'up' }">
    <Select
      :items="items"
      :model-value="modelValue"
      :disabled="disabled"
      @update:model-value="onPick">
      <SelectLabel
        class="kit-select-label"
        :style="labelStyle">{{ name }}</SelectLabel>
      <SelectTrigger
        class="model-chip kit-tool"
        :aria-label="name"
        :title="name">
        <SelectValue class="chip-name" />
        <span
          class="chev"
          aria-hidden="true">▾</span>
      </SelectTrigger>
      <SelectContent
        class="model-pop"
        :side="drop === 'up' ? 'top' : 'bottom'"
        :side-offset="6">
        <SelectList class="kit-select-list">
          <ul
            class="model-list"
            role="presentation">
            <SelectItem
              v-for="o in options"
              :key="String(o.value)"
              :value="o.value"
              :label="o.label"
              :disabled="o.disabled">
              <template #render="sp">
                <li
                  v-bind="sp.props"
                  class="model-row"
                  :class="[o.cls ?? '', { current: o.value === modelValue }]">
                  <slot
                    name="option"
                    :option="o">{{ o.label }}</slot>
                </li>
              </template>
            </SelectItem>
          </ul>
        </SelectList>
      </SelectContent>
    </Select>
  </div>
</template>

<script setup lang="ts" generic="V extends string | number">
  import { computed, ref, useAttrs } from "vue";
  import {
    Select,
    SelectContent,
    SelectItem,
    SelectLabel,
    SelectList,
    SelectTrigger,
    SelectValue,
  } from "@ui-sdk/vue/select";

  interface Option {
    value: V;
    label: string;
    cls?: string;
    disabled?: boolean;
  }

  const props = withDefaults(
    defineProps<{
      options: Option[];
      modelValue: V;
      /** the accessible name of the list; aria-label on the host is the other door */
      label?: string;
      drop?: "down" | "up";
      disabled?: boolean;
    }>(),
    { label: undefined, drop: "down", disabled: false },
  );

  const attrs = useAttrs();

  const name = computed(() => {
    if (props.label) return props.label;
    const attr = attrs["aria-label"];
    return typeof attr === "string" ? attr : "";
  });

  const emit = defineEmits<{
    (e: "update:modelValue", value: V): void;
  }>();

  const items = computed(() =>
    props.options.map((o) => ({
      value: o.value,
      label: o.label,
      disabled: o.disabled,
    })),
  );

  // the accessible name for the trigger lives on SelectLabel; keep it out of the layout
  const labelStyle = {
    position: "absolute",
    width: "1px",
    height: "1px",
    overflow: "hidden",
    clipPath: "inset(50%)",
    whiteSpace: "nowrap",
  } as const;

  const trigger = ref<HTMLElement | null>(null);

  function onPick(value: V) {
    emit("update:modelValue", value);
  }

  function focus() {
    trigger.value?.querySelector("button")?.focus();
  }

  defineExpose({ focus });
</script>

<style scoped>
  .kit-select-list {
    display: contents;
  }
  .model-row[data-highlighted] {
    background: var(--z1-raised);
    color: var(--text);
  }
  .model-row:focus-visible {
    outline: 1px solid var(--accent);
    outline-offset: -1px;
  }
  .model-row[data-disabled] {
    opacity: 0.55;
    cursor: default;
  }
  .model-row[data-disabled]:hover {
    background: transparent;
    color: var(--text-dim);
  }
  .kit-select .model-chip {
    max-width: 100%;
  }
</style>
