import type { Locale } from "@compozy/i18n";
import * as docsUi from "@compozy/i18n/messages/docs_ui";
import * as llm from "@compozy/i18n/messages/site_llm";
import { curlEnvInstallCommand, curlPinnedInstallCommand } from "@/lib/release/install-commands";
import { FALLBACK_RELEASE_TAG } from "@/lib/release/release-fallback";
import { sitePath } from "@/lib/site-locale";

/**
 * Expands CompozyOS's custom MDX components into clean standard Markdown for `llms.mdx`,
 * `llms-full.txt`, and the docs copy button. Leaves literal JSX inside fenced code blocks intact
 * and returns plain Markdown without custom tags unchanged.
 */

const DYNAMIC_RELEASE_TAG = /<(?:CurrentReleaseTag|InstallCommand)\b/;
const CUSTOM_MDX_TAG =
  /<(?:CurrentReleaseTag|InstallCommand|PathGrid|PathCard|PathLink|GroupIndex|GroupRow|GuideGrid|GuideCard|RouteList|RouteRow|Workflow|WorkflowStep|Callout|OperatorNote)\b/;

const TARGET_TAGS = new Set([
  "CurrentReleaseTag",
  "InstallCommand",
  "PathGrid",
  "PathCard",
  "PathLink",
  "GroupIndex",
  "GroupRow",
  "GuideGrid",
  "GuideCard",
  "RouteList",
  "RouteRow",
  "Workflow",
  "WorkflowStep",
  "Callout",
  "OperatorNote",
]);

const WRAPPER_TAGS = new Set(["PathGrid", "GroupIndex", "GuideGrid", "RouteList"]);
const ATTR_PATTERN =
  /([a-zA-Z_][\w-]*)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|\{\s*"([^"]*)"\s*\}|\{\s*'([^']*)'\s*\}))?/g;
