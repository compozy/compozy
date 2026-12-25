import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import type { ComputerId } from "@/lib/computer-scope";
import { apiClientFor, apiRequestFailed, requireResponseData } from "@/lib/api-client";
import type { OperationRequestBody, OperationResponse } from "@/lib/api-contract";

import { SessionApiError, throwSessionRequestError } from "./session-api-errors";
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
  const fallback = m.session_api_failed_to_open_a_side_chat_on_session(
    { session_id: sessionId },
    { locale: getLocale() }
  );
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
  const fallback = m.session_api_failed_to_list_side_chats_of_session_session(
    {
      session_id: sessionId,
    },
    { locale: getLocale() }
  );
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
 * Where a failed side-only delete stopped (`500 session_delete_partial`): `rolled_back` deleted
 * nothing and can retry; `rollback_failed` deleted nothing but could not restore every file, so
 * the files need a check before a retry; `post_commit_cleanup` deleted the family but left
 * cleanup work behind.
 */
export type SessionSideDeletePhase = "rolled_back" | "rollback_failed" | "post_commit_cleanup";

const DELETE_PHASES: readonly SessionSideDeletePhase[] = [
  "rolled_back",
  "rollback_failed",
  "post_commit_cleanup",
];

/** A phase this client does not know reads as `rolled_back`: nothing was deleted. */
function deletePhase(value: string | null): SessionSideDeletePhase {
  return DELETE_PHASES.find(phase => phase === value) ?? "rolled_back";
}

/** `500 session_delete_partial`: the typed disposition of a failed side-only delete. */
export class SessionSideDeletePartialError extends SessionApiError {
  constructor(
    message: string,
    sideId: string,
    readonly phase: SessionSideDeletePhase,
    readonly deletedIds: readonly string[],
    readonly failedId: string | null
  ) {
    super(message, 500, sideId, { code: "session_delete_partial" });
    this.name = "SessionSideDeletePartialError";
  }
}

function stringField(value: unknown, key: string): string | null {
  if (value == null || typeof value !== "object") return null;
  const field = Reflect.get(value, key);
  return typeof field === "string" && field.trim() !== "" ? field.trim() : null;
}

/** Decodes the `session_delete_partial` body (`message`, `phase`, `deleted_ids`, `failed_id`). */
function deletePartialError(error: unknown, sideId: string): SessionSideDeletePartialError | null {
  if (stringField(error, "code") !== "session_delete_partial") return null;
  const rawIds =
    error != null && typeof error === "object" ? Reflect.get(error, "deleted_ids") : null;
  const deletedIds = Array.isArray(rawIds)
    ? rawIds.filter((id): id is string => typeof id === "string")
    : [];
  return new SessionSideDeletePartialError(
    stringField(error, "message") ??
      m.session_api_failed_to_delete_side_chat_side_id(
        { side_id: sideId },
        { locale: getLocale() }
      ),
    sideId,
    deletePhase(stringField(error, "phase")),
    deletedIds,
    stringField(error, "failed_id")
  );
}

/**
 * Deletes one side chat family through the side-only route, never the generic session delete.
 * `expectedFamilyRevision` is the list's `delete_family_revision`: a family that changed since
 * the list was read refuses with `409 session_side_family_changed`; a promoted side chat refuses
 * with `409 session_not_side`; a failed delete answers `500 session_delete_partial`, thrown as
 * `SessionSideDeletePartialError`.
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
  const fallback = m.session_api_failed_to_delete_side_chat_side_id(
    { side_id: sideId },
    { locale: getLocale() }
  );
  if (apiRequestFailed(response, error)) {
    const partial = deletePartialError(error, sideId);
    if (partial) throw partial;
    throwSessionRequestError(response, error, fallback, sideId);
  }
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
  const fallback = m.session_api_failed_to_promote_side_chat_side_id(
    { side_id: sideId },
    { locale: getLocale() }
  );
  if (apiRequestFailed(response, error))
    throwSessionRequestError(response, error, fallback, sideId);
  return requireResponseData(data, response, fallback);
}
