import {
  alwaysOnAttentionCount,
  alwaysOnLine,
  alwaysOnNextCheck,
  alwaysOnRowSummary as rowSummary,
  isAttentionPause,
  isBudgetPause,
  type AlwaysOnLine,
  type AlwaysOnLineTone,
  type AlwaysOnRowSummary,
  type NextCheck,
  type SessionInstanceSummaryPayload,
} from "@compozy/client-core/always-on";
import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";
import type { PillTone } from "@compozy/ui";

import { needsYouCountLabel } from "./session-needs-you-count";

type AlwaysOnSession = Parameters<typeof alwaysOnLine>[0];

export interface AlwaysOnRowSummaryView extends Omit<AlwaysOnRowSummary, "line"> {
  line2Text: string;
  line2Tone: AlwaysOnLineTone;
}

export interface AlwaysOnBoardStatusView {
  label: string;
  tone: PillTone;
}

function nextCheckLabel({ at, sameDay }: NextCheck, locale: Locale): string {
  const hh = String(at.getHours()).padStart(2, "0");
  const mm = String(at.getMinutes()).padStart(2, "0");
  if (sameDay) return m.session_status_next_check_hh_mm({ hh, mm }, { locale });
  const weekday = at.toLocaleDateString(locale, { weekday: "short" });
  return `${weekday} ${hh}:${mm}`;
}

/** Formats a future ISO timestamp into a calm clock string (`Next check 08:00` / `Tue 08:00`). */
export function formatNextCheckLabel(
  iso: string | null | undefined,
  now = new Date(),
  locale: Locale
): string | null {
  const check = alwaysOnNextCheck(iso, now);
  return check && nextCheckLabel(check, locale);
}

function lineText(line: AlwaysOnLine, locale: Locale): string {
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
    case "needs-you":
      return needsYouCountLabel(line.count, locale);
    case "skill-reviews": {
      const { count } = line;
      const detail1 =
        count === 1
          ? m.session_status_review({}, { locale })
          : m.session_status_reviews({}, { locale });
      return m.session_status_count_skill_detail1({ count, detail1 }, { locale });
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
      return nextCheckLabel(line.check, locale);
    case "watches": {
      const { count } = line;
      const detail1 =
        count === 1
          ? m.session_status_watch({}, { locale })
          : m.session_status_watches({}, { locale });
      return m.session_status_count_detail1_quiet({ count, detail1 }, { locale });
    }
    case "checks-on":
      return m.session_status_checks_on_quiet({}, { locale });
    case "quiet":
      return m.session_status_quiet({}, { locale });
  }
}

/** Complete pure view model for an always-on row in the Session List. */
export function alwaysOnRowSummary(
  session: AlwaysOnSession,
  summary: SessionInstanceSummaryPayload,
  now?: Date,
  locale: Locale = getLocale()
): AlwaysOnRowSummaryView {
  const { line, ...facts } = rowSummary(session, summary, now);
  return { ...facts, line2Text: lineText(line, locale), line2Tone: line.tone };
}

/** Single concise status pill for the always-on Kanban board card (`_uiux.md` S2). */
export function alwaysOnBoardStatusPill(
  session: AlwaysOnSession,
  summary: SessionInstanceSummaryPayload,
  locale: Locale = getLocale()
): AlwaysOnBoardStatusView {
  if (session.archived_at !== null || summary.state === "archived") {
    return { label: m.session_status_archived({}, { locale }), tone: "neutral" };
  }
  if (isBudgetPause(summary))
    return { label: m.session_status_budget_paused({}, { locale }), tone: "warning" };
  if (isAttentionPause(summary))
    return { label: m.session_status_needs_you({}, { locale }), tone: "attn" };
  if (summary.state === "paused")
    return { label: m.session_status_paused({}, { locale }), tone: "neutral" };
  if (session.board_column === "needs_you" || alwaysOnAttentionCount(session, summary) > 0) {
    return { label: m.session_status_needs_you({}, { locale }), tone: "attn" };
  }
  if (session.board_column === "working" || session.badge === "running") {
    return { label: m.session_status_checking_2({}, { locale }), tone: "info" };
  }
  if (summary.checks_enabled || summary.active_schedules_count > 0) {
    return { label: m.session_status_watching({}, { locale }), tone: "neutral" };
  }
  return { label: m.session_status_quiet({}, { locale }), tone: "neutral" };
}
