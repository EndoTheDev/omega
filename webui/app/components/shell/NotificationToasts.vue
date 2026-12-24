<template>
  <KitToast
    class="notif-toasts"
    :items="rows"
    @dismiss="dismissToast">
    <template #default="{ item }">
      <span
        class="notif-kind"
        :data-kind="item.data.kind">{{ item.glyph }}</span>
      <span class="notif-toast-body">
        <span class="notif-row-title">{{ item.title }}</span>
        <span class="notif-row-meta">{{ item.meta }}</span>
      </span>
    </template>
  </KitToast>
</template>

<script setup lang="ts">
  import { computed, onMounted, onUnmounted } from "vue";
  import KitToast, { type KitToastItem } from "../ui/KitToast.vue";
  import {
    notificationToasts,
    notificationAge,
    dismissToast,
    openToastRecord,
    openToastVerdict,
    startNotificationFeed,
    stopNotificationFeed,
    type NotificationToast,
  } from "./notificationFeed";
  import type { OmegaNotification } from "../../composables/notifications";
  import type { PendingVerdictCard } from "../../composables/omega";

  const emit = defineEmits<{
    // navigation intent: app.vue routes task -> board, cron -> the cron inspector.
    (e: "open", n: OmegaNotification | PendingVerdictCard): void;
  }>();

  async function open(t: NotificationToast) {
    if (t.kind === "verdict") {
      emit("open", openToastVerdict(t));
      return;
    }
    emit("open", await openToastRecord(t));
  }

  function title(t: NotificationToast): string {
    return t.kind === "verdict" ? t.card.title : t.record.title;
  }

  function meta(t: NotificationToast): string {
    return t.kind === "verdict"
      ? "approval requested"
      : `${t.record.verdict} · ${notificationAge(t.record.created_at)}`;
  }

  function glyph(t: NotificationToast): string {
    if (t.kind === "verdict") return "?";
    switch (t.record.kind) {
      case "task": return "▦";
      case "cron": return "⏱";
      case "chat": return "◈";
      default: return "·";
    }
  }

  type NotifToastItem = KitToastItem & {
    meta?: string;
    glyph?: string;
    failed?: boolean;
    approval?: boolean;
    onPick?: () => void;
    data?: { kind: string };
  };

  const rows = computed<NotifToastItem[]>(() =>
    notificationToasts.value.map((t) => {
      const failed = t.kind === 'record' && t.record.verdict === 'failed';
      const approval = t.kind === 'verdict';
      return {
        key: t.key,
        title: title(t),
        description: meta(t),
        meta: meta(t),
        glyph: glyph(t),
        failed,
        approval: t.kind === 'verdict',
        cls: `notif-toast${failed ? " failed" : ""}${approval ? " approval" : ""}`,
        data: { kind: t.kind === "record" ? t.record.kind : "verdict" },
        onPick: () => void open(t),
      };
    }),
  );

  onMounted(() => {
    startNotificationFeed();
  });
  onUnmounted(() => {
    stopNotificationFeed();
  });
</script>

<style>
  .notif-toasts {
    position: fixed;
    right: 12px;
    bottom: 40px;
    z-index: 60;
    /* the header is the window's drag surface and app-region INHERITS: a fixed child
       without this opt-out is a caption rectangle, so a toast click would drag the
       window instead of opening the row */
    -webkit-app-region: no-drag;
  }
  .notif-toasts .notif-toast {
    display: flex;
    align-items: center;
    gap: 8px;
    background: var(--z1-raised, var(--z1));
    border: 1px solid var(--stroke);
    border-left: 3px solid var(--ok, var(--accent));
    border-radius: var(--r-card, 8px);
    box-shadow: 0 8px 24px #00000040;
    padding: 8px 10px;
    width: 280px;
    cursor: pointer;
  }
  .notif-toasts .notif-toast.failed {
    border-left-color: var(--err);
  }
  /*
   * an approval is a QUESTION, not a report - the accent rail (never the error red).
   */
  .notif-toasts .notif-toast.approval {
    border-left-color: var(--accent);
  }
  .notif-toasts .notif-toast-body {
    display: flex;
    flex-direction: column;
    gap: 1px;
    min-width: 0;
    flex: 1;
  }
  .notif-toasts .notif-row-title {
    font-size: 12px;
    color: var(--text);
    overflow-wrap: anywhere;
  }
  .notif-toasts .notif-row-meta {
    display: flex;
    gap: 8px;
    font-size: 10.5px;
    font-family: var(--mono);
    color: var(--text-dim);
    opacity: 0.65;
  }
  .notif-toasts .notif-kind {
    font-family: var(--mono);
    font-size: 12px;
    color: var(--text-dim);
    opacity: 0.7;
    flex: none;
  }
</style>
