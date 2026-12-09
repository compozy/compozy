import { useVirtualList, type VirtualListController } from "@compozy/ui";
import { useEffect, useRef, useState } from "react";

import {
  FEED_EVENT,
  FEED_RANGE_TIMEOUT_MS,
  FEED_SEARCH_DEBOUNCE_MS,
  feedEarlierCount,
  feedEarlierRange,
  feedEstimateSize,
  feedFilterFor,
  feedHasEarlier,
  feedRows,
  feedUnreadCount,
  type FeedRow,
} from "../lib/panel-feed";
import type { PanelBlock } from "../types";

/** One "Load earlier" request, open until the window's first item moves. */
interface EarlierRequest {
  from: number;
  timedOut: boolean;
}

export interface PanelFeed {
  list: VirtualListController<FeedRow>;
  rows: readonly FeedRow[];
  filters: readonly { id: string; label: string }[];
  searchable: boolean;
  activeFilter: string | null;
  query: string;
  filtering: boolean;
  /** Matches the program counted for the active filter or search. */
  matchCount: number;
  unreadCount: number;
  markedNumber: number | null;
  earlierCount: number;
  hasEarlier: boolean;
  earlierStatus: "idle" | "loading" | "failed";
  selectFilter: (id: string | null) => void;
  selectName: (name: string) => void;
  setQuery: (query: string) => void;
  clearFilters: () => void;
  loadEarlier: () => void;
  jumpTo: (number: number) => void;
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
  const blockId = block.id ?? "";
  const items = block.items ?? [];
  const feedWindow = block.window ?? null;
  const filters = block.filters ?? [];
  const [nowMs] = useState(() => Date.now());
  const [activeFilter, setActiveFilter] = useState<string | null>(null);
  const [query, setQueryState] = useState("");
  const [markedNumber, setMarkedNumber] = useState<number | null>(null);
  const [readThrough, setReadThrough] = useState<number | null>(null);
  const [earlier, setEarlier] = useState<EarlierRequest | null>(null);
  const searchTimer = useRef<number | undefined>(undefined);
  const pendingJump = useRef<number | null>(null);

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

  useEffect(() => {
    const timer = searchTimer;
    return () => window.clearTimeout(timer.current);
  }, []);

  const send = (handler: string, payload: Record<string, unknown>) =>
    sendEvent?.(handler, [{ block: blockId, ...payload }]);

  const selectFilter = (id: string | null) => {
    setActiveFilter(id);
    send(FEED_EVENT.filter, { filters: id === null ? [] : [id] });
  };

  const setQuery = (next: string) => {
    setQueryState(next);
    window.clearTimeout(searchTimer.current);
    searchTimer.current = window.setTimeout(
      () => send(FEED_EVENT.search, { query: next.trim() }),
      FEED_SEARCH_DEBOUNCE_MS
    );
  };

  const clearFilters = () => {
    window.clearTimeout(searchTimer.current);
    if (activeFilter !== null) selectFilter(null);
    if (query !== "") {
      setQueryState("");
      send(FEED_EVENT.search, { query: "" });
    }
  };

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
    const row = rows.find(candidate => candidate.number === number);
    if (row && list.scrollToKey(row.key, "center")) return;
    pendingJump.current = number;
    clearFilters();
    if (feedWindow && number < feedWindow.first) requestEarlier(number);
  };

  const markRead = () => {
    if (typeof block.unread_from === "number") setReadThrough(block.unread_from);
    const newest = rows.reduce<number | null>((last, row) => row.number ?? last, null);
    if (newest !== null) send(FEED_EVENT.focus, { read_through: newest });
  };

  const pending = earlier !== null && feedWindow !== null && earlier.from === feedWindow.first;
  const filtering = activeFilter !== null || query.trim() !== "";
  return {
    list,
    rows,
    filters,
    searchable: block.search === true,
    activeFilter,
    query,
    filtering,
    matchCount: feedWindow?.total ?? rows.length,
    unreadCount: feedUnreadCount(items, unreadFrom),
    markedNumber,
    earlierCount: feedEarlierCount(feedWindow, items.length),
    hasEarlier: feedHasEarlier(feedWindow, items.length) && feedEarlierRange(feedWindow) !== null,
    earlierStatus: !pending ? "idle" : earlier?.timedOut ? "failed" : "loading",
    selectFilter,
    selectName: name => {
      const id = feedFilterFor(filters, name);
      if (id !== null) selectFilter(activeFilter === id ? null : id);
    },
    setQuery,
    clearFilters,
    loadEarlier: () => requestEarlier(),
    jumpTo,
    clearMark: () => setMarkedNumber(null),
    markRead,
    goToNewest: () => {
      list.scrollToEnd();
      markRead();
    },
  };
}
