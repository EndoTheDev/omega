<template>
  <!--
    THE TAB STRIP: the pane header's tablist. The chips are data, never markup the host
    hand-rolls: role=tab, its selected state, its glyph/badge/label, the close affordance
    and the drag hooks all render here, while the host owns the dock semantics (which tab,
    which gesture, where a drop lands). The strip's look is the dock sheet's (.dock-tabs /
    .dock-tab), so no number is re-declared here.
  -->
  <div
    class="dock-tabs"
    role="tablist"
    :aria-label="ariaLabel">
    <template
      v-for="tab in tabs"
      :key="tab.index">
      <div
        class="dock-tab"
        :class="{
          active: tab.active,
          'caret-before': tab.caret,
          'drop-join': tab.join,
          'drop-refused': tab.refused,
          'ic-only': tab.iconOnly,
        }"
        :data-index="tab.index"
        role="tab"
        :aria-selected="tab.active"
        :aria-label="tab.iconOnly ? tab.title : undefined"
        :title="tab.title"
        :draggable="true"
        @click="$emit('select', tab.index)"
        @contextmenu.prevent.stop="$emit('tabmenu', tab.index, $event)"
        @dragstart="$emit('dragstart', tab.index, $event)"
        @dragover="$emit('dragover', $event)"
        @drop="$emit('drop', $event)">
        <!-- the glyph belongs to an ICON-ONLY chip: a text chip carries its title and no glyph -->
        <Icon
          v-if="tab.icon && tab.iconOnly"
          :name="tab.icon"
          class="dock-tab-ic" />
        <span
          v-if="tab.badge"
          class="dock-tab-badge"
          role="status"
          :aria-label="tab.badge + ' unread'">{{ tab.badge }}</span>
        <span
          v-if="!tab.iconOnly"
          class="dock-tab-title"><Tooltip
            :text="tab.description || ''"
            side="bottom"><span class="dock-tab-title-text">{{ tab.title }}</span></Tooltip></span>
        <!-- the close is an INLINE seat on a named chip; an icon chip seats it in its
             top-right corner (main.css), because the fixed 32px seat holds no glyph beside
             it - the chip carries one X either way and never changes width when it shows -->
        <BandButton
          v-if="tab.close"
          class="dock-tab-close"
          :class="{ locked: tab.locked }"
          :label="'close ' + tab.title + ' tab'"
          :aria-disabled="tab.locked || undefined"
          :tabindex="tab.locked ? -1 : undefined"
          :title="tab.locked ? 'the last tab cannot close' : 'close tab'"
          @click.stop="$emit('close', tab.index)">
          ×
        </BandButton>
      </div>
    </template>
    <!-- the host's trailing door (the '+' new session / the empty pane's remove X) -->
    <slot />
  </div>
</template>

<script setup lang="ts">
  import Icon from "./Icon.vue";
  import BandButton from "./BandButton.vue";
  import Tooltip from "./Tooltip.vue";
  import type { TabStripEntry } from "./tabStrip";

  withDefaults(
    defineProps<{
      tabs: readonly TabStripEntry[];
      /** the tablist's accessible name */
      ariaLabel?: string;
    }>(),
    { ariaLabel: "pane tabs" },
  );

  defineEmits<{
    (e: "select", index: number): void;
    (e: "tabmenu", index: number, event: MouseEvent): void;
    (e: "close", index: number): void;
    (e: "dragstart", index: number, event: DragEvent): void;
    (e: "dragover", event: DragEvent): void;
    (e: "drop", event: DragEvent): void;
  }>();
</script>
