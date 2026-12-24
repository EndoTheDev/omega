<template>
  <!--
    THE WATERFALL: a trace's spans on one shared time axis, as a tree of rows, on the
    foundation's Waterfall primitive. The primitive owns the geometry (each row carries
    --waterfall-start / --waterfall-size) and the treegrid keyboard: one tab stop, arrow
    keys walk the rows and open or close a branch, Enter/Space selects a span. This
    wrapper paints the name column and the bar from omega's tokens, one colour per kind.
  -->
  <Waterfall
    class="kit-wf"
    :aria-label="label"
    :items="items"
    :range="range"
    :value="value"
    :expanded="expanded"
    :get-bar-label="barLabel"
    @update:value="onValue"
    @update:expanded="onExpanded">
    <WaterfallHeaderRow class="kit-wf-row kit-wf-axisrow">
      <WaterfallColumnHeader class="kit-wf-head kit-wf-colname">step</WaterfallColumnHeader>
      <WaterfallAxis class="kit-wf-bar kit-wf-axis" />
    </WaterfallHeaderRow>
    <WaterfallRow
      v-for="row in rows"
      :key="row.item.value"
      :value="row.item.value"
      class="kit-wf-row">
      <WaterfallRowHeader class="kit-wf-head">
        <WaterfallIndicator
          v-if="row.item.children?.length"
          class="kit-wf-ind">{{ row.open ? "▾" : "▸" }}</WaterfallIndicator>
        <span
          class="kit-wf-name"
          :data-kind="row.item.kind">{{ row.item.label }}</span>
        <span class="kit-wf-dur">{{ formatMs(row.item.duration) }}</span>
      </WaterfallRowHeader>
      <WaterfallBar
        class="kit-wf-bar"
        :data-kind="row.item.kind">
        <span
          class="kit-wf-paint"
          :data-kind="row.item.kind" />
      </WaterfallBar>
    </WaterfallRow>
  </Waterfall>
</template>

<script setup lang="ts">
  import { computed } from "vue";
  import {
    Waterfall,
    WaterfallAxis,
    WaterfallBar,
    WaterfallColumnHeader,
    WaterfallHeaderRow,
    WaterfallIndicator,
    WaterfallRow,
    WaterfallRowHeader,
  } from "@ui-sdk/vue/waterfall";

  /** one span of the trace: the kit's fields plus the kind that paints its bar */
  interface WfItem {
    value: string;
    label: string;
    start: number;
    duration: number;
    kind: string;
    children?: WfItem[];
  }

  const props = withDefaults(
    defineProps<{
      /** the accessible name of the treegrid: a treegrid is not named from content */
      label: string;
      items: WfItem[];
      /** the stretch of time the axis shows, as [start, end] in milliseconds */
      range: [number, number];
      /** the spans whose children show */
      expanded?: string[];
      /** the selected span */
      value?: string | null;
      /** what a screen reader hears for a bar; the primitive's default when omitted */
      barLabel?: (item: WfItem, details: { start: string; duration: string }) => string;
    }>(),
    { expanded: () => [], value: null, barLabel: undefined },
  );

  const emit = defineEmits<{
    (e: "valueChange", value: string | null): void;
    (e: "expandedChange", expanded: string[]): void;
  }>();

  interface Row {
    item: WfItem;
    open: boolean;
  }

  // every span renders in tree order; the primitive hides a closed branch's children and
  // indents each row by its --waterfall-level
  const rows = computed<Row[]>(() => {
    const out: Row[] = [];
    const open = new Set(props.expanded ?? []);
    const walk = (list: readonly WfItem[]): void => {
      for (const item of list) {
        out.push({ item, open: open.has(item.value) });
        if (item.children?.length) walk(item.children);
      }
    };
    walk(props.items);
    return out;
  });

  function onValue(next: string | null): void {
    emit("valueChange", next);
  }

  function onExpanded(next: string[]): void {
    emit("expandedChange", [...(next ?? [])]);
  }

  function formatMs(ms: number): string {
    if (!Number.isFinite(ms) || ms < 0) return "-";
    if (ms < 1000) return `${Math.round(ms)} ms`;
    return `${(ms / 1000).toFixed(2)} s`;
  }
</script>

<style scoped>
  .kit-wf {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-width: 0;
  }
  .kit-wf-row {
    display: grid;
    grid-template-columns: minmax(160px, 260px) 1fr;
    align-items: center;
    gap: 8px;
    padding: 2px 4px;
    border-radius: var(--r-chip);
    min-width: 0;
  }
  .kit-wf-row[data-selected] {
    background: var(--z2);
  }
  .kit-wf-row:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: -2px;
  }
  .kit-wf-head {
    display: flex;
    align-items: center;
    gap: 4px;
    padding-left: calc((var(--waterfall-level, 1) - 1) * 12px);
    min-width: 0;
    font-size: 12px;
    color: var(--text);
  }
  .kit-wf-colname {
    padding-left: 0;
    color: var(--text-dim);
  }
  .kit-wf-ind {
    flex: none;
    width: 10px;
    color: var(--text-dim);
    font-size: 10px;
    line-height: 1;
  }
  .kit-wf-name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .kit-wf-dur {
    flex: none;
    margin-left: auto;
    color: var(--text-dim);
    font-size: 11px;
  }
  .kit-wf-bar {
    position: relative;
    height: 16px;
    min-width: 0;
    border-left: 1px solid var(--stroke);
  }
  .kit-wf-paint {
    position: absolute;
    top: 3px;
    bottom: 3px;
    left: var(--waterfall-start);
    width: var(--waterfall-size);
    min-width: 2px;
    border-radius: var(--r-chip);
  }
  .kit-wf-paint[data-kind="model"] {
    background: var(--accent);
  }
  .kit-wf-paint[data-kind="thinking"] {
    background: var(--text-dim);
  }
  .kit-wf-paint[data-kind="tool"] {
    background: var(--unread);
  }
  .kit-wf-paint[data-kind="delegate"] {
    background: var(--ok);
  }
  .kit-wf-paint[data-kind="approval"] {
    background: var(--warn);
  }
  .kit-wf-axisrow {
    height: 16px;
  }
  .kit-wf-axis {
    border-left: 1px solid var(--stroke);
  }
  .kit-wf-axis > span {
    position: absolute;
    top: 0;
    left: var(--waterfall-tick);
    transform: translateX(-50%);
    color: var(--text-dim);
    font-size: 10px;
    white-space: nowrap;
  }
</style>
