import { useCallback, useLayoutEffect, useRef } from "react";

/**
 * Gives an event handler one identity for the life of the component, so a memoized child does not
 * draw again for a new closure. A call runs the handler of the last render. Call it from events only.
 */
export function useStableHandler<Args extends unknown[]>(
  handler: (...args: Args) => void
): (...args: Args) => void {
  const latest = useRef(handler);
  useLayoutEffect(() => {
    latest.current = handler;
  });
  return useCallback((...args: Args) => latest.current(...args), []);
}
