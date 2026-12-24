<template>
  <!--
    omega webui: THE messages that fade out. The foundation's Toast owns the region,
    the toast element, the close part, the swipe/Escape dismissal and the leaving
    animation; omega supplies the content (mark, title, meta) and the dwell comes from
    the store that keeps the durable record in the notifications list.
  -->
  <ToastRegion
    class="kit-toast-region"
    :toaster="toaster"
    :side="side"
    :align="align"
    :max-visible="maxVisible"
    :shortcut="null"
    :pause-on-hover="pauseOnHover"
    :pause-on-window-blur="pauseOnWindowBlur">
    <template #default="{ toast: t }">
      <Toast
        :class="['kit-toast-item', itemOf(t).cls]"
        @click="onToastClick($event, t)">
        <template v-if="$slots.default">
          <slot
            :item="itemOf(t)"
            :toast="t" />
        </template>
        <template v-else>
          <ToastTitle />
          <ToastDescription />
        </template>
        <ToastClose
          class="kit-toast-close"
          aria-label="Dismiss">×</ToastClose>
      </Toast>
    </template>
  </ToastRegion>
</template>

<script lang="ts">
  export interface KitToastItem {
    /** stable id; the store's toast key */
    key: string | number;
    title?: string;
    description?: string;
    /** extra classes the surface paints its toast with (tone rails, surface seat) */
    cls?: string;
    /** whatever the surface's slot needs (the record or the pending card) */
    data?: unknown;
    /** a click on the toast body (never the close button) */
    onPick?: () => void;
  }
</script>

<script setup lang="ts">
  import { watch } from "vue";
  import { createToaster, Toast, ToastClose, ToastDescription, ToastRegion, ToastTitle } from "@ui-sdk/vue/toast";

  const props = withDefaults(
    defineProps<{
      items: KitToastItem[];
      side?: "top" | "bottom";
      align?: "start" | "center" | "end";
      maxVisible?: number;
      pauseOnHover?: boolean;
      pauseOnWindowBlur?: boolean;
    }>(),
    {
      side: "bottom",
      align: "end",
      maxVisible: 3,
      pauseOnHover: true,
      pauseOnWindowBlur: true,
    },
  );

  const emit = defineEmits<{
    (e: "dismiss", key: string | number): void;
  }>();

  const toaster = createToaster<KitToastItem>({ duration: Infinity });
  const signatures = new Map<string, string>();
  const closing = new Set<string>();
  let syncing = false;

  function itemOf(t: { data?: unknown }): KitToastItem {
    return (t.data as KitToastItem | undefined) ?? { key: "" };
  }

  function onToastClick(event: MouseEvent, t: { data?: unknown }) {
    const target = event.target as Element | null;
    if (target?.closest?.(".kit-toast-close")) return;
    itemOf(t).onPick?.();
  }

  function signature(item: KitToastItem): string {
    return `${item.title ?? ""}\u0000${item.description ?? ""}\u0000${item.cls ?? ""}`;
  }

  function onDismiss(id: string, reason: string) {
    closing.delete(id);
    signatures.delete(id);
    if (syncing || reason === "imperative") return;
    const item = props.items.find((i) => String(i.key) === id);
    emit("dismiss", item ? item.key : id);
  }

  function sync(items: KitToastItem[]) {
    syncing = true;
    try {
      const live = new Set(items.map((i) => String(i.key)));
      for (const item of items) {
        const id = String(item.key);
        const sig = signature(item);
        if (signatures.get(id) === sig) continue;
        signatures.set(id, sig);
        closing.delete(id);
        toaster(
          {
            id,
            title: item.title,
            description: item.description,
            data: item,
            duration: Infinity,
            dismissible: true,
            onDismiss: (details) => onDismiss(id, details.reason),
          },
        );
      }
      for (const t of toaster.toasts()) {
        if (live.has(t.id) || closing.has(t.id)) continue;
        closing.add(t.id);
        signatures.delete(t.id);
        toaster.dismiss(t.id);
      }
    } finally {
      syncing = false;
    }
  }

  watch(
    () => props.items,
    (items) => sync(items),
    { immediate: true, deep: true },
  );
</script>

<style>
  .kit-toast-region {
    position: fixed;
    right: 12px;
    bottom: 40px;
    z-index: 60;
    -webkit-app-region: no-drag;
    display: flex;
    flex-direction: column;
    gap: 8px;
    list-style: none;
    margin: 0;
    padding: 0;
  }
  .kit-toast-region ol {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .kit-toast-close {
    color: var(--text-dim);
    background: none;
    border: none;
    cursor: pointer;
    font-size: 13px;
    padding: 0 2px;
  }
  .kit-toast-close:hover {
    color: var(--text);
  }
</style>
