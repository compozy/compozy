import {
  defaultRangeExtractor,
  elementScroll,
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
import type { MessagesDrawerTarget } from "@/systems/session/contexts/session-window-drawer-store";

import type { AgentMessageDrawerRow } from "../agent-message-rows";
import {
  captureFirstVisibleAnchor,
  findBubbleByKey,
  findMiddleBubbleKey,
  findRangeLayoutChanged,
  findRangeScrollTop,
  isNearEnd,
  isProgrammaticScrollMatch,
  reportVisibleBubble,
  restoreMountedPrependAnchor,
  sameFindNeedles,
  type FindRangeAlignment,
  type PrependAnchor,
} from "./agent-message-list-dom";

const INITIAL_VIEWPORT_RECT = { width: 540, height: 640 };
const VIRTUAL_OVERSCAN = 6;
const EMPTY_NEEDLES: readonly string[] = [];
const MAX_PREPEND_SETTLE_PASSES = 6;

const ESTIMATE_OLDER_PX = 48;
const ESTIMATE_MOMENT_PX = 36;
const ESTIMATE_CONTINUED_BUBBLE_PX = 64;
const ESTIMATE_BUBBLE_PX = 112;
const ESTIMATE_SECTION_END_PX = 20;
const FIND_ALIGN_STABLE_FRAMES = 4;
const FIND_ALIGN_MAX_FRAMES = 90;

interface PendingPrependAnchor extends PrependAnchor {
  passes: number;
}

function estimateDrawerRow(row: AgentMessageDrawerRow | undefined): number {
  if (!row) return ESTIMATE_BUBBLE_PX;
  if (row.kind === "older") return ESTIMATE_OLDER_PX;
  if (row.kind === "moment") return ESTIMATE_MOMENT_PX;
  const base = row.continues ? ESTIMATE_CONTINUED_BUBBLE_PX : ESTIMATE_BUBBLE_PX;
  return row.endsSection ? base + ESTIMATE_SECTION_END_PX : base;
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

function firstItemKeyOf(rows: readonly AgentMessageDrawerRow[]): string | null {
  for (const row of rows) {
    if (row.kind === "item") return row.key;
  }
  return null;
}

/**
 * Everything above and including the first bubble. A page of plain conversation adds only a moment
 * line here, which moves the bubble although the first item key stays the same.
 */
function leadingRowsKeyOf(rows: readonly AgentMessageDrawerRow[]): string {
  const keys: string[] = [];
  for (const row of rows) {
    keys.push(row.key);
    if (row.kind === "item") break;
  }
  return keys.join("\n");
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
  const lastJumpedSeqRef = useRef<number | null>(null);
  const previousFirstKeyRef = useRef<string | null>(null);
  const previousLeadingKeyRef = useRef<string | null>(null);
  const previousLastKeyRef = useRef<string | null>(null);
  const findAlignFrameRef = useRef<number | null>(null);
  const findAlignOwnsScrollRef = useRef(false);
  const findAlignNeedlesRef = useRef<readonly string[] | null>(null);
  const pendingFollowViewRef = useRef(false);
  const visibleAnchorRef = useRef<PrependAnchor | null>(null);
  const pendingPrependAnchorRef = useRef<PendingPrependAnchor | null>(null);
  const [momentHeight, setMomentHeight] = useState(ESTIMATE_MOMENT_PX);

  // Rows re-render while they are measured, so the frame outlives one effect run. A new jump, a
  // scroll by the reader and unmount end it.
  const cancelFindAlign = () => {
    findAlignOwnsScrollRef.current = false;
    findAlignNeedlesRef.current = null;
    if (findAlignFrameRef.current === null) return;
    cancelAnimationFrame(findAlignFrameRef.current);
    findAlignFrameRef.current = null;
  };
  useEffect(() => cancelFindAlign, []);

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
  const leadingRowsKey = leadingRowsKeyOf(rows);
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
    // Route virtualizer-driven writes through `runProgrammaticScroll` so measurement adjustments
    // never look like reader scrolls; suppress stale reconciles while Find owns the viewport.
    scrollToFn: (offset, options, instance) => {
      if (findAlignOwnsScrollRef.current) return;
      runProgrammaticScroll(viewportRef.current, () => elementScroll(offset, options, instance));
    },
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

  const virtualItems = virtualizer.getVirtualItems();
  const virtualTotalSize = virtualizer.getTotalSize();

  useSessionFindHighlights(contentRef, target.needles ?? EMPTY_NEEDLES, target.itemKey);

  // Land on the target item ONLY on an intentional jump (`seq` changes; highlight-only
  // updates preserve `seq` and leave reader scroll untouched).
  useEffect(() => {
    const needlesChanged = !sameFindNeedles(findAlignNeedlesRef.current, target.needles);
    if (targetIndex < 0) {
      if (lastJumpedSeqRef.current !== target.seq || needlesChanged) cancelFindAlign();
      return undefined;
    }
    if (lastJumpedSeqRef.current === target.seq) {
      if (needlesChanged) cancelFindAlign();
      return undefined;
    }
    lastJumpedSeqRef.current = target.seq;
    cancelFindAlign();
    pendingFollowViewRef.current = false;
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

    // The index command keeps correcting the offset while rows are measured, which would undo the
    // alignment. Each pass replaces that command until the match is on screen on a settled layout.
    let frames = 0;
    let stableFrames = 0;
    let replacedIndexCommand = false;
    let previousLayout: FindRangeAlignment | null = null;
    const alignRange = () => {
      findAlignFrameRef.current = null;
      const content = contentRef.current;
      const alignment = content
        ? findRangeScrollTop(viewport, content, target.itemKey, needles)
        : null;
      if (alignment === null) {
        findAlignOwnsScrollRef.current = false;
        stableFrames = 0;
        previousLayout = null;
      } else {
        findAlignOwnsScrollRef.current = true;
        const moved = Math.abs(alignment.top - viewport.scrollTop) > 0.5;
        const layoutChanged = findRangeLayoutChanged(previousLayout, alignment);
        if (moved || !replacedIndexCommand) {
          const replaceIndex = !replacedIndexCommand;
          replacedIndexCommand = true;
          runProgrammaticScroll(viewport, () => {
            if (replaceIndex) virtualizer.scrollToOffset(alignment.top, { align: "start" });
            viewport.scrollTop = alignment.top;
          });
          atEndRef.current = isNearEnd(viewport);
        }
        if (moved || !alignment.visible || layoutChanged) {
          stableFrames = 0;
        } else {
          stableFrames += 1;
        }
        previousLayout = alignment;
      }
      frames += 1;
      if (stableFrames < FIND_ALIGN_STABLE_FRAMES && frames < FIND_ALIGN_MAX_FRAMES) {
        findAlignFrameRef.current = requestAnimationFrame(alignRange);
      } else {
        findAlignOwnsScrollRef.current = false;
        findAlignNeedlesRef.current = null;
      }
    };
    findAlignNeedlesRef.current = needles;
    alignRange();
    return undefined;
  }, [rows, target, targetIndex, targetStickyHeight, viewportRef, virtualizer]);

  // Detect a change above the first bubble (older items, a moment, the button) using the
  // latest visible anchor so an older no-item or failed request can never leave a stale anchor.
  useLayoutEffect(() => {
    const viewport = viewportRef.current;
    const content = contentRef.current;
    const previousFirst = previousFirstKeyRef.current;
    const previousLeading = previousLeadingKeyRef.current;
    previousFirstKeyRef.current = firstItemKey;
    previousLeadingKeyRef.current = leadingRowsKey;

    if (!previousFirst || !firstItemKey || leadingRowsKey === previousLeading) {
      return;
    }

    const anchor = visibleAnchorRef.current;
    const anchorKey = anchor?.itemKey ?? previousFirst;
    const anchorIndex = rows.findIndex(row => row.kind === "item" && row.key === anchorKey);
    if (anchorIndex < 0) return;

    const anchorHasMoment = activeMomentIndexFor(rows, anchorIndex) >= 0;
    const resolvedAnchor: PrependAnchor = anchor ?? {
      itemKey: anchorKey,
      offsetTop: anchorHasMoment ? momentHeight : 0,
    };

    const immediate = restoreMountedPrependAnchor(viewport, content, resolvedAnchor, action =>
      runProgrammaticScroll(viewport, action)
    );
    if (immediate === "settled") {
      pendingPrependAnchorRef.current = null;
      if (viewport && content) {
        visibleAnchorRef.current = captureFirstVisibleAnchor(viewport, content);
      }
      return;
    }
    if (immediate === "adjusted") {
      pendingPrependAnchorRef.current = { ...resolvedAnchor, passes: 1 };
      return;
    }

    pendingPrependAnchorRef.current = { ...resolvedAnchor, passes: 0 };
    const anchorStart =
      virtualizer.measurementsCache[anchorIndex]?.start ??
      virtualizer.getOffsetForIndex(anchorIndex, "start")?.[0];
    if (anchorStart !== undefined) {
      const desiredTop = Math.max(0, anchorStart - resolvedAnchor.offsetTop);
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
  }, [contentRef, firstItemKey, leadingRowsKey, momentHeight, rows, viewportRef, virtualizer]);

  // Refine the prepend anchor after virtual mount and variable-height row measurements settle.
  useLayoutEffect(() => {
    const viewport = viewportRef.current;
    const content = contentRef.current;
    const pending = pendingPrependAnchorRef.current;

    if (!pending) {
      if (viewport && content) {
        visibleAnchorRef.current = captureFirstVisibleAnchor(viewport, content);
        if (pendingFollowViewRef.current && lastItemKey && findBubbleByKey(content, lastItemKey)) {
          pendingFollowViewRef.current = false;
          reportVisibleBubble(viewport, content, lastItemKey, lastReportedViewRef, onView);
        }
      }
      return;
    }

    const status = restoreMountedPrependAnchor(viewport, content, pending, action =>
      runProgrammaticScroll(viewport, action)
    );
    if (status === "settled") {
      pendingPrependAnchorRef.current = null;
      if (viewport && content) {
        visibleAnchorRef.current = captureFirstVisibleAnchor(viewport, content);
      }
      return;
    }
    if (status === "adjusted") {
      pendingPrependAnchorRef.current =
        pending.passes >= MAX_PREPEND_SETTLE_PASSES
          ? null
          : { ...pending, passes: pending.passes + 1 };
      if (viewport && content) {
        visibleAnchorRef.current = captureFirstVisibleAnchor(viewport, content);
      }
    }
  }, [contentRef, lastItemKey, onView, viewportRef, virtualItems, virtualTotalSize]);

  // Follow newly appended items when the reader is already at the end (<= 40 px), including the
  // first overflow from a short list before any scroll event; never move when reading above.
  useLayoutEffect(() => {
    const viewport = viewportRef.current;
    const content = contentRef.current;
    const previousLast = previousLastKeyRef.current;
    previousLastKeyRef.current = lastItemKey;

    if (!previousLast || !lastItemKey || lastItemKey === previousLast) {
      if (viewport) atEndRef.current = isNearEnd(viewport);
      return;
    }
    const hasPendingJump = targetIndex >= 0 && lastJumpedSeqRef.current !== target.seq;
    if (!viewport || !atEndRef.current || hasPendingJump || findAlignFrameRef.current !== null) {
      return;
    }

    const lastIndex = rows.length - 1;
    const targetTop = Math.max(
      0,
      Math.max(viewport.scrollHeight, virtualTotalSize) - viewport.clientHeight
    );
    runProgrammaticScroll(viewport, () => {
      if (lastIndex >= 0) {
        virtualizer.scrollToIndex(lastIndex, { align: "end" });
      }
      viewport.scrollTop = targetTop;
      viewport.dispatchEvent(new Event("scroll"));
    });
    atEndRef.current = true;
    if (content && findBubbleByKey(content, lastItemKey)) {
      pendingFollowViewRef.current = false;
      reportVisibleBubble(viewport, content, lastItemKey, lastReportedViewRef, onView);
    } else {
      pendingFollowViewRef.current = true;
    }
  }, [
    contentRef,
    lastItemKey,
    onView,
    rows.length,
    target.seq,
    targetIndex,
    viewportRef,
    virtualTotalSize,
    virtualizer,
  ]);

  const handleScroll = () => {
    const viewport = viewportRef.current;
    const content = contentRef.current;
    if (!viewport || !content) return;
    if (programmaticDepthRef.current > 0) return;

    if (isProgrammaticScrollMatch(viewport, programmaticScrollTopRef.current)) {
      atEndRef.current = isNearEnd(viewport);
      if (!pendingPrependAnchorRef.current) {
        visibleAnchorRef.current = captureFirstVisibleAnchor(viewport, content);
      }
      return;
    }

    programmaticScrollTopRef.current = null;
    cancelFindAlign();
    pendingFollowViewRef.current = false;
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
      visibleAnchorRef.current = captureFirstVisibleAnchor(viewport, content);
    }
    onLoadOlder();
  };

  return {
    viewportRef,
    contentRef,
    virtualItems,
    virtualTotalSize,
    measureVirtualElement: virtualizer.measureElement,
    handleScroll,
    handleLoadOlder,
  };
}
