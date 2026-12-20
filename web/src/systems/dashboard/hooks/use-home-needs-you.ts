import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import { useQuery } from "@tanstack/react-query";

import { loopRequestAttentionOptions, type LoopRequestListResult } from "@/systems/loops";
import {
  attentionNotificationsOptions,
  type AttentionNotifications,
} from "@/systems/notifications";
import { useProfileReadScope } from "@/systems/profiles";
import { useSessions, type SessionPayload } from "@/systems/session";
import { USER_SCOPE_SELECTOR } from "@/systems/workspace";

import { projectHomeNeedsYouItems } from "../lib/home-needs-you";
import type { HomeScope } from "../lib/home-scope";
import { homeNeedsYouSessionFilters } from "../lib/home-working-now-query";
import { homeLoopAttentionNodesOptions } from "../lib/query-options";
import type {
  HomeLoopAttentionNodesResponse,
  HomeNeedsYouModel,
  HomeWorkingNowStatus,
} from "../types";

const NO_NAMES: ReadonlyMap<string, string> = new Map();

function deriveStatus(
  hasItems: boolean,
  anyLoading: boolean,
  anyError: boolean
): HomeWorkingNowStatus {
  if (hasItems) {
    return anyError ? "partial" : "ready";
  }
  if (anyLoading) {
    return "loading";
  }
  return anyError ? "error" : "ready";
}

function firstErrorMessage(...errors: unknown[]): string | null {
  for (const error of errors) {
    if (error instanceof Error && error.message.trim()) {
      return error.message;
    }
  }
  return null;
}

interface NeedsYouQueryBundle {
  scope: HomeScope;
  workspaceNames: ReadonlyMap<string, string>;
  sessionsQuery: {
    data?: SessionPayload[];
    total?: number;
    isLoading: boolean;
    isError: boolean;
    error?: unknown;
  };
  requestsQuery: {
    data?: LoopRequestListResult;
    isLoading: boolean;
    isError: boolean;
    error?: unknown;
  };
  nodesQuery: {
    data?: HomeLoopAttentionNodesResponse;
    isLoading: boolean;
    isError: boolean;
    error?: unknown;
  };
  bellQuery: {
    data?: AttentionNotifications;
    isError: boolean;
  };
}

function buildNeedsYouModel(
  {
    scope,
    workspaceNames,
    sessionsQuery,
    requestsQuery,
    nodesQuery,
    bellQuery,
  }: NeedsYouQueryBundle,
  locale: Locale = getLocale()
): HomeNeedsYouModel {
  const sessions = sessionsQuery.isError ? [] : (sessionsQuery.data ?? []);
  const loopRequests = requestsQuery.isError ? [] : (requestsQuery.data?.items ?? []);
  const loopNodes = nodesQuery.isError ? [] : (nodesQuery.data?.items ?? []);
  const bellItems = bellQuery.isError ? [] : (bellQuery.data?.items ?? []);

  const fallbackWorkspaceId =
    scope.loopTarget.kind === "workspace" && scope.loopTarget.workspaceId !== USER_SCOPE_SELECTOR
      ? scope.loopTarget.workspaceId
      : "";

  const projected = projectHomeNeedsYouItems(
    {
      sessions,
      loopRequests,
      loopNodes,
      bellItems,
      allProjects: scope.dataScope.kind === "all",
      fallbackWorkspaceId,
      workspaceNames,
    },
    locale
  );

  const sessionTotal = sessionsQuery.isError
    ? 0
    : typeof sessionsQuery.total === "number"
      ? sessionsQuery.total
      : sessions.length;
  const requestTotal = requestsQuery.isError
    ? 0
    : (requestsQuery.data?.aggregates.pending ?? loopRequests.length);
  const total =
    sessionTotal + requestTotal + projected.uniqueLoopNodeCount + projected.safetyHookCount;
  const hasMoreTotal = !nodesQuery.isError && Boolean(nodesQuery.data?.next_cursor);

  const anyLoading = sessionsQuery.isLoading || requestsQuery.isLoading || nodesQuery.isLoading;
  const anyError = sessionsQuery.isError || requestsQuery.isError || nodesQuery.isError;
  const errorMessage = anyError
    ? firstErrorMessage(sessionsQuery.error, requestsQuery.error, nodesQuery.error)
    : null;

  return {
    items: projected.items,
    total,
    hasMoreTotal,
    snapshot: bellQuery.isError ? undefined : bellQuery.data?.snapshot,
    status: deriveStatus(projected.items.length > 0, anyLoading, anyError),
    errorMessage,
  };
}

/**
 * Reads every Home Needs-you source within the active workspace and profile scope:
 * active attention sessions, pending Loop requests, Loop nodes needing action
 * (including quarantined nodes), and retired `task.run.pre_claim` safety hooks.
 */
export function useHomeNeedsYou(
  scope: HomeScope,
  enabled: boolean,
  workspaceNames: ReadonlyMap<string, string> = NO_NAMES
): HomeNeedsYouModel {
  const locale = useLocale();

  const { params: profileScope, destination } = useProfileReadScope();

  const sessionsQuery = useSessions(scope.workspaceParam || null, {
    enabled,
    filters: homeNeedsYouSessionFilters(),
  });
  const requestsQuery = useQuery(
    loopRequestAttentionOptions(scope.loopTarget, profileScope, enabled)
  );
  const nodesQuery = useQuery(
    homeLoopAttentionNodesOptions(scope.loopTarget, profileScope, enabled)
  );
  const bellQuery = useQuery({
    ...attentionNotificationsOptions(destination),
    enabled,
    retry: false,
  });

  return buildNeedsYouModel(
    {
      scope,
      workspaceNames,
      sessionsQuery,
      requestsQuery,
      nodesQuery,
      bellQuery,
    },
    locale
  );
}
