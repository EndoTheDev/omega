<template>
  <!--
    THE BAND BUTTON: the foundation's native Button with the band seat's paint. The
    accessible name lives on the host (title defaults to it); disabled is aria-disabled,
    so the button keeps focus; the Icon wrapper keeps the glyph aria-hidden.
  -->
  <Button
    ref="btn"
    class="band-tool kit-tool"
    :type="type"
    :disabled="disabled"
    :focusable-when-disabled="disabled || undefined"
    :aria-label="label"
    :title="title ?? label"
    :aria-pressed="pressed"
    :style="toneStyle"
    @click="onClick">
    <Icon
      v-if="icon"
      :name="icon"
      :size="iconSize" />
    <slot>{{ text }}</slot>
  </Button>
</template>

<script setup lang="ts">
  import { computed, ref } from "vue";
  import { Button } from "@ui-sdk/vue/button";
  import Icon from "./Icon.vue";
  import { cssVar } from "../../composables/tokens";

  const props = withDefaults(
    defineProps<{
      /** the accessible name (host title + aria-label) */
      label: string;
      /** the tooltip when it must differ from the name */
      title?: string;
      /** an Icon vocabulary name */
      icon?: string;
      /** 13 is the band/row-action size (DESIGN.md) */
      iconSize?: number;
      /** visible text when the default slot is not used */
      text?: string;
      /** the toggle state; a pressed button reports aria-pressed */
      pressed?: boolean;
      disabled?: boolean;
      tone?: "plain" | "danger";
      /** the native button type; a form's submit seat passes submit */
      type?: "button" | "submit" | "reset";
    }>(),
    { iconSize: 13, disabled: false, tone: "plain", pressed: undefined, type: "button" },
  );

  const emit = defineEmits<{
    (e: "click", event: MouseEvent): void;
  }>();

  // the ONE paint slot the primitive reads from the bridge: danger is --err, and
  // main.css consumes --band-tool-tone with the plain dim-text fallback.
  const toneStyle = computed(() =>
    props.tone === "danger"
      ? { "--band-tool-tone": cssVar("err") }
      : undefined,
  );

  function onClick(event: MouseEvent) {
    emit("click", event);
  }

  // a host that held a ref on the native button before the kit keeps its focus path
  const btn = ref<{ $el?: HTMLElement | null } | null>(null);
  function focus() {
    btn.value?.$el?.focus();
  }
  defineExpose({ focus });
</script>
