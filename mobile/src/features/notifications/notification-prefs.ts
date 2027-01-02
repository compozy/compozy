import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_notifications";

import type {
  NotificationKind,
  NotificationPermission,
  NotificationPrefs,
} from "@/data/notifications";

/** The cloud takes at most this number of muted computers. */
export const MAX_MUTED_COMPUTERS = 256;

export function changeKind(
  prefs: NotificationPrefs,
  kind: NotificationKind,
  enabled: boolean
): NotificationPrefs {
  return { ...prefs, [kind]: enabled };
}

/** Mutes a computer, or lets it send notifications again (US-021.AC-2). */
export function changeComputer(
  prefs: NotificationPrefs,
  computerId: string,
  enabled: boolean
): NotificationPrefs {
  const others = prefs.mutedComputers.filter(id => id !== computerId);
  // The oldest entries leave first. They are the most likely to name a removed computer.
  const mutedComputers = enabled ? others : [...others, computerId].slice(-MAX_MUTED_COMPUTERS);
  return { ...prefs, mutedComputers };
}

/** The kinds that arrive now, for the Settings row. Without the permission nothing arrives. */
export function notificationSummary(
  permission: NotificationPermission,
  prefs: NotificationPrefs,
  locale: Locale
): string {
  const kinds =
    permission === "granted"
      ? [
          prefs.needsYou && m.mobile_notifications_needs_you({}, { locale }),
          prefs.finished && m.mobile_notifications_finished({}, { locale }),
          prefs.notices && m.mobile_notifications_notices({}, { locale }),
        ].filter(Boolean)
      : [];
  return kinds.join(", ") || m.mobile_notifications_off({}, { locale });
}
