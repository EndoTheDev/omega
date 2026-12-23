<!--
  omega webui: THE reference pill.
  A pill is pure data (pills.ts RefToken); the icon is the iconset's (icons.ts), never
  an emoji or a library.
-->
<template>
  <BandButton
    class="ref-pill"
    :class="pill.kind"
    :label="pillName"
    :title="title"
    @click="emit('open')"
    @contextmenu="onContextMenu">
    <Icon
      :name="pill.kind === 'skill' ? 'zap' : pill.kind === 'dir' ? 'folder' : pill.kind === 'url' ? 'link' : 'file-generic'"
      :size="12" />
    <span class="ref-pill-name">{{ pillName }}</span>
  </BandButton>
</template>

<script setup lang="ts">
  import Icon from "../ui/Icon.vue";
  import BandButton from "../ui/BandButton.vue";
  import { computed, inject } from "vue";
  import { copyText } from "../../composables/clipboard";
  import { CONTEXT_MENU_KEY } from "../../composables/contextMenu";
  import { isSelectionDrag } from "../../composables/contentMenus";
  import type { RefToken } from "../../composables/pills";

  const props = defineProps<{ pill: RefToken; menuable?: boolean }>();
  const emit = defineEmits<{ (e: "open"): void }>();

  const pillName = computed(() =>
    props.pill.kind === "skill" ? "/" + props.pill.name : props.pill.label,
  );
  const title = computed(() => {
    if (props.pill.kind === "skill") return "open SKILL.md";
    if (props.pill.kind === "dir") return props.pill.name + " - open the folder";
    if (props.pill.kind === "url")
      return props.pill.name + " - sent as text; click for its actions";
    return props.pill.name + " - open in the Files pane";
  });

  // a pill is a reference, so its menu carries the two reference verbs. A host with no
  // menu service (or a chip that owns its own rows - the composer's URL chip) leaves the
  // event alone.
  const contextMenu = inject(CONTEXT_MENU_KEY, null);

  function onContextMenu(e: MouseEvent) {
    if (props.menuable === false || !contextMenu) return;
    if (isSelectionDrag(e)) return;
    const opened = contextMenu.open(
      [
        {
          id: "pill:open",
          label: "Open",
          run: () => {
            if (props.pill.kind === "url") window.open(props.pill.name, "_blank", "noopener");
            else emit("open");
          },
        },
        {
          id: "pill:copy",
          label: "Copy reference",
          run: () => void copyText(props.pill.token),
        },
      ],
      e,
    );
    if (opened) {
      e.preventDefault();
      e.stopPropagation();
    }
  }
</script>

<style scoped>
  /* the kit hover outranks main.css (.ref-pill) on the ink of the accent kinds */
  .ref-pill:hover:not(:disabled):not([aria-disabled="true"]) {
    color: var(--accent);
  }
</style>
