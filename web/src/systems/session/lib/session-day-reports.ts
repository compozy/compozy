import type { SessionReportData } from "@compozy/client-core";
import { createThreadStableValue } from "@compozy/client-core/transcript";

import type { AgentDayCard, AgentInstanceReport } from "@/systems/agent";

import { reportPartData, type ReportPayload } from "./session-report";

/** The day of a report: the first one keeps the card, and a later one points to it. */
export interface ReportDay {
  day: string;
  anchorId: string;
  revision: number;
  card: AgentDayCard | null;
}

type DayFields = Pick<AgentInstanceReport, "day_card" | "day_card_ref">;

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

/** A day card or its line tells this report, so nothing else repeats it. */
export function isDayReport(report: DayFields): boolean {
  return reportDay({ payload: report }) !== null;
}

interface ThreadMessage {
  content?: unknown;
}

type DayIndex = ReadonlyMap<string, readonly SessionReportData[]>;

const NO_RUNS: readonly SessionReportData[] = [];
// A stream delta replaces the live message only, so every other message keeps its reports.
const reportsByContent = new WeakMap<readonly unknown[], readonly SessionReportData[]>();
const indexByThread = new WeakMap<readonly ThreadMessage[], DayIndex>();

function contentDayReports(content: unknown): readonly SessionReportData[] {
  if (!Array.isArray(content)) return NO_RUNS;
  const known = reportsByContent.get(content);
  if (known) return known;
  const reports: SessionReportData[] = [];
  for (const part of content) {
    const data = reportPartData(part);
    if (data && reportDay(data)) reports.push(data);
  }
  reportsByContent.set(content, reports);
  return reports;
}

const sameRuns = (held: readonly SessionReportData[], next: readonly SessionReportData[]) =>
  held.length === next.length && held.every((run, index) => run === next[index]);

// The same list while no run of the day arrives, so a stream delta draws no card again.
const stableIndex = createThreadStableValue<DayIndex>(
  (held, next) =>
    held.size === next.size &&
    [...next].every(([anchorId, runs]) => sameRuns(held.get(anchorId) ?? NO_RUNS, runs))
);

/** The runs of each day in the loaded conversation, the oldest first, by the ID of its anchor. */
export function threadDayRuns(messages: readonly ThreadMessage[]): DayIndex {
  const known = indexByThread.get(messages);
  if (known) return known;
  const next = new Map<string, SessionReportData[]>();
  for (const message of messages) {
    for (const data of contentDayReports(message.content)) {
      const anchorId = reportDay(data)?.anchorId ?? "";
      const runs = next.get(anchorId);
      if (runs) runs.push(data);
      else next.set(anchorId, [data]);
    }
  }
  const index = stableIndex(messages, next);
  indexByThread.set(messages, index);
  return index;
}

/** What a run did to the card of its day. */
export type DayRunResult = "changed" | "same" | "incomplete";

export function dayRunResult(
  run: SessionReportData,
  earlier: SessionReportData | undefined,
  { reason, readStatus, unsatisfiedReads }: ReportPayload
): DayRunResult {
  const missed = readStatus === "incomplete_read" || reason === "incomplete_read";
  if (missed || unsatisfiedReads.length > 0) return "incomplete";
  const before = earlier ? reportDay(earlier)?.revision : undefined;
  return (reportDay(run)?.revision ?? 0) > (before ?? 0) ? "changed" : "same";
}
