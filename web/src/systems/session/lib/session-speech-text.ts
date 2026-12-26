import remarkGfm from "remark-gfm";
import remarkParse from "remark-parse";
import { unified } from "unified";

import type { SpeechSegment } from "./session-speech-types";
import { isRecord } from "./timeline-message-parts";

const parser = unified().use(remarkParse).use(remarkGfm);
const MAX_SEGMENT = 600;
const MAX_RESPONSE = 100_000;
interface SpeechNode {
  type: string;
  value?: string;
  children?: readonly SpeechNode[];
}
const inline = new Set([
  "paragraph",
  "heading",
  "emphasis",
  "strong",
  "delete",
  "link",
  "linkReference",
]);
const blocks = new Set([
  "root",
  "list",
  "listItem",
  "blockquote",
  "table",
  "tableRow",
  "tableCell",
]);
function prose(node: SpeechNode): string {
  if (node.type === "text" || node.type === "inlineCode") {
    return (node.value ?? "").replace(/\b(?:[a-z][a-z0-9+.-]*:\/\/|www\.)[^\s<>()]+/gi, "");
  }
  if (node.type === "break") return " ";
  if (inline.has(node.type)) return (node.children ?? []).map(prose).join("");
  if (blocks.has(node.type))
    return (node.children ?? [])
      .map(prose)
      .filter(Boolean)
      .join(node.type === "root" ? "\n\n" : " ");
  return "";
}

/** Only typed, visible assistant text is passed to this extractor by the message action. */
export function extractSpeechText(content: unknown): string {
  const parts =
    typeof content === "string"
      ? [content]
      : Array.isArray(content)
        ? content.flatMap((part: unknown) => {
            if (!isRecord(part) || part.type !== "text" || typeof part.text !== "string") return [];
            const provider = isRecord(part.providerMetadata)
              ? part.providerMetadata.compozy
              : undefined;
            if (part.parentToolCallId || (isRecord(provider) && provider.parentToolCallId))
              return [];
            return [part.text];
          })
        : [];
  return parts
    .map(part => prose(parser.parse(part)).trim())
    .filter(Boolean)
    .join("\n\n");
}

/** Preserve Unicode codepoints and original order, preferring sentence boundaries. */
export function segmentSpeechText(text: string, locale: string): SpeechSegment[] {
  if ([...text].length > MAX_RESPONSE) throw new RangeError("Speech response exceeds limit");
  const sentences =
    typeof Intl.Segmenter === "function"
      ? Array.from(
          new Intl.Segmenter(locale, { granularity: "sentence" }).segment(text),
          item => item.segment
        )
      : [text];
  const segments: SpeechSegment[] = [];
  for (const sentence of sentences) {
    const points = Array.from(sentence);
    for (let offset = 0; offset < points.length; offset += MAX_SEGMENT) {
      segments.push({
        index: segments.length,
        text: points.slice(offset, offset + MAX_SEGMENT).join(""),
      });
    }
  }
  return segments;
}
