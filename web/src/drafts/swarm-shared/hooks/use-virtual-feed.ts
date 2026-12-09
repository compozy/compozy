/**
 * Virtualized feed hook over `@tanstack/react-virtual` modeled on Worqio
 * `virtual-message-scroller.tsx`: tracks the mounted scroll DOM node via a stateful
 * callback ref and enables the virtualizer only once the scroll element is mounted
 * (preventing stale measurements or offsets when `SwarmWindow` switches between docked
 * `ResizablePanel` and narrow `ResizableDrawer` / `SheetPortal` at 390 px).
 */
import { useVirtualizer } from "@tanstack/react-virtual";
import { useReducedMotionConfig } from "motion/react";
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";

export interface UseVirtualFeedOptions<T> {
  items: readonly T[];
  getKey: (item: T) => string;
  estimateSize?: (item: T) => number;
  initialScrolledUp?: boolean;
  initialFocusKey?: string | null;
  initialAlign?: "start" | "center" | "end";
  initialAtTop?: boolean;
  initialNewCount?: number;
}

const END_THRESHOLD_PX = 40;
const INITIAL_SETTLE_MS = 500;
const MIN_READY_PX = 100;

export function useVirtualFeed<T>({
  items,
  getKey,
  estimateSize,
  initialScrolledUp = false,
  initialFocusKey = null,
  initialAlign = "center",
  initialAtTop = false,
  initialNewCount = 0,
}: UseVirtualFeedOptions<T>) {
  const reduced = useReducedMotionConfig() ?? false;
  const [scrollEl, setScrollEl] = useState<HTMLDivElement | null>(null);
  const startAtBottom = !initialScrolledUp && !initialFocusKey && !initialAtTop;
  const [isAtEnd, setIsAtEnd] = useState(startAtBottom);
  const [newBelowCount, setNewBelowCount] = useState(initialNewCount);
  const userInteractedRef = useRef(false);
  const settledRef = useRef(false);
  const prevLength = useRef(items.length);
  const prevLastKey = useRef<string | null>(
    items.length > 0 ? getKey(items[items.length - 1]!) : null
  );

  const scrollRef = useCallback((node: HTMLDivElement | null) => {
    setScrollEl(prev => (prev === node ? prev : node));
  }, []);

  const virtualizer = useVirtualizer({
    count: items.length,
    enabled: scrollEl !== null,
    getScrollElement: () => scrollEl,
    getItemKey: index => {
      const item = items[index];
      return item ? getKey(item) : index;
    },
    estimateSize: index => {
      const item = items[index];
      return item && estimateSize ? estimateSize(item) : 84;
    },
    overscan: 6,
  });

  const totalSize = virtualizer.getTotalSize();

  const applyInitialPosition = (el: HTMLDivElement) => {
    if (items.length === 0) return;
    if (el.clientWidth < MIN_READY_PX || el.clientHeight < MIN_READY_PX) return;
    if (initialAtTop) {
      virtualizer.scrollToOffset(0, { behavior: "auto" });
      return;
    }
    if (initialFocusKey) {
      const idx = items.findIndex(item => getKey(item) === initialFocusKey);
      if (idx >= 0) {
        virtualizer.scrollToIndex(idx, { align: initialAlign, behavior: "auto" });
        return;
      }
    }
    if (initialScrolledUp) {
      const target = Math.max(0, Math.floor(items.length * 0.15));
      virtualizer.scrollToIndex(target, { align: "start", behavior: "auto" });
      return;
    }
    virtualizer.scrollToIndex(items.length - 1, { align: "end", behavior: "auto" });
  };

  useEffect(() => {
    if (!scrollEl) return undefined;
    userInteractedRef.current = false;
    settledRef.current = false;

    let settleTimer: number | null = null;
    const armSettle = () => {
      if (settleTimer !== null || settledRef.current) return;
      if (scrollEl.clientWidth < MIN_READY_PX || scrollEl.clientHeight < MIN_READY_PX) return;
      settleTimer = window.setTimeout(() => {
        if (!userInteractedRef.current) applyInitialPosition(scrollEl);
        settledRef.current = true;
      }, INITIAL_SETTLE_MS);
    };

    const markUser = () => {
      userInteractedRef.current = true;
      settledRef.current = true;
    };

    scrollEl.addEventListener("wheel", markUser, { passive: true });
    scrollEl.addEventListener("pointerdown", markUser, { passive: true });
    scrollEl.addEventListener("touchstart", markUser, { passive: true });

    const resizeObserver =
      typeof ResizeObserver !== "undefined"
        ? new ResizeObserver(() => {
            if (!userInteractedRef.current && !settledRef.current) {
              applyInitialPosition(scrollEl);
              armSettle();
            }
          })
        : null;
    resizeObserver?.observe(scrollEl);

    applyInitialPosition(scrollEl);
    armSettle();

    return () => {
      scrollEl.removeEventListener("wheel", markUser);
      scrollEl.removeEventListener("pointerdown", markUser);
      scrollEl.removeEventListener("touchstart", markUser);
      resizeObserver?.disconnect();
      if (settleTimer !== null) window.clearTimeout(settleTimer);
    };
    // Re-bind whenever the scroll DOM node remounts (docked ↔ Sheet drawer) or target changes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [scrollEl, initialFocusKey, initialAlign, initialAtTop, initialScrolledUp]);

  useLayoutEffect(() => {
    if (!scrollEl || userInteractedRef.current || settledRef.current || items.length === 0) return;
    applyInitialPosition(scrollEl);
    const raf = requestAnimationFrame(() => {
      if (!userInteractedRef.current && !settledRef.current) applyInitialPosition(scrollEl);
    });
    return () => cancelAnimationFrame(raf);
    // Re-converge as dynamic row measurements update totalSize during initial mount.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [scrollEl, items.length, totalSize]);

  const scrollToKey = (key: string, align: "start" | "center" | "end" | "auto" = "center") => {
    const idx = items.findIndex(item => getKey(item) === key);
    if (idx < 0) return false;
    userInteractedRef.current = true;
    settledRef.current = true;
    setIsAtEnd(false);
    virtualizer.scrollToIndex(idx, {
      align,
      behavior: reduced ? "auto" : "smooth",
    });
    return true;
  };

  const scrollToBottom = () => {
    if (items.length === 0) return;
    userInteractedRef.current = true;
    settledRef.current = true;
    setIsAtEnd(true);
    setNewBelowCount(0);
    virtualizer.scrollToIndex(items.length - 1, {
      align: "end",
      behavior: reduced ? "auto" : "smooth",
    });
  };

  useEffect(() => {
    const added = items.length - prevLength.current;
    const lastKey = items.length > 0 ? getKey(items[items.length - 1]!) : null;
    const appendedAtEnd = added > 0 && lastKey !== prevLastKey.current;
    prevLength.current = items.length;
    prevLastKey.current = lastKey;
    if (!appendedAtEnd) return;
    if (isAtEnd) {
      virtualizer.scrollToIndex(items.length - 1, {
        align: "end",
        behavior: reduced ? "auto" : "smooth",
      });
    } else {
      setNewBelowCount(count => count + added);
    }
  }, [items, getKey, isAtEnd, reduced, virtualizer]);

  const handleScroll = () => {
    if (!settledRef.current && !userInteractedRef.current) return;
    if (!scrollEl) return;
    const distanceFromEnd = scrollEl.scrollHeight - scrollEl.scrollTop - scrollEl.clientHeight;
    const atEnd = distanceFromEnd <= END_THRESHOLD_PX;
    setIsAtEnd(atEnd);
    if (atEnd) setNewBelowCount(0);
  };

  const virtualItems = virtualizer.getVirtualItems();
  const visibleKeys = virtualItems
    .map(vItem => {
      const entry = items[vItem.index];
      return entry ? getKey(entry) : null;
    })
    .filter((key): key is string => key !== null);
  const activeKey = visibleKeys[0] ?? null;

  return {
    scrollRef,
    virtualizer,
    virtualItems,
    totalSize,
    visibleKeys,
    activeKey,
    isAtEnd,
    newBelowCount,
    scrollToKey,
    scrollToBottom,
    handleScroll,
  };
}
