import type { CodeBlockResolvedTheme } from "./code-theme";
import type { HighlightedCodeLine } from "./shiki-highlighter";

export interface CodeHighlightKey {
  code: string;
  language: string;
  theme: CodeBlockResolvedTheme;
}

export interface CodeHighlightCacheLimits {
  maxBytes: number;
  maxEntries: number;
}

interface CodeHighlightEntry {
  bytes: number;
  language: string;
  lines: HighlightedCodeLine[];
}

const TOKEN_OVERHEAD_BYTES = 96;
const LINE_OVERHEAD_BYTES = 64;

/** An estimate: UTF-16 text for the key and the tokens, plus a fixed cost for each object. */
function estimateBytes(code: string, lines: readonly HighlightedCodeLine[]): number {
  let bytes = code.length * 2;
  for (const line of lines) {
    bytes += LINE_OVERHEAD_BYTES;
    for (const token of line.tokens) bytes += TOKEN_OVERHEAD_BYTES + token.content.length * 2;
  }
  return bytes;
}

function cacheKey({ code, language, theme }: CodeHighlightKey): string {
  return `${theme}:${language}:${code}`;
}

/** Settled highlight results, least recently written first, bounded by entries and by bytes. */
export function createCodeHighlightCache({ maxBytes, maxEntries }: CodeHighlightCacheLimits) {
  const entries = new Map<string, CodeHighlightEntry>();
  const revisions = new Map<string, number>();
  let totalBytes = 0;

  const remove = (key: string) => {
    const entry = entries.get(key);
    if (!entry) return;
    entries.delete(key);
    totalBytes -= entry.bytes;
  };

  return {
    /** Has no side effect, so a render can call it. */
    read: (key: CodeHighlightKey): HighlightedCodeLine[] | undefined =>
      entries.get(cacheKey(key))?.lines,
    /** Stores a result, or marks a stored one as the most recent. */
    write: (key: CodeHighlightKey, lines: HighlightedCodeLine[]): void => {
      const id = cacheKey(key);
      const bytes = estimateBytes(key.code, lines);
      remove(id);
      if (bytes > maxBytes) return;
      entries.set(id, { bytes, language: key.language, lines });
      totalBytes += bytes;
      for (const oldest of entries.keys()) {
        if (entries.size <= maxEntries && totalBytes <= maxBytes) break;
        remove(oldest);
      }
    },
    /** Changes when the results of a language become stale, also for a pass that already ran. */
    revision: (language: string): number => revisions.get(language) ?? 0,
    removeLanguage: (language: string): void => {
      revisions.set(language, (revisions.get(language) ?? 0) + 1);
      for (const [key, entry] of entries) {
        if (entry.language === language) remove(key);
      }
    },
  };
}

/** Its own module, so a code block can read it at mount without loading the highlighter. */
export const codeHighlightCache = createCodeHighlightCache({
  maxBytes: 8 * 1024 * 1024,
  maxEntries: 200,
});
