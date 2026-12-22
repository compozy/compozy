import { useEffect, type RefObject } from "react";

/** Marks the edges that hide tabs, so that the strip fades there. */
export function useHiddenEdges(strip: RefObject<HTMLDivElement | null>, content: unknown) {
  useEffect(() => {
    const element = strip.current;
    if (!element) return;
    const measure = () => {
      const { scrollLeft, scrollWidth, clientWidth } = element;
      element.toggleAttribute("data-hidden-start", scrollLeft > 1);
      element.toggleAttribute("data-hidden-end", scrollLeft + clientWidth < scrollWidth - 1);
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(element);
    element.addEventListener("scroll", measure, { passive: true });
    return () => {
      observer.disconnect();
      element.removeEventListener("scroll", measure);
    };
  }, [strip, content]);
}
