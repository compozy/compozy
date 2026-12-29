import { useSelector } from "@xstate/store-react";
import { useEffect, useEffectEvent, useRef } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";

import { findSideDraft } from "../contexts/session-side-panel-state";
import type { SessionWindowDrawerStore } from "../contexts/session-window-drawer-store";
import { sessionRowKeyFor } from "../lib/session-row-ref";
import {
  keepSideDraft,
  sessionSideKeptDraftsStore,
  takeKeptSideDrafts,
} from "../stores/session-side-kept-drafts-store";

/**
 * The drafts live as long as their window. A window takes the drafts whose open failed after an
 * earlier window of the session closed. `keepIfClosed` hands over a draft of this window when this
 * window is the one that closed.
 */
export function useKeptSideDrafts(sessionId: string, store: SessionWindowDrawerStore) {
  const computerId = useCurrentComputerId();
  const sessionKey = sessionRowKeyFor({ id: sessionId, computerId });
  const waiting = useSelector(
    sessionSideKeptDraftsStore,
    state => state.context.drafts[sessionKey]
  );
  const restore = useEffectEvent(() => {
    for (const draft of takeKeptSideDrafts(sessionKey)) {
      store.trigger.sideDraftRestored({ draft });
    }
  });
  useEffect(() => {
    if (waiting) restore();
  }, [waiting]);

  const windowOpen = useRef(true);
  useEffect(() => {
    windowOpen.current = true;
    return () => {
      windowOpen.current = false;
    };
  }, []);

  const keepIfClosed = (draftId: string | undefined) => {
    if (windowOpen.current || draftId === undefined) return;
    const draft = findSideDraft(store.getSnapshot().context.side, draftId);
    if (draft) keepSideDraft(sessionKey, draft);
  };

  return { keepIfClosed };
}
