import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { ProfileMutationScopeParams } from "@/systems/profiles";
import type { ProfileScopeParams } from "@/systems/profiles";
import {
  apiClient,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";

import {
  inputValidationPayload,
  LoopInputValidationError,
  LoopRequestError,
  LoopsApiError,
  reasonEnvelope,
} from "./loops-api-errors";
import type {
  LoopRequestDetail,
  LoopRequestFilter,
  LoopRequestListResult,
  LoopRespondRequest,
  LoopRespondResult,
} from "../types";

interface RequestPath {
  workspaceId: string;
  runId: string;
  nodeId: string;
  itemIndex?: number;
}

interface RequestDetailPath extends RequestPath {
  generation: number;
}

const REQUEST_ANSWER_STATUSES = new Set([403, 409, 410, 422]);

function requestError(nodeId: string, response: Response, error: unknown): LoopsApiError {
  if (response.status === 404) {
    return new LoopsApiError(
      m.loops_loop_request_not_found_nodeid({ nodeId }, { locale: getLocale() }),
      404
    );
  }
  if (REQUEST_ANSWER_STATUSES.has(response.status)) {
    const validation = inputValidationPayload(error);
    if (validation) return new LoopInputValidationError(validation);
    const { code, details } = reasonEnvelope(error);
    return new LoopRequestError(
      defaultApiErrorMessage(
        m.loops_cannot_answer_request_on_nodeid({ nodeId }, { locale: getLocale() }),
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
      m.loops_failed_to_answer_request_on_nodeid({ nodeId }, { locale: getLocale() }),
      response,
      error
    ),
    response.status
  );
}

export async function listLoopRequests(
  workspaceId: string,
  filters: LoopRequestFilter = {},
  signal?: AbortSignal
): Promise<LoopRequestListResult> {
  const { data, error, response } = await apiClient.GET(
    "/api/workspaces/{workspace_id}/loop-requests",
    {
      params: { path: { workspace_id: workspaceId }, query: filters },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throw new LoopsApiError(
      defaultApiErrorMessage(
        m.loops_failed_to_fetch_loop_requests({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.loops_failed_to_fetch_loop_requests({}, { locale: getLocale() })
  );
}

export async function getLoopRequest(
  { workspaceId, runId, generation, nodeId, itemIndex }: RequestDetailPath,
  signal?: AbortSignal,
  scope: ProfileScopeParams = { profile: "default" }
): Promise<LoopRequestDetail> {
  const { data, error, response } = await apiClient.GET(
    "/api/workspaces/{workspace_id}/loop-runs/{run_id}/nodes/{node_id}/request",
    {
      params: {
        path: { workspace_id: workspaceId, run_id: runId, node_id: nodeId },
        query: {
          ...scope,
          generation,
          ...(itemIndex === undefined ? {} : { item_index: itemIndex }),
        },
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    if (response.status === 404) {
      throw new LoopsApiError(
        m.loops_loop_request_not_found_nodeid({ nodeId }, { locale: getLocale() }),
        404
      );
    }
    throw new LoopsApiError(
      defaultApiErrorMessage(
        m.loops_failed_to_fetch_request_on_nodeid({ nodeId }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.loops_failed_to_fetch_request_on_nodeid({ nodeId }, { locale: getLocale() })
  );
}

export async function respondLoopRequest(
  { workspaceId, runId, nodeId }: RequestPath,
  body: LoopRespondRequest,
  signal?: AbortSignal,
  scope: ProfileMutationScopeParams = { profile: "default" }
): Promise<LoopRespondResult> {
  const { data, error, response } = await apiClient.POST(
    "/api/workspaces/{workspace_id}/loop-runs/{run_id}/nodes/{node_id}/respond",
    {
      params: { path: { workspace_id: workspaceId, run_id: runId, node_id: nodeId }, query: scope },
      body,
      signal,
    }
  );
  if (apiRequestFailed(response, error)) throw requestError(nodeId, response, error);
  return requireResponseData(
    data,
    response,
    m.loops_failed_to_answer_request_on_nodeid({ nodeId }, { locale: getLocale() })
  );
}
