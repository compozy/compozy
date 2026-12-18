import { useLayoutEffect, useState } from "react";

/**
 * The CSS pixel width of `element`, never the viewport. The first read runs before paint, so a
 * responsive pane commits its final form (inline or drawer) on the first frame. Null until the
 * element is measured.
 */
export function useMeasuredWidth(element: HTMLElement | null): number | null {
  const [width, setWidth] = useState<number | null>(null);
  useLayoutEffect(() => {
    if (!element) return undefined;
    const measure = () => {
      const next = Math.round(element.getBoundingClientRect().width);
      if (next > 0) setWidth(previous => (previous === next ? previous : next));
    };
    measure();
    if (typeof ResizeObserver === "undefined") return undefined;
    const observer = new ResizeObserver(measure);
    observer.observe(element);
    return () => observer.disconnect();
  }, [element]);
  return width;
}
