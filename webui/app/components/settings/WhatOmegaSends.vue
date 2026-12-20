<template>
  <!-- the settings page "What omega sends": one row per service that receives data from
       this computer, then the rules that keep the rest here. -->
  <div class="settings-sends" :class="{ narrow: narrow }">
    <p class="sends-intro">
      omega sends these out of this computer, and nothing else.
    </p>
    <table class="sends-table">
      <thead>
        <tr>
          <th class="sends-th" scope="col">what leaves</th>
          <th class="sends-th" scope="col">which service gets it</th>
          <th class="sends-th" scope="col">when</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="row in SENDS_ROWS" :key="row.key" class="sends-row" :data-sends="row.key">
          <td class="sends-cell sends-what">
            <span class="sends-cell-label">what leaves</span>{{ row.what }}
          </td>
          <td class="sends-cell sends-service">
            <span class="sends-cell-label">which service gets it</span>{{ row.service }}
          </td>
          <td class="sends-cell sends-when">
            <span class="sends-cell-label">when</span>{{ row.when }}
          </td>
        </tr>
      </tbody>
    </table>
    <h3 class="sends-stays-title">what stays on this computer</h3>
    <ul class="sends-stays">
      <li v-for="line in SENDS_STAYS" :key="line" class="sends-stay">{{ line }}</li>
    </ul>
  </div>
</template>

<script setup lang="ts">
  // The page's own words. Every row's key is a row of whatOmegaSends in
  // cmd/omega/settings.go, where the outbound census covers the code: a new outbound
  // call fails that test until it has a row, and TestThePageListsEveryRow fails until
  // the row is here too.
  interface SendsRow {
    key: string;
    what: string;
    service: string;
    when: string;
  }

  defineProps<{ narrow?: boolean }>();
  const emit = defineEmits<{ (e: "count", count: number): void }>();

  const SENDS_ROWS: SendsRow[] = [
    {
      key: "model",
      what: "your messages, the files it reads, the system prompt, the conversation",
      service: "the model provider you configured: openai, anthropic, ollama or an instance from your list",
      when: "every answer, and the helper calls: titles, summaries, memory curation",
    },
    {
      key: "approval",
      what: "a flagged command, parsed and expanded, with your operator policy; or your request and the pending call; key-shaped values and answer words are masked",
      service: "the decision model of your approval check",
      when: "only in smart approval mode, when a guard flags a command",
    },
    {
      key: "web",
      what: "the search query, or the address of a page the agent fetches",
      service: "the web tools host: ollama.com unless you set another",
      when: "only on a web search or a web fetch",
    },
    {
      key: "browser",
      what: "one request for the page address, to see whether the site lets the pane show it",
      service: "the site you open in the browser pane",
      when: "each time the browser pane opens a page",
    },
    {
      key: "mcp",
      what: "the tool names and arguments the agent calls",
      service: "an MCP server you added over HTTP",
      when: "only when the agent uses that server's tools",
    },
    {
      key: "updates",
      what: "the release list and the download: nothing about you or your chats",
      service: "github.com",
      when: "when omega checks for an update (every 6 hours) or installs one",
    },
    {
      key: "attach",
      what: "one request for the image",
      service: "an image address you paste",
      when: "only when you attach an image by address",
    },
    {
      key: "instances",
      what: "a health request with no chat data; when the window shows a saved remote instance, your chats and tool runs go to it",
      service: "an omega connection you saved, local or remote",
      when: "the connections panel's 30s health read and new-address check; the desktop tray holds one live socket to the instance the window shows",
    },
  ];

  // The rules that keep everything else here. Each is the code's own rule, not a
  // promise: the census test (cmd/omega/settings_test.go) fails when a call site is
  // added that no row above answers for.
  const SENDS_STAYS: string[] = [
    "the approval check masks key-shaped values and its own answer words before it sends, and never sends the agent's reasoning",
    "omega's own health and update-status reads stay on this computer; a file the agent never reads is never sent",
    "your chats, memory, skills, settings and the trust list live in this computer's omega home; they leave only inside a model call",
    "no other service receives anything: a test fails when code adds a call with no row here",
  ];

  emit("count", SENDS_ROWS.length);
</script>

<style scoped>
  .settings-sends {
    padding: 2px 0 4px;
  }
  .sends-intro {
    margin: 0 0 6px;
    padding: 0 2px;
    font-size: var(--row-desc);
    color: var(--text-dim);
  }
  .sends-table {
    width: 100%;
    border-collapse: collapse;
    table-layout: fixed;
  }
  .sends-th {
    padding: 0 8px 3px 2px;
    text-align: left;
    font-size: var(--row-meta);
    font-weight: 400;
    color: var(--text-dim);
    text-transform: uppercase;
    border-bottom: 1px solid var(--stroke);
  }
  .sends-row + .sends-row .sends-cell {
    border-top: 1px solid var(--stroke);
  }
  .sends-cell {
    padding: 4px 8px 4px 2px;
    vertical-align: top;
    font-size: var(--row-desc);
    line-height: 1.3;
    overflow-wrap: anywhere;
  }
  .sends-what {
    width: 46%;
    color: var(--text);
  }
  .sends-service {
    width: 27%;
    color: var(--text);
  }
  .sends-when {
    width: 27%;
    color: var(--text-dim);
  }
  .sends-cell-label {
    display: none;
  }
  .sends-stays-title {
    margin: 10px 0 3px;
    padding: 0 2px;
    font-size: var(--row-meta);
    font-weight: 400;
    color: var(--text-dim);
    text-transform: uppercase;
  }
  .sends-stays {
    list-style: none;
    margin: 0;
    padding: 0 2px;
  }
  .sends-stay {
    position: relative;
    padding: 1px 0 1px 12px;
    font-size: var(--row-desc);
    line-height: 1.3;
    color: var(--text);
    overflow-wrap: anywhere;
  }
  .sends-stay::before {
    content: "-";
    position: absolute;
    left: 0;
    color: var(--text-dim);
  }
  .settings-sends.narrow .sends-table,
  .settings-sends.narrow .sends-table tbody,
  .settings-sends.narrow .sends-row,
  .settings-sends.narrow .sends-cell {
    display: block;
    width: auto;
  }
  .settings-sends.narrow .sends-table thead {
    display: none;
  }
  .settings-sends.narrow .sends-row {
    padding: 6px 0;
    border-top: 1px solid var(--stroke);
  }
  .settings-sends.narrow .sends-cell {
    border-top: none;
    padding: 2px 0;
  }
  .settings-sends.narrow .sends-cell-label {
    display: block;
    font-size: var(--row-meta);
    color: var(--text-dim);
    text-transform: uppercase;
  }
</style>
