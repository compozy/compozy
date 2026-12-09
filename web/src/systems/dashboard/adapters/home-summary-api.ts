import {
  apiClient,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { LoopBreadthTarget } from "@/systems/workspace";

import type { HomeSummaryWorkspaceScope } from "../lib/home-scope";
import type {
  HomeFinishedSessionsSummary,
  HomeLoopAttentionNodesResponse,
  HomeLoopExecutionsSummary,
} from "../types";
import { DashboardApiError } from "./dashboard-api-errors";

export interface HomeSummaryRequest {
  scope: HomeSummaryWorkspaceScope;
  endedSince: string;
  tzOffsetMinutes: number;
  profileScope: ProfileScopeParams;
}

function profileWireParams(scope: ProfileScopeParams): {
  profile?: string;
  all_profiles?: boolean;
} {
  return "all_profiles" in scope ? { all_profiles: true } : { profile: scope.profile };
}

/** Daily terminal worker and Goal-segment Loop execution counts (`GET /api/loop-executions/summary`). */
export async function getHomeLoopExecutionsSummary(
  request: HomeSummaryRequest,
  signal?: AbortSignal
): Promise<HomeLoopExecutionsSummary> {
  const { data, error, response } = await apiClient.GET("/api/loop-executions/summary", {
    params: {
      query: {
        ...request.scope,
        ended_since: request.endedSince,
        group_by: "day",
        tz_offset_minutes: request.tzOffsetMinutes,
        ...profileWireParams(request.profileScope),
      },
    },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new DashboardApiError(
      defaultApiErrorMessage("Failed to fetch Loop outcomes summary", response, error),
      response.status
    );
  }
  return requireResponseData(data, response, "Failed to fetch Loop outcomes summary");
}

/** Daily normally-finished user session counts (`GET /api/sessions/finished-summary`). */
export async function getHomeFinishedSessionsSummary(
  request: HomeSummaryRequest,
  signal?: AbortSignal
): Promise<HomeFinishedSessionsSummary> {
  const { data, error, response } = await apiClient.GET("/api/sessions/finished-summary", {
    params: {
      query: {
        ...request.scope,
        ended_since: request.endedSince,
        group_by: "day",
        tz_offset_minutes: request.tzOffsetMinutes,
        ...profileWireParams(request.profileScope),
      },
    },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new DashboardApiError(
      defaultApiErrorMessage("Failed to fetch finished sessions summary", response, error),
      response.status
    );
  }
  return requireResponseData(data, response, "Failed to fetch finished sessions summary");
}

/**
 * Loop nodes needing operator action (including quarantined nodes) over one workspace
 * or the All projects aggregate (`GET /api/loop-nodes?attention=true`).
 */
export async function listHomeAttentionLoopNodes(
  target: LoopBreadthTarget,
  profileScope: ProfileScopeParams,
  limit: number,
  signal?: AbortSignal
): Promise<HomeLoopAttentionNodesResponse> {
  if (target.kind === "aggregate") {
    const { data, error, response } = await apiClient.GET("/api/loop-nodes", {
      params: {
        query: {
          ...target.params,
          attention: true,
          limit,
          ...profileWireParams(profileScope),
        },
      },
      signal,
    });
    if (apiRequestFailed(response, error)) {
      throw new DashboardApiError(
        defaultApiErrorMessage("Failed to fetch Loop attention nodes", response, error),
        response.status
      );
    }
    return requireResponseData(data, response, "Failed to fetch Loop attention nodes");
  }

  const { data, error, response } = await apiClient.GET(
    "/api/workspaces/{workspace_id}/loop-nodes",
    {
      params: {
        path: { workspace_id: target.workspaceId },
        query: {
          attention: true,
          limit,
          ...profileWireParams(profileScope),
        },
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throw new DashboardApiError(
      defaultApiErrorMessage("Failed to fetch Loop attention nodes", response, error),
      response.status
    );
  }
  return requireResponseData(data, response, "Failed to fetch Loop attention nodes");
}
