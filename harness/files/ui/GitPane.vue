<template>
  <section
    ref="rootEl"
    class="git-pane"
    :class="{ narrow }">
    <TabBand
      title="Git"
      :title-attr="repo || undefined">
      <BandButton
        label="refresh git status"
        title="refresh"
        icon="refresh"
        :disabled="loadingStatus"
        @click="refresh" />
    </TabBand>
    <div class="git-body">
      <div
        v-if="scopedPaths"
        class="git-scope">
        <span class="git-scope-label">run scope: {{ label }}</span>
        <BandButton
          class="git-scope-clear"
          label="show all"
          title="show every changed path again"
          @click="clearScope">
          show all
        </BandButton>
      </div>
      <p
        v-if="statusError"
        class="git-note git-error"
        role="alert">
        {{ statusError }}
      </p>
      <ul
        v-else-if="visibleFiles.length"
        class="git-files"
        aria-label="changed files">
        <li
          v-for="f in visibleFiles"
          :key="f.code + ':' + f.path">
          <button
            type="button"
            class="git-row"
            :class="['kind-' + markOf(f).kind, { active: selected === f.path, unmarked: f.selectable === false }]"
            :aria-current="selected === f.path ? 'true' : undefined"
            :title="f.selectable === false ? 'not changed in this working tree' : f.code"
            :disabled="f.selectable === false"
            @click="select(f.path)">
            <span class="git-letter">{{ markOf(f).letter }}</span>
            <span class="git-path">{{ f.path }}</span>
            <span
              v-if="f.orig"
              class="git-orig">from {{ f.orig }}</span>
          </button>
        </li>
      </ul>
      <p
        v-else-if="!loadingStatus"
        class="git-note">
        {{ scopedPaths ? "the run's files are no longer changed in this tree" : "no changes in this working tree" }}
      </p>
      <p
        v-else
        class="git-note">
        reading status...
      </p>

      <div
        v-if="selected"
        class="git-diff">
        <header class="git-diff-head">
          <span class="git-diff-path">{{ selected }}</span>
          <span
            v-if="diffTruncated"
            class="git-diff-tag">truncated</span>
        </header>
        <p
          v-if="diffError"
          class="git-note git-error"
          role="alert">
          {{ diffError }}
        </p>
        <p
          v-else-if="diffBinary"
          class="git-note">
          binary file - no text diff
        </p>
        <p
          v-else-if="diffLoading"
          class="git-note">
          reading diff...
        </p>
        <p
          v-else-if="!hunks.length"
          class="git-note">
          no textual change (mode, rename or an empty delta)
        </p>
        <template v-else>
          <section
            v-for="(hunk, i) in hunks"
            :key="i"
            class="git-hunk">
            <header class="git-hunk-head">
              {{ hunk.header }}<span
                v-if="hunk.section"
                class="git-hunk-section">{{ hunk.section }}</span>
            </header>
            <div class="git-hunk-body">
              <div
                v-for="(line, j) in hunk.lines"
                :key="j"
                class="git-line"
                :class="'line-' + line.kind">
                <span class="git-line-no">{{ line.oldNo ?? "" }}</span>
                <span class="git-line-no">{{ line.newNo ?? "" }}</span>
                <span class="git-line-text">{{ line.text }}</span>
              </div>
            </div>
          </section>
        </template>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
  import { computed, inject, onMounted, ref, watch } from "vue";
  import { useNarrow } from "~/composables/narrow";
  import { FOCUSED_SESSION_KEY } from "~/composables/viewer";
  import { clearGitScope, useGitScope } from "~/composables/gitScope";
  import TabBand from "~/components/ui/TabBand.vue";
  import BandButton from "~/components/ui/BandButton.vue";
  import { hunksOf, parseUnifiedDiff, statusOf } from "./gitdiff";
  import type { DiffHunk } from "./gitdiff";

  interface GitStatusEntry {
    path: string;
    code: string;
    orig?: string;
  }

  type RowMark = { letter: string; kind: string };

  // a scoped row is the record's path, never necessarily a status row: git collapses a
  // wholly untracked directory, so the file itself may have none.
  interface GitRow extends GitStatusEntry {
    mark?: RowMark;
    selectable?: boolean;
  }

  // the git pane is a READ surface: it lists the working tree's changed paths and one
  // path's unified diff. Staging, committing and pushing stay in the terminal and the
  // shell - no verb here touches the index.
  const rootEl = ref<HTMLElement | null>(null);
  const narrow = useNarrow(rootEl);

  // the same root law the Files tab follows: the server resolves the focused session's
  // workspace, then default_workspace, then its cwd.
  const focusedSession = inject(FOCUSED_SESSION_KEY, null);
  const sessionQuery = computed(() => {
    const id = focusedSession?.value;
    return id ? "?session=" + encodeURIComponent(id) : "";
  });

  const files = ref<GitStatusEntry[]>([]);
  const repo = ref("");
  const loadingStatus = ref(false);
  const statusError = ref("");

  // The chat notice's run scope: when it names the FOCUSED session, the list is the
  // run's OWN record - one row per written path, each opening its diff - and the first
  // opens. A scope for another session is ignored: the pane always follows the focused
  // session, never a stale notice.
  const scope = useGitScope();
  const scopedPaths = computed<string[] | null>(() => {
    const s = scope.value;
    const session = focusedSession?.value ?? "";
    if (!s || !s.paths.length || s.session !== session) return null;
    return s.paths;
  });
  // A scoped row carries its own mark: an exact status row's, an untracked DIRECTORY's
  // (git collapses a wholly untracked dir, so the file itself has no row), or "?" when
  // the tree no longer marks the path - and only a marked path is clickable.
  // the mark vocabulary is the shared statusOf read; a scoped row may carry its own.
  const UNMARKED: RowMark = { letter: "?", kind: "unknown" };
  const visibleFiles = computed<GitRow[]>(() => {
    const keep = scopedPaths.value;
    if (!keep) return files.value;
    const byPath = new Map(files.value.map((f) => [f.path, f]));
    return keep.map((p): GitRow => {
      const exact = byPath.get(p);
      if (exact) return { ...exact, selectable: true };
      const dir = files.value.find((f) => f.code === "??" && p.startsWith(f.path + "/"));
      if (dir) return { path: p, code: "??", selectable: true };
      return { path: p, code: "", mark: UNMARKED, selectable: false };
    });
  });
  const label = computed(() => {
    const n = visibleFiles.value.length;
    return n === 1 ? "1 file" : `${n} files`;
  });
  function markOf(f: GitRow): RowMark {
    return f.mark ?? statusOf(f.code);
  }
  function clearScope() {
    clearGitScope();
  }

  const selected = ref("");
  const hunks = ref<DiffHunk[]>([]);
  const diffBinary = ref(false);
  const diffTruncated = ref(false);
  const diffLoading = ref(false);
  const diffError = ref("");

  // a failed read never becomes a parse error: the status decides first, and a body that
  // is not the module's JSON (a page served for a gone route) falls back to the status
  async function readFailure(res: Response, fallback: string): Promise<Error> {
    try {
      const body = await res.json();
      return new Error(body?.error || fallback);
    } catch {
      return new Error(`${fallback} (${res.status})`);
    }
  }

  async function refresh() {
    loadingStatus.value = true;
    statusError.value = "";
    try {
      const res = await fetch("/files/git/status" + sessionQuery.value);
      if (!res.ok) throw await readFailure(res, "git status failed");
      const body = await res.json();
      files.value = (body.entries ?? []) as GitStatusEntry[];
      repo.value = body.repo ?? "";
      // a path that left the working tree (or the whole tree changed under the tab)
      // drops the stale selection rather than showing another file's delta. In scoped
      // mode the RECORD is the list, so only a path the record no longer names drops.
      if (selected.value && !visibleFiles.value.some((f) => f.path === selected.value)) {
        selected.value = "";
        hunks.value = [];
      }
    } catch (e) {
      statusError.value = e instanceof Error ? e.message : String(e);
      files.value = [];
    } finally {
      loadingStatus.value = false;
    }
  }

  async function select(path: string) {
    selected.value = path;
    hunks.value = [];
    diffBinary.value = false;
    diffTruncated.value = false;
    diffError.value = "";
    await loadDiff(path);
  }

  async function loadDiff(path: string) {
    diffLoading.value = true;
    try {
      const query = "?path=" + encodeURIComponent(path) +
        (sessionQuery.value ? "&" + sessionQuery.value.slice(1) : "");
      const res = await fetch("/files/git/diff" + query);
      if (selected.value !== path) return; // a newer row click owns the pane
      if (!res.ok) throw await readFailure(res, "git diff failed");
      const body = await res.json();
      diffBinary.value = body.binary === true;
      diffTruncated.value = body.truncated === true;
      hunks.value = body.binary ? [] : hunksOf(parseUnifiedDiff(body.diff ?? ""));
    } catch (e) {
      if (selected.value === path) diffError.value = e instanceof Error ? e.message : String(e);
    } finally {
      if (selected.value === path) diffLoading.value = false;
    }
  }

  watch(sessionQuery, () => {
    selected.value = "";
    hunks.value = [];
    void refresh();
  });

  // The notice's door: with a live run scope on this session, the first recorded path
  // opens its diff - the button's promise is a diff on screen, not a list to click again.
  // A path that left the working tree drops the selection rather than showing another file.
  watch(
    [scopedPaths, visibleFiles],
    () => {
      if (!scopedPaths.value) return;
      const first = visibleFiles.value.find((f) => f.selectable !== false);
      if (!first) {
        selected.value = "";
        hunks.value = [];
        return;
      }
      if (!selected.value || !scopedPaths.value.includes(selected.value)) {
        void select(first.path);
      }
    },
    { immediate: true },
  );

  onMounted(() => {
    void refresh();
  });
