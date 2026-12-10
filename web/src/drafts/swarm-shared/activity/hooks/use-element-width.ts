/**
 * Measures an element's dimensions with `ResizeObserver` + `useLayoutEffect` so responsive
 * label-column collapse (< 480 px), SVG mention curves, and graph viewport fitting settle
 * cleanly before paint with zero horizontal clipping.
 */
import { useLayoutEffect, useState, type RefObject } from "react";

export function useElementWidth(ref: RefObject<HTMLElement | null>, fallbackWidth = 480): number {
  const [width, setWidth] = useState(fallbackWidth);

  useLayoutEffect(() => {
    const node = ref.current;
    if (!node || typeof ResizeObserver === "undefined") return undefined;
    const measure = () => {
      const next = Math.round(node.clientWidth);
      if (next > 0) setWidth(prev => (prev === next ? prev : next));
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(node);
    return () => observer.disconnect();
  }, [ref]);

  return width;
}

export interface ElementSize {
  width: number;
  height: number;
}

/** Measures an element's box width and height with `ResizeObserver` for responsive graph fitting. */
export function useElementSize(
  ref: RefObject<HTMLElement | null>,
  fallback: ElementSize = { width: 480, height: 460 }
): ElementSize {
  const [size, setSize] = useState<ElementSize>(fallback);

  useLayoutEffect(() => {
    const node = ref.current;
    if (!node || typeof ResizeObserver === "undefined") return undefined;
    const measure = () => {
      const width = Math.round(node.clientWidth);
      const height = Math.round(node.clientHeight);
      if (width > 0 && height > 0) {
        setSize(prev =>
          prev.width === width && prev.height === height ? prev : { width, height }
        );
      }
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(node);
    return () => observer.disconnect();
  }, [ref]);

  return size;
}