const OPEN_TAG_PATTERN = /^<([A-Z][A-Za-z0-9]*)(?=[\s/>])/;
const FENCE_OPEN_PATTERN = /^[ \t]*(`{3,}|~{3,})/;
const CRLF_PATTERN = /\r\n/g;
const WHITESPACE_PATTERN = /\s+/g;
const INDENT_ONLY_PATTERN = /^[ \t]*$/;
const EXCESS_NEWLINES_PATTERN = /\n{3,}/g;
const ADJACENT_SUBHEADING_PATTERN = /\n(### )/g;

export interface MdxExpandOptions {
  locale?: Locale;
  releaseTag?: string;
}

interface ParsedTag {
  name: string;
  attrs: Map<string, string>;
  selfClosing: boolean;
  start: number;
  openEnd: number;
  bodyStart: number;
  bodyEnd: number;
  closeEnd: number;
}

/** Whether the MDX text contains dynamic release tags that need the latest release tag. */
export function hasDynamicReleaseTags(source: string): boolean {
  return DYNAMIC_RELEASE_TAG.test(source);
}

function parseAttributes(raw: string): Map<string, string> {
  const attrs = new Map<string, string>();
  for (const match of raw.matchAll(ATTR_PATTERN)) {
    const key = match[1];
    if (!key) continue;
    const value = match[2] ?? match[3] ?? match[4] ?? match[5] ?? "";
    attrs.set(key, value);
  }
  return attrs;
}

function dedent(text: string): string {
  const lines = text.replace(CRLF_PATTERN, "\n").split("\n");
  let minIndent = Number.POSITIVE_INFINITY;
  for (const line of lines) {
    if (line.trim().length === 0) continue;
    const leading = line.length - line.trimStart().length;
    if (leading < minIndent) minIndent = leading;
  }
  const stripped =
    Number.isFinite(minIndent) && minIndent > 0
      ? lines.map(line => (line.trim().length === 0 ? "" : line.slice(minIndent)))
      : lines;
  return stripped.join("\n").trim();
}

function collapseWhitespace(text: string): string {
  return text.replace(WHITESPACE_PATTERN, " ").trim();
}

function localizeHref(href: string, locale: Locale): string {
  if (!href.startsWith("/") || href.startsWith("//")) return href;
  return sitePath(href, locale);
}

function formatBlockquote(heading: string, body: string): string {
  const cleanBody = body.trim();
  if (!cleanBody) return `> **${heading}**`;
  const lines = cleanBody.split("\n");
  const quoted = lines.map((line, index) => {
    if (index === 0) return `> **${heading}:** ${line}`;
    return line.length > 0 ? `> ${line}` : ">";
  });
  return quoted.join("\n");
}

function formatCardItem(attrs: Map<string, string>, locale: Locale): string {
  const href = attrs.get("href") ?? "";
  const title = collapseWhitespace(attrs.get("title") ?? "");
  const description = collapseWhitespace(attrs.get("description") ?? "");
  const label = collapseWhitespace(attrs.get("label") ?? "");
  const meta = collapseWhitespace(attrs.get("meta") ?? "");
  const qualifiers = [label, meta].filter(Boolean).join(" · ");
  const link = href ? `[${title || href}](${localizeHref(href, locale)})` : title;
  const suffix = qualifiers ? ` (${qualifiers})` : "";
  return description ? `- ${link}${suffix}: ${description}` : `- ${link}${suffix}`;
}

function findTagOpenEnd(source: string, start: number): number {
  let quote: '"' | "'" | null = null;
  let braceDepth = 0;
  for (let i = start; i < source.length; i += 1) {
    const ch = source[i];
    if (quote) {
      if (ch === "\\" && i + 1 < source.length) {
        i += 1;
      } else if (ch === quote) {
        quote = null;
      }
      continue;
    }
    if (ch === '"' || ch === "'") {
      quote = ch;
    } else if (ch === "{") {
      braceDepth += 1;
    } else if (ch === "}" && braceDepth > 0) {
      braceDepth -= 1;
    } else if (ch === ">" && braceDepth === 0) {
      return i + 1;
    }
  }
  return -1;
}

function advanceFenceState(
  line: string,
  fenceChar: "`" | "~" | null,
  fenceLen: number
): { fenceChar: "`" | "~" | null; fenceLen: number } {
  const match = FENCE_OPEN_PATTERN.exec(line);
  if (!match?.[1]) return { fenceChar, fenceLen };
  const marker = match[1];
  const ch = marker[0] as "`" | "~";
  if (fenceChar === null) {
    return { fenceChar: ch, fenceLen: marker.length };
  }
  const rest = line.slice(match[0].length).trim();
  if (ch === fenceChar && marker.length >= fenceLen && rest.length === 0) {
    return { fenceChar: null, fenceLen: 0 };
  }
  return { fenceChar, fenceLen };
}

function findMatchingClose(source: string, tagName: string, searchFrom: number): ParsedTag | null {
  const closeToken = `</${tagName}>`;
  let depth = 1;
  let fenceChar: "`" | "~" | null = null;
  let fenceLen = 0;
  let i = searchFrom;

  while (i < source.length) {
    const lineEnd = source.indexOf("\n", i);
    const nextLine = lineEnd === -1 ? source.length : lineEnd + 1;
    const line = source.slice(i, lineEnd === -1 ? source.length : lineEnd);
    const beforeFence = fenceChar;
    const updated = advanceFenceState(line, fenceChar, fenceLen);
    if (beforeFence !== null || updated.fenceChar !== null) {
      fenceChar = updated.fenceChar;
      fenceLen = updated.fenceLen;
      i = nextLine;
      continue;
    }

    let pos = i;
    while (pos < nextLine) {
      const lt = source.indexOf("<", pos);
      if (lt === -1 || lt >= nextLine) break;
      if (source.startsWith(closeToken, lt)) {
        depth -= 1;
        if (depth === 0) {
          return {
            name: tagName,
            attrs: new Map(),
            selfClosing: false,
            start: searchFrom,
            openEnd: searchFrom,
            bodyStart: searchFrom,
            bodyEnd: lt,
            closeEnd: lt + closeToken.length,
          };
        }
        pos = lt + closeToken.length;
        continue;
      }
      const nestedOpen = OPEN_TAG_PATTERN.exec(source.slice(lt));
      if (nestedOpen?.[1] === tagName) {
        const end = findTagOpenEnd(source, lt + 1);
        if (end !== -1) {
          const isSelfClosing = source.slice(lt, end).trimEnd().endsWith("/>");
          if (!isSelfClosing) depth += 1;
          pos = end;
          continue;
        }
      }
      pos = lt + 1;
    }
    i = nextLine;
  }

  return null;
}

