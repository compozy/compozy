import type { Locale } from "@compozy/i18n";
import { canonicalPath } from "@/lib/site-config";
import { isPublicRoute, sitePath } from "@/lib/site-locale";

const BLOCKQUOTE_PREFIX_PATTERN = /^(?:[ \t]*>[ \t]?)+/;
const FENCE_OPEN_PATTERN = /^[ \t]*(`{3,}|~{3,})/;
const INTERNAL_HREF_PARTS = /^([^?#]*)(.*)$/;
const LINK_DEST_PARTS = /^(\s*)(<?)([^\s>]+)(>?)([\s\S]*)$/;
const REF_DEF_PATTERN = /^([ \t]{0,3}(?:>[ \t]?)*\[[^\]]+\]:[ \t]*)(<?)(\/[^>\s]+)(>?)([ \t]*.*)$/;

interface FenceState {
  char: "`" | "~" | null;
  len: number;
  quoteDepth: number;
}

function localizeInternalHref(href: string, locale: Locale): string {
  if (!href.startsWith("/") || href.startsWith("//") || !isPublicRoute(href)) return href;
  const match = INTERNAL_HREF_PARTS.exec(href);
  const path = match?.[1] ?? href;
  const suffix = match?.[2] ?? "";
  return `${sitePath(canonicalPath(path), locale)}${suffix}`;
}

function stripBlockquotePrefix(line: string): { stripped: string; quoteDepth: number } {
  const match = BLOCKQUOTE_PREFIX_PATTERN.exec(line);
  if (!match) return { stripped: line, quoteDepth: 0 };
  let quoteDepth = 0;
  for (const ch of match[0]) {
    if (ch === ">") quoteDepth += 1;
  }
  return { stripped: line.slice(match[0].length), quoteDepth };
}

function advanceFenceState(line: string, state: FenceState): { next: FenceState; fenced: boolean } {
  const { stripped, quoteDepth } = stripBlockquotePrefix(line);
  if (state.char !== null) {
    // Leaving a blockquote terminates any code fence opened inside it.
    if (quoteDepth < state.quoteDepth) {
      const reopened = advanceFenceState(line, { char: null, len: 0, quoteDepth: 0 });
      return reopened;
    }
    const match = FENCE_OPEN_PATTERN.exec(stripped);
    if (match?.[1]) {
      const marker = match[1];
      const ch = marker[0] as "`" | "~";
      const rest = stripped.slice(match[0].length).trim();
      if (ch === state.char && marker.length >= state.len && rest.length === 0) {
        return { next: { char: null, len: 0, quoteDepth: 0 }, fenced: true };
      }
    }
    return { next: state, fenced: true };
  }

  const match = FENCE_OPEN_PATTERN.exec(stripped);
  if (!match?.[1]) return { next: state, fenced: false };
  const marker = match[1];
  const ch = marker[0] as "`" | "~";
  return { next: { char: ch, len: marker.length, quoteDepth }, fenced: true };
}

/** Whether the line immediately following a `\n` at `newlinePos` is blank (or empty blockquote `>`). */
function isParagraphBreak(text: string, newlinePos: number): boolean {
  let pos = newlinePos + 1;
  while (pos < text.length) {
    const ch = text[pos];
    if (ch === " " || ch === "\t" || ch === ">") {
      pos += 1;
      continue;
    }
    return ch === "\n" || ch === "\r";
  }
  return true;
}

function scanCodeSpanEnd(text: string, start: number): number {
  let len = 0;
  while (start + len < text.length && text[start + len] === "`") {
    len += 1;
  }
  let pos = start + len;
  while (pos < text.length) {
    if (text[pos] === "\n" && isParagraphBreak(text, pos)) {
      return start + len;
    }
    if (text[pos] !== "`") {
      pos += 1;
      continue;
    }
    let closeLen = 0;
    while (pos + closeLen < text.length && text[pos + closeLen] === "`") {
      closeLen += 1;
    }
    if (closeLen === len) return pos + closeLen;
    pos += closeLen;
  }
  return start + len;
}

function scanLinkLabelEnd(text: string, openBracket: number): number {
  let i = openBracket + 1;
  let depth = 1;
  while (i < text.length) {
    const ch = text[i];
    if (ch === "\n" && isParagraphBreak(text, i)) return -1;
    if (ch === "\\" && i + 1 < text.length) {
      i += 2;
      continue;
    }
    if (ch === "`") {
      i = scanCodeSpanEnd(text, i);
      continue;
    }
    if (ch === "[") {
      depth += 1;
    } else if (ch === "]") {
      depth -= 1;
      if (depth === 0) return i;
    }
    i += 1;
  }
  return -1;
}

