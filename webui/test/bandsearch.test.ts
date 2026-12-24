// omega webui: the in-band search across the registry tabs: the FOUR module
// registry tabs - cron, skills, tools, mcp - carry a compact search
// input in the band's band-tool slot (the sessions sidebar's
// seat, promoted into TabBand's shared vocabulary), and
// cron's band carries a refresh tool. A later pass NARROWED that roster:
// the settings filter LEFT
// the band and became the pane-top full-width bar (the VSCode shape,
// pinned below and in band-breaks.test.ts). The node suite has no DOM, so:
// the shared SEAT is pinned on TabBand's source (the geometry laws);
// the per-tab SEATS are structurally pinned: the.band-search
//     wrapper + the shared SearchInput live INSIDE the band's chunk,
//     BEFORE the scrollport;
// the per-tab FILTERS are unit-pinned at the pure-module level
//     (the toggle.ts / toolRows.ts recipe - no SFC compile).
// Run: node --test test/bandsearch.test.ts
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

const root = fileURLToPath(new URL("..", import.meta.url));
const read = (rel: string) => readFileSync(`${root}/${rel}`, "utf8");

// the shared component + the four SFC seats.
const TABS: Array<{ file: string; placeholder: string; scrollClass: string }> = [
  { file: "../harness/cron/ui/CronJobs.vue", placeholder: "Search cron jobs", scrollClass: "cron-body" },
  { file: "../harness/skills/ui/SkillsList.vue", placeholder: "Search skills", scrollClass: "skills-body" },
  { file: "../harness/tools/ui/ToolsList.vue", placeholder: "Search tools", scrollClass: "tools-body" },
  { file: "../harness/mcp/ui/McpServers.vue", placeholder: "Search MCP servers", scrollClass: "mcp-body" },
];

// the shared seat's one definition lives in TabBand's scoped stylesheet
const tabband = read("app/components/ui/TabBand.vue");

// the band chunk of one SFC: from <TabBand to its closed tag
function bandChunk(src: string): string {
  const start = src.indexOf("<TabBand");
  assert.ok(start >= 0, "the band renders");
  const end = src.indexOf("</TabBand>", start);
  assert.ok(end > start, "the band closes");
  return src.slice(start, end);
}

describe("TabBand: the shared compact search seat (card t_529628d5)", () => {
  it("the band-tool vocabulary owns ONE seat definition", () => {
    assert.match(tabband, /\.tab-band-actions :deep\(\.band-search\)/, "the seat lives in TabBand");
    const seat = tabband.match(/\.tab-band-actions :deep\(\.band-search\)\s*\{[^}]*\}/)?.[0] ?? "";
    assert.match(seat, /flex:\s*0\s+1\s+128px/, "the comfortable 128px seat, shrinkable in the band");
    assert.match(seat, /max-width:\s*128px/, "never wider than the seat (the sessions width)");
    assert.match(seat, /min-width:\s*96px/, "the floor");
  });

  it("the band shares one line with the New split button: the actions give ground before it wraps", () => {
    const line = tabband.match(/\.tab-band-actions:has\(\.band-search\)\s*\{[^}]*\}/)?.[0] ?? "";
    assert.match(line, /flex:\s*1\s+1\s+0/, "the actions take the room the title leaves and may shrink");
    assert.match(line, /min-width:\s*min-content/, "the wrap happens at the content's floor, never inside the title");
    assert.match(line, /justify-content:\s*flex-end/, "the buttons stay at the right end");
    const title = tabband.match(/\.tab-band:has\(\.band-search\) \.tab-band-title\s*\{[^}]*\}/)?.[0] ?? "";
    assert.match(title, /flex-shrink:\s*0/, "the title stays whole while the seat gives ground");
  });

  it("the seat's input is compact - the shared 5px vertical padding would grow the band", () => {
    const compact = tabband.match(/[^\n]*\.band-search \.search-input input\)\s*\{[^}]*\}/)?.[0] ?? "";
    assert.match(compact, /padding:\s*2px\s+20px\s+2px\s+6px/, "the 2px vertical rhythm holds the 22px law");
  });

  it("the seat is the INPUT ITSELF in-band - no icon-expander", () => {
    assert.match(tabband, /\.tab-band:has\(\.band-search\)/, "the wrap is seat-gated");
    const wrap = tabband.match(/\.tab-band:has\(\.band-search\)\s*\{[^}]*\}/)?.[0] ?? "";
    assert.match(wrap, /row-gap:\s*4px/, "the stacked rows keep breathing room");
    // the 22px contract is untouched
    assert.match(tabband, /min-height:\s*22px/);
  });

  it("the sidebar consumes the shared seat - no second definition", () => {
    const list = read("../harness/store/ui/AgentChatList.vue");
    const chunk = bandChunk(list);
    assert.match(chunk, /class="band-search"/, "the sessions seat is the same wrapper");
    assert.match(chunk, /<SearchInput/, "the shared search input in the band");
    // the sidebar keeps only its STACK rules; the seat geometry is gone
    assert.doesNotMatch(list, /^\.band-search \{/m, "the old per-tab seat copy is deleted");
  });
});

