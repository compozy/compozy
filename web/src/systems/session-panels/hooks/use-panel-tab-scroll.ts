import { useReducedMotionConfig } from "motion/react";
import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react";

import { panelScrollBounds, panelScrollEdges, SCROLL_EPSILON_PX } from "../lib/panel-scroll";

const FADE_CLEARANCE_PX = 24;
const ACTIVE_TAB_SELECTOR =
  '[data-slot="tabs-trigger"][data-active], [data-slot="tabs-trigger"][aria-selected="true"]';

export interface PanelTabScrollEdges {
  canScrollLeft: boolean;
  canScrollRight: boolean;
}

function scrollActiveIntoView(list: HTMLElement, behavior: ScrollBehavior): void {
  const { min, max } = panelScrollBounds(list);
  if (max - min <= SCROLL_EPSILON_PX) {
    if (list.scrollLeft !== 0) list.scrollLeft = 0;
    return;
  }
  const active = list.querySelector<HTMLElement>(ACTIVE_TAB_SELECTOR);
  if (!active) return;

  const listRect = list.getBoundingClientRect();
  const activeRect = active.getBoundingClientRect();
  const activeLeft = activeRect.left - listRect.left + list.scrollLeft;
  const activeRight = activeLeft + activeRect.width;
  const leftClearance = activeLeft - min > FADE_CLEARANCE_PX ? FADE_CLEARANCE_PX : 0;
  const rightClearance =
    max + list.clientWidth - activeRight > FADE_CLEARANCE_PX ? FADE_CLEARANCE_PX : 0;

  let target: number | null = null;
  if (activeRect.width >= list.clientWidth) {
    target = min < 0 ? activeRight - list.clientWidth : activeLeft;
  } else if (activeLeft < list.scrollLeft + leftClearance) {
    target = activeLeft - leftClearance;
  } else if (activeRight > list.scrollLeft + list.clientWidth - rightClearance) {
    target = activeRight - list.clientWidth + rightClearance;
  }

  if (target === null) return;
  target = Math.max(min, Math.min(max, target));
  if (Math.abs(target - list.scrollLeft) <= SCROLL_EPSILON_PX) return;
  if (behavior === "auto") {
    list.scrollLeft = target;
  } else {
    list.scrollTo({ left: target, behavior });
  }
}

/**
 * Keeps horizontally overflowing panel tabs scrolled to the active tab and tracks
 * left/right scroll edge availability for fade masks at narrow widths (e.g. 390 px).
 */
export function usePanelTabScroll(
  containerRef: RefObject<HTMLElement | null>,
  activeKey: string | undefined,
  layoutKey: string
): PanelTabScrollEdges {
  const reduced = useReducedMotionConfig() ?? false;
  const hasAlignedRef = useRef(false);
  const [edges, setEdges] = useState<PanelTabScrollEdges>({
    canScrollLeft: false,
    canScrollRight: false,
  });

  const commit = (list: HTMLElement) => {
    const next = panelScrollEdges(list);
    setEdges(prev =>
      prev.canScrollLeft === next.canScrollLeft && prev.canScrollRight === next.canScrollRight
        ? prev
        : next
    );
  };

  useLayoutEffect(() => {
    const list = containerRef.current?.querySelector<HTMLElement>('[data-slot="tabs-list"]');
    if (!list) return undefined;
    const behavior: ScrollBehavior = hasAlignedRef.current && !reduced ? "smooth" : "auto";
    hasAlignedRef.current = true;
    scrollActiveIntoView(list, behavior);
    commit(list);
    if (behavior !== "auto") return undefined;
    const raf = requestAnimationFrame(() => {
      scrollActiveIntoView(list, "auto");
      commit(list);
    });
    return () => cancelAnimationFrame(raf);
  }, [containerRef, activeKey, layoutKey, reduced]);

  useEffect(() => {
    const container = containerRef.current;
    const list = container?.querySelector<HTMLElement>('[data-slot="tabs-list"]');
    if (!container || !list) return undefined;

    let cancelled = false;
    const onScroll = () => commit(list);
    const onResize = () => {
      scrollActiveIntoView(list, "auto");
      commit(list);
    };

    list.addEventListener("scroll", onScroll, { passive: true });
    const observer = typeof ResizeObserver !== "undefined" ? new ResizeObserver(onResize) : null;
    observer?.observe(container);
    observer?.observe(list);

    if (typeof document !== "undefined" && "fonts" in document) {
      void document.fonts.ready.then(() => {
        if (cancelled) return;
        scrollActiveIntoView(list, "auto");
        commit(list);
      });
    }

    return () => {
      cancelled = true;
      list.removeEventListener("scroll", onScroll);
      observer?.disconnect();
    };
  }, [containerRef, activeKey, layoutKey]);

  return edges;
}
