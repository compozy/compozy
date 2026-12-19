import * as m from "@compozy/i18n/messages/settings_forms";
import type { SystemNotificationState } from "@/systems/os";

const SYSTEM_STATE_NOTE: Record<SystemNotificationState, string> = {
  get granted() {
    return m.settings_forms_only_while_the_app_is_in_the_background();
  },
  get denied() {
    return m.settings_forms_notifications_are_blocked_by_your_browser_or_app();
  },
  get unsupported() {
    return m.settings_forms_not_available_in_this_browser();
  },
  get default() {
    return m.settings_forms_only_while_the_app_is_in_the_background();
  },
};

export function attentionSystemStateNote(state: SystemNotificationState): string {
  return SYSTEM_STATE_NOTE[state];
}
