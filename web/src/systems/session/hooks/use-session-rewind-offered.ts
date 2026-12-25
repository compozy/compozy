import { useSelector } from "@xstate/store-react";

import { sessionRewindOfferStore } from "../lib/session-rewind-request";

/** True when the focused session window is rewind-eligible and listening for `session.rewind`. */
export function useSessionRewindOffered(sessionId: string | null): boolean {
  return useSelector(sessionRewindOfferStore, state =>
    sessionId === null ? false : state.context.offered.includes(sessionId)
  );
}
