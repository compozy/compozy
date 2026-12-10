import { useSelector } from "@xstate/store-react";

import { sessionMoveToComputerStore } from "../lib/session-move-to-computer-request";

/** The focused window offers "Continue on another computer…" for this session. */
export function useSessionMoveToComputerOffered(sessionId: string | null): boolean {
  return useSelector(sessionMoveToComputerStore, state =>
    sessionId === null ? false : state.context.offered.includes(sessionId)
  );
}
