// omega webui: the Cron console's run records - the pure half of output viewing.
//
// A fire's record is server truth (GET /cron/runs + GET /cron/run); this module owns the
// two wire shapes, the row's voice and the pane's view switch (job list <-> one run), so
// the row -> pane path is testable without a browser.

/** CronRunSummary is one GET /cron/runs row - never the output. */
export interface CronRunSummary {
  id: string;
  started: string;
  finished: string;
  duration_ms: number;
  /** ok | error - the last-status row's own two words. */
  status: string;
  error?: string;
  manual?: boolean;
  truncated?: boolean;
}

/** CronRunDetail is GET /cron/run: one fire with its output tail. */
export interface CronRunDetail extends CronRunSummary {
  job: string;
  output: string;
}

/** the pane's view: the job list, or one fire's record opened over it. */
export type CronView = { kind: "jobs" } | { kind: "run"; job: string; run: CronRunDetail };

/** the back target: the pane's job listing. */
export const JOBS_VIEW: CronView = { kind: "jobs" };

/** openRunView is the row -> pane step: a clicked run row becomes the pane's view. */
export function openRunView(job: string, run: CronRunDetail): CronView {
  return { kind: "run", job, run };
}

/** runsUrl lists one job's recent fires. An agent-owned key carries a "/", so the key
 * rides the QUERY - a path segment would split it. */
export function runsUrl(job: string): string {
  return `/cron/runs?job=${encodeURIComponent(job)}`;
}

/** runUrl reads one fire's record. */
export function runUrl(job: string, id: string): string {
  return `/cron/run?job=${encodeURIComponent(job)}&id=${encodeURIComponent(id)}`;
}

/** runStatusOf reads the record's dot word: anything but a clean fire reads failed (an
 * unknown status is not a success). */
export function runStatusOf(run: CronRunSummary): "ok" | "error" {
  return run.status === "ok" ? "ok" : "error";
}

/** runTimeLabel is the row's stamp, the console's short form (MM/DD hh:mm). */
export function runTimeLabel(stamp: string): string {
  const at = new Date(stamp);
  if (Number.isNaN(at.getTime())) return stamp || "";
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${pad(at.getMonth() + 1)}/${pad(at.getDate())} ${pad(at.getHours())}:${pad(at.getMinutes())}`;
}

/** runDurationLabel renders the fire's wall clock as an operator reads it. */
export function runDurationLabel(ms: number): string {
  const total = Number.isFinite(ms) ? Math.max(0, Math.round(ms)) : 0;
  if (total < 1000) return `${total}ms`;
  if (total < 60_000) return `${Math.round(total / 100) / 10}s`;
  const s = Math.round((total % 60_000) / 1000);
  const m = Math.floor(total / 60_000);
  return s ? `${m}m ${String(s).padStart(2, "0")}s` : `${m}m`;
}

/** runHeadline is the run view's header: the status word, the stamp and the duration,
 * plus the failure's own message when there is one. */
export function runHeadline(run: CronRunDetail): string {
  const bits = [
    runStatusOf(run),
    runTimeLabel(run.started),
    runDurationLabel(run.duration_ms),
    run.manual ? "manual" : "",
  ].filter((bit) => bit !== "");
  const head = bits.join(" - ");
  return run.error ? `${head}: ${run.error}` : head;
}

/** runOutputText is the pane's body: the fire's output, or the honest reason there is
 * none (an empty pane would read as a broken view, never as an empty fire). */
export function runOutputText(run: CronRunDetail): string {
  const output = run.output ?? "";
  if (output.trim() !== "") return output;
  if (runStatusOf(run) === "error") {
    return run.error ? `no output - ${run.error}` : "no output - the fire failed";
  }
  return "no output - the fire produced no final message";
}

/** runTruncatedNote names the cut when the record kept only the output's tail. */
export function runTruncatedNote(run: CronRunDetail): string {
  return run.truncated ? "output truncated - the console keeps the fire's last 8 KiB" : "";
}
