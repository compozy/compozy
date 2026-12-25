import {
  defaultRangeExtractor,
  useVirtualizer,
  type VirtualItem,
  type Virtualizer,
} from "@tanstack/react-virtual";
import { useReducedMotionConfig } from "motion/react";
import { useCallback, useEffect, useEffectEvent, useLayoutEffect, useRef, useState } from "react";

export type VirtualListAlign = "start" | "center" | "end" | "auto";

/** Where a new list opens: the first row, the last row, or one row by key. */
export type VirtualListInitialScroll =
  | "start"
  | "end"
  | { readonly key: string; readonly align?: VirtualListAlign };

export interface UseVirtualListOptions<T> {
  items: readonly T[];
  getKey: (item: T) => string;
  /** Height guess before a row is measured. Defaults to 48 px. */
  estimateSize?: (item: T) => number;
  initialScroll?: VirtualListInitialScroll;
  /** Rows rendered beyond the viewport on each side. Defaults to 6. */
  overscan?: number;
  /** Keep interactive rows mounted when they leave the viewport. */
  pinnedKeys?: ReadonlySet<string>;
}

export interface VirtualListController<T> {
  items: readonly T[];
  getKey: (item: T) => string;
  scrollRef: (node: HTMLDivElement | null) => void;
  virtualizer: Virtualizer<HTMLDivElement, Element>;
  /** Rows to render now, read on every render. */
  virtualItems: readonly VirtualItem[];
  /** Height of all rows, measured or estimated. */
  totalSize: number;
  /** True while the viewport shows the last row. */
  isAtEnd: boolean;
  /** Rows appended while the viewport was away from the end. Resets at the end. */
  newBelowCount: number;
  /** Keys of the rows rendered now, in order. */
  visibleKeys: readonly string[];
  /** The first rendered key, or null for an empty list. */
  activeKey: string | null;
  /** Scrolls to a row. Returns false when the key is not in `items`. */
  scrollToKey: (key: string, align?: VirtualListAlign) => boolean;
  scrollToEnd: () => void;
  handleScroll: () => void;
}

const DEFAULT_ROW_PX = 48;
const END_THRESHOLD_PX = 40;
const SETTLE_MS = 500;
const MIN_READY_PX = 1;

function lastKeyOf<T>(items: readonly T[], getKey: (item: T) => string): string | null {
  const last = items.at(-1);
  return last === undefined ? null : getKey(last);
}

function firstKeyOf<T>(items: readonly T[], getKey: (item: T) => string): string | null {
  const first = items[0];
  return first === undefined ? null : getKey(first);
}

/**
 * Windowed rows over `@tanstack/react-virtual` for `VirtualList`. It opens at `initialScroll`
 * and keeps that position while rows measure, until the user scrolls. Appended rows follow the
 * end only when the viewport is at the end; otherwise they count as `newBelowCount`. Prepended
 * rows keep the rows in view where they were.
 */
