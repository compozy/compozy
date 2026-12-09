import { useLayoutEffect, useState, type RefObject } from "react";

/**
 * Observes a permanently mounted container element's width and reports whether it sits
 * below `breakpoint` px. Initializes synchronously from `window.innerWidth` and updates
 * in `useLayoutEffect` + `ResizeObserver` so narrow viewports (e.g. 390 px) never mount
 * a crushed docked panel first and wide resizes (e.g. 2084 px) always return to docked.
 */
export function useContainerNarrow(
  ref: RefObject<HTMLElement | null>,
  breakpoint = 900
): boolean {
  const [narrow, setNarrow] = useState<boolean>(() =>
    typeof window !== "undefined" ? window.innerWidth < breakpoint : false
  );

  useLayoutEffect(() => {
    const node = ref.current;
    const measure = () => {
      const width = node ? node.getBoundingClientRect().width : window.innerWidth;
      if (width > 0) setNarrow(width < breakpoint);
    };
    measure();

    const observer =
      node && typeof ResizeObserver !== "undefined" ? new ResizeObserver(measure) : null;
    if (node && observer) observer.observe(node);
    window.addEventListener("resize", measure, { passive: true });
    return () => {
      observer?.disconnect();
      window.removeEventListener("resize", measure);
    };
  }, [ref, breakpoint]);

  return narrow;
}
