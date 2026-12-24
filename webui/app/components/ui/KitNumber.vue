<template>
  <!--
    THE KIT NUMBER FIELD: the foundation's NumberInput owns the stepping, the parsing and
    the hidden form value. The host keeps its string draft (an empty field is a real
    state: inherit), so the wrapper maps the string to the number and back.
  -->
  <NumberInput
    class="kit-number"
    :model-value="numeric"
    :min="min"
    :max="max"
    :step="step"
    :format="format"
    :disabled="disabled"
    :read-only="readOnly"
    @update:model-value="onUpdate">
    <NumberInputControl
      ref="control"
      v-bind="$attrs"
      class="kit-number-control" />
  </NumberInput>
</template>

<script setup lang="ts">
  import { computed, ref } from "vue";
  import {
    NumberInput,
    NumberInputControl,
  } from "@ui-sdk/vue/number-input";

  defineOptions({ inheritAttrs: false });

  const props = withDefaults(
    defineProps<{
      /** the host's string draft; "" is an empty number field */
      modelValue?: string | number | null;
      min?: number;
      max?: number;
      step?: number;
      /** the control text options; digits render ungrouped unless a host overrides them */
      format?: Intl.NumberFormatOptions;
      disabled?: boolean;
      readOnly?: boolean;
    }>(),
    {
      modelValue: "",
      min: undefined,
      max: undefined,
      step: undefined,
      format: () => ({ useGrouping: false }),
      disabled: false,
      readOnly: false,
    },
  );

  const emit = defineEmits<{
    (e: "update:modelValue", value: string): void;
  }>();

  const control = ref<{ $el?: HTMLElement | null } | null>(null);

  const numeric = computed<number | null>(() => {
    const raw = props.modelValue;
    if (raw === "" || raw === null || raw === undefined) return null;
    const n = typeof raw === "number" ? raw : parseFloat(raw);
    return Number.isFinite(n) ? n : null;
  });

  function onUpdate(value: number | null) {
    emit("update:modelValue", value === null ? "" : String(value));
  }

  function element(): HTMLInputElement | null {
    return (control.value?.$el as HTMLInputElement | null) ?? null;
  }

  function focus() {
    element()?.focus();
  }

  function contains(node: Node | null) {
    return !!node && !!element()?.contains(node);
  }

  defineExpose({ focus, contains });
</script>
