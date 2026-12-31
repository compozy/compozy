import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";
import { formatAbsoluteTime, formatDuration, localeFormatter } from "@compozy/ui";

import type { SessionPayload } from "../types";

const MINUTE_MS = 60_000;
const HOUR_MINUTES = 60;
const DAY_MINUTES = 24 * HOUR_MINUTES;

const longUnit = (unit: "day" | "hour" | "minute") =>
  localeFormatter(Intl.NumberFormat, { style: "unit", unit, unitDisplay: "long" });
const longDays = longUnit("day");
const longHours = longUnit("hour");
const longMinutes = longUnit("minute");
const joinUnits = localeFormatter(Intl.ListFormat, { type: "conjunction" });

/** The daemon's record of a session that waits until a provider account has quota. */
export type SessionQuotaWait = NonNullable<SessionPayload["quota_wait"]>;

/** Where a wait is against its return time. */
export type QuotaReturn = { kind: "in"; time: string } | { kind: "soon" } | { kind: "unknown" };

function longWait(minutes: number, locale: Locale): string {
  const days = Math.floor(minutes / DAY_MINUTES);
  const hours = Math.floor((minutes % DAY_MINUTES) / HOUR_MINUTES);
  const rest = days > 0 ? 0 : minutes % HOUR_MINUTES;
  const parts = [
    days > 0 ? longDays(locale).format(days) : null,
    hours > 0 ? longHours(locale).format(hours) : null,
    rest > 0 ? longMinutes(locale).format(rest) : null,
  ].filter(part => part !== null);
  return joinUnits(locale).format(parts);
}

/** The return time for a sentence: "41 minutes", "1 hour and 52 minutes". */
export function quotaReturn(
  until: string | null | undefined,
  now: number,
  locale: Locale = getLocale()
): QuotaReturn {
  const at = until ? Date.parse(until) : Number.NaN;
  if (!Number.isFinite(at)) return { kind: "unknown" };
  if (at <= now) return { kind: "soon" };
  return { kind: "in", time: longWait(Math.ceil((at - now) / MINUTE_MS), locale) };
}

/** The time until an account returns ("41m"); `null` when it is unknown or has passed. */
export function quotaWaitRemaining(
  until: string | null | undefined,
  now: number,
  locale: Locale = getLocale()
): string | null {
  const at = until ? Date.parse(until) : Number.NaN;
  if (!Number.isFinite(at) || at <= now) return null;
  // Whole minutes, rounded up: a wait never reads shorter than it is, and no second ticks.
  return formatDuration(Math.ceil((at - now) / MINUTE_MS) * MINUTE_MS, { locale });
}

/** "Waiting for quota · 41m", or only the words when no return time is known. */
export function quotaWaitWord(
  until: string | null | undefined,
  now: number,
  locale: Locale = getLocale()
): string {
  const remaining = quotaWaitRemaining(until, now, locale);
  return remaining
    ? m.session_status_waiting_for_quota_time({ time: remaining }, { locale })
    : m.session_status_waiting_for_quota({}, { locale });
}

/**
 * The same state for an accessible name. It gives the clock time of the return, which stays true
 * while the visible countdown changes.
 */
export function quotaWaitSpoken(
  until: string | null | undefined,
  now: number,
  locale: Locale = getLocale()
): string {
  return until && quotaWaitRemaining(until, now, locale)
    ? m.session_status_waiting_for_quota_until(
        { time: formatAbsoluteTime(until, locale) },
        { locale }
      )
    : m.session_status_waiting_for_quota({}, { locale });
}

/** The session's turn stopped until an account has quota, and nothing outranks that state. */
export function sessionWaitsForQuota(
  session: Pick<SessionPayload, "badge" | "waiting_on">
): boolean {
  return session.badge === "waiting" && session.waiting_on === "provider_quota";
}
