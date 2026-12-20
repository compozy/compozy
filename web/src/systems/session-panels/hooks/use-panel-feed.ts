import { useLocale } from "@compozy/i18n/react";
import { useVirtualList, type VirtualListController } from "@compozy/ui";
import { useReducedMotionConfig } from "motion/react";
import { useEffect, useRef, useState } from "react";

import {
  FEED_EVENT,
  FEED_RANGE_PAGE,
  feedCitesEarlierPage,
  feedEarlierCount,
  feedEarlierRange,
  feedEstimateSize,
  feedHasEarlier,
  feedRows,
  feedUnreadCount,
  feedUnreadFrom,
  type FeedRow,
} from "../lib/panel-feed";
import type { PanelBlock } from "../types";
import { usePanelFeedEarlier, type PanelFeedEarlierStatus } from "./use-panel-feed-earlier";
import { usePanelFeedFilters, type PanelFeedFilters } from "./use-panel-feed-filters";

/**
 * "Go to newest" shows for a program label, or when new items arrived below a list that
 * overflows while the reader is away from the end.
 */
function newestCueShown(label: PanelBlock["label"], list: VirtualListController<FeedRow>) {
  if (label) return true;
  const overflowing = list.totalSize > (list.virtualizer.scrollRect?.height ?? 0);
  return overflowing && !list.isAtEnd && list.newBelowCount > 0;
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
  earlierStatus: PanelFeedEarlierStatus;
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
  sendEvent: ((handler: string, args?: readonly unknown[]) => void) | undefined,
  initialCitation: number | null = null
): PanelFeed {
  // The overflow test reads the virtualizer's measured viewport, a mutable instance field that a
  // compiled reader would keep from its first render.
  "use no memo";
  const locale = useLocale();

  const blockId = block.id ?? "";
  const items = block.items ?? [];
  const feedWindow = block.window ?? null;
  const reducedMotion = useReducedMotionConfig() ?? false;
  const [nowMs] = useState(() => Date.now());
  const [markedNumber, setMarkedNumber] = useState<number | null>(initialCitation);
  const [flashingNumber, setFlashingNumber] = useState<number | null>(null);
  const [readThrough, setReadThrough] = useState<number | null>(null);
  const pendingJump = useRef(initialCitation);
  const pendingNewest = useRef(false);

  const send = (handler: string, payload: Record<string, unknown>) =>
    sendEvent?.(handler, [{ block: blockId, ...payload }]);
  const filters = usePanelFeedFilters(block, send);
  const earlier = usePanelFeedEarlier(feedWindow, send);

  const unreadFrom = feedUnreadFrom(block.unread_from, readThrough);
  const rows = feedRows(items, unreadFrom, nowMs, locale);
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
    if (pendingNewest.current && !block.label) {
      pendingNewest.current = false;
      list.scrollToEnd();
    }
    const wanted = pendingJump.current;
    if (wanted === null) return;
    const row = rows.find(candidate => candidate.number === wanted);
    if (row && list.scrollToKey(row.key, "center")) pendingJump.current = null;
  });

  const jumpTo = (number: number) => {
    setMarkedNumber(number);
    setFlashingNumber(reducedMotion ? null : number);
    const row = rows.find(candidate => candidate.number === number);
    if (row && list.scrollToKey(row.key, "center")) return;
    pendingJump.current = number;
    if (!filters.filtering && feedCitesEarlierPage(feedWindow, number)) {
      earlier.request(number);
      return;
    }
    filters.resetFilters();
    send(FEED_EVENT.range, {
      first: number,
      last: Math.min(number + FEED_RANGE_PAGE - 1, Number.MAX_SAFE_INTEGER),
      citation: true,
    });
  };

  const markRead = () => {
    if (typeof block.unread_from === "number") setReadThrough(block.unread_from);
    const newest = rows.reduce<number | null>((last, row) => row.number ?? last, null);
    if (newest !== null) send(FEED_EVENT.focus, { read_through: newest });
  };

  return {
    list,
    rows,
    filters,
    matchCount: feedWindow?.total ?? rows.length,
    unreadCount: feedUnreadCount(items, unreadFrom),
    markedNumber,
    flashingNumber,
    earlierCount: block.label ? 0 : feedEarlierCount(feedWindow, items.length),
    hasEarlier: feedHasEarlier(feedWindow, items.length) && feedEarlierRange(feedWindow) !== null,
    earlierStatus: earlier.status,
    showNewest: newestCueShown(block.label, list),
    loadEarlier: () => earlier.request(filters.filtering ? 1 : undefined),
    jumpTo,
    endFlash: () => setFlashingNumber(null),
    clearMark: () => {
      setMarkedNumber(null);
      setFlashingNumber(null);
    },
    markRead,
    goToNewest: () => {
      if (block.label && feedWindow) {
        pendingNewest.current = true;
        setMarkedNumber(null);
        setFlashingNumber(null);
        send(FEED_EVENT.focus, { read_through: feedWindow.last, newest: true });
        return;
      }
      list.scrollToEnd();
      markRead();
    },
  };
}
