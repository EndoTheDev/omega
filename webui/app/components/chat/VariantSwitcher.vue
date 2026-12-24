<template>
  <div class="variant-switcher">
    <BandButton
      class="v-arrow"
      label="previous variant"
      title="previous variant"
      :disabled="vLabel.index <= 0"
      @click.stop="emit('select', vLabel.index - 1)">«</BandButton>
    <span class="v-pos">{{ vLabel.index + 1 }}/{{ vLabel.count }}</span>
    <BandButton
      class="v-arrow"
      label="next variant"
      title="next variant"
      :disabled="vLabel.index >= vLabel.count - 1"
      @click.stop="emit('select', vLabel.index + 1)">»</BandButton>
  </div>
</template>

<script setup lang="ts">
  import { computed } from "vue";

  import BandButton from "../ui/BandButton.vue";
  import { variantLabel, type VariantBlock } from "../../composables/omega";

  const props = defineProps<{
    variant: VariantBlock;
    itemId?: string;
  }>();
  const emit = defineEmits<{
    (e: "select", index: number): void;
  }>();

  const vLabel = computed(() => variantLabel(props.variant, props.itemId));
</script>

<style scoped>
  /* the switcher is a 16px chip; the kit button's 20px floor would outgrow it */
  .v-arrow {
    min-height: 14px;
  }
  .v-arrow:hover:not(:disabled):not([aria-disabled="true"]) {
    background: none;
    color: var(--accent);
  }
  .v-arrow[aria-disabled="true"] {
    opacity: 0.35;
    cursor: default;
  }
</style>