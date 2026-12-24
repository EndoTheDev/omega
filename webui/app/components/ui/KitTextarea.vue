<template>
  <!--
    THE KIT TEXT AREA: the foundation's Textarea with omega's attributes passed through
    (rows, read-only flag, aria-label, class). Native key and input listeners ride the
    attrs.
  -->
  <Textarea
    ref="control"
    v-bind="$attrs"
    class="kit-textarea"
    :model-value="modelValue"
    :disabled="disabled"
    :read-only="readOnly"
    @update:model-value="onUpdate" />
</template>

<script setup lang="ts">
  import { ref } from "vue";
  import { Textarea } from "@ui-sdk/vue/textarea";

  defineOptions({ inheritAttrs: false });

  withDefaults(
    defineProps<{
      modelValue?: string;
      disabled?: boolean;
      readOnly?: boolean;
    }>(),
    { modelValue: "", disabled: false, readOnly: false },
  );

  const emit = defineEmits<{
    (e: "update:modelValue", value: string): void;
  }>();

  const control = ref<{ $el?: HTMLElement | null } | null>(null);

  function onUpdate(value: string) {
    emit("update:modelValue", value);
  }

  function element(): HTMLTextAreaElement | null {
    return (control.value?.$el as HTMLTextAreaElement | null) ?? null;
  }

  function focus() {
    element()?.focus();
  }

  function contains(node: Node | null) {
    return !!node && !!element()?.contains(node);
  }

  defineExpose({ focus, contains });
</script>
