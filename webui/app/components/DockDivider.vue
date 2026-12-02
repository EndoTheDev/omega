<template>
  <!--
    THE SPLIT HANDLE: the kit's Separator owns the role/aria (a vertical separator divides a
    row, a horizontal one a column), the class carries the dock sheet's handle geometry, and
    the gesture (pointer capture, the drag/end contract) stays the shell's.
  -->
  <Separator
    class="dock-divider"
    :class="{ active: dragging, snap: snapped, column: column }"
    :orientation="column ? 'horizontal' : 'vertical'"
    @pointerdown="start"
    @pointermove="move"
    @pointerup="stop"
    @pointercancel="stop" />
</template>

<script setup lang="ts">
  import { ref } from "vue";
  import { Separator } from "@ui-sdk/vue/separator";

  const props = defineProps<{
    column?: boolean;
    snapped?: boolean;
  }>();

  const emit = defineEmits<{
    (e: "drag", delta: number, raw: number): void;
    (e: "end"): void;
  }>();

  const dragging = ref(false);
  let origin = 0;

  function start(e: PointerEvent) {
    e.preventDefault();
    dragging.value = true;
    origin = props.column ? e.clientY : e.clientX;
    (e.target as HTMLElement).setPointerCapture(e.pointerId);
  }
  function move(e: PointerEvent) {
    if (!dragging.value) return;
    const raw = props.column ? e.clientY : e.clientX;
    emit("drag", raw - origin, raw);
  }
  function stop() {
    if (!dragging.value) return;
    dragging.value = false;
    emit("end");
  }
</script>
