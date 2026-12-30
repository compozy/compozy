import { elementScroll, useVirtualizer, type VirtualItem } from "@tanstack/react-virtual";
import { type RefObject, useEffect, useLayoutEffect, useRef, useState } from "react";

import { useSessionFindHighlights } from "@/components/assistant-ui/hooks/use-session-find-highlights";
import {
  measureVirtualRow,
  observeViewportRect,
} from "@/components/assistant-ui/hooks/use-thread-scroll-controller";
import type { MessagesDrawerTarget } from "@/systems/session/contexts/session-window-drawer-store";

import type { AgentMessageDrawerRow } from "../agent-message-rows";
import {
  activeMomentIndexFor,
  captureFirstVisibleAnchor,
  ESTIMATE_MOMENT_PX,
  estimateDrawerRow,
  extractDrawerRange,
  findBubbleByKey,
  findMiddleBubbleKey,
  firstItemKeyOf,
  isNearEnd,
  lastItemKeyOf,
  leadingRowsKeyOf,
  reportVisibleBubble,
  restoreMountedPrependAnchor,
  sameFindNeedles,
  type PrependAnchor,
} from "./agent-message-list-dom";
import {
  attachDrawerScrollGestures,
  cancelEndRestore,
  claimReaderScrollGesture,
  clearDrawerScrollGesture,
  commitReadingPosition,
  restoreAnchorInViewport,
  restoreReadingPositionOnMount,
  scrollAnchorIndexToStart,
  scrollViewportToEnd,
  startEndRestore,
  startFindRangeAlignment,
  stepEndRestore,
  type AgentMessageListReadingPosition,
  type DrawerScrollGestureState,
  type LocalReadingState,
  type PendingEndRestore,
  type PendingPrependAnchor,
} from "./agent-message-list-reading";

export { activeMomentIndexFor, extractDrawerRange };

const INITIAL_VIEWPORT_RECT = { width: 540, height: 640 };
const VIRTUAL_OVERSCAN = 6;
const EMPTY_NEEDLES: readonly string[] = [];
const MAX_PREPEND_SETTLE_PASSES = 6;