</script>

<style scoped>
  /* the pane fills its dock cell: band, then the changed-path list, then the diff.
     Prose reads the reading size; the mono surfaces below read the code size. */
  .git-pane {
    display: flex;
    flex-direction: column;
    min-width: 0;
    min-height: 0;
    height: 100%;
    background: var(--z1);
    color: var(--text);
    font-family: var(--sans);
    font-size: var(--ui-font-size);
  }

  .git-body {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-height: 0;
    padding: 0 10px;
  }
  .git-pane.narrow .git-body {
    padding: 0 6px;
  }

  /* the run scope band: the chat notice narrowed this list to one run's files */
  .git-scope {
    display: flex;
    align-items: baseline;
    gap: 8px;
    margin: 4px 0 2px;
    padding: 2px 6px;
    border-radius: var(--r-chip);
    background: color-mix(in srgb, var(--accent) 10%, transparent);
    font-size: var(--ui-font-size);
  }
  .git-scope-label {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--accent);
  }
  .git-scope-clear {
    flex: none;
    border: none;
    background: transparent;
    color: var(--text-dim);
    font: inherit;
    padding: 0;
    cursor: pointer;
    text-decoration: underline;
  }
  .git-scope-clear:hover:not(:disabled):not([aria-disabled="true"]) {
    background: transparent;
  }

  /* the changed-path list: a scroll region of its own, bounded so the diff keeps room */
  .git-files {
    flex: 0 1 auto;
    max-height: 38%;
    overflow-y: auto;
    margin: 0;
    padding: 4px 0;
    list-style: none;
  }

  .git-row {
    display: flex;
    align-items: baseline;
    gap: 8px;
    width: 100%;
    padding: 4px 6px;
    border: none;
    border-radius: var(--r-chip);
    background: transparent;
    color: inherit;
    font: inherit;
    text-align: left;
    cursor: pointer;
    min-width: 0;
  }
  .git-row:hover {
    background: color-mix(in srgb, currentcolor 7%, transparent);
  }
  .git-row:disabled {
    cursor: default;
    color: var(--text-dim);
  }
  .git-row:disabled:hover {
    background: transparent;
  }
  .git-row.active {
    background: color-mix(in srgb, currentcolor 12%, transparent);
  }

  /* the status letter: one capital, coloured by kind */
  .git-letter {
    flex: none;
    width: 12px;
    font-family: var(--mono);
    font-size: var(--code-font-size);
    font-weight: 700;
    text-align: center;
  }
  .kind-modified .git-letter {
    color: var(--accent);
  }
  .kind-added .git-letter {
    color: var(--ok);
  }
  .kind-deleted .git-letter {
    color: var(--err);
  }
  .kind-renamed .git-letter {
    color: var(--unread);
  }
  .kind-untracked .git-letter {
    color: var(--unread);
  }
  .kind-conflict .git-letter {
    color: var(--warn);
  }
  .kind-unknown .git-letter {
    color: var(--text-dim);
  }

  .git-path {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--mono);
    font-size: var(--code-font-size);
  }
  .git-orig {
    flex: none;
    max-width: 45%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--code-font-size);
    opacity: 0.55;
  }

  /* the diff: its own scroll region under the list */
  .git-diff {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    border-top: 1px solid var(--stroke);
    padding-top: 6px;
  }
  .git-diff-head {
    display: flex;
    align-items: baseline;
    gap: 8px;
    padding: 0 2px 4px;
  }
  .git-diff-path {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--mono);
    font-size: var(--code-font-size);
    opacity: 0.8;
  }
  .git-diff-tag {
    flex: none;
    padding: 0 5px;
    border-radius: var(--r-chip);
    background: color-mix(in srgb, var(--warn) 18%, transparent);
    color: var(--warn);
    font-size: 10.5px;
  }

  /* per-hunk chrome: a capped block with its own header band */
  .git-hunk {
    border: 1px solid var(--stroke);
    border-radius: var(--r-card);
    margin-bottom: 6px;
    overflow: hidden;
  }
  .git-hunk-head {
    padding: 3px 8px;
    background: var(--z1-raised);
    color: var(--text-dim);
    font-family: var(--mono);
    font-size: var(--code-font-size);
    white-space: pre;
    overflow-x: auto;
  }
  .git-hunk-section {
    margin-left: 6px;
    opacity: 0.8;
  }
  .git-hunk-body {
    overflow-x: auto;
  }

  .git-line {
    display: flex;
    gap: 8px;
    padding: 0 6px;
    font-family: var(--mono);
    font-size: var(--code-font-size);
    line-height: 1.5;
    white-space: pre;
  }
  .git-line-no {
    flex: none;
    width: 30px;
    text-align: right;
    color: var(--text-dim);
    opacity: 0.7;
    user-select: none;
  }
  .git-line-text {
    flex: 1;
    min-width: 0;
  }
  .git-line.line-add {
    background: color-mix(in srgb, var(--ok) 12%, transparent);
  }
  .git-line.line-add .git-line-text {
    color: var(--ok);
  }
  .git-line.line-del {
    background: color-mix(in srgb, var(--err) 12%, transparent);
  }
  .git-line.line-del .git-line-text {
    color: var(--err);
  }

  .git-note {
    margin: 6px 2px;
    font-size: var(--ui-font-size);
    opacity: 0.6;
  }
  .git-error {
    color: var(--err);
    opacity: 1;
  }

  /* narrow: the pane condenses to its 6px inset, the diff's numbers shrink */
  .git-pane.narrow .git-line {
    gap: 5px;
    font-size: 11px;
  }
  .git-pane.narrow .git-line-no {
    width: 22px;
  }
  .git-pane.narrow .git-orig {
    display: none;
  }
</style>
