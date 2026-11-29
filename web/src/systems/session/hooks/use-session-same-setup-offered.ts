import { useSelector } from "@xstate/store-react";

import { sessionSameSetupStore } from "../lib/session-same-setup-request";

/** The focused window offers the verb for this session: the palette lists it only then. */
export function useSessionSameSetupOffered(sessionId: string | null): boolean {
  return useSelector(sessionSameSetupStore, state =>
    sessionId === null ? false : state.context.offered.includes(sessionId)
  );
}