describe("the Cron line: the search, then the New split button at the right end", () => {
  const cron = read("../harness/cron/ui/CronJobs.vue");
  const chunk = bandChunk(cron);

  it("the band closes with the kit SplitButton - the search and the refresh icon stand left of it", () => {
    const searchAt = chunk.indexOf('class="band-search"');
    const refreshAt = chunk.indexOf('label="refresh cron jobs"');
    const splitAt = chunk.indexOf("<SplitButton");
    assert.ok(searchAt >= 0, "the search seat rides the line");
    assert.ok(refreshAt > searchAt, "the refresh icon stands beside it");
    assert.ok(splitAt > refreshAt, "the New button stands at the right end");
    const tail = chunk.slice(splitAt);
    assert.doesNotMatch(tail, /<BandButton|<button|<input/, "nothing stands right of the New button");
    assert.match(tail, /label="New cron job"/, "the button names what is new");
    assert.match(tail, /menu-label="New cron job options"/, "the caret has its own name");
    assert.match(tail, /text="New"/, "the button reads New");
    assert.match(tail, /@primary="openCronForm\(\)"/, "the left part opens the create form");
    assert.match(tail, /@menu="openNewMenu"/, "the caret opens the menu");
    assert.match(tail, /:menu-open="newMenuOpen"/, "the caret reports the menu's state");
    assert.doesNotMatch(chunk, /label="add cron job"/, "the plus of today is gone");
  });

  it("the caret's one row is the same create door (no second action)", () => {
    assert.match(
      cron,
      /openContextMenu\(x, y, cronEmptyMenuItems\(\{ newJob: \(\) => openCronForm\(\) \}\)\)/,
      "the caret opens the tab's one create row through the kit menu",
    );
  });

  it("the runs arrow leads the row, in the place the Chats arrow stands", () => {
    const rowStart = cron.indexOf('class="cron-head reg-row-head"');
    const mainAt = cron.indexOf('class="reg-row-main"', rowStart);
    const runsAt = cron.indexOf("cron-runs-ctrl", rowStart);
    const pencilAt = cron.indexOf("cron-edit-ctrl", rowStart);
    assert.ok(rowStart >= 0 && mainAt > rowStart, "the row head renders");
    assert.ok(runsAt > rowStart && runsAt < mainAt, "the arrow is the head's first child, before the name");
    assert.match(cron.slice(rowStart, mainAt), /reg-row-lead/, "it rides the shared leading slot");
    const head = cron.match(/\.cron-head\s*\{[^}]*\}/)?.[0] ?? "";
    assert.match(head, /gap:\s*4px/, "the lead gap matches the Chats row's 4px so the arrow and the name line up");
    assert.ok(pencilAt > mainAt, "the edit control stays among the right-hand controls");
  });

  it("the row lifts under the mouse as a Chats row does, from the tokens", () => {
    const row = cron.match(/\.cron-row\s*\{[^}]*\}/)?.[0] ?? "";
    const hover = cron.match(/\.cron-row:hover\s*\{[^}]*\}/)?.[0] ?? "";
    assert.match(row, /border-radius:\s*var\(--r-card\)/, "the same rounded chip as the Chats rows");
    assert.match(row, /padding:\s*var\(--row-pad\)\s+4px/, "the Chats row's side inset, so the leading arrows align");
    assert.match(hover, /background:\s*var\(--z1-raised\)/, "the same raised chip as the Chats rows");
    assert.match(hover, /border-bottom-color:\s*transparent/, "the hairline fades under the raised chip");
  });

  it("below the narrow width the row keeps the registry rhythm (4px) and its side inset", () => {
    const narrow = cron.match(/\.cron-list\.narrow \.cron-row\s*\{[^}]*\}/)?.[0] ?? "";
    assert.match(narrow, /padding:\s*4px\s+4px/, "the narrow row keeps 4px top and bottom beside the 4px inset of the Chats row");
  });
});

