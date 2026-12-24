// The token bridge: the ONE programmatic view of the main.css :root set.
// A token is registered here with its :root value, its light-ladder value (where the
// light block overrides it), its kind, and whether a user theme may override it (the
// api/themes.go allowlist). Primitives read cssVar(); styles reference the same names.
// webui/test/tokens.test.ts pins both directions against main.css and api/themes.go,
// so the bridge cannot drift from either.

export type TokenKind = "color" | "radius" | "shadow" | "font" | "layout";

export interface TokenSpec {
  /** the :root declaration's value, byte-for-byte */
  readonly value: string;
  /** the html[data-theme='light'] override, when the light ladder recolors it */
  readonly light?: string;
  readonly kind: TokenKind;
  /** a user theme may override this token (api/themes.go themeTokenKeys) */
  readonly overridable: boolean;
}

export const TOKENS = {
  accent: { value: "#E8833A", kind: "color", overridable: true },
  unread: { value: "#5B9DF9", light: "#2563EB", kind: "color", overridable: true },
  z0: { value: "#121212", light: "#ececec", kind: "color", overridable: true },
  z1: { value: "#1a1a1c", light: "#f7f7f8", kind: "color", overridable: true },
  "z1-raised": { value: "#212124", light: "#ededf0", kind: "color", overridable: true },
  z2: { value: "#26262a", light: "#ffffff", kind: "color", overridable: true },
  stroke: { value: "#2e2e31", light: "#d5d5da", kind: "color", overridable: true },
  text: { value: "#e6e6e9", light: "#1a1a1d", kind: "color", overridable: true },
  "text-dim": { value: "#8a8a92", light: "#6a6a72", kind: "color", overridable: true },
  ok: { value: "#3ecf6e", kind: "color", overridable: true },
  warn: { value: "#d9a03a", light: "#a9761a", kind: "color", overridable: true },
  err: { value: "#e05252", kind: "color", overridable: true },
  "r-pane": { value: "8px", kind: "radius", overridable: false },
  "r-card": { value: "6px", kind: "radius", overridable: false },
  "r-chip": { value: "4px", kind: "radius", overridable: false },
  "shadow-1": { value: "0 1px 4px rgba(0, 0, 0, 0.40)", light: "0 1px 4px rgba(0, 0, 0, 0.10)", kind: "shadow", overridable: true },
  "shadow-2": { value: "0 8px 30px rgba(0, 0, 0, 0.5)", light: "0 8px 30px rgba(0, 0, 0, 0.16)", kind: "shadow", overridable: true },
  scrim: { value: "rgba(0, 0, 0, 0.45)", kind: "color", overridable: true },
  mono: { value: "'JetBrains Mono', ui-monospace, monospace", kind: "font", overridable: false },
  sans: { value: "'Public Sans', system-ui, sans-serif", kind: "font", overridable: false },
  "menubar-h": { value: "35px", kind: "layout", overridable: false },

  // the identity tier: the kit root's type knobs. Families and the dim gray alias
  // the app tokens (var() values), so a kit surface inherits the same stack and the
  // same gray instead of a second copy. The sizes are a ruling, never a preference:
  // one reading size for prose, one code size for scripts, logs and diffs.
  "ui-font-size": { value: "14px", kind: "font", overridable: false },
  "code-font-size": { value: "13px", kind: "font", overridable: false },
  "ui-font-sans": { value: "var(--sans)", kind: "font", overridable: false },
  "ui-font-mono": { value: "var(--mono)", kind: "font", overridable: false },
  "ui-line-height": { value: "1.2", kind: "font", overridable: false },
  "ui-text-dim": { value: "var(--text-dim)", kind: "color", overridable: true },

  // the row tier: dense list rows. The name carries the base size and the 500
  // weight does the hierarchy; desc/meta step down, pad is the row's rhythm.
  "row-name": { value: "14px", kind: "font", overridable: false },
  "row-name-weight": { value: "500", kind: "font", overridable: false },
  "row-desc": { value: "12px", kind: "font", overridable: false },
  "row-meta": { value: "11px", kind: "font", overridable: false },
  "row-pad": { value: "10px", kind: "layout", overridable: false },
} as const satisfies Record<string, TokenSpec>;

type TokenName = keyof typeof TOKENS;

/** the tokens a user theme may override (the overridable half of the set) */
type ThemeTokenName = {
  [K in TokenName]: (typeof TOKENS)[K]["overridable"] extends true ? K : never;
}[TokenName];

/** every key of the :root set, in declaration order */
export const TOKEN_NAMES: readonly TokenName[] = Object.keys(TOKENS) as TokenName[];

/** the keys a user theme may recolor (the api/themes.go allowlist) */
export const THEME_TOKEN_NAMES: readonly ThemeTokenName[] = TOKEN_NAMES.filter(
  (name): name is ThemeTokenName => TOKENS[name].overridable,
);

/** the keys no theme may touch: radii, fonts, the bar height */
export const STRUCTURAL_TOKEN_NAMES: readonly TokenName[] = TOKEN_NAMES.filter(
  (name) => !TOKENS[name].overridable,
);

/** the var() reference a component paints with */
export function cssVar(name: TokenName): string {
  return `var(--${name})`;
}

/** the :root default value, for code that needs the literal (probes, docs) */
export function tokenValue(name: TokenName): string {
  return TOKENS[name].value;
}

/** a theme override is legal only for an allowlisted token */
export function isThemeToken(name: string): name is ThemeTokenName {
  return (THEME_TOKEN_NAMES as readonly string[]).includes(name);
}
