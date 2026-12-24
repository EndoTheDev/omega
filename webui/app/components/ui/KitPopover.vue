<template>
  <!--
    omega webui: THE small window beside a mark. The foundation's Popover owns the role,
    the anchoring, Escape and the outside press; omega's tokens paint the panel. When the
    mark is inside the wrapper (`#trigger`), it is the kit's own trigger so a press on it
    toggles the panel instead of reading as an outside press.
  -->
  <Popover
    :open="open"
    :modal="modal"
    :dismissible="dismissible"
    @update:open="onOpen">
    <PopoverTrigger v-if="$slots.trigger">
      <template #render="tp">
        <slot
          name="trigger"
          :props="tp.props"
          :state="tp.state" />
      </template>
    </PopoverTrigger>
    <PopoverContent
      :anchor="anchor"
      :side="side"
      :align="align"
      :side-offset="sideOffset"
      :collision-padding="collisionPadding"
      :initial-focus="initialFocus"
      :keep-mounted="keepMounted"
      :inline="inline">
      <template #render="sp">
        <slot
          name="surface"
          :props="sp.props"
          :state="sp.state">
          <div
            v-bind="sp.props"
            class="kit-popover"
            :class="contentClass"
            :aria-label="ariaLabel">
            <slot />
          </div>
        </slot>
      </template>
    </PopoverContent>
  </Popover>
</template>

<script setup lang="ts">
  import { Popover, PopoverContent, PopoverTrigger } from "@ui-sdk/vue/popover";

  type PopoverAnchor =
    | string
    | HTMLElement
    | { x: number; y: number }
    | { getBoundingClientRect: () => { x: number; y: number; width: number; height: number } };

  withDefaults(
    defineProps<{
      open: boolean;
      /** the mark (or a point) the window sits beside */
      anchor?: PopoverAnchor;
      side?: "top" | "right" | "bottom" | "left";
      align?: "start" | "center" | "end";
      sideOffset?: number;
      collisionPadding?: number;
      modal?: boolean | "trap-focus";
      dismissible?: boolean;
      keepMounted?: boolean;
      inline?: boolean;
      contentClass?: string;
      ariaLabel?: string;
      initialFocus?: "auto" | "content" | "none" | string;
    }>(),
    {
      anchor: undefined,
      side: "bottom",
      align: "start",
      sideOffset: 4,
      collisionPadding: 8,
      modal: false,
      dismissible: true,
      keepMounted: false,
      inline: false,
      contentClass: "",
      ariaLabel: undefined,
      initialFocus: "none",
    },
  );

  const emit = defineEmits<{
    (e: "update:open", open: boolean): void;
    (e: "close"): void;
  }>();

  function onOpen(open: boolean) {
    emit("update:open", open);
    if (!open) emit("close");
  }
</script>

<style>
  .kit-popover[popover] {
    position: fixed;
    margin: 0;
    padding: 10px;
    background: var(--z2);
    border: 1px solid var(--stroke);
    border-radius: var(--r-pane);
    box-shadow: var(--shadow-2);
    color: var(--text-dim);
  }
</style>
