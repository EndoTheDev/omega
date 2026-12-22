// omega webui: the Cron panel's waiting count - pure, so the suite pins it without a DOM.
//
// The scheduler names every session it fires `cron:<job>` (harness/cron/runner.go); those
// chats live outside the list Chats. One of them WAITS for the operator while a pending
// verdict card (a question, or an approval/gate call that waits for a click) names it.

/** the scheduler's label prefix on the sessions it fires (harness/cron/runner.go) */
export const CRON_CHAT_LABEL_PREFIX = "cron:";

export function isCronChatLabel(label?: string): boolean {
  return typeof label === "string" && label.startsWith(CRON_CHAT_LABEL_PREFIX);
}

/** the count of cron chats waiting for an operator answer: one per waiting chat, never per card. */
export function waitingCronChats(
  cards: readonly { session_id: string }[],
  sessions: readonly { id: string; label?: string }[],
): number {
  const cronIds = new Set(
    sessions.filter((s) => isCronChatLabel(s.label)).map((s) => s.id),
  );
  const waiting = new Set<string>();
  for (const card of cards) {
    if (cronIds.has(card.session_id)) waiting.add(card.session_id);
  }
  return waiting.size;
}
