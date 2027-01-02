/**
 * A report of a schedule on its day. The first one shows the day card with the present items, and
 * each later one is a line that goes to it. A proposal keeps its own card, because it asks.
 */
import type { SessionReportData } from "@compozy/client-core";
import { briefingText, reportDay, type ReportDay } from "@compozy/client-core/always-on";
import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import { use, type ReactNode } from "react";

import { Disclosure, Skeleton } from "@compozy/ui";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { ReportToolCalls, type AgentDayCard, type AgentInstancePayload } from "@/systems/agent";
import { unreadSources } from "@/systems/agent/companion-view";

import { useDayCardSeen } from "../../../hooks/use-day-card-seen";
import { useDayReport } from "../../../hooks/use-day-report";
import { reportClock } from "../../../lib/session-away";
import { dayRunResult } from "../../../lib/session-day-reports";
import { reportNotice } from "../../../lib/session-notice";
import { reportPayload } from "../../../lib/session-report";
import type { ReportAgent } from "../../../lib/session-report-identity";
import { SessionReportJumpContext } from "../../../lib/session-report-jump";
import { SeenNotice } from "../../seen-notice";
import { DayCard, DayRunLine } from "./day-card";

interface DayReportProps {
  agent: ReportAgent;
  data: SessionReportData;
  instance: AgentInstancePayload | undefined;
  /** The card of the report alone: an older report, or a proposal. */
  children: ReactNode;
}

function EarlierRun({
  run,
  instance,
}: {
  run: SessionReportData;
  instance: AgentInstancePayload | undefined;
}) {
  const locale = useLocale();
  const payload = reportPayload(run, locale);
  const words = briefingText(payload.summary?.body ?? "");
  return (
    <li className="flex flex-col gap-2 py-3 first:pt-0 last:pb-0">
      <p className="flex items-baseline justify-between gap-3 text-small-body">
        <span className="min-w-0 font-medium wrap-anywhere text-fg">
          {payload.summary?.title || m.session_background_scheduled_briefing({}, { locale })}
        </span>
        <span className="shrink-0 text-meta text-subtle tabular-nums">
          {reportClock(run.created_at)}
        </span>
      </p>
      {words ? (
        <p className="text-small-body text-pretty wrap-anywhere whitespace-pre-line text-muted-foreground">
          {words}
        </p>
      ) : null}
      <ReportToolCalls
        defaultOpen={false}
        instance={instance}
        occurrence={payload.occurrenceId}
        readEvidence={payload.readEvidence}
        readStatus={payload.readStatus}
        summary={payload.toolCalls}
        unsatisfiedReads={payload.unsatisfiedReads}
      />
    </li>
  );
}

function EarlierRuns({
  runs,
  instance,
}: {
  runs: readonly SessionReportData[];
  instance: AgentInstancePayload | undefined;
}) {
  const locale = useLocale();
  return (
    <Disclosure
      label={m.session_background_day_earlier_versions({ count: runs.length }, { locale })}
    >
      <ol className="flex flex-col divide-y divide-line-soft">
        {[...runs].reverse().map(run => (
          <EarlierRun instance={instance} key={run.report_id} run={run} />
        ))}
      </ol>
    </Disclosure>
  );
}

/** Holds the card. Its "New" marks leave after the person sees it here. */
function SeenDayCard({
  card,
  instance,
  children,
}: {
  card: AgentDayCard;
  instance: AgentInstancePayload | undefined;
  children: ReactNode;
}) {
  const ref = useDayCardSeen(instance, useCurrentComputerId(), card);
  return (
    <div className="flex min-w-0 flex-col" ref={ref}>
      {children}
    </div>
  );
}

function ReportOfDay({
  agent,
  data,
  day,
  instance,
  children,
}: DayReportProps & { day: ReportDay }) {
  const locale = useLocale();
  const computerId = useCurrentComputerId();
  const jump = use(SessionReportJumpContext);
  const { card, loading, runs, position } = useDayReport(data, day, instance);
  const asks = data.kind === "proposal";
  if (position > 0) {
    const payload = reportPayload(data, locale);
    const first = runs[0]?.report_id;
    if (asks) return children;
    const result = dayRunResult(data, runs[position - 1], payload);
    // The line tells a failed check in full. For a change, only the card shows what is new.
    const notice = result === "incomplete" ? reportNotice(instance, computerId, data) : undefined;
    return (
      <SeenNotice notice={notice}>
        <DayRunLine
          onGoToCard={jump && first ? () => jump(first) : undefined}
          result={result}
          source={unreadSources(payload.unsatisfiedReads, locale)}
          time={reportClock(data.created_at)}
        />
      </SeenNotice>
    );
  }
  // The card that the report kept stays on screen until the present one takes its place.
  if (!card) return loading ? <Skeleton className="h-28 w-full rounded-lg" /> : children;
  return (
    <>
      <SeenDayCard card={card} instance={instance}>
        <DayCard
          agent={agent}
          card={card}
          history={<EarlierRuns instance={instance} runs={runs} />}
        />
      </SeenDayCard>
      {asks ? children : null}
    </>
  );
}

export function DayReport(props: DayReportProps) {
  const day = reportDay(props.data);
  return day ? <ReportOfDay {...props} day={day} /> : props.children;
}
