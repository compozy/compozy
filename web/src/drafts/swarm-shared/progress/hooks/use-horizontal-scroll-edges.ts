/**
 * Tracks horizontal overflow edges (`canScrollLeft`, `canScrollRight`) for a scrollable
 * single-row container so edge fades appear only when items actually overflow.
 */
import { useCallback, useEffect, useRef, useState } from "react";

export function useHorizontalScrollEdges<T extends HTMLElement = HTMLDivElement>(depCount: number) {
  const ref = useRef<T | null>(null);
  const [edges, setEdges] = useState({ left: false, right: false });

  const sync = useCallback(() => {
    const el = ref.current;
    if (!el) return;
    const maxScroll = Math.max(0, el.scrollWidth - el.clientWidth);
    const left = el.scrollLeft > 2;
    const right = maxScroll - el.scrollLeft > 2;
    setEdges(prev => (prev.left === left && prev.right === right ? prev : { left, right }));
  }, []);

  useEffect(() => {
    sync();
    const el = ref.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(sync);
    observer.observe(el);
    return () => observer.disconnect();
  }, [depCount, sync]);

  return {
    ref,
    canScrollLeft: edges.left,
    canScrollRight: edges.right,
    onScroll: sync,
  };
}
