import type { SessionSearchSegment } from "../types";
import type { SessionFindSnippetSegment } from "./session-navigation";
import { caseFoldForSearch, findFoldedOccurrences, type TextSpan } from "./session-find-text";

/** Each text one time, whatever its case, in the order given. */
export function distinctNeedles(texts: readonly string[]): string[] {
  const needles = new Map<string, string>();
  for (const text of texts) {
    const needle = text.trim();
    const folded = caseFoldForSearch(needle).folded;
    if (folded !== "" && !needles.has(folded)) needles.set(folded, needle);
  }
  return [...needles.values()];
}

/** The words of a search text, each one time, in the order they were typed. Quotes keep a phrase. */
export function searchWords(text: string): string[] {
  const words = [...text.matchAll(/"([^"]*[^\s"][^"]*)"|\S+/g)];
  return distinctNeedles(words.map(word => word[1] ?? word[0]));
}

function mergedSpans(text: string, needles: readonly string[]): TextSpan[] {
  const spans = needles
    .flatMap(needle => findFoldedOccurrences(text, needle))
    .sort((left, right) => left.start - right.start || left.end - right.end);
  const merged: TextSpan[] = [];
  for (const span of spans) {
    const last = merged.at(-1);
    if (last !== undefined && span.start < last.end) last.end = Math.max(last.end, span.end);
    else merged.push({ ...span });
  }
  return merged;
}

/** Splits a text around every occurrence of every needle. Needles that overlap make one mark. */
export function markNeedles(text: string, needles: readonly string[]): SessionFindSnippetSegment[] {
  if (text.length === 0) return [];
  const segments: SessionFindSnippetSegment[] = [];
  let cursor = 0;
  for (const span of mergedSpans(text, needles)) {
    if (span.start > cursor) segments.push({ match: false, text: text.slice(cursor, span.start) });
    segments.push({ match: true, text: text.slice(span.start, span.end) });
    cursor = span.end;
  }
  if (cursor < text.length) segments.push({ match: false, text: text.slice(cursor) });
  return segments;
}

/** The segments of a title or a target, with the words that the search found marked. */
export function titleSegments(title: string, words: readonly string[]): SessionSearchSegment[] {
  return markNeedles(title, words).map(segment =>
    segment.match ? { text: segment.text, hit: true } : { text: segment.text }
  );
}
