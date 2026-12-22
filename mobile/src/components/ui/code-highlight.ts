import { CODE_COLORS, type CodeInk, type CodeScheme } from "@/theme/code-colors";

import { findGrammar, tokenize, type PrismStream, type PrismToken } from "./code-grammar";
import { inkRuns } from "./code-inks";

/** One piece of a line. `color` is absent in code that stays plain. */
export interface CodePart {
  text: string;
  color?: string;
}

/** The parts of one line, in order. An empty line has no parts. */
export type CodeLine = readonly CodePart[];

/** Longer code stays plain: the work is synchronous. */
export const MAX_COLORED_LINES = 400;
const MAX_COLORED_CHARACTERS = 40_000;

/** How many results stay in memory. The result with the oldest use leaves first. */
export const CODE_CACHE_LIMIT = 60;
const cache = new Map<string, readonly CodeLine[]>();

/**
 * Colors code with the syntax colors of the web app.
 *
 * - `language` is a language name (`ts`), a fence label, or a file path (`src/app.tsx`).
 * - The result has one entry for each line of `code`. The parts of a line join to its exact text.
 * - An unknown language, or code over 400 lines, returns plain parts with no `color`.
 * - A repeated call returns the same array from a bounded cache.
 *
 * For a diff, join the lines of one side of a hunk and call this once per side. Then read each line
 * by its index. A call per line is slower, and it breaks a comment or a string of many lines.
 */
export function highlightCode(
  code: string,
  language: string | undefined,
  scheme: CodeScheme
): readonly CodeLine[] {
  const source = code.replace(/\r\n?/g, "\n");
  const grammar = findGrammar(language);
  if (!grammar || source.length > MAX_COLORED_CHARACTERS) return plainLines(source);

  const key = `${scheme}:${grammar}:${source}`;
  const known = cache.get(key);
  if (known) {
    // A map keeps insertion order, so a new insertion marks the entry as the last one used.
    cache.delete(key);
    cache.set(key, known);
    return known;
  }

  const plain = plainLines(source);
  if (plain.length > MAX_COLORED_LINES) return plain;

  const lines = colorLines(tokenize(source, grammar), grammar, CODE_COLORS[scheme]);
  cache.set(key, lines);
  if (cache.size > CODE_CACHE_LIMIT) {
    const [oldest] = cache.keys();
    if (oldest !== undefined) cache.delete(oldest);
  }
  return lines;
}

function plainLines(source: string): CodeLine[] {
  return source.split("\n").map(text => (text ? [{ text }] : []));
}

function colorLines(
  stream: PrismStream,
  language: string,
  colors: Record<CodeInk, string>
): CodeLine[] {
  let line: CodePart[] = [];
  const lines = [line];

  const add = (text: string, ink: CodeInk) => {
    text.split("\n").forEach((piece, index) => {
      if (index > 0) {
        line = [];
        lines.push(line);
      }
      if (!piece) return;
      const last = line.at(-1);
      // Spaces have no color of their own, so they do not start a part.
      if (last && (last.color === colors[ink] || !piece.trim())) last.text += piece;
      else line.push({ text: piece, color: colors[ink] });
    });
  };

  const walk = (node: PrismStream, path: readonly PrismToken[]) => {
    if (Array.isArray(node)) {
      for (const child of node) walk(child, path);
    } else if (typeof node === "string") {
      for (const [text, ink] of inkRuns(node, path, language)) add(text, ink);
    } else {
      walk(node.content, [...path, node]);
    }
  };

  walk(stream, []);
  return lines;
}
