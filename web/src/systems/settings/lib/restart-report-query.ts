import { queryOptions } from "@tanstack/react-query";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import { getDaemonRestart, listDaemonRestarts } from "../adapters/restart-report-api";
import type { RestartScope } from "../types";
import { settingsKeys } from "./query-keys";
import { shouldRetrySettingsQuery } from "./query-options";

/** While some work still starts after the restart. */
const PENDING_POLL_INTERVAL = 3_000;
/** Another device, an agent or a new restart can change the report. */
const RESTING_POLL_INTERVAL = 30_000;

function pollInterval(pending: number): number {
  return pending > 0 ? PENDING_POLL_INTERVAL : RESTING_POLL_INTERVAL;
}

/** The restarts that the daemon keeps, newest first. */
export function restartHistoryOptions(computerId: ComputerId, scope: RestartScope) {
  return queryOptions({
    queryKey: settingsKeys.forComputer(computerId).restartHistory(scope),
    queryFn: ({ signal }) => listDaemonRestarts(normalizeComputerId(computerId), scope, signal),
    staleTime: PENDING_POLL_INTERVAL,
    refetchInterval: query => pollInterval(query.state.data?.[0]?.counts.pending ?? 0),
    retry: shouldRetrySettingsQuery,
  });
}

/** One report. An empty ID reads nothing. */
export function restartReportOptions(computerId: ComputerId, scope: RestartScope, id: string) {
  return queryOptions({
    queryKey: settingsKeys.forComputer(computerId).restartReport(scope, id),
    queryFn: ({ signal }) => getDaemonRestart(normalizeComputerId(computerId), id, scope, signal),
    enabled: id !== "",
    staleTime: PENDING_POLL_INTERVAL,
    refetchInterval: query => pollInterval(query.state.data?.counts.pending ?? 0),
    retry: shouldRetrySettingsQuery,
  });
}
