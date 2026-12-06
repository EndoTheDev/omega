<template>
  <!--
    ONE STACKED VIEW: the section a container renders for each of its views once a second one
    joins (Q14 - sections, never an inner sub-tab bar). The HEADER is the collapse control and
    the row a member drags by; the body is the host's outlet slot, forwarded from the pane.
  -->
  <section
    class="dock-section"
    :class="{ collapsed: !expanded, 'drop-before': dropEdge === 'before', 'drop-after': dropEdge === 'after' }"
    :data-component="tabKey">
    <button
      type="button"
      class="dock-section-head"
      :aria-expanded="expanded"
      :title="title"
      :draggable="draggable"
      @click="toggle"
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
    <div v-if="expanded" class="dock-section-body">
      <slot />
    </div>
  </section>
</template>

<script setup lang="ts">
  import { inject, ref } from "vue";
  import { DOCK_API_KEY } from "../composables/dock";
  import Icon from "./ui/Icon.vue";

  const ROW_MIME = "application/x-omega-dock-row";

  const props = withDefaults(
    defineProps<{
      title: string;
      /** the section's identity in the collapse set (component + instance key) */
      tabKey: string;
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
    // part 1 reorders inside the container it started in; a cross-container drag is part 2
    if (!d || edge === null || d.p !== props.paneId || d.h !== props.hostIndex) return;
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
  }
</script>
