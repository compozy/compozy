import type { SessionReportData } from "@compozy/client-core";
import { type Locale } from "@compozy/i18n";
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
  type AgentInstanceAway,
  type AgentInstancePayload,
  type AgentInstanceReport,
} from "@/systems/agent";

import { deriveAwayDigest } from "../lib/session-away";
import { EMPTY_HIDDEN_REPORTS } from "../lib/session-hidden-reports-context-value";
import { reportAgent } from "../lib/session-report-identity";

type ThreadMessageLike = { role?: string; content?: unknown };

function resolveReportInstances(
  reports: readonly SessionReportData[],
  instances: readonly AgentInstancePayload[]
): AgentInstancePayload[] {
  if (reports.length === 0) return [];
  const instanceById = new Map(instances.map(instance => [instance.id, instance]));
  const matched: AgentInstancePayload[] = [];
  const seen = new Set<string>();
  for (const report of reports) {
    if (seen.has(report.instance_id)) continue;
    seen.add(report.instance_id);
    const instance = instanceById.get(report.instance_id);
    if (instance) matched.push(instance);
  }
  return matched;
}

function collectInstanceHiddenReportIds({
  instance,
  reports,
  away,
  indeterminate,
  messages,
  fallbackLabel,
  now,
  locale,
}: {
  instance: AgentInstancePayload;
  reports: readonly SessionReportData[];
  away: AgentInstanceAway | null | undefined;
  indeterminate: readonly AgentInstanceReport[] | undefined;
  messages: readonly ThreadMessageLike[];
  fallbackLabel: string;
  now: number;
  locale: Locale;
}): string[] {
  if (!away) return [];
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
  if (!digest) return [];
  const unsureIds = new Set(indeterminate?.map(report => report.id));
  const hidden: string[] = [];
  for (const report of reports) {
    if (report.instance_id !== instance.id) continue;
    // Mirrors SessionReportPart: omit non-leading reports folded into the
    // away digest unless they still carry an indeterminate-delivery note.
    const showDigest = digest.firstReportId === report.report_id;
    const showBody = !digest.foldedIds.has(report.report_id);
    const showUnsure = unsureIds.has(report.report_id) && report.kind !== "proposal";
    if (!showDigest && !showBody && !showUnsure) {
      hidden.push(report.report_id);
    }
  }
  return hidden;
}

function collectHiddenReportKey({
  matchedInstances,
  reports,
  awayData,
  indeterminateData,
  messages,
  fallbackLabel,
  now,
  locale,
}: {
  matchedInstances: readonly AgentInstancePayload[];
  reports: readonly SessionReportData[];
  awayData: readonly (AgentInstanceAway | null | undefined)[];
  indeterminateData: readonly (readonly AgentInstanceReport[] | undefined)[];
  messages: readonly ThreadMessageLike[];
  fallbackLabel: string;
  now: number;
  locale: Locale;
}): string {
  if (matchedInstances.length === 0) return "";
  const hidden = matchedInstances.flatMap((instance, index) =>
    collectInstanceHiddenReportIds({
      instance,
      reports,
      away: awayData[index],
      indeterminate: indeterminateData[index],
      messages,
      fallbackLabel,
      now,
      locale,
    })
  );
  return hidden.length > 0 ? [...new Set(hidden)].sort().join("\0") : "";
}

export function useHiddenReportIds(
  reports: readonly SessionReportData[],
  messages: readonly ThreadMessageLike[]
): ReadonlySet<string> {
  const locale = useLocale();
  const computerId = useCurrentComputerId();
  const instances = useAgentInstances(computerId, reports.length > 0);
  const [now] = useState(() => Date.now());

  const matchedInstances = resolveReportInstances(reports, instances);
  const awayQueries = useQueries({
    queries: matchedInstances.map(instance => agentInstanceAwayOptions(instance, computerId)),
  });
  const indeterminateQueries = useQueries({
    queries: matchedInstances.map(instance =>
      agentInstanceIndeterminateReportsOptions(instance, computerId)
    ),
  });

  const hiddenKey = collectHiddenReportKey({
    matchedInstances,
    reports,
    awayData: awayQueries.map(query => query.data),
    indeterminateData: indeterminateQueries.map(query => query.data),
    messages,
    fallbackLabel: m.session_actions_your_agent({}, { locale }),
    now,
    locale,
  });

  return useMemo<ReadonlySet<string>>(
    () => (hiddenKey ? new Set(hiddenKey.split("\0")) : EMPTY_HIDDEN_REPORTS),
    [hiddenKey]
  );
}
