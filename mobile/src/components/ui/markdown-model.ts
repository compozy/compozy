import { lexer, type Token, type Tokens } from "marked";

import { isOpenableLink } from "@/lib/links";

/** Inline content of agent markdown, reduced to what the phone renders. */
export type MarkdownInline =
  | { type: "text"; text: string }
  | { type: "strong"; children: MarkdownInline[] }
  | { type: "em"; children: MarkdownInline[] }
  | { type: "del"; children: MarkdownInline[] }
  | { type: "code"; text: string }
  | { type: "link"; href: string; children: MarkdownInline[] }
  | { type: "break" };

/** Block content of agent markdown. Raw HTML becomes preformatted code. */
export type MarkdownBlock =
  | { type: "heading"; level: number; children: MarkdownInline[] }
  | { type: "paragraph"; children: MarkdownInline[] }
  | { type: "code"; code: string; language?: string }
  | { type: "list"; ordered: boolean; start: number; items: MarkdownListItem[] }
  | { type: "quote"; children: MarkdownBlock[] }
  | { type: "table"; columns: MarkdownColumn[]; rows: MarkdownInline[][][] }
  | { type: "rule" };

export interface MarkdownColumn {
  align: "left" | "center" | "right";
  header: MarkdownInline[];
}

export interface MarkdownListItem {
  /** Set on task list items (`- [x]`). */
  checked?: boolean;
  blocks: MarkdownBlock[];
}

const ENTITIES: Record<string, string> = {
  "&amp;": "&",
  "&lt;": "<",
  "&gt;": ">",
  "&quot;": '"',
  "&#39;": "'",
};

