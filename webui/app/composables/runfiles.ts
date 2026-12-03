// The post-turn files-changed notice: ONE row at the transcript tail, built from the
// server's run write record (the payload/transcript `files` field) - never from tool text.

import type { FilesItem } from "./omega.ts";

// runPaths sanitizes the record into paths the git pane's diff route can fetch: blank,
// absolute, drive-letter and dot-segment paths are dropped rather than requested.
export function runPaths(raw: unknown): string[] {
  if (!Array.isArray(raw)) return [];
  const out: string[] = [];
  const seen = new Set<string>();
  for (const v of raw) {
    if (typeof v !== "string") continue;
    const p = v.trim().replace(/\\/g, "/").replace(/^\.\//, "");
    if (!p || p.startsWith("/") || /^[A-Za-z]:/.test(p)) continue;
    if (p.split("/").some((seg) => seg === "" || seg === "." || seg === "..")) continue;
    if (seen.has(p)) continue;
    seen.add(p);
    out.push(p);
  }
  return out;
}

// filesChangedLabel is the row's one line.
export function filesChangedLabel(count: number): string {
  return count === 1 ? "1 file changed" : `${count} files changed`;
}

// filesNoticeItem maps a record to the notice row; nil at N=0 (no row is rendered).
export function filesNoticeItem(raw: unknown): FilesItem | null {
  const files = runPaths(raw);
  if (!files.length) return null;
  return { kind: "files", files };
}

// runFilesField is the wire read: the record's paths, or undefined for the absent key.
export function runFilesField(raw: unknown): string[] | undefined {
  const files = runPaths(raw);
  return files.length ? files : undefined;
}

// samePaths is the paint-stability compare: an unchanged record is never rewritten (a
// changed reactive write would re-arm the paint).
export function samePaths(a: readonly string[], b: readonly string[]): boolean {
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) return false;
  return true;
}
