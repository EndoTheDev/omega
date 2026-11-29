// omega webui: the Cron settings tab - the instant trigger's wire path, the result line a
// row carries, and the wiring that keeps the tab on the shared editor and the capsule's
// own crons.yaml door. The host round trip (document -> crons.yaml -> document) is pinned
// in Go: harness/cron/rawdoc_test.go.
import { afterEach, test } from "node:test";
import assert from "node:assert/strict";
import { existsSync, readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import { triggerJob, triggerLine } from "../../harness/cron/ui/settingsTrigger.ts";
import type { CronJobWire } from "../../harness/cron/ui/toggle.ts";
import {
  CRON_CATEGORY,
  buildNav,
  categoryCount,
  cronNavCategory,
  documentFor,
} from "../app/components/settings/settingsNav.ts";

const root = fileURLToPath(new URL("../..", import.meta.url));
const read = (rel: string) => readFileSync(`${root}/${rel}`, "utf8");

const sectionSource = read("harness/cron/ui/CronSettings.vue");
const settingsTab = read("webui/app/components/settings/SettingsTab.vue");

// --- the trigger path --------------------------------------------------------------

const realFetch = globalThis.fetch;
afterEach(() => {
  globalThis.fetch = realFetch;
});

interface Call {
  url: string;
  method: string;
  body: unknown;
}

/** stubFetch answers one JSON body and records what the tab sent. */
function stubFetch(answer: unknown, status = 200): Call[] {
  const calls: Call[] = [];
  globalThis.fetch = (async (input: string | URL, init?: RequestInit) => {
    calls.push({
      url: String(input),
      method: init?.method ?? "GET",
      body: init?.body ? JSON.parse(String(init.body)) : undefined,
    });
    return {
      ok: status >= 200 && status < 300,
      status,
      json: async () => answer,
      text: async () => JSON.stringify(answer),
    } as unknown as Response;
  }) as typeof fetch;
  return calls;
}

function job(over: Partial<CronJobWire> = {}): CronJobWire {
  return {
    name: "digest",
    schedule: "0 8 * * *",
    enabled: true,
    next: "2026-11-30T08:00:00+07:00",
    ...over,
  };
}

test("the instant trigger calls the run route with the job's key", async () => {
  const rows = [job({ running: true })];
  const calls = stubFetch(rows);

  const answer = await triggerJob(job());

  assert.equal(calls.length, 1, "one click is one fire");
  assert.equal(calls[0].url, "/cron/run", "the button rides the existing run endpoint");
  assert.equal(calls[0].method, "POST");
  assert.deepEqual(calls[0].body, { key: "digest" }, "the job id is the request's only field");
  assert.deepEqual(answer, rows, "the run route's fresh job set is what the tab adopts");
});

test("an agent-owned wake triggers under its state key, never its bare name", async () => {
  const calls = stubFetch([]);
  await triggerJob(job({ name: "wake", agent: "scout", agent_owned: true }));
  assert.deepEqual(calls[0].body, { key: "scout/wake" });
});

test("a refused fire throws the host's status, so the tab can show one line", async () => {
  stubFetch("cron run: job is already running", 409);
  await assert.rejects(() => triggerJob(job()), /POST \/cron\/run: 409/);
});

// --- the result line --------------------------------------------------------------

test("the result line names the last fire's outcome", () => {
  assert.equal(triggerLine(job({ running: true })), "running", "a fire in flight says so");
  assert.equal(triggerLine(job()), "no run yet");
  assert.equal(triggerLine(job({ status: "ok", last: "2026-11-29T15:04:00+07:00" })), "ok - 2026-11-29T15:04:00+07:00");
  assert.equal(triggerLine(job({ status: "ok" })), "ok");
  assert.equal(
    triggerLine(job({ status: "error", last: "2026-11-29T15:04:00+07:00", status_note: "provider 500" })),
    "error - 2026-11-29T15:04:00+07:00: provider 500",
  );
  assert.equal(triggerLine(job({ status: "error" })), "error: unknown fault");
});

// --- the section's wiring --------------------------------------------------------

test("each row carries its own instant trigger, wired to the job it belongs to", () => {
  assert.match(sectionSource, /v-for="row in rows"/, "one row per configured job");
  assert.match(
    sectionSource,
    /class="settings-cron-trigger"[\s\S]{0,400}@click="trigger\(row\)"/,
    "the button fires the row it sits on",
  );
  assert.match(sectionSource, /rows\.value = await triggerJob\(job\)/, "one trigger path for every row");
  assert.match(sectionSource, /:aria-label="`instant trigger \$\{row\.name\}`"/, "the button names its job");
});

test("the trigger has no confirmation step - the click IS the decision", () => {
  assert.ok(!/confirm\(/.test(sectionSource), "no confirm dialog on the trigger");
  assert.ok(!/armed/i.test(sectionSource), "no two-step arm on the trigger");
});

test("a row shows the run result line, live while its fire is in flight", () => {
  assert.match(sectionSource, /\{\{ triggerLine\(row\) \}\}/, "the row prints the outcome");
  assert.match(
    sectionSource,
    /:class="`is-\$\{cronRowState\(row\)\}`"/,
    "the state vocabulary is the shared helper the console row reads too",
  );
  assert.match(sectionSource, /pollRunning\(\)/, "the row re-reads while a fire is in flight");
  assert.match(sectionSource, /:disabled="busy !== null \|\| row\.running === true"/, "a second click cannot overlap the fire");
});

test("the tab edits the document through the shared YAML editor, never a textarea of its own", () => {
  assert.match(
    sectionSource,
    /import YamlEditor from "\.\.\/\.\.\/\.\.\/webui\/app\/components\/settings\/YamlEditor\.vue"/,
  );
  assert.match(sectionSource, /<YamlEditor/);
  assert.match(sectionSource, /:writer="writer"/, "the writer is the editor's only door out");
  assert.ok(!/<textarea/.test(sectionSource), "no second text surface");
  assert.ok(!/saveYamlText/.test(sectionSource), "the shared path parse-checks inside the component");
});

test("the save path is the capsule's own document route, and the rows are the live job set", () => {
  assert.match(sectionSource, /fetch\("\/cron\/yaml", \{\s*method: "PUT"/, "the write names the document door");
  assert.match(sectionSource, /fetch\("\/cron\/jobs"/, "the list comes from the scheduler's own rows");
  assert.match(sectionSource, /\$\{doc\.source\} - \$\{doc\.path\}/, "the caption names the resolved file");
  assert.match(sectionSource, /emit\("count", rows\.value\.length\)/, "the nav prints the live job count");
  assert.match(
    sectionSource,
    /const writer = computed\(\(\) => \(writable\.value \? saveDocument : null\)\);/,
    "an unparseable file renders read-only",
  );
});

// --- the pane --------------------------------------------------------------------

test("the settings nav carries the CRON entry as a jump target, not a knob block", () => {
  assert.equal(CRON_CATEGORY, "cron");
  const category = cronNavCategory(3);
  assert.equal(category.id, CRON_CATEGORY);
  assert.equal(category.label, "cron");
  assert.equal(category.flat, true);
  assert.deepEqual(category.knobs, []);
  assert.deepEqual(category.subgroups, []);
  assert.equal(categoryCount(cronNavCategory(3)), 3, "the nav prints the live job count");

  const nav = buildNav([
    {
      key: "provider",
      label: "provider",
      knobs: [{ key: "provider.host", label: "host", type: "text" as const, value: "" }],
    },
  ]);
  const sections = documentFor([cronNavCategory(2), ...nav]);
  assert.ok(!sections.some((section) => section.id === CRON_CATEGORY), "no knob section for cron");
  assert.deepEqual(sections.map((section) => section.id), ["provider"]);
});

test("the settings pane mounts the section and appends its nav entry", () => {
  assert.match(
    settingsTab,
    /import CronSettingsSection from "\.\.\/\.\.\/\.\.\/\.\.\/harness\/cron\/ui\/CronSettings\.vue"/,
  );
  assert.match(
    settingsTab,
    /class="settings-category settings-cron-category"[\s\S]{0,120}data-section="cron"/,
    "the section carries the category + data-section the spy and the clamp read",
  );
  assert.match(settingsTab, /v-if="cronShown"/, "one truth for the section's visibility");
  assert.match(settingsTab, /cronNavCategory\(cronCount\.value\)/, "the nav entry follows the live count");
  assert.match(settingsTab, /<CronSettingsSection[^>]*:narrow="narrow"/, "the pane passes its measurement down");
  assert.match(settingsTab, /@count="cronCount = \$event"/, "the section reports its row count");
});

test("the cron section follows the pane's own filter and spy", () => {
  assert.match(settingsTab, /const cronShown = computed\(/);
  assert.match(settingsTab, /\.\.\.\(cronShown\.value \? \[CRON_CATEGORY\] : \[\]\)/, "the spy walks it");
  // the empty state ANDs every document section's shown flag; assert the flags
  // are PRESENT in the v-if line, never an adjacency - each new capsule inserts
  // its own flag between them and an adjacent-text pin reds by construction
  // (t_af4f6869: !mcpShown landed between modules and cron after the rebase).
  const emptyLine = (settingsTab.match(/v-if="[^"]*totalCount === 0[^"]*"/) || [""])[0];
  for (const flag of ["!modulesShown", "!mcpShown", "!cronShown"]) {
    assert.ok(emptyLine.includes(flag), `the empty state accounts for ${flag} (line: ${emptyLine})`);
  }
  assert.match(
    settingsTab,
    /id === CRON_CATEGORY && !cronShown\.value/,
    "a filtered-away section is not a jump target",
  );
});

// --- where the section lives ------------------------------------------------------

test("the tab is capsule UI: the shell's components dir stays noun-free", () => {
  assert.ok(existsSync(`${root}/harness/cron/ui/CronSettings.vue`), "a capsule's view lives in harness/<name>/ui/");
  assert.ok(
    !existsSync(`${root}/webui/app/components/settings/CronSettings.vue`),
    "no capsule-named view squats in the shell (webui/test/capsule-noun.test.ts)",
  );
});
