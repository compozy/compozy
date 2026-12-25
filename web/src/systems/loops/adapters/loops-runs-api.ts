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
  LoopLifecycleConflictError,
  LoopsApiError,
  inputValidationPayload,
  normalizeOptionalText,
  reasonEnvelope,
} from "./loops-api-errors";
import type {
  ApproveLoopRunRequest,
  LoopRunActionResult,
  LoopRunMutationResult,
  LoopRunDetail,
  LoopRunListResult,
  LoopRunsFilter,
  LoopStreamFilter,
  RunLoopRequest,
  RunLoopResult,
} from "../types";

export function buildLoopStreamUrl(
  workspaceId: string,
  runId: string,
  filters: LoopStreamFilter = {},
  scope: ProfileScopeParams = { profile: "default" }
): string {
  const trimmedWorkspace = workspaceId.trim();
  if (trimmedWorkspace === "") {
    throw new LoopsApiError(
      m.loops_workspace_id_is_required_to_build_stream_url({}, { locale: getLocale() }),
      400
    );
  }
  const trimmedRun = runId.trim();
  if (trimmedRun === "") {
    throw new LoopsApiError(
      m.loops_loop_run_id_is_required_to_build_stream({}, { locale: getLocale() }),
      400
    );
  }
  const path = `/api/workspaces/${encodeURIComponent(trimmedWorkspace)}/loop-runs/${encodeURIComponent(
    trimmedRun
  )}/events`;
  const query = new URLSearchParams();
  if ("profile" in scope) query.set("profile", scope.profile);
  else query.set("all_profiles", "true");
  if (filters.after_sequence !== undefined)
    query.set("after_sequence", String(filters.after_sequence));
  return `${path}?${query}`;
}

