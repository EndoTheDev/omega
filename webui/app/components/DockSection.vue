<template>
  <!--
    ONE CARD PER MEMBER: the header is the card's own top row, inside the card's border, and
    the body sits directly under it - one border around both. The header renders through the
    kit's StackHeader (chevron, glyph, title, the seats the member's own band teleports its
    controls into); no member draws header markup of its own. The row is also the drag handle:
    a pointer drag reorders the member inside the stack, and a release outside the stack's
    bounds opens the view as its own tab.
  -->
  <section
    class="dock-section"
    :class="{
      collapsed: !expanded,
      dragging: isDragging,
      outside: outsideStack,
      'drop-before': dropEdge === 'before',
      'drop-after': dropEdge === 'after',
      // the stack-arrival preview: where a view released on this row would land
      'insert-before': insertEdge === 'before',
      'insert-after': insertEdge === 'after',
    }"
    :data-component="tabKey"
    :data-member="memberIndex ?? -1">
    <StackHeader
      ref="headerRef"
      :id="headId"
      :controls="bodyId"
      :label="title"
      :expanded="expanded"
      :class="{ draggable }"
      @pointerdown="onRowPointerDown"
      @keydown="onRowKeydown"
      @toggle="toggle">
      <template #icon>
        <Icon
          v-if="icon"
          :name="icon"
          class="stack-header-ic" />
      </template>
      <template #title>{{ title }}</template>
      <!-- the member's own band teleports its lead and action seats into this row -->
      <template #lead>
        <span
          ref="leadEl"
          class="dock-section-lead" />
      </template>
      <template #actions>
        <span
          ref="actionsEl"
          class="dock-section-actions" />
      </template>
    </StackHeader>
    <div
      :id="bodyId"
      class="dock-section-body"
      :class="{ hidden: !expanded }"
      :inert="!expanded || undefined"
      role="region"
      :aria-labelledby="headId">
      <slot />
    </div>
  </section>
</template>

