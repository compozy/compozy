import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_status";
import { stripMarkdownLineMarkers } from "./markdown-plain-text";
import { sessionMoveArrivalBubbleText } from "./session-move-arrival";

/**
 * One-line preview of a queued follow-up (US-005.EC-3). Multi-line text shows
 * its first meaningful line with leading markdown markers stripped; a message
 * that opens with a fence reads as `code` plus the first line inside the fence.
 */
export interface QueuedPromptPreview {
  kind: "text" | "code";
  text: string;
}

const EMPTY_PREVIEW = (locale: Locale): QueuedPromptPreview => ({
  kind: "text",
  get text() {
    return m.transcript_status_queued_message({}, { locale });
  },
});
const FENCE_PATTERN = /^(?:`{3,}|~{3,})/;

export function queuedPromptPreview(
  text: string,
  locale: Locale = getLocale()
): QueuedPromptPreview {
  const lines = sessionMoveArrivalBubbleText(text)
    .split(/\r?\n/)
    .map(line => line.trim());
  const firstIndex = lines.findIndex(line => line.length > 0);
  if (firstIndex < 0) {
    return EMPTY_PREVIEW(locale);
  }
  const first = lines[firstIndex]!;
  if (FENCE_PATTERN.test(first)) {
    const inside = lines
      .slice(firstIndex + 1)
      .find(line => line.length > 0 && !FENCE_PATTERN.test(line));
    return { kind: "code", text: inside ?? m.transcript_status_code_block({}, { locale }) };
  }
  const normalized = stripMarkdownLineMarkers(first);
  return normalized.length > 0 ? { kind: "text", text: normalized } : EMPTY_PREVIEW(locale);
}
