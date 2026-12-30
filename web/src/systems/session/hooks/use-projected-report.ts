import type { SessionReportData } from "@compozy/client-core";
import { type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useQuery } from "@tanstack/react-query";

import { agentInstanceProjectedReportsOptions, useAgentInstancesState } from "@/systems/agent";

import { reportPayload, withProjection } from "../lib/session-report";

const NO_INSTANCE = { id: "", profile_name: "" };

/** Check-in reports whose picks, dispositions, read audit, and tool calls the daemon keeps live. */
function isProjected(data: SessionReportData, locale: Locale) {
  return (
    data.kind === "activity" ||
    data.kind === "scheduled_briefing" ||
    data.kind === "failure" ||
    (data.kind === "proposal" && reportPayload(data, locale).picksTracked)
  );
}

/**
 * A transcript report's instance, and the report with the daemon's live projection laid over it
 * from one shared read of the instance's kept reports. Older reports, and ones past the daemon's
 * keep, stand as published.
 */
export function useProjectedReport(published: SessionReportData) {
  const locale = useLocale();

  const computerId = useCurrentComputerId();
  const { instances, settled } = useAgentInstancesState(computerId);
  const tracked = isProjected(published, locale);
  const instance = instances.find(candidate => candidate.id === published.instance_id);
  const { data: projected, isLoading } = useQuery({
    ...agentInstanceProjectedReportsOptions(instance ?? NO_INSTANCE, computerId),
    enabled: Boolean(instance) && tracked,
    select: reports => reports.find(report => report.id === published.report_id) ?? null,
  });
  // Wait for the held flags before an actionable proposal can record an impression.
  const projection =
    tracked && published.kind === "proposal" && (!settled || isLoading)
      ? { proposals: [] }
      : projected;
  return { data: withProjection(published, projection), instance, instances };
}
