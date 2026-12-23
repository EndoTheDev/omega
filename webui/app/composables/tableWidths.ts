// omega webui: remembered column widths of the chat's markdown tables.
//
// One localStorage key holds a map of table fingerprint -> widths (the house pattern for a
// remembered UI value, like bottomWidth.ts and settingsNav.ts). A start of omega touches no
// chat file: the store lives in the browser profile, never in a session JSON.

import type { TableWidthMemory } from "./mdtableresize.ts";

export const CHAT_TABLE_WIDTHS_KEY = "omega.chat-table-widths";
const MAX_STORED_TABLES = 200;

export interface WidthStorage {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
}

type WidthMap = Record<string, number[]>;

function defaultStorage(): WidthStorage | undefined {
  return typeof window !== "undefined" ? window.localStorage : undefined;
}

/** read the stored map, dropping anything that is not a list of positive widths. */
export function parseTableWidths(raw: string | null | undefined): WidthMap {
  if (!raw) return {};
  let data: unknown;
  try {
    data = JSON.parse(raw);
  } catch {
    return {};
  }
  if (!data || typeof data !== "object" || Array.isArray(data)) return {};
  const out: WidthMap = {};
  for (const [key, value] of Object.entries(data as Record<string, unknown>)) {
    if (!Array.isArray(value) || value.length === 0) continue;
    if (!value.every((w) => typeof w === "number" && Number.isFinite(w) && w > 0)) continue;
    out[key] = value.map((w) => Math.round(w as number));
  }
  return out;
}

export function readTableWidths(
  fingerprint: string,
  storage: WidthStorage | undefined = defaultStorage(),
): number[] | null {
  if (!storage || !fingerprint) return null;
  const widths = parseTableWidths(storage.getItem(CHAT_TABLE_WIDTHS_KEY))[fingerprint];
  return widths ? [...widths] : null;
}

export function writeTableWidths(
  fingerprint: string,
  widths: readonly number[],
  storage: WidthStorage | undefined = defaultStorage(),
): void {
  if (!storage || !fingerprint || widths.length === 0) return;
  const map = parseTableWidths(storage.getItem(CHAT_TABLE_WIDTHS_KEY));
  // re-insert as newest, so the cap drops the oldest table's record first
  delete map[fingerprint];
  map[fingerprint] = widths.map((w) => Math.round(w));
  const keys = Object.keys(map);
  for (const stale of keys.slice(0, Math.max(0, keys.length - MAX_STORED_TABLES))) {
    delete map[stale];
  }
  storage.setItem(CHAT_TABLE_WIDTHS_KEY, JSON.stringify(map));
}

/** the memory the chat hands to decorateTableResize. */
export function chatTableWidthMemory(storage?: WidthStorage): TableWidthMemory {
  return {
    get: (fingerprint) => readTableWidths(fingerprint, storage ?? defaultStorage()),
    set: (fingerprint, widths) => writeTableWidths(fingerprint, widths, storage ?? defaultStorage()),
  };
}
