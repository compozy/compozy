import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/ui_controls";
import type { ToolCallStatus } from "./tool-call-row";

export const TOOL_CALL_LABEL = {
  pending: m.ui_controls_pending,
  running: m.ui_controls_running,
  failed: m.ui_controls_error,
  absorbed: m.ui_controls_failed,
  stopped: m.ui_controls_stopped,
  declined: m.ui_controls_declined,
  timed_out: m.ui_controls_timed_out,
  success: m.ui_controls_done,
  empty: m.ui_controls_empty,
} satisfies Record<ToolCallStatus, () => string>;

/** The localized status name, for a glyph label or a visible status badge. */
export function toolCallStatusLabel(status: ToolCallStatus, locale: Locale): string {
  return TOOL_CALL_LABEL[status]({}, { locale });
}

// English names the long-standing statuses by their id ("success", "absorbed").
// An outcome id such as `timed_out` is not a word, so it always reads from the catalog.
const CATALOG_STATUS_WORDS = new Set<ToolCallStatus>(["declined", "timed_out"]);

/** The status as a lowercase word inside a sentence, such as the row trigger name. */
export function toolCallStatusWord(status: ToolCallStatus, locale: Locale): string {
  if (locale === "en" && !CATALOG_STATUS_WORDS.has(status)) return status;
  return toolCallStatusLabel(status, locale).toLocaleLowerCase(locale);
}
