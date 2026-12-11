import { useCallback, useEffect, useRef } from "react";

import { DISCARD_UNDO_MS } from "../lib/voice-dictation-support";
import type { PendingDiscard } from "../lib/voice-dictation-types";

export interface PendingDiscardControls {
  /** The discard inside its Undo window, if any. */
  current: () => PendingDiscard | null;
  /**
   * Opens the Undo window; the discard becomes final after `DISCARD_UNDO_MS`. Returns its id, so
   * an Undo offered for one discard can never restore a later one.
   */
  open: (discard: Omit<PendingDiscard, "timer" | "id">) => number;
  /** True while the discard with this id is still inside its Undo window. */
  pending: (id: number) => boolean;
  /** Makes the pending discard final now. */
  settle: () => void;
  /** Ends the Undo window without running anything, for a discard that already became final. */
  forget: () => void;
  /** Brings back the discard with this id; false when it is no longer the pending one. */
  undo: (id: number) => boolean;
}

/** The Undo window of a discarded dictation. */
export function usePendingDiscard(): PendingDiscardControls {
  const pendingRef = useRef<PendingDiscard | null>(null);
  const lastIdRef = useRef(0);

  const take = useCallback(() => {
    const pending = pendingRef.current;
    pendingRef.current = null;
    if (pending !== null) window.clearTimeout(pending.timer);
    return pending;
  }, []);
  const settle = useCallback(() => {
    const pending = take();
    pending?.finalize();
    pending?.onEnd?.();
  }, [take]);
  const open = useCallback(
    (discard: Omit<PendingDiscard, "timer" | "id">) => {
      lastIdRef.current += 1;
      const id = lastIdRef.current;
      pendingRef.current = { ...discard, id, timer: window.setTimeout(settle, DISCARD_UNDO_MS) };
      return id;
    },
    [settle]
  );
  const forget = useCallback(() => take()?.onEnd?.(), [take]);
  const pending = useCallback((id: number) => pendingRef.current?.id === id, []);
  const undo = useCallback(
    (id: number) => {
      if (!pending(id)) return false;
      const discard = take();
      if (discard?.restore() === true) return true;
      discard?.onEnd?.();
      return false;
    },
    [pending, take]
  );
  const current = useCallback(() => pendingRef.current, []);

  // Leaving the session drops the timer; the dictation's own cleanup releases the rest.
  useEffect(() => forget, [forget]);

  return { current, open, pending, settle, forget, undo };
}
