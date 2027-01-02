import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_background";

import type { FollowUpSaveFailure } from "./companion-follow-ups";

/** `repeatable`: a second Add cannot create a second item. */
export function followUpSaveText(
  failure: FollowUpSaveFailure,
  repeatable: boolean,
  locale: Locale
): string {
  switch (failure) {
    case "unknown":
      return repeatable
        ? m.session_background_follow_unknown_repeat({}, { locale })
        : m.session_background_follow_unknown_check({}, { locale });
    case "rule_ignored":
      return m.session_background_follow_rule_ignored({}, { locale });
    default:
      return m.session_background_follow_save_error({}, { locale });
  }
}
