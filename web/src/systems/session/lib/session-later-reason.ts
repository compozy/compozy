import { Lexer, type Token, type Tokens } from "marked";

// Reasons parse as GFM, the dialect the editor writes (`@tiptap/markdown` uses
// the same parser).
const REASON_LEXER_OPTIONS = { gfm: true } as const;

const LINE_BREAK_TAG = /^<br\s*\/?>$/i;

// A complete Markdown character reference: Markdown, unlike HTML, requires the
// final semicolon, so `&copy handling` stays literal.
const CHARACTER_REFERENCE = /&(?:#[0-9]{1,7}|#[xX][0-9a-fA-F]{1,6}|[A-Za-z][A-Za-z0-9]*);/g;

/**
 * Decodes complete character references (`&amp;`, `&#169;`) with the
 * browser's own table, one reference at a time so decoded text is never read
 * again. A detached `<textarea>` parses its content as RCDATA, so tags are
 * never interpreted, only references.
 */
function decodeCharacterReferences(text: string): string {
  if (!text.includes("&") || typeof document === "undefined") return text;
  const textarea = document.createElement("textarea");
  return text.replace(CHARACTER_REFERENCE, reference => {
    textarea.innerHTML = reference;
    return textarea.value;
  });
}

/**
 * The literal text of inline tokens: markup drops, link labels stay, prose
 * character references decode, and code spans and escapes stay as written.
 */
function inlinePlainText(tokens: readonly Token[] | undefined): string {
  return (tokens ?? [])
    .map(token => {
      switch (token.type) {
        case "codespan":
        case "escape":
          return token.text;
        case "br":
          return "\n";
        case "html":
          // Inline tags are markup; the text between them is read as usual. A
          // line-break tag still separates words.
          return LINE_BREAK_TAG.test(token.raw.trim()) ? "\n" : "";
        case "text":
          return "tokens" in token && token.tokens
            ? inlinePlainText(token.tokens)
            : decodeCharacterReferences(token.text);
        default:
          return "tokens" in token && token.tokens
            ? inlinePlainText(token.tokens)
            : "text" in token
              ? String(token.text)
              : token.raw;
      }
    })
    .join("");
}

/** Block tokens as plain lines: one per paragraph, list item, code line, or table row. */
function blockPlainLines(tokens: readonly Token[]): string[] {
  return tokens.flatMap(token => {
    switch (token.type) {
      case "space":
      case "hr":
        return [];
      case "list":
        return (token as Tokens.List).items.flatMap(item => blockPlainLines(item.tokens));
      case "blockquote":
        return blockPlainLines((token as Tokens.Blockquote).tokens);
      case "html":
        return [];
      case "code":
        return String(token.text).split("\n");
      case "table": {
        const table = token as Tokens.Table;
        return [table.header, ...table.rows].map(row =>
          row.map(cell => inlinePlainText(cell.tokens)).join(" · ")
        );
      }
      default:
        return "tokens" in token && token.tokens
          ? inlinePlainText(token.tokens).split("\n")
          : [token.raw];
    }
  });
}

/**
 * The lines of a Markdown Later reason as plain text, read through a GFM
 * parser: markup (including raw HTML) drops; link labels, code spans, escaped characters, and code
 * lines stay literal; empty lines go. The stored reason is never rewritten.
 */
export function laterReasonLines(reason: string): string[] {
  return blockPlainLines(Lexer.lex(reason, REASON_LEXER_OPTIONS)).flatMap(line => {
    const collapsed = line.replace(/\s+/g, " ").trim();
    return collapsed === "" ? [] : [collapsed];
  });
}
