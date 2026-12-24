<template>
  <!--
    THE KIT CHECKBOX: the foundation's Checkbox with the native checkbox contract the
    forms already speak: a boolean v-model, or an array v-model carrying `value` for the
    multi-select sets. The visible box is the kit's button role=checkbox; the kit keeps
    the hidden form input in step.
  -->
  <Checkbox
    v-bind="$attrs"
    class="kit-checkbox"
    :checked="isChecked"
    :disabled="disabled"
    :value="formValue"
    @update:checked="onChecked">
    <CheckboxIndicator class="kit-checkbox-indicator" />
  </Checkbox>
</template>

<script setup lang="ts">
  import { computed } from "vue";
  import { Checkbox, CheckboxIndicator } from "@ui-sdk/vue/checkbox";

  defineOptions({ inheritAttrs: false });

  const props = withDefaults(
    defineProps<{
      /** boolean for a single box, string[] for a set of boxes */
      modelValue?: boolean | string[] | null;
      /** the checked state when the host owns it without v-model */
      checked?: boolean;
      /** the value this box adds to an array modelValue */
      value?: string | number;
      disabled?: boolean;
    }>(),
    {
      modelValue: undefined,
      checked: undefined,
      value: undefined,
      disabled: false,
    },
  );

  const emit = defineEmits<{
    (e: "update:modelValue", value: boolean | string[]): void;
    (e: "update:checked", value: boolean | string[]): void;
  }>();

  const isChecked = computed(() => {
    if (Array.isArray(props.modelValue)) {
      return props.modelValue.includes(props.value as string);
    }
    if (props.checked !== undefined) return props.checked;
    return Boolean(props.modelValue);
  });

  const formValue = computed(() =>
    props.value === undefined ? undefined : String(props.value),
  );

  function onChecked(next: boolean) {
    let out: boolean | string[];
    if (Array.isArray(props.modelValue)) {
      const value = props.value as string;
      out = next
        ? [...props.modelValue, value]
        : props.modelValue.filter((entry) => entry !== value);
    } else {
      out = next;
    }
    emit("update:modelValue", out);
    emit("update:checked", out);
  }
</script>

<!--
  Unscoped on purpose: the kit's Checkbox renders two root nodes (its button and its
  hidden input), so Vue does not give the button this component's scope attribute.
-->
<style>
  .kit-checkbox {
    position: relative;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 13px;
    height: 13px;
    flex: none;
    margin: 0;
    padding: 0;
    border: 1px solid var(--text-dim);
    border-radius: 3px;
    background: var(--z0);
    color: var(--text);
    cursor: pointer;
    vertical-align: middle;
  }
  .kit-checkbox:hover:not(:disabled) {
    border-color: var(--accent);
  }
  .kit-checkbox:focus-visible {
    outline: 1px solid var(--accent);
    outline-offset: 1px;
  }
  .kit-checkbox:disabled {
    opacity: 0.5;
    cursor: default;
  }
  .kit-checkbox[aria-checked="true"] {
    background: var(--accent);
    border-color: var(--accent);
  }
  .kit-checkbox-indicator {
    position: relative;
    display: block;
    width: 100%;
    height: 100%;
  }
  .kit-checkbox[aria-checked="true"] .kit-checkbox-indicator::after {
    content: "";
    position: absolute;
    left: 4px;
    top: 1px;
    width: 3px;
    height: 7px;
    border: solid var(--text);
    border-width: 0 1.5px 1.5px 0;
    transform: rotate(45deg);
  }
</style>
