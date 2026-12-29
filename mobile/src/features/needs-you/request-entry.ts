import {
  isReachRequest,
  QUESTION_INTERACTION_KIND,
  resolveSessionTitle,
} from "@compozy/client-core";

import type { NeedsYouEntry } from "./needs-you-store";

/** The title of the session. Null while it has none. */
export function sessionTitle({ item: { session } }: NeedsYouEntry): string | null {
  return session && resolveSessionTitle(session);
}

/** The agent wants to work in a place outside its project. */
export function isReach({ item }: NeedsYouEntry): boolean {
  return isReachRequest({ supportedDecisions: item.interaction.decisions });
}

export function isQuestion({ item }: NeedsYouEntry): boolean {
  return item.interaction.kind === QUESTION_INTERACTION_KIND;
}
