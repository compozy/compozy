import { useVirtualList, type VirtualListController } from "@compozy/ui";
import { useReducedMotionConfig } from "motion/react";
import { useEffect, useRef, useState } from "react";

import {
  FEED_EVENT,
  FEED_RANGE_TIMEOUT_MS,
  feedEarlierCount,
  feedEarlierRange,
  feedEstimateSize,
  feedHasEarlier,
  feedRows,
  feedUnreadCount,
  type FeedRow,
} from "../lib/panel-feed";
import type { PanelBlock } from "../types";
import { usePanelFeedFilters, type PanelFeedFilters } from "./use-panel-feed-filters";

/** One "Load earlier" request, open until the window's first item moves. */
interface EarlierRequest {
  from: number;
  timedOut: boolean;
}

export interface PanelFeed {
  list: VirtualListController<FeedRow>;
  rows: readonly FeedRow[];
  filters: PanelFeedFilters;
  /** Matches the program counted for the active filter or search. */
  matchCount: number;
  unreadCount: number;
  markedNumber: number | null;
  /** The cited item flashes once before its static mark (none under reduced motion). */
  flashingNumber: number | null;
  earlierCount: number;
  hasEarlier: boolean;
  earlierStatus: "idle" | "loading" | "failed";
  /** New items arrived below a list that overflows while the reader is away from the end. */
  showNewest: boolean;
  loadEarlier: () => void;
  jumpTo: (number: number) => void;
  endFlash: () => void;
  clearMark: () => void;
  markRead: () => void;
  goToNewest: () => void;
}

/**
 * The host view state of one `feed` block (US-021, UT-046). Filter, search and range are program
 * events; the program answers with frames. Scroll, the marked item and the dismissed unread
 * divider stay in this view, so two windows of one panel keep their own (US-029 AC-4).
 */
export function usePanelFeed(
  block: PanelBlock,
  sendEvent: ((handler: string, args?: readonly unknown[]) => void) | undefined
): PanelFeed {
  // The overflow test reads the virtualizer's measured viewport, a mutable instance field that a
  // compiled reader would keep from its first render.
  "use no memo";

  const blockId = block.id ?? "";
  const items = block.items ?? [];
  const feedWindow = block.window ?? null;
  const reducedMotion = useReducedMotionConfig() ?? false;
  const [nowMs] = useState(() => Date.now());
  const [markedNumber, setMarkedNumber] = useState<number | null>(null);
  const [flashingNumber, setFlashingNumber] = useState<number | null>(null);
  const [readThrough, setReadThrough] = useState<number | null>(null);
  const [earlier, setEarlier] = useState<EarlierRequest | null>(null);
  const pendingJump = useRef<number | null>(null);

  const send = (handler: string, payload: Record<string, unknown>) =>
    sendEvent?.(handler, [{ block: blockId, ...payload }]);
  const filters = usePanelFeedFilters(block, send);

  const unreadFrom =
    typeof block.unread_from === "number" && block.unread_from !== readThrough
      ? block.unread_from
      : null;
  const rows = feedRows(items, unreadFrom, nowMs);
  const [initialScroll] = useState(() => {
    const unread = rows.find(row => row.unread);
    return unread ? { key: unread.key, align: "start" as const } : ("end" as const);
  });
  const list = useVirtualList({
    items: rows,
    getKey: row => row.key,
    estimateSize: feedEstimateSize,
    initialScroll,
  });

  // A cited item outside the window arrives with a later frame; jump once it is drawn.
  useEffect(() => {
    const wanted = pendingJump.current;
    if (wanted === null) return;
    const row = rows.find(candidate => candidate.number === wanted);
    if (row && list.scrollToKey(row.key, "center")) pendingJump.current = null;
  });

  const requestEarlier = (through?: number) => {
    const range = feedEarlierRange(feedWindow, through);
    if (!range || !feedWindow) return;
    const from = feedWindow.first;
    setEarlier({ from, timedOut: false });
    send(FEED_EVENT.range, { first: range.first, last: range.last });
    window.setTimeout(() => {
      setEarlier(current => (current?.from === from ? { from, timedOut: true } : current));
    }, FEED_RANGE_TIMEOUT_MS);
  };

  const jumpTo = (number: number) => {
    setMarkedNumber(number);
    setFlashingNumber(reducedMotion ? null : number);
    const row = rows.find(candidate => candidate.number === number);
    if (row && list.scrollToKey(row.key, "center")) return;
    pendingJump.current = number;
    filters.clearFilters();
    if (feedWindow && number < feedWindow.first) requestEarlier(number);
  };

  const markRead = () => {
    if (typeof block.unread_from === "number") setReadThrough(block.unread_from);
    const newest = rows.reduce<number | null>((last, row) => row.number ?? last, null);
    if (newest !== null) send(FEED_EVENT.focus, { read_through: newest });
  };

  const pending = earlier !== null && feedWindow !== null && earlier.from === feedWindow.first;
  const overflowing = list.totalSize > (list.virtualizer.scrollRect?.height ?? 0);
  return {
    list,
    rows,
    filters,
    matchCount: feedWindow?.total ?? rows.length,
    unreadCount: feedUnreadCount(items, unreadFrom),
    markedNumber,
    flashingNumber,
    earlierCount: feedEarlierCount(feedWindow, items.length),
    hasEarlier: feedHasEarlier(feedWindow, items.length) && feedEarlierRange(feedWindow) !== null,
    earlierStatus: !pending ? "idle" : earlier?.timedOut ? "failed" : "loading",
    showNewest: overflowing && !list.isAtEnd && list.newBelowCount > 0,
    loadEarlier: () => requestEarlier(),
    jumpTo,
    endFlash: () => setFlashingNumber(null),
    clearMark: () => {
      setMarkedNumber(null);
      setFlashingNumber(null);
    },
    markRead,
    goToNewest: () => {
      list.scrollToEnd();
      markRead();
    },
  };
}
