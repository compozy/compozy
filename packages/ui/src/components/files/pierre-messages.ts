import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/ui_content";
import { i18n, type DiffsMessages } from "@pierre/diffs";

/**
 * Pierre's messages that the code and diff viewers can show. The viewers turn off Pierre's search
 * panel and never render merge conflicts, so those messages keep their English defaults.
 */
type ViewerMessageKey =
  | "unmodifiedLines"
  | "unknownUnmodifiedLines"
  | "loadingUnchangedLines"
  | "failedToLoadUnchangedLines"
  | "expandAll"
  | "expandLine"
  | "noNewlineAtEndOfFile";

/** Pierre puts the formatted count where a plural branch has `#`. */
const PIERRE_COUNT = "#";

const cache = new Map<Locale, Pick<DiffsMessages, ViewerMessageKey>>();

/** The viewer messages in Pierre's format: plain text, and one ICU plural block for a count. */
export function pierreMessages(locale: Locale): Pick<DiffsMessages, ViewerMessageKey> {
  let messages = cache.get(locale);
  if (messages) return messages;
  const count = { count: PIERRE_COUNT };
  const one = m.ui_content_diff_unmodified_lines_one(count, { locale });
  const other = m.ui_content_diff_unmodified_lines_other(count, { locale });
  messages = {
    unmodifiedLines: `{count, plural, one {${one}} other {${other}}}`,
    unknownUnmodifiedLines: m.ui_content_diff_more_unchanged_context({}, { locale }),
    loadingUnchangedLines: m.ui_content_diff_loading_lines({}, { locale }),
    failedToLoadUnchangedLines: m.ui_content_diff_failed_to_load_lines({}, { locale }),
    expandAll: m.ui_content_diff_expand_all({}, { locale }),
    expandLine: m.ui_content_code_show_full_line({}, { locale }),
    noNewlineAtEndOfFile: m.ui_content_diff_no_newline_at_end_of_file({}, { locale }),
  };
  cache.set(locale, messages);
  return messages;
}

/**
 * Puts Pierre's page-wide message store in `locale`. Each viewer calls this with its locale: a call
 * with the current locale changes nothing, so open viewers and remounts never conflict. A new
 * locale makes each Pierre file and diff on the page render again in place.
 */
export function applyPierreLocale(locale: Locale): void {
  i18n.set({ locale, messages: pierreMessages(locale) });
}
