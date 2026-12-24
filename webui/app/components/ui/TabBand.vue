<template>
  <!--
    THE STACKED MEMBER: the section's row IS the header (chevron, icon, title, the drag
    handle), so a member's band contributes only the seats it owns - its lead and its
    actions - never a second title row. The seats mount as the section's row does, hence
    the deferred teleport.
  -->
  <template v-if="member">
    <Teleport
      v-if="member.leadEl.value && $slots.lead"
      defer
      :to="member.leadEl.value">
      <div class="tab-band-lead">
        <slot name="lead" />
      </div>
    </Teleport>
    <Teleport
      v-if="member.actionsEl.value && $slots.default"
      defer
      :to="member.actionsEl.value">
      <!-- the wrapper rides along: it carries this band's own scoped styling (the search
           seat's width, the .band-tool look), which a naked slot would lose -->
      <div
        class="tab-band-actions stack"
        role="toolbar"
        :aria-label="title + ' actions'">
        <slot />
      </div>
    </Teleport>
  </template>
  <!--
    THE UNIVERSAL PANEL TOP BAR. NON-SCROLLING BY STRUCTURE: the band renders BEFORE the
    tab's scroll body, so scrolling never moves it. Geometry rides the Files-band contract.
  -->
  <header
    v-else
    class="tab-band"
    :class="{ flush: lead === false, strip }">
    <template v-if="strip">
      <slot />
    </template>
    <template v-else>
      <span
        class="tab-band-title"
        :title="titleAttr ?? undefined">{{ title }}</span>
      <!-- the LEAD seat (the kanban board selector) -->
      <div
        v-if="$slots.lead"
        class="tab-band-lead">
        <slot name="lead" />
      </div>
      <div
        v-if="$slots.default"
        class="tab-band-actions"
        role="toolbar"
        :aria-label="title + ' actions'">
        <!-- the parent's buttons carry their own aria-labels; .band-tool is the shared look -->
        <slot />
      </div>
    </template>
  </header>
</template>

<script setup lang="ts">
  import { inject } from "vue";
  import { STACK_MEMBER_KEY } from "../../composables/stackmember";

  withDefaults(
    defineProps<{
      title?: string;
      titleAttr?: string;
      lead?: boolean;
      /**
       * the strip variant: a pane header's composition row, not a panel band. It renders the
       * default slot RAW (the host's tablist + controls stay direct children), so the dock
       * sheet's .dock-tabbar row is the only source of the strip's geometry numbers.
       */
      strip?: boolean;
    }>(),
    { title: "", lead: true, strip: false },
  );

  // the stacked member's row: present only under a DockSection, whose row takes over
  const member = inject(STACK_MEMBER_KEY, null);
</script>

<style scoped>
  .tab-band {
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex: none;
  }
  /*
   * The PANEL band's numbers. Guarded off the strip: a strip header inherits the dock
   * sheet's .dock-tabbar row verbatim (the 14px lead-in clears the -8px pane tuck, which a
   * strip does not have), so none of these may reach it.
   */
  .tab-band:not(.strip) {
    gap: 4px;
    /*
     * min-height, not height: a band action taller than the row (the settings filter, the
     * insights window select) grows the row instead of clipping.
     */
    min-height: 22px;
    margin-top: 14px;
    padding: 0 8px;
  }
  .tab-band:not(.strip).flush {
    margin-top: 0;
  }
  /* a strip header stretches its children (the .dock-tabbar row) and packs from the start */
  .tab-band.strip {
    align-items: stretch;
    justify-content: flex-start;
  }
  .tab-band-title {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--mono);
    font-size: 12px;
    color: var(--text);
  }
  .tab-band-actions {
    display: flex;
    align-items: center;
    gap: 2px;
    flex-shrink: 0;
  }
  /*
   * A band with the search seat gives the seat ground before it wraps: the title stays
   * whole, the buttons keep their width, and the seat shrinks to its floor, so title +
   * search + buttons hold one line. Below the floor the band wraps as before.
   */
  .tab-band:has(.band-search) .tab-band-title {
    flex-shrink: 0;
  }
  .tab-band-actions:has(.band-search) {
    flex: 1 1 0;
    min-width: min-content;
    justify-content: flex-end;
  }
  .tab-band-lead {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
    flex: 1 1 auto;
  }
  /* the ONE action-button look: FilesTab's files-tool contract promoted to the band */
  .tab-band-actions :deep(.band-tool),
  .tab-band-lead :deep(.band-tool) {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    min-height: 20px;
    padding: 0 4px;
    border: 0;
    background: transparent;
    color: var(--text-dim);
    border-radius: var(--r-chip);
    cursor: pointer;
    font-family: var(--mono);
    font-size: 12px;
  }
  /* the search seat, the AppSidebar's pattern promoted here: a 128px basis that shrinks to
     its 96px floor, so the band shares one line with the New split button beside it. */
  .tab-band-actions :deep(.band-search) {
    flex: 0 1 128px;
    width: auto;
    max-width: 128px;
    min-width: 96px;
  }
  /*
   * INSIDE A STACK the row spends its width on the member's name first: the search seat
   * gives way (down to a readable 64px) instead of squeezing the title to an ellipsis.
   */
  .tab-band-actions.stack {
    flex: 1 1 auto;
    min-width: 0;
  }
  .tab-band-actions.stack :deep(.band-search) {
    flex: 1 1 auto;
    width: auto;
    min-width: 64px;
    max-width: 128px;
  }
  .tab-band-actions :deep(.band-search .search-input input) {
    padding: 2px 20px 2px 6px;
  }
  /*
   * the narrow-pane adaptation, self-measuring: the band only WRAPS when its single row
   * cannot hold title + seat.
   */
  .tab-band:has(.band-search) {
    flex-wrap: wrap;
    row-gap: 4px;
  }
  .tab-band-actions :deep(.band-tool:hover:not(:disabled)) {
    background: var(--z2);
    color: var(--text);
  }
  .tab-band-lead :deep(.band-tool:hover:not(:disabled)) {
    background: var(--z2);
    color: var(--text);
  }
  .tab-band-actions :deep(.band-tool:disabled) {
    opacity: 0.4;
    cursor: default;
  }
</style>
