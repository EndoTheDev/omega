<template>
  <!--
    omega webui: THE TOGGLE PILL - the row switch, now the foundation's Switch through
    SwitchControl. The pill carries NO armed state and NO confirm label, so that shape
    cannot come back through the shared component: one activation emits exactly one
    intent and the host applies it.
    The consequence text that used to gate the second click rides the switch's title
    (`hint`) - readable on hover, never a gate - and it is folded into the accessible
    name: a screen reader never sees a title tooltip, so `:aria-label="label"` alone
    left the consequence (module dependents, registry exclusions) unheard.
    The host's `state` is the only value this wrapper reads; there is no `checked` prop
    for Vue's prop diff to skip, so the stale-arm trap stays structurally dead, and the
    `on` class rides the switch so the host's own paint hooks keep working.
  -->
  <SwitchControl
    class="toggle-pill"
    :class="{ on: state }"
    :checked="state"
    :disabled="disabled"
    :aria-label="accessibleName"
    :title="accessibleName"
    @update:checked="emit('click')" />
</template>

<script setup lang="ts">
  import { computed } from "vue";
  import SwitchControl from "./SwitchControl.vue";

  const props = withDefaults(
    defineProps<{
      state: boolean;
      label: string;
      hint?: string;
      disabled?: boolean;
    }>(),
    { hint: "", disabled: false },
  );

  // accessibleName: the next move plus its consequence, composed ONCE and bound to both
  // attributes so the tooltip and the accessible name can never drift.
  const accessibleName = computed(() =>
    props.hint ? `${props.label} - ${props.hint}` : props.label,
  );

  // ONE activation, ONE intent: the kit reports the flip it wants, the host toggles its
  // own live state - the wrapper never holds a next value.
  const emit = defineEmits<{
    (e: "click"): void;
  }>();
</script>
