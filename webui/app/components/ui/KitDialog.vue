<template>
  <!--
    omega webui: THE dialog window. The foundation's Dialog owns the role, the modal focus
    trap and return, Escape and the outside press; omega paints it through its own seats.
    A surface places itself unless it asks for the centred box; focus returns to the opener
    after the kit's close completes.
  -->
  <Dialog
    :open="open"
    :modal="modal"
    :close-on-outside-press="closeOnOutsidePress"
    :dismissible="dismissible"
    :persistent-elements="persistentElements"
    @update:open="onOpen"
    @open-change-complete="onComplete">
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
            :class="[contentClass, { 'kit-dialog-centered': centered }]"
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
  import { nextTick, watch } from "vue";
  import {
    Dialog,
    DialogBackdrop,
    DialogContent,
    DialogTitle,
  } from "@ui-sdk/vue/dialog";

  type FocusTarget = string | HTMLElement | (() => HTMLElement | null | undefined);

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
      /** centre a modal box in the viewport; a surface with its own placement leaves it off */
      centered?: boolean;
      title?: string;
      titleClass?: string;
      contentClass?: string;
      ariaLabel?: string;
      initialFocus?: "auto" | "content" | "none" | string;
      finalFocus?: string | ((opener: HTMLElement | null) => HTMLElement | null | undefined);
      persistentElements?: (Element | string)[] | (() => Element[]);
      /** where focus returns on close (selector, element or function); default: the
       *  element that had focus when the window opened, when it is still in the page */
      returnFocus?: FocusTarget;
    }>(),
    {
      open: true,
      modal: false,
      closeOnOutsidePress: false,
      dismissible: true,
      inline: false,
      keepMounted: false,
      backdrop: false,
      centered: false,
      title: undefined,
      titleClass: "",
      contentClass: "",
      ariaLabel: undefined,
      initialFocus: undefined,
      finalFocus: undefined,
      persistentElements: undefined,
      returnFocus: undefined,
    },
  );

  const emit = defineEmits<{
    (e: "update:open", open: boolean): void;
    (e: "close"): void;
  }>();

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
    if (!open) emit("close");
  }
</script>

<style>
  .kit-dialog-backdrop {
    position: fixed;
    inset: 0;
    background: var(--scrim);
    backdrop-filter: blur(2px);
  }
  .kit-dialog-centered[popover] {
    position: fixed;
    inset: 0;
    margin: auto;
    width: fit-content;
    height: fit-content;
    max-height: calc(100vh - 48px);
    overflow-y: auto;
  }
</style>