export interface UseAgentMessageListOptions {
  rows: readonly AgentMessageDrawerRow[];
  target: MessagesDrawerTarget;
  onView: (itemKey: string) => void;
  onLoadOlder: () => void;
  /** Optional host-owned ref preserving reading position across breakpoint body remounts. */
  readingPositionRef?: RefObject<AgentMessageListReadingPosition | null>;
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
  readingPositionRef,
}: UseAgentMessageListOptions): UseAgentMessageListResult {
  "use no memo";

  const viewportRef = useRef<HTMLDivElement | null>(null);
  const contentRef = useRef<HTMLDivElement | null>(null);
  const readingStateRef = useRef<LocalReadingState>({
    owner: {},
    jumpedSeq: null,
    movedAfterJump: false,
    anchor: null,
    atEnd: true,
  });
  const restoredOnMountRef = useRef(false);
  const programmaticDepthRef = useRef(0);
  const scrollGestureRef = useRef<DrawerScrollGestureState>({ armedUntil: 0, pointerHeld: false });
  const lastReportedViewRef = useRef<string | null>(null);
  const previousFirstKeyRef = useRef<string | null>(null);
  const previousLeadingKeyRef = useRef<string | null>(null);
  const previousLastKeyRef = useRef<string | null>(null);
  const findAlignFrameRef = useRef<number | null>(null);
  const findAlignNeedlesRef = useRef<readonly string[] | null>(null);
  const pendingFollowViewRef = useRef(false);
  const pendingPrependAnchorRef = useRef<PendingPrependAnchor | null>(null);
  const anchorCaptureRef = useRef<{ scrollTop: number; width: number } | null>(null);
  const endRestoreRef = useRef<PendingEndRestore | null>(null);
  const rowCountRef = useRef(rows.length);
  rowCountRef.current = rows.length;
  const [momentHeight, setMomentHeight] = useState(ESTIMATE_MOMENT_PX);

  const cancelFindAlign = () => {
    findAlignNeedlesRef.current = null;
    if (findAlignFrameRef.current === null) return;
    cancelAnimationFrame(findAlignFrameRef.current);
    findAlignFrameRef.current = null;
  };
  useEffect(() => {
    const viewport = viewportRef.current;
    const detachGestures = viewport
      ? attachDrawerScrollGestures(viewport, scrollGestureRef.current)
      : undefined;
    return () => {
      detachGestures?.();
      cancelFindAlign();
      cancelEndRestore(endRestoreRef);
    };
  }, []);

  const captureLocalAnchor = (viewport: HTMLElement, content: HTMLElement) => {
    readingStateRef.current.anchor = captureFirstVisibleAnchor(viewport, content);
    anchorCaptureRef.current = { scrollTop: viewport.scrollTop, width: viewport.clientWidth };
  };

  const runProgrammaticScroll = (action: () => void) => {
    programmaticDepthRef.current += 1;
    try {
      action();
    } finally {
      programmaticDepthRef.current -= 1;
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
    // Route virtualizer-driven writes through `runProgrammaticScroll` so size compensations and
    // scroll commands never look like reader scrolls.
    scrollToFn: (offset, options, instance) => {
      runProgrammaticScroll(() => elementScroll(offset, options, instance));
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

  // Restore reading position when the list remounts under another dialog root (e.g. breakpoint
  // resize) and the list moved after the last jump. Unmoved jumps replay in the effect below.
  useLayoutEffect(() => {
    if (restoredOnMountRef.current) return;
    restoredOnMountRef.current = true;

    const viewport = viewportRef.current;
    const restored = restoreReadingPositionOnMount({
      saved: readingPositionRef?.current ?? null,
      local: readingStateRef.current,
      targetSeq: target.seq,
      rows,
      viewport,
      content: contentRef.current,
      virtualizer,
      virtualTotalSize,
      runProgrammatic: runProgrammaticScroll,
    });
    if (restored) {
      lastReportedViewRef.current = restored.reportedViewKey;
      pendingPrependAnchorRef.current = restored.pendingAnchor;
      if (restored.startEndRestore && viewport) {
        startEndRestore(endRestoreRef, {
          viewport,
          getContent: () => contentRef.current,
          virtualizer,
          getLastIndex: () => rowCountRef.current - 1,
          local: readingStateRef.current,
          readingPositionRef,
          lastReportedViewRef,
          runProgrammatic: runProgrammaticScroll,
        });
      }
    }
    commitReadingPosition(
      readingPositionRef,
      readingStateRef.current,
      lastReportedViewRef.current,
      true
    );
  }, [readingPositionRef, rows, target.seq, virtualTotalSize, virtualizer]);

  // Land on the target item on an intentional jump (`seq` changes; highlight-only updates preserve
  // `seq` and leave reader scroll untouched) or when an unmoved jump replays after remount.
  useEffect(() => {
    const local = readingStateRef.current;
    const needlesChanged = !sameFindNeedles(findAlignNeedlesRef.current, target.needles);
    if (targetIndex < 0) {
      if (local.jumpedSeq !== target.seq || needlesChanged) cancelFindAlign();
      return undefined;
    }
    if (local.jumpedSeq === target.seq) {
      if (needlesChanged) cancelFindAlign();
      return undefined;
    }
    local.jumpedSeq = target.seq;
    local.movedAfterJump = false;
    clearDrawerScrollGesture(scrollGestureRef.current);
    cancelFindAlign();
    cancelEndRestore(endRestoreRef);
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

    runProgrammaticScroll(() => {
      virtualizer.scrollToIndex(targetIndex, { align });
    });
    if (viewport) {
      local.atEnd = isNearEnd(viewport);
      if (contentRef.current) {
        captureLocalAnchor(viewport, contentRef.current);
      }
    }
    commitReadingPosition(readingPositionRef, local, lastReportedViewRef.current);

    const needles = target.needles;
    if (!viewport || !needles || needles.length === 0) return undefined;

    startFindRangeAlignment({
      viewport,
      getContent: () => contentRef.current,
      virtualizer,
      itemKey: target.itemKey,
      needles,
      local,
      readingPositionRef,
      lastReportedViewRef,
      frameRef: findAlignFrameRef,
      needlesRef: findAlignNeedlesRef,
      runProgrammatic: runProgrammaticScroll,
    });
    return undefined;
  }, [readingPositionRef, rows, target, targetIndex, targetStickyHeight, virtualizer]);

  // Detect a change above the first bubble (older items, a moment, the button) using the latest
  // visible pixel anchor so width-preserving prepends never shift the reader's view.
  useLayoutEffect(() => {
    const viewport = viewportRef.current;
    const content = contentRef.current;
    const local = readingStateRef.current;
    const previousFirst = previousFirstKeyRef.current;
    const previousLeading = previousLeadingKeyRef.current;
    previousFirstKeyRef.current = firstItemKey;
    previousLeadingKeyRef.current = leadingRowsKey;

    if (!previousFirst || !firstItemKey || leadingRowsKey === previousLeading) {
      return;
    }

    cancelEndRestore(endRestoreRef);
    scrollGestureRef.current.armedUntil = 0;
    const anchor = local.anchor;
    const anchorKey = anchor?.itemKey ?? previousFirst;
    const anchorIndex = rows.findIndex(row => row.kind === "item" && row.key === anchorKey);
    if (anchorIndex < 0) return;

    const anchorHasMoment = activeMomentIndexFor(rows, anchorIndex) >= 0;
    const resolvedAnchor: PrependAnchor = anchor
      ? { itemKey: anchor.itemKey, offsetTop: anchor.offsetTop }
      : {
          itemKey: anchorKey,
          offsetTop: anchorHasMoment ? momentHeight : 0,
        };

    pendingPrependAnchorRef.current = restoreAnchorInViewport(
      viewport,
      content,
      virtualizer,
      resolvedAnchor,
      anchorIndex,
      runProgrammaticScroll
    );
    if (!pendingPrependAnchorRef.current && viewport && content) {
      captureLocalAnchor(viewport, content);
      commitReadingPosition(readingPositionRef, local, lastReportedViewRef.current);
    }
  }, [firstItemKey, leadingRowsKey, momentHeight, readingPositionRef, rows, virtualizer]);

  // Refine the prepend/remount anchor or end pin after virtual mount and variable-height settles.
  useLayoutEffect(() => {
    const viewport = viewportRef.current;
    const content = contentRef.current;
    const local = readingStateRef.current;

    if (endRestoreRef.current !== null && viewport) {
      stepEndRestore(endRestoreRef, false);
      return;
    }

    const pending = pendingPrependAnchorRef.current;
    if (!pending) {
      if (viewport && content) {
        const lastCapture = anchorCaptureRef.current;
        const widthChangedAtSameScroll =
          lastCapture !== null &&
          lastCapture.scrollTop === viewport.scrollTop &&
          lastCapture.width !== viewport.clientWidth;
        if (!local.anchor || !widthChangedAtSameScroll) {
          captureLocalAnchor(viewport, content);
        }
        if (pendingFollowViewRef.current && lastItemKey && findBubbleByKey(content, lastItemKey)) {
          pendingFollowViewRef.current = false;
          reportVisibleBubble(viewport, content, lastItemKey, lastReportedViewRef, onView);
        }
        commitReadingPosition(readingPositionRef, local, lastReportedViewRef.current);
      }
      return;
    }

    const status = restoreMountedPrependAnchor(viewport, content, pending, runProgrammaticScroll);
    if (status === "missing") {
      const anchorIndex = rows.findIndex(row => row.kind === "item" && row.key === pending.itemKey);
      if (pending.passes >= MAX_PREPEND_SETTLE_PASSES || anchorIndex < 0) {
        pendingPrependAnchorRef.current = null;
        return;
      }
      scrollAnchorIndexToStart(viewport, virtualizer, anchorIndex, runProgrammaticScroll);
      pendingPrependAnchorRef.current = { ...pending, passes: pending.passes + 1 };
      return;
    }

    pendingPrependAnchorRef.current =
      status === "settled" || pending.passes >= MAX_PREPEND_SETTLE_PASSES
        ? null
        : { ...pending, passes: pending.passes + 1 };
    if (viewport && content) {
      captureLocalAnchor(viewport, content);
      local.atEnd = isNearEnd(viewport);
      commitReadingPosition(readingPositionRef, local, lastReportedViewRef.current);
    }
  }, [lastItemKey, onView, readingPositionRef, rows, virtualItems, virtualTotalSize, virtualizer]);

  // Follow newly appended items when the reader is already at the end (<= 40 px), including the
  // first overflow from a short list before any scroll event; never move when reading above.
  useLayoutEffect(() => {
    const viewport = viewportRef.current;
    const content = contentRef.current;
    const local = readingStateRef.current;
    const previousLast = previousLastKeyRef.current;
    previousLastKeyRef.current = lastItemKey;

    if (!previousLast || !lastItemKey || lastItemKey === previousLast) {
      if (viewport && endRestoreRef.current === null) {
        local.atEnd = isNearEnd(viewport);
        commitReadingPosition(readingPositionRef, local, lastReportedViewRef.current);
      }
      return;
    }
    const hasPendingJump = targetIndex >= 0 && local.jumpedSeq !== target.seq;
    if (!viewport || !local.atEnd || hasPendingJump || findAlignFrameRef.current !== null) {
      return;
    }

    cancelEndRestore(endRestoreRef);
    const scrollTopBefore = viewport.scrollTop;
    scrollViewportToEnd(
      viewport,
      virtualizer,
      rows.length - 1,
      virtualTotalSize,
      runProgrammaticScroll
    );
    const moved = Math.abs(viewport.scrollTop - scrollTopBefore) > 0.5;
    if (moved) {
      local.movedAfterJump = true;
    }
    local.atEnd = true;
    if (moved) {
      if (content && findBubbleByKey(content, lastItemKey)) {
        pendingFollowViewRef.current = false;
        reportVisibleBubble(viewport, content, lastItemKey, lastReportedViewRef, onView);
      } else {
        pendingFollowViewRef.current = true;
      }
    }
    commitReadingPosition(readingPositionRef, local, lastReportedViewRef.current);
  }, [
    lastItemKey,
    onView,
    readingPositionRef,
    rows.length,
    target.seq,
    targetIndex,
    virtualTotalSize,
    virtualizer,
  ]);

  const handleScroll = () => {
    const viewport = viewportRef.current;
    const content = contentRef.current;
    if (!viewport || !content) return;
    if (programmaticDepthRef.current > 0) return;
    const local = readingStateRef.current;

    if (!claimReaderScrollGesture(scrollGestureRef.current)) {
      if (endRestoreRef.current === null) local.atEnd = isNearEnd(viewport);
      if (!pendingPrependAnchorRef.current && !local.anchor) {
        captureLocalAnchor(viewport, content);
      }
      commitReadingPosition(readingPositionRef, local, lastReportedViewRef.current);
      return;
    }

    cancelFindAlign();
    cancelEndRestore(endRestoreRef);
    pendingFollowViewRef.current = false;
    pendingPrependAnchorRef.current = null;
    local.movedAfterJump = true;
    local.atEnd = isNearEnd(viewport);
    captureLocalAnchor(viewport, content);

    const middleKey = findMiddleBubbleKey(viewport, content);
    if (middleKey && middleKey !== lastReportedViewRef.current) {
      lastReportedViewRef.current = middleKey;
      onView(middleKey);
    }
    commitReadingPosition(readingPositionRef, local, lastReportedViewRef.current);
  };

  const handleLoadOlder = () => {
    const viewport = viewportRef.current;
    const content = contentRef.current;
    if (viewport && content) {
      captureLocalAnchor(viewport, content);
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
