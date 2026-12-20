import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { ProfileScopeParams } from "@/systems/profiles";
import {
  apiClient,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";

import { LoopsApiError, normalizeOptionalText } from "./loops-api-errors";
import type {
  LoopExecutionAggregateFilter,
  LoopExecutionDetail,
  LoopExecutionFilter,
  LoopExecutionListResponse,
  LoopExecutionResultPage,
  LoopExecutionResultQuery,
  LoopExecutionSummary,
  LoopExecutionSummaryFilter,
} from "../types";

interface ExecutionPath {
  workspaceId: string;
  runId: string;
  executionId: string;
}

/** Lists one cursor page of executions for a Loop run. */
export async function listLoopExecutions(
  workspaceId: string,
  runId: string,
  filters: LoopExecutionFilter = {},
  signal?: AbortSignal,
  scope: ProfileScopeParams = { profile: "default" }
): Promise<LoopExecutionListResponse> {
  const { data, error, response } = await apiClient.GET(
    "/api/workspaces/{workspace_id}/loop-runs/{run_id}/executions",
    {
      params: {
        path: { workspace_id: workspaceId, run_id: runId },
        query: {
          ...filters,
          node_id: normalizeOptionalText(filters.node_id),
          cursor: normalizeOptionalText(filters.cursor),
          ...scope,
        },
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    if (response.status === 404)
      throw new LoopsApiError(
        m.loops_loop_run_not_found_runid({ runId }, { locale: getLocale() }),
        404
      );
    throw new LoopsApiError(
      defaultApiErrorMessage(
        m.loops_failed_to_fetch_executions_for_run_runid({ runId }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.loops_failed_to_fetch_executions_for_run_runid({ runId }, { locale: getLocale() })
  );
}

/** Fetches one Loop execution's full metadata record. */
export async function getLoopExecution(
  { workspaceId, runId, executionId }: ExecutionPath,
  signal?: AbortSignal,
  scope: ProfileScopeParams = { profile: "default" }
): Promise<LoopExecutionDetail> {
  const { data, error, response } = await apiClient.GET(
    "/api/workspaces/{workspace_id}/loop-runs/{run_id}/executions/{execution_id}",
    {
      params: {
        path: { workspace_id: workspaceId, run_id: runId, execution_id: executionId },
        query: scope,
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    if (response.status === 404) {
      throw new LoopsApiError(
        m.loops_loop_execution_not_found_executionid({ executionId }, { locale: getLocale() }),
        404
      );
    }
    throw new LoopsApiError(
      defaultApiErrorMessage(
        m.loops_failed_to_fetch_execution_executionid({ executionId }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.loops_failed_to_fetch_execution_executionid({ executionId }, { locale: getLocale() })
  );
}

/** Reads one exact byte page (at most 64 KiB) of a Loop execution result. */
export async function readLoopExecutionResult(
  { workspaceId, runId, executionId }: ExecutionPath,
  query: Omit<LoopExecutionResultQuery, "profile" | "all_profiles"> = {},
  signal?: AbortSignal,
  scope: ProfileScopeParams = { profile: "default" }
): Promise<LoopExecutionResultPage> {
  const { data, error, response } = await apiClient.GET(
    "/api/workspaces/{workspace_id}/loop-runs/{run_id}/executions/{execution_id}/result",
    {
      params: {
        path: { workspace_id: workspaceId, run_id: runId, execution_id: executionId },
        query: { ...query, ...scope },
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    if (response.status === 404) {
      throw new LoopsApiError(
        m.loops_loop_execution_result_not_found_executionid(
          { executionId },
          { locale: getLocale() }
        ),
        404
      );
    }
    throw new LoopsApiError(
      defaultApiErrorMessage(
        m.loops_failed_to_read_result_for_execution_executionid(
          { executionId },
          { locale: getLocale() }
        ),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.loops_failed_to_read_result_for_execution_executionid(
      { executionId },
      { locale: getLocale() }
    )
  );
}

/** Lists Loop executions across workspaces for aggregate/home surfaces. */
export async function listLoopExecutionsAggregate(
  filters: LoopExecutionAggregateFilter = {},
  signal?: AbortSignal
): Promise<LoopExecutionListResponse> {
  const { data, error, response } = await apiClient.GET("/api/loop-executions", {
    params: {
      query: {
        ...filters,
        run_id: normalizeOptionalText(filters.run_id),
        node_id: normalizeOptionalText(filters.node_id),
        cursor: normalizeOptionalText(filters.cursor),
      },
    },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new LoopsApiError(
      defaultApiErrorMessage(
        m.loops_failed_to_fetch_loop_executions({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.loops_failed_to_fetch_loop_executions({}, { locale: getLocale() })
  );
}

/** Reads daily worker and Goal execution outcome rollups across workspaces. */
export async function summarizeLoopExecutions(
  filters: LoopExecutionSummaryFilter = {},
  signal?: AbortSignal
): Promise<LoopExecutionSummary> {
  const { data, error, response } = await apiClient.GET("/api/loop-executions/summary", {
    params: { query: filters },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new LoopsApiError(
      defaultApiErrorMessage(
        m.loops_failed_to_fetch_loop_execution_summary({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.loops_failed_to_fetch_loop_execution_summary({}, { locale: getLocale() })
  );
}
