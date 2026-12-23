import type { FilesRootRef } from "../adapters/files-api";

/** Lines selected in a file, 1-based and inclusive, with their source text. */
export interface FileReferenceLines {
  start: number;
  end: number;
  text: string;
}

/** What Add to chat and a drag from the tree name: a file, a folder, or lines of a file. */
export interface FileReference {
  root: FilesRootRef;
  /** Path under `root`, without a trailing `/`; empty for the root itself. */
  path: string;
  /** `path` leaves the root: it is the absolute or `~/` path of a link, as written. */
  external?: boolean;
  directory?: boolean;
  lines?: FileReferenceLines;
}

/** The bound of the text that a Browser page can add to a composer, in UTF-8 bytes. */
export const FILE_EXCERPT_LIMIT = 8192;

/** Lines `start` to `end` (1-based, inclusive) of a file's text. */
export function sourceLines(text: string, start: number, end: number): string {
  return text
    .split("\n")
    .slice(start - 1, end)
    .map(line => line.replace(/\r$/, ""))
    .join("\n");
}

/** The mark of a cut, on its own line. */
const CUT_MARK = "\n…";
const CUT_MARK_BYTES = new TextEncoder().encode(CUT_MARK).length;

/** Whole lines, then `…`, all within the bound. One line that is too long is cut inside. */
function boundedExcerpt(text: string): string {
  const bytes = new TextEncoder().encode(text);
  if (bytes.length <= FILE_EXCERPT_LIMIT) return text;
  const room = bytes.subarray(0, FILE_EXCERPT_LIMIT - CUT_MARK_BYTES);
  // `stream` holds back a character that the cut splits.
  const head = new TextDecoder().decode(room, { stream: true });
  const lastBreak = head.lastIndexOf("\n");
  return lastBreak > 0 ? `${head.slice(0, lastBreak)}${CUT_MARK}` : `${head}…`;
}

/** The fence language: the file's extension, or the name of a file without one (`Makefile`). */
function fenceLanguage(path: string): string {
  const name = path.slice(Math.max(path.lastIndexOf("/"), path.lastIndexOf("\\")) + 1);
  const language = name.slice(name.lastIndexOf(".") + 1).toLowerCase();
  return /^[a-z0-9+#_-]+$/.test(language) ? language : "";
}

/** `place:12-20` over the lines in a fence that is longer than any backtick run in them. */
export function lineReferenceText(place: string, { start, end, text }: FileReferenceLines): string {
  const excerpt = boundedExcerpt(text);
  const longestRun = Math.max(0, ...Array.from(excerpt.matchAll(/`+/g), ([run]) => run.length));
  const fence = "`".repeat(Math.max(3, longestRun + 1));
  const range = start === end ? `${start}` : `${start}-${end}`;
  return `${place}:${range}\n${fence}${fenceLanguage(place)}\n${excerpt}\n${fence}`;
}
