import { useCallback, useEffect, useRef } from "react";

import { DISCARD_UNDO_MS } from "../lib/voice-dictation-support";
import type { PendingDiscard } from "../lib/voice-dictation-types";

export interface PendingDiscardControls {
  /** The discard inside its Undo window, if any. */
  current: () => PendingDiscard | null;
  /** Opens the Undo window; the discard becomes final after `DISCARD_UNDO_MS`. */
  open: (discard: Omit<PendingDiscard, "timer">) => void;
  /** Makes the pending discard final now. */
  settle: () => void;
  /** Ends the Undo window without running anything, for a discard that already became final. */
  forget: () => void;
  /** Brings the pending discard back; false when there was nothing to restore. */
  undo: () => boolean;
}

/** The Undo window of a discarded dictation. */
export function usePendingDiscard(): PendingDiscardControls {
  const pendingRef = useRef<PendingDiscard | null>(null);

  const take = useCallback(() => {
    const pending = pendingRef.current;
    pendingRef.current = null;
    if (pending !== null) window.clearTimeout(pending.timer);
    return pending;
  }, []);
  const settle = useCallback(() => take()?.finalize(), [take]);
  const open = useCallback(
    (discard: Omit<PendingDiscard, "timer">) => {
      pendingRef.current = { ...discard, timer: window.setTimeout(settle, DISCARD_UNDO_MS) };
    },
    [settle]
  );
  const forget = useCallback(() => void take(), [take]);
  const undo = useCallback(() => take()?.restore() ?? false, [take]);
  const current = useCallback(() => pendingRef.current, []);

  // Leaving the session drops the timer; the dictation's own cleanup releases the rest.
  useEffect(() => forget, [forget]);

  return { current, open, settle, forget, undo };
}
