<template>
  <!--
    THE STACKED MEMBER'S HEADER: the card's own top row. Every seat is a slot, because the
    member's own band teleports its controls here - the chevron (the collapse door, drawn by
    the kit unless a host supplies its own), the view's glyph, the title, the lead seat and
    the action seat. The empty seats keep their width, so titles line up down the stack
    whether or not a view declares a glyph. The host owns the drag: this component only
    reports the toggle.
  -->
  <div class="stack-header">
    <button
      type="button"
      class="stack-header-toggle"
      :id="id"
      :aria-expanded="expanded"
      :aria-controls="controls"
      :aria-label="label"
      :title="label"
      @click="$emit('toggle')">
      <span class="stack-header-chevron">
        <slot name="chevron">
          <Icon
            name="chevron-down"
            class="stack-header-chevron-ic"
            :class="{ closed: !expanded }" />
        </slot>
      </span>
      <span class="stack-header-icon">
        <slot name="icon" />
      </span>
      <span class="stack-header-title">
        <slot name="title">{{ label }}</slot>
      </span>
    </button>
    <span class="stack-header-lead">
      <slot name="lead" />
    </span>
    <span class="stack-header-actions">
      <slot name="actions" />
    </span>
  </div>
</template>

<script setup lang="ts">
  import Icon from "./Icon.vue";

  withDefaults(
    defineProps<{
      /** the member's title: the row's accessible name */
      label: string;
      /** the id the member's body region points at */
      id?: string;
      /** the body the toggle controls */
      controls?: string;
      /** the row's collapse state, which the kit's own chevron reads */
      expanded?: boolean;
    }>(),
    { id: undefined, controls: undefined, expanded: true },
  );

  defineEmits<{ (e: "toggle"): void }>();
</script>
