import type { Locale } from "@compozy/i18n";
import { remark } from "remark";
import remarkGfm from "remark-gfm";
import { canonicalPath } from "@/lib/site-config";
import { isPublicRoute, sitePath } from "@/lib/site-locale";

const markdownParser = remark().use(remarkGfm);
const INTERNAL_HREF_PARTS = /^([^?#]*)(.*)$/;
const LINK_DEST_PARTS =
  /^([ \t]*(?:\r?\n(?:[ \t]*>[ \t]?)*[ \t]*)?)(?:<((?:\\.|[^\\>\r\n])*)>|([^\s]+))([\s\S]*)$/;
const DEF_DEST_PARTS =
  /^(\[[^\]\\]*(?:\\.[^\]\\]*)*\]:[ \t]*(?:\r?\n(?:[ \t]*>[ \t]?)*[ \t]*)?)(?:<((?:\\.|[^\\>\r\n])*)>|([^\s]+))([\s\S]*)$/;

interface MdastNode {
  type: string;
  url?: string;
  children?: readonly MdastNode[];
  position?: {
    start?: { offset?: number };
    end?: { offset?: number };
  };
}

interface TextEdit {
  start: number;
  end: number;
  replacement: string;
}

function localizeInternalHref(href: string, locale: Locale): string {
  if (!href.startsWith("/") || href.startsWith("//") || !isPublicRoute(href)) return href;
  const match = href.match(INTERNAL_HREF_PARTS);
  const path = match?.[1] ?? href;
  const suffix = match?.[2] ?? "";
  return `${sitePath(canonicalPath(path), locale)}${suffix}`;
}

function serializeDestination(url: string, angleBracketed: boolean): string {
  if (angleBracketed || /[\s<>]/.test(url)) {
    return `<${url.replace(/[\\<>]/g, ch => `\\${ch}`)}>`;
  }
  return url.replace(/[\\()]/g, ch => `\\${ch}`);
}

function buildDefinitionEdit(
  markdown: string,
  start: number,
  end: number,
  localized: string
): TextEdit | null {
  const raw = markdown.slice(start, end);
  const match = raw.match(DEF_DEST_PARTS);
  if (!match) return null;
  const [, prefix = "", angleDest, bareDest] = match;
  const rawDest = angleDest !== undefined ? `<${angleDest}>` : bareDest;
  if (!rawDest) return null;
  const destStart = start + prefix.length;
  return {
    start: destStart,
    end: destStart + rawDest.length,
    replacement: serializeDestination(localized, angleDest !== undefined),
  };
}

function buildInlineLinkEdit(
  markdown: string,
  node: MdastNode,
  start: number,
  end: number,
  localized: string
): TextEdit | null {
  const raw = markdown.slice(start, end);
  if (!raw.startsWith("[") || !raw.endsWith(")")) return null;

  const lastChild = node.children?.[node.children.length - 1];
  const lastChildEnd = lastChild?.position?.end?.offset;
  const searchFrom =
    typeof lastChildEnd === "number" && lastChildEnd >= start && lastChildEnd < end
      ? lastChildEnd
      : start + 1;
  const sepIndex = markdown.indexOf("](", searchFrom);
  if (sepIndex === -1 || sepIndex >= end) return null;

  const innerStart = sepIndex + 2;
  const inner = markdown.slice(innerStart, end - 1);
  const match = inner.match(LINK_DEST_PARTS);
  if (!match) return null;
  const [, lead = "", angleDest, bareDest] = match;
  const rawDest = angleDest !== undefined ? `<${angleDest}>` : bareDest;
  if (!rawDest) return null;
  const destStart = innerStart + lead.length;
  return {
    start: destStart,
    end: destStart + rawDest.length,
    replacement: serializeDestination(localized, angleDest !== undefined),
  };
}

function buildLinkEdit(markdown: string, node: MdastNode, locale: Locale): TextEdit | null {
  const url = node.url;
  if (typeof url !== "string") return null;
  const localized = localizeInternalHref(url, locale);
  if (localized === url) return null;

  const start = node.position?.start?.offset;
  const end = node.position?.end?.offset;
  if (typeof start !== "number" || typeof end !== "number" || end <= start) return null;

  return node.type === "definition"
    ? buildDefinitionEdit(markdown, start, end, localized)
    : buildInlineLinkEdit(markdown, node, start, end, localized);
}

/**
 * Localizes internal public-route Markdown link destinations using `sitePath` via `remark` +
 * `remark-gfm` AST byte offsets, preserving original formatting, external URLs, asset paths,
 * images, inline code spans, and fenced/indented code blocks across all CommonMark block forms.
 */
export function localizeMarkdownLinks(markdown: string, locale: Locale): string {
  if (!markdown.includes("/")) return markdown;

  const tree = markdownParser.parse(markdown) as unknown as MdastNode;
  const edits: TextEdit[] = [];
  const stack: MdastNode[] = [tree];

  while (stack.length > 0) {
    const node = stack.pop();
    if (!node) continue;
    if (node.type === "link" || node.type === "definition") {
      const edit = buildLinkEdit(markdown, node, locale);
      if (edit) edits.push(edit);
      continue;
    }
    if (node.children) {
      for (const child of node.children) {
        stack.push(child);
      }
    }
  }

  if (edits.length === 0) return markdown;
  edits.sort((left, right) => right.start - left.start);

  let result = markdown;
  let lastStart = Number.POSITIVE_INFINITY;
  for (const edit of edits) {
    if (edit.end > lastStart) continue;
    result = result.slice(0, edit.start) + edit.replacement + result.slice(edit.end);
    lastStart = edit.start;
  }
  return result;
}
