import remarkGfm from "remark-gfm";
import remarkParse from "remark-parse";
import { unified } from "unified";
import { isAgentEventPayload } from "@compozy/client-core";

import { isSessionErrorEvent } from "./runtime-activity-notice";
import type { SpeechSegment } from "./session-speech-types";
import { isRecord } from "./timeline-message-parts";

const parser = unified().use(remarkParse).use(remarkGfm);
const MAX_SEGMENT = 600;
const MAX_RESPONSE = 100_000;
/** Bound raw Markdown before parsing, including supplementary Unicode characters. */
export const MAX_SPEECH_MARKDOWN_CODE_UNITS = 200_000;

export type SpeechPreparation =
  | { kind: "ready"; text: string }
  | { kind: "empty" }
  | { kind: "too-long" }
  | { kind: "failed" };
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
  if (blocks.has(node.type)) {
    const chunks: string[] = [];
    for (const child of node.children ?? []) {
      const text = prose(child);
      if (text) chunks.push(text);
    }
    return chunks.join(node.type === "root" ? "\n\n" : " ");
  }
  return "";
}

/** A persisted failure can be a data event even when the read-only runtime has no incomplete status. */
export function speechMessageHasFailure(content: unknown): boolean {
  return (
    Array.isArray(content) &&
    content.some((part: unknown) => {
      if (!isRecord(part)) return false;
      const event =
        part.type === "data-compozy-event" ||
        (part.type === "data" && part.name === "compozy-event");
      return event && isAgentEventPayload(part.data) && isSessionErrorEvent(part.data);
    })
  );
}

/** Markdown blocks have already been projected by the transcript's owning UI. */
export function extractSpeechText(parts: readonly string[]): string {
  const chunks: string[] = [];
  for (const part of parts) {
    const text = prose(parser.parse(part)).trim();
    if (text) chunks.push(text);
  }
  return chunks.join("\n\n");
}

/** Keep parsing work bounded and errors inside the optional speech feature. */
export function prepareSpeechMarkdown(parts: readonly string[]): SpeechPreparation {
  let length = 0;
  for (const part of parts) {
    length += part.length;
    if (length > MAX_SPEECH_MARKDOWN_CODE_UNITS) return { kind: "too-long" };
  }
  try {
    const text = extractSpeechText(parts);
    return text ? { kind: "ready", text } : { kind: "empty" };
  } catch {
    return { kind: "failed" };
  }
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
