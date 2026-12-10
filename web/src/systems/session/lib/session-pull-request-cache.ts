import type { QueryClient } from "@tanstack/react-query";

import type { SessionPayload } from "../types";
import { sessionFromCatalogPages } from "./session-catalog-options";
import { sessionKeys } from "./query-keys";
import { sessionOpenPullRequestNumber } from "./session-pull-request";

function isSessionPayload(value: unknown, sessionId: string): value is SessionPayload {
  return typeof value === "object" && value !== null && (value as SessionPayload).id === sessionId;
}

/**
 * The open PR of a session already in the client's read model: its by-id reads
 * first, then any loaded catalog page. Edge-driven surfaces (the finished
 * toast) name a PR only when a read has reported it; they never fetch for it.
 */
export function cachedSessionOpenPullRequestNumber(
  queryClient: QueryClient,
  sessionId: string
): number | null {
  for (const [, data] of queryClient.getQueriesData({
    queryKey: sessionKeys.byIdRoot(sessionId),
  })) {
    if (isSessionPayload(data, sessionId)) return sessionOpenPullRequestNumber(data);
  }
  for (const [, data] of queryClient.getQueriesData({ queryKey: sessionKeys.lists() })) {
    const session = sessionFromCatalogPages(data, sessionId);
    if (session) return sessionOpenPullRequestNumber(session);
  }
  return null;
}
