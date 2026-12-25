import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import { workspaceWorkingLabel } from "@/systems/workspace/labels";
import type { SessionListGroupSpec } from "./session-list-groups";

/**
 * Copy for the session-list toolbar toggles. Breadth is not here: the topbar
 * globe owns it for every list (ADR-004); this owns whether the list shows the
 * archive or the sessions parked in Later.
 */
export const SESSION_ARCHIVED_COPY = (locale: Locale) =>
  ({
    get controlName() {
      return m.session_list_archived({}, { locale });
    },
    get tooltipOn() {
      return m.session_list_showing_archived_sessions({}, { locale });
    },
    get tooltipOff() {
      return m.session_list_showing_active_sessions({}, { locale });
    },
    get liveOn() {
      return m.session_list_archived_sessions_2({}, { locale });
    },
    get liveOff() {
      return m.session_list_active_sessions({}, { locale });
    },
  }) as const;

export const SESSION_LATER_COPY = (locale: Locale) =>
  ({
    get controlName() {
      return m.session_list_later({}, { locale });
    },
    get tooltipOn() {
      return m.session_list_showing_sessions_in_later({}, { locale });
    },
    get tooltipOff() {
      return m.session_list_later({}, { locale });
    },
    get liveOn() {
      return m.session_list_sessions_in_later_2({}, { locale });
    },
    get liveOff() {
      return m.session_list_active_sessions({}, { locale });
    },
  }) as const;

export const SESSION_PINNED_COPY = (locale: Locale) =>
  ({
    get controlName() {
      return m.session_list_pinned({}, { locale });
    },
    get tooltipOn() {
      return m.session_list_showing_pinned_sessions({}, { locale });
    },
    get tooltipOff() {
      return m.session_list_pinned({}, { locale });
    },
    get liveOn() {
      return m.session_list_pinned_sessions_2({}, { locale });
    },
    get liveOff() {
      return m.session_list_active_sessions({}, { locale });
    },
  }) as const;

export const SESSION_ALWAYS_ON_COPY = (locale: Locale) =>
  ({
    get controlName() {
      return m.session_list_always_on_shelf({}, { locale });
    },
    get tooltipOn() {
      return m.session_list_showing_always_on_agents({}, { locale });
    },
    get tooltipOff() {
      return m.session_list_always_on_shelf({}, { locale });
    },
    get liveOn() {
      return m.session_list_always_on_shelf({}, { locale });
    },
    get liveOff() {
      return m.session_list_active_sessions({}, { locale });
    },
  }) as const;

/**
 * The sidebar's collapsed-header leading glyph name: it draws needs-you over working
 * (#1926), so its name reports both, e.g. "1 needs you, 4 sessions working".
 */
export function sessionListLeadingSignalLabel(
  group: Pick<SessionListGroupSpec, "needsYou" | "working">,
  locale: Locale
): string | null {
  const parts = [
    group.needsYou > 0 ? needsYouLabel(group.needsYou, locale) : null,
    group.working > 0 ? workspaceWorkingLabel(group.working, locale) : null,
  ].filter(part => part !== null);
  return parts.length > 0 ? parts.join(", ") : null;
}

export function needsYouLabel(count: number, locale: Locale): string {
  return count === 1
    ? m.session_list_need_one({ count }, { locale })
    : m.session_list_need_many({ count }, { locale });
}