function parseTagAt(source: string, start: number): ParsedTag | null {
  const openMatch = OPEN_TAG_PATTERN.exec(source.slice(start));
  const tagName = openMatch?.[1];
  if (!tagName || !TARGET_TAGS.has(tagName)) return null;
  const openEnd = findTagOpenEnd(source, start + 1);
  if (openEnd === -1) return null;

  const openText = source.slice(start, openEnd);
  const selfClosing = openText.trimEnd().endsWith("/>");
  const attrSlice = openText.slice(1 + tagName.length, selfClosing ? -2 : -1);
  const attrs = parseAttributes(attrSlice);

  if (selfClosing) {
    return {
      name: tagName,
      attrs,
      selfClosing: true,
      start,
      openEnd,
      bodyStart: openEnd,
      bodyEnd: openEnd,
      closeEnd: openEnd,
    };
  }

  const closed = findMatchingClose(source, tagName, openEnd);
  if (!closed) return null;
  return { ...closed, attrs, start };
}

function calloutHeading(attrs: Map<string, string>, locale: Locale): string {
  const explicit = collapseWhitespace(attrs.get("title") ?? attrs.get("eyebrow") ?? "");
  if (explicit) return explicit;
  const kind = (attrs.get("type") ?? attrs.get("tone") ?? "").toLowerCase();
  if (kind === "warn" || kind === "warning") return llm.site_llm_callout_warning({}, { locale });
  if (kind === "error" || kind === "destructive") {
    return llm.site_llm_callout_important({}, { locale });
  }
  return docsUi.docs_ui_note({}, { locale });
}

function renderWorkflow(body: string, context: { locale: Locale; releaseTag: string }): string {
  const steps: string[] = [];
  let cursor = 0;
  let stepNumber = 0;
  while (cursor < body.length) {
    const idx = body.indexOf("<WorkflowStep", cursor);
    if (idx === -1) break;
    const tag = parseTagAt(body, idx);
    if (!tag) {
      cursor = idx + 1;
      continue;
    }
    stepNumber += 1;
    const title = collapseWhitespace(tag.attrs.get("title") ?? "");
    const inner = expandChunk(dedent(body.slice(tag.bodyStart, tag.bodyEnd)), context);
    steps.push([`### ${stepNumber}. ${title}`, inner].filter(Boolean).join("\n\n"));
    cursor = tag.closeEnd;
  }
  return steps.length > 0 ? steps.join("\n\n") : expandChunk(dedent(body), context);
}

