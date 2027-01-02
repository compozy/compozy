import type { components } from "@compozy/client";

import type { SessionReportData } from "../messages/event-payloads";

type Schemas = components["schemas"];

export type DayItem = Schemas["DayCardItem"];

/** `quiet`: the last complete check of the schedule matched nothing. */
type DayCardSection = Schemas["DayCardSection"];

/** The card of one day: the present items of each schedule of an always-on agent. */
export type DayCard = Schemas["DayCard"];

/** The section of the notices above the daily limit. It has no schedule. */
const NOTICES_ID = "_notices";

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

/** The words of an app for a section that has none of its own. */
export interface DaySectionWords {
  /** The title of a schedule without a title. */
  named: string;
  /** The title of the notices that came without an alert. */
  notices: string;
  /** No check found something on this day. */
  nothingYet: string;
  /** The day had something, and the last complete check of this schedule found nothing. */
  nothingOpen: string;
}

/** The day of a report: the first one keeps the card, and a later one points to it. */
export interface ReportDay {
  day: string;
  anchorId: string;
  revision: number;
  card: DayCard | null;
}

const titleFormats = new Map<string, Intl.DateTimeFormat>();

/** "Monday, January 4". The day has no zone, so it is read and written as the same date. */
export function dayTitle(day: string, locale: string): string {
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

/** The address of a web page, or undefined for a value that no app must open. */
export function webLink(value: unknown): string | undefined {
  const url = typeof value === "string" ? value.trim() : "";
  if (!url) return undefined;
  try {
    const { protocol } = new URL(url);
    return protocol === "https:" || protocol === "http:" ? url : undefined;
  } catch {
    return undefined;
  }
}

/** A quiet schedule has only fixed words of the computer, in English, so the app says its own. */
function sectionWords(
  { job_id, quiet, title, body }: DayCardSection,
  revision: number,
  words: DaySectionWords
): Pick<DaySection, "title" | "body"> {
  if (job_id === NOTICES_ID) return { title: words.notices, body };
  if (!quiet) return { title: title || words.named, body };
  return { title: words.named, body: revision === 0 ? words.nothingYet : words.nothingOpen };
}

/** Groups the items of each schedule. A schedule with something new leads the card. */
export function daySections(card: DayCard, words: DaySectionWords): DaySection[] {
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
      ...sectionWords(section, card.revision, words),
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

interface DayFields {
  day_card?: DayCard | null;
  day_card_ref?: Schemas["DayCardRef"] | null;
}

/** `null` for a report from before the day card, which keeps its own card. */
export function reportDay(data: Pick<SessionReportData, "payload">): ReportDay | null {
  const payload = data.payload as DayFields | null | undefined;
  const card = payload?.day_card;
  if (card?.anchor_report_id && Array.isArray(card.sections)) {
    return { day: card.day, anchorId: card.anchor_report_id, revision: card.revision, card };
  }
  const ref = payload?.day_card_ref;
  if (!ref?.anchor_report_id) return null;
  return { day: ref.day, anchorId: ref.anchor_report_id, revision: ref.revision, card: null };
}
