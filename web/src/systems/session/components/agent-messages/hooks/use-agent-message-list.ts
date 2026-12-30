import {
  defaultRangeExtractor,
  useVirtualizer,
  type Range,
  type VirtualItem,
  type Virtualizer,
} from "@tanstack/react-virtual";
import { type RefObject, useEffect, useLayoutEffect, useRef, useState } from "react";

import { useSessionFindHighlights } from "@/components/assistant-ui/hooks/use-session-find-highlights";
import { measureVirtualRow } from "@/components/assistant-ui/hooks/use-thread-scroll-controller";
import { isRenderedElement } from "@/lib/scroll-owner";
import type { MessagesDrawerTarget } from "@/systems/session/contexts/session-window-drawer-store";

import type { AgentMessageDrawerRow } from "../agent-message-rows";

const FOLLOW_END_BAND_PX = 40;
const INITIAL_VIEWPORT_RECT = { width: 540, height: 640 };
const VIRTUAL_OVERSCAN = 6;
const EMPTY_NEEDLES: readonly string[] = [];

const ESTIMATE_OLDER_PX = 48;
const ESTIMATE_MOMENT_PX = 36;
const ESTIMATE_CONTINUED_BUBBLE_PX = 64;
const ESTIMATE_BUBBLE_PX = 112;

interface PrependAnchor {
  itemKey: string;
  offsetTop: number;
}

function estimateDrawerRow(row: AgentMessageDrawerRow | undefined): number {
  if (!row) return ESTIMATE_BUBBLE_PX;
  if (row.kind === "older") return ESTIMATE_OLDER_PX;
  if (row.kind === "moment") return ESTIMATE_MOMENT_PX;
  return row.continues ? ESTIMATE_CONTINUED_BUBBLE_PX : ESTIMATE_BUBBLE_PX;
}

/** Index of the sticky moment governing `startIndex` (the last moment at or before it), or -1. */
export function activeMomentIndexFor(
  rows: readonly AgentMessageDrawerRow[],
  startIndex: number
): number {
  if (rows.length === 0 || startIndex < 0) return -1;
  const upper = Math.min(startIndex, rows.length - 1);
  for (let index = upper; index >= 0; index -= 1) {
    if (rows[index]?.kind === "moment") return index;
  }
  return -1;
}

/** Keeps the active section's sticky moment mounted even when the section outgrows overscan. */
export function extractDrawerRange(rows: readonly AgentMessageDrawerRow[], range: Range): number[] {
  const base = defaultRangeExtractor(range);
  const momentIndex = activeMomentIndexFor(rows, range.startIndex);
  if (momentIndex < 0) return base;
  const firstWindowIndex = base[0];
  if (firstWindowIndex !== undefined && firstWindowIndex <= momentIndex) return base;
  return [momentIndex, ...base];
}

function observeDrawerViewportRect(
  virtualizer: Virtualizer<HTMLDivElement, HTMLDivElement>,
  publish: (rect: { width: number; height: number }) => void
): (() => void) | undefined {
  const viewport = virtualizer.scrollElement;
  if (!viewport) return undefined;
  const measure = () => {
    if (!isRenderedElement(viewport)) return;
    publish({
      width: viewport.clientWidth || INITIAL_VIEWPORT_RECT.width,
      height: viewport.clientHeight || INITIAL_VIEWPORT_RECT.height,
    });
  };
  measure();
  if (typeof ResizeObserver === "undefined") return undefined;
  const observer = new ResizeObserver(measure);
  observer.observe(viewport);
  return () => observer.disconnect();
}

function distanceFromEnd(viewport: HTMLElement): number {
  return viewport.scrollHeight - viewport.clientHeight - viewport.scrollTop;
}

function isNearEnd(viewport: HTMLElement): boolean {
  if (viewport.scrollHeight <= viewport.clientHeight) return true;
  return distanceFromEnd(viewport) <= FOLLOW_END_BAND_PX;
}

