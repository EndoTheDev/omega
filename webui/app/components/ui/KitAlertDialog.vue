<template>
  <!--
    omega webui: THE window that asks. The foundation's AlertDialog owns the role, the
    modal focus trap and return, and Escape (the no-change answer); omega's tokens
    paint it through the confirm-dialog seats. The box sizes to its content and centres in
    the viewport; focus returns to the opener after the kit's close completes, since the
    opener may be a control the surface replaced while the question was up.
  -->
  <AlertDialog
    :open="open"
    :dismissible="dismissible"
    @update:open="onOpen"
    @open-change-complete="onComplete">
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
  import { nextTick, watch } from "vue";
  import {
    AlertDialog,
    AlertDialogBackdrop,
    AlertDialogContent,
    AlertDialogDescription,
    AlertDialogTitle,
  } from "@ui-sdk/vue/alert-dialog";

  type FocusTarget = string | HTMLElement | (() => HTMLElement | null | undefined);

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
      /** where focus returns on close (selector, element or function); default: the
       *  element that had focus when the window opened, when it is still in the page */
      returnFocus?: FocusTarget;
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
      returnFocus: undefined,
    },
  );

  const emit = defineEmits<{
    (e: "update:open", open: boolean): void;
    /** the no-change answer: Escape, the backdrop or a close */
    (e: "cancel"): void;
  }>();

  // the window opened from a prop (a store flag, not a trigger button): remember where
  // the focus came from and give it back once the kit's close has finished
  let opener: HTMLElement | null = null;

  watch(
    () => props.open,
    (open, wasOpen) => {
      if (!open || wasOpen) return;
      if (typeof document === "undefined") return;
      const active = document.activeElement;
      opener = active instanceof HTMLElement && active !== document.body ? active : null;
    },
    { immediate: true },
  );

  function returnTarget(): HTMLElement | null {
    const explicit = props.returnFocus;
    let target: HTMLElement | null | undefined;
    if (typeof explicit === "function") target = explicit();
    else if (typeof explicit === "string") {
      target = typeof document === "undefined" ? null : document.querySelector<HTMLElement>(explicit);
    } else target = explicit;
    if (!target || !target.isConnected) target = opener;
    opener = null;
    return target && target.isConnected ? target : null;
  }

  // the kit's close seam: by the time the leave completes, the page is out of inert and
  // the surface has re-rendered whatever the window replaced (a remounted opener button)
  function onComplete(open: boolean) {
    if (open) return;
    void nextTick(() => {
      const target = returnTarget();
      if (target && typeof target.focus === "function") target.focus();
    });
  }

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
    background: var(--scrim);
    backdrop-filter: blur(2px);
  }
  .kit-alert-dialog {
    position: fixed;
    inset: 0;
    margin: auto;
    width: fit-content;
    height: fit-content;
    max-height: calc(100vh - 48px);
    overflow-y: auto;
  }
</style>
