import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import { localeFormatter } from "@compozy/ui";
import type { SessionPayload } from "../types";

/** The daemon's reason limit in Markdown source characters (`session_later_invalid` past it). */
export const SESSION_LATER_REASON_MAX = 1000;

export interface SessionLaterDetails {
  /** The reason read as one plain line ("a · b" for several lines). */
  reason: string | null;
  /** The reason as plain lines, for a hover title. */
  reasonLines: string[];
  /** When the daemon brings the session back to Needs you; `null` without a reminder. */
  returnAt: string | null;
  parkedAt: string;
  /** Agent messages queued for the session while it waits. */
  pendingMessages: number;
}

export function sessionIsInLater(session: Pick<SessionPayload, "later">): boolean {
  return session.later != null;
}

/** "2 messages waiting". */
export function laterPendingLabel(count: number, locale: Locale): string {
  return m.session_list_count_detail1_waiting(
    {
      count,
      detail1:
        count === 1
          ? m.session_list_message({}, { locale })
          : m.session_list_messages({}, { locale }),
    },
    { locale }
  );
}

/** The parked facts in reading order, for an accessible name or description. */
export function sessionLaterSpoken(
  details: SessionLaterDetails | null,
  formatDate: (iso: string) => string,
  locale: Locale
): string | null {
  if (details === null) return null;
  return [
    m.session_list_in_later({}, { locale }),
    details.reason,
    details.returnAt
      ? m.session_list_back_value({ value: formatDate(details.returnAt) }, { locale })
      : null,
    m.session_list_parked_value({ value: formatDate(details.parkedAt) }, { locale }),
    details.pendingMessages > 0 ? laterPendingLabel(details.pendingMessages, locale) : null,
  ]
    .filter(Boolean)
    .join(", ");
}

/** Why the Reason field cannot be sent, or `null`; counts the Markdown source. */
export function laterReasonError(reason: string, locale: Locale): string | null {
  return Array.from(reason.trim()).length > SESSION_LATER_REASON_MAX
    ? m.session_list_use_value_characters_or_fewer({ value: SESSION_LATER_REASON_MAX }, { locale })
    : null;
}

/**
 * The RFC 3339 instant the daemon stores for a picked return date, or why it
 * cannot be sent. The picker works in the operator's own zone; the instant is
 * absolute, so it travels as UTC.
 */
export function laterReturnAtFromDate(
  value: Date | null,
  now: number = Date.now(),
  locale: Locale
): { returnAt: string | null; error: string | null } {
  if (value === null) return { returnAt: null, error: null };
  if (!Number.isFinite(value.getTime()))
    return { returnAt: null, error: m.session_list_enter_a_date_and_time({}, { locale }) };
  if (value.getTime() <= now)
    return { returnAt: null, error: m.session_list_choose_a_time_in_the_future({}, { locale }) };
  return { returnAt: value.toISOString().replace(/\.\d{3}Z$/, "Z"), error: null };
}

function atNine(base: Date, daysAhead: number): Date {
  const date = new Date(base);
  date.setDate(date.getDate() + daysAhead);
  date.setHours(9, 0, 0, 0);
  return date;
}

const HALF_HOUR_MS = 30 * 60_000;

/**
 * Three hours from `now`, moved forward to the next local half hour so the
 * time list shows it selected. The move is added as elapsed time, never by
 * setting clock fields, so a repeated hour (clocks going back) cannot pull the
 * instant earlier than three hours out.
 */
export function laterInThreeHours(now: number): Date {
  const base = new Date(now + 3 * 60 * 60_000);
  const intoHalfHour =
    (base.getMinutes() % 30) * 60_000 + base.getSeconds() * 1000 + base.getMilliseconds();
  return new Date(base.getTime() + (intoHalfHour === 0 ? 0 : HALF_HOUR_MS - intoHalfHour));
}

/** One-click return dates beside the calendar, resolved when picked. */
export function laterReturnPresets(locale: Locale): { label: string; value: () => Date }[] {
  return [
    {
      label: m.session_list_in_3_hours({}, { locale }),
      value: () => laterInThreeHours(Date.now()),
    },
    { label: m.session_list_tomorrow({}, { locale }), value: () => atNine(new Date(), 1) },
    {
      label: m.session_list_next_monday({}, { locale }),
      value: () => {
        const now = new Date();
        return atNine(now, (8 - now.getDay()) % 7 || 7);
      },
    },
    { label: m.session_list_in_2_weeks({}, { locale }), value: () => atNine(new Date(), 14) },
  ];
}

const RETURN_FORMATTER = localeFormatter(Intl.DateTimeFormat, {
  month: "short",
  day: "numeric",
  hour: "2-digit",
  minute: "2-digit",
  hour12: false,
});

/** The return date in a dense row: "Nov 3, 09:00"; the hover title carries the full date. */
export function formatLaterReturn(iso: string, locale: Locale = getLocale()): string {
  const time = Date.parse(iso);
  return Number.isFinite(time) ? RETURN_FORMATTER(locale).format(new Date(time)) : "—";
}
