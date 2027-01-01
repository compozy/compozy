import { TerminalApiError } from "../adapters/terminal-api-http";
import type { TerminalRunAgainRefusal } from "./terminal-ended";

/**
 * Reads the refusal from the error of the request. It is apart from the texts of an ended
 * terminal, because views show those texts and a view must not reach the network client.
 */
export function terminalRunAgainRefusal(error: Error): TerminalRunAgainRefusal {
  if (!(error instanceof TerminalApiError)) return { kind: "failed", message: error.message };
  switch (error.code) {
    case "run_again_unavailable":
      // The person can end that process, so the action stays.
      return error.details?.reason === "previous_process_uncertain"
        ? { kind: "previous_process" }
        : { kind: "unavailable", reason: error.details?.reason };
    case "invalid_cwd":
    case "worktree_not_found":
    case "worktree_missing":
      return { kind: "unavailable", reason: error.code };
    case "approval_required":
      return { kind: "needs_approval" };
    case "approval_rejected":
      return { kind: "not_allowed" };
    case "terminal_limit_reached":
      return { kind: "limit", message: error.message };
    default:
      return { kind: "failed", message: error.message };
  }
}
