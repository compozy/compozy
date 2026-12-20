import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import { workspaceWorkingLabel } from "@/systems/workspace/labels";
import type { SessionListGroupSpec } from "./session-list-groups";

/**
 * Copy for the session-list toolbar toggles. Breadth is not here: the topbar
 * globe owns it for every list (ADR-004); this owns whether the list shows the
 * archive or the sessions parked in Later.
 */
export const SESSION_ARCHIVED_COPY = {
  get controlName() {
    return m.session_list_archived();
  },
  get tooltipOn() {
    return m.session_list_showing_archived_sessions();
  },
  get tooltipOff() {
    return m.session_list_showing_active_sessions();
  },
  get liveOn() {
    return m.session_list_archived_sessions_2();
  },
  get liveOff() {
    return m.session_list_active_sessions();
  },
} as const;

export const SESSION_LATER_COPY = {
  get controlName() {
    return m.session_list_later();
  },
  get tooltipOn() {
    return m.session_list_showing_sessions_in_later();
  },
  get tooltipOff() {
    return m.session_list_later();
  },
  get liveOn() {
    return m.session_list_sessions_in_later_2();
  },
  get liveOff() {
    return m.session_list_active_sessions();
  },
} as const;

export const SESSION_PINNED_COPY = {
  get controlName() {
    return m.session_list_pinned();
  },
  get tooltipOn() {
    return m.session_list_showing_pinned_sessions();
  },
  get tooltipOff() {
    return m.session_list_pinned();
  },
  get liveOn() {
    return m.session_list_pinned_sessions_2();
  },
  get liveOff() {
    return m.session_list_active_sessions();
  },
} as const;

/**
 * The sidebar's collapsed-header leading glyph name: it draws needs-you over working
 * (#1926), so its name reports both, e.g. "1 needs you, 4 sessions working".
 */
export function sessionListLeadingSignalLabel(
  group: Pick<SessionListGroupSpec, "needsYou" | "working">,
  locale: Locale = getLocale()
): string | null {
  const parts = [
    group.needsYou > 0 ? needsYouLabel(group.needsYou, locale) : null,
    group.working > 0 ? workspaceWorkingLabel(group.working, locale) : null,
  ].filter(part => part !== null);
  return parts.length > 0 ? parts.join(", ") : null;
}

export function needsYouLabel(count: number, locale: Locale = getLocale()): string {
  return count === 1
    ? m.session_list_need_one({ count }, { locale })
    : m.session_list_need_many({ count }, { locale });
}
