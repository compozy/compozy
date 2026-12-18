import type { ComputerId } from "@/lib/computer-scope";
import { apiClientFor, apiRequestFailed, requireResponseData } from "@/lib/api-client";
import type { OperationRequestBody, OperationResponse } from "@/lib/api-contract";

import { throwSessionRequestError } from "./session-api-errors";
import { throwSessionDeriveError } from "./session-derive-api";
import { sessionWorkspacePath } from "./session-workspace-path";

/** `POST …/sides` body. `message` is required and non-blank; the key makes a retry idempotent. */
export type OpenSessionSideRequest = OperationRequestBody<"openSessionSide">;
/** `GET …/sides`: the complete list, newest `updated_at` first, never paginated. */
export type SessionSidesResponse = OperationResponse<"listSessionSides", 200>;
/** One side chat of a session. */
export type SessionSideItem = SessionSidesResponse["sides"][number];
/** `201` for a new side chat, `200` for a replayed key: the derive response with `derived.kind = "side"`. */
export type OpenSessionSideResult = OperationResponse<"openSessionSide", 201>;

/**
 * Opens a side chat on `sessionId`. A refusal after the side chat committed throws
 * `SessionDeriveCommittedError` naming it; a retry with the same key returns that side chat.
 */
export async function openSessionSide(
  workspaceId: string,
  sessionId: string,
  body: OpenSessionSideRequest,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<OpenSessionSideResult> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/sides",
    {
      body,
      params: { path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: sessionId } },
      signal,
    }
  );
  const fallback = `Failed to open a side chat on session "${sessionId}"`;
  if (apiRequestFailed(response, error)) throwSessionDeriveError(response, error, fallback);
  return requireResponseData(data, response, fallback);
}

/** Lists a session's side chats; `archived` includes the closed ones. */
export async function fetchSessionSides(
  workspaceId: string,
  sessionId: string,
  options: { archived?: boolean } = {},
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionSidesResponse> {
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/sides",
    {
      params: {
        path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: sessionId },
        query: options.archived ? { archived: "true" } : undefined,
      },
      signal,
    }
  );
  const fallback = `Failed to list side chats of session "${sessionId}"`;
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(response, error, fallback, sessionId);
  }
  return requireResponseData(data, response, fallback);
}

/** `DELETE …/sides/{side_id}`: the side chat, its replaced predecessors and their subagents. */
export type DeleteSessionSideResult = OperationResponse<"deleteSessionSide", 200>;
/** `POST …/sessions/{side_id}/promote`: the side chat as a root session. */
export type PromoteSessionSideResult = OperationResponse<"promoteSessionSide", 200>;

/**
 * Deletes one side chat family through the side-only route, never the generic session delete.
 * `expectedFamilyRevision` is the list's `delete_family_revision`: a family that changed since
 * the list was read refuses with `409 session_side_family_changed`; a promoted side chat refuses
 * with `409 session_not_side`; a failed cleanup answers `500 session_delete_partial`.
 */
export async function deleteSessionSide(
  workspaceId: string,
  parentSessionId: string,
  sideId: string,
  options: { expectedFamilyRevision: string; profile?: string },
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<DeleteSessionSideResult> {
  const { data, error, response } = await apiClientFor(computerId).DELETE(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/sides/{side_id}",
    {
      params: {
        path: {
          workspace_id: sessionWorkspacePath(workspaceId),
          session_id: parentSessionId,
          side_id: sideId,
        },
        query: {
          expected_family_revision: options.expectedFamilyRevision,
          ...(options.profile ? { profile: options.profile } : {}),
        },
      },
      signal,
    }
  );
  const fallback = `Failed to delete side chat "${sideId}"`;
  if (apiRequestFailed(response, error))
    throwSessionRequestError(response, error, fallback, sideId);
  return requireResponseData(data, response, fallback);
}

/** Promotes a side chat to a root session; a side chat already promoted refuses with `409`. */
export async function promoteSessionSide(
  workspaceId: string,
  sideId: string,
  options: { profile?: string } = {},
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<PromoteSessionSideResult> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/promote",
    {
      params: {
        path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: sideId },
        query: options.profile ? { profile: options.profile } : undefined,
      },
      signal,
    }
  );
  const fallback = `Failed to promote side chat "${sideId}"`;
  if (apiRequestFailed(response, error))
    throwSessionRequestError(response, error, fallback, sideId);
  return requireResponseData(data, response, fallback);
}
