<template>
  <!--
    THE SPLIT BUTTON: one pressable control with two parts and a thin divider inside.
    Both parts are the foundation's native Button, so each keeps its own native
    Enter/Space activation and its own Tab stop; the wrapper owns the shared shape.
  -->
  <div
    class="split-button"
    :class="{ open: menuOpen }"
    role="group"
    :aria-label="label">
    <Button
      class="split-button-main"
      type="button"
      :disabled="disabled"
      :focusable-when-disabled="disabled || undefined"
      :aria-label="label"
      :title="label"
      @click="onPrimary">
      <slot>{{ text }}</slot>
    </Button>
    <Button
      class="split-button-caret"
      type="button"
      :disabled="disabled"
      :focusable-when-disabled="disabled || undefined"
      :aria-label="menuLabel"
      :title="menuLabel"
      aria-haspopup="menu"
      :aria-expanded="menuOpen"
      @click="onMenu">
      <slot name="menu">
        <Icon
          name="chevron-down"
          :size="12" />
      </slot>
    </Button>
  </div>
</template>

<script setup lang="ts">
  import { Button } from "@ui-sdk/vue/button";
  import Icon from "./Icon.vue";

  withDefaults(
    defineProps<{
      /** the left part's accessible name */
      label: string;
      /** the right part's accessible name */
      menuLabel: string;
      /** visible text when the default slot is not used */
      text?: string;
      disabled?: boolean;
      /** the right part's menu state (renders aria-expanded) */
      menuOpen?: boolean;
    }>(),
    { text: "", disabled: false, menuOpen: false },
  );

  const emit = defineEmits<{
    (e: "primary", event: MouseEvent): void;
    (e: "menu", event: MouseEvent): void;
  }>();

  function onPrimary(event: MouseEvent) {
    emit("primary", event);
  }

  function onMenu(event: MouseEvent) {
    emit("menu", event);
  }
</script>

<style scoped>
  .split-button {
    display: inline-flex;
    align-items: stretch;
    min-width: 0;
  }
  /* no gap between the parts: the divider is the right part's own left border. */
  .split-button-main,
  .split-button-caret {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    min-height: 24px;
    padding: 4px 8px;
    background: var(--z1-raised);
    border: 1px solid var(--stroke);
    color: var(--text);
    font-size: 12px;
    font-weight: 600;
    line-height: 1;
    cursor: pointer;
  }
  .split-button-main {
    flex: 1 1 auto;
    min-width: 0;
    justify-content: flex-start;
    border-radius: var(--r-card) 0 0 var(--r-card);
    border-right: none;
  }
  .split-button-caret {
    flex: none;
    width: 22px;
    padding: 0;
    color: var(--text-dim);
    border-radius: 0 var(--r-card) var(--r-card) 0;
    border-left: 1px solid var(--stroke);
  }
  .split-button-main:hover,
  .split-button-caret:hover,
  .split-button.open .split-button-caret {
    background: var(--z2);
    color: var(--text);
  }
  .split-button-main:active,
  .split-button-caret:active {
    background: var(--z2);
  }
  .split-button-main:focus-visible,
  .split-button-caret:focus-visible {
    outline: 1px solid var(--accent);
    outline-offset: -1px;
  }
  .split-button-main:disabled,
  .split-button-caret:disabled {
    opacity: 0.4;
    cursor: default;
  }
</style>
