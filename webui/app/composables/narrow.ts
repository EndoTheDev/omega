// omega webui: width-driven layout classes. A zero-width read (unmounted measure noise)
// is never narrow.

import { onBeforeUnmount, onMounted, ref, watch, type Ref } from "vue";

/** narrow below this rendered width */
export const NARROW_MAX_PX = 360;

// the pure width comparison, unit-directly.
export function isNarrowWidth(px: number): boolean {
  return px > 0 && px < NARROW_MAX_PX;
}

/** watch `el`'s rendered width; the ref flips true while it is narrow. */
export function useNarrow(el: Ref<HTMLElement | null>): Ref<boolean> {
  return useElementWidth(el, isNarrowWidth);
}

/** the top band's fold ladder: which of its foldable pieces step down at a rendered width */
export interface BandFold {
  /** the clock seat steps down; the Ctrl+K toggle button and the Ctrl+K chord still open the palette */
  clock: boolean;
  /** the four layout icons fold into the band's one Layout menu - every toggle stays reachable */
  layoutIcons: boolean;
}

/**
 * The band's own thresholds, in the band's rendered PIXELS. Above BAND_CLOCK_FOLD_MAX_PX the
 * cluster carries its full seat; below it the clock steps down and the four layout icons still
 * hold their seats; below BAND_LAYOUT_FOLD_MAX_PX they fold into the Layout menu.
 *
 * Both numbers are the arithmetic of the lane's own measurements, not taste: at 900 px the
 * cluster is 346 (its seat capped at 26vw = 234), the brand ends at 69, and the right block is
 * 120 (four toggles) plus 154 for the caption cells when the Wails window draws them - a
 * desktop band needs 615 px for the seat, 453 px for the folded cluster (102 px), so 620 / 470
 * keep every width where the seat still fits unfolded.
 */
export const BAND_CLOCK_FOLD_MAX_PX = 620;
export const BAND_LAYOUT_FOLD_MAX_PX = 470;

/** the fold ladder as a pure function of the measured width - a zero read (unmounted) is unfurled */
export function bandFold(bandWidth: number): BandFold {
  const w = bandWidth > 0 ? bandWidth : Number.POSITIVE_INFINITY;
  return {
    clock: w < BAND_CLOCK_FOLD_MAX_PX,
    layoutIcons: w < BAND_LAYOUT_FOLD_MAX_PX,
  };
}

/**
 * watch `el`'s rendered width; the ref follows every resize of THAT element (never the
 * window: in a split the band narrows while the window does not).
 */
export function useElementWidth(el: Ref<HTMLElement | null>): Ref<number> {
  return useWidthRef(el, Math.round);
}

/**
 * the band's own rendered width as its BORDER box: the padding is part of the band's
 * geometry, so a fold threshold reads the width its ends actually share.
 */
export function useBandWidth(el: Ref<HTMLElement | null>): Ref<number> {
  return useWidthRef(el, Math.round, true);
}

/** the shared measure: `project` maps a rendered width onto the watched value. */
export function useWidthRef<T>(
  el: Ref<HTMLElement | null>,
  project: (px: number) => T,
  borderBox = false,
): Ref<T> {
  const value = ref(project(0)) as Ref<T>;
  let observer: ResizeObserver | null = null;
  let observed: Element | null = null;

  function entryWidth(e: ResizeObserverEntry): number {
    if (!borderBox) return e.contentRect.width;
    return e.borderBoxSize?.[0]?.inlineSize ?? (e.target as HTMLElement).getBoundingClientRect().width;
  }
  function stop() {
    observer?.disconnect();
    observer = null;
    observed = null;
  }
  function observe(node: HTMLElement | null) {
    if (!node || observed === node) {
      if (node) measure(node);
      return;
    }
    stop();
    if (typeof ResizeObserver === "undefined") return; // ancient host: the value stays at rest
    observed = node;
    observer = new ResizeObserver((entries) => {
      const pending = entries
        .map((e) => [e.target as HTMLElement, Math.round(entryWidth(e))] as const)
        .filter(([, w]) => w > 0);
      if (pending.length === 0) return;
      requestAnimationFrame(() => {
        for (const [node, w] of pending) {
          if (observed === node) value.value = project(w);
        }
      });
    });
    observer.observe(node);
    measure(node);
  }
  function measure(node: HTMLElement) {
    const w = borderBox ? node.getBoundingClientRect().width : node.clientWidth;
    if (w > 0) value.value = project(w);
  }

  onMounted(() => observe(el.value));
  onBeforeUnmount(stop);
  watch(el, (n) => observe(n));
  return value;
}