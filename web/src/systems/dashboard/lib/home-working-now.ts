import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/dashboard";

import type { HomeWorkingNowModel } from "../types";

type HomeWorkingNowCounts = Pick<
  HomeWorkingNowModel,
  "total" | "sessionCount" | "loopCount" | "sessionsKnown" | "loopsKnown"
>;

/**
 * The live-work total to print, or `null` when no read gives one. A failed source counts as zero,
 * so a zero beside a failed source is a gap and not a fact.
 */
export function homeWorkingNowTotal(counts: HomeWorkingNowCounts): number | null {
  const complete = counts.sessionsKnown && counts.loopsKnown;
  return complete || counts.total > 0 ? counts.total : null;
}

/** What the live-work total is made of; a failed source is named and not counted. */
export function homeWorkingNowDetail(
  counts: HomeWorkingNowCounts,
  locale: Locale = getLocale()
): string {
  if (homeWorkingNowTotal(counts) === null) {
    return m.dashboard_couldnt_load_live_work({}, { locale });
  }
  const parts: string[] = [];
  if (!counts.sessionsKnown) {
    parts.push(m.dashboard_sessions_unavailable({}, { locale }));
  } else if (counts.sessionCount > 0) {
    parts.push(
      counts.sessionCount === 1
        ? m.dashboard_one_sessions({}, { locale })
        : m.dashboard_many_sessions({ count: counts.sessionCount }, { locale })
    );
  }
  if (!counts.loopsKnown) {
    parts.push(m.dashboard_loops_unavailable({}, { locale }));
  } else if (counts.loopCount > 0) {
    parts.push(
      counts.loopCount === 1
        ? m.dashboard_one_loops({}, { locale })
        : m.dashboard_many_loops({ count: counts.loopCount }, { locale })
    );
  }
  return parts.length > 0 ? parts.join(" · ") : m.dashboard_no_live_work({}, { locale });
}
