import type { AlwaysOnLine, NextCheck } from "@compozy/client-core/always-on";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";

import { pluralForm } from "@/lib/plural";

/** "Next check 08:00", or "Tue 08:00" on another day. */
function nextCheckText({ at, sameDay }: NextCheck, locale: Locale): string {
  const hh = String(at.getHours()).padStart(2, "0");
  const mm = String(at.getMinutes()).padStart(2, "0");
  if (sameDay) return m.session_status_next_check_hh_mm({ hh, mm }, { locale });
  return `${at.toLocaleDateString(locale, { weekday: "short" })} ${hh}:${mm}`;
}

/** The status line of an always-on agent, in the words of the desktop list. */
export function alwaysOnLineText(line: AlwaysOnLine, locale: Locale): string {
  switch (line.id) {
    case "archived":
      return m.session_status_archived_read_only({}, { locale });
    case "paused-budget":
      return m.session_status_paused_daily_budget({}, { locale });
    case "paused-failures":
      return m.session_status_paused_repeated_failures({}, { locale });
    case "paused-review":
      return m.session_status_paused_needs_review({}, { locale });
    case "paused-unavailable":
      return m.session_status_paused_agent_unavailable({}, { locale });
    case "paused":
      return m.session_status_paused({}, { locale });
    case "needs-you": {
      const { count } = line;
      return pluralForm(count, locale) === "one"
        ? m.session_status_count_needs_you_one({ count }, { locale })
        : m.session_status_count_needs_you_other({ count }, { locale });
    }
    case "skill-reviews": {
      const { count } = line;
      const word = count === 1 ? m.session_status_review : m.session_status_reviews;
      return m.session_status_count_skill_detail1(
        { count, detail1: word({}, { locale }) },
        { locale }
      );
    }
    case "incomplete-read":
      return m.session_status_incomplete_read({}, { locale });
    case "failed-checks":
      return line.count > 1
        ? m.session_status_unread_failures_count_failed_checks(
            { unread_failures_count: line.count },
            { locale }
          )
        : m.session_status_check_failed({}, { locale });
    case "checking":
      return m.session_status_checking({}, { locale });
    case "working":
      return m.session_status_working({}, { locale });
    case "next-check":
      return nextCheckText(line.check, locale);
    case "watches": {
      const { count } = line;
      const word = count === 1 ? m.session_status_watch : m.session_status_watches;
      return m.session_status_count_detail1_quiet(
        { count, detail1: word({}, { locale }) },
        { locale }
      );
    }
    case "checks-on":
      return m.session_status_checks_on_quiet({}, { locale });
    case "quiet":
      return m.session_status_quiet({}, { locale });
  }
}
