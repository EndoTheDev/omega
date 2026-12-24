<template>
  <!--
    THE KIT TEXT FIELD: the foundation's Input with omega's attributes passed through
    (type, placeholder, aria-label, autocomplete, class). The host keeps its own label,
    help and error lines; the wrapper carries the accessible name and forwards focus.
  -->
  <Input
    ref="control"
    v-bind="$attrs"
    class="kit-input"
    :model-value="modelValue"
    :disabled="disabled"
    :read-only="readOnly"
    :type="type"
    @update:model-value="onUpdate" />
</template>

<script setup lang="ts">
  import { ref } from "vue";
  import { Input } from "@ui-sdk/vue/input";

  defineOptions({ inheritAttrs: false });

  withDefaults(
    defineProps<{
      modelValue?: string;
      /** the input's HTML type; the kit forwards it to the native input */
      type?: string;
      disabled?: boolean;
      readOnly?: boolean;
    }>(),
    { modelValue: "", type: "text", disabled: false, readOnly: false },
  );

  const emit = defineEmits<{
    (e: "update:modelValue", value: string): void;
  }>();

  const control = ref<{ $el?: HTMLElement | null } | null>(null);

  function onUpdate(value: string) {
    emit("update:modelValue", value);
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
