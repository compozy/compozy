import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import { apiClientFor, apiRequestFailed, requireResponseData } from "@/lib/api-client";
import type { ComputerId } from "@/lib/computer-scope";

import type { ForkSessionToWorktreeParams, SessionPayload } from "../types";
import { throwSessionRequestError } from "./session-api-errors";
import { sessionWorkspacePath } from "./session-workspace-path";

/**
 * Creates a fresh session bound to the target worktree. The origin session is
 * never moved: `confirmed` is mandatory precisely because the caller must have
 * been told that, and its uncommitted changes stay where they are.
 *
 * Pass an already-ready `worktree` id. Materializing a new worktree through this
 * call is synchronous daemon-side and would hide the creation phases, so the
 * fork flow creates the worktree first and forks into it once it is ready.
 */
export async function forkSessionToWorktree(
  workspaceId: string,
  sessionId: string,
  params: ForkSessionToWorktreeParams,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionPayload> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/worktree-fork",
    {
      params: { path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: sessionId } },
      body: params,
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_fork_session_session_id_into_a(
        { session_id: sessionId },
        { locale: getLocale() }
      ),
      sessionId
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_fork_session_session_id_into_a(
      { session_id: sessionId },
      { locale: getLocale() }
    )
  ).session;
}

/** Changes the existing session's environment without creating another session. */
export async function changeSessionWorktree(
  workspaceId: string,
  sessionId: string,
  worktree: string,
  expectedWorktreeId: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionPayload> {
  const path = { workspace_id: sessionWorkspacePath(workspaceId), session_id: sessionId };
  const client = apiClientFor(computerId);
  const result = worktree
    ? await client.PUT("/api/workspaces/{workspace_id}/sessions/{session_id}/worktree", {
        params: { path },
        body: { worktree, expected_worktree_id: expectedWorktreeId },
        signal,
      })
    : await client.DELETE("/api/workspaces/{workspace_id}/sessions/{session_id}/worktree", {
        params: { path, query: { expected_worktree_id: expectedWorktreeId } },
        signal,
      });
  const { data, error, response } = result;
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_change_the_session_environment({}, { locale: getLocale() }),
      sessionId
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_change_the_session_environment({}, { locale: getLocale() })
  ).session;
}
