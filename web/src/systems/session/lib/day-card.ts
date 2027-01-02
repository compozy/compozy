import type { DaySectionWords } from "@compozy/client-core/always-on";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_background";

import type { AgentDayCard } from "@/systems/agent/companion-view";

import type { SessionNotice } from "./session-notice";

/** What the panel needs for its block "Today". */
export interface CompanionToday {
  card: AgentDayCard | null;
  loading: boolean;
  failed: boolean;
  onRetry: () => void;
  /** Absent when the computer of the agent does not count its notices. */
  notices?: DayNotices;
  /** The phone alert of the card. Absent for a card that alerts no phone. */
  alert?: SessionNotice;
}

/** How many notices the agent sent today. A limit of 0 is no limit. */
export interface DayNotices {
  used: number;
  limit: number;
  /** Absent for an agent of another computer, which keeps its own settings. */
  onChangeLimit?: () => void;
}

const dayFormats = new Map<string, Intl.DateTimeFormat>();

function dayFormat(timeZone: string): Intl.DateTimeFormat {
  const known = dayFormats.get(timeZone);
  if (known) return known;
  const fields = { year: "numeric", month: "2-digit", day: "2-digit" } as const;
  let format: Intl.DateTimeFormat;
  try {
    format = new Intl.DateTimeFormat("en-CA", { ...fields, timeZone: timeZone || undefined });
  } catch {
    // A computer can name its own zone "Local", which no browser knows.
    format = new Intl.DateTimeFormat("en-CA", fields);
  }
  dayFormats.set(timeZone, format);
  return format;
}

/** The card of the present day in the zone of its computer. An earlier day is not "today". */
export function presentDayCard(
  cards: readonly AgentDayCard[] | null | undefined,
  now: number
): AgentDayCard | null {
  return cards?.find(card => card.day === dayFormat(card.time_zone).format(now)) ?? null;
}

/** The words of the desktop for a schedule that has none of its own. */
export function daySectionWords(locale: Locale): DaySectionWords {
  return {
    named: m.session_background_scheduled_briefing({}, { locale }),
    notices: m.session_background_day_notices({}, { locale }),
    nothingYet: m.session_background_day_nothing_yet({}, { locale }),
    nothingOpen: m.session_background_day_nothing_open({}, { locale }),
  };
}
