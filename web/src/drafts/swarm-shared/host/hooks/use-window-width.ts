import { useLayoutEffect, useState, type RefObject } from "react";

/**
 * Measures a container element's CSS pixel width via `ResizeObserver` (never viewport).
 * Uses `useLayoutEffect` for the initial read so responsive host panes commit their
 * exact form (docked vs drawer) before first paint.
 */
export function useWindowWidth(ref: RefObject<HTMLElement | null>): number | null {
  const [width, setWidth] = useState<number | null>(null);

  useLayoutEffect(() => {
    const node = ref.current;
    if (!node) return undefined;

    const measure = () => {
      const next = Math.round(node.getBoundingClientRect().width);
      if (next > 0) {
        setWidth(prev => (prev === next ? prev : next));
      }
    };

    measure();
    if (typeof ResizeObserver === "undefined") return undefined;
    const observer = new ResizeObserver(measure);
    observer.observe(node);
    return () => observer.disconnect();
  }, [ref]);

  return width;
}