function activeStickyInset(viewport: HTMLElement, content: HTMLElement): number {
  const viewportRect = viewport.getBoundingClientRect();
  if (viewportRect.height <= 0) return 0;
  let inset = 0;
  const moments = content.querySelectorAll<HTMLElement>('[data-testid="agent-message-moment"]');
  for (const moment of moments) {
    const rect = moment.getBoundingClientRect();
    if (rect.height <= 0) continue;
    if (rect.top <= viewportRect.top + 1 && rect.bottom > viewportRect.top) {
      inset = Math.max(inset, rect.bottom - viewportRect.top);
    }
  }
  return Math.min(inset, viewportRect.height);
}

function findMiddleBubbleKey(viewport: HTMLElement, content: HTMLElement): string | null {
  const bubbles = content.querySelectorAll<HTMLElement>('[data-testid="agent-message-bubble"]');
  if (bubbles.length === 0) return null;
  const viewportRect = viewport.getBoundingClientRect();
  const hasLayoutRect = viewportRect.height > 0;
  const stickyInset = hasLayoutRect ? activeStickyInset(viewport, content) : 0;
  const visibleTop = hasLayoutRect ? viewportRect.top + stickyInset : viewport.scrollTop;
  const midpoint = hasLayoutRect
    ? visibleTop + (viewportRect.bottom - visibleTop) / 2
    : viewport.scrollTop + viewport.clientHeight / 2;

  let closestKey: string | null = null;
  let closestDistance = Number.POSITIVE_INFINITY;
  for (const bubble of bubbles) {
    const key = bubble.dataset.itemKey;
    if (!key) continue;
    const rect = bubble.getBoundingClientRect();
    const top = hasLayoutRect ? rect.top : bubble.offsetTop;
    const bottom = hasLayoutRect ? rect.bottom : bubble.offsetTop + bubble.offsetHeight;
    if (hasLayoutRect && bottom <= visibleTop) continue;
    const visibleBubbleTop = hasLayoutRect ? Math.max(top, visibleTop) : top;
    if (visibleBubbleTop <= midpoint && bottom >= midpoint) return key;
    const distance = Math.min(Math.abs(visibleBubbleTop - midpoint), Math.abs(bottom - midpoint));
    if (distance < closestDistance) {
      closestDistance = distance;
      closestKey = key;
    }
  }
  return closestKey;
}

function captureFirstVisibleAnchor(
  viewport: HTMLElement,
  content: HTMLElement
): PrependAnchor | null {
  const bubbles = content.querySelectorAll<HTMLElement>('[data-testid="agent-message-bubble"]');
  const viewportRect = viewport.getBoundingClientRect();
  const stickyInset = activeStickyInset(viewport, content);
  const visibleTop = viewportRect.top + stickyInset;
  for (const bubble of bubbles) {
    const itemKey = bubble.dataset.itemKey;
    if (!itemKey) continue;
    const rect = bubble.getBoundingClientRect();
    if (rect.bottom > visibleTop || viewportRect.height === 0) {
      return { itemKey, offsetTop: rect.top - viewportRect.top };
    }
  }
  return null;
}

function restoreMountedPrependAnchor(
  viewport: HTMLElement | null,
  content: HTMLElement | null,
  anchor: PrependAnchor | null
): boolean {
  if (!viewport || !content || !anchor) return false;
  const bubbles = content.querySelectorAll<HTMLElement>('[data-testid="agent-message-bubble"]');
  for (const bubble of bubbles) {
    if (bubble.dataset.itemKey !== anchor.itemKey) continue;
    const currentOffset = bubble.getBoundingClientRect().top - viewport.getBoundingClientRect().top;
    const delta = currentOffset - anchor.offsetTop;
    if (delta !== 0) {
      viewport.scrollTop += delta;
    }
    return true;
  }
  return false;
}

function firstItemKeyOf(rows: readonly AgentMessageDrawerRow[]): string | null {
  for (const row of rows) {
    if (row.kind === "item") return row.key;
  }
  return null;
}