function scanLinkDestEnd(text: string, openParen: number): number {
  let i = openParen + 1;
  let depth = 1;
  let quote: '"' | "'" | null = null;
  while (i < text.length) {
    const ch = text[i];
    if (ch === "\n" && isParagraphBreak(text, i)) return -1;
    if (ch === "\\" && i + 1 < text.length) {
      i += 2;
      continue;
    }
    if (quote !== null) {
      if (ch === quote) quote = null;
      i += 1;
      continue;
    }
    if (ch === '"' || ch === "'") {
      quote = ch;
    } else if (ch === "(") {
      depth += 1;
    } else if (ch === ")") {
      depth -= 1;
      if (depth === 0) return i;
    }
    i += 1;
  }
  return -1;
}

function rewriteLinkDestination(rawInner: string, locale: Locale): string {
  const match = LINK_DEST_PARTS.exec(rawInner);
  if (!match) return rawInner;
  const [, lead = "", openAngle = "", dest = "", closeAngle = "", tail = ""] = match;
  if ((openAngle === "<") !== (closeAngle === ">")) return rawInner;
  return `${lead}${openAngle}${localizeInternalHref(dest, locale)}${closeAngle}${tail}`;
}

function localizeProseBlock(block: string, locale: Locale): string {
  let out = "";
  let i = 0;

  while (i < block.length) {
    if (i === 0 || block[i - 1] === "\n") {
      const lineEnd = block.indexOf("\n", i);
      const end = lineEnd === -1 ? block.length : lineEnd;
      const line = block.slice(i, end);
      const refMatch = REF_DEF_PATTERN.exec(line);
      if (refMatch) {
        const [, prefix = "", openAngle = "", dest = "", closeAngle = "", tail = ""] = refMatch;
        if ((openAngle === "<") === (closeAngle === ">")) {
          out += `${prefix}${openAngle}${localizeInternalHref(dest, locale)}${closeAngle}${tail}`;
          i = end;
          continue;
        }
      }
    }

    const ch = block[i];
    if (ch === "\\" && i + 1 < block.length) {
      out += block.slice(i, i + 2);
      i += 2;
      continue;
    }
    if (ch === "`") {
      const end = scanCodeSpanEnd(block, i);
      out += block.slice(i, end);
      i = end;
      continue;
    }
    if (ch === "!" && block[i + 1] === "[") {
      const labelEnd = scanLinkLabelEnd(block, i + 1);
      if (labelEnd !== -1 && block[labelEnd + 1] === "(") {
        const destEnd = scanLinkDestEnd(block, labelEnd + 1);
        if (destEnd !== -1) {
          out += block.slice(i, destEnd + 1);
          i = destEnd + 1;
          continue;
        }
      }
      out += "![";
      i += 2;
      continue;
    }
    if (ch === "[") {
      const labelEnd = scanLinkLabelEnd(block, i);
      if (labelEnd !== -1 && block[labelEnd + 1] === "(") {
        const destEnd = scanLinkDestEnd(block, labelEnd + 1);
        if (destEnd !== -1) {
          const label = block.slice(i + 1, labelEnd);
          const inner = block.slice(labelEnd + 2, destEnd);
          out += `[${label}](${rewriteLinkDestination(inner, locale)})`;
          i = destEnd + 1;
          continue;
        }
      }
    }
    out += ch;
    i += 1;
  }

  return out;
}

/**
 * Localizes internal public-route Markdown link destinations using `sitePath` across complete
 * paragraphs (including wrapped labels and blockquote continuations) while preserving external
 * URLs, asset paths, image tags, inline code spans, and fenced code blocks.
 */
export function localizeMarkdownLinks(markdown: string, locale: Locale): string {
  const lines = markdown.split("\n");
  const output: string[] = [];
  let proseLines: string[] = [];
  let fence: FenceState = { char: null, len: 0, quoteDepth: 0 };

  function flushProse() {
    if (proseLines.length === 0) return;
    output.push(localizeProseBlock(proseLines.join("\n"), locale));
    proseLines = [];
  }

  for (const line of lines) {
    const { next, fenced } = advanceFenceState(line, fence);
    fence = next;
    if (fenced) {
      flushProse();
      output.push(line);
      continue;
    }
    proseLines.push(line);
  }
  flushProse();

  return output.join("\n");
}
