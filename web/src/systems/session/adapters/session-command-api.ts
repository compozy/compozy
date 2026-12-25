import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import type { ComputerId } from "@/lib/computer-scope";
import { apiClientFor, apiRequestFailed, requireResponseData } from "@/lib/api-client";

import type {
  SessionCommandInvokeReceipt,
  SessionCommandInvokeRequest,
  SessionCommandsResponse,
} from "../types";
import { throwSessionRequestError } from "./session-api-errors";
import { sessionWorkspacePath } from "./session-workspace-path";

/** Reads the daemon-owned command projection for one workspace-fenced session. */
export async function fetchSessionCommands(
  workspaceId: string,
  sessionId: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionCommandsResponse> {
  const workspace = workspaceId.trim();
  const session = sessionId.trim();
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/commands",
    {
      params: { path: { workspace_id: sessionWorkspacePath(workspace), session_id: session } },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_fetch_commands_for_session_session(
        { session },
        { locale: getLocale() }
      ),
      session
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_fetch_commands_for_session_session({ session }, { locale: getLocale() })
  );
}

/**
 * Invokes one agent command through the daemon catalog. The 202 receipt is an
 * acceptance only: `advertised: false` means the operator explicitly opted into
 * sending a command the agent never announced.
 */
export async function invokeSessionCommand(
  workspaceId: string,
  sessionId: string,
  name: string,
  request: SessionCommandInvokeRequest,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionCommandInvokeReceipt> {
  const workspace = workspaceId.trim();
  const session = sessionId.trim();
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/commands/{name}/invoke",
    {
      params: {
        path: {
          workspace_id: sessionWorkspacePath(workspace),
          session_id: session,
          name,
        },
      },
      body: request,
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_invoke_command_name_for_session_session(
        { name, session },
        { locale: getLocale() }
      ),
      session
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_invoke_command_name_for_session_session(
      { name, session },
      { locale: getLocale() }
    )
  );
}
