/**
 * Feed block interaction state: filter chips, text search, earlier-range loading,
 * citation highlight with 1,400 ms flash, unread divider clearing, newest-first scroll
 * landing, and composer append.
 */
import { useEffect, useLayoutEffect, useRef, useState } from "react";

import type { CatalogFeedItem } from "../catalog-types";
import { RELEASE_NOW_ISO } from "../fixtures-release";

export interface UseCatalogFeedOptions {
  initialItems: readonly CatalogFeedItem[];
  earlierItems?: readonly CatalogFeedItem[];
  initialFilter?: string | null;
  initialSearch?: string;
  initialUnreadFrom?: number;
  initialMarkedNumber?: number | null;
  initialScrolledUp?: boolean;
  initialNewBelow?: number;
  initialLoadingEarlier?: boolean;
  initialEarlierError?: string;
}

function itemPlainText(item: CatalogFeedItem): string {
  if (item.markdown) return item.markdown;
  return item.spans.map(span => span.value).join("");
}

export function useCatalogFeed(opts: UseCatalogFeedOptions) {
  const [items, setItems] = useState<readonly CatalogFeedItem[]>(opts.initialItems);
  const [earlierQueue, setEarlierQueue] = useState<readonly CatalogFeedItem[]>(
    opts.earlierItems ?? []
  );
  const [loadingEarlier, setLoadingEarlier] = useState(Boolean(opts.initialLoadingEarlier));
  const [earlierError, setEarlierError] = useState<string | null>(opts.initialEarlierError ?? null);
  const [activeFilter, setActiveFilter] = useState<string | null>(opts.initialFilter ?? null);
  const [searchQuery, setSearchQuery] = useState(opts.initialSearch ?? "");
  const [unreadFrom, setUnreadFrom] = useState<number | undefined>(opts.initialUnreadFrom);
  const [markedNumber, setMarkedNumber] = useState<number | null>(opts.initialMarkedNumber ?? null);
  const [flashingNumber, setFlashingNumber] = useState<number | null>(null);
  const [scrolledUp, setScrolledUp] = useState(Boolean(opts.initialScrolledUp));
  const [newBelow, setNewBelow] = useState(opts.initialNewBelow ?? 0);
  const scrollRef = useRef<HTMLDivElement | null>(null);
  const flashTimer = useRef<number | null>(null);
  const loadTimer = useRef<number | null>(null);

  useLayoutEffect(() => {
    const el = scrollRef.current;
    if (el) {
      el.scrollTop = el.scrollHeight;
    }
  }, []);

  useEffect(() => {
    return () => {
      if (flashTimer.current !== null) window.clearTimeout(flashTimer.current);
      if (loadTimer.current !== null) window.clearTimeout(loadTimer.current);
    };
  }, []);

  const query = searchQuery.trim().toLowerCase();
  const visibleItems = items.filter(item => {
    if (activeFilter) {
      const target = activeFilter.toLowerCase();
      const matchesKind = (item.kind ?? "note").toLowerCase() === target;
      const matchesAuthor = item.author.toLowerCase() === target;
      if (!matchesKind && !matchesAuthor) return false;
    }
    if (!query) return true;
    const text = `${item.author} ${item.kind ?? ""} ${itemPlainText(item)}`.toLowerCase();
    return text.includes(query);
  });

  const hasActiveFilter = activeFilter !== null || query.length > 0;
  const unreadCount =
    unreadFrom === undefined
      ? 0
      : items.filter(item => item.number !== undefined && item.number >= unreadFrom).length;

  const scrollToBottom = () => {
    const el = scrollRef.current;
    if (el) el.scrollTop = el.scrollHeight;
  };

  const markCited = (num: number) => {
    setMarkedNumber(num);
    setFlashingNumber(num);
    const el = scrollRef.current?.querySelector(`[data-feed-number="${num}"]`);
    if (el instanceof HTMLElement) {
      el.scrollIntoView({ block: "nearest" });
    }
    if (flashTimer.current !== null) window.clearTimeout(flashTimer.current);
    flashTimer.current = window.setTimeout(() => setFlashingNumber(null), 1400);
  };

  const clearFilters = () => {
    setActiveFilter(null);
    setSearchQuery("");
  };

  const loadEarlier = () => {
    if (loadingEarlier || earlierQueue.length === 0) return;
    setEarlierError(null);
    setLoadingEarlier(true);
    loadTimer.current = window.setTimeout(() => {
      setItems(prev => [...earlierQueue, ...prev]);
      setEarlierQueue([]);
      setLoadingEarlier(false);
    }, 360);
  };

  const goToNewest = () => {
    setScrolledUp(false);
    setNewBelow(0);
    setUnreadFrom(undefined);
    scrollToBottom();
  };

  const appendNote = (text: string) => {
    const trimmed = text.trim();
    if (!trimmed) return;
    const maxNum = items.reduce((acc, it) => Math.max(acc, it.number ?? 0), 0);
    const nextNum = maxNum + 1;
    const nextItem: CatalogFeedItem = {
      key: `evt-${nextNum}`,
      number: nextNum,
      author: "You",
      kind: "note",
      time: RELEASE_NOW_ISO,
      spans: [{ kind: "text", value: trimmed }],
      media: [],
    };
    setItems(prev => [...prev, nextItem]);
    setScrolledUp(false);
    setNewBelow(0);
    window.requestAnimationFrame(scrollToBottom);
  };

  return {
    scrollRef,
    items,
    visibleItems,
    earlierCount: earlierQueue.length,
    loadingEarlier,
    earlierError,
    activeFilter,
    setActiveFilter,
    searchQuery,
    setSearchQuery,
    hasActiveFilter,
    clearFilters,
    unreadFrom,
    unreadCount,
    clearUnread: () => setUnreadFrom(undefined),
    markedNumber,
    flashingNumber,
    markCited,
    clearMark: () => setMarkedNumber(null),
    scrolledUp,
    setScrolledUp,
    newBelow,
    goToNewest,
    loadEarlier,
    appendNote,
  };
}
