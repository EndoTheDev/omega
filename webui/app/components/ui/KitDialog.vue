<template>
  <!--
    omega webui: THE dialog window. The foundation's Dialog owns the role, the modal focus
    trap and return, Escape and the outside press; omega paints it through its own seats.
  -->
  <Dialog
    :open="open"
    :modal="modal"
    :close-on-outside-press="closeOnOutsidePress"
    :dismissible="dismissible"
    :persistent-elements="persistentElements"
    @update:open="onOpen">
    <DialogBackdrop
      v-if="backdrop"
      class="kit-dialog-backdrop" />
    <DialogContent
      :initial-focus="initialFocus"
      :final-focus="finalFocus"
      :keep-mounted="keepMounted"
      :inline="inline">
      <template #render="sp">
        <slot
          name="surface"
          :props="sp.props"
          :state="sp.state">
          <div
            v-bind="sp.props"
            class="kit-dialog-surface"
            :class="contentClass"
            :aria-label="ariaLabel">
            <DialogTitle
              v-if="title"
              class="kit-dialog-title"
              :class="titleClass">
              {{ title }}
            </DialogTitle>
            <slot />
          </div>
        </slot>
      </template>
    </DialogContent>
  </Dialog>
</template>

<script setup lang="ts">
  import { nextTick, onBeforeUnmount, watch } from "vue";
  import {
    Dialog,
    DialogBackdrop,
    DialogContent,
    DialogTitle,
  } from "@ui-sdk/vue/dialog";

  const props = withDefaults(
    defineProps<{
      open?: boolean;
      /** true traps focus and makes the page inert; false is a window beside the page */
      modal?: boolean | "trap-focus";
      closeOnOutsidePress?: boolean;
      dismissible?: boolean;
      /** render in place (no top layer), for a drawer seated in the page's own layout */
      inline?: boolean;
      keepMounted?: boolean;
      backdrop?: boolean;
      title?: string;
      titleClass?: string;
      contentClass?: string;
      ariaLabel?: string;
      initialFocus?: "auto" | "content" | "none" | string;
      finalFocus?: string | ((opener: HTMLElement | null) => HTMLElement | null | undefined);
      persistentElements?: (Element | string)[] | (() => Element[]);
    }>(),
    {
      open: true,
      modal: false,
      closeOnOutsidePress: false,
      dismissible: true,
      inline: false,
      keepMounted: false,
      backdrop: false,
      title: undefined,
      titleClass: "",
      contentClass: "",
      ariaLabel: undefined,
      initialFocus: undefined,
      finalFocus: undefined,
      persistentElements: undefined,
    },
  );

  const emit = defineEmits<{
    (e: "update:open", open: boolean): void;
    (e: "close"): void;
  }>();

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
    if (!open) emit("close");
  }
</script>

<style>
  .kit-dialog-backdrop {
    position: fixed;
    inset: 0;
    background: color-mix(in srgb, var(--z0) 55%, transparent);
    backdrop-filter: blur(2px);
  }
  .kit-dialog-surface[popover] {
    position: fixed;
    inset: 0;
    margin: auto;
    width: fit-content;
    max-height: calc(100vh - 48px);
    overflow-y: auto;
  }
</style>
