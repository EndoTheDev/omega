<template>
  <!--
    THE SEGMENT CONTROL: the foundation's ToggleGroup as a row of band-painted toggles -
    one tab stop, arrow keys move, aria-pressed per segment, single-select by default.
  -->
  <ToggleGroup
    class="segment-control"
    :aria-label="label"
    :model-value="groupValue"
    :multiple="multiple || undefined"
    :deselectable="multiple ? undefined : false"
    :disabled="disabled || undefined"
    :orientation="orientation"
    :loop="loop"
    @update:model-value="onModel">
    <Toggle
      v-for="option in options"
      :key="option.value"
      class="band-tool kit-tool segment"
      :value="option.value"
      :disabled="option.disabled || undefined"
      :aria-label="accessibleName(option)"
      :title="accessibleName(option)">
      <Icon
        v-if="option.icon"
        :name="option.icon"
        :size="iconSize" />
      <span v-if="showLabels">{{ option.label }}</span>
    </Toggle>
  </ToggleGroup>
</template>

<script setup lang="ts">
  import { computed } from "vue";
  import { Toggle, ToggleGroup } from "@ui-sdk/vue/toggle";
  import Icon from "./Icon.vue";

  export interface SegmentOption {
    /** the wire value - the group speaks strings */
    value: string;
    label: string;
    icon?: string;
    hint?: string;
    disabled?: boolean;
  }

  const props = withDefaults(
    defineProps<{
      /** the group's accessible name */
      label: string;
      options: SegmentOption[];
      /** single-select: the checked value; multiple: the pressed values */
      modelValue?: string | string[];
      multiple?: boolean;
      disabled?: boolean;
      orientation?: "horizontal" | "vertical";
      /** the group's roving wrap (the app's keyboard law) */
      loop?: boolean;
      /** false for icon-only segments; the host name still carries the label */
      showLabels?: boolean;
      iconSize?: number;
    }>(),
    {
      multiple: false,
      disabled: false,
      orientation: "horizontal",
      loop: true,
      showLabels: true,
      iconSize: 13,
    },
  );

  const emit = defineEmits<{
    (e: "update:modelValue", value: string | string[]): void;
  }>();

  // the group always speaks arrays; a single-select consumer sees one string.
  const groupValue = computed<string[]>(() => {
    if (Array.isArray(props.modelValue)) return props.modelValue;
    return props.modelValue ? [props.modelValue] : [];
  });

  // the name folds the consequence hint in, the shared toggle-pill law.
  function accessibleName(option: SegmentOption): string {
    return option.hint ? `${option.label} - ${option.hint}` : option.label;
  }

  function onModel(value: string[]) {
    emit("update:modelValue", props.multiple ? value : (value[0] ?? ""));
  }
</script>

<style scoped>
  .segment-control {
    display: inline-flex;
    align-items: center;
    gap: 2px;
  }
  /* the pressed segment reads as the active row, the obs-chip family's law */
  .segment-control :deep(.band-tool[aria-pressed="true"]) {
    color: var(--text);
  }
</style>
