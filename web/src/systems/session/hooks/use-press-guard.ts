import { useLayoutEffect, useRef } from "react";

const PRESS_GUARD_MS = 400;

/**
 * Tells whether the buttons were still long enough for a press to be meant for them. `layout` names
 * what is on the screen, so each change of it starts the time again.
 */
export function usePressGuard(layout: string): () => boolean {
  const readyAt = useRef(Number.POSITIVE_INFINITY);
  useLayoutEffect(() => {
    readyAt.current = performance.now() + PRESS_GUARD_MS;
  }, [layout]);
  return () => performance.now() >= readyAt.current;
}
