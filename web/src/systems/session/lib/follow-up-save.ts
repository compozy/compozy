import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_background";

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

/** `repeated`: an earlier Add with the same key had no known result. */
export function followUpSaveFailure(
  action: FollowUpAction,
  error: unknown,
  repeated: boolean
): FollowUpSaveFailure {
  if (error instanceof FollowUpSaveError) return error.reason;
  if (action.type !== "add") return "failed";
  if (!refused(error)) return "unknown";
  return repeated && error.status === 409 ? "earlier_saved" : "failed";
}

/** `repeatable`: a second Add cannot create a second item. */
export function followUpSaveText(
  failure: FollowUpSaveFailure,
  repeatable: boolean,
  locale: Locale
): string {
  switch (failure) {
    case "unknown":
      return repeatable
        ? m.session_background_follow_unknown_repeat({}, { locale })
        : m.session_background_follow_unknown_check({}, { locale });
    case "earlier_saved":
      return m.session_background_follow_earlier_saved({}, { locale });
    case "rule_ignored":
      return m.session_background_follow_rule_ignored({}, { locale });
    default:
      return m.session_background_follow_save_error({}, { locale });
  }
}
