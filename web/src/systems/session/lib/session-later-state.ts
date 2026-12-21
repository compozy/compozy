import type { SessionPayload } from "../types";

/**
 * Whether the operator parked the session in Later. It stands apart from `session-later`, whose
 * reason reader brings a Markdown parser that menus and batch verbs do not need.
 */
export function sessionIsInLater(session: Pick<SessionPayload, "later">): boolean {
  return session.later != null;
}