function decode(text: string): string {
  return text.replace(/&(?:amp|lt|gt|quot|#39);/g, entity => ENTITIES[entity] ?? entity);
}

/** A line end inside a paragraph is a space, as in a browser. A row of an unreadable table stays. */
const SOFT_BREAK = /[ \t]*\n(?!\s*\|)[ \t]*/g;

function prose(text: string): string {
  return decode(text).replace(SOFT_BREAK, " ");
}

function toInline(tokens: Token[] | undefined): MarkdownInline[] {
  if (!tokens) return [];
  const out: MarkdownInline[] = [];
  for (const token of tokens) {
    switch (token.type) {
      case "strong":
        out.push({ type: "strong", children: toInline((token as Tokens.Strong).tokens) });
        break;
      case "em":
        out.push({ type: "em", children: toInline((token as Tokens.Em).tokens) });
        break;
      case "del":
        out.push({ type: "del", children: toInline((token as Tokens.Del).tokens) });
        break;
      case "codespan":
        // Entities inside code are literal text.
        out.push({ type: "code", text: (token as Tokens.Codespan).text });
        break;
      case "link": {
        const link = token as Tokens.Link;
        const children = toInline(link.tokens);
        // An agent links to files of the computer. The phone cannot open them, so they are names.
        if (isOpenableLink(link.href)) out.push({ type: "link", href: link.href, children });
        else out.push({ type: "code", text: inlineText(children) || link.href });
        break;
      }
      case "br":
        out.push({ type: "break" });
        break;
      case "checkbox":
        // The list item carries the checked state.
        break;
      case "text": {
        const text = token as Tokens.Text;
        if (text.tokens && text.tokens.length > 0) out.push(...toInline(text.tokens));
        else out.push({ type: "text", text: prose(text.text) });
        break;
      }
      case "image": {
        // The phone does not load remote images from agent text. It shows the alt text.
        const image = token as Tokens.Image;
        out.push({ type: "text", text: image.text });
        break;
      }
      default:
        out.push({
          type: "text",
          text: decode("text" in token && typeof token.text === "string" ? token.text : token.raw),
        });
    }
  }
  return out;
}

function toBlocks(tokens: Token[]): MarkdownBlock[] {
  const out: MarkdownBlock[] = [];
  for (const token of tokens) {
    switch (token.type) {
      case "space":
      case "def":
      case "checkbox":
        break;
      case "heading": {
        const heading = token as Tokens.Heading;
        out.push({ type: "heading", level: heading.depth, children: toInline(heading.tokens) });
        break;
      }
      case "paragraph":
        out.push({ type: "paragraph", children: toInline((token as Tokens.Paragraph).tokens) });
        break;
      case "text": {
        // Tight list items hold block-level text tokens.
        const text = token as Tokens.Text;
        out.push({
          type: "paragraph",
          children: text.tokens
            ? toInline(text.tokens)
            : [{ type: "text", text: prose(text.text) }],
        });
        break;
      }
      case "code": {
        const code = token as Tokens.Code;
        out.push({ type: "code", code: code.text, ...(code.lang ? { language: code.lang } : {}) });
        break;
      }
      case "list": {
        const list = token as Tokens.List;
        out.push({
          type: "list",
          ordered: list.ordered,
          start: typeof list.start === "number" ? list.start : 1,
          items: list.items.map(item => ({
            ...(item.task ? { checked: item.checked === true } : {}),
            blocks: toBlocks(item.tokens),
          })),
        });
        break;
      }
      case "blockquote":
        out.push({ type: "quote", children: toBlocks((token as Tokens.Blockquote).tokens) });
        break;
      case "table": {
        const table = token as Tokens.Table;
        out.push({
          type: "table",
          columns: table.header.map(cell => ({
            align: cell.align ?? "left",
            header: toInline(cell.tokens),
          })),
          rows: table.rows.map(row => row.map(cell => toInline(cell.tokens))),
        });
        break;
      }
      case "hr":
        out.push({ type: "rule" });
        break;
      default:
        // Raw HTML and unknown blocks keep their source text so nothing is lost.
        out.push({ type: "code", code: token.raw.trimEnd() });
    }
  }
  return out;
}

/** The visible text of inline content, without its marks. */
export function inlineText(nodes: MarkdownInline[]): string {
  return nodes
    .map(node => {
      if (node.type === "break") return "\n";
      return "children" in node ? inlineText(node.children) : node.text;
    })
    .join("");
}

/** Parses GitHub-flavored markdown into the block model that `Markdown` renders. */
export function parseMarkdown(source: string): MarkdownBlock[] {
  return toBlocks(lexer(source, { gfm: true }));
}

/** The parse of a text that can grow, such as a reply that streams. */
export interface MarkdownParse {
  source: string;
  blocks: MarkdownBlock[];
  /** More text cannot change this start of `source`, which gives the first `finishedBlocks`. */
  finishedLength: number;
  finishedBlocks: number;
}

/** An open `<a ` tag changes the links of later blocks. The lexer replaces each `\r`. */
const CONNECTS_BLOCKS = /\r|<a /i;
const ENDS_WITH_BLANK_LINE = /\n[ \t]*\n$/;
/** The next line with text, up to its end. A part of a line can still become a list item. */
const COMPLETE_LINE = /[ \t\n]*[^ \t\n][^\n]*\n/y;

/**
 * Counts the tokens that more text cannot change. A blank line ends the last one, and the line
 * after it is complete, so that line does not continue a list. Raw HTML can hold blank lines, so
 * nothing is finished from there on.
 */
function finishedTokens(tokens: readonly Token[], source: string) {
  const finished = { count: 0, length: 0 };
  let length = 0;
  for (const [index, { type, raw }] of tokens.entries()) {
    // The lexer can add a line end to a token that it joins, so the position must be proved.
    if (type === "html" || !source.startsWith(raw, length)) break;
    length += raw.length;
    if (!ENDS_WITH_BLANK_LINE.test(raw)) continue;
    COMPLETE_LINE.lastIndex = length;
    if (!COMPLETE_LINE.test(source)) break;
    finished.count = index + 1;
    finished.length = length;
  }
  return finished;
}

/**
 * Gives the same blocks as `parseMarkdown(source)`. When `source` extends the text of `previous`,
 * the finished blocks stay the same objects and the lexer reads only the text after them.
 */
export function growMarkdown(previous: MarkdownParse | null, source: string): MarkdownParse {
  const start = previous && source.startsWith(previous.source) ? previous.finishedLength : 0;
  const tail = source.slice(start);
  const whole = (blocks: MarkdownBlock[]) => ({
    source,
    blocks,
    finishedLength: 0,
    finishedBlocks: 0,
  });
  if (CONNECTS_BLOCKS.test(tail)) return whole(parseMarkdown(source));
  const tokens = lexer(tail, { gfm: true });
  // A definition gives an address to the references of every block.
  if (Object.keys(tokens.links).length > 0) {
    return whole(start === 0 ? toBlocks(tokens) : parseMarkdown(source));
  }

  const { count, length } = finishedTokens(tokens, tail);
  const finished = [
    ...(previous && start > 0 ? previous.blocks.slice(0, previous.finishedBlocks) : []),
    ...toBlocks(tokens.slice(0, count)),
  ];
  return {
    source,
    blocks: [...finished, ...toBlocks(tokens.slice(count))],
    finishedLength: start + length,
    finishedBlocks: finished.length,
  };
}

function blockText(block: MarkdownBlock): string {
  switch (block.type) {
    case "heading":
    case "paragraph":
      return inlineText(block.children);
    case "code":
      return block.code;
    case "list":
      return block.items.map(item => blocksText(item.blocks)).join(" ");
    case "quote":
      return blocksText(block.children);
    case "table":
      return [block.columns.map(column => column.header), ...block.rows]
        .flatMap(cells => cells.map(inlineText))
        .join(" ");
    case "rule":
      return "";
  }
}

function blocksText(blocks: MarkdownBlock[]): string {
  return blocks.map(blockText).join(" ");
}

/** Markdown as one line of plain text, for a preview. */
export function markdownText(source: string): string {
  return blocksText(parseMarkdown(source)).replace(/\s+/g, " ").trim();
}
