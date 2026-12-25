import type { SessionListTarget } from "../types";
import { sessionOwnerKeyFor, sessionRowKeyFor } from "./session-row-ref";

/** What a row reads from its host's lifecycle work. */
export interface SessionRowBusyState {
  /** Work for the complete host: a batch, a dialog's change. Every row waits for it. */
  pendingAction: string | null;
  /** The rows with work in progress, by row key or owner key. */
  pendingSessionIds?: readonly string[];
}

/** The row itself has work in progress, so it shows the progress. */
export function sessionRowWorking(
  { pendingSessionIds = [] }: SessionRowBusyState,
  session: Pick<SessionListTarget, "id" | "computerId">
): boolean {
  if (pendingSessionIds.length === 0) return false;
  // A session can have a row in more than one section. The work is the session's.
  return (
    pendingSessionIds.includes(sessionOwnerKeyFor(session)) ||
    pendingSessionIds.includes(sessionRowKeyFor(session))
  );
}

/** The row's verbs wait: for its own work, or for work of the complete host. */
export function sessionRowBusy(
  state: SessionRowBusyState,
  session: Pick<SessionListTarget, "id" | "computerId">
): boolean {
  return state.pendingAction !== null || sessionRowWorking(state, session);
}
