<template>
  <!--
    THE KIT FOLD: the foundation's Collapsible owns the open state, the trigger's
    aria-expanded/aria-controls and the panel's mount. `open` is the starting state and
    the controlled value; the trigger is the kit's button, so Tab reaches it and Enter
    or Space toggles it. The chevron mirrors the fold state.
  -->
  <Collapsible
    class="kit-fold"
    :open="opened"
    :disabled="disabled"
    @update:open="onToggle">
    <CollapsibleTrigger
      class="kit-fold-trigger"
      :class="summaryClass">
      <Icon
        class="kit-fold-mark"
        :name="opened ? 'chevron-down' : 'chevron-right'"
        :size="12" />
      <span>{{ summary }}</span>
    </CollapsibleTrigger>
    <CollapsiblePanel class="kit-fold-panel">
      <slot />
    </CollapsiblePanel>
  </Collapsible>
</template>

<script setup lang="ts">
  import { ref, watch } from "vue";
  import {
    Collapsible,
    CollapsiblePanel,
    CollapsibleTrigger,
  } from "@ui-sdk/vue/collapsible";
  import Icon from "./Icon.vue";

  const props = withDefaults(
    defineProps<{
      /** the trigger text */
      summary: string;
      /** extra class on the trigger when a surface keeps its own DOM hook */
      summaryClass?: string;
      /** the starting open state; a later bound change wins over the local toggle */
      open?: boolean;
      disabled?: boolean;
    }>(),
    { open: false, disabled: false, summaryClass: "" },
  );

  const emit = defineEmits<{
    (e: "update:open", value: boolean): void;
  }>();

  const opened = ref(props.open);
  watch(
    () => props.open,
    (value) => {
      opened.value = value;
    },
  );

  function onToggle(next: boolean) {
    opened.value = next;
    emit("update:open", next);
  }
</script>

<style scoped>
  .kit-fold-trigger {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 0;
    border: 0;
    background: none;
    color: var(--text-dim);
    cursor: pointer;
    font: inherit;
    font-size: 0.85em;
  }
  .kit-fold-mark {
    flex: none;
  }
</style>
