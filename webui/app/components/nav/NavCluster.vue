<template>
  <!--
    the nav cluster - back / forward / command palette.
    VS Code states: the ends DIM via the disabled attribute - a real disabled button,
    never a click-swallowing lookalike.
  -->
  <div
    class="nav-cluster"
    :class="{ 'palette-open': paletteOpen }"
    role="group"
    aria-label="navigation">
    <BandButton
      class="icon-btn nav-btn"
      label="Back"
      title="Back (Alt+Left)"
      icon="nav-back"
      :icon-size="16"
      :disabled="!canBack"
      @click="$emit('back')" />
    <BandButton
      class="icon-btn nav-btn"
      label="Forward"
      title="Forward (Alt+Right)"
      icon="nav-forward"
      :icon-size="16"
      :disabled="!canForward"
      @click="$emit('forward')" />
    <!--
      the affordance's placeholder is a LIVE clock (re-rendered on every minute
      boundary, never a frozen label).
      data-palette-trigger: CommandPalette's outside-click handler exempts it, so
      opening the palette with this click cannot close it again on the way out.
      The clock keeps ticking while hidden: the timer belongs to this component, not to
      the button's visibility, so Esc brings back a current time, never a stale one.
    -->
    <BandButton
      v-if="!paletteOpen"
      v-show="!clockHidden"
      class="nav-palette-input"
      label="Command palette (Ctrl+K)"
      title="Command palette (Ctrl+K)"
      data-palette-trigger
      @click="$emit('open-palette')">
      <span
        class="nav-palette-clock"
        aria-hidden="true">{{ clock }}</span>
    </BandButton>
    <!-- the palette's seat: CommandPalette teleports its input here. -->
    <span
      id="nav-palette-slot"
      class="nav-palette-slot" />
    <BandButton
      class="icon-btn nav-btn"
      label="Command palette"
      title="Command palette (Ctrl+K)"
      icon="palette"
      :icon-size="16"
      data-palette-trigger
      @click="$emit('open-palette')" />
  </div>
</template>

<script setup lang="ts">
  import { onBeforeUnmount, onMounted, ref } from "vue";
  import BandButton from "../ui/BandButton.vue";

  // the dims ride the nav history's canBack/canForward (app.vue passes the computed's
  // values down - cluster stays a dumb four-control strip). `paletteOpen` is the
  // takeover's one bit: the cluster hides its chrome (the arrows + the Ctrl+K toggle)
  // so the seat never moves, and the affordance stands down for the teleported field.
  // `clockHidden` is the band's own fold step: the clock seat steps down while the
  // Ctrl+K toggle and the Ctrl+K chord still open the palette.
  defineProps<{
    canBack: boolean;
    canForward: boolean;
    paletteOpen: boolean;
    clockHidden: boolean;
  }>();

  defineEmits<{
    (e: "back"): void;
    (e: "forward"): void;
    (e: "open-palette"): void;
  }>();

  // the fake input's placeholder. The timer re-arms on the NEXT minute boundary, so the
  // label is never more than a minute stale and the bar re-renders once a minute - not
  // once a second, and never at all once the component is gone.
  function formatClock(d: Date): string {
    const pad = (n: number) => String(n).padStart(2, "0");
    return `${pad(d.getHours())}:${pad(d.getMinutes())}`;
  }

  const clock = ref(formatClock(new Date()));
  let clockTimer: ReturnType<typeof setTimeout> | null = null;

  function armClock(): void {
    const rest = 60_000 - (Date.now() % 60_000);
    clockTimer = setTimeout(() => {
      clock.value = formatClock(new Date());
      armClock();
    }, rest);
  }

  onMounted(armClock);
  onBeforeUnmount(() => {
    if (clockTimer !== null) clearTimeout(clockTimer);
    clockTimer = null;
  });
</script>

<style scoped>
  /* the nav dims disabled controls to 0.35; the kit's disabled state is 0.4 */
  .nav-btn[aria-disabled="true"] {
    opacity: 0.35;
    cursor: default;
  }
</style>
