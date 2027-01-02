import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useInfiniteQuery, useQueries, useQuery } from "@tanstack/react-query";

import { goalRefetchInterval } from "../lib/linked-goal";
import {
  sessionScopedDetailOptions,
  sessionGoalOptions,
  sessionRecapOptions,
  sessionUsageOptions,
  sessionsListOptions,
} from "../lib/query-options";
import {
  flattenSessionPages,
  normalizeSessionListFilters,
  sessionListTotal,
} from "../lib/session-list-query";
import type { SessionListFilters, SessionState } from "../types";
import { useProfileReadScope } from "@/systems/profiles";
import { useActiveWorkspace } from "@/systems/workspace";
import { useSessionDeletionPending, useSessionDeletedByOperator } from "./use-session-actions";

interface UseSessionsOptions {
  computerId?: ComputerId;
  enabled?: boolean;
  filters?: Omit<
    SessionListFilters,
    "workspace_id" | "all_workspaces" | "profile" | "all_profiles"
  >;
}

export function useSessions(workspace: string | null = null, options?: UseSessionsOptions) {
  // The profile scope is applied here rather than at each call site: every
  // session read is server-scoped, and folding it into the filters means the
  // query key partitions by profile for free, so a switch cannot show the
  // previous profile's rows while the new page loads.
  const { params } = useProfileReadScope();
  const filters = normalizeSessionListFilters({
    ...options?.filters,
    ...(workspace ? { workspace_id: workspace } : { all_workspaces: true }),
    ...(isRemoteComputerId(options?.computerId) ? { all_profiles: true } : params),
  });
  const query = useInfiniteQuery({
    ...sessionsListOptions(filters, options?.computerId),
    enabled: options?.enabled ?? true,
  });

  return {
    ...query,
    data: flattenSessionPages(query.data),
    total: sessionListTotal(query.data),
  };
}

export function useSession(id: string, explicitComputerId?: ComputerId) {
  const computerId = useCurrentComputerId(explicitComputerId);
  const { params } = useProfileReadScope();
  const pending = useSessionDeletionPending(id, computerId);
  const deleted = useSessionDeletedByOperator(id, computerId);
  return useQuery(
    sessionScopedDetailOptions(
      id,
      isRemoteComputerId(computerId) ? { all_profiles: true } : params,
      {
        computerId,
        enabled: !pending && !deleted,
      }
    )
  );
}

/**
 * Several sessions by id in one read, each on `useSession`'s cache entry. A surface that lists
 * the asks of many sessions reads them here, so the list keeps one stable order.
 */
export function useSessionDetails(ids: readonly string[], explicitComputerId?: ComputerId) {
  const computerId = useCurrentComputerId(explicitComputerId);
  const { params } = useProfileReadScope();
  return useQueries({
    queries: ids.map(id =>
      sessionScopedDetailOptions(
        id,
        isRemoteComputerId(computerId) ? { all_profiles: true } : params,
        {
          computerId,
        }
      )
    ),
  });
}

/**
 * A session's id and lineage, sharing `useSession`'s cache entry without polling it or
 * re-rendering on the rest of its live detail.
 */
export function useSessionLineage(id: string, enabled = true, computerId?: ComputerId) {
  const { params } = useProfileReadScope();
  const pending = useSessionDeletionPending(id, computerId);
  const deleted = useSessionDeletedByOperator(id, computerId);
  return useQuery({
    ...sessionScopedDetailOptions(
      id,
      isRemoteComputerId(computerId) ? { all_profiles: true } : params,
      {
        computerId,
        enabled: enabled && !pending && !deleted,
        liveTail: false,
      }
    ),
    select: session => ({
      id: session.id,
      instance_thread_main_session_id: session.instance_thread_main_session_id,
      lineage: session.lineage && {
        kind: session.lineage.kind,
        parent_session_id: session.lineage.parent_session_id,
        root_session_id: session.lineage.root_session_id,
      },
    }),
  }).data;
}

export function useSessionById(id: string, workspace: string) {
  const { params } = useProfileReadScope();
  const pending = useSessionDeletionPending(id);
  const deleted = useSessionDeletedByOperator(id);
  return useQuery(
    sessionScopedDetailOptions(id, params, {
      enabled: workspace.trim() !== "" && !pending && !deleted,
    })
  );
}

export function useSessionGoal(
  workspaceId: string,
  sessionId: string,
  enabled = true,
  /** The reader that keeps the Goal of an always-on agent current. Other readers share the cache. */
  alwaysOn = false
) {
  const computerId = useCurrentComputerId();
  return useQuery({
    ...sessionGoalOptions(workspaceId, sessionId, computerId),
    enabled: enabled && workspaceId !== "" && sessionId !== "",
    refetchInterval: query => goalRefetchInterval(query.state.data?.goal, { alwaysOn, computerId }),
  });
}

export function useSessionRecap(id: string, workspace?: string | null, limit?: number) {
  const { runtimeWorkspaceId } = useActiveWorkspace();
  const workspaceId = workspace ?? runtimeWorkspaceId ?? "";
  return useQuery(sessionRecapOptions(workspaceId, id, limit));
}

export function useSessionUsage(
  id: string,
  workspace?: string | null,
  sessionState?: SessionState | null,
  options?: { enabled?: boolean }
) {
  const { runtimeWorkspaceId } = useActiveWorkspace();
  const workspaceId = workspace ?? runtimeWorkspaceId ?? "";
  return useQuery({
    ...sessionUsageOptions(workspaceId, id, sessionState, useCurrentComputerId()),
    enabled: Boolean(workspaceId) && Boolean(id) && (options?.enabled ?? true),
  });
}