describe("the Chats line: the search, then the New split button at the right end", () => {
  const store = read("../harness/store/ui/AgentChatList.vue");
  const chunk = bandChunk(store);

  it("the band closes with the kit SplitButton - the search stands left of it", () => {
    const searchAt = chunk.indexOf('class="band-search"');
    const splitAt = chunk.indexOf("<SplitButton");
    assert.ok(searchAt >= 0, "the search seat rides the line");
    assert.ok(splitAt > searchAt, "the New button stands at the right end");
    const tail = chunk.slice(splitAt);
    assert.doesNotMatch(tail, /<BandButton|<button|<input|<SearchInput|band-search/, "nothing stands right of the New button");
    assert.match(tail, /label="New chat"/, "the button names what is new");
    assert.match(tail, /menu-label="New chat options"/, "the caret has its own name");
    assert.match(tail, /text="New"/, "the button reads New");
    assert.match(tail, /@primary="newChat\(DefaultAgentName\)"/, "the left part starts the main agent's chat");
    assert.match(tail, /@menu="openNewMenu"/, "the caret opens the menu");
    assert.match(tail, /:menu-open="newMenuOpen"/, "the caret reports the menu's state");
    assert.doesNotMatch(store, /class="agentchat-newbar"/, "the New button's own row under the band is gone");
  });

  it("the split button holds its own width at the band's right end", () => {
    const rule = store.match(/\.agentchat-new\s*\{[^}]*\}/)?.[0] ?? "";
    assert.match(rule, /flex:\s*none/, "the button keeps its width beside the shrinking search seat");
  });
});

describe("every module registry tab seats its search in the band", () => {
  for (const t of TABS) {
    it(`${t.file}: the compact seat rides the band, before the scrollport`, () => {
      const src = read(t.file);
      const chunk = bandChunk(src);
      assert.match(chunk, /class="band-search"/, `.band-search inside the band chunk (${t.file})`);
      assert.match(chunk, /<SearchInput/, "the shared SearchInput inside the band chunk");
      assert.match(chunk, /v-model="query"/, "the behavior stays the consumer's");
      assert.match(chunk, new RegExp(`placeholder="${t.placeholder}"`), "the tab's own search voice");
      // the seat is NOT an own row below the band (the move law).
      const closeAt = src.indexOf("</TabBand>");
      const searchClassAt = src.indexOf(`class="${t.scrollClass}"`);
      assert.ok(closeAt < searchClassAt, "the band (with the seat) closes BEFORE the scrollport");
      assert.doesNotMatch(src, /class="settings-filter"/, "no filter row below the band");
    });
  }
});

describe("settings: the filter left the band roster (card t_6bebff18) and the pane has NO band (card t_1cfb080a)", () => {
  const settings = read("app/components/settings/SettingsTab.vue");

  it("there is no band to seat a search in - the pane composes none", () => {
    // supersedes here: the dock tab carries the name, so the pane renders no band.
    assert.doesNotMatch(settings, /<TabBand/, "no band in the settings pane");
    assert.doesNotMatch(settings, /class="band-search"/, "no in-band seat either");
  });

  it("the pane-top bar heads the scrollport directly", () => {
    const barAt = settings.indexOf('class="settings-filterbar"');
    const bodyAt = settings.indexOf('class="settings-body"');
    const navAt = settings.indexOf('class="settings-nav"');
    assert.ok(barAt > 0, "the bar renders");
    assert.ok(barAt < bodyAt, "the bar heads the body, before the scrollport");
    assert.ok(barAt < navAt, "the bar sits above the nav/document split");
  });

  it("the search heads the left column, bound to the same query ref", () => {
    const navAt = settings.indexOf('class="settings-nav"');
    const bodyAt = settings.indexOf('class="settings-body"');
    const searchAt = settings.indexOf('class="settings-nav-search"');
    assert.ok(navAt > 0 && bodyAt > navAt, "the column and the body are both in the pane");
    assert.ok(
      searchAt > navAt && searchAt < bodyAt,
      "the search sits at the top of the left column, before the right side",
    );
    const column = settings.slice(navAt, bodyAt);
    assert.match(column, /<SearchInput/, "the shared component");
    assert.match(column, /v-model="query"/, "same query ref");
    assert.match(column, /placeholder="search settings"/, "the column search voice");
    assert.equal((settings.match(/<SearchInput/g) ?? []).length, 1, "exactly ONE input");
  });
});

// the pure filters (the node suite runs them without compiling SFCs)

import { filterCronJobs } from "../../harness/cron/ui/search.ts";
import { filterSearchableRows } from "../../harness/skills/ui/search.ts";
import { filterToolGroups, matchCount } from "../../harness/tools/ui/search.ts";
import { filterMcpServers } from "../../harness/mcp/ui/search.ts";

