import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_forms";
import type { SystemNotificationState } from "@/systems/os";

const SYSTEM_STATE_NOTE = (locale: Locale): Record<SystemNotificationState, string> => ({
  get granted() {
    return m.settings_forms_only_while_the_app_is_in_the_background({}, { locale });
  },
  get denied() {
    return m.settings_forms_notifications_are_blocked_by_your_browser_or_app({}, { locale });
  },
  get unsupported() {
    return m.settings_forms_not_available_in_this_browser({}, { locale });
  },
  get default() {
    return m.settings_forms_only_while_the_app_is_in_the_background({}, { locale });
  },
});

export function attentionSystemStateNote(
  state: SystemNotificationState,
  locale: Locale = getLocale()
): string {
  return SYSTEM_STATE_NOTE(locale)[state];
}
