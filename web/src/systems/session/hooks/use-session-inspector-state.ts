import { useSelector } from "@xstate/store-react";

import { sessionRightRegionStore } from "@/systems/session-panels/right-region";

export interface UseSessionInspectorStateResult {
  open: boolean;
  toggle: () => void;
  close: () => void;
  setOpen: (open: boolean) => void;
}

/** Opens or closes a session's Inspector, its kind of the session's right region (ADR-011). */
export function setSessionInspectorOpen(sessionId: string, open: boolean): void {
  if (!sessionId) return;
  if (open) sessionRightRegionStore.trigger.opened({ sessionId, kind: "inspector" });
  else sessionRightRegionStore.trigger.closed({ sessionId, kind: "inspector" });
}

/** Per-session Inspector state, closed until a named session opens it. */
export function useSessionInspectorState(
  sessionId: string | null | undefined
): UseSessionInspectorStateResult {
  const open = useSelector(sessionRightRegionStore, snapshot =>
    sessionId ? snapshot.context.bySession[sessionId]?.kind === "inspector" : false
  );
  const id = sessionId ?? "";
  return {
    open,
    toggle: () => {
      if (id) sessionRightRegionStore.trigger.toggled({ sessionId: id, kind: "inspector" });
    },
    close: () => setSessionInspectorOpen(id, false),
    setOpen: nextOpen => setSessionInspectorOpen(id, nextOpen),
  };
}
