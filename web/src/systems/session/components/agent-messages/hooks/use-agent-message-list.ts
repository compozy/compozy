import {
  defaultRangeExtractor,
  useVirtualizer,
  type Range,
  type VirtualItem,
} from "@tanstack/react-virtual";
import { type RefObject, useEffect, useLayoutEffect, useRef, useState } from "react";

import { useSessionFindHighlights } from "@/components/assistant-ui/hooks/use-session-find-highlights";
import {
  measureVirtualRow,
  observeViewportRect,
} from "@/components/assistant-ui/hooks/use-thread-scroll-controller";
import { firstFindRange } from "@/components/assistant-ui/session-find-ranges";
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

function findBubbleByKey(content: HTMLElement, itemKey: string): HTMLElement | null {
  for (const bubble of content.querySelectorAll<HTMLElement>(
    '[data-testid="agent-message-bubble"]'
  )) {
    if (bubble.dataset.itemKey === itemKey) return bubble;
  }
  return null;
}

function restoreMountedPrependAnchor(
  viewport: HTMLElement | null,
  content: HTMLElement | null,
  anchor: PrependAnchor | null,
  runProgrammatic: (action: () => void) => void
): boolean {
  if (!viewport || !content || !anchor) return false;
  const bubble = findBubbleByKey(content, anchor.itemKey);
  if (!bubble) return false;
  const currentOffset = bubble.getBoundingClientRect().top - viewport.getBoundingClientRect().top;
  const delta = currentOffset - anchor.offsetTop;
  if (Math.abs(delta) > 0.5) {
    runProgrammatic(() => {
      viewport.scrollTop = Math.max(0, viewport.scrollTop + delta);
    });
  }
  return true;
}

