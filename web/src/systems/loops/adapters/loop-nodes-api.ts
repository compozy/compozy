import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { ProfileMutationScopeParams } from "@/systems/profiles";
import {
  apiClient,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";

import { LoopLifecycleConflictError, LoopsApiError, reasonEnvelope } from "./loops-api-errors";
import type {
  LoopBulkNodeAmendRequest,
  LoopBulkNodeReasonRequest,
  LoopBulkNodeResponse,
  LoopNodeInventoryAggregateFilter,
  LoopNodeInventoryFilter,
  LoopNodeInventoryResponse,
  LoopNodeMutationRequest,
  LoopNodeMutationResult,
  LoopNodePauseRequest,
  LoopNodeResumeRequest,
} from "../types";

/**
 * The node lifecycle API service (task_07 contract). Every verb posts to
 * `/loop-runs/{run_id}/nodes/{node_id}/<verb>` and returns the shared structured
 * answer, so the UI never has to guess what committed: `ok`, the node's post-commit
 * `control`, and the provenance the daemon recorded.
 *
 * Conflict status codes are preserved on the thrown error (409 idempotent /
 * already-in-that-state, 422 invalid transition) because the run page renders
 * those as *information*, not as failures — see `loopControlAnswer`.
 */

interface RunPath {
  workspaceId: string;
  runId: string;
}

interface NodePath extends RunPath {
  nodeId: string;
}

function nodeControlError(
  verb: string,
  nodeId: string,
  response: Response,
  error: unknown
): LoopsApiError {
  if (response.status === 404) {
    return new LoopsApiError(
      m.loops_loop_run_or_node_not_found_nodeid({ nodeId }, { locale: getLocale() }),
      404
    );
  }
  // 409 and 422 are the daemon's deterministic answers, not transport failures.
  // Keep the reason code and its details so the page can say which state won.
  if (response.status === 409 || response.status === 422) {
    const { code, details } = reasonEnvelope(error);
    return new LoopLifecycleConflictError(
      defaultApiErrorMessage(
        m.loops_cannot_verb_node_nodeid({ verb, nodeId }, { locale: getLocale() }),
        response,
        error
      ),
      response.status,
      code,
      details
    );
  }
  return new LoopsApiError(
    defaultApiErrorMessage(
      m.loops_failed_to_verb_node_nodeid({ verb, nodeId }, { locale: getLocale() }),
      response,
      error
    ),
    response.status
  );
}

export async function listLoopNodes(
  workspaceId: string,
  filters: LoopNodeInventoryFilter,
  signal?: AbortSignal
): Promise<LoopNodeInventoryResponse> {
  const { data, error, response } = await apiClient.GET(
    "/api/workspaces/{workspace_id}/loop-nodes",
    {
      params: { path: { workspace_id: workspaceId }, query: filters },
      signal,
    }
  );
  const failureMessage = filters.state
    ? m.loops_failed_to_fetch_state_nodes({ state: filters.state }, { locale: getLocale() })
    : m.loops_failed_to_fetch_loop_nodes({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) {
    throw new LoopsApiError(
      defaultApiErrorMessage(failureMessage, response, error),
      response.status
    );
  }
  return requireResponseData(data, response, failureMessage);
}

export async function listLoopNodesAggregate(
  filters: LoopNodeInventoryAggregateFilter = {},
  signal?: AbortSignal
): Promise<LoopNodeInventoryResponse> {
  const { data, error, response } = await apiClient.GET("/api/loop-nodes", {
    params: { query: filters },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new LoopsApiError(
      defaultApiErrorMessage(
        m.loops_failed_to_fetch_loop_nodes({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.loops_failed_to_fetch_loop_nodes({}, { locale: getLocale() })
  );
}

export async function pauseLoopNode(
  { workspaceId, runId, nodeId }: NodePath,
  body: LoopNodePauseRequest,
  signal?: AbortSignal,
  scope: ProfileMutationScopeParams = { profile: "default" }
): Promise<LoopNodeMutationResult> {
  const { data, error, response } = await apiClient.POST(
    "/api/workspaces/{workspace_id}/loop-runs/{run_id}/nodes/{node_id}/pause",
    {
      params: { path: { workspace_id: workspaceId, run_id: runId, node_id: nodeId }, query: scope },
      body,
      signal,
    }
  );
  if (apiRequestFailed(response, error))
    throw nodeControlError(m.loops_pause_3({}, { locale: getLocale() }), nodeId, response, error);
  return requireResponseData(
    data,
    response,
    m.loops_failed_to_pause_node_nodeid({ nodeId }, { locale: getLocale() })
  );
}

export async function resumeLoopNode(
  { workspaceId, runId, nodeId }: NodePath,
  body: LoopNodeResumeRequest,
  signal?: AbortSignal,
  scope: ProfileMutationScopeParams = { profile: "default" }
): Promise<LoopNodeMutationResult> {
  const { data, error, response } = await apiClient.POST(
    "/api/workspaces/{workspace_id}/loop-runs/{run_id}/nodes/{node_id}/resume",
    {
      params: { path: { workspace_id: workspaceId, run_id: runId, node_id: nodeId }, query: scope },
      body,
      signal,
    }
  );
  if (apiRequestFailed(response, error))
    throw nodeControlError(m.loops_resume_2({}, { locale: getLocale() }), nodeId, response, error);
  return requireResponseData(
    data,
    response,
    m.loops_failed_to_resume_node_nodeid({ nodeId }, { locale: getLocale() })
  );
}

export async function cancelLoopNode(
  { workspaceId, runId, nodeId }: NodePath,
  body: LoopNodeMutationRequest = {},
  signal?: AbortSignal,
  scope: ProfileMutationScopeParams = { profile: "default" }
): Promise<LoopNodeMutationResult> {
  const { data, error, response } = await apiClient.POST(
    "/api/workspaces/{workspace_id}/loop-runs/{run_id}/nodes/{node_id}/cancel",
    {
      params: { path: { workspace_id: workspaceId, run_id: runId, node_id: nodeId }, query: scope },
      body,
      signal,
    }
  );
  if (apiRequestFailed(response, error))
    throw nodeControlError(m.loops_cancel_3({}, { locale: getLocale() }), nodeId, response, error);
  return requireResponseData(
    data,
    response,
    m.loops_failed_to_cancel_node_nodeid({ nodeId }, { locale: getLocale() })
  );
}

export async function requeueLoopNode(
  { workspaceId, runId, nodeId }: NodePath,
  body: LoopNodeMutationRequest = {},
  signal?: AbortSignal,
  scope: ProfileMutationScopeParams = { profile: "default" }
): Promise<LoopNodeMutationResult> {
  const { data, error, response } = await apiClient.POST(
    "/api/workspaces/{workspace_id}/loop-runs/{run_id}/nodes/{node_id}/requeue",
    {
      params: { path: { workspace_id: workspaceId, run_id: runId, node_id: nodeId }, query: scope },
      body,
      signal,
    }
  );
  if (apiRequestFailed(response, error))
    throw nodeControlError(m.loops_requeue({}, { locale: getLocale() }), nodeId, response, error);
  return requireResponseData(
    data,
    response,
    m.loops_failed_to_requeue_node_nodeid({ nodeId }, { locale: getLocale() })
  );
}

function bulkControlError(action: string, response: Response, error: unknown): LoopsApiError {
  if (response.status === 404) {
    return new LoopsApiError(m.loops_loop_run_not_found({}, { locale: getLocale() }), 404);
  }
  if (response.status === 409 || response.status === 422) {
    const { code, details } = reasonEnvelope(error);
    return new LoopLifecycleConflictError(
      defaultApiErrorMessage(
        m.loops_cannot_action_quarantined_nodes({ action }, { locale: getLocale() }),
        response,
        error
      ),
      response.status,
      code,
      details
    );
  }
  return new LoopsApiError(
    defaultApiErrorMessage(
      m.loops_failed_to_action_quarantined_nodes({ action }, { locale: getLocale() }),
      response,
      error
    ),
    response.status
  );
}

export async function bulkRequeueLoopNodes(
  { workspaceId, runId }: RunPath,
  body: LoopBulkNodeReasonRequest,
  signal?: AbortSignal,
  scope: ProfileMutationScopeParams = { profile: "default" }
): Promise<LoopBulkNodeResponse> {
  const { data, error, response } = await apiClient.POST(
    "/api/workspaces/{workspace_id}/loop-runs/{run_id}/nodes/requeue",
    {
      params: { path: { workspace_id: workspaceId, run_id: runId }, query: scope },
      body,
      signal,
    }
  );
  if (apiRequestFailed(response, error))
    throw bulkControlError(m.loops_requeue({}, { locale: getLocale() }), response, error);
  return requireResponseData(
    data,
    response,
    m.loops_failed_to_requeue_quarantined_nodes({}, { locale: getLocale() })
  );
}

export async function bulkCancelLoopNodes(
  { workspaceId, runId }: RunPath,
  body: LoopBulkNodeReasonRequest,
  signal?: AbortSignal,
  scope: ProfileMutationScopeParams = { profile: "default" }
): Promise<LoopBulkNodeResponse> {
  const { data, error, response } = await apiClient.POST(
    "/api/workspaces/{workspace_id}/loop-runs/{run_id}/nodes/cancel",
    {
      params: { path: { workspace_id: workspaceId, run_id: runId }, query: scope },
      body,
      signal,
    }
  );
  if (apiRequestFailed(response, error))
    throw bulkControlError(m.loops_cancel_3({}, { locale: getLocale() }), response, error);
  return requireResponseData(
    data,
    response,
    m.loops_failed_to_cancel_quarantined_nodes({}, { locale: getLocale() })
  );
}

export async function bulkAmendLoopNodes(
  { workspaceId, runId }: RunPath,
  body: LoopBulkNodeAmendRequest,
  signal?: AbortSignal,
  scope: ProfileMutationScopeParams = { profile: "default" }
): Promise<LoopBulkNodeResponse> {
  const { data, error, response } = await apiClient.POST(
    "/api/workspaces/{workspace_id}/loop-runs/{run_id}/nodes/amend",
    {
      params: { path: { workspace_id: workspaceId, run_id: runId }, query: scope },
      body,
      signal,
    }
  );
  if (apiRequestFailed(response, error))
    throw bulkControlError(m.loops_amend_2({}, { locale: getLocale() }), response, error);
  return requireResponseData(
    data,
    response,
    m.loops_failed_to_amend_quarantined_nodes({}, { locale: getLocale() })
  );
}
