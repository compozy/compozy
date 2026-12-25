import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import type { ComputerId } from "@/lib/computer-scope";
import { apiClientFor, apiRequestFailed, requireResponseData } from "@/lib/api-client";

import type { SessionCompactionReceipt } from "../types";
import { throwSessionRequestError } from "./session-api-errors";
import { sessionWorkspacePath } from "./session-workspace-path";

/**
 * Asks the agent to compact its own context through the command it advertises
 * (experimental). The resolved 202 receipt means "accepted" only; progress and
 * outcome arrive as the session's Compaction item and usage markers. Refusals
 * (`session_busy`, `compaction_unsupported`) throw a `SessionApiError` carrying
 * the daemon's `code` and message.
 */
export async function compactSession(
  workspaceId: string,
  id: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionCompactionReceipt> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/compact",
    {
      params: { path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id } },
      body: {},
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_compact_session_id({ id }, { locale: getLocale() }),
      id
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_compact_session_id({ id }, { locale: getLocale() })
  );
}
