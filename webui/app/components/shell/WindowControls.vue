<template>
  <div
    v-if="desktop"
    class="window-controls"
    role="group"
    aria-label="Window">
    <BandButton
      class="win-cell win-min"
      label="Minimise"
      title="Minimise"
      icon="minus"
      :icon-size="16"
      tabindex="-1"
      data-window-control="minimize"
      @click="$emit('minimise')" />
    <BandButton
      class="win-cell win-max"
      :label="maximised ? 'Restore' : 'Maximise'"
      :title="maximised ? 'Restore' : 'Maximise'"
      :icon="maximised ? 'copy' : 'square'"
      :icon-size="16"
      tabindex="-1"
      data-window-control="maximize"
      @click="$emit('toggle-maximise')" />
    <BandButton
      class="win-cell win-close"
      label="Close"
      title="Close"
      icon="x"
      :icon-size="16"
      tabindex="-1"
      data-window-control="close"
      @click="$emit('close')" />
  </div>
</template>

<script setup lang="ts">
  // The window is windowed-hosted, so the cells are no-drag client elements and a press
  // goes through the page; the ACTION is named to the host, which performs it. No state
  // is guessed here: the restore glyph follows the prop.
  import BandButton from "../ui/BandButton.vue";

  defineProps<{
    desktop: boolean;
    maximised: boolean;
  }>();

  defineEmits<{
    (e: "minimise"): void;
    (e: "toggle-maximise"): void;
    (e: "close"): void;
  }>();
</script>

<style scoped>
  /* the kit hover outranks main.css (.win-cell / .win-close), so the square cell's
     radius, pressed fill and the close cell's danger hover are restated here */
  .win-cell {
    border-radius: 0;
  }
  .win-cell:active:not(:disabled):not([aria-disabled="true"]) {
    background: var(--stroke);
  }
  .win-close:hover:not(:disabled):not([aria-disabled="true"]) {
    background: var(--err);
    color: white;
  }
</style>
