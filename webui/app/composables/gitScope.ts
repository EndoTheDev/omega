// omega webui: the git pane's RUN SCOPE.
//
// The chat's post-turn notice ("N files changed" + view diff) opens the git pane for
// exactly the files the run wrote. The record is the server's; this module only carries
// it to the pane: a module-level scope (the app is SPA-only, one client per page) plus a
// window event that asks the shell to reveal the tab - the same shell hop the viewer uses.

import { ref, type Ref } from "vue";

export interface GitScope {
  session: string;
  paths: string[];
}

export const GIT_OPEN_SCOPE_EVENT = "omega:open-git-scope";

const scope = ref<GitScope | null>(null);

/** the pane's live scope; a new open replaces the previous one. */
export function useGitScope(): Ref<GitScope | null> {
  return scope;
}

/** openGitScope records the run's paths and asks the shell to reveal the git pane. */
export function openGitScope(session: string, paths: readonly string[]): boolean {
  if (!session || !paths.length) return false;
  scope.value = { session, paths: [...paths] };
  if (typeof window !== "undefined") {
    window.dispatchEvent(new CustomEvent(GIT_OPEN_SCOPE_EVENT));
  }
  return true;
}

/** clearGitScope returns the pane to the working tree's full changed list. */
export function clearGitScope(): void {
  scope.value = null;
}
