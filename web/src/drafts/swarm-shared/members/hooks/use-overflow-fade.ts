/**
 * Measures horizontal overflow on a scrollable strip so edge fade masks appear
 * reliably whenever items overflow (across resize, scroll, content changes, and font load)
 * without fading items that already fit cleanly.
 */
import { useEffect, useRef, useState } from "react";

export function useOverflowFade(contentKey: string) {
  const scrollRef = useRef<HTMLDivElement | null>(null);
  const [hasLeft, setHasLeft] = useState(false);
  const [hasRight, setHasRight] = useState(false);

  const measure = () => {
    const el = scrollRef.current;
    if (!el) return;
    setHasLeft(el.scrollLeft > 1);
    setHasRight(el.scrollLeft + el.clientWidth < el.scrollWidth - 1);
  };

  useEffect(() => {
    const el = scrollRef.current;
    if (!el) return;
    let active = true;
    const run = () => {
      if (active) measure();
    };
    run();
    const frame = requestAnimationFrame(run);
    const fontsReady =
      typeof document !== "undefined" && "fonts" in document ? document.fonts?.ready : undefined;
    void fontsReady?.then(run);

    let observer: ResizeObserver | undefined;
    if (typeof ResizeObserver !== "undefined") {
      observer = new ResizeObserver(run);
      observer.observe(el);
    }
    return () => {
      active = false;
      cancelAnimationFrame(frame);
      observer?.disconnect();
    };
  }, [contentKey]);

  const maskClass =
    hasLeft && hasRight
      ? "swarm-edge-mask-x"
      : hasRight
        ? "swarm-edge-mask-right"
        : undefined;

  return {
    scrollRef,
    hasRight,
    maskClass,
    handleScroll: measure,
  };
}
