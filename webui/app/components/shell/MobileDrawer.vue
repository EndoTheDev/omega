<template>
  <!--
    the mobile drawer: a desktop-closed sidebar (the pane pruned from the tree,
    page-lifetime by design) must not gate it - the drawer reads no dock-tree presence.
    The foundation's Dialog carries the dialog role and its dismissal; the drawer stays
    in the page's own layout (inline) beside the scrim the shell draws.
  -->
  <KitDialog
    :open="open"
    inline
    :modal="false"
    :dismissible="false"
    @close="$emit('close')">
    <template #surface="sp">
      <section
        v-bind="sp.props"
        class="mobile-drawer"
        :class="[side, { open }]"
        :aria-modal="false"
        :aria-label="ariaLabel">
        <div
          class="mobile-drawer-tabbar"
          role="tablist"
          :aria-label="ariaLabel + ' tabs'">
          <BandButton
            v-for="(t, i) in tabs"
            :key="t.id"
            class="mobile-drawer-tab"
            :class="{ active: i === modelValue }"
            role="tab"
            :label="t.title"
            :aria-selected="i === modelValue"
            :title="t.title"
            :icon="t.icon || undefined"
            :icon-size="13"
            @click="$emit('update:modelValue', i)" />
        </div>
        <div class="mobile-drawer-content">
          <slot />
        </div>
      </section>
    </template>
  </KitDialog>
</template>

<script setup lang="ts">
  import BandButton from "../ui/BandButton.vue";
  import KitDialog from "../ui/KitDialog.vue";

  defineProps<{
    open: boolean;
    side: "left" | "right" | "bottom";
    tabs: { id: string; title: string; icon: string | null }[];
    modelValue: number;
    ariaLabel: string;
  }>();
  defineEmits<{
    (e: "update:modelValue", i: number): void;
    (e: "close"): void;
  }>();
</script>

<style scoped>
  /* the kit hover (main.css .kit-tool:hover, 0,4,0) would drop the active tab's raised fill */
  .mobile-drawer-tab.active:hover:not(:disabled):not([aria-disabled="true"]) {
    background: var(--z1-raised);
  }
</style>
