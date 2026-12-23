<template>
  <div
    class="files-notice"
    role="status">
    <Icon
      name="git"
      class="files-ic" />
    <span class="files-count">{{ label }}</span>
    <span
      class="files-paths"
      :title="pathsTitle">{{ files.join(", ") }}</span>
    <BandButton
      class="files-diff"
      label="view diff"
      :title="canOpen ? 'open the git pane scoped to these paths' : 'this session is not saved'"
      :disabled="!canOpen"
      @click="viewDiff">
      view diff
    </BandButton>
  </div>
</template>

<script setup lang="ts">
  import { computed } from "vue";

  import Icon from "../ui/Icon.vue";
  import BandButton from "../ui/BandButton.vue";
  import { filesChangedLabel } from "../../composables/runfiles";
  import { openGitScope } from "../../composables/gitScope";

  // The row reads the SERVER's write record (the payload/transcript `files` field) - one
  // row after the turn, and no row at all when the record is empty (the caller never
  // mounts this). The button opens the git pane scoped to exactly those paths; the pane
  // is the one diff view, this row never renders a diff itself.
  const props = defineProps<{
    files: string[];
    session?: string | null;
  }>();

  const label = computed(() => filesChangedLabel(props.files.length));
  const pathsTitle = computed(() => props.files.join("\n"));
  const canOpen = computed(() => !!props.session && props.files.length > 0);

  function viewDiff() {
    if (!props.session) return;
    openGitScope(props.session, props.files);
  }
</script>

<style scoped>
  .files-notice {
    display: flex;
    align-items: baseline;
    gap: 8px;
    margin: 2px 0 6px;
    padding: 0 2px;
    color: var(--text-dim);
    font-size: 12px;
    min-width: 0;
  }
  .files-ic {
    flex: none;
    width: 13px;
    height: 13px;
    align-self: center;
    opacity: 0.7;
  }
  .files-count {
    flex: none;
    color: var(--text);
    font-weight: 600;
  }
  .files-paths {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--mono);
    font-size: 11.5px;
    opacity: 0.7;
  }
  .files-diff {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: flex-start;
    padding: 1px 8px;
    border: 1px solid var(--stroke);
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--accent);
    font: inherit;
    font-size: 11.5px;
    cursor: pointer;
  }
  .files-diff:hover:not(:disabled):not([aria-disabled="true"]) {
    background: color-mix(in srgb, var(--accent) 12%, transparent);
    color: var(--accent);
  }
  .files-diff:disabled,
  .files-diff[aria-disabled="true"] {
    color: var(--text-dim);
    cursor: default;
  }
</style>
