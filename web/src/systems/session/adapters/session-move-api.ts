import { apiClient, apiErrorCode, apiErrorMessage, apiRequestFailed } from "@/lib/api-client";
import type { OperationRequestBody, OperationResponse } from "@/lib/api-contract";

import type { ComputerMoveWriterPayload } from "../types";

export type StartSessionMoveRequest = OperationRequestBody<"startComputerMove">;
export type StartSessionMoveResponse = OperationResponse<"startComputerMove", 202>;
export type SessionMovePreflightRequest = OperationRequestBody<"preflightComputerMove">;
export type SessionMovePreflightResponse = OperationResponse<"preflightComputerMove", 200>;
export type SessionMovePreflightTarget = SessionMovePreflightResponse["targets"][number];
export type SessionMoveStatusResponse = OperationResponse<"getComputerMove", 200>;
export type CancelSessionMoveResponse = OperationResponse<"cancelComputerMove", 200>;

/**
 * A refused move request. `code` is the `_dx.md` §Errors code. `writers` is the fresh writer list
 * of `409 move_writers_changed`. `detail` keeps the raw body for refusals that carry more, such
 * as the fresh preview of `409 release_preview_stale`.
 */
export class SessionMoveApiError extends Error {
  readonly code: string | null;
  readonly writers: readonly ComputerMoveWriterPayload[] | null;
  readonly detail: Readonly<Record<string, unknown>> | null;

  constructor(
    message: string,
    public readonly status: number,
    body: unknown
  ) {
    super(message);
    this.name = "SessionMoveApiError";
    this.code = apiErrorCode(body) ?? null;
    const record = isRecord(body) ? body : null;
    this.detail = record;
    this.writers = Array.isArray(record?.writers)
      ? (record.writers as ComputerMoveWriterPayload[])
      : null;
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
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
    throw new SessionMoveApiError(`${fallback}: empty response`, response.status, null);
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
  const fallback = "Couldn't check the computers";
  const { data, error, response } = await apiClient.POST("/api/session-moves/preflight", {
    body,
    signal,
  });
  if (apiRequestFailed(response, error)) throwSessionMoveError(response, error, fallback);
  return requireMoveData(data, response, fallback);
}

/** Starts the move. `202` answers `freezing` for an idle session and `pending` during a turn. */
export async function startSessionMove(
  body: StartSessionMoveRequest,
  signal?: AbortSignal
): Promise<StartSessionMoveResponse> {
  const fallback = "Couldn't start the move";
  const { data, error, response } = await apiClient.POST("/api/session-moves", { body, signal });
  if (apiRequestFailed(response, error)) throwSessionMoveError(response, error, fallback);
  return requireMoveData(data, response, fallback);
}

/** The move record with its progress. Read-only on every computer that knows the move. */
export async function fetchSessionMove(
  moveId: string,
  signal?: AbortSignal
): Promise<SessionMoveStatusResponse> {
  const fallback = "Couldn't read the move";
  const { data, error, response } = await apiClient.GET("/api/session-moves/{move_id}", {
    params: { path: { move_id: moveId } },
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
  const fallback = "Couldn't cancel the move";
  const { data, error, response } = await apiClient.POST("/api/session-moves/{move_id}/cancel", {
    params: { path: { move_id: moveId } },
    signal,
  });
  if (apiRequestFailed(response, error)) throwSessionMoveError(response, error, fallback);
  return requireMoveData(data, response, fallback);
}
