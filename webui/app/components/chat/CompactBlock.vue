<template>
  <!-- ONE compact, one block. The live instance is fed by the four notices; the durable
       instance is the compress tool pair the store holds, so a reload renders the same
       block from the conversation itself. -->
  <details
    class="toolcall compact-block"
    :data-compact-state="status">
    <summary>
      <Icon
        name="tools"
        class="tool-ic"
        :class="iconState" />
      <span class="tool-name">compress</span>
      <span
        class="compact-text"
        :class="{ 'is-error': isError }">{{ line }}</span>
      <span
        v-if="elapsedLabel"
        class="tool-elapsed">{{ elapsedLabel }}</span>
    </summary>
    <div
      v-if="summary"
      class="tool-section">
      <span class="tool-section-label">output</span>
      <pre class="tool-output tool-result">{{ summary }}</pre>
    </div>
    <div
      v-if="file"
      class="tool-section">
      <span class="tool-section-label">file</span>
      <pre class="tool-output">{{ file }}</pre>
    </div>
    <div
      v-if="!summary && isError"
      class="tool-section">
      <span class="tool-section-label">error</span>
      <pre class="tool-output is-error">{{ line }}</pre>
    </div>
  </details>
</template>

<script setup lang="ts">
  import { computed } from "vue";

  import Icon from "../ui/Icon.vue";
  import { isLive } from "../../composables/toolStatus";
  import { useElapsed } from "../../composables/useElapsed";

  const props = defineProps<{
    // the row's word: "start" while it runs, then the server's done/skipped/failed line.
    // A durable row carries the tool status instead (running|pending|done|error).
    status: string;
    text?: string;
    // the done moment's opened block: the summary the compact wrote, and the folded file
    // behind it (the live notice carries both; a durable row reads them off its call).
    summary?: string;
    file?: string;
    // the folded span, for a stored row written before the line rode the carrier.
    folded?: number;
    finalMs?: number;
    live?: boolean;
  }>();

  const isError = computed(
    () => props.status === "failed" || props.status === "skipped" || props.status === "error",
  );
  const iconState = computed(() =>
    isError.value ? "error" : isLive(props.status) ? "" : "done",
  );
  const line = computed(
    () =>
      props.text ||
      (props.folded ? `Done: ${props.folded} messages folded` : "Done"),
  );

  const elapsedLabel = useElapsed(
    // a stored compress row carries no duration: its 0 is "none", not a zero-length meter
    () => (props.finalMs && props.finalMs > 0 ? props.finalMs : undefined),
    () => props.live === true,
  );
</script>
