import { queryOptions } from "@tanstack/react-query";

import { listSessionPanels, type PanelScope } from "../adapters/session-panels-api";
import type { PanelDescriptor } from "../types";

/**
 * Badges and health live in daemon memory with no push channel, so the session window reads the
 * panel list again on this interval while it shows the session.
 */
export const SESSION_PANELS_REFETCH_MS = 10_000;

export const sessionPanelKeys = {
  all: ["session-panels"] as const,
  list: (scope: PanelScope) =>
    [...sessionPanelKeys.all, scope.workspaceId, scope.sessionId, scope.profile ?? ""] as const,
};

export function sessionPanelsOptions(scope: PanelScope, enabled = true) {
  return queryOptions({
    queryKey: sessionPanelKeys.list(scope),
    queryFn: ({ signal }) => listSessionPanels(scope, signal),
    enabled: enabled && scope.workspaceId !== "" && scope.sessionId !== "",
    refetchInterval: SESSION_PANELS_REFETCH_MS,
    refetchOnWindowFocus: false,
    staleTime: 5_000,
    retry: false,
    select: data => sortedPanels(data.panels),
  });
}

/** Head order (ADR-011 decision 4): extension name, then panel id. */
export function sortedPanels(panels: readonly PanelDescriptor[]): PanelDescriptor[] {
  return [...panels].sort(
    (left, right) =>
      left.extension.localeCompare(right.extension) || left.id.localeCompare(right.id)
  );
}

