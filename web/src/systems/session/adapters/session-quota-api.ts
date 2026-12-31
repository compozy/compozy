import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import type { components } from "@compozy/client";
import {
  apiClientFor,
  apiRequestFailed,
  requireResponseData,
  type ComputerId,
} from "@/lib/api-client";

import { throwSessionRequestError } from "./session-api-errors";
import { sessionWorkspacePath } from "./session-workspace-path";

export type SessionQuotaWaitCancelResult = components["schemas"]["SessionQuotaWaitCancelResponse"];

/**
 * Stops the quota wait of a session. `canceled: false` is not a failure: nothing waited any more,
 * because the session continued first.
 */
export async function cancelSessionQuotaWait(
  workspaceId: string,
  id: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionQuotaWaitCancelResult> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/quota-wait/cancel",
    {
      params: { path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id } },
      signal,
    }
  );
  const failure = m.session_api_failed_to_cancel_quota_wait({ id }, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throwSessionRequestError(response, error, failure, id);
  return requireResponseData(data, response, failure);
}
