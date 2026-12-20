import * as m from "@compozy/i18n/messages/agent_editors";
import { getLocale, type Locale } from "@compozy/i18n";
/**
 * The small YAML subset SOUL.md and HEARTBEAT.md use: mappings, lists, plain or quoted scalars
 * and JSON flow values. There's no YAML library in `web`, and the forms only need this much.
 * Anything outside it reads as `null`, so a file the subset can't hold stays in Advanced, untouched.
 */
export type FrontmatterValue =
  | string
  | number
  | boolean
  | null
  | readonly FrontmatterValue[]
  | { readonly [key: string]: FrontmatterValue };

export type FrontmatterMap = { readonly [key: string]: FrontmatterValue };

interface Line {
  indent: number;
  text: string;
}

class Unsupported extends Error {}

function parseFlowList(text: string): FrontmatterValue[] {
  const inner = text.slice(1, -1).trim();
  if (inner === "") return [];
  return (inner.match(/(?:"(?:[^"\\]|\\.)*"|'[^']*'|[^,])+/g) ?? []).map(item =>
    parseScalar(item.trim())
  );
}

/** A whole number past what a JS number holds exactly would save back changed. */
function exactNumber(value: number) {
  return !Number.isInteger(value) || Number.isSafeInteger(value);
}

function parseJsonFlow(text: string): FrontmatterValue | undefined {
  try {
    return JSON.parse(text, (_key, item: unknown) => {
      if (typeof item === "number" && !exactNumber(item)) throw new Unsupported();
      return item;
    }) as FrontmatterValue;
  } catch (error) {
    if (error instanceof Unsupported) throw error;
    return undefined;
  }
}

/**
 * Plain scalars YAML reads as a null, a boolean or a number that this subset would take as text,
 * and so save back quoted, as a different value: `True`, `NULL`, `0x1F`, `1e3`, `.5`, `010`.
 */
const YAML_TYPED = [
  /^(?:Null|NULL|True|TRUE|False|FALSE)$/,
  /^[-+]?(?:\.\d+|\d+\.?\d*)(?:[eE][-+]?\d+)?$/,
  /^[-+]?\.(?:inf|Inf|INF)$/,
  /^\.(?:nan|NaN|NAN)$/,
  /^0o[0-7]+$|^0x[\da-fA-F]+$/,
  /^[-+]?\d[\d_]*(?:\.[\d_]*)?$/,
];