function lastItemKeyOf(rows: readonly AgentMessageDrawerRow[]): string | null {
  for (let index = rows.length - 1; index >= 0; index -= 1) {
    const row = rows[index];
    if (row?.kind === "item") return row.key;
  }
  return null;
}

export interface UseAgentMessageListOptions {
  rows: readonly AgentMessageDrawerRow[];
  target: MessagesDrawerTarget;
  onView: (itemKey: string) => void;
  onLoadOlder: () => void;
}

export interface UseAgentMessageListResult {
  viewportRef: RefObject<HTMLDivElement | null>;
  contentRef: RefObject<HTMLDivElement | null>;
  virtualItems: VirtualItem[];
  virtualTotalSize: number;
  measureVirtualElement: (element: HTMLDivElement | null) => void;
  handleScroll: () => void;
  handleLoadOlder: () => void;
}

/**
 * Virtualization, sticky moment retention, target landing, follow-at-end, older-history anchoring,
 * find highlights and imperative middle-of-screen reporting for `AgentMessageList`.
 */
export function useAgentMessageList({
  rows,
  target,
  onView,
  onLoadOlder,
}: UseAgentMessageListOptions): UseAgentMessageListResult {
  "use no memo";

  const viewportRef = useRef<HTMLDivElement | null>(null);
  const contentRef = useRef<HTMLDivElement | null>(null);
  const atEndRef = useRef(true);
  const hasScrolledRef = useRef(false);
  const lastReportedViewRef = useRef<string | null>(null);
  const lastJumpedTargetRef = useRef<MessagesDrawerTarget | null>(null);
  const previousFirstKeyRef = useRef<string | null>(null);
  const previousLastKeyRef = useRef<string | null>(null);
  const prependAnchorRef = useRef<PrependAnchor | null>(null);
  const [momentHeight, setMomentHeight] = useState(ESTIMATE_MOMENT_PX);

  const firstItemKey = firstItemKeyOf(rows);
  const lastItemKey = lastItemKeyOf(rows);
  const targetIndex = rows.findIndex(row => row.kind === "item" && row.key === target.itemKey);
  const targetMomentIndex = targetIndex >= 0 ? activeMomentIndexFor(rows, targetIndex) : -1;
  const targetHasMoment = targetMomentIndex >= 0;
  const targetStickyHeight = targetHasMoment ? momentHeight : 0;

  // react-doctor-disable-next-line react-hooks-js/incompatible-library -- `use no memo` isolates TanStack Virtual's mutable measurement state in this hook.
  const virtualizer = useVirtualizer<HTMLDivElement, HTMLDivElement>({
    count: rows.length,
    getScrollElement: () => viewportRef.current,
    observeElementRect: observeDrawerViewportRect,
    getItemKey: index => rows[index]?.key ?? index,
    estimateSize: index => estimateDrawerRow(rows[index]),
    rangeExtractor: range => extractDrawerRange(rows, range),
    measureElement: (element, entry, instance) => {
      const size = measureVirtualRow(element, entry, instance);
      if (entry !== undefined && size > 0) {
        const index = instance.indexFromElement(element);
        if (rows[index]?.kind === "moment") {
          setMomentHeight(previous => (previous === size ? previous : size));
        }
      }
      return size;
    },
    scrollPaddingStart: targetStickyHeight,
    overscan: VIRTUAL_OVERSCAN,
    initialRect: INITIAL_VIEWPORT_RECT,
    useFlushSync: false,
  });

  useSessionFindHighlights(contentRef, target.needles ?? EMPTY_NEEDLES, target.itemKey);

  // Land on the target item whenever `target` changes (mark open, face click, quote jump, find).
  // A target in a section with a sticky moment never lands underneath the sticky line.
  useEffect(() => {
    if (targetIndex < 0) return;
    if (lastJumpedTargetRef.current === target) return;
    lastJumpedTargetRef.current = target;
    lastReportedViewRef.current = target.itemKey;

    const viewport = viewportRef.current;
    const viewportHeight = viewport?.clientHeight || INITIAL_VIEWPORT_RECT.height;
    const itemSize =
      virtualizer.measurementsCache[targetIndex]?.size ?? estimateDrawerRow(rows[targetIndex]);
    const align =
      target.ring && itemSize <= Math.max(0, viewportHeight - targetStickyHeight)
        ? "center"
        : "start";

    virtualizer.scrollToIndex(targetIndex, { align });
    if (viewport) {
      atEndRef.current = isNearEnd(viewport);
    }
  }, [rows, target, targetIndex, targetStickyHeight, viewportRef, virtualizer]);

  // Keep the visible message steady when older history prepends above it.
  useLayoutEffect(() => {
    const previousFirst = previousFirstKeyRef.current;
    previousFirstKeyRef.current = firstItemKey;
    if (!previousFirst || !firstItemKey || firstItemKey === previousFirst) return;

    const anchor = prependAnchorRef.current;
    prependAnchorRef.current = null;
    const anchorKey = anchor?.itemKey ?? previousFirst;
    const anchorIndex = rows.findIndex(row => row.kind === "item" && row.key === anchorKey);
    if (anchorIndex < 0) return;

    if (restoreMountedPrependAnchor(viewportRef.current, contentRef.current, anchor)) {
      return;
    }

    const anchorHasMoment = activeMomentIndexFor(rows, anchorIndex) >= 0;
    const anchorMeasurement = virtualizer.measurementsCache[anchorIndex];
    if (anchorHasMoment !== targetHasMoment && anchorMeasurement) {
      virtualizer.scrollToOffset(
        Math.max(0, anchorMeasurement.start - (anchorHasMoment ? momentHeight : 0)),
        { align: "start" }
      );
      return;
    }
    virtualizer.scrollToIndex(anchorIndex, { align: "start" });
  }, [contentRef, firstItemKey, momentHeight, rows, targetHasMoment, viewportRef, virtualizer]);

  // Follow newly appended items when the reader is already at the end (<= 40 px); never move
  // when reading above (UT-026).
  useLayoutEffect(() => {
    const previousLast = previousLastKeyRef.current;
    previousLastKeyRef.current = lastItemKey;
    if (!previousLast || !lastItemKey || lastItemKey === previousLast) return;

    const viewport = viewportRef.current;
    if (!viewport) return;
    const shouldFollow = hasScrolledRef.current ? atEndRef.current : isNearEnd(viewport);
    if (!shouldFollow) return;

    const lastIndex = rows.length - 1;
    if (lastIndex >= 0) {
      virtualizer.scrollToIndex(lastIndex, { align: "end" });
    }
    const targetTop = Math.max(
      0,
      Math.max(viewport.scrollHeight, virtualizer.getTotalSize()) - viewport.clientHeight
    );
    viewport.scrollTop = targetTop;
    atEndRef.current = true;
  }, [lastItemKey, rows.length, viewportRef, virtualizer]);

  const handleScroll = () => {
    const viewport = viewportRef.current;
    const content = contentRef.current;
    if (!viewport || !content) return;
    hasScrolledRef.current = true;
    atEndRef.current = isNearEnd(viewport);

    const middleKey = findMiddleBubbleKey(viewport, content);
    if (middleKey && middleKey !== lastReportedViewRef.current) {
      lastReportedViewRef.current = middleKey;
      onView(middleKey);
    }
  };

  const handleLoadOlder = () => {
    const viewport = viewportRef.current;
    const content = contentRef.current;
    if (viewport && content) {
      prependAnchorRef.current = captureFirstVisibleAnchor(viewport, content);
    }
    onLoadOlder();
  };

  return {
    viewportRef,
    contentRef,
    virtualItems: virtualizer.getVirtualItems(),
    virtualTotalSize: virtualizer.getTotalSize(),
    measureVirtualElement: virtualizer.measureElement,
    handleScroll,
    handleLoadOlder,
  };
}
