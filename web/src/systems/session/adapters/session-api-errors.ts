import * as m from "@compozy/i18n/messages/session_api";
import { useLocale } from "@compozy/i18n/react";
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
    const locale = useLocale();

    super(m.session_api_session_not_found_id({ id }, { locale }), 404, id, {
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
    const locale = useLocale();

    super(
      describeGoalCommandFailure(result.reason_code) ??
        m.session_api_goal_command_failed({}, { locale }),
      status,
      sessionId,
      result.reason_code ? { code: result.reason_code } : {}
    );
    this.name = "SessionGoalCommandError";
  }
}

export function throwSessionRequestError(
  response: Response,
  error: unknown,
  fallback: string,
  sessionId?: string
): never {
  const code = apiErrorCode(error);
  const details = apiErrorDetails(error);
  if (response.status === 404 && sessionId && (!code || code === "session_not_found")) {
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
    (error.status === 404 || error.status === 410 || error.code === "session_not_promptable")
  );
}

export function isSessionUnavailable(error: unknown): boolean {
  if (!(error instanceof SessionApiError)) return false;
  if (error.status === 410) return true;
  return error.status === 404 && (!error.code || error.code === "session_not_found");
}
