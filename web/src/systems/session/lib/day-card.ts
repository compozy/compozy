import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_background";

import type { AgentDayCard } from "@/systems/agent/companion-view";

export type DayItem = AgentDayCard["sections"][number]["items"][number];

/** One schedule of the day, in the order that a person reads it. */
export interface DaySection {
  id: string;
  title: string;
  /** The words of the schedule. They show only when it sent no items. */
  body: string;
  incomplete: boolean;
  fresh: readonly DayItem[];
  open: readonly DayItem[];
  done: readonly DayItem[];
}

/** What the panel needs for its block "Today". */
export interface CompanionToday {
  card: AgentDayCard | null;
  loading: boolean;
  failed: boolean;
  onRetry: () => void;
  /** Absent when the computer of the agent does not count its notices. */
  notices?: DayNotices;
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

const titleFormats = new Map<Locale, Intl.DateTimeFormat>();

/** "Monday, January 4". The day has no zone, so it is read and written as the same date. */
export function dayTitle(day: string, locale: Locale): string {
  const at = Date.parse(`${day}T00:00:00Z`);
  if (Number.isNaN(at)) return day;
  const format =
    titleFormats.get(locale) ??
    new Intl.DateTimeFormat(locale, {
      weekday: "long",
      month: "long",
      day: "numeric",
      timeZone: "UTC",
    });
  titleFormats.set(locale, format);
  const title = format.format(at);
  return title.charAt(0).toLocaleUpperCase(locale) + title.slice(1);
}

/** The words of a briefing, one fact on each line, without the marks of a list. */
export function briefingText(body: string): string {
  const lines = body.split(/\r?\n/).flatMap(line => {
    const words = line.trim().replace(/^[-*•]\s+/, "");
    return words ? [words] : [];
  });
  return lines.join("\n");
}

function sectionBody(
  { body, incomplete }: AgentDayCard["sections"][number],
  quiet: boolean,
  locale: Locale
): string {
  if (!quiet) return body;
  return incomplete ? "" : m.session_background_day_nothing_yet({}, { locale });
}

/** Groups the items of each schedule. A schedule with something new leads the card. */
export function daySections(card: AgentDayCard, locale: Locale): DaySection[] {
  // No run found anything yet, so the card has no words of a schedule to show.
  const quiet = card.revision === 0;
  const named = m.session_background_scheduled_briefing({}, { locale });
  const leading: DaySection[] = [];
  const rest: DaySection[] = [];
  for (const section of card.sections) {
    const fresh: DayItem[] = [];
    const open: DayItem[] = [];
    const done: DayItem[] = [];
    for (const item of section.items) {
      if (item.state === "done") done.push(item);
      else if (item.new_at) fresh.push(item);
      else open.push(item);
    }
    (fresh.length > 0 ? leading : rest).push({
      id: section.job_id,
      title: (!quiet && section.title) || named,
      body: sectionBody(section, quiet, locale),
      incomplete: section.incomplete,
      fresh,
      open,
      done,
    });
  }
  return [...leading, ...rest];
}

export function freshCount(sections: readonly DaySection[]): number {
  return sections.reduce((total, section) => total + section.fresh.length, 0);
}