export async function runLoop(
  workspaceId: string,
  name: string,
  body: RunLoopRequest,
  options: { dry?: boolean; profile?: string } = {},
  signal?: AbortSignal
): Promise<RunLoopResult> {
  const profile = options.profile?.trim();
  const { data, error, response } = await apiClient.POST(
    "/api/workspaces/{workspace_id}/loops/{name}/run",
    {
      params: {
        path: { workspace_id: workspaceId, name },
        // A run is owned work: the profile it is started as decides who the run
        // belongs to, and an omitted selector would hand it to `default`.
        query: {
          ...(options.dry ? { dry: true } : {}),
          ...(profile ? { profile } : {}),
        },
      },
      body,
      signal,
    }
  );

  if (apiRequestFailed(response, error)) {
    if (response.status === 404)
      throw new LoopsApiError(m.loops_loop_not_found_name({ name }, { locale: getLocale() }), 404);
    if (response.status === 422) {
      const validation = inputValidationPayload(error);
      if (validation) throw new LoopInputValidationError(validation);
    }
    if (response.status === 409) {
      throw new LoopsApiError(
        defaultApiErrorMessage(
          m.loops_loop_name_is_already_running({ name }, { locale: getLocale() }),
          response,
          error
        ),
        409
      );
    }
    throw new LoopsApiError(
      defaultApiErrorMessage(
        m.loops_failed_to_run_loop_name({ name }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.loops_failed_to_run_loop_name({ name }, { locale: getLocale() })
  );
}

/**
 * The workspace run list, returned as the server sent it.
 *
 * The envelope keeps its `next_cursor`: a roster that only ever renders the
 * first page still has to be able to say that a second one exists, and a view
 * model cannot recover a continuation token the adapter already dropped. The
 * flattening happens where the view reads it, not here (R09).
 */
export async function listLoopRuns(
  workspaceId: string,
  filters: LoopRunsFilter = {},
  signal?: AbortSignal
): Promise<LoopRunListResult> {
  const { data, error, response } = await apiClient.GET(
    "/api/workspaces/{workspace_id}/loop-runs",
    {
      params: {
        path: { workspace_id: workspaceId },
        query: {
          loop: normalizeOptionalText(filters.loop),
          status: normalizeOptionalText(filters.status),
          origin: normalizeOptionalText(filters.origin),
          origin_session: normalizeOptionalText(filters.origin_session),
          live: filters.live,
          limit: filters.limit,
          cursor: normalizeOptionalText(filters.cursor),
          profile: normalizeOptionalText(filters.profile),
          all_profiles: filters.all_profiles,
        },
      },
      signal,
    }
  );

  if (apiRequestFailed(response, error)) {
    throw new LoopsApiError(
      defaultApiErrorMessage(
        m.loops_failed_to_fetch_loop_runs({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.loops_failed_to_fetch_loop_runs({}, { locale: getLocale() })
  );
}

export async function getLoopRun(
  workspaceId: string,
  runId: string,
  signal?: AbortSignal,
  scope: ProfileScopeParams = { profile: "default" }
): Promise<LoopRunDetail> {
  const { data, error, response } = await apiClient.GET(
    "/api/workspaces/{workspace_id}/loop-runs/{run_id}",
    {
      params: { path: { workspace_id: workspaceId, run_id: runId }, query: scope },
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
        m.loops_failed_to_fetch_loop_run_runid({ runId }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.loops_failed_to_fetch_loop_run_runid({ runId }, { locale: getLocale() })
  );
}

function loopRunControlError(
  action: string,
  runId: string,
  response: Response,
  error: unknown
): LoopsApiError {
  if (response.status === 404)
    return new LoopsApiError(
      m.loops_loop_run_not_found_runid({ runId }, { locale: getLocale() }),
      404
    );
  if (response.status === 409 || response.status === 422) {
    const { code, details } = reasonEnvelope(error);
    return new LoopLifecycleConflictError(
      defaultApiErrorMessage(
        m.loops_cannot_action_loop_run_runid({ action, runId }, { locale: getLocale() }),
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
      m.loops_failed_to_action_loop_run_runid({ action, runId }, { locale: getLocale() }),
      response,
      error
    ),
    response.status
  );
}

export async function pauseLoopRun(
  workspaceId: string,
  runId: string,
  signal?: AbortSignal,
  scope: ProfileMutationScopeParams = { profile: "default" }
): Promise<LoopRunActionResult> {
  const { data, error, response } = await apiClient.POST(
    "/api/workspaces/{workspace_id}/loop-runs/{run_id}/pause",
    {
      params: { path: { workspace_id: workspaceId, run_id: runId }, query: scope },
      body: {},
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throw loopRunControlError(m.loops_pause_3({}, { locale: getLocale() }), runId, response, error);
  }
  return requireResponseData(
    data,
    response,
    m.loops_failed_to_pause_loop_run_runid({ runId }, { locale: getLocale() })
  );
}

export async function resumeLoopRun(
  workspaceId: string,
  runId: string,
  signal?: AbortSignal,
  scope: ProfileMutationScopeParams = { profile: "default" }
): Promise<LoopRunActionResult> {
  const { data, error, response } = await apiClient.POST(
    "/api/workspaces/{workspace_id}/loop-runs/{run_id}/resume",
    {
      params: { path: { workspace_id: workspaceId, run_id: runId }, query: scope },
      body: {},
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throw loopRunControlError(
      m.loops_resume_2({}, { locale: getLocale() }),
      runId,
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.loops_failed_to_resume_loop_run_runid({ runId }, { locale: getLocale() })
  );
}

export async function cancelLoopRun(
  workspaceId: string,
  runId: string,
  signal?: AbortSignal,
  scope: ProfileMutationScopeParams = { profile: "default" }
): Promise<LoopRunMutationResult> {
  const { data, error, response } = await apiClient.POST(
    "/api/workspaces/{workspace_id}/loop-runs/{run_id}/cancel",
    {
      params: { path: { workspace_id: workspaceId, run_id: runId }, query: scope },
      body: {},
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throw loopRunControlError(
      m.loops_cancel_3({}, { locale: getLocale() }),
      runId,
      response,
      error
    );
  }
  return requireResponseData(
    data,
    response,
    m.loops_failed_to_cancel_loop_run_runid({ runId }, { locale: getLocale() })
  );
}

export async function approveLoopRun(
  workspaceId: string,
  runId: string,
  body: ApproveLoopRunRequest,
  signal?: AbortSignal,
  scope: ProfileMutationScopeParams = { profile: "default" }
): Promise<LoopRunActionResult> {
  const { data, error, response } = await apiClient.POST(
    "/api/workspaces/{workspace_id}/loop-runs/{run_id}/approve",
    {
      params: { path: { workspace_id: workspaceId, run_id: runId }, query: scope },
      body,
      signal,
    }
  );

  if (apiRequestFailed(response, error)) {
    if (response.status === 404)
      throw new LoopsApiError(
        m.loops_loop_run_not_found_runid({ runId }, { locale: getLocale() }),
        404
      );
    if (response.status === 409 || response.status === 422) {
      throw new LoopsApiError(
        defaultApiErrorMessage(
          m.loops_cannot_record_gate_decision_for_run_runid({ runId }, { locale: getLocale() }),
          response,
          error
        ),
        response.status
      );
    }
    throw new LoopsApiError(
      defaultApiErrorMessage(
        m.loops_failed_to_approve_loop_run_runid({ runId }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.loops_failed_to_approve_loop_run_runid({ runId }, { locale: getLocale() })
  );
}
