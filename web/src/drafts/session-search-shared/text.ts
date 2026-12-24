/** Words, folding and marks, with the rules `internal/searchtext` gives the daemon. */
import type { FilterKey, SearchFilter, SearchSegment } from "./types";

const FILTER_KEYS: readonly FilterKey[] = [
  "from",
  "project",
  "agent",
  "before",
  "after",
  "is",
  "file",
  "cmd",
];

/** One folded unit for each code point, so offsets stay those of the original text. */
function foldUnits(text: string): { folded: string; offsets: number[] } {
  let folded = "";
  const offsets: number[] = [];
  let at = 0;
  for (const char of text) {
    const unit = char.normalize("NFD").charAt(0).toLowerCase() || char;
    for (let index = 0; index < unit.length; index += 1) offsets.push(at);
    folded += unit;
    at += char.length;
  }
  offsets.push(text.length);
  return { folded, offsets };
}

export function fold(text: string): string {
  return foldUnits(text).folded;
}

/** `text` has `part` in it, whatever the case and the accents. */
export function contains(text: string, part: string): boolean {
  return fold(text).includes(fold(part));
}

/** Splits the field text into words, quoted phrases and `key:value` filters. */
export function parseQuery(query: string): { terms: string[]; filters: SearchFilter[] } {
  const terms: string[] = [];
  const filters: SearchFilter[] = [];
  for (const token of query.match(/[a-z]+:"[^"]*"|"[^"]*"|\S+/gi) ?? []) {
    const pair = /^([a-z]+):(.+)$/i.exec(token);
    const key = FILTER_KEYS.find(item => item === pair?.[1]?.toLowerCase());
    const value = (pair?.[2] ?? "").replaceAll('"', "").trim();
    if (key && value) filters.push({ key, value, status: "applied" });
    else {
      const term = token.replaceAll('"', "").trim();
      if (term) terms.push(term);
    }
  }
  return { terms, filters };
}

/** Every term must be in the text, in any order. */
export function matchesAll(text: string, terms: readonly string[]): boolean {
  return terms.length > 0 && terms.every(term => contains(text, term));
}

export function markTerms(text: string, terms: readonly string[]): SearchSegment[] {
  const { folded, offsets } = foldUnits(text);
  const hit = Array.from({ length: text.length }, () => false);
  for (const term of terms) {
    const needle = fold(term);
    if (!needle) continue;
    for (let at = folded.indexOf(needle); at >= 0; at = folded.indexOf(needle, at + 1)) {
      hit.fill(true, offsets[at], offsets[at + needle.length]);
    }
  }
  const segments: SearchSegment[] = [];
  let start = 0;
  for (let index = 1; index <= text.length; index += 1) {
    if (index < text.length && hit[index] === hit[start]) continue;
    segments.push({ text: text.slice(start, index), ...(hit[start] ? { hit: true } : {}) });
    start = index;
  }
  return segments;
}

/** The part of the message around its first match, so the marked words stay in a short row. */
export function snippet(text: string, terms: readonly string[], lead = 18): SearchSegment[] {
  const line = text.replace(/[`*]/g, "").replace(/\s+/g, " ").trim();
  const { folded, offsets } = foldUnits(line);
  let first = Number.POSITIVE_INFINITY;
  for (const term of terms) {
    const at = folded.indexOf(fold(term));
    if (at >= 0) first = Math.min(first, at);
  }
  if (!Number.isFinite(first) || first <= lead) return markTerms(line, terms);
  const from = line.indexOf(" ", offsets[first - lead]) + 1;
  return markTerms(`…${line.slice(from)}`, terms);
}
