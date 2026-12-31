import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import {
  apiErrorCode,
  apiErrorCurrentTurnId,
  apiErrorQueueCap,
  defaultApiErrorMessage,
} from "@/lib/api-client";
import { apiErrorDetails } from "@/lib/remote-error-copy";
import { describeGoalCommandFailure } from "../lib/session-goal-chat-transport";
import type { SessionGoalCommandResult } from "../types";

export interface SessionApiErrorDetail {
  /** Deterministic daemon error code, e.g. `active_turn_mismatch`. */
  code?: string;
  /** The turn the daemon reports as active when a strict fence is refused. */
  currentTurnId?: string;
  /** The successor main session id reported on `409 session_superseded`. */
  currentMainSessionId?: string;
  /** The queue cap named by a `queue_full` refusal. */
  queueCap?: number;
  work?: string;
  /** Scalar string details from `contract.ErrorPayload.details` (e.g. `rolled_back`). */
  details?: Readonly<Record<string, string>>;
}

export class SessionApiError extends Error {
  readonly code: string | null;
  readonly currentTurnId: string | null;
  readonly currentMainSessionId: string | null;
  readonly queueCap: number | null;
  readonly work: string | null;
  readonly details: Readonly<Record<string, string>> | null;

  constructor(
    message: string,
    public readonly status: number,
    public readonly sessionId?: string,
    detail: SessionApiErrorDetail = {}
  ) {
    super(message);
    this.name = "SessionApiError";
    this.code = detail.code ?? null;
    this.currentTurnId = detail.currentTurnId ?? null;
    this.currentMainSessionId = detail.currentMainSessionId ?? null;
    this.queueCap = detail.queueCap ?? null;
    this.work = detail.work ?? null;
    this.details = detail.details ?? null;
  }
}

export class SessionNotFoundError extends SessionApiError {
  constructor(id: string) {
    super(m.session_api_session_not_found_id({ id }, { locale: getLocale() }), 404, id, {
      code: "session_not_found",
    });
    this.name = "SessionNotFoundError";
  }
}

export class SessionGoalCommandError extends SessionApiError {
  /** Retains the structured Goal refusal alongside its transport error. */
  constructor(
    public readonly result: SessionGoalCommandResult,
    status: number,
    sessionId: string
  ) {
    super(
      describeGoalCommandFailure(result.reason_code, getLocale()) ??
        m.session_api_goal_command_failed({}, { locale: getLocale() }),
      status,
      sessionId,
      result.reason_code ? { code: result.reason_code } : {}
    );
    this.name = "SessionGoalCommandError";
  }
}

// Older linked computers can return a plain 404 before the operator router is ready.
export function isSessionNotFound(status: number, code: string | null | undefined): boolean {
  return status === 404 && code === "session_not_found";
}

export function isPossibleSessionStartupError(error: unknown): boolean {
  return (
    error instanceof SessionApiError &&
    ((error.status === 503 && error.code === "daemon_starting") ||
      (error.status === 404 && error.code === null))
  );
}

export function throwSessionRequestError(
  response: Response,
  error: unknown,
  fallback: string,
  sessionId?: string
): never {
  const code = apiErrorCode(error);
  const details = apiErrorDetails(error);
  if (sessionId && isSessionNotFound(response.status, code)) {
    throw new SessionNotFoundError(sessionId);
  }
  throw new SessionApiError(
    defaultApiErrorMessage(fallback, response, error),
    response.status,
    sessionId,
    {
      code,
      currentTurnId: apiErrorCurrentTurnId(error),
      currentMainSessionId: details?.current_main_session_id,
      queueCap: apiErrorQueueCap(error),
      work: details?.work,
      details,
    }
  );
}

export function isTerminalInputReadError(error: unknown): boolean {
  return (
    error instanceof SessionApiError &&
    ((error.status === 404 && error.code !== null) ||
      error.status === 410 ||
      error.code === "session_not_promptable")
  );
}

export function isSessionUnavailable(error: unknown): boolean {
  if (!(error instanceof SessionApiError)) return false;
  if (error.status === 410) return true;
  return isSessionNotFound(error.status, error.code);
}
