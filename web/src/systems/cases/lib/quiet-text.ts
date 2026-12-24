/** Words of the quiet heartbeats. The reason sentences are the ones of the Heartbeat page. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/cases";

import { checkInReason } from "@/systems/agent";

import { quietReasonOf, type QuietAgent, type QuietGroup, type QuietReason } from "../types";
import { clock, day } from "./format";

/**
 * The record of each source is missing, so the stored reason claims too much. A source that did
 * fail stays a failure.
 */
export const isUnproven = (group: QuietGroup) =>
  group.evidence === "unknown" && group.reason !== "source_failed";

function storedLabel(reason: QuietReason, locale: Locale): string {
  switch (reason) {
    case "source_failed":
      return m.cases_quiet_source_failed({}, { locale });
    case "outside_active_window":
      return m.cases_quiet_outside({}, { locale });
    case "not_run":
      return m.cases_quiet_not_run({}, { locale });
    case "nothing_changed":
      return m.cases_quiet_unchanged({}, { locale });
    case "nothing_found":
      return m.cases_quiet_nothing({}, { locale });
  }
}

export function reasonLabel(group: QuietGroup, locale: Locale): string {
  if (isUnproven(group)) return m.cases_quiet_not_recorded({}, { locale });
  return storedLabel(quietReasonOf(group.reason), locale);
}

/** Only the present is stored, so nothing here says when a pause began. */
export function standingText(agent: QuietAgent, name: string, locale: Locale): string | null {
  if (agent.state === "paused") return m.cases_quiet_paused({ agent: name }, { locale });
  if (!agent.checks_enabled) return m.cases_quiet_off({ agent: name }, { locale });
  return null;
}

/** One window only: with several, a single range would be wrong. */
function hoursText(agent: QuietAgent | undefined, locale: Locale): string | null {
  const [hours, ...others] = agent?.active_hours ?? [];
  if (!hours || others.length > 0) return null;
  return m.cases_quiet_outside_help({ from: hours.start, to: hours.end }, { locale });
}

export function reasonHelp(
  group: QuietGroup,
  agent: QuietAgent | undefined,
  locale: Locale
): string | null {
  const reason = quietReasonOf(group.reason);
  if (isUnproven(group)) {
    return m.cases_quiet_not_recorded_help({ reason: storedLabel(reason, locale) }, { locale });
  }
  switch (reason) {
    case "source_failed": {
      const names = group.sources.flatMap(source => (source.error ? [source.source_id] : []));
      if (names.length === 0) return null;
      const source = new Intl.ListFormat(locale, { type: "conjunction" }).format(names);
      return m.cases_quiet_source_failed_help({ source }, { locale });
    }
    case "outside_active_window":
      return hoursText(agent, locale);
    case "not_run":
      return checkInReason(group.raw_reason, locale);
    case "nothing_changed":
      return m.cases_quiet_unchanged_help({}, { locale });
    case "nothing_found":
      return m.cases_quiet_nothing_help({}, { locale });
  }
}

/** A time of today, or the day and the time. */
export function stamp(iso: string, now: number, locale: Locale): string {
  const time = clock(iso, locale);
  const date = day(iso, locale, now);
  return date === day(new Date(now).toISOString(), locale, now) ? time : `${date}, ${time}`;
}

/** Days when the group spans more than one, so a range never mixes a day with a time of another. */
export function rangeText(group: QuietGroup, now: number, locale: Locale): string {
  const { first_at: first, last_at: last } = group;
  if (group.count === 1) return stamp(last, now, locale);
  const oneDay = day(first, locale) === day(last, locale);
  return m.cases_quiet_range(
    {
      from: oneDay ? stamp(first, now, locale) : day(first, locale),
      to: oneDay ? clock(last, locale) : day(last, locale),
    },
    { locale }
  );
}
