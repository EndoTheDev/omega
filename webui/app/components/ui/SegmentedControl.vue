<template>
  <!--
    omega webui: THE SEGMENTED CONTROL - the foundation's SegmentedControl as a row of
    band-painted options, exactly one checked. The options are the host's
    `{value, label, disabled?}` data; the kit owns the radiogroup roles, the one roving
    tab stop, the arrow keys, Enter/Space and the hidden radio that takes part in a form.
  -->
  <SegmentedControl
    class="segmented-control"
    :aria-label="label"
    :value="modelValue ?? undefined"
    :disabled="disabled || undefined"
    :orientation="orientation"
    @update:value="onValue">
    <SegmentedControlIndicator class="segmented-control-indicator" />
    <SegmentedControlItem
      v-for="option in options"
      :key="option.value"
      class="band-tool kit-tool segmented-control-item"
      :value="option.value"
      :disabled="option.disabled || undefined">
      {{ option.label }}
    </SegmentedControlItem>
  </SegmentedControl>
</template>

<script setup lang="ts">
  import {
    SegmentedControl,
    SegmentedControlIndicator,
    SegmentedControlItem,
  } from "@ui-sdk/vue/segmented-control";

  interface Option {
    /** the value the group speaks */
    value: string;
    label: string;
    disabled?: boolean;
  }

  withDefaults(
    defineProps<{
      /** the group's accessible name */
      label: string;
      options: Option[];
      /** the checked value; null checks nothing */
      modelValue?: string | null;
      disabled?: boolean;
      orientation?: "horizontal" | "vertical";
    }>(),
    { modelValue: null, disabled: false, orientation: "horizontal" },
  );

  const emit = defineEmits<{
    (e: "update:modelValue", value: string): void;
  }>();

  function onValue(value: string | null): void {
    if (typeof value === "string") emit("update:modelValue", value);
  }
</script>

<!--
  Unscoped on purpose: a kit item renders two roots (its button and the hidden radio),
  so Vue never hands the button this component's scope attribute.
-->
<style>
  .segmented-control {
    position: relative;
    display: inline-flex;
    align-items: center;
    gap: 2px;
    flex: none;
  }
  .segmented-control-indicator {
    position: absolute;
    top: var(--segmented-control-indicator-top, 0);
    left: var(--segmented-control-indicator-left, 0);
    width: var(--segmented-control-indicator-width, 0);
    height: var(--segmented-control-indicator-height, 0);
    border-radius: var(--r-chip);
    background: var(--z1-raised);
    pointer-events: none;
  }
  .segmented-control-indicator:not([data-visible]) {
    display: none;
  }
  .segmented-control-item {
    position: relative;
    z-index: 1;
    white-space: nowrap;
  }
  .segmented-control-item[aria-checked="true"] {
    color: var(--text);
    font-weight: 600;
  }
  /* the kit hover (main.css .kit-tool:hover) would paint over the checked indicator */
  .segmented-control .segmented-control-item[aria-checked="true"]:hover:not(:disabled):not([aria-disabled="true"]) {
    background: transparent;
  }
</style>
