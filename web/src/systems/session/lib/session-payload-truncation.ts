import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";
// Giant payload truncation (US-019.EC-2): the frame never freezes for a tool
// result. The expanded body shows the head of the output; a footer strip says
// how much is shown of how much and offers Show all (renders the rest in the
// scrolling body) and Download (the payload as a file). Pure model — the note
// is derived from the text itself so it is truthful for inline payloads; a
// daemon-truncated result keeps its own artifact affordance.

/** Lines shown before the strip takes over. */
export const PAYLOAD_PREVIEW_MAX_LINES = 200;
/** Characters shown before the strip takes over: minified JSON is one line of any size. */
export const PAYLOAD_PREVIEW_MAX_CHARS = 64 * 1024;
/** Characters that Show all lays out. A larger payload stays complete in Copy and Download. */
export const PAYLOAD_EXPANDED_MAX_CHARS = 1024 * 1024;

export interface PayloadTruncation {
  /** The text to render: the head while truncated, everything once expanded. */
  text: string;
  truncated: boolean;
  /** The limit that cut the text. Absent when nothing was cut. */
  truncatedBy?: "lines" | "size";
  shownLines: number;
  totalLines: number;
  bytes: number;
}

const BYTE_ENCODER = typeof TextEncoder === "undefined" ? null : new TextEncoder();
const LINE_FORMATTER = {
  en: new Intl.NumberFormat("en"),
  "pt-BR": new Intl.NumberFormat("pt-BR"),
};

export function payloadByteSize(text: string): number {
  return BYTE_ENCODER ? BYTE_ENCODER.encode(text).length : text.length;
}

/** The number of lines, and where line `maxLines` ends when more lines follow it. */
function scanLines(text: string, maxLines: number): { totalLines: number; headEnd: number } {
  let totalLines = text.length === 0 ? 0 : 1;
  let headEnd = text.length;
  for (let at = text.indexOf("\n"); at !== -1; at = text.indexOf("\n", at + 1)) {
    if (totalLines === maxLines) headEnd = at;
    totalLines += 1;
  }
  return { totalLines, headEnd };
}

/** At most `maxChars` from the start of the text, without half of a surrogate pair at the end. */
function sizedEnd(text: string, maxChars: number): number {
  if (text.length <= maxChars) return text.length;
  const last = text.charCodeAt(maxChars - 1);
  return last >= 0xd800 && last <= 0xdbff ? maxChars - 1 : maxChars;
}

export function truncatePayload(
  text: string,
  options: { maxLines?: number; expanded?: boolean } = {}
): PayloadTruncation {
  const maxLines = Math.max(1, options.maxLines ?? PAYLOAD_PREVIEW_MAX_LINES);
  const { totalLines, headEnd } = scanLines(text, maxLines);
  const bytes = payloadByteSize(text);
  const linesEnd = options.expanded ? text.length : headEnd;
  const sizeEnd = sizedEnd(
    text,
    options.expanded ? PAYLOAD_EXPANDED_MAX_CHARS : PAYLOAD_PREVIEW_MAX_CHARS
  );
  const end = Math.min(linesEnd, sizeEnd);
  if (end === text.length) {
    return { text, truncated: false, shownLines: totalLines, totalLines, bytes };
  }
  const truncatedBy = linesEnd <= sizeEnd ? "lines" : "size";
  const head = text.slice(0, end);
  return {
    text: head,
    truncated: true,
    truncatedBy,
    shownLines: truncatedBy === "lines" ? maxLines : scanLines(head, maxLines).totalLines,
    totalLines,
    bytes,
  };
}

/** "1.8 MB", "412 KB", "96 B" — one decimal only above a megabyte. */
export function formatPayloadSize(bytes: number, locale: Locale = getLocale()): string {
  if (bytes < 1_024) return `${bytes} B`;
  if (bytes < 1_024 * 1_024) return `${Math.round(bytes / 1_024)} KB`;
  return `${(bytes / (1_024 * 1_024)).toLocaleString(locale, { minimumFractionDigits: 1, maximumFractionDigits: 1, useGrouping: false })} MB`;
}

/**
 * The strip sentence, in the unit that cut the text: "Showing the first 200 of 12,480 lines" or
 * "Showing the first 64 KB of 5.0 MB".
 */
export function payloadTruncationNote(
  model: Omit<PayloadTruncation, "truncated">,
  locale: Locale = getLocale()
) {
  if (model.truncatedBy === "size") {
    return m.session_status_showing_the_first_shown_of_total_size(
      {
        shown: formatPayloadSize(payloadByteSize(model.text), locale),
        total: formatPayloadSize(model.bytes, locale),
      },
      { locale }
    );
  }
  return m.session_status_showing_the_first_value_of_detail1_lines(
    {
      value: LINE_FORMATTER[locale].format(model.shownLines),
      detail1: LINE_FORMATTER[locale].format(model.totalLines),
    },
    { locale }
  );
}

/** Whether a payload deserves the strip at all: its preview does not show everything. */
export function payloadOverflows(text: string, maxLines = PAYLOAD_PREVIEW_MAX_LINES): boolean {
  return truncatePayload(text, { maxLines }).truncated;
}
