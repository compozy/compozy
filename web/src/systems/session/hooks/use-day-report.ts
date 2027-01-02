import { useAuiState } from "@assistant-ui/react";
import type { SessionReportData } from "@compozy/client-core";
import type { ReportDay } from "@compozy/client-core/always-on";
import { useQuery } from "@tanstack/react-query";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import {
  agentDayCardsOptions,
  type AgentDayCard,
  type AgentDayCards,
  type AgentInstancePayload,
} from "@/systems/agent";

import { threadDayRuns } from "../lib/session-day-reports";

const NO_INSTANCE = { id: "", profile_name: "" };

export interface DayReportState {
  /** The present card, or the one that the first report kept. */
  card: AgentDayCard | null;
  loading: boolean;
  /** The loaded runs of the day, the oldest first. */
  runs: readonly SessionReportData[];
  position: number;
}

/**
 * The day of one report. The first loaded report of the day shows the card, also when the report
 * that opened the day is on an older page.
 */
export function useDayReport(
  data: SessionReportData,
  day: ReportDay,
  instance: AgentInstancePayload | undefined
): DayReportState {
  const computerId = useCurrentComputerId();
  const loaded = useAuiState(state => threadDayRuns(state.thread.messages).get(day.anchorId));
  const found = loaded?.findIndex(run => run.report_id === data.report_id) ?? -1;
  const runs = loaded && found >= 0 ? loaded : [data];
  const position = Math.max(found, 0);
  const shows = Boolean(instance) && position === 0;
  const ofDay = (days: AgentDayCards | null) =>
    days?.day_cards.find(card => card.anchor_report_id === day.anchorId) ?? null;
  const recent = useQuery({
    ...agentDayCardsOptions(instance ?? NO_INSTANCE, computerId),
    enabled: shows,
    select: ofDay,
  });
  // A conversation can go back past the days of the shared read.
  const kept = useQuery({
    ...agentDayCardsOptions(instance ?? NO_INSTANCE, computerId, { kept: true }),
    enabled: shows && recent.data === null,
    select: ofDay,
  });
  return {
    card: recent.data ?? kept.data ?? day.card,
    loading: recent.isLoading || kept.isLoading,
    runs,
    position,
  };
}
