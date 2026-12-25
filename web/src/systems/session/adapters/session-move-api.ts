import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import { apiClient, apiErrorCode, apiErrorMessage, apiRequestFailed } from "@/lib/api-client";
import type { OperationRequestBody, OperationResponse } from "@/lib/api-contract";
import { loadDaemonErrors } from "@/lib/daemon-error-message";

import type { ComputerMoveWriterPayload } from "../types";

export type StartSessionMoveRequest = OperationRequestBody<"startComputerMove">;
export type StartSessionMoveResponse = OperationResponse<"startComputerMove", 202>;
export type SessionMovePreflightRequest = OperationRequestBody<"preflightComputerMove">;
export type SessionMovePreflightResponse = OperationResponse<"preflightComputerMove", 200>;
export type SessionMovePreflightTarget = SessionMovePreflightResponse["targets"][number];
export type SessionMoveStatusResponse = OperationResponse<"getComputerMove", 200>;
export type CancelSessionMoveResponse = OperationResponse<"cancelComputerMove", 200>;
export type ConfirmSessionMoveRequest = OperationRequestBody<"confirmComputerMove">;
export type DismissSessionMoveRequest = OperationRequestBody<"dismissComputerMove">;
export type DismissSessionMoveResponse = OperationResponse<"dismissComputerMove", 200>;
/** Where a move chain leads now (`GET /api/session-moves/resolve`, C2). */
export type SessionMoveLocationResponse = OperationResponse<"resolveComputerMoveChain", 200>;
/** Every move route answers a refusal with this body (`sessionmove.ErrorResponse`). */
export type SessionMoveErrorBody = OperationResponse<"startComputerMove", 409>;

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/**
 * A refused move request. `code` is the refusal code. `detail` is the refusal body: the fresh
 * writer list and its revision of `409 move_writers_changed`, or the fresh preview of
 * `409 release_preview_stale`.
 */
export class SessionMoveApiError extends Error {
  readonly code: string | null;
  readonly writers: readonly ComputerMoveWriterPayload[] | null;
  readonly detail: SessionMoveErrorBody | null;

  constructor(
    message: string,
    public readonly status: number,
    body: unknown
  ) {
    super(message);
    this.name = "SessionMoveApiError";
    this.code = apiErrorCode(body) ?? null;
    const detail = isRecord(body) ? (body as SessionMoveErrorBody) : null;
    this.detail = detail;
    this.writers = detail && Array.isArray(detail.writers) ? detail.writers : null;
  }
}

/** The fresh writer list of a `409 move_writers_changed`, from start or confirm. */
export function sessionMoveChangedWriters(error: unknown): readonly ComputerMoveWriterPayload[] {
  return error instanceof SessionMoveApiError && error.code === "move_writers_changed"
    ? (error.writers ?? [])
    : [];
}

/** The current revision that a stale confirm returns with its list (`writers_revision`). */
export function sessionMoveChangedRevision(error: unknown): number | null {
  if (!(error instanceof SessionMoveApiError)) return null;
  const revision = error.detail?.writers_revision;
  return typeof revision === "number" && revision > 0 ? revision : null;
}

/** Throws the typed refusal of a failed move response. */
export function throwSessionMoveError(response: Response, body: unknown, fallback: string): never {
  throw new SessionMoveApiError(
    apiErrorMessage(body) ?? `${fallback}: ${response.status}`,
    response.status,
    body
  );
}

function requireMoveData<T>(data: T | undefined, response: Response, fallback: string): T {
  if (data === undefined) {
    throw new SessionMoveApiError(
      m.session_api_fallback_empty_response({ fallback }, { locale: getLocale() }),
      response.status,
      null
    );
  }
  return data;
}

/**
 * Moves always run on the controller: the daemon this web client talks to. The source computer
 * is named in the body (`source.computer`), so these calls never use a remote client (`_uiux.md`
 * §Component plan, UT-061).
 */
export async function previewSessionMove(
  body: SessionMovePreflightRequest,
  signal?: AbortSignal
): Promise<SessionMovePreflightResponse> {
  const fallback = m.session_api_couldnt_check_the_computers({}, { locale: getLocale() });
  const { data, error, response } = await apiClient.POST("/api/session-moves/preflight", {
    body,
    signal,
  });
  if (apiRequestFailed(response, error)) throwSessionMoveError(response, error, fallback);
  const preflight = requireMoveData(data, response, fallback);
  // A successful read also carries refusals. Their sentences need the catalog of failed reads.
  if (preflight.refusal || preflight.targets.some(target => target.refusal)) {
    await loadDaemonErrors(response);
  }
  return preflight;
}

