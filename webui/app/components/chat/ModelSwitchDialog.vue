<template>
  <Teleport to="body">
    <!--
      THE model-switch decision: blocking on purpose. A banner would let a stray click
      dismiss it and the switch would truncate silently - exactly what the dialog exists
      to prevent. No stored preference can suppress it: the condition decides every time.
    -->
    <div class="confirm-scrim" @click.self="$emit('cancel')">
      <div
        ref="dialogEl"
        class="confirm-dialog model-switch-dialog"
        role="alertdialog"
        aria-modal="true"
        aria-labelledby="model-switch-title"
        aria-describedby="model-switch-body"
        tabindex="-1"
        @keydown.esc.stop.prevent="$emit('cancel')">
        <p
          id="model-switch-title"
          class="confirm-title">Switch to a smaller context?</p>
        <p
          id="model-switch-body"
          class="confirm-body">
          <span class="ms-model">{{ model }}</span> holds
          <strong :title="`${tokens} tokens`">{{ short(tokens) }}</strong> tokens of
          live context, but its window is
          <strong :title="`${window} tokens`">{{ short(window) }}</strong>. Switching
          without compacting drops
          <strong
            class="ms-loss"
            :title="`${loss} tokens`">~{{ short(loss) }}</strong>
          tokens.
        </p>
        <p
          v-if="notice"
          class="ms-notice">
          {{ notice }}
        </p>
        <p
          v-if="error"
          class="ms-error"
          role="alert">{{ error }}</p>
        <div class="confirm-actions">
          <BandButton
            class="new-btn"
            label="cancel"
            :disabled="busy"
            @click="$emit('cancel')">
            cancel
          </BandButton>
          <BandButton
            class="ms-anyway"
            label="switch anyway"
            :disabled="busy"
            @click="$emit('anyway')">
            switch anyway
          </BandButton>
          <BandButton
            class="ms-compact"
            :label="busy ? 'compacting...' : 'compact and switch'"
            :disabled="busy || !!notice"
            @click="$emit('compact')">
            {{ busy ? "compacting..." : "compact and switch" }}
          </BandButton>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
  import { onMounted, ref } from "vue";
  import BandButton from "../ui/BandButton.vue";
  import { formatTokens } from "../../composables/omega";

  defineProps<{
    /** the picked slot ("provider:model"), the dialog's subject */
    model: string;
    tokens: number;
    window: number;
    loss: number;
    /** a compact is in flight: every outcome waits for it */
    busy?: boolean;
    error?: string;
    /** the compact ran but freed too little: the switch is held, the numbers refreshed */
    notice?: string;
  }>();

  defineEmits<{
    (e: "compact"): void;
    (e: "anyway"): void;
    (e: "cancel"): void;
  }>();

  const dialogEl = ref<HTMLElement | null>(null);
  const short = (n: number) => formatTokens(Math.max(0, Math.round(n)));

  // focus on open so Escape lands here; the primary action is NOT pre-focused, so Enter
  // never compacts a conversation by accident. No Tab trap - the shell's other confirm
  // dialogs leave the page reachable the same way.
  onMounted(() => dialogEl.value?.focus());
</script>

<style scoped>
  .model-switch-dialog {
    max-width: 420px;
  }
  .ms-model {
    font-family: var(--mono);
    color: var(--text);
  }
  .ms-loss {
    color: var(--err);
  }
  .ms-error {
    margin: 0 0 12px;
    font-size: 12px;
    color: var(--err);
  }
  .ms-notice {
    margin: 0 0 12px;
    font-size: 12px;
    line-height: 1.5;
    color: var(--text-dim);
  }
  .ms-anyway,
  .ms-compact,
  .new-btn {
    border-radius: var(--r-chip);
    padding: 5px 12px;
    font: inherit;
    font-size: 12px;
    cursor: pointer;
  }
  .ms-anyway {
    background: transparent;
    border: 1px solid var(--stroke);
    color: var(--text-dim);
  }
  .ms-anyway:hover:not(:disabled):not([aria-disabled="true"]) {
    color: var(--text);
    border-color: var(--accent);
    background: transparent;
  }
  .ms-compact {
    background: var(--accent);
    border: none;
    color: #181818;
    font-weight: 700;
    --band-tool-tone: var(--z0);
  }
  .ms-compact:hover:not(:disabled):not([aria-disabled="true"]) {
    filter: brightness(1.1);
    background: var(--accent);
  }
  .ms-anyway:disabled,
  .ms-anyway[aria-disabled="true"],
  .ms-compact:disabled,
  .ms-compact[aria-disabled="true"] {
    opacity: 0.5;
    cursor: not-allowed;
  }
</style>
