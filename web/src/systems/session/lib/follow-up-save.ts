import { AgentInstanceApiError } from "@/systems/agent";

import type { FollowUpAction, FollowUpSaveFailure } from "./companion-follow-ups";

/** The save did not give what the person asked for, and the list is the present truth. */
export class FollowUpSaveError extends Error {
  constructor(readonly reason: "changed" | "rule_ignored") {
    super(reason);
    this.name = "FollowUpSaveError";
  }
}

/** Only an answer of the daemon proves that it saved nothing. A gateway can lose that answer. */
function refused(error: unknown): error is AgentInstanceApiError {
  return (
    error instanceof AgentInstanceApiError &&
    error.status >= 400 &&
    error.status < 500 &&
    error.status !== 408
  );
}

/**
 * `uncertain`: an earlier Add with the same key has no known result. A refusal of this attempt says
 * nothing about that one, so the item can still exist.
 */
export function followUpSaveFailure(
  action: FollowUpAction,
  error: unknown,
  uncertain: boolean
): FollowUpSaveFailure {
  if (error instanceof FollowUpSaveError) return error.reason;
  if (action.type !== "add") return "failed";
  return refused(error) && !uncertain ? "failed" : "unknown";
}