function scrollFindRangeIntoView(
  viewport: HTMLElement,
  content: HTMLElement,
  itemKey: string,
  needles: readonly string[],
  runProgrammatic: (action: () => void) => void
): boolean {
  const bubble = findBubbleByKey(content, itemKey);
  if (!bubble) return false;
  const body = bubble.querySelector<HTMLElement>('[data-testid="agent-message-body"]') ?? bubble;
  const range = firstFindRange(body, needles) ?? firstFindRange(bubble, needles);
  if (!range) return true;
  const viewportRect = viewport.getBoundingClientRect();
  if (viewportRect.height <= 0) return true;
  const rangeRect = range.getBoundingClientRect();
  if (rangeRect.height <= 0 && rangeRect.top === 0 && rangeRect.bottom === 0) return true;
  const visibleTop = viewportRect.top + activeStickyInset(viewport, content);
  if (rangeRect.top >= visibleTop && rangeRect.bottom <= viewportRect.bottom) return true;
  const visibleHeight = Math.max(0, viewportRect.bottom - visibleTop);
  const desiredTop = visibleTop + Math.max(0, (visibleHeight - rangeRect.height) / 2);
  const delta = rangeRect.top - desiredTop;
  if (Math.abs(delta) > 0.5) {
    runProgrammatic(() => {
      viewport.scrollTop = Math.max(0, viewport.scrollTop + delta);
    });
  }
  return true;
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
  const programmaticDepthRef = useRef(0);
  const programmaticScrollTopRef = useRef<number | null>(null);
  const lastReportedViewRef = useRef<string | null>(null);
  const lastJumpedTargetRef = useRef<MessagesDrawerTarget | null>(null);
  const previousFirstKeyRef = useRef<string | null>(null);
  const previousLastKeyRef = useRef<string | null>(null);
  const prependAnchorRef = useRef<PrependAnchor | null>(null);
  const visibleAnchorRef = useRef<PrependAnchor | null>(null);
  const pendingPrependAnchorRef = useRef<PrependAnchor | null>(null);
  const [momentHeight, setMomentHeight] = useState(ESTIMATE_MOMENT_PX);

  const runProgrammaticScroll = (viewport: HTMLElement | null, action: () => void) => {
    programmaticDepthRef.current += 1;
    try {
      action();
    } finally {
      programmaticDepthRef.current -= 1;
      if (viewport) {
        programmaticScrollTopRef.current = viewport.scrollTop;
      }
    }
  };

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
    observeElementRect: observeViewportRect,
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
    if (targetIndex < 0) return undefined;
    if (lastJumpedTargetRef.current === target) return undefined;
    lastJumpedTargetRef.current = target;
    lastReportedViewRef.current = target.itemKey;
    pendingPrependAnchorRef.current = null;

    const viewport = viewportRef.current;
    const viewportHeight = viewport?.clientHeight || INITIAL_VIEWPORT_RECT.height;
    const itemSize =
      virtualizer.measurementsCache[targetIndex]?.size ?? estimateDrawerRow(rows[targetIndex]);
    const align =
      target.ring && itemSize <= Math.max(0, viewportHeight - targetStickyHeight)
        ? "center"
        : "start";

    runProgrammaticScroll(viewport, () => {
      virtualizer.scrollToIndex(targetIndex, { align });
    });
    if (viewport) {
      atEndRef.current = isNearEnd(viewport);
    }

    const needles = target.needles;
    if (!viewport || !needles || needles.length === 0) return undefined;

    let cancelled = false;
    let frameId = 0;
    let attempts = 0;
    const alignRange = () => {
      if (cancelled) return;
      const content = contentRef.current;
      if (
        content &&
        scrollFindRangeIntoView(viewport, content, target.itemKey, needles, action =>
          runProgrammaticScroll(viewport, action)
        )
      ) {
        atEndRef.current = isNearEnd(viewport);
        return;
      }
      if (attempts < 4) {
        attempts += 1;
        frameId = requestAnimationFrame(alignRange);
      }
    };
    alignRange();
    return () => {
      cancelled = true;
      if (frameId !== 0) cancelAnimationFrame(frameId);
    };
  }, [rows, target, targetIndex, targetStickyHeight, viewportRef, virtualizer]);

  // Keep the visible message steady when older history prepends above it (from either the drawer
  // button or the transcript), including prepends larger than overscan.
  useLayoutEffect(() => {
    const viewport = viewportRef.current;
    const content = contentRef.current;
    const previousFirst = previousFirstKeyRef.current;
    previousFirstKeyRef.current = firstItemKey;

    if (!previousFirst || !firstItemKey || firstItemKey === previousFirst) {
      const pending = pendingPrependAnchorRef.current;
      if (
        pending &&
        restoreMountedPrependAnchor(viewport, content, pending, action =>
          runProgrammaticScroll(viewport, action)
        )
      ) {
        pendingPrependAnchorRef.current = null;
        if (viewport && content) {
          visibleAnchorRef.current = captureFirstVisibleAnchor(viewport, content);
        }
      } else if (viewport && content && !pending) {
        visibleAnchorRef.current = captureFirstVisibleAnchor(viewport, content);
      }
      return;
    }

    const anchor = prependAnchorRef.current ?? visibleAnchorRef.current;
    prependAnchorRef.current = null;
    const anchorKey = anchor?.itemKey ?? previousFirst;
    const anchorIndex = rows.findIndex(row => row.kind === "item" && row.key === anchorKey);
    if (anchorIndex < 0) return;

    if (
      restoreMountedPrependAnchor(viewport, content, anchor, action =>
        runProgrammaticScroll(viewport, action)
      )
    ) {
      pendingPrependAnchorRef.current = null;
      if (viewport && content) {
        visibleAnchorRef.current = captureFirstVisibleAnchor(viewport, content);
      }
      return;
    }

    pendingPrependAnchorRef.current = anchor;
    const anchorHasMoment = activeMomentIndexFor(rows, anchorIndex) >= 0;
    const anchorStart =
      virtualizer.measurementsCache[anchorIndex]?.start ??
      virtualizer.getOffsetForIndex(anchorIndex, "start")?.[0];
    if (anchorStart !== undefined) {
      const desiredTop = anchor
        ? Math.max(0, anchorStart - anchor.offsetTop)
        : Math.max(0, anchorStart - (anchorHasMoment ? momentHeight : 0));
      runProgrammaticScroll(viewport, () => {
        virtualizer.scrollToOffset(desiredTop, { align: "start" });
        if (viewport) {
          viewport.scrollTop = desiredTop;
          viewport.dispatchEvent(new Event("scroll"));
        }
      });
      return;
    }
    runProgrammaticScroll(viewport, () => {
      virtualizer.scrollToIndex(anchorIndex, { align: "start" });
    });
  }, [contentRef, firstItemKey, momentHeight, rows, targetHasMoment, viewportRef, virtualizer]);

  // Follow newly appended items when the reader is already at the end (<= 40 px), including the
  // first overflow from a short list before any scroll event; never move when reading above.
  useLayoutEffect(() => {
    const viewport = viewportRef.current;
    const previousLast = previousLastKeyRef.current;
    previousLastKeyRef.current = lastItemKey;

    if (!previousLast || !lastItemKey || lastItemKey === previousLast) {
      if (viewport) atEndRef.current = isNearEnd(viewport);
      return;
    }
    if (!viewport || !atEndRef.current) return;

    const lastIndex = rows.length - 1;
    const targetTop = Math.max(
      0,
      Math.max(viewport.scrollHeight, virtualizer.getTotalSize()) - viewport.clientHeight
    );
    runProgrammaticScroll(viewport, () => {
      if (lastIndex >= 0) {
        virtualizer.scrollToIndex(lastIndex, { align: "end" });
      }
      viewport.scrollTop = targetTop;
    });
    atEndRef.current = true;
  }, [lastItemKey, rows.length, viewportRef, virtualizer]);

  const handleScroll = () => {
    const viewport = viewportRef.current;
    const content = contentRef.current;
    if (!viewport || !content) return;
    if (programmaticDepthRef.current > 0) return;

    const expectedTop = programmaticScrollTopRef.current;
    if (expectedTop !== null && Math.abs(viewport.scrollTop - expectedTop) <= 1) {
      programmaticScrollTopRef.current = null;
      atEndRef.current = isNearEnd(viewport);
      visibleAnchorRef.current = captureFirstVisibleAnchor(viewport, content);
      return;
    }

    programmaticScrollTopRef.current = null;
    pendingPrependAnchorRef.current = null;
    atEndRef.current = isNearEnd(viewport);
    visibleAnchorRef.current = captureFirstVisibleAnchor(viewport, content);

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
