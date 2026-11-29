// The settings surface's YAML doors share this file: ONE parse check and ONE write
// path. A tab renders a textarea and hands it a writer; whether the text may be
// written at all is decided here, so the three tabs cannot drift apart.

/** YamlWriter persists a whole document - /settings/raw today, a capsule route later. */
export type YamlWriter<T = unknown> = (text: string) => Promise<T>;

export interface YamlSave<T> {
  /** true only when the writer ran AND returned - a refused write is not a save */
  saved: boolean;
  value: T | null;
  /** the ONE line an editor shows under its textarea; null after a clean save */
  line: string | null;
}

type YamlModule = typeof import("yaml");

// A separate chunk: the chat path never pays for the parser. The promise is the cache.
let parser: Promise<YamlModule> | null = null;

function yamlModule(): Promise<YamlModule> {
  parser ??= import("yaml");
  return parser;
}

/** faultLine flattens any refusal (the parser's or the host's) to one row of text. */
export function faultLine(err: unknown): string {
  const raw = err instanceof Error ? err.message : String(err);
  const head = raw
    .split("\n")[0]
    .replace(/\s*\bat line \d+, column \d+:?\s*$/i, "")
    .trim();
  const at = (err as { linePos?: { line: number }[] } | null)?.linePos?.[0];
  const text = head || "the document will not parse";
  return at ? `line ${at.line}: ${text}` : text;
}

/**
 * yamlFault answers one row naming the first fault in `text`, or null when the document
 * parses. An empty document is a fault: a blank config.yaml is not a config.
 *
 * Structural only (grammar, duplicate keys) - what the keys MEAN stays the host's call.
 */
export async function yamlFault(text: string): Promise<string | null> {
  if (!text.trim()) return "the document is empty";
  const { parseAllDocuments } = await yamlModule();
  let docs;
  try {
    docs = parseAllDocuments(text, { prettyErrors: true, uniqueKeys: true });
  } catch (err) {
    return faultLine(err);
  }
  for (const doc of docs) {
    if (doc.errors.length > 0) return faultLine(doc.errors[0]);
  }
  return null;
}

/** yamlValue parses a document into plain data. Null when it does not parse (or is
    blank): the caller's list has no rows until the text is valid, and the editor's own
    fault line is the report. Structural only - what the keys MEAN is not this door's
    business. */
export async function yamlValue(text: string): Promise<unknown | null> {
  if (!text.trim()) return null;
  const { parse } = await yamlModule();
  try {
    return parse(text, { prettyErrors: true, uniqueKeys: true });
  } catch {
    return null;
  }
}

/**
 * saveYamlText is the shared save path: parse-check, then write. A document that fails
 * the check never reaches `write`, and every failure - the parser's or the writer's -
 * comes back as one line for the editor to show.
 */
export async function saveYamlText<T>(text: string, write: YamlWriter<T>): Promise<YamlSave<T>> {
  const fault = await yamlFault(text);
  if (fault) return { saved: false, value: null, line: fault };
  try {
    return { saved: true, value: await write(text), line: null };
  } catch (err) {
    return { saved: false, value: null, line: faultLine(err) };
  }
}
