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
    @update:checked="emit('update:checked', $event)" />
</template>

<script setup lang="ts">
  import { Switch } from "@ui-sdk/vue/switch";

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

<style scoped>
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
  .switch-control::after {
    content: "";
    position: absolute;
    top: 2px;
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
  .switch-control[aria-checked="true"]::after {
    left: 16px;
  }
</style>
