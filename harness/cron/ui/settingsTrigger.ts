// omega webui: the Cron settings tab's run face. The instant trigger IS the run route the
// dock tab's menu already rides - one fire, no confirmation - so this module only names
// what the row shows afterwards: the last fire's outcome, live while a fire is in flight.

import { cronKeyOf, runCronJobNow, type CronJobWire } from "./toggle.ts";

/** triggerJob fires one job now. The key is the row's state key, never its bare name: an
    agent-owned wake answers to `<agent>/<name>` on every run route. */
export async function triggerJob(job: CronJobWire): Promise<CronJobWire[]> {
  return runCronJobNow(cronKeyOf(job));
}

/** triggerLine is the row's result line - the outcome of the fire the button ordered. */
export function triggerLine(job: CronJobWire): string {
  if (job.running) return "running";
  switch (job.status) {
    case "ok":
      return job.last ? `ok - ${job.last}` : "ok";
    case "error":
      return job.last ? `error - ${job.last}: ${job.status_note ?? "unknown fault"}` : `error: ${job.status_note ?? "unknown fault"}`;
    default:
      return "no run yet";
  }
}
