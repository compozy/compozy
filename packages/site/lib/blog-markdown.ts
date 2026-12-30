import { existsSync, readFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import type { Locale } from "@compozy/i18n";
import * as llm from "@compozy/i18n/messages/site_llm";
import * as meta from "@compozy/i18n/messages/site_meta";
import { authorByHandle, type Post } from "@/lib/blog";
import { expandMdxComponents } from "@/lib/mdx-llm-expand";
import { absoluteUrl, canonicalPath } from "@/lib/site-config";
import { isPublicRoute, sitePath } from "@/lib/site-locale";

const SITE_ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const FRONTMATTER_PATTERN = /^---\r?\n[\s\S]*?\r?\n---\r?\n?/;
const POSTS_PREFIX_PATTERN = /^posts\//;
const VALID_BLOG_SLUG = /^[a-z0-9-]+$/;
const FENCE_OPEN_PATTERN = /^[ \t]*(`{3,}|~{3,})/;
const INTERNAL_HREF_PARTS = /^([^?#]*)(.*)$/;
const LINK_DEST_PARTS = /^(\s*)(<?)([^\s>]+)(>?)([\s\S]*)$/;
const REF_DEF_PATTERN = /^([ \t]{0,3}\[[^\]]+\]:[ \t]*)(<?)(\/[^>\s]+)(>?)([ \t]*.*)$/;

function localizeInternalHref(href: string, locale: Locale): string {
  if (!href.startsWith("/") || href.startsWith("//") || !isPublicRoute(href)) return href;
  const match = INTERNAL_HREF_PARTS.exec(href);
  const path = match?.[1] ?? href;
  const suffix = match?.[2] ?? "";
  return `${sitePath(canonicalPath(path), locale)}${suffix}`;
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

function scanCodeSpanEnd(line: string, start: number): number {
  let len = 0;
  while (start + len < line.length && line[start + len] === "`") {
    len += 1;
  }
  let pos = start + len;
  while (pos < line.length) {
    if (line[pos] !== "`") {
      pos += 1;
      continue;
    }
    let closeLen = 0;
    while (pos + closeLen < line.length && line[pos + closeLen] === "`") {
      closeLen += 1;
    }
    if (closeLen === len) return pos + closeLen;
    pos += closeLen;
  }
  return start + len;
}

function scanLinkLabelEnd(line: string, openBracket: number): number {
  let i = openBracket + 1;
  let depth = 1;
  while (i < line.length) {
    const ch = line[i];
    if (ch === "\\" && i + 1 < line.length) {
      i += 2;
      continue;
    }
    if (ch === "`") {
      i = scanCodeSpanEnd(line, i);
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

function scanLinkDestEnd(line: string, openParen: number): number {
  let i = openParen + 1;
  let depth = 1;
  let quote: '"' | "'" | null = null;
  while (i < line.length) {
    const ch = line[i];
    if (ch === "\\" && i + 1 < line.length) {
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

function localizeLineLinks(line: string, locale: Locale): string {
  const refMatch = REF_DEF_PATTERN.exec(line);
  if (refMatch) {
    const [, prefix = "", openAngle = "", dest = "", closeAngle = "", tail = ""] = refMatch;
    if ((openAngle === "<") === (closeAngle === ">")) {
      return `${prefix}${openAngle}${localizeInternalHref(dest, locale)}${closeAngle}${tail}`;
    }
  }

  let out = "";
  let i = 0;
  while (i < line.length) {
    const ch = line[i];
    if (ch === "\\" && i + 1 < line.length) {
      out += line.slice(i, i + 2);
      i += 2;
      continue;
    }
    if (ch === "`") {
      const end = scanCodeSpanEnd(line, i);
      out += line.slice(i, end);
      i = end;
      continue;
    }
    if (ch === "!" && line[i + 1] === "[") {
      const labelEnd = scanLinkLabelEnd(line, i + 1);
      if (labelEnd !== -1 && line[labelEnd + 1] === "(") {
        const destEnd = scanLinkDestEnd(line, labelEnd + 1);
        if (destEnd !== -1) {
          out += line.slice(i, destEnd + 1);
          i = destEnd + 1;
          continue;
        }
      }
      out += "![";
      i += 2;
      continue;
    }
    if (ch === "[") {
      const labelEnd = scanLinkLabelEnd(line, i);
      if (labelEnd !== -1 && line[labelEnd + 1] === "(") {
        const destEnd = scanLinkDestEnd(line, labelEnd + 1);
        if (destEnd !== -1) {
          const label = line.slice(i + 1, labelEnd);
          const inner = line.slice(labelEnd + 2, destEnd);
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
 * Localizes internal public-route Markdown link destinations using `sitePath` while preserving
 * external URLs, asset paths, image tags, inline code spans, and fenced code blocks.
 */
export function localizeMarkdownLinks(markdown: string, locale: Locale): string {
  const lines = markdown.split("\n");
  let fenceChar: "`" | "~" | null = null;
  let fenceLen = 0;

  return lines
    .map(line => {
      const beforeFence = fenceChar;
      const updated = advanceFenceState(line, fenceChar, fenceLen);
      if (beforeFence !== null || updated.fenceChar !== null) {
        fenceChar = updated.fenceChar;
        fenceLen = updated.fenceLen;
        return line;
      }
      return localizeLineLinks(line, locale);
    })
    .join("\n");
}

function readBlogPostSource(slug: string, locale: Locale): string | null {
  if (!VALID_BLOG_SLUG.test(slug)) return null;
  const folder = locale === "pt-BR" ? "posts-pt-BR" : "posts";
  const filePath = resolve(SITE_ROOT, "content/blog", folder, `${slug}.mdx`);
  if (!existsSync(filePath)) return null;
  const raw = readFileSync(filePath, "utf8");
  return raw.replace(FRONTMATTER_PATTERN, "").trim();
}

/**
 * Formats a Velite blog post as clean standalone Markdown for `/llms.mdx/blog/[slug]/`, stripping
 * YAML frontmatter, expanding custom `<Callout>` blocks, and localizing internal public-route links.
 */
export function getBlogPostMarkdown(post: Post, locale: Locale = "en"): string | null {
  const slug = post.slug.replace(POSTS_PREFIX_PATTERN, "");
  const rawBody = readBlogPostSource(slug, locale);
  if (rawBody === null) return null;

  const author = authorByHandle(post.author, locale);
  const canonicalUrl = absoluteUrl(sitePath(canonicalPath(post.permalink), locale));
  const category =
    post.category === "engineering" ? meta.site_meta_engineering({}, { locale }) : "Runtime";
  const publishedDate = post.date.slice(0, 10);
  const updatedDate = post.updated?.slice(0, 10);

  const headerLines = [
    `# ${post.title}`,
    `URL: ${canonicalUrl}`,
    `${llm.site_llm_blog_meta_author({}, { locale })}: ${author?.name ?? post.author}`,
    `${llm.site_llm_blog_meta_category({}, { locale })}: ${category}`,
    meta.site_meta_published({ date: publishedDate }, { locale }),
  ];
  if (updatedDate && updatedDate !== publishedDate) {
    headerLines.push(`${llm.site_llm_blog_meta_updated({}, { locale })}: ${updatedDate}`);
  }

  const body = localizeMarkdownLinks(expandMdxComponents(rawBody, { locale }), locale);
  return [...headerLines, "", post.description, "", body].join("\n");
}