describe("cron: the band search filters by name / schedule", () => {
  const jobs = [
    { name: "wake", schedule: "0 5 * * *", enabled: true, next: "" },
    { name: "backup", schedule: "30 3 * * 0", enabled: false, next: "" },
  ];

  it("an empty (or whitespace) query returns the FULL list unchanged", () => {
    assert.equal(filterCronJobs(jobs, "").length, 2);
    assert.equal(filterCronJobs(jobs, "   ").length, 2);
  });

  it("name and schedule both match, case-insensitively", () => {
    assert.deepEqual(filterCronJobs(jobs, "WAKE").map((j) => j.name), ["wake"]);
    assert.deepEqual(filterCronJobs(jobs, "3").map((j) => j.name), ["backup"]);
    assert.deepEqual(filterCronJobs(jobs, "0 5").map((j) => j.name), ["wake"]);
    assert.deepEqual(filterCronJobs(jobs, "zzz"), []);
  });

  it("the ROW ANATOMY law: survivors are the same objects, unfound rows are HIDDEN", () => {
    const out = filterCronJobs(jobs, "wake");
    assert.equal(out[0], jobs[0], "the identical row object, not a re-shape");
    assert.equal(out.length, 1, "the unfound row is hidden, not altered");
  });
});

describe("skills: the band search filters by name / description", () => {
  const rows = [
    { name: "omega-dev", description: "the omega repo", disabled: false },
    { name: "ponytail", description: "lazy solutions only", disabled: true },
  ];

  it("an empty query returns the full list; name AND description match", () => {
    assert.equal(filterSearchableRows(rows, "").length, 2);
    assert.deepEqual(filterSearchableRows(rows, "pony").map((r) => r.name), ["ponytail"]);
    assert.deepEqual(
      filterSearchableRows(rows, "LAZY").map((r) => r.name),
      ["ponytail"],
      "the description is searchable too",
    );
    assert.deepEqual(filterSearchableRows(rows, "zzz"), []);
  });

  it("hide-rows-only: the disabled fold flag survives inside the survivors", () => {
    const out = filterSearchableRows(rows, "omega");
    assert.equal((out[0] as { disabled: boolean }).disabled, false);
    assert.equal(out.length, 1);
  });
});

describe("tools: the band search matches tool name / description across the module groups", () => {
  const groups = [
    {
      name: "files",
      description: "read, search and edit files in the workspace",
      count: 1,
      off: false,
      tools: [{ name: "files.read", description: "read a file", offered: true }],
    },
    {
      name: "terminal",
      description: "run and manage shell commands",
      count: 1,
      off: false,
      tools: [{ name: "shell.run", description: "run the command", offered: true }],
    },
  ];

  it("an empty query returns the full list; name / description match", () => {
    assert.equal(filterToolGroups(groups, "").length, 2);
    assert.deepEqual(filterToolGroups(groups, "SHELL").map((g) => g.name), ["terminal"]);
    assert.deepEqual(filterToolGroups(groups, "RUN THE").map((g) => g.name), ["terminal"]);
    assert.deepEqual(filterToolGroups(groups, "zzz"), []);
  });

  it("a group with no matching tool hides, and the survivors carry only the matches", () => {
    const out = filterToolGroups(groups, "files.read");
    assert.deepEqual(out.map((g) => g.name), ["files"]);
    assert.deepEqual(out[0]?.tools.map((t) => t.name), ["files.read"]);
    assert.equal(out[0]?.count, 1, "the header count stays the module's own");
    assert.equal(matchCount(out), 1, "the search's match count");
  });
});

describe("mcp: the band search filters name / transport, tools included", () => {
  const servers = [
    { name: "files", transport: "stdio", tools: ["mcp__files__read"] },
    { name: "browser", transport: "http", tools: [] },
  ];

  it("an empty query returns the full list", () => {
    assert.equal(filterMcpServers(servers, "").length, 2);
    assert.equal(filterMcpServers(servers, "  ").length, 2);
  });

  it("server name / transport match", () => {
    assert.deepEqual(filterMcpServers(servers, "browser").map((s) => s.name), ["browser"]);
    assert.deepEqual(filterMcpServers(servers, "STDIO").map((s) => s.name), ["files"]);
    assert.deepEqual(filterMcpServers(servers, "zzz"), []);
  });

  it("a TOOL name shown in the expansion keeps its server row visible", () => {
    assert.deepEqual(filterMcpServers(servers, "read").map((s) => s.name), ["files"]);
    assert.deepEqual(filterMcpServers(servers, "fetch"), []);
  });

  it("hide-rows-only: survivors are the same wire objects", () => {
    const out = filterMcpServers(servers, "browser");
    assert.equal(out[0], servers[1]);
  });
});