<script setup lang="ts">
  import { computed, inject, onBeforeUnmount, provide, ref, useId } from "vue";
  import { DOCK_API_KEY } from "../composables/dock";
  import {
    STACK_MEMBER_KEY,
    endStackDrag,
    memberDropSlot,
    rowDropTargetAt,
    stackDrag,
    type StackRowRect,
  } from "../composables/stackmember";
  import Icon from "./ui/Icon.vue";
  import StackHeader from "./ui/StackHeader.vue";

  const props = withDefaults(
    defineProps<{
      title: string;
      /** the section's identity in the collapse set (component + instance key) */
      tabKey: string;
      expanded: boolean;
      /** the view's glyph, when the registry declares one */
      icon?: string | null;
      /** a member row drags to reorder and out to unstack; the host row keeps its slot */
      draggable?: boolean;
      /** the container this section belongs to: its pane, its host tab, the member's index */
      paneId: string;
      hostIndex: number;
      /** null on the host's own section */
      memberIndex: number | null;
      /** where a FOREIGN view released on this row would land - the section's preview
       *  line. The reorder gesture's own edge lives in the stack drag record. */
      insertEdge?: "before" | "after" | null;
    }>(),
    { icon: null, draggable: false, memberIndex: null, insertEdge: null },
  );

  const emit = defineEmits<{ (e: "toggle"): void }>();
  const api = inject(DOCK_API_KEY)!;

  // the row owns the body's accessible name; the body always exists (a collapsed member
  // keeps its view mounted, so the row's teleported controls stay live), so the row names
  // the body it controls in both states
  const headId = useId();
  const bodyId = useId();

  // the row is the kit header's root element: the gesture reads the DOM node, not the component
  const headerRef = ref<{ $el?: HTMLElement } | null>(null);
  const headEl = computed<HTMLElement | null>(() => headerRef.value?.$el ?? null);
  const leadEl = ref<HTMLElement | null>(null);
  const actionsEl = ref<HTMLElement | null>(null);

  provide(STACK_MEMBER_KEY, { leadEl, actionsEl });

  // the row drag reads the LIVE gesture: every row renders its own landing marker from it
  const isDragging = computed(() => {
    const d = stackDrag.value;
    return (
      !!d &&
      props.memberIndex !== null &&
      d.paneId === props.paneId &&
      d.hostIndex === props.hostIndex &&
      d.memberIndex === props.memberIndex
    );
  });
  const outsideStack = computed(() => isDragging.value && stackDrag.value?.outside === true);
  const dropEdge = computed<"before" | "after" | null>(() => {
    const d = stackDrag.value;
    if (!d || props.memberIndex === null || d.memberIndex === props.memberIndex) return null;
    if (d.paneId !== props.paneId || d.hostIndex !== props.hostIndex) return null;
    return d.over === props.memberIndex ? d.edge : null;
  });

  /** a drag past this many px is a gesture; below it the click is the collapse door */
  const DRAG_THRESHOLD = 4;
  let press: { id: number; x: number; y: number } | null = null;
  const dragging = ref(false);
  // the click that follows a real drag must not toggle the section
  let swallowClick = false;

  function toggle(): void {
    if (swallowClick) {
      swallowClick = false;
      return;
    }
    emit("toggle");
  }

  function onRowPointerDown(e: PointerEvent): void {
    swallowClick = false;
    if (e.button !== 0 || !props.draggable || props.memberIndex === null) return;
    const target = e.target as HTMLElement | null;
    // the seats' controls keep their own gestures (a search field, a menu, a link)
    if (
      target?.closest?.(
        ".dock-section-lead, .dock-section-actions, input, textarea, select, a, [contenteditable='true']",
      )
    ) {
      return;
    }
    press = { id: e.pointerId, x: e.clientX, y: e.clientY };
    // NO capture here: a plain click must reach the row's button, and capturing would
    // retarget it. The capture starts when the gesture proves itself a drag.
    window.addEventListener("pointermove", onRowPointerMove);
    window.addEventListener("pointerup", onRowPointerUp);
    window.addEventListener("pointercancel", onRowPointerUp);
  }

  function onRowPointerMove(e: PointerEvent): void {
    if (!press || e.pointerId !== press.id) return;
    if (!dragging.value) {
      const moved = Math.max(Math.abs(e.clientX - press.x), Math.abs(e.clientY - press.y));
      if (moved < DRAG_THRESHOLD) return;
      if (props.memberIndex === null) return;
      dragging.value = true;
      capturePointer(e.pointerId);
      stackDrag.value = {
        paneId: props.paneId,
        hostIndex: props.hostIndex,
        memberIndex: props.memberIndex,
        over: null,
        edge: null,
        outside: false,
      };
    }
    e.preventDefault();
    readTarget(e.clientX, e.clientY);
  }

  /** the landing read: the pane's own sections are the measured rows, and a pointer outside
   *  the stack's box is the unstack's door - never a drop onto some other surface. */
  function readTarget(x: number, y: number): void {
    const state = stackDrag.value;
    const stack = headEl.value?.closest(".dock-stack") as HTMLElement | null;
    if (!state || !stack || props.memberIndex === null) return;
    const box = stack.getBoundingClientRect();
    const outside = x < box.left || x > box.right || y < box.top || y > box.bottom;
    const rows: StackRowRect[] = [];
    for (const el of stack.querySelectorAll<HTMLElement>(":scope > .dock-section")) {
      const index = Number.parseInt(el.dataset.member ?? "-1", 10);
      if (index < 0) continue;
      const r = el.getBoundingClientRect();
      rows.push({ index, top: r.top, bottom: r.bottom });
    }
    const hit = outside ? null : rowDropTargetAt(rows, props.memberIndex, y);
    stackDrag.value = {
      ...state,
      over: hit?.over ?? null,
      edge: hit?.edge ?? null,
      outside,
    };
  }

  function onRowPointerUp(e: PointerEvent): void {
    if (!press || e.pointerId !== press.id) return;
    unwatchPointer();
    const state = stackDrag.value;
    const wasDragging = dragging.value;
    dragging.value = false;
    press = null;
    if (!wasDragging) return; // a plain click: the toggle button's own handler runs
    swallowClick = true;
    endStackDrag();
    if (!state || props.memberIndex === null) return;
    // OUT OF THE STACK'S BOUNDS: the view opens as its own tab
    if (state.outside) {
      api.unstackView(props.paneId, props.hostIndex, props.memberIndex);
      return;
    }
    if (state.over === null || state.edge === null) return;
    const to = memberDropSlot(state.over, state.edge, props.memberIndex);
    if (to !== props.memberIndex) {
      api.reorderMembers(props.paneId, props.hostIndex, props.memberIndex, to);
    }
  }

  function unwatchPointer(): void {
    window.removeEventListener("pointermove", onRowPointerMove);
    window.removeEventListener("pointerup", onRowPointerUp);
    window.removeEventListener("pointercancel", onRowPointerUp);
  }

  /** the drag keeps its pointer even past the pane's edge. The window listeners already
   *  carry the gesture, so a browser that refuses the capture (no live pointer for the id)
   *  costs nothing - the drag simply runs on the listeners. */
  function capturePointer(id: number): void {
    const el = headEl.value;
    if (!el?.setPointerCapture) return;
    try {
      el.setPointerCapture(id);
    } catch {
      // no capture to take: the listeners are the gesture
    }
  }

  /** the section headers form ONE keyboard group: the arrows walk between them, Home/End
   *  take the ends (Enter/Space are the toggle button's own native activation). */
  function onRowKeydown(e: KeyboardEvent): void {
    const nav = e.key;
    if (nav !== "ArrowDown" && nav !== "ArrowUp" && nav !== "Home" && nav !== "End") return;
    const stack = (e.currentTarget as HTMLElement).closest(".dock-stack");
    if (!stack) return;
    const heads = [...stack.querySelectorAll<HTMLElement>(".stack-header-toggle")];
    const at = heads.indexOf(e.target as HTMLElement);
    if (at < 0 || heads.length < 2) return;
    e.preventDefault();
    const next =
      nav === "Home" ? 0
      : nav === "End" ? heads.length - 1
      : nav === "ArrowDown" ? (at + 1) % heads.length
      : (at - 1 + heads.length) % heads.length;
    heads[next]?.focus();
  }

  onBeforeUnmount(() => {
    unwatchPointer();
    if (dragging.value) endStackDrag();
  });
</script>
