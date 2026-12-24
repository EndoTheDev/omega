<template>
  <!--
    ONE search input, shared by the sidebar (session search) and the settings pane. The
    field is the kit's suggestions field (the text is the value); the host filters its
    own list below.
  -->
  <span class="search-input">
    <KitAutocomplete
      ref="inputEl"
      :model-value="modelValue"
      :placeholder="placeholder"
      :aria-label="placeholder"
      class="search-field"
      @update:model-value="emit('update:modelValue', $event)"
      @keydown.esc.prevent="clear()" />
    <BandButton
      v-if="modelValue.length > 0"
      class="search-clear"
      label="Clear search"
      title="Clear"
      @click="clear()">
      &#215;
    </BandButton>
  </span>
</template>

<script setup lang="ts">
  import { ref } from "vue";
  import BandButton from "../ui/BandButton.vue";
  import KitAutocomplete from "../ui/KitAutocomplete.vue";

  const inputEl = ref<{ focus: () => void } | null>(null);

  defineProps<{
    modelValue: string;
    placeholder: string;
  }>();

  const emit = defineEmits<{
    (e: "update:modelValue", value: string): void;
  }>();

  function clear() {
    emit("update:modelValue", "");
    inputEl.value?.focus();
  }
</script>
