// the BUNDLE's own build identity, and the one comparison that reads staleness.
//
// The statusbar's version segment comes from /health, which never caches: a stale cached
// SPA shows the server's NEW version while running the OLD bundle. So the bundle names
// itself - the build stamp is compiled into its JS (buildstamp.generated.ts) - and the
// shell serves the same value it read from its embedded build.json as /health.bundle. When
// the two disagree the page is running code the server no longer serves.

/** a real commit stamp: the build's short sha (7-40 hex). "dev"/"unknown" claim nothing. */
export function isBuildStamp(v: string): boolean {
  return /^[0-9a-f]{7,40}$/i.test(v.trim());
}

export interface BundleIdentity {
  /** the bundle this page is running */
  page: string;
  /** the bundle the server says it serves (empty when its body carries none) */
  served: string;
  /** true only when BOTH name a real commit and they differ - never a guess */
  stale: boolean;
}

export function bundleIdentity(page: string, served: string): BundleIdentity {
  const p = page.trim();
  const s = served.trim();
  return { page: p, served: s, stale: isBuildStamp(p) && isBuildStamp(s) && p !== s };
}

/** the bar's word for the bundle: the stamp alone, or the mismatch when stale */
export function bundleText(id: BundleIdentity): string {
  if (!id.page) return "";
  return id.stale ? `stale ${id.page}` : id.page;
}

/** the tooltip: the full story, including the served bundle a stale page is missing */
export function bundleTitle(id: BundleIdentity): string {
  if (!id.page) return "";
  if (id.stale) {
    return `this page runs bundle ${id.page}; the server serves ${id.served} - reload to pick it up`;
  }
  if (!isBuildStamp(id.page)) {
    return `this page runs a ${id.page} bundle - it carries no build commit to compare`;
  }
  return id.served
    ? `bundle built from ${id.page} - the same one the server serves`
    : `this page runs bundle ${id.page}; this server reports none to compare it with`;
}
