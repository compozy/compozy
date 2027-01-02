import {
  daySections,
  dayTitle,
  freshCount,
  reportDay,
  type DayCard,
} from "@compozy/client-core/always-on";
import type { TranscriptEntry } from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";
import * as web from "@compozy/i18n/messages/session_background";

import type { TranscriptMessage } from "@/data/sessions";

import type { DayCardRow, TranscriptRow } from "./transcript-rows";
import { asRecord, instantOf, textOf } from "./values";

/** The day cards that the computer has now. */
export interface DayCards {
  /** By the ID of the report that opened the day. */
  cards: ReadonlyMap<string, DayCard>;
  /** The computer did not answer yet. */
  loading: boolean;
}

/** Without an answer of the computer, every report of a day keeps its own card. */
export const NO_DAY_CARDS: DayCards = { cards: new Map(), loading: false };

interface LoadedReport {
  id: string;
  instanceId: string;
  anchorId: string;
}

/** What the loaded transcript needs from the computer. Equal needs are equal texts. */
export interface DayCardNeeds {
  /** Null when the transcript has no report of a day. */
  instanceId: string | null;
  /** The IDs of the reports that opened the loaded days, with a space between them. */
  anchors: string;
  /** The newest report of a day. Each run of a schedule can change the card. */
  lastReport: string;
}

// Applied messages are immutable, so each one is read once.
const reportsByMessage = new WeakMap<TranscriptMessage, readonly LoadedReport[]>();

function dayReportsOf(message: TranscriptMessage): readonly LoadedReport[] {
  const known = reportsByMessage.get(message);
  if (known) return known;
  const reports = message.parts.flatMap(part => {
    if (part.type !== "data-compozy-report") return [];
    const data = asRecord(part.data);
    const id = textOf(data.report_id);
    const instanceId = textOf(data.instance_id);
    const day = reportDay({ payload: data.payload });
    return id && instanceId && day ? [{ id, instanceId, anchorId: day.anchorId }] : [];
  });
  reportsByMessage.set(message, reports);
  return reports;
}

export function dayCardNeeds(entries: readonly TranscriptEntry<TranscriptMessage>[]): DayCardNeeds {
  const reports = entries.flatMap(({ message }) => dayReportsOf(message));
  const last = reports.at(-1);
  return {
    instanceId: last?.instanceId ?? null,
    anchors: [...new Set(reports.map(({ anchorId }) => anchorId))].join(" "),
    lastReport: last?.id ?? "",
  };
}

function cardContent(card: DayCard, locale: Locale): DayCardRow["content"] {
  const sections = daySections(card, {
    named: web.session_background_scheduled_briefing({}, { locale }),
    notices: web.session_background_day_notices({}, { locale }),
    nothingYet: web.session_background_day_nothing_yet({}, { locale }),
    nothingOpen: web.session_background_day_nothing_open({}, { locale }),
  });
  return { sections, fresh: freshCount(sections), checkedAt: instantOf(card.checked_at) };
}

/**
 * Puts one card at the first loaded report of each day and hides the later reports of that day. The
 * key names the day, so the card stays open when an older page brings an earlier report. A report
 * that asks something keeps its own card too. A day that the computer does not have keeps all its
 * reports.
 */
export function placeDayCards(
  rows: readonly TranscriptRow[],
  { cards, loading }: DayCards,
  locale: Locale
): TranscriptRow[] {
  const placed = new Set<string>();
  return rows.flatMap((row): readonly TranscriptRow[] => {
    if (row.kind !== "report" || !row.day) return [row];
    const { anchorId, day } = row.day;
    const card = cards.get(anchorId);
    const own = row.title ? [row] : [];
    if (!card && !loading) return own;
    const beside = row.asks ? own : [];
    if (placed.has(anchorId)) return beside;
    placed.add(anchorId);
    const dayCard: DayCardRow = {
      kind: "day-card",
      key: `day:${anchorId}`,
      title: dayTitle(card?.day ?? day, locale),
      content: card ? cardContent(card, locale) : null,
    };
    return [dayCard, ...beside];
  });
}
