<template>
  <!--
    THE TOOLTIP: a short description shown while the pointer rests on its trigger or
    keyboard focus reaches it. The behavior (open/close, anchoring, dismissal) is the
    foundation's Tooltip; the trigger renders as a contents-only span, so the host's
    layout is untouched and any child element can be the hover surface.
  -->
  <Tooltip
    :disabled="disabled || !text"
    :delay="delay">
    <!-- the trigger's own default slot is what slotProps.children renders -->
    <TooltipTrigger>
      <slot />
      <template #render="slotProps">
        <span
          class="kit-tooltip-trigger"
          v-bind="slotProps.props">
          <component :is="slotProps.children" />
        </span>
      </template>
    </TooltipTrigger>
    <TooltipContent
      class="kit-tooltip"
      :side="side"
      :side-offset="4">{{ text }}</TooltipContent>
  </Tooltip>
</template>

<script setup lang="ts">
  import {
    Tooltip,
    TooltipContent,
    TooltipTrigger,
  } from "@ui-sdk/vue/tooltip";

  withDefaults(
    defineProps<{
      /** the description the bubble shows; empty never opens it */
      text: string;
      disabled?: boolean;
      delay?: number;
      side?: "top" | "right" | "bottom" | "left";
    }>(),
    { disabled: false, delay: 300, side: "bottom" },
  );
</script>

<style scoped>
  .kit-tooltip-trigger {
    display: contents;
  }
  .kit-tooltip {
    position: fixed;
    z-index: 260;
    max-width: 280px;
    padding: 4px 8px;
    border: 1px solid var(--stroke);
    border-radius: var(--r-card);
    background: var(--z1-raised);
    color: var(--text);
    font-size: 11px;
    line-height: 1.35;
    white-space: normal;
    pointer-events: none;
    box-shadow: var(--shadow-1);
  }
</style>
