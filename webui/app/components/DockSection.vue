<template>
  <!--
    ONE STACKED VIEW: the section a container renders for each of its views once a second one
    joins - sections, never an inner sub-tab bar. The HEADER is the collapse control and
    the row a member drags by; the body is the host's outlet slot, forwarded from the pane.
  -->
  <section
    class="dock-section"
    :class="{ collapsed: !expanded, 'drop-before': dropEdge === 'before', 'drop-after': dropEdge === 'after' }"
    :data-component="tabKey">
    <button
      type="button"
      class="dock-section-head"
      :id="headId"
      :aria-expanded="expanded"
      :aria-controls="expanded ? bodyId : undefined"
      :aria-label="title"
      :title="title"
      :draggable="draggable"
      @click="toggle"
      @keydown="onKeydown"
      @dragstart="onDragStart"
      @dragend="clearDrop"
      @dragover="onRowDragOver"
      @dragleave="onRowDragLeave"
      @drop="onRowDrop">
      <Icon
        name="chevron-down"
        class="dock-section-chevron"
        :class="{ closed: !expanded }" />
      <Icon
        v-if="icon"
        :name="icon"
        class="dock-section-ic" />
      <span class="dock-section-title">{{ title }}</span>
    </button>
    <div
      v-if="expanded"
      class="dock-section-body"
      :id="bodyId"
      role="region"
      :aria-labelledby="headId">
      <slot />
    </div>
  </section>
</template>

<script setup lang="ts">
  import { inject, ref, useId } from "vue";
  import { DOCK_API_KEY, type DockComponentName } from "../composables/dock";
  import { ROW_MIME, endGesture, memberDrag } from "../composables/dockdnd";
  import Icon from "./ui/Icon.vue";

  const props = withDefaults(
    defineProps<{
      title: string;
      /** the section's identity in the collapse set (component + instance key) */
      tabKey: string;
      /** the view this section renders - the member drag's identity */
      component: DockComponentName;
      expanded: boolean;
      /** the view's glyph, when the registry declares one */
      icon?: string | null;
      /** a member row drags to reorder; the host row is the container's identity and does not */
      draggable?: boolean;
      /** the container this section belongs to: its pane, its host tab, the member's index */
      paneId: string;
      hostIndex: number;
      /** null on the host's own section */
      memberIndex: number | null;
    }>(),
    { icon: null, draggable: false, memberIndex: null },
  );

  const emit = defineEmits<{ (e: "toggle"): void }>();
  const api = inject(DOCK_API_KEY)!;

  // the header owns the body's accessible name; aria-controls names only a body that
  // exists, so it is bound while expanded (a collapsed body is unmounted, not hidden)
  const headId = useId();
  const bodyId = useId();

  const dropEdge = ref<"before" | "after" | null>(null);

  interface RowPayload {
    p: string;
    h: number;
    m: number;
  }
  function isRowDrag(e: DragEvent): boolean {
    return e.dataTransfer?.types.includes(ROW_MIME) ?? false;
  }
  function payloadOf(e: DragEvent): RowPayload | null {
    const raw = e.dataTransfer?.getData(ROW_MIME);
    if (!raw) return null;
    try {
      const d = JSON.parse(raw) as RowPayload;
      return typeof d.p === "string" && Number.isInteger(d.h) && Number.isInteger(d.m) ? d : null;
    } catch {
      return null;
    }
  }

  function toggle(): void {
    emit("toggle");
  }

  /** the section headers form ONE keyboard group: Enter/Space toggle (native button
   *  activation), the arrows walk between headers, Home/End take the ends. */
  function onKeydown(e: KeyboardEvent): void {
    const nav = e.key;
    if (nav !== "ArrowDown" && nav !== "ArrowUp" && nav !== "Home" && nav !== "End") return;
    const stack = (e.currentTarget as HTMLElement).closest(".dock-stack");
    if (!stack) return;
    const heads = [...stack.querySelectorAll<HTMLElement>(".dock-section-head")];
    const at = heads.indexOf(e.currentTarget as HTMLElement);
    if (at < 0 || heads.length < 2) return;
    e.preventDefault();
    const next =
      nav === "Home" ? 0
      : nav === "End" ? heads.length - 1
      : nav === "ArrowDown" ? (at + 1) % heads.length
      : (at - 1 + heads.length) % heads.length;
    heads[next]?.focus();
  }

  function onDragStart(e: DragEvent): void {
    if (!props.draggable || props.memberIndex === null) return;
    // a member drag is its OWN gesture: the tab record stays cold, or the pane's body
    // handlers would read it as a tab looking for a pane
    e.stopPropagation();
    e.dataTransfer?.setData(
      ROW_MIME,
      JSON.stringify({ p: props.paneId, h: props.hostIndex, m: props.memberIndex }),
    );
    if (e.dataTransfer) e.dataTransfer.effectAllowed = "move";
    memberDrag.start({
      paneId: props.paneId,
      hostIndex: props.hostIndex,
      memberIndex: props.memberIndex,
      component: props.component,
    });
  }

  /** the drop lands between rows: above the row's midpoint is "before", below is "after" */
  function onRowDragOver(e: DragEvent): void {
    if (!isRowDrag(e)) return;
    e.preventDefault();
    e.stopPropagation();
    if (e.dataTransfer) e.dataTransfer.dropEffect = "move";
    const rect = (e.currentTarget as HTMLElement).getBoundingClientRect();
    dropEdge.value = e.clientY < rect.top + rect.height / 2 ? "before" : "after";
  }

  function onRowDragLeave(e: DragEvent): void {
    if (e.target !== e.currentTarget) return;
    dropEdge.value = null;
  }

  function onRowDrop(e: DragEvent): void {
    if (!isRowDrag(e)) return;
    e.preventDefault();
    e.stopPropagation();
    const d = payloadOf(e);
    const edge = dropEdge.value;
    clearDrop();
    if (!d) return;
    // OUTSIDE ITS OWN CONTAINER the row unstacks: the view returns to its seat-map home,
    // whether it was released on another pane or on a different container's header
    if (d.p !== props.paneId || d.h !== props.hostIndex) {
      api.unstackView(d.p, d.h, d.m);
      return;
    }
    // a row reorders inside the container it started in
    if (edge === null) return;
    const over = props.memberIndex ?? 0;
    const insertBefore = edge === "before" ? over : over + 1;
    api.reorderMembers(
      props.paneId,
      props.hostIndex,
      d.m,
      insertBefore > d.m ? insertBefore - 1 : insertBefore,
    );
  }

  function clearDrop(): void {
    dropEdge.value = null;
    endGesture();
  }
</script>
