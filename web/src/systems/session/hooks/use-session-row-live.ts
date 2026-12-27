import { useSelector } from "@xstate/store-react";

import {
  sessionTerminalInputWaitingStore,
  withTerminalInputWaiting,
} from "../lib/session-terminal-input-waiting";
import type { SessionPayload, SessionRuntimeLabel } from "../types";
import { useSessionRowRuntimeLabel } from "./use-session-row-runtime-label";

/**
 * What a sidebar row or a board card reads live: the runtime label, and the session as it shows,
 * with the needs-you mark while one of its terminals waits for an answer.
 */
export function useSessionRowLive<T extends SessionPayload>(
  session: T
): { runtime: SessionRuntimeLabel; shown: T } {
  const runtime = useSessionRowRuntimeLabel(session);
  const waiting = useSelector(sessionTerminalInputWaitingStore, ({ context }) =>
    context.sessionIds.has(session.id)
  );
  return { runtime, shown: withTerminalInputWaiting(session, waiting) };
}
