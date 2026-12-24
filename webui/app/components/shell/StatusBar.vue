<template>
  <!-- The status bar, TWO zones. A right-click anywhere on the bar opens the stat menu
       (statusStats.ts): every stat with its check state, one click to hide or show it. -->
  <footer
    class="statusbar"
    @contextmenu="onStatMenu">
    <div class="zone left">
      <!--
        the connection control: the health dot and the connected instance's name.
        One click opens the panel - the connection list above the health facts.
        The dot is the state (ok / down, plus offline for a stale cached list);
        the name is the label, and it sheds on narrow while the dot never does.
      -->
      <BandButton
        class="seg seg-btn health"
        :label="`Connection: ${instanceName}`"
        :title="`${instanceName} - click for connections and server health`"
        aria-haspopup="dialog"
        :aria-expanded="healthOpen"
        @click="toggleHealth">
        <span
          class="dot"
          :class="[healthy ? 'ok' : 'down', { offline }]"
          aria-hidden="true" />
        <span class="hide-sm">{{ instanceName }}</span>
      </BandButton>
      <WorkspaceSelect
        :workspace="workdir"
        variant="bar"
        @update:workspace="$emit('update:workdir', $event)" />
    </div>

    <div class="zone right">
      <!--
        the OPEN SESSION's pending calls: the count is the focused chat's own
        transcript, never a machine-wide number.
      -->
      <template v-if="shows('pending')">
      <BandButton
        v-if="pending > 0"
        class="seg seg-btn pending hide-sm"
        :label="`${pending} pending tool calls, focus the session pane`"
        :title="`${pending} pending tool calls in the open session - click to focus the pane`"
        @click="$emit('focus-pending')">
        {{ pending }} pending
      </BandButton>
      </template>
      <!-- every metric zone: the kit glyph carries the meaning, and the label word rides
           the zone as ITS OWN hover title AND accessible name. The source order below IS
           the bar's order, left to right, and the version closes it. -->
      <!--
        the context piece: the total current context over the model's window, one figure
        and its fill. The first number is the active branch's latest completed run
        (provider-reported, so the fixed opening is in it); before the first reply it is
        the wire estimate, marked with "~". The window follows, then the flat fill and the
        percent - the fill and the percent both read that one first number.
        Spent left the bar: it rides this piece's hover and accessible name, with the
        chat's call count, so hiding the piece hides the spent figure with it.
      -->
      <template v-if="shows('context')">
      <span
        v-if="meterPercent != null"
        class="seg hide-sm ctx-meter"
        :title="contextTitle"
        :aria-label="contextTitle">
        <Icon name="context" />
        <span class="ctx-used">{{ usedText }}</span>
        <span class="ctx-window">/ {{ formatCtx }} -</span>
        <span
          class="meter-track"
          aria-hidden="true">
          <span
            class="meter-fill"
            :style="{ width: meterPercent + '%' }" />
        </span>
        <span class="meter-pct">{{ meterPercent }}%</span>
      </span>
      </template>

      <template v-if="shows('cache')">
      <!-- the provider's own figure, and NO row when it reported none: a slot reading
           "not reported" is noise on the bar -->
      <span
        v-if="cachePercent != null"
        class="seg hide-sm"
        :title="METRIC_LABEL.cache"
        :aria-label="METRIC_LABEL.cache">
        <Icon name="cache" />
        <span>{{ formatCacheShare(cachePercent) }}</span>
      </span>
      </template>
      <template v-if="shows('speed')">
      <span
        v-if="tokensPerSecond"
        class="seg hide-sm"
        :title="METRIC_LABEL.speed"
        :aria-label="METRIC_LABEL.speed">
        <Icon name="speed" />
        <span>{{ tokensPerSecond }}</span>
      </span>
      </template>
      <template v-if="shows('messages')">
      <span class="seg hide-sm">
        <span
          v-if="streaming"
          class="streaming-seg"
          >streaming</span
        >
        <span v-else>{{ messageCount }} messages</span>
      </span>
      </template>
      <template v-if="shows('throughput')">
      <span
        v-if="streaming && liveDeltasPerSecond"
        class="seg hide-sm"
        :title="METRIC_LABEL.liveRate"
        :aria-label="METRIC_LABEL.liveRate">
        <Icon name="throughput" />
        <span>{{ liveDeltasPerSecond }}</span>
      </span>
      <span
        v-else-if="lastChunksPerSecond"
        class="seg hide-sm"
        :title="METRIC_LABEL.throughput"
        :aria-label="METRIC_LABEL.throughput">
        <Icon name="throughput" />
        <span>{{ lastChunksPerSecond }}</span>
      </span>
      </template>
      <UpdateChip />

      <!--
        the version LAST: the rightmost thing on the bar, and its hover names the
        focused session's hash. The cap rides the inner span, never this.seg: a display
        declaration here would out-rule .hide-sm and put the build back on the narrow bar
        (the seg itself stays flex + hide-sm).
      -->
      <template v-if="shows('version')">
      <!--
        the BUNDLE beside the server's version: this page's own build stamp, which /health
        can never speak for (it describes the server, not the tab). When the server serves a
        different bundle the segment reads `stale <sha>` - the mismatch at a glance.
      -->
      <span
        v-if="bundle.page"
        class="seg hide-sm build-seg"
        :class="{ stale: bundle.stale }"
        :title="bundleTitle(bundle)"
        :aria-label="`Bundle build: ${bundleText(bundle)}`">
        <span class="build-text">{{ bundleText(bundle) }}</span>
      </span>
      <span
        v-if="version"
        class="seg hide-sm"
        :title="versionTitle">
        <span class="build-text">{{ shortVersion(version) }}</span>
      </span>
      </template>

      <KitPopover
        :open="healthOpen"
        anchor=".statusbar .seg.seg-btn.health"
        side="top"
        align="start"
        :side-offset="8"
        :collision-padding="8"
        content-class="health-pop"
        aria-label="server health detail"
        @update:open="healthOpen = $event">
        <!--
          the connection list: who this page is talking to, and the saved rows one
          click away. The list is settings' write surface - this panel only reads
          it and switches, so there is no add form and no remove button here.
        -->
        <div class="hp-conn">
          <span class="hp-head">connections</span>
          <div
            class="hp-crow hp-cur"
            role="group"
            aria-current="true"
            :title="connectionTitle(instanceName, currentOrigin)"
            :aria-label="connectionLabel(instanceName, currentOrigin)">
            <span
              v-if="stateOf(currentOrigin)"
              class="dot hp-dot"
              :class="dotClass(currentOrigin)"
              aria-hidden="true" />
            <span class="hp-cname">{{ instanceName }}</span>
            <span class="hp-curl">{{ currentOrigin || "this page" }}</span>
            <span
              v-if="onHome"
              class="hp-default">
              default
            </span>
            <span
              v-if="currentUnverified"
              class="hp-unverified"
              :title="UNVERIFIED_TITLE">
              unverified
            </span>
          </div>
          <BandButton
            v-if="homeRow"
            class="hp-crow hp-switch"
            :label="connectionLabel(`Switch to ${homeRow.name}`, homeRow.url)"
            :title="connectionTitle(homeRow.name, homeRow.url)"
            @click="switchTo(homeRow)">
            <span
              v-if="stateOf(homeRow.url)"
              class="dot hp-dot"
              :class="dotClass(homeRow.url)"
              aria-hidden="true" />
            <span class="hp-cname">{{ homeRow.name }}</span>
            <span class="hp-curl">{{ homeRow.url }}</span>
            <span class="hp-default">default</span>
          </BandButton>
          <BandButton
            v-for="row in savedRows"
            :key="row.url"
            class="hp-crow hp-switch"
            :label="connectionLabel(`Switch to ${row.name}`, row.url)"
            :title="connectionTitle(row.name, row.url)"
            @click="switchTo(row)">
            <span
              v-if="stateOf(row.url)"
              class="dot hp-dot"
              :class="dotClass(row.url)"
              aria-hidden="true" />
            <span class="hp-cname">{{ row.name }}</span>
            <span class="hp-curl">{{ row.url }}</span>
            <span
              v-if="row.unverified"
              class="hp-unverified"
              :title="UNVERIFIED_TITLE">
              unverified
            </span>
            <span
              v-if="row.url === lastUsed"
              class="hp-used">last used</span>
          </BandButton>
          <p
            v-if="switchNote"
            class="hp-note"
            role="status">
            {{ switchNote }}
          </p>
          <p
            v-if="statusNote"
            class="hp-note"
            role="status">
            {{ statusNote }}
          </p>
          <p
            v-if="desktopOffHome"
            class="hp-note">
            states not checked here (this page cannot see the home's network)
          </p>
          <p
            v-if="offline"
            class="hp-note"
            role="status">
            offline - showing the cached list
          </p>
          <p
            v-else-if="listPending"
            class="hp-note hp-pending"
            role="status">
            checking saved connections
          </p>
          <p
            v-else-if="!rows.length"
            class="hp-note">
            no saved connections yet
          </p>
        </div>
        <div class="hp-row">
          <span class="hp-key">server</span>
          <span
            class="hp-val"
            :class="{ down: !healthy }">
            {{ healthy ? "reachable" : "not reachable" }}
          </span>
        </div>
        <div class="hp-row">
          <span class="hp-key">provider</span>
          <span
            v-if="providerSourced"
            class="hp-val"
            :class="{ down: !providerReachable }"
            :title="providerDetail">
            {{ providerReachable ? "reachable" : "not reachable" }}
            <span class="hp-age">{{ ageOf(providerCheckedAt) }}</span>
          </span>
          <span v-else class="hp-val muted">{{ NOT_REPORTED }}</span>
        </div>
        <div class="hp-row">
          <span class="hp-key">database</span>
          <span
            v-if="databaseSourced"
            class="hp-val"
            :class="{ down: !databaseHealthy }"
            :title="databaseDetail">
            {{ databaseHealthy ? "healthy" : "unhealthy" }}
          </span>
          <span v-else class="hp-val muted">{{ NOT_REPORTED }}</span>
        </div>
        <div class="hp-row">
          <span class="hp-key">uptime</span>
          <span class="hp-val">{{ formatUp }}</span>
        </div>
        <div class="hp-row">
          <span class="hp-key">last error</span>
          <span
            v-if="lastErrorSourced"
            class="hp-val"
            :class="{ down: !!lastErrorMessage }"
            :title="lastErrorMessage">
            {{ lastErrorMessage || "none" }}
            <span v-if="lastErrorMessage" class="hp-age">{{ ageOf(lastErrorAt) }}</span>
          </span>
          <span v-else class="hp-val muted">{{ NOT_REPORTED }}</span>
        </div>
        <p v-if="unsourcedCount" class="hp-note">
          {{ unsourcedCount === 1 ? "one fact has" : `${unsourcedCount} facts have` }}
          no source in this server's /health - an older build, or the
          probe has not landed yet.
        </p>
        <div class="hp-foot">
          <span>{{ version || "build unknown" }}</span>
          <span>socket {{ socket }}</span>
        </div>
      </KitPopover>
    </div>
  </footer>
</template>

<script setup lang="ts">
  import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
  import {
    formatDurationMs,
    shortVersion,
  } from "../../composables/omega";
  import { openContextMenu } from "../../composables/contextMenu";
  import KitPopover from "../ui/KitPopover.vue";
  import { formatCacheShare, meterTokens } from "../../composables/tokenstat";
  import { BUNDLE_BUILD } from "../../composables/buildstamp.generated.ts";
  import {
    bundleIdentity,
    bundleText,
    bundleTitle,
    type BundleIdentity,
  } from "../../composables/buildstamp.ts";
  import { contextPercent, contextUsed, formatTokenCount, statMenuItems, statVisible } from "./statusStats";
  import {
    INSTANCE_CHANGED_EVENT,
    instanceAddressKey,
    lastUsedInstance,
    loadInstances,
    navigateToInstance,
    onInstancesReply,
    readInstanceCache,
    switchInstancesInApp,
    type SavedInstance,
  } from "../../composables/instances.ts";
  import {
    instanceReasons,
    startInstanceStatusPoll,
    stateFor,
    stateView,
    type InstanceState,
  } from "../../composables/instancesStatus.ts";
  import { RUNTIME_CONFIG_READY, whenShellDecided } from "../../composables/desktopChrome.ts";
  import WorkspaceSelect from "../chat/WorkspaceSelect.vue";
  import UpdateChip from "./UpdateChip.vue";
  import Icon from "../ui/Icon.vue";
  import BandButton from "../ui/BandButton.vue";

  const props = defineProps<{
    healthy: boolean;
    streaming: boolean;
    messageCount: number;
    // the chat's SPENT figure: every provider call of the session, retries included.
    // It no longer paints on the bar - the context piece's hover names it.
    tokens: number;
    // true while `tokens` carries a run-time estimate instead of reported usage
    tokensEstimated?: boolean;
    // the context piece's numbers: the active branch's latest completed run
    // (provider-reported) and the wire estimate it falls back to before the first reply
    runTokens?: number;
    contextTokens?: number;
    // the provider calls whose reports the active path holds - the hover's call count
    calls?: number;
    // the latest response's prompt-cache share (percent); null = not reported
    cachePercent?: number | null;
    contextSize: number;
    tokensPerSecond: number;
    liveDeltasPerSecond: number;
    lastChunksPerSecond: number;
    version: string;
    /** the focused session's id, for the version's hover text only - never painted */
    sessionId?: string | null;
    /** the bundle the server says it serves (/health.bundle); absent on an older build */
    servedBundle?: string;
    upSeconds: number;
    // the workdir segment's value: the focused chat's EFFECTIVE workdir (the
    // never-blank law, composables/defaultWorkspace.ts); with no chat in focus it is the
    // default workspace, and picking there sets that default.
    workdir: string;
    pending: number;
    socket: string;
    /** the page's own origin: the saved row it matches is the current connection */
    currentOrigin: string;
    /** the persisted hidden stat ids (the layout record's set); absent = every stat shows */
    hiddenStats?: readonly string[];
    providerReachable?: boolean | null;
    providerCheckedAt?: number;
    providerDetail?: string;
    databaseHealthy?: boolean | null;
    databaseDetail?: string;
    lastErrorMessage?: string | null;
    lastErrorAt?: number;
  }>();

  const emits = defineEmits<{
    (e: "update:workdir", value: string): void;
    (e: "focus-pending"): void;
    /** the stat menu's one write: the host persists the hidden set in the layout record */
    (e: "toggle-stat", id: string, hidden: boolean): void;
  }>();

  const NOT_REPORTED = "not reported";

  // the metric labels: the glyph replaced the word on the bar, so each word lives on as
  // its zone's hover title AND accessible name. One record, so the two can never drift.
  // The context piece is not here: its hover carries the two ruled lines (context and
  // spent), so it reads a computed, never a fixed word.
  const METRIC_LABEL = {
    cache: "prompt cache hit share of the latest response",
    liveRate: "canvas delta repaints per second (live)",
    throughput: "chunks per second, last run",
    speed: "generation speed, last run",
  } as const;

  const shows = (id: string) => statVisible(props.hiddenStats ?? [], id);

  // the bundle this page RUNS, beside the version the server REPORTS. The stamp is
  // compiled in at build time, so it survives a cached server answer - which is the whole
  // point: /health describes the server, never the tab.
  const bundle = computed<BundleIdentity>(() =>
    bundleIdentity(BUNDLE_BUILD, props.servedBundle ?? ""),
  );

  // the bar's whole inventory in one menu; a right-click is always the same door. The
  // Reset row rides the SAME toggle writer - one emit per hidden id, so the host's single
  // setStatHidden persists the cleared set exactly as a manual un-toggle would.
  function onStatMenu(e: MouseEvent) {
    e.preventDefault();
    void openContextMenu(
      e.clientX,
      e.clientY,
      statMenuItems(props.hiddenStats ?? [], (id, hidden) => {
        emits("toggle-stat", id, hidden);
      }),
    );
  }

  const providerSourced = computed(() => typeof props.providerReachable === "boolean");
  const databaseSourced = computed(() => typeof props.databaseHealthy === "boolean");
  const lastErrorSourced = computed(() => typeof props.lastErrorMessage === "string");
  const unsourcedCount = computed(() => {
    let n = 0;
    if (!providerSourced.value) n++;
    if (!databaseSourced.value) n++;
    if (!lastErrorSourced.value) n++;
    return n;
  });

  function ageOf(unix?: number): string {
    if (!unix) return "";
    const ms = Date.now() - unix * 1000;
    return ms > 0 ? `${formatDurationMs(ms)} ago` : "";
  }

  // the version's hover: the full server build, plus the focused session's hash when
  // there is one - a draft tab has no session yet, so it adds no line.
  const versionTitle = computed(() => {
    const build = `server build - ${props.version}`;
    return props.sessionId ? `${build}\nsession ${props.sessionId}` : build;
  });

  const formatCtx = computed(() => {
    const n = props.contextSize;
    if (n >= 1_000_000) {
      const m = n / 1_000_000;
      return `${Number.isInteger(m) ? m : m.toFixed(1)}M`;
    }
    if (n >= 1_000) return `${Math.round(n / 1000)}k`;
    return String(n);
  });

  // the context piece's ONE number: the fill width and the printed percentage both read
  // it, so they can never disagree; a window the provider never reported has no piece
  // (null). The numerator is the active branch's LATEST RUN - never the session lifetime
  // sum, which a retry sibling would swell. While a run streams the piece HOLDS the
  // previous run's number until the run-end refresh (chat.ts) lands the new one - a
  // mid-run freeze is the accepted shape, not a bug.
  const meterPercent = computed(() =>
    contextPercent(meterTokens(props.runTokens ?? 0, props.contextTokens ?? 0), props.contextSize),
  );

  // the piece's first number: the reported run when one answered, else the estimate -
  // marked with "~" so an estimate is never read as a measurement.
  const contextNumber = computed(() =>
    contextUsed(props.runTokens ?? 0, props.contextTokens ?? 0),
  );
  const usedText = computed(
    () => `${contextNumber.value.estimated ? "~" : ""}${formatTokenCount(contextNumber.value.tokens)}`,
  );

  // the piece's hover AND accessible name, one string: the context line, then the spent
  // line. Spent is the session's cumulative figure (every call, retries included), and
  // its call count is the provider calls the active path's reports hold - a path with no
  // stamped report (runs that predate the stamp) keeps the figure and drops the count
  // rather than claim "0 calls".
  const contextTitle = computed(() => {
    const pct = meterPercent.value ?? 0;
    const contextLine = `context: ${usedText.value} of ${formatCtx.value} (${pct}%)`;
    const spent = `${props.tokensEstimated ? "~" : ""}${formatTokenCount(props.tokens)}`;
    const calls = props.calls ?? 0;
    const spentLine =
      calls > 0
        ? `spent in this chat: ${spent} tokens over ${calls} ${calls === 1 ? "call" : "calls"}`
        : `spent in this chat: ${spent} tokens`;
    return `${contextLine}\n${spentLine}`;
  });

  const formatUp = computed(() => {
    const total = Math.floor(props.upSeconds);
    if (total < 1) return "0s";
    return formatDurationMs(total * 1000);
  });

  // the connection control: the bar's dot and name ARE the switcher now. The
  // cache paints at setup (so the label is never blank) and the source the shell verdict
  // names replaces it on mount; an unreachable source keeps the cached rows and the panel
  // says the list is stale. The verdict is decided ONCE (desktopChrome.ts): armed = the
  // APP's list, absent = the serving server's. An armed page never falls back to the
  // serving server's rows, whatever the app's answer was.
  const cachedInstances = readInstanceCache();
  const rows = ref<SavedInstance[]>(cachedInstances.list);
  const lastUsed = ref(cachedInstances.lastUsed);
  const offline = ref(false);
  // true until the first read settles: the verdict bound parks the read in a browser tab,
  // and the panel must not call an unread list empty
  const listPending = ref(true);
  // true while the app (the shell) owns the list: the switch asks the host and a failed
  // read keeps the cache. `decided` says the first read carried a verdict, so nothing is
  // claimed before it.
  const armed = ref(false);
  const decided = ref(false);
  // the last switch's refusal, from the app's answer - cleared by the next clean answer
  const switchNote = ref("");
  // the desktop's own home origin, from the app's answer. Home is derived state, never a
  // stored row: the app resolves it from the launch, and a browser tab has none - there
  // the page's own origin is the home.
  const homeOrigin = ref("");

  const homeName = computed(
    () => rows.value.find((row) => row.url === homeOrigin.value)?.name ?? "Home",
  );
  const onHome = computed(() => !!homeOrigin.value && props.currentOrigin === homeOrigin.value);
  const instanceName = computed(() => {
    if (onHome.value) return homeName.value;
    return rows.value.find((row) => row.url === props.currentOrigin)?.name ?? "This instance";
  });
  // the current connection has its own marked row; the rest are the switches. A stored row
  // naming the home address is the home row - one place never renders twice.
  const savedRows = computed(() =>
    rows.value.filter(
      (row) => row.url !== props.currentOrigin && !(homeOrigin.value && row.url === homeOrigin.value),
    ),
  );
  // the way back, first among the switches: the app's home when the page is not on it.
  const homeRow = computed<SavedInstance | null>(() =>
    homeOrigin.value && props.currentOrigin !== homeOrigin.value
      ? { name: homeName.value, url: homeOrigin.value }
      : null,
  );
  // the marker is one field on the row (the row type both surfaces read), never a colour.
  const UNVERIFIED_TITLE = "added anyway - nothing answered at this address when it was added";
  const currentUnverified = computed(
    () => rows.value.find((row) => row.url === props.currentOrigin)?.unverified === true,
  );

  // the panel's dots: ONE batch read of every listed address, started when the panel
  // opens and stopped when it closes - a closed panel probes nothing. The list and its
  // flags are the input; the serve answers one row per address.
  const statusStates = ref<Map<string, InstanceState>>(new Map());
  const statusReasons = ref<Map<string, string>>(new Map());
  const statusNote = ref("");
  const statusPoll = startInstanceStatusPoll({
    onReply: (reply, states) => {
      statusStates.value = states;
      statusReasons.value = instanceReasons(reply);
      statusNote.value = reply.note;
    },
  });
  const stateOf = (url: string): InstanceState | "" => stateFor(statusStates.value, url);
  // the batch's rows: the list plus this page's own connection, which may not be a saved
  // row at all (a desktop window's list is the app's) - the bar's row still gets a dot.
  const statusRows = computed<SavedInstance[]>(() => {
    const known = new Set(rows.value.map((row) => row.url));
    const extra: SavedInstance[] = [];
    if (homeOrigin.value && !known.has(homeOrigin.value)) {
      extra.push({ name: homeName.value, url: homeOrigin.value });
      known.add(homeOrigin.value);
    }
    const origin = props.currentOrigin;
    if (origin && !known.has(origin)) {
      extra.push({ name: instanceName.value, url: origin });
    }
    return extra.length ? [...rows.value, ...extra] : rows.value;
  });
  function stateWord(url: string): string {
    const state = stateOf(url);
    return state ? stateView(state).word : "";
  }
  function dotClass(url: string): string {
    const state = stateOf(url);
    return state ? stateView(state).cls : "";
  }
  // the reason rides the tooltip; a row with no answer yet carries the plain address
  function connectionTitle(name: string, url: string): string {
    if (!url) return name;
    const state = stateOf(url);
    if (!state) return `${name} - ${url}`;
    const reason = statusReasons.value.get(instanceAddressKey(url)) ?? "";
    return `${name} - ${url}\n${stateView(state).word}${reason ? `: ${reason}` : ""}`;
  }
  // the row's accessible name carries the state word - the dot itself is aria-hidden, so
  // the colour is never the only carrier
  function connectionLabel(name: string, url: string): string {
    const word = url ? stateWord(url) : "";
    return word ? `${name} - ${word}` : name;
  }
  // A page that is not home inside a desktop window cannot see the home's network: the
  // batch would probe the SERVING server's loopback and paint a false health claim about
  // the shell's machine. Dots stay exactly as they are at home and in a browser tab.
  const desktopOffHome = computed(() => armed.value && !onHome.value);
  const honestStates = computed(() => decided.value && !desktopOffHome.value);
  function repaintStates(): void {
    if (statusPoll.running) void statusPoll.refresh(statusRows.value);
  }

  async function refreshInstances(): Promise<void> {
    const loaded = await loadInstances();
    armed.value = loaded.shell === "armed";
    decided.value = true;
    rows.value = loaded.list;
    offline.value = loaded.offline;
    listPending.value = false;
    homeOrigin.value = loaded.home ?? "";
    lastUsed.value = lastUsedInstance();
    repaintStates();
  }

  // switching is a full reload: a browser tab leaves the page, the app moves its window.
  // The verdict decides which, and it is awaited so a click before the arm cannot send a
  // desktop page off to its own origin.
  function switchTo(row: SavedInstance): void {
    lastUsed.value = row.url;
    healthOpen.value = false;
    void whenShellDecided().then((verdict) => {
      if (verdict === "armed") {
        switchInstancesInApp(row.url);
        return;
      }
      navigateToInstance(row.url);
    });
  }

  // The panel is a read of the list, so every answer the app emits repaints it, and a
  // browser tab's own save announces itself. One subscription each, taken at mount. A
  // refusal rides the answer's error, so a declined switch is words in the panel.
  const stopInstanceReplies = onInstancesReply((reply) => {
    rows.value = reply.instances;
    offline.value = false;
    listPending.value = false;
    homeOrigin.value = reply.home ?? "";
    lastUsed.value = lastUsedInstance();
    switchNote.value = reply.error;
    repaintStates();
  });
  function onInstancesChanged() {
    void refreshInstances();
  }

  // The Core shim is injected at NavigationCompleted, AFTER the SPA has mounted, so the
  // mount read cannot yet tell that the app owns the list and read the page's origin
  // instead. The shim arms the one verdict; a late arm re-reads through it.
  function onRuntimeReady() {
    void refreshInstances();
  }

  const healthOpen = ref(false);
  function toggleHealth() {
    healthOpen.value = !healthOpen.value;
  }
  // OPEN the poll with the panel, CLOSE it with the panel: a shut panel costs no traffic.
  // A page that cannot see the home's network opens no batch at all.
  watch([healthOpen, honestStates], ([open, honest]) => {
    if (open && honest) statusPoll.start(statusRows.value);
    else statusPoll.stop();
  });
  // outside click closes it (the WorkspaceSelect / ModelSelect family)
  function onDocClick(e: MouseEvent) {
    if (!healthOpen.value) return;
    if (!(e.target instanceof Element) || !e.target.closest(".health-pop, .health")) {
      healthOpen.value = false;
    }
  }
  onMounted(() => {
    document.addEventListener("mousedown", onDocClick);
    window.addEventListener(INSTANCE_CHANGED_EVENT, onInstancesChanged);
    window.addEventListener(RUNTIME_CONFIG_READY, onRuntimeReady);
    void refreshInstances();
  });
  onBeforeUnmount(() => {
    document.removeEventListener("mousedown", onDocClick);
    window.removeEventListener(INSTANCE_CHANGED_EVENT, onInstancesChanged);
    window.removeEventListener(RUNTIME_CONFIG_READY, onRuntimeReady);
    statusPoll.stop();
    stopInstanceReplies();
  });
</script>

<style scoped>
  /* the connection list, above the health facts: one column, each row a name and
     its address. The current row is marked and inert; a saved row IS the switch
     (a full reload on the other origin). */
  .hp-conn {
    display: flex;
    flex-direction: column;
    gap: 2px;
    padding-bottom: 8px;
    border-bottom: 1px solid var(--stroke);
  }
  .hp-head {
    margin: 0 4px 2px;
    font-size: 10.5px;
    color: var(--text-dim);
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }
  .hp-crow {
    display: flex;
    align-items: baseline;
    gap: 8px;
    min-width: 0;
    padding: 3px 4px;
    border-radius: var(--r-chip);
  }
  /* the row's state dot: shared .dot paint, centered on the row's line box */
  .hp-dot {
    flex: none;
    align-self: center;
  }
  .hp-cur {
    color: var(--text);
  }
  .hp-switch {
    justify-content: flex-start;
    background: 0 0;
    border: 0;
    font: inherit;
    text-align: left;
    color: var(--text-dim);
    cursor: pointer;
  }
  .hp-switch:hover:not(:disabled):not([aria-disabled="true"]) {
    background: var(--z1-raised);
    color: var(--text);
  }
  .hp-cname {
    flex: 0 1 auto;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .hp-curl {
    flex: 1 1 auto;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 10.5px;
    opacity: 0.75;
  }
  .hp-used {
    flex: none;
    font-size: 10px;
    opacity: 0.7;
  }
  /* added anyway: text, never a colour - the tooltip says why the row is unproven. */
  .hp-unverified {
    flex: none;
    font-size: 9.5px;
    padding: 0 0.25rem;
    border: 1px solid var(--border, rgba(128, 128, 128, 0.35));
    border-radius: 4px;
    text-transform: uppercase;
    letter-spacing: 0.02em;
    opacity: 0.8;
    cursor: help;
  }
  /* the home row's mark: text, always rendered - the default is never a colour alone. */
  .hp-default {
    flex: none;
    font-size: 9.5px;
    padding: 0 0.25rem;
    border: 1px solid var(--border, rgba(128, 128, 128, 0.35));
    border-radius: 4px;
    text-transform: uppercase;
    letter-spacing: 0.02em;
    opacity: 0.8;
  }
  /* a stale cached list reads dim: absence is not a health claim. */
  .dot.offline {
    background: var(--text-dim);
    opacity: 0.6;
  }
  /*
   * the squeeze: below 480px the panel spans the bar instead of a 280px card
   * anchored at its left edge, so a 340px window keeps the whole sheet inside
   * the viewport (the name already sheds with .hide-sm). The panel stays a child
   * of the bar - absolute, not fixed - so it opens directly above it at every
   * width and never needs viewport math.
   */
  @media (max-width: 480px) {
    .health-pop {
      left: 8px;
      right: 8px;
      width: auto;
    }
  }
</style>
