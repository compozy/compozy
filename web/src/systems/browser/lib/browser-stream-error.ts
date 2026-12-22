import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";

/** The daemon refused a copy because the selection is too long. The page still works. */
export const COPY_TOO_LARGE = "browser_result_too_large";

export function browserStreamError(message?: string, locale: Locale = getLocale()) {
  return message && !/agent:|sess-/i.test(message)
    ? message
    : m.browser_browser_action_failed({}, { locale });
}

export function browserEventError(
  event: { message?: string; code?: string },
  locale: Locale = getLocale()
) {
  return event.code === COPY_TOO_LARGE
    ? m.browser_select_less_text_to_copy({}, { locale })
    : browserStreamError(event.message || event.code, locale);
}
