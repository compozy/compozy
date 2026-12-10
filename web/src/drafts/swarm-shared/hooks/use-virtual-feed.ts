/**
 * Virtualized feed hook for the Messages draft. It composes the production `useVirtualList`
 * from `@compozy/ui`, so the draft keeps the production scroll behavior: the list opens at the
 * preset position, holds it while rows measure, and rebinds when the scroll node remounts
 * (docked `ResizablePanel` to narrow `ResizableDrawer` / `SheetPortal` at 390 px).
 */
import { useVirtualList, type VirtualListAlign, type VirtualListInitialScroll } from "@compozy/ui";
import { useState } from "react";

export interface UseVirtualFeedOptions<T> {
  items: readonly T[];
  getKey: (item: T) => string;
  estimateSize?: (item: T) => number;
  initialScrolledUp?: boolean;
  initialFocusKey?: string | null;
  initialAlign?: "start" | "center" | "end";
  initialAtTop?: boolean;
  /** Preset count of messages below the viewport, shown until the reader jumps to the end. */
  initialNewCount?: number;
}

const DEFAULT_ROW_PX = 84;
/** A preset that opens "scrolled up" lands this far into the list. */
const SCROLLED_UP_RATIO = 0.15;

function initialScrollFor<T>(
  items: readonly T[],
  getKey: (item: T) => string,
  options: Pick<
    UseVirtualFeedOptions<T>,
    "initialScrolledUp" | "initialFocusKey" | "initialAlign" | "initialAtTop"
  >
): VirtualListInitialScroll {
  if (options.initialAtTop) return "start";
  if (options.initialFocusKey && items.some(item => getKey(item) === options.initialFocusKey)) {
    return { key: options.initialFocusKey, align: options.initialAlign ?? "center" };
  }
  if (options.initialScrolledUp) {
    const target = items[Math.floor(items.length * SCROLLED_UP_RATIO)];
    return target === undefined ? "start" : { key: getKey(target), align: "start" };
  }
  return "end";
}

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
  const [initialScroll] = useState(() =>
    initialScrollFor(items, getKey, {
      initialScrolledUp,
      initialFocusKey,
      initialAlign,
      initialAtTop,
    })
  );
  const [presetNewCount, setPresetNewCount] = useState(initialNewCount);
  const list = useVirtualList({
    items,
    getKey,
    estimateSize: item => (estimateSize ? estimateSize(item) : DEFAULT_ROW_PX),
    initialScroll,
  });

  const scrollToBottom = () => {
    setPresetNewCount(0);
    list.scrollToEnd();
  };

  const scrollToKey = (key: string, align: VirtualListAlign = "center") =>
    list.scrollToKey(key, align);

  return {
    scrollRef: list.scrollRef,
    virtualizer: list.virtualizer,
    virtualItems: list.virtualItems,
    totalSize: list.totalSize,
    visibleKeys: list.visibleKeys,
    activeKey: list.activeKey,
    isAtEnd: list.isAtEnd,
    newBelowCount: list.isAtEnd ? 0 : list.newBelowCount + presetNewCount,
    scrollToKey,
    scrollToBottom,
    handleScroll: list.handleScroll,
  };
}
