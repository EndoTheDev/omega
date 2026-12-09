// The status bar's token figure has ONE meaning everywhere: the session's
// CUMULATIVE provider-reported usage - the store adds every run's prompt and
// completion to the session row (store.AddSessionTokens), so a live run and
// its reload must render the same number. Every writer paints through here.
// The context meter is a DIFFERENT number: the active branch's latest run
// (meterTokens below), so a retry sibling never swells it.

export interface SessionTokens {
  /** cumulative tokens used by the session: the store row's prompt + completion */
  total: number;
  /** true when `total` carries a run-time ESTIMATE instead of reported usage */
  estimated: boolean;
}

/** a store-reported total: cumulative and exact, and the base the next run counts onto. */
export function durableTokens(total: number): SessionTokens {
  return { total: Math.max(0, total), estimated: false };
}

/** a run's reported usage laid onto the session's durable total: cumulative and exact. */
export function usageTokens(
  base: number,
  promptTokens: number,
  completionTokens: number,
): SessionTokens {
  return { total: base + promptTokens + completionTokens, estimated: false };
}

/**
 * A run that has reported no usage yet: only its visible output can be counted,
 * so the cumulative figure carries an estimate - and says so.
 */
export function estimateTokens(base: number, runOutputChars: number): SessionTokens {
  return { total: base + Math.ceil(Math.max(0, runOutputChars) / 4), estimated: true };
}

/**
 * The context meter's numerator: the ACTIVE branch's latest completed run - that run's
 * provider-reported prompt + completion, never the session's lifetime sum (a retry
 * sibling must not add to it). A path with no stamped run answers with the wire
 * estimate: no report is not a zero context.
 */
export function meterTokens(runTokens: number, wireTokens: number): number {
  if (Number.isFinite(runTokens) && runTokens > 0) return runTokens;
  return Number.isFinite(wireTokens) && wireTokens > 0 ? wireTokens : 0;
}

/**
 * A response's prompt-cache share: cached prompt tokens over the prompt total the
 * same report carried. Null means the provider sent no cache figure - absence is
 * not a measured zero. Anthropic reports cache reads outside input_tokens, so its
 * share can exceed 100%: the provider's own report, never clamped.
 */
export function cacheShare(cachedTokens: number | null, promptTokens: number): number | null {
  if (cachedTokens === null || !Number.isFinite(cachedTokens)) return null;
  if (!Number.isFinite(promptTokens) || promptTokens <= 0) return null;
  const pct = (1000 * Math.max(0, cachedTokens)) / promptTokens;
  return Math.round(pct) / 10;
}

/** the bar's rendering: "8.9%", "0%", "100%" - a null share has no row, so it has no text. */
export function formatCacheShare(share: number): string {
  return `${Number.isInteger(share) ? share : share.toFixed(1)}%`;
}
