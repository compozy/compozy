import { useLayoutEffect, useState, type RefObject } from "react";

function scrollParentOf(element: HTMLElement | null): HTMLElement | null {
  for (let node = element?.parentElement ?? null; node; node = node.parentElement) {
    if (/(auto|scroll)/.test(getComputedStyle(node).overflowY)) return node;
  }
  return null;
}

/**
 * Height of the visible panel body, for a side column that scrolls on its own. It is `undefined`
 * while the element is not sticky, because a narrow panel shows the column in the page flow.
 */
export function useStickyHeight(ref: RefObject<HTMLElement | null>): number | undefined {
  const [height, setHeight] = useState<number>();
  useLayoutEffect(() => {
    const element = ref.current;
    const parent = scrollParentOf(element);
    if (!element || !parent) return undefined;
    const observer = new ResizeObserver(() => {
      const sticky = getComputedStyle(element).position === "sticky";
      setHeight(sticky ? parent.clientHeight : undefined);
    });
    observer.observe(parent);
    return () => observer.disconnect();
  }, [ref]);
  return height;
}
