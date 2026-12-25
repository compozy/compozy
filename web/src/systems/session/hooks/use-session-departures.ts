import { useSelector } from "@xstate/store-react";

import {
  sessionDeparturesStore,
  sessionIsLeaving,
  sessionThreadInView,
} from "../stores/session-departures-store";
import type { SessionPayload } from "../types";

function sameRows(
  a: readonly SessionPayload[] | null | undefined,
  b: readonly SessionPayload[] | null
): boolean {
  if (a === b) return true;
  if (!a || !b || a.length !== b.length) return false;
  return a.every((row, index) => row === b[index]);
}

/** Whether a change that waits for the daemon takes this card out of its view. */
export function useSessionLeaving(session: SessionPayload): boolean {
  return useSelector(sessionDeparturesStore, state =>
    sessionIsLeaving(state.context.rows, session)
  );
}

/** The child rows a thread shows while changes wait for the daemon; `null` hides the thread. */
export function useSessionThreadInView(
  root: SessionPayload,
  childSessions: readonly SessionPayload[]
): readonly SessionPayload[] | null {
  return useSelector(
    sessionDeparturesStore,
    state => sessionThreadInView(state.context.rows, root, childSessions),
    sameRows
  );
}