export function useVirtualList<T>({
  items,
  getKey,
  estimateSize,
  initialScroll = "start",
  overscan = 6,
  pinnedKeys,
}: UseVirtualListOptions<T>): VirtualListController<T> {
  "use no memo";

  const reduced = useReducedMotionConfig() ?? false;
  const behavior = reduced ? "auto" : "smooth";
  const [scrollEl, setScrollEl] = useState<HTMLDivElement | null>(null);
  // The last key when the viewport left the end, or null while it is at the end. Rows after
  // that key are the rows that arrived below the viewport.
  const [leftEndAtKey, setLeftEndAtKey] = useState<string | null>(() =>
    initialScroll === "end" ? null : lastKeyOf(items, getKey)
  );
  const settledRef = useRef(false);
  // Lazy state keeps the opening edge keys from being rebuilt on every render.
  const [openingEdges] = useState(() => ({
    first: firstKeyOf(items, getKey),
    last: lastKeyOf(items, getKey),
  }));
  const prevFirstKey = useRef(openingEdges.first);
  const prevLastKey = useRef(openingEdges.last);

  const scrollElRef = useRef<HTMLDivElement | null>(null);

  const scrollRef = useCallback((node: HTMLDivElement | null) => {
    scrollElRef.current = node;
    setScrollEl(prev => (prev === node ? prev : node));
  }, []);

  // react-doctor-disable-next-line react-hooks-js/incompatible-library -- `use no memo` isolates TanStack Virtual's mutable measurement state in this hook.
  const virtualizer = useVirtualizer<HTMLDivElement, Element>({
    count: items.length,
    enabled: scrollEl !== null,
    getScrollElement: () => scrollEl,
    getItemKey: index => {
      const item = items[index];
      return item === undefined ? index : getKey(item);
    },
    estimateSize: index => {
      const item = items[index];
      return item !== undefined && estimateSize ? estimateSize(item) : DEFAULT_ROW_PX;
    },
    overscan,
    rangeExtractor: pinnedKeys?.size
      ? range => {
          const indices = new Set(defaultRangeExtractor(range));
          items.forEach((item, index) => {
            if (pinnedKeys.has(getKey(item))) indices.add(index);
          });
          return [...indices].sort((a, b) => a - b);
        }
      : defaultRangeExtractor,
  });
  const totalSize = virtualizer.getTotalSize();
  const isAtEnd = leftEndAtKey === null;
  const leftEndIndex =
    leftEndAtKey === null ? -1 : items.findIndex(item => getKey(item) === leftEndAtKey);
  const newBelowCount = leftEndIndex < 0 ? 0 : items.length - 1 - leftEndIndex;

  const applyInitialScroll = useEffectEvent((el: HTMLDivElement) => {
    if (items.length === 0 || el.clientHeight < MIN_READY_PX) return;
    if (typeof initialScroll === "object") {
      const index = items.findIndex(item => getKey(item) === initialScroll.key);
      if (index >= 0) {
        virtualizer.scrollToIndex(index, {
          align: initialScroll.align ?? "center",
          behavior: "auto",
        });
        return;
      }
    }
    if (initialScroll === "end") {
      virtualizer.scrollToIndex(items.length - 1, { align: "end", behavior: "auto" });
    } else {
      virtualizer.scrollToOffset(0, { behavior: "auto" });
    }
  });

  // Hold the opening position while rows measure; the first user gesture or a short settle ends
  // it. A remounted viewport (for example a panel that moves into a drawer) opens again.
  useEffect(() => {
    if (!scrollEl) return undefined;
    settledRef.current = false;
    const settle = () => {
      settledRef.current = true;
    };
    const timer = window.setTimeout(settle, SETTLE_MS);
    scrollEl.addEventListener("wheel", settle, { passive: true });
    scrollEl.addEventListener("pointerdown", settle, { passive: true });
    scrollEl.addEventListener("touchstart", settle, { passive: true });
    scrollEl.addEventListener("keydown", settle, { passive: true });
    return () => {
      window.clearTimeout(timer);
      scrollEl.removeEventListener("wheel", settle);
      scrollEl.removeEventListener("pointerdown", settle);
      scrollEl.removeEventListener("touchstart", settle);
      scrollEl.removeEventListener("keydown", settle);
    };
  }, [scrollEl]);

  // Re-converge while row measurements change the total size during the opening.
  useLayoutEffect(() => {
    if (scrollEl && !settledRef.current) applyInitialScroll(scrollEl);
  }, [scrollEl, items.length, totalSize]);

  // Anchor-preserving prepend: rows added before the old first row push the view down by
  // their estimated height, so the rows on screen stay where they were.
  useLayoutEffect(() => {
    const firstKey = firstKeyOf(items, getKey);
    const oldFirst = prevFirstKey.current;
    prevFirstKey.current = firstKey;
    if (!scrollEl || oldFirst === null || firstKey === oldFirst || !settledRef.current) return;
    const shifted = items.findIndex(item => getKey(item) === oldFirst);
    if (shifted <= 0) return;
    let added = 0;
    for (const item of items.slice(0, shifted)) {
      added += estimateSize ? estimateSize(item) : DEFAULT_ROW_PX;
    }
    const viewport = scrollElRef.current;
    if (viewport) viewport.scrollTop += added;
  }, [items, getKey, estimateSize, scrollEl]);

  // Appended rows follow the end while the viewport is there.
  useEffect(() => {
    const lastKey = lastKeyOf(items, getKey);
    const appended = lastKey !== null && lastKey !== prevLastKey.current;
    prevLastKey.current = lastKey;
    if (appended && isAtEnd && settledRef.current) {
      virtualizer.scrollToIndex(items.length - 1, { align: "end", behavior });
    }
  }, [items, getKey, isAtEnd, behavior, virtualizer]);

  const scrollToKey = (key: string, align: VirtualListAlign = "center") => {
    const index = items.findIndex(item => getKey(item) === key);
    if (index < 0) return false;
    settledRef.current = true;
    if (index < items.length - 1) setLeftEndAtKey(prev => prev ?? lastKeyOf(items, getKey));
    virtualizer.scrollToIndex(index, { align, behavior });
    return true;
  };

  const scrollToEnd = () => {
    if (items.length === 0) return;
    settledRef.current = true;
    setLeftEndAtKey(null);
    virtualizer.scrollToIndex(items.length - 1, { align: "end", behavior });
  };

  const handleScroll = () => {
    if (!scrollEl || !settledRef.current) return;
    const distance = scrollEl.scrollHeight - scrollEl.scrollTop - scrollEl.clientHeight;
    if (distance <= END_THRESHOLD_PX) setLeftEndAtKey(null);
    else setLeftEndAtKey(prev => prev ?? lastKeyOf(items, getKey));
  };

  const virtualItems = virtualizer.getVirtualItems();
  const visibleKeys = virtualItems.flatMap(row => {
    const item = items[row.index];
    return item === undefined ? [] : [getKey(item)];
  });

  return {
    items,
    getKey,
    scrollRef,
    virtualizer,
    virtualItems,
    totalSize,
    isAtEnd,
    newBelowCount,
    visibleKeys,
    activeKey: visibleKeys[0] ?? null,
    scrollToKey,
    scrollToEnd,
    handleScroll,
  };
}
