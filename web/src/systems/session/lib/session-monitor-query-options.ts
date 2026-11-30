import type { ComputerId } from "@/lib/computer-scope";
import { queryOptions } from "@tanstack/react-query";

import { fetchSessionMonitors } from "../adapters/session-monitor-api";
import { sessionKeys } from "./query-keys";

/**
 * The session's monitors. Every monitor start, cancel, or delivery upserts the
 * session on the catalog stream, which invalidates this read.
 */
export function sessionMonitorsOptions(
  workspaceId: string,
  sessionId: string,
  computerId?: ComputerId
) {
  return queryOptions({
    queryKey: sessionKeys.forComputer(computerId).monitors(workspaceId, sessionId),
    queryFn: ({ signal }) => fetchSessionMonitors(workspaceId, sessionId, signal, computerId),
    enabled: workspaceId !== "" && sessionId !== "",
    staleTime: 5_000,
    refetchOnWindowFocus: false,
    retry: false,
  });
}