function renderTag(
  tag: ParsedTag,
  source: string,
  context: { locale: Locale; releaseTag: string }
): string {
  const { locale, releaseTag } = context;
  const rawBody = source.slice(tag.bodyStart, tag.bodyEnd);

  switch (tag.name) {
    case "CurrentReleaseTag":
      return `\`${releaseTag}\``;
    case "InstallCommand": {
      const method = tag.attrs.get("method");
      if (method === "curl-pinned") {
        return `\`\`\`bash\n${curlPinnedInstallCommand(releaseTag)}\n\`\`\``;
      }
      if (method === "curl-env") {
        return `\`\`\`bash\n${curlEnvInstallCommand(releaseTag)}\n\`\`\``;
      }
      return source.slice(tag.start, tag.closeEnd);
    }
    case "GuideCard":
    case "RouteRow":
      return formatCardItem(tag.attrs, locale);
    case "PathLink": {
      const href = tag.attrs.get("href") ?? "";
      const text = collapseWhitespace(expandChunk(rawBody, context));
      return href ? `- [${text || href}](${localizeHref(href, locale)})` : `- ${text}`;
    }
    case "PathCard": {
      const title = collapseWhitespace(tag.attrs.get("title") ?? "");
      const label = collapseWhitespace(tag.attrs.get("label") ?? "");
      const description = collapseWhitespace(tag.attrs.get("description") ?? "");
      const children = expandChunk(dedent(rawBody), context).trim();
      const heading = label ? `### ${title} (${label})` : `### ${title}`;
      return [heading, description, children].filter(Boolean).join("\n\n");
    }
    case "GroupRow": {
      const name = collapseWhitespace(tag.attrs.get("name") ?? "");
      const body = collapseWhitespace(expandChunk(dedent(rawBody), context));
      return name ? `- **${name}**: ${body}` : `- ${body}`;
    }
    case "Workflow":
      return renderWorkflow(rawBody, context);
    case "WorkflowStep": {
      const title = collapseWhitespace(tag.attrs.get("title") ?? "");
      const inner = expandChunk(dedent(rawBody), context);
      return [`### ${title}`, inner].filter(Boolean).join("\n\n");
    }
    case "Callout": {
      const inner = expandChunk(dedent(rawBody), context);
      return formatBlockquote(calloutHeading(tag.attrs, locale), inner);
    }
    case "OperatorNote": {
      const label =
        collapseWhitespace(tag.attrs.get("label") ?? "") || docsUi.docs_ui_note({}, { locale });
      const inner = expandChunk(dedent(rawBody), context);
      return formatBlockquote(label, inner);
    }
    default:
      if (WRAPPER_TAGS.has(tag.name)) {
        const inner = expandChunk(dedent(rawBody), context).trim();
        const spaced =
          tag.name === "PathGrid" ? inner.replace(ADJACENT_SUBHEADING_PATTERN, "\n\n$1") : inner;
        return spaced.replace(EXCESS_NEWLINES_PATTERN, "\n\n");
      }
      return rawBody;
  }
}

function expandChunk(source: string, context: { locale: Locale; releaseTag: string }): string {
  if (!CUSTOM_MDX_TAG.test(source)) return source;

  let out = "";
  let i = 0;
  let fenceChar: "`" | "~" | null = null;
  let fenceLen = 0;

  while (i < source.length) {
    const lineEnd = source.indexOf("\n", i);
    const nextLine = lineEnd === -1 ? source.length : lineEnd + 1;
    const line = source.slice(i, lineEnd === -1 ? source.length : lineEnd);

    const beforeFence = fenceChar;
    const updated = advanceFenceState(line, fenceChar, fenceLen);
    if (beforeFence !== null || updated.fenceChar !== null) {
      fenceChar = updated.fenceChar;
      fenceLen = updated.fenceLen;
      out += source.slice(i, nextLine);
      i = nextLine;
      continue;
    }

    let pos = i;
    let jumpedPastLine = false;
    while (pos < nextLine) {
      const lt = source.indexOf("<", pos);
      if (lt === -1 || lt >= nextLine) {
        out += source.slice(pos, nextLine);
        break;
      }
      const tag = parseTagAt(source, lt);
      if (!tag) {
        out += source.slice(pos, lt + 1);
        pos = lt + 1;
        continue;
      }
      // Drop block-only indentation right before a block tag on its own line.
      const leading = source.slice(pos, lt);
      const isLinePrefix = pos === i && INDENT_ONLY_PATTERN.test(leading);
      out += isLinePrefix && tag.name !== "CurrentReleaseTag" ? "" : leading;
      out += renderTag(tag, source, context);
      if (tag.closeEnd > nextLine) {
        i = tag.closeEnd;
        jumpedPastLine = true;
        break;
      }
      pos = tag.closeEnd;
    }
    if (!jumpedPastLine) i = nextLine;
  }

  return out;
}

/**
 * Expands CompozyOS custom MDX components in `source` into standard Markdown.
 * Returns `source` untouched when no custom MDX component tags are present.
 */
export function expandMdxComponents(source: string, options: MdxExpandOptions = {}): string {
  if (!CUSTOM_MDX_TAG.test(source)) return source;
  const locale = options.locale ?? "en";
  const releaseTag = options.releaseTag ?? FALLBACK_RELEASE_TAG;
  return expandChunk(source, { locale, releaseTag }).replace(EXCESS_NEWLINES_PATTERN, "\n\n");
}
