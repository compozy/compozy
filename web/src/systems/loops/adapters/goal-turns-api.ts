import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import {
  apiClient,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";

import type { ProfileScopeParams } from "@/systems/profiles";
import type { GoalTurnFilter, GoalTurnPage } from "../types";
import { LoopsApiError } from "./loops-api-errors";

/** Reads one cursor page of Goal turns through the shared authenticated API client. */
export async function listGoalTurns(
  workspaceId: string,
  runId: string,
  filters: GoalTurnFilter = {},
  signal?: AbortSignal,
  scope: ProfileScopeParams = { profile: "default" }
): Promise<GoalTurnPage> {
  const { data, error, response } = await apiClient.GET(
    "/api/workspaces/{workspace_id}/loop-runs/{run_id}/turns",
    {
      params: {
        path: { workspace_id: workspaceId, run_id: runId },
        query: { ...filters, ...scope },
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throw new LoopsApiError(
      defaultApiErrorMessage(
        m.loops_failed_to_fetch_goal_turns_for_run_runid({ runId }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
  return requireResponseData(
    data,
    response,
    m.loops_failed_to_fetch_goal_turns_for_run_runid({ runId }, { locale: getLocale() })
  );
}