function parseScalar(text: string): FrontmatterValue {
  if (text === "" || text === "null" || text === "~") return null;
  if (text === "true") return true;
  if (text === "false") return false;
  // JSON is valid YAML flow, and is how the forms write nested values such as a source's `with`.
  if (/^[[{]/.test(text)) {
    const json = parseJsonFlow(text);
    if (json !== undefined) return json;
  }
  if (text.startsWith("[") && text.endsWith("]")) return parseFlowList(text);
  if (text.startsWith('"')) {
    try {
      return JSON.parse(text) as string;
    } catch {
      throw new Unsupported();
    }
  }
  if (text.startsWith("'")) {
    if (!text.endsWith("'") || text.length < 2) throw new Unsupported();
    return text.slice(1, -1).replaceAll("''", "'");
  }
  if (/^[[{|>&*!%@`]/.test(text) || / #/.test(text)) throw new Unsupported();
  if (/^-?\d+(\.\d+)?$/.test(text) && !/^-?0\d/.test(text)) {
    const value = Number(text);
    if (!exactNumber(value)) throw new Unsupported();
    return value;
  }
  if (YAML_TYPED.some(pattern => pattern.test(text))) throw new Unsupported();
  return text;
}

const KEY = /^([A-Za-z_][\w-]*):(?:\s+(.*))?$/;

function isListItem(text: string) {
  return text === "-" || text.startsWith("- ");
}

function parseBlock(lines: Line[], start: number, indent: number) {
  return isListItem(lines[start]?.text ?? "")
    ? parseList(lines, start, indent)
    : parseMap(lines, start, indent);
}

function parseMap(lines: Line[], start: number, indent: number) {
  // No prototype: keys such as `constructor` or `__proto__` are ordinary settings here.
  const map: Record<string, FrontmatterValue> = Object.create(null);
  let index = start;
  while (index < lines.length) {
    const line = lines[index]!;
    if (line.indent < indent) break;
    const match = line.indent === indent ? KEY.exec(line.text) : null;
    if (!match) throw new Unsupported();
    const key = match[1]!;
    if (Object.hasOwn(map, key)) throw new Unsupported();
    index += 1;
    if (match[2] !== undefined && match[2] !== "") {
      map[key] = parseScalar(match[2]);
      continue;
    }
    const next = lines[index];
    const nested =
      next !== undefined &&
      (next.indent > indent || (next.indent === indent && isListItem(next.text)));
    if (!nested) {
      map[key] = null;
      continue;
    }
    const block = parseBlock(lines, index, next.indent);
    map[key] = block.value;
    index = block.next;
  }
  return { value: map, next: index };
}

function parseList(lines: Line[], start: number, indent: number) {
  const list: FrontmatterValue[] = [];
  let index = start;
  while (index < lines.length) {
    const line = lines[index]!;
    if (line.indent !== indent || !isListItem(line.text)) break;
    const text = line.text.slice(1).trim();
    if (KEY.test(text)) {
      // `- key: value` opens a mapping whose keys line up with the first one.
      const inner = line.indent + (line.text.length - text.length);
      const rest = [...lines];
      rest[index] = { indent: inner, text };
      const block = parseMap(rest, index, inner);
      list.push(block.value);
      index = block.next;
      continue;
    }
    list.push(parseScalar(text));
    index += 1;
  }
  return { value: list, next: index };
}

function readLines(metadata: string): Line[] {
  const lines: Line[] = [];
  for (const raw of metadata.split("\n")) {
    const text = raw.trim();
    if (text === "") continue;
    // A comment would be dropped by the next save, so the form can't take this file.
    if (text.startsWith("#") || raw.includes("\t")) throw new Unsupported();
    lines.push({ indent: raw.length - raw.trimStart().length, text });
  }
  return lines;
}

/** The metadata mapping, or `null` when it leaves the supported subset. */
export function parseFrontmatter(metadata: string): FrontmatterMap | null {
  try {
    const lines = readLines(metadata);
    if (lines.length === 0) return {};
    const { value, next } = parseMap(lines, 0, lines[0]!.indent);
    return next === lines.length ? value : null;
  } catch (error) {
    if (error instanceof Unsupported) return null;
    throw error;
  }
}

export interface FrontmatterFile {
  /** `null` when the file has no frontmatter block. */
  metadata: string | null;
  body: string;
}

/** Splits a file on its `---` fences; an unterminated block reads as `null`. */
export function splitFrontmatter(source: string): FrontmatterFile | null {
  const text = source.replaceAll("\r\n", "\n");
  if (!text.startsWith("---\n")) return { metadata: null, body: text };
  const end = text.indexOf("\n---", 3);
  if (end < 0) return null;
  const after = text.slice(end + 4);
  if (after !== "" && !after.startsWith("\n")) return null;
  return { metadata: text.slice(4, end), body: after.replace(/^\n+/, "") };
}

/** Why a file opens in Advanced only. */
export type FileBlock =
  | "table"
  | "heading"
  | "quote"
  | "code"
  | "rule"
  | "html"
  | "settings"
  | "mistake";

const BODY_BLOCKS: readonly (readonly [Exclude<FileBlock, "settings" | "mistake">, RegExp])[] = [
  ["code", /^\s*(```|~~~)/m],
  ["table", /^.*\|.*\n\s*\|?\s*:?-{2,}[\s:|-]*$/m],
  ["heading", /^#{1,6}\s/m],
  ["quote", /^\s*>/m],
  ["rule", /^\s*([-*_])(\s*\1){2,}\s*$/m],
  ["html", /^\s*<[a-zA-Z!/][^>]*>/m],
];

/** What `MarkdownEditor` holds: prose marks, lists and links. Anything else it would flatten. */
export function markdownBlock(body: string): FileBlock | null {
  return BODY_BLOCKS.find(([, pattern]) => pattern.test(body))?.[0] ?? null;
}

const BLOCK_NAME = (locale: Locale): Record<FileBlock, string> => ({
  get table() {
    return m.agent_editors_block_table({}, { locale });
  },
  get heading() {
    return m.agent_editors_block_heading({}, { locale });
  },
  get quote() {
    return m.agent_editors_block_quote({}, { locale });
  },
  get code() {
    return m.agent_editors_block_code({}, { locale });
  },
  get rule() {
    return m.agent_editors_block_rule({}, { locale });
  },
  get html() {
    return m.agent_editors_block_html({}, { locale });
  },
  get settings() {
    return m.agent_editors_block_settings({}, { locale });
  },
  get mistake() {
    return m.agent_editors_block_mistake({}, { locale });
  },
});

export function fileBlockCopy(block: FileBlock, locale: Locale = getLocale()) {
  if (block === "mistake") return m.agent_editors_file_mistake({}, { locale });
  return m.agent_editors_file_block({ block: BLOCK_NAME(locale)[block] }, { locale });
}

export interface FileDiagnostic {
  message: string;
  line?: number;
  severity?: string;
}

/** The first blocking diagnostic, with the server's file and field jargon taken out. */
export function fileProblem(
  diagnostics: readonly FileDiagnostic[] | null | undefined,
  locale: Locale = getLocale()
) {
  const first = diagnostics?.find(item => item.severity !== "warning" && item.severity !== "info");
  if (!first) return undefined;
  const text = first.message
    .replace(
      /(SOUL|HEARTBEAT)\.md( frontmatter)?( field)?/g,
      m.agent_editors_this_file({}, { locale })
    )
    .replace(/^./, letter => letter.toUpperCase());
  return first.line
    ? m.agent_editors_diagnostic_line(
        { line: first.line.toLocaleString(getLocale()), text },
        { locale }
      )
    : text;
}

function lineChanges(from: string, to: string, locale: Locale = getLocale()) {
  const before = new Set(from.split("\n").map(line => line.trim()));
  const after = new Set(to.split("\n").map(line => line.trim()));
  const changes: string[] = [];
  for (const line of after)
    if (line && !before.has(line)) changes.push(m.agent_editors_adds_line({ line }, { locale }));
  for (const line of before)
    if (line && !after.has(line)) changes.push(m.agent_editors_removes_line({ line }, { locale }));
  return changes;
}

/** Up to `limit` plain lines saying what one version changes against the other. */
export function describeChanges(from: string, to: string, limit = 2, locale: Locale = getLocale()) {
  const lines = lineChanges(from, to, locale);
  const shown = lines.slice(0, limit);
  return lines.length > limit
    ? [
        ...shown,
        m.agent_editors_more_lines(
          { count: (lines.length - limit).toLocaleString(getLocale()) },
          { locale }
        ),
      ]
    : shown;
}
