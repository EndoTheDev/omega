// The theme list's ONE owner. The server re-reads themes/*.yaml on every GET /themes (a new
// file lands there within seconds), so the client's list is the only stale half: it is
// fetched at boot and again every time the settings tab comes on screen.
import { ref, type Ref } from "vue";
import { DEFAULT_THEME_ID, fetchThemes, type UserTheme } from "./omega.ts";

export type ThemeLoader = () => Promise<UserTheme[]>;

export interface ThemeListState {
  /** the server's last answer; a failed refresh keeps the previous one */
  themes: Ref<UserTheme[]>;
  /** true once the first load settled - applyTheme's fallback gate */
  loaded: Ref<boolean>;
  /** fetch a fresh list; concurrent callers share one request */
  refresh(): Promise<UserTheme[]>;
  /** the settings tab's on-screen edge: only a rising edge refetches */
  noteOpen(on: boolean): Promise<UserTheme[]>;
}

export function createThemeList(load: ThemeLoader): ThemeListState {
  const themes = ref<UserTheme[]>([]);
  const loaded = ref(false);
  let open = false;
  let inflight: Promise<UserTheme[]> | null = null;

  function refresh(): Promise<UserTheme[]> {
    if (inflight) return inflight;
    inflight = load()
      .then((list) => {
        // the gate opens BEFORE the assignment: the boot deep-watcher fires on that
        // assignment and must already see a settled load, or a vanished persisted theme
        // paints the built-in palette while keeping its stale id until the next refresh
        loaded.value = true;
        themes.value = list;
        return list;
      })
      // a failed refresh is a blip, not a deletion: the palette in use survives it
      .catch(() => themes.value)
      .finally(() => {
        loaded.value = true;
        inflight = null;
      });
    return inflight;
  }

  function noteOpen(on: boolean): Promise<UserTheme[]> {
    const rose = on && !open;
    open = on;
    return rose ? refresh() : Promise.resolve(themes.value);
  }

  return { themes, loaded, refresh, noteOpen };
}

const shared = createThemeList(fetchThemes);

/** the app's one theme list (module state, the modelCatalog shape) */
export function useThemeList(): ThemeListState {
  return shared;
}

export interface ThemePaint {
  base: "dark" | "light";
  tokens: Record<string, string>;
}

/** the paint a picked id resolves to; null = the built-in palette (default or unknown) */
export function themePaint(id: string, themes: UserTheme[]): ThemePaint | null {
  // "default" names the built-in palettes. The server seeds a default.yaml into every
  // themes dir, so it IS in the list - but its dark base must never override the
  // color mode (themePickOptions applies the same shadow rule to the picker).
  if (id === DEFAULT_THEME_ID) return null;
  const theme = themes.find((t) => t.id === id && !t.error);
  if (!theme) return null;
  return { base: theme.base, tokens: theme.tokens };
}
