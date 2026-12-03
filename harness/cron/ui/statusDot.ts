// omega webui: the cron console row's status dot - one word per last fire, plus the
// live fire's quiet mark.
//
// The dot answers "how did the last fire end": green after a clean fire, red after a
// failed one, amber when the job never fired at all (an unknown outcome is not a failure,
// but it is not a success either). The live-fire mark is a separate signal (the row's
// menu offers Stop run while it is set), never folded into the outcome color - except for
// the quiet arm below, which outranks both because a silent fire is the one thing the
// operator cannot see any other way.
//
// The quiet arm: a fire in flight reports progress (the runner's heartbeat); past the
// row's heartbeat_timeout the dot turns ORANGE and the tooltip carries the age. It is
// advisory - no verb, no disable, no block anywhere reads it.

export type CronDotState = "ok" | "error" | "never" | "stale";

/** the quiet window a row falls back to when the wire carries no heartbeat_timeout (a
    cached bundle against a newer server). The server's own default is the truth. */
export const FALLBACK_HEARTBEAT_TIMEOUT_S = 600;

/** cronHeartbeatAgeS is the live fire's silence, in seconds; null when the row carries no
    heartbeat (idle row, or a fire that has not ticked yet) or an unparseable one. */
export function cronHeartbeatAgeS(
  job: { heartbeat?: string },
  now: number = Date.now(),
): number | null {
  if (!job.heartbeat) return null;
  const at = Date.parse(job.heartbeat);
  if (Number.isNaN(at)) return null;
  const age = (now - at) / 1000;
  // a clock that runs behind the server's must not paint a row orange for a fresh tick
  return age < 0 ? 0 : age;
}

/** cronHeartbeatTimeoutS is the row's quiet window in seconds. */
export function cronHeartbeatTimeoutS(job: { heartbeat_timeout?: number }): number {
  const t = Number(job.heartbeat_timeout);
  return Number.isFinite(t) && t > 0 ? t : FALLBACK_HEARTBEAT_TIMEOUT_S;
}

/** cronQuiet reports whether a fire in flight has gone past its quiet window. */
export function cronQuiet(
  job: { running?: boolean; heartbeat?: string; heartbeat_timeout?: number },
  now: number = Date.now(),
): boolean {
  if (!job.running) return false;
  const age = cronHeartbeatAgeS(job, now);
  return age !== null && age > cronHeartbeatTimeoutS(job);
}

export function cronDotOf(
  job: { status?: string; running?: boolean; heartbeat?: string; heartbeat_timeout?: number },
  now: number = Date.now(),
): CronDotState {
  if (cronQuiet(job, now)) return "stale";
  if (job.status === "ok") return "ok";
  if (job.status === "error") return "error";
  return "never";
}

/** cronDotLive reports whether the dot should pulse: a fire in flight, still reporting.
    A quiet fire keeps its orange, unanimated - the pulse would claim progress it is not
    making. */
export function cronDotLive(
  job: { running?: boolean; heartbeat?: string; heartbeat_timeout?: number },
  now: number = Date.now(),
): boolean {
  return job.running === true && !cronQuiet(job, now);
}

/** the row's result-line state: the live fire outranks the last outcome, so a row that
    is firing now reads live on both the dot and the line beside it. A quiet fire reads
    stale - the same one word the dot carries. */
export function cronRowState(
  job: { status?: string; running?: boolean; heartbeat?: string; heartbeat_timeout?: number },
  now: number = Date.now(),
): string {
  if (cronQuiet(job, now)) return "stale";
  return job.running ? "live" : cronDotOf(job, now);
}

/** quietAge renders a silence as an operator reads it: 42s, 7m 05s, 1h 12m. */
export function quietAge(seconds: number): string {
  const total = Math.max(0, Math.floor(seconds));
  const s = total % 60;
  const m = Math.floor(total / 60) % 60;
  const h = Math.floor(total / 3600);
  const pad = (n: number) => String(n).padStart(2, "0");
  if (h > 0) return `${h}h ${pad(m)}m`;
  if (m > 0) return `${m}m ${pad(s)}s`;
  return `${s}s`;
}

/** the dot's hover voice: what the color claims, in words. The quiet arm carries the age
    (the card's tooltip) and names the window it crossed. */
export function cronDotLabel(
  job: {
    status?: string;
    last?: string;
    status_note?: string;
    running?: boolean;
    heartbeat?: string;
    heartbeat_timeout?: number;
  },
  now: number = Date.now(),
): string {
  switch (cronDotOf(job, now)) {
    case "stale": {
      const age = cronHeartbeatAgeS(job, now) ?? 0;
      return `running but quiet for ${quietAge(age)} - no heartbeat past ${quietAge(
        cronHeartbeatTimeoutS(job),
      )}`;
    }
    case "ok":
      return `last fire ok${job.last ? " - " + job.last : ""}`;
    case "error":
      return `last fire failed${job.status_note ? ": " + job.status_note : ""}`;
    default:
      return "never fired";
  }
}
