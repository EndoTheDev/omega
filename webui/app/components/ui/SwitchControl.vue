<template>
  <!--
    omega webui: the form switch, on the foundation's Switch. The host renders the
    label beside it and passes the accessible name (aria-label) plus any class.
  -->
  <Switch
    v-bind="$attrs"
    class="switch-control"
    :checked="checked"
    :disabled="disabled"
    @update:checked="emit('update:checked', $event)">
    <SwitchThumb class="switch-control-thumb" />
  </Switch>
</template>

<script setup lang="ts">
  import { Switch, SwitchThumb } from "@ui-sdk/vue/switch";

  defineOptions({ inheritAttrs: false });

  withDefaults(
    defineProps<{
      checked: boolean;
      disabled?: boolean;
    }>(),
    { disabled: false },
  );

  const emit = defineEmits<{
    (e: "update:checked", checked: boolean): void;
  }>();
</script>

<!--
  Unscoped on purpose: the kit's Switch renders two root nodes (button and hidden
  input), so Vue does not give the button this component's scope attribute and a
  scoped selector never paints the track or the knob.
-->
<style>
  .switch-control {
    position: relative;
    width: 34px;
    height: 18px;
    border-radius: 9px;
    border: 1px solid var(--stroke);
    background: var(--stroke);
    padding: 0;
    cursor: pointer;
    flex: none;
  }
  .switch-control:disabled {
    opacity: 0.5;
    cursor: default;
  }
  .switch-control:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
  .switch-control-thumb {
    position: absolute;
    top: 1px;
    left: 2px;
    width: 14px;
    height: 14px;
    border-radius: 50%;
    background: var(--text);
    transition: left 0.12s;
  }
  .switch-control[aria-checked="true"] {
    background: var(--accent);
    border-color: var(--accent);
  }
  .switch-control[aria-checked="true"] .switch-control-thumb {
    left: 16px;
  }
</style>
