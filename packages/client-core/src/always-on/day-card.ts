import type { components } from "@compozy/client";

import type { SessionReportData } from "../messages/event-payloads";

type Schemas = components["schemas"];

export type DayItem = Schemas["DayCardItem"];

/** `quiet`: no run of the schedule found something yet. An older computer does not send it. */
type DayCardSection = Schemas["DayCardSection"] & { quiet?: boolean };

/** The card of one day: the present items of each schedule of an always-on agent. */
export type DayCard = Omit<Schemas["DayCard"], "sections"> & { sections: DayCardSection[] };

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
  /** No run found something yet. */
  nothingYet: string;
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

function sectionBody(
  { body, incomplete }: DayCardSection,
  quiet: boolean,
  words: DaySectionWords
): string {
  if (!quiet) return body;
  return incomplete ? "" : words.nothingYet;
}

/** Groups the items of each schedule. A schedule with something new leads the card. */
export function daySections(card: DayCard, words: DaySectionWords): DaySection[] {
  const leading: DaySection[] = [];
  const rest: DaySection[] = [];
  for (const section of card.sections) {
    // At revision 0 no run found anything, so the card has no words of a schedule to show.
    const quiet = section.quiet ?? card.revision === 0;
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
      title: (!quiet && section.title) || words.named,
      body: sectionBody(section, quiet, words),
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
