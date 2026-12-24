// omega webui: the cron tab row's right-click rows and its empty-space row.
//
// EXISTING VERBS ONLY: Edit cron job opens the job's form pane (the row's pencil),
// Run now is POST /cron/run (one fire the schedule did not order),
// Stop run is POST /cron/stop (cancels the fire in flight - offered only while the row
// carries the live mark), Edit as yaml opens the crons.yaml tab through the config-document
// door (a read-only document still opens, read-only: the door carries that state itself),
// Pause/Resume is POST /cron/toggle (the row's own pill) and Delete is POST /cron/delete,
// opening the tab's existing armed confirm. A job an agent home owns is not in main's
// crons.yaml, so the delete route cannot touch it and the row offers none. A right-click on
// the list's empty space (and the caret of the band's New button) opens the create form.
//
// The glossary names the entry a cron job: the compound stands in every label here.

import type { ContextMenuEntry } from "../../../webui/app/composables/contextMenu.ts";

export interface CronMenuDeps {
  editJob: () => void;
  runNow: () => void;
  stopRun: () => void;
  editYaml: () => void;
  toggle: () => void;
  remove: () => void;
}

export interface CronNewMenuDeps {
  newJob: () => void;
}

export function cronMenuItems(
  job: { name: string; enabled: boolean; agent_owned?: boolean; running?: boolean },
  deps: CronMenuDeps,
): ContextMenuEntry[] {
  const items: ContextMenuEntry[] = [];
  if (job.running) {
    items.push({ id: "cron:stop-run", label: "Stop run", danger: true, run: deps.stopRun });
  } else {
    items.push({ id: "cron:run-now", label: "Run now", run: deps.runNow });
  }
  items.push({ id: "cron:edit", label: "Edit cron job", run: deps.editJob });
  items.push({ id: "cron:edit-yaml", label: "Edit as yaml", run: deps.editYaml });
  items.push({ id: "cron:toggle", label: job.enabled ? "Pause" : "Resume", run: deps.toggle });
  if (!job.agent_owned) {
    items.push({ kind: "separator" });
    items.push({ id: "cron:delete", label: "Delete", danger: true, run: deps.remove });
  }
  return items;
}

export function cronEmptyMenuItems(deps: CronNewMenuDeps): ContextMenuEntry[] {
  return [{ id: "cron:new", label: "New cron job", run: deps.newJob }];
}
