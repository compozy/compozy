import { useReducedMotionConfig } from "motion/react";
import { useCallback, useEffect, useRef, useState, type KeyboardEvent } from "react";

import { hasKeyModifier } from "../../../lib/key-modifier";
import { clampMediaIndex } from "../media-model";

interface RovingItem {
  readonly id: string;
}

export interface UseMediaStripRovingOptions<T extends RovingItem> {
  items: readonly T[];
  selectedIndex?: number;
  defaultSelectedIndex?: number;
  onSelectIndex?: (index: number, item: T) => void;
  onActivateItem?: (index: number, item: T) => void;
}

interface StripScrollMetrics {
  readonly canScrollLeft: boolean;
  readonly canScrollRight: boolean;
  readonly clippedIds: ReadonlySet<string>;
}

const EMPTY_SET: ReadonlySet<string> = new Set();
const EDGE_PX = 4;
const REVEAL_PAD_PX = 12;

function setsEqual(a: ReadonlySet<string>, b: ReadonlySet<string>): boolean {
  if (a.size !== b.size) return false;
  for (const value of a) if (!b.has(value)) return false;
  return true;
}

function toggledSet(set: ReadonlySet<string>, key: string, present: boolean): ReadonlySet<string> {
  if (set.has(key) === present) return set;
  const next = new Set(set);
  if (present) next.add(key);
  else next.delete(key);
  return next;
}

/** Scrolls the strip sideways only, so ancestors never scroll vertically to reveal a tile. */
function revealHorizontally(container: HTMLElement, node: HTMLElement): number | null {
  const containerRect = container.getBoundingClientRect();
  const nodeRect = node.getBoundingClientRect();
  let target = container.scrollLeft;
  if (nodeRect.left < containerRect.left + REVEAL_PAD_PX) {
    target -= containerRect.left + REVEAL_PAD_PX - nodeRect.left;
  } else if (nodeRect.right > containerRect.right - REVEAL_PAD_PX) {
    target += nodeRect.right - (containerRect.right - REVEAL_PAD_PX);
  }
  const maxScroll = Math.max(0, container.scrollWidth - container.clientWidth);
  const clamped = Math.max(0, Math.min(target, maxScroll));
  return Math.abs(clamped - container.scrollLeft) > 1 ? clamped : null;
}

/**
 * Roving focus and selection for `MediaStrip`: arrows, Home and End move the selection, Enter and
 * Space activate it. Also tracks overflow edges, tiles clipped by the strip edge, and images that
 * failed at runtime.
 */
export function useMediaStripRoving<T extends RovingItem>({
  items,
  selectedIndex: controlledIndex,
  defaultSelectedIndex,
  onSelectIndex,
  onActivateItem,
}: UseMediaStripRovingOptions<T>) {
  const reducedMotion = useReducedMotionConfig();
  const [innerIndex, setInnerIndex] = useState(() =>
    clampMediaIndex(defaultSelectedIndex ?? Math.max(0, items.length - 1), items.length)
  );
  const [failedSrcs, setFailedSrcs] = useState<ReadonlySet<string>>(EMPTY_SET);
  const [metrics, setMetrics] = useState<StripScrollMetrics>({
    canScrollLeft: false,
    canScrollRight: false,
    clippedIds: EMPTY_SET,
  });
  const stripRef = useRef<HTMLDivElement | null>(null);
  const tileRefs = useRef<Map<string, HTMLButtonElement>>(new Map());
  const hasMountedRef = useRef(false);

  const activeIndex = clampMediaIndex(controlledIndex ?? innerIndex, items.length);
  const activeId = items[activeIndex]?.id;

  const syncScrollMetrics = useCallback(() => {
    const container = stripRef.current;
    if (!container) return;
    const maxScroll = Math.max(0, container.scrollWidth - container.clientWidth);
    const canScrollLeft = container.scrollLeft > EDGE_PX;
    const canScrollRight = maxScroll - container.scrollLeft > EDGE_PX;
    const containerRect = container.getBoundingClientRect();
    const clippedIds = new Set<string>();
    if (canScrollLeft || canScrollRight) {
      for (const [id, node] of tileRefs.current) {
        const rect = node.getBoundingClientRect();
        if (rect.left < containerRect.left - 1 || rect.right > containerRect.right + 1) {
          clippedIds.add(id);
        }
      }
    }
    setMetrics(prev =>
      prev.canScrollLeft === canScrollLeft &&
      prev.canScrollRight === canScrollRight &&
      setsEqual(prev.clippedIds, clippedIds)
        ? prev
        : { canScrollLeft, canScrollRight, clippedIds }
    );
  }, []);

  useEffect(() => {
    const container = stripRef.current;
    const node = activeId ? tileRefs.current.get(activeId) : undefined;
    if (!container || !node) return;
    const target = revealHorizontally(container, node);
    if (target !== null) {
      if (!hasMountedRef.current || reducedMotion) container.scrollLeft = target;
      else container.scrollTo({ left: target, behavior: "smooth" });
    }
    hasMountedRef.current = true;
    const frame = requestAnimationFrame(syncScrollMetrics);
    return () => cancelAnimationFrame(frame);
  }, [activeId, items.length, reducedMotion, syncScrollMetrics]);

  useEffect(() => {
    const container = stripRef.current;
    if (!container || typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(() => syncScrollMetrics());
    observer.observe(container);
    return () => observer.disconnect();
  }, [syncScrollMetrics]);

  const registerTile = (id: string) => (el: HTMLButtonElement | null) => {
    if (el) tileRefs.current.set(id, el);
    else tileRefs.current.delete(id);
  };

  const selectAt = (nextIndex: number, focusTile: boolean) => {
    const clamped = clampMediaIndex(nextIndex, items.length);
    const target = items[clamped];
    if (!target) return;
    if (controlledIndex === undefined) setInnerIndex(clamped);
    onSelectIndex?.(clamped, target);
    if (focusTile) tileRefs.current.get(target.id)?.focus({ preventScroll: true });
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (items.length === 0 || hasKeyModifier(event)) return;
    const moves: Record<string, number> = {
      ArrowRight: activeIndex + 1,
      ArrowLeft: activeIndex - 1,
      Home: 0,
      End: items.length - 1,
    };
    const next = moves[event.key];
    if (next !== undefined) {
      event.preventDefault();
      selectAt(next, true);
      return;
    }
    const activeItem = items[activeIndex];
    if ((event.key === "Enter" || event.key === " ") && activeItem) {
      const target = event.target as HTMLElement | null;
      if (target?.dataset.slot === "media-strip-retry") return;
      event.preventDefault();
      onActivateItem?.(activeIndex, activeItem);
    }
  };

  const markSrcFailed = (src: string) => setFailedSrcs(prev => toggledSet(prev, src, true));
  const clearSrcFailed = (src?: string) => {
    if (src) setFailedSrcs(prev => toggledSet(prev, src, false));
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
