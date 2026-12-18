import { useSelector } from "@xstate/store-react";

import {
  COMPANION_PANEL_DEFAULT_SIZE,
  EMPTY_RIGHT_REGION,
  sessionRightRegionStore,
} from "@/systems/session-panels/right-region";

export interface UseSessionCompanionStateResult {
  open: boolean;
  size: string;
  openPanel: () => void;
  close: () => void;
  toggle: () => void;
  setSize: (size: string) => void;
}

/** Per-session Always-On Companion panel state in the shared right region (ADR-011 / US-004). */
export function useSessionCompanionState(
  sessionId: string | null | undefined
): UseSessionCompanionStateResult {
  const region = useSelector(sessionRightRegionStore, snapshot =>
    sessionId ? (snapshot.context.bySession[sessionId] ?? EMPTY_RIGHT_REGION) : EMPTY_RIGHT_REGION
  );
  const id = sessionId ?? "";
  const trigger = sessionRightRegionStore.trigger;
  return {
    open: Boolean(id && region.kind === "companion"),
    size: region.sizes.companion ?? COMPANION_PANEL_DEFAULT_SIZE,
    openPanel: () => {
      if (id) trigger.opened({ sessionId: id, kind: "companion" });
    },
    close: () => {
      if (id) trigger.closed({ sessionId: id, kind: "companion" });
    },
    toggle: () => {
      if (id) trigger.toggled({ sessionId: id, kind: "companion" });
    },
    setSize: size => {
      if (id) trigger.companionResized({ sessionId: id, size });
    },
  };
}
