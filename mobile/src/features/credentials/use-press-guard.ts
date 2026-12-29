import { useCallback, useEffect, useRef } from "react";

import { MOVED_CARDS_GUARD_MS } from "@/features/needs-you/needs-you-store";

export interface PressGuard {
  /** For `onLayout`: the card appeared, moved, or changed its height. */
  hold(): void;
  /** Runs the action, but not when the press was meant for what was there before. */
  press(action: () => void): void;
}

/** The buttons of a card ignore a press in the first moment after the card appears or moves. */
export function usePressGuard(): PressGuard {
  const readyAt = useRef(Number.POSITIVE_INFINITY);
  const hold = useCallback(() => {
    readyAt.current = Date.now() + MOVED_CARDS_GUARD_MS;
  }, []);
  // The first layout comes after the first frame, so the mount also counts.
  useEffect(hold, [hold]);
  const press = useCallback((action: () => void) => {
    if (Date.now() >= readyAt.current) action();
  }, []);
  return { hold, press };
}
