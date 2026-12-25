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
  LoopInputValidationError,
  LoopRequestError,
  LoopsApiError,
  LoopTimetravelError,
  inputValidationPayload,
  reasonEnvelope,
} from "./loops-api-errors";
import type {
  LoopAmendRequest,
  LoopAmendResult,
  LoopDiff,
  LoopDiffQuery,
  LoopForkRequest,
  LoopForkResult,
  LoopRerunRequest,
  LoopRerunResult,
} from "../types";

interface RunPath {
  workspaceId: string;
  runId: string;
}

interface NodePath extends RunPath {
  nodeId: string;
}

const TIMETRAVEL_REASON_STATUSES = new Set([403, 404, 409, 422]);

function timetravelError(action: string, response: Response, error: unknown): LoopsApiError {
  const validation = inputValidationPayload(error);
  if (response.status === 422 && validation) return new LoopInputValidationError(validation);
  if (TIMETRAVEL_REASON_STATUSES.has(response.status)) {
    const { code, details } = reasonEnvelope(error);
    return new LoopTimetravelError(
      defaultApiErrorMessage(
        m.loops_cannot_action({ action }, { locale: getLocale() }),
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
      m.loops_failed_to_action({ action }, { locale: getLocale() }),
      response,
      error
    ),
    response.status
  );
}

export async function diffLoopRun(
  { workspaceId, runId }: RunPath,
  query: LoopDiffQuery = {},
  signal?: AbortSignal,
  scope: ProfileScopeParams = { profile: "default" }
): Promise<LoopDiff> {
  const { data, error, response } = await apiClient.GET(
    "/api/workspaces/{workspace_id}/loop-runs/{run_id}/diff",
    {
      params: { path: { workspace_id: workspaceId, run_id: runId }, query: { ...query, ...scope } },
      signal,
    }
  );
  if (apiRequestFailed(response, error))
    throw timetravelError(m.loops_compare_this_run({}, { locale: getLocale() }), response, error);
  return requireResponseData(
    data,
    response,
    m.loops_failed_to_compare_run_runid({ runId }, { locale: getLocale() })
  );
}

export async function rerunLoopRun(
  { workspaceId, runId }: RunPath,
  body: LoopRerunRequest,
  signal?: AbortSignal,
  scope: ProfileMutationScopeParams = { profile: "default" }
): Promise<LoopRerunResult> {
  const { data, error, response } = await apiClient.POST(
    "/api/workspaces/{workspace_id}/loop-runs/{run_id}/rerun",
    {
      params: { path: { workspace_id: workspaceId, run_id: runId }, query: scope },
      body,
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throw timetravelError(
      m.loops_rerun_from_from_node({ from_node: body.from_node }, { locale: getLocale() }),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.loops_failed_to_rerun_run_runid({ runId }, { locale: getLocale() })
  );
}

export async function forkLoopRun(
  { workspaceId, runId }: RunPath,
  body: LoopForkRequest,
  signal?: AbortSignal,
  scope: ProfileMutationScopeParams = { profile: "default" }
): Promise<LoopForkResult> {
  const { data, error, response } = await apiClient.POST(
    "/api/workspaces/{workspace_id}/loop-runs/{run_id}/fork",
    {
      params: { path: { workspace_id: workspaceId, run_id: runId }, query: scope },
      body,
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throw timetravelError(
      m.loops_fork_from_generation_generation(
        { generation: body.generation },
        { locale: getLocale() }
      ),
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.loops_failed_to_fork_run_runid({ runId }, { locale: getLocale() })
  );
}

const AMEND_REASON_STATUSES = new Set([403, 409, 422]);

export async function amendLoopNode(
  { workspaceId, runId, nodeId }: NodePath,
  body: LoopAmendRequest,
  signal?: AbortSignal,
  scope: ProfileMutationScopeParams = { profile: "default" }
): Promise<LoopAmendResult> {
  const { data, error, response } = await apiClient.POST(
    "/api/workspaces/{workspace_id}/loop-runs/{run_id}/nodes/{node_id}/amend",
    {
      params: { path: { workspace_id: workspaceId, run_id: runId, node_id: nodeId }, query: scope },
      body,
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    if (response.status === 404) {
      throw new LoopsApiError(
        m.loops_loop_run_or_node_not_found_nodeid({ nodeId }, { locale: getLocale() }),
        404
      );
    }
    if (AMEND_REASON_STATUSES.has(response.status)) {
      const validation = inputValidationPayload(error);
      if (validation) throw new LoopInputValidationError(validation);
      const { code, details } = reasonEnvelope(error);
      throw new LoopRequestError(
        defaultApiErrorMessage(
          m.loops_cannot_amend_node_nodeid({ nodeId }, { locale: getLocale() }),
          response,
          error
        ),
        response.status,
        code,
        details
      );
    }
    throw new LoopsApiError(
      defaultApiErrorMessage(
        m.loops_failed_to_amend_node_nodeid({ nodeId }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.loops_failed_to_amend_node_nodeid({ nodeId }, { locale: getLocale() })
  );
}
