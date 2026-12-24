<template>
  <!--
    omega webui: THE window that asks. The foundation's AlertDialog owns the role, the
    modal focus trap, Escape (the no-change answer) and the focus return; omega's tokens
    paint it through the confirm-dialog seats.
  -->
  <AlertDialog
    :open="open"
    :dismissible="dismissible"
    @update:open="onOpen">
    <AlertDialogBackdrop
      class="kit-alert-backdrop"
      @click="onDismiss" />
    <AlertDialogContent :initial-focus="initialFocus">
      <template #render="sp">
        <div
          v-bind="sp.props"
          class="kit-alert-dialog confirm-dialog"
          :class="contentClass"
          :aria-label="title ? undefined : ariaLabel"
          :style="maxWidth ? { maxWidth } : undefined">
          <AlertDialogTitle
            v-if="title"
            class="confirm-title"
            :class="titleClass">
            {{ title }}
          </AlertDialogTitle>
          <AlertDialogDescription
            v-if="description || $slots.description"
            class="confirm-body">
            <slot name="description">{{ description }}</slot>
          </AlertDialogDescription>
          <slot name="body" />
          <div
            v-if="$slots.actions"
            :class="actionsClass">
            <slot name="actions" />
          </div>
        </div>
      </template>
    </AlertDialogContent>
  </AlertDialog>
</template>

<script setup lang="ts">
  import { nextTick, onBeforeUnmount, watch } from "vue";
  import {
    AlertDialog,
    AlertDialogBackdrop,
    AlertDialogContent,
    AlertDialogDescription,
    AlertDialogTitle,
  } from "@ui-sdk/vue/alert-dialog";

  const props = withDefaults(
    defineProps<{
      open: boolean;
      /** the question the window asks - its heading and accessible name */
      title?: string;
      /** the accessible name when there is no visible heading */
      ariaLabel?: string;
      /** plain body text; pass the description slot when the body carries markup */
      description?: string;
      contentClass?: string;
      titleClass?: string;
      actionsClass?: string;
      maxWidth?: string;
      /** a dialog element by default, so Enter never fires the primary action by accident */
      initialFocus?: "auto" | "content" | "none" | string;
      dismissible?: boolean;
    }>(),
    {
      title: undefined,
      ariaLabel: undefined,
      description: undefined,
      contentClass: "",
      titleClass: "",
      actionsClass: "confirm-actions",
      maxWidth: undefined,
      initialFocus: "content",
      dismissible: true,
    },
  );

  const emit = defineEmits<{
    (e: "update:open", open: boolean): void;
    /** the no-change answer: Escape, the backdrop or a close */
    (e: "cancel"): void;
  }>();

  // the window opened from a prop (a store flag, not a trigger button): remember where
  // the focus came from and give it back when the window closes
  let opener: HTMLElement | null = null;

  function restoreFocus() {
    const target = opener;
    opener = null;
    if (!target || typeof document === "undefined") return;
    void nextTick(() => {
      if (target.isConnected && typeof target.focus === "function") target.focus();
    });
  }

  watch(
    () => props.open,
    (open, wasOpen) => {
      if (open) {
        if (typeof document !== "undefined") {
          opener = document.activeElement instanceof HTMLElement ? document.activeElement : null;
        }
      } else if (wasOpen) {
        restoreFocus();
      }
    },
    { immediate: true },
  );

  onBeforeUnmount(() => restoreFocus());

  function onOpen(open: boolean) {
    emit("update:open", open);
    if (!open) emit("cancel");
  }

  function onDismiss() {
    onOpen(false);
  }
</script>

<style>
  .kit-alert-backdrop {
    position: fixed;
    inset: 0;
    background: color-mix(in srgb, var(--z0) 55%, transparent);
    backdrop-filter: blur(2px);
  }
  .kit-alert-dialog {
    position: fixed;
    inset: 0;
    margin: auto;
    width: fit-content;
    max-height: calc(100vh - 48px);
    overflow-y: auto;
  }
</style>
