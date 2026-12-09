/**
 * Roving focus, keyboard navigation, horizontal-only strip scrolling (never scrolls
 * vertical ancestors), left/right overflow detection, clipped-tile tracking, and
 * runtime image-error tracking for the generic `MediaStrip`.
 */
import { useReducedMotionConfig } from "motion/react";
import { useCallback, useEffect, useRef, useState, type KeyboardEvent } from "react";

import { clampMediaStripIndex, type MediaStripItem } from "../media-strip-model";

export interface UseMediaStripRovingOptions {
  items: readonly MediaStripItem[];
  selectedIndex?: number;
  defaultSelectedIndex?: number;
  onSelectIndex?: (index: number, item: MediaStripItem) => void;
  onActivateItem?: (index: number, item: MediaStripItem) => void;
}

interface StripScrollMetrics {
  readonly canScrollLeft: boolean;
  readonly canScrollRight: boolean;
  readonly clippedIds: ReadonlySet<string>;
}

const EMPTY_SET: ReadonlySet<string> = new Set();

function setsEqual(a: ReadonlySet<string>, b: ReadonlySet<string>): boolean {
  if (a.size !== b.size) return false;
  for (const val of a) {
    if (!b.has(val)) return false;
  }
  return true;
}

export function useMediaStripRoving({
  items,
  selectedIndex: controlledIndex,
  defaultSelectedIndex,
  onSelectIndex,
  onActivateItem,
}: UseMediaStripRovingOptions) {
  const reducedMotion = useReducedMotionConfig();
  const [innerIndex, setInnerIndex] = useState(() =>
    clampMediaStripIndex(defaultSelectedIndex ?? Math.max(0, items.length - 1), items.length)
  );
  const [failedSrcs, setFailedSrcs] = useState<ReadonlySet<string>>(() => new Set());
  const [metrics, setMetrics] = useState<StripScrollMetrics>({
    canScrollLeft: false,
    canScrollRight: false,
    clippedIds: EMPTY_SET,
  });
  const stripRef = useRef<HTMLDivElement | null>(null);
  const buttonRefs = useRef<Map<string, HTMLButtonElement>>(new Map());
  const hasMountedRef = useRef(false);

  const rawIndex = controlledIndex ?? innerIndex;
  const activeIndex = clampMediaStripIndex(rawIndex, items.length);
  const activeItem = items[activeIndex];

  const syncScrollMetrics = useCallback(() => {
    const container = stripRef.current;
    if (!container) return;
    const maxScroll = Math.max(0, container.scrollWidth - container.clientWidth);
    const canScrollLeft = container.scrollLeft > 4;
    const canScrollRight = maxScroll - container.scrollLeft > 4;
    const containerRect = container.getBoundingClientRect();
    const nextClipped = new Set<string>();

    if (canScrollLeft || canScrollRight) {
      for (const [id, node] of buttonRefs.current) {
        const rect = node.getBoundingClientRect();
        if (rect.left < containerRect.left - 1 || rect.right > containerRect.right + 1) {
          nextClipped.add(id);
        }
      }
    }

    setMetrics(prev => {
      if (
        prev.canScrollLeft === canScrollLeft &&
        prev.canScrollRight === canScrollRight &&
        setsEqual(prev.clippedIds, nextClipped)
      ) {
        return prev;
      }
      return { canScrollLeft, canScrollRight, clippedIds: nextClipped };
    });
  }, []);

  useEffect(() => {
    const container = stripRef.current;
    if (!container || !activeItem) return;
    const node = buttonRefs.current.get(activeItem.id);
    if (!node) return;

    // Horizontal-only reveal: mutates `container.scrollLeft` directly and never calls
    // `scrollIntoView`, so enclosing panel/page vertical scroll position stays untouched.
    const containerRect = container.getBoundingClientRect();
    const nodeRect = node.getBoundingClientRect();
    const pad = 12;
    let targetLeft = container.scrollLeft;

    if (nodeRect.left < containerRect.left + pad) {
      targetLeft -= containerRect.left + pad - nodeRect.left;
    } else if (nodeRect.right > containerRect.right - pad) {
      targetLeft += nodeRect.right - (containerRect.right - pad);
    }

    const maxScroll = Math.max(0, container.scrollWidth - container.clientWidth);
    const clampedLeft = Math.max(0, Math.min(targetLeft, maxScroll));

    if (Math.abs(clampedLeft - container.scrollLeft) > 1) {
      if (!hasMountedRef.current || reducedMotion) {
        container.scrollLeft = clampedLeft;
      } else {
        container.scrollTo({ left: clampedLeft, behavior: "smooth" });
      }
    }

    hasMountedRef.current = true;
    syncScrollMetrics();
  }, [activeItem?.id, items.length, reducedMotion, syncScrollMetrics]);

  useEffect(() => {
    const container = stripRef.current;
    if (!container || typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(() => syncScrollMetrics());
    observer.observe(container);
    return () => observer.disconnect();
  }, [syncScrollMetrics]);

  const registerTile = (id: string) => (el: HTMLButtonElement | null) => {
    if (el) buttonRefs.current.set(id, el);
    else buttonRefs.current.delete(id);
  };

  const selectAt = (nextIndex: number, focusTile: boolean) => {
    const clamped = clampMediaStripIndex(nextIndex, items.length);
    const target = items[clamped];
    if (!target) return;
    if (controlledIndex === undefined) setInnerIndex(clamped);
    onSelectIndex?.(clamped, target);
    if (focusTile) buttonRefs.current.get(target.id)?.focus({ preventScroll: true });
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (items.length === 0) return;
    let next: number | null = null;
    if (event.key === "ArrowRight") next = activeIndex + 1;
    else if (event.key === "ArrowLeft") next = activeIndex - 1;
    else if (event.key === "Home") next = 0;
    else if (event.key === "End") next = items.length - 1;

    if (next !== null) {
      event.preventDefault();
      selectAt(next, true);
      return;
    }

    if ((event.key === "Enter" || event.key === " ") && activeItem) {
      const target = event.target as HTMLElement | null;
      if (target?.dataset.slot === "media-strip-retry") return;
      event.preventDefault();
      onActivateItem?.(activeIndex, activeItem);
    }
  };

  const markSrcFailed = (src: string) => {
    setFailedSrcs(prev => {
      if (prev.has(src)) return prev;
      const next = new Set(prev);
      next.add(src);
      return next;
    });
  };

  const clearSrcFailed = (src?: string) => {
    if (!src) return;
    setFailedSrcs(prev => {
      if (!prev.has(src)) return prev;
      const next = new Set(prev);
      next.delete(src);
      return next;
    });
  };

  return {
    stripRef,
    canScrollLeft: metrics.canScrollLeft,
    canScrollRight: metrics.canScrollRight,
    clippedIds: metrics.clippedIds,
    activeIndex,
    failedSrcs,
    registerTile,
    selectAt,
    handleKeyDown,
    handleScroll: syncScrollMetrics,
    markSrcFailed,
    clearSrcFailed,
  };
}
