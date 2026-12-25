import { useEffect, useLayoutEffect, useRef, type RefObject } from "react";

function revealOpenSection(nav: HTMLElement | null) {
  nav
    ?.querySelector('[data-active="true"]')
    ?.scrollIntoView?.({ block: "nearest", inline: "nearest" });
}

/**
 * Shows the open section of the Settings nav, which is a strip or a rail that scrolls: before the
 * first paint, when another section opens, and when a new window width turns the rail into a strip
 * or back. At all other times the list stays where the operator scrolled it.
 */
export function useOpenSectionInView(activeSlug: string): RefObject<HTMLElement | null> {
  const nav = useRef<HTMLElement>(null);

  useLayoutEffect(() => {
    revealOpenSection(nav.current);
  }, [activeSlug]);

  useEffect(() => {
    const element = nav.current;
    if (!element || typeof ResizeObserver === "undefined") return;
    // The container query changes the direction, so the direction tells the strip from the rail.
    let direction = getComputedStyle(element).flexDirection;
    const observer = new ResizeObserver(() => {
      const next = getComputedStyle(element).flexDirection;
      if (next === direction) return;
      direction = next;
      revealOpenSection(element);
    });
    observer.observe(element);
    return () => observer.disconnect();
  }, []);

  return nav;
}
