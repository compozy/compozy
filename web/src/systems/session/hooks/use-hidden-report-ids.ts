import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { useQueries } from "@tanstack/react-query";
import { useMemo, useState } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import {
  agentInstanceAwayOptions,
  agentInstanceIndeterminateReportsOptions,
  agentInstancePausedUnattended,
  useAgentInstances,
  type AgentInstancePayload,
} from "@/systems/agent";

import type { SessionReportData } from "../types";
import { deriveAwayDigest } from "../lib/session-away";
import { EMPTY_HIDDEN_REPORTS } from "../lib/session-hidden-reports-context-value";
import { reportAgent } from "../lib/session-report-identity";

export function useHiddenReportIds(
  reports: readonly SessionReportData[],
  messages: readonly { role?: string; content?: unknown }[]
): ReadonlySet<string> {
  const locale = useLocale();
  const computerId = useCurrentComputerId();
  const instances = useAgentInstances(computerId);
  const [now] = useState(() => Date.now());

  const matchedInstances: AgentInstancePayload[] = [];
  const seenInstanceIds = new Set<string>();
  for (const report of reports) {
    if (seenInstanceIds.has(report.instance_id)) continue;
    seenInstanceIds.add(report.instance_id);
    const instance = instances.find(candidate => candidate.id === report.instance_id);
    if (instance) matchedInstances.push(instance);
  }

  const awayQueries = useQueries({
    queries: matchedInstances.map(instance => agentInstanceAwayOptions(instance, computerId)),
  });
  const indeterminateQueries = useQueries({
    queries: matchedInstances.map(instance =>
      agentInstanceIndeterminateReportsOptions(instance, computerId)
    ),
  });

  const fallbackLabel = m.session_actions_your_agent({}, { locale });
  const hiddenIds: string[] = [];
  for (let i = 0; i < matchedInstances.length; i += 1) {
    const instance = matchedInstances[i]!;
    const away = awayQueries[i]?.data;
    if (!away) continue;
    const agent = reportAgent(instance, fallbackLabel);
    const digest = deriveAwayDigest(
      away,
      agent.label,
      now,
      messages,
      {
        held: instance.held_wakes ?? 0,
        pausedNow: agentInstancePausedUnattended(instance),
      },
      locale
    );
    if (!digest) continue;
    const indeterminate = indeterminateQueries[i]?.data;
    const unsureIds = new Set(indeterminate?.map(report => report.id));
    for (const report of reports) {
      if (report.instance_id !== instance.id) continue;
      // Mirrors SessionReportPart: omit non-leading reports folded into the
      // away digest unless they still carry an indeterminate-delivery note.
      const showDigest = digest.firstReportId === report.report_id;
      const showBody = !digest.foldedIds.has(report.report_id);
      const showUnsure = unsureIds.has(report.report_id) && report.kind !== "proposal";
      if (!showDigest && !showBody && !showUnsure) {
        hiddenIds.push(report.report_id);
      }
    }
  }

  const hiddenKey = hiddenIds.length > 0 ? [...new Set(hiddenIds)].sort().join("\0") : "";
  return useMemo<ReadonlySet<string>>(
    () => (hiddenKey ? new Set(hiddenKey.split("\0")) : EMPTY_HIDDEN_REPORTS),
    [hiddenKey]
  );
}