/** Starts the move. `202` answers `freezing` for an idle session and `pending` during a turn. */
export async function startSessionMove(
  body: StartSessionMoveRequest,
  signal?: AbortSignal
): Promise<StartSessionMoveResponse> {
  const fallback = m.session_api_couldnt_start_the_move({}, { locale: getLocale() });
  const { data, error, response } = await apiClient.POST("/api/session-moves", { body, signal });
  if (apiRequestFailed(response, error)) throwSessionMoveError(response, error, fallback);
  return requireMoveData(data, response, fallback);
}

/** The move record with its progress. Read-only on every computer that knows the move. */
export async function fetchSessionMove(
  moveId: string,
  signal?: AbortSignal
): Promise<SessionMoveStatusResponse> {
  const fallback = m.session_api_couldnt_read_the_move({}, { locale: getLocale() });
  const { data, error, response } = await apiClient.GET("/api/session-moves/{move_id}", {
    params: { path: { move_id: moveId } },
    signal,
  });
  if (apiRequestFailed(response, error)) throwSessionMoveError(response, error, fallback);
  const move = requireMoveData(data, response, fallback);
  if (move.error) await loadDaemonErrors(response);
  return move;
}

/**
 * Follows a moved session's forward pointers through the controller (C2, ADR-003 §6). It answers
 * the computer and session that hold it now, or the last verified location when the chain stops.
 */
export async function resolveSessionMoveChain(
  computer: string,
  sessionId: string,
  signal?: AbortSignal
): Promise<SessionMoveLocationResponse> {
  const fallback = m.session_api_couldnt_find_where_the_session_moved({}, { locale: getLocale() });
  const { data, error, response } = await apiClient.GET("/api/session-moves/resolve", {
    params: { query: { computer, session_id: sessionId } },
    signal,
  });
  if (apiRequestFailed(response, error)) throwSessionMoveError(response, error, fallback);
  return requireMoveData(data, response, fallback);
}

/** Cancels a move before its commit. `409 move_committed` after it. */
export async function cancelSessionMove(
  moveId: string,
  signal?: AbortSignal
): Promise<CancelSessionMoveResponse> {
  const fallback = m.session_api_couldnt_cancel_the_move({}, { locale: getLocale() });
  const { data, error, response } = await apiClient.POST("/api/session-moves/{move_id}/cancel", {
    params: { path: { move_id: moveId } },
    signal,
  });
  if (apiRequestFailed(response, error)) throwSessionMoveError(response, error, fallback);
  return requireMoveData(data, response, fallback);
}

/**
 * "Stop and move" with the reviewed writer list (`pending{writers_changed}`). A list that changed
 * again answers `409 move_writers_changed` with the fresh list and its revision.
 */
export async function confirmSessionMoveWriters(
  moveId: string,
  body: ConfirmSessionMoveRequest,
  signal?: AbortSignal
): Promise<SessionMoveStatusResponse> {
  const fallback = m.session_api_couldnt_confirm_the_move({}, { locale: getLocale() });
  const { data, error, response } = await apiClient.POST("/api/session-moves/{move_id}/confirm", {
    params: { path: { move_id: moveId } },
    body,
    signal,
  });
  if (apiRequestFailed(response, error)) throwSessionMoveError(response, error, fallback);
  return requireMoveData(data, response, fallback);
}

/**
 * Dismisses an agent's move proposal. The controller relays it to the computer that holds the
 * session (`computer`), so a remote window still calls its own daemon.
 */
export async function dismissSessionMoveRequest(
  requestId: string,
  body: DismissSessionMoveRequest,
  signal?: AbortSignal
): Promise<DismissSessionMoveResponse> {
  const fallback = m.session_api_couldnt_dismiss_the_move_request({}, { locale: getLocale() });
  const { data, error, response } = await apiClient.POST(
    "/api/session-moves/requests/{request_id}/dismiss",
    { params: { path: { request_id: requestId } }, body, signal }
  );
  if (apiRequestFailed(response, error)) throwSessionMoveError(response, error, fallback);
  return requireMoveData(data, response, fallback);
}
