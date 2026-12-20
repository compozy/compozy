import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import {
  apiClientFor,
  apiRequestFailed,
  requireResponseData,
  type ComputerId,
} from "@/lib/api-client";

import type { SessionPayload } from "../types";
import { throwSessionRequestError } from "./session-api-errors";
import { sessionWorkspacePath } from "./session-workspace-path";

/**
 * Pins (`pinned`) or unpins a session using its explicit owner profile. A pin is organization
 * only: the daemon keeps the session's folder, manual position and activity order, so an unpin
 * returns it to the place it held. Pinning a pinned session and unpinning an unpinned one change
 * nothing.
 */
export async function setSessionPinned(
  workspaceId: string,
  id: string,
  profile: string,
  pinned: boolean,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionPayload> {
  const options = {
    params: {
      path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id },
      query: { profile },
    },
    signal,
  };
  const path = "/api/workspaces/{workspace_id}/sessions/{session_id}/pin";
  const client = apiClientFor(computerId);
  const { data, error, response } = pinned
    ? await client.POST(path, options)
    : await client.DELETE(path, options);
  const failure = pinned
    ? m.session_api_failed_to_pin_session_id({ id }, { locale: getLocale() })
    : m.session_api_failed_to_unpin_session_id({ id }, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throwSessionRequestError(response, error, failure, id);
  return requireResponseData(data, response, failure).session;
}
