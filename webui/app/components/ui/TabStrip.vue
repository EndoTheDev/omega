<template>
  <!--
    THE TAB STRIP: the pane header's tablist, the kit's Tabs. TabsList is the scrolling
    .dock-tabs row and each chip is a kit tab rendered as omega's own markup through the
    #render slot (the div, glyph, badge, title tooltip and close seat). The kit owns
    role=tablist, role=tab, the roving tab stop and the arrow keys; the host owns the dock
    semantics (which tab is active, the menu, the drop hooks). The look stays the dock
    sheet's (.dock-tabs / .dock-tab), so no number is re-declared here.
  -->
  <Tabs
    class="dock-tabs-root"
    orientation="horizontal"
    :value="activeValue"
    @value-change="onValueChange">
    <TabsList
      class="dock-tabs"
      :aria-label="ariaLabel">
      <TabsTab
        v-for="tab in tabs"
        :key="tab.index"
        :value="String(tab.index)"
        class="dock-tab"
        :class="{
          active: tab.active,
          'caret-before': tab.caret,
          'drop-join': tab.join,
          'drop-refused': tab.refused,
          'ic-only': tab.iconOnly,
        }"
        :data-index="tab.index"
        :aria-label="tab.iconOnly ? tab.title : undefined"
        :title="tab.title"
        :draggable="true"
        @contextmenu.prevent.stop="$emit('tabmenu', tab.index, $event)"
        @dragstart="$emit('dragstart', tab.index, $event)"
        @dragover="$emit('dragover', $event)"
        @drop="$emit('drop', $event)">
        <template #render="{ props: tabProps }">
          <div v-bind="tabProps">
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
      </TabsTab>
      <!-- the host's trailing door (the '+' new session / the empty pane's remove X) -->
      <slot />
    </TabsList>
  </Tabs>
</template>

<script setup lang="ts">
  import { computed } from "vue";
  import { Tabs, TabsList, TabsTab } from "@ui-sdk/vue/tabs";
  import Icon from "./Icon.vue";
  import BandButton from "./BandButton.vue";
  import Tooltip from "./Tooltip.vue";
  import type { TabStripEntry } from "./tabStrip";

  const props = withDefaults(
    defineProps<{
      tabs: readonly TabStripEntry[];
      /** the tablist's accessible name */
      ariaLabel?: string;
    }>(),
    { ariaLabel: "pane tabs" },
  );

  const emit = defineEmits<{
    (e: "select", index: number): void;
    (e: "tabmenu", index: number, event: MouseEvent): void;
    (e: "close", index: number): void;
    (e: "dragstart", index: number, event: DragEvent): void;
    (e: "dragover", event: DragEvent): void;
    (e: "drop", event: DragEvent): void;
  }>();

  /** the host's active tab is the kit's controlled value (never a second selection state) */
  const activeValue = computed(() => {
    const active = props.tabs.find((tab) => tab.active);
    return active ? String(active.index) : null;
  });

  function onValueChange(value: string | null): void {
    if (value === null) return;
    const index = Number.parseInt(value, 10);
    if (!Number.isInteger(index)) return;
    if (props.tabs.find((tab) => tab.active)?.index === index) return;
    emit("select", index);
  }
</script>
