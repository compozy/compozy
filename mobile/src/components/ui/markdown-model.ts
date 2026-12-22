import { lexer, type Token, type Tokens } from "marked";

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
        out.push({ type: "link", href: link.href, children: toInline(link.tokens) });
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
