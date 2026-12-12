"use client";

import { useState, type RefCallback } from "react";

/** Observe one scroll viewport and its content box, including streamed changes at a fixed pane size. */
export function useOverflowFocus() {
  const [overflowing, setOverflowing] = useState(false);
  const [ref] = useState<RefCallback<HTMLElement>>(() => (viewport: HTMLElement | null) => {
    if (!viewport) return;
    const measure = () =>
      setOverflowing(
        viewport.scrollWidth > viewport.clientWidth || viewport.scrollHeight > viewport.clientHeight
      );
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(measure);
    observer.observe(viewport);
    if (viewport.firstElementChild) observer.observe(viewport.firstElementChild);
    return () => observer.disconnect();
  });
  return { ref, tabIndex: overflowing ? 0 : undefined };
}
