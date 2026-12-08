<template>
  <header
    ref="barEl"
    class="menubar"
    :class="{ 'fold-clock': fold.clock, 'fold-icons': fold.layoutIcons }">
    <!-- the two caption strips are the window's drag surface in a Wails window
         (data-caption-region); every control keeps its own clicks -->
    <span
      class="brand"
      data-caption-region>Ωmega</span>
    <NavCluster
      :can-back="canBack"
      :can-forward="canForward"
      :palette-open="paletteOpen"
      :clock-hidden="fold.clock"
      @back="$emit('back')"
      @forward="$emit('forward')"
      @open-palette="$emit('open-palette')" />
    <span
      class="menubar-spacer"
      data-caption-region />
    <template v-if="!fold.layoutIcons">
      <button
        class="icon-btn edge-toggle"
        aria-label="Toggle left sidebar"
        :title="sidebarOpen ? 'Close left sidebar' : 'Open left sidebar'"
        @click="$emit('toggle-sidebar')">
        <Icon
          v-if="sidebarOpen"
          name="panel-left-close"
          :size="16" />
        <Icon
          v-else
          name="panel-left-open"
          :size="16" />
      </button>
      <button
        class="icon-btn edge-toggle"
        aria-label="Toggle bottom panel"
        :title="bottomOpen ? 'Close bottom panel' : 'Open bottom panel'"
        @click="$emit('toggle-bottom')">
        <Icon
          v-if="bottomOpen"
          name="panel-bottom-close"
          :size="16" />
        <Icon
          v-else
          name="panel-bottom-open"
          :size="16" />
      </button>
      <button
        class="icon-btn edge-toggle"
        aria-label="Toggle right sidebar"
        :title="inspectorOpen ? 'Close right sidebar' : 'Open right sidebar'"
        @click="$emit('toggle-inspector')">
        <Icon
          v-if="inspectorOpen"
          name="panel-right-close"
          :size="16" />
        <Icon
          v-else
          name="panel-right-open"
          :size="16" />
      </button>
      <button
        class="icon-btn edge-toggle"
        aria-label="Open settings"
        title="Settings"
        @click="$emit('open-settings')">
        <Icon
          name="settings"
          :size="16" />
      </button>
    </template>
    <!-- the layout icons' fold seat: the same four toggles, one row each, so the band keeps
         one anatomy and no toggle leaves the reach -->
    <button
      v-else
      class="icon-btn edge-toggle band-layout-btn"
      aria-label="Layout"
      title="Layout"
      @click="openLayoutMenu($event)">
      <Icon
        name="settings"
        :size="16" />
    </button>
    <NotificationToasts @open="$emit('open-notification', $event)" />
    <WindowControls
      :desktop="desktop"
      :maximised="maximised"
      @minimise="act('minimise')"
      @toggle-maximise="act('toggle-maximise')"
      @close="act('close')" />
    <ResizeFrame v-if="desktop && !maximised" />
  </header>
</template>

<script setup lang="ts">
  // the toggles drive app.vue's emits; app.vue routes each one on isMobile.
  import { computed, ref } from "vue";
  import Icon from "../ui/Icon.vue";
  import NotificationToasts from "./NotificationToasts.vue";
  import NavCluster from "../nav/NavCluster.vue";
  import WindowControls from "./WindowControls.vue";
  import ResizeFrame from "./ResizeFrame.vue";
  import { useDesktopChrome } from "../../composables/desktopChrome";
  import { bandFold, useBandWidth } from "../../composables/narrow";
  import { openContextMenu, type ContextMenuEntry } from "../../composables/contextMenu";

  // inside the Wails window the header is the title bar: the lane renders and the
  // region publishing arms the native hit test. A browser tab gets neither.
  const { desktop, maximised, act } = useDesktopChrome();

  const props = defineProps<{
    sidebarOpen: boolean;
    bottomOpen: boolean;
    inspectorOpen: boolean;
    canBack: boolean;
    canForward: boolean;
    // the palette's open state rides down to the cluster - the takeover hides the
    // arrows + the Ctrl+K toggle while the field is up (the cluster keeps their layout,
    // so the seat never moves).
    paletteOpen: boolean;
  }>();

  const emit = defineEmits<{
    (e: "toggle-sidebar"): void;
    (e: "toggle-bottom"): void;
    (e: "toggle-inspector"): void;
    (e: "back"): void;
    (e: "forward"): void;
    (e: "open-palette"): void;
    (e: "open-settings"): void;
    (e: "open-notification", n: unknown): void;
  }>();

  // the band folds on its OWN rendered width (narrow.ts bandFold), never on the window's:
  // in a split the band narrows while the window does not.
  const barEl = ref<HTMLElement | null>(null);
  const bandWidth = useBandWidth(barEl);
  const fold = computed(() => bandFold(bandWidth.value));

  // the folded layout icons stay reachable: one row each, the state as the switch it flips.
  function openLayoutMenu(e: MouseEvent): void {
    const rows: ContextMenuEntry[] = [
      {
        id: "band:left",
        label: "Left sidebar",
        icon: props.sidebarOpen ? "panel-left-close" : "panel-left-open",
        checked: props.sidebarOpen,
        run: () => emit("toggle-sidebar"),
      },
      {
        id: "band:bottom",
        label: "Bottom panel",
        icon: props.bottomOpen ? "panel-bottom-close" : "panel-bottom-open",
        checked: props.bottomOpen,
        run: () => emit("toggle-bottom"),
      },
      {
        id: "band:right",
        label: "Right sidebar",
        icon: props.inspectorOpen ? "panel-right-close" : "panel-right-open",
        checked: props.inspectorOpen,
        run: () => emit("toggle-inspector"),
      },
      { id: "band:settings", label: "Settings", icon: "settings", run: () => emit("open-settings") },
    ];
    void openContextMenu(e.clientX, e.clientY, rows);
  }
</script>
