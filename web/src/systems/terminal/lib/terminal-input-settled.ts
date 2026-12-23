import { TerminalApiError } from "../adapters/terminal-api-http";
import type { TerminalInputOutcome } from "../types";

/**
 * How a request ended when the daemon refuses a late answer, or null for a real failure.
 *
 * Two clients can answer one request, and a program can stop asking while the person types.
 * Neither is an error of the person who comes second.
 */
export function terminalInputLateOutcome(error: unknown): TerminalInputOutcome | null {
  if (!(error instanceof TerminalApiError)) return null;
  switch (error.domainCode) {
    case "input_request_already_answered":
      return "answered";
    case "input_request_superseded":
    case "input_request_not_found":
    case "terminal_exited":
    case "terminal_expired":
      return "superseded";
    case undefined:
      // A declined request has no domain code: the daemon answers with a bare conflict.
      return error.status === 409 ? "rejected" : null;
    default:
      return null;
  }
}
