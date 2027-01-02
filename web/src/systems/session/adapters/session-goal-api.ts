import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { apiClientFor, apiRequestFailed, requireResponseData } from "@/lib/api-client";

import type {
  SessionGoalCommandRequest,
  SessionGoalCommandResult,
  SessionGoalResponse,
} from "../types";
import { isGoalCommandResult } from "../lib/session-goal-chat-transport";
import { SessionApiError, throwSessionRequestError } from "./session-api-errors";
import { sessionWorkspacePath } from "./session-workspace-path";

export async function fetchSessionGoal(
  workspaceId: string,
  id: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionGoalResponse> {
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/goal",
    {
      params: { path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id } },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_fetch_goal_for_session_id({ id }, { locale: getLocale() }),
      id
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_fetch_goal_for_session_id({ id }, { locale: getLocale() })
  );
}

/** A refusal of the Goal itself is a result: it has its reason and can have the present Goal. */
export async function mutateSessionGoal(
  workspaceId: string,
  id: string,
  request: SessionGoalCommandRequest,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionGoalCommandResult> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/goal",
    {
      params: { path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id } },
      body: request,
      signal,
    }
  );
  if (isGoalCommandResult(error)) return error;
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_control_goal_for_session_id({ id }, { locale: getLocale() }),
      id
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_control_goal_for_session_id({ id }, { locale: getLocale() })
  );
}

export interface GoalControl {
  operation: "pause" | "resume" | "stop" | "clear";
  /** The run on the screen. Absent while the Goal has no run. */
  runId?: string;
}

/** Controls only the run that the person saw. Clear needs no run, because it stops nothing. */
export async function controlSessionGoal(
  workspaceId: string,
  id: string,
  { operation, runId }: GoalControl,
  computerId?: ComputerId
): Promise<SessionGoalCommandResult> {
  const send = (request: SessionGoalCommandRequest) =>
    mutateSessionGoal(workspaceId, id, request, undefined, computerId);
  if (!runId || operation === "clear") return send({ operation });
  try {
    return await send({ operation, expected_run_id: runId });
  } catch (error) {
    const older =
      isRemoteComputerId(computerId) && error instanceof SessionApiError && error.status === 400;
    if (!older) throw error;
  }
  // An older computer refuses the field before it acts, so this compares the run here.
  const { goal } = await fetchSessionGoal(workspaceId, id, undefined, computerId);
  if (goal?.run_id === runId) return send({ operation });
  return {
    outcome: "error",
    reason_code: "goal_control_stale",
    replaced_run_id: null,
    snapshot: goal,
  };
}
