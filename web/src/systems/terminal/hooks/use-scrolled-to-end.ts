import { useLayoutEffect, type RefObject } from "react";

/** Keeps the end of the output in view, like a screen. */
export function useScrolledToEnd(
  scrollerRef: RefObject<HTMLDivElement | null>,
  text: string | undefined
): void {
  useLayoutEffect(() => {
    const scroller = scrollerRef.current;
    if (scroller) scroller.scrollTop = scroller.scrollHeight;
  }, [scrollerRef, text]);
}
