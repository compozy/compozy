import type { AgentMessageDrawerRow } from "@compozy/client-core/transcript";
import { elementScroll, useVirtualizer, type VirtualItem } from "@tanstack/react-virtual";
import { type RefObject, useEffect, useLayoutEffect, useRef, useState } from "react";

import { useSessionFindHighlights } from "@/components/assistant-ui/hooks/use-session-find-highlights";
import {
  measureVirtualRow,
  observeViewportRect,
} from "@/components/assistant-ui/hooks/use-thread-scroll-controller";
import type { MessagesDrawerTarget } from "@/systems/session/contexts/session-window-drawer-store";

import {
  activeMomentIndexFor,
  attachDrawerScrollGestures,
  captureFirstVisibleAnchor,
  claimReaderScrollGesture,
  clearDrawerScrollGesture,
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
  sameFindNeedles,
  scrollViewportToEnd,
  type DrawerScrollGestureState,
} from "./agent-message-list-dom";
import {
  cancelViewportRestore,
  commitReadingPosition,
  isRestoreEchoScroll,
  resolvePrependAnchor,
  restoreAnchorInViewport,
  restoreReadingPositionOnMount,
  startFindRangeAlignment,
  startViewportRestore,
  stepViewportRestore,
  type AgentMessageListReadingPosition,
  type LocalReadingState,
  type PendingViewportRestore,
  type ViewportRestoreSpec,
} from "./agent-message-list-reading";

export { activeMomentIndexFor, extractDrawerRange };

const INITIAL_VIEWPORT_RECT = { width: 540, height: 640 };
const VIRTUAL_OVERSCAN = 6;
const EMPTY_NEEDLES: readonly string[] = [];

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
    nearEndNow: true,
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
  const anchorCaptureWidthRef = useRef<number | null>(null);
  const viewportRestoreRef = useRef<PendingViewportRestore | null>(null);
  const rowsRef = useRef(rows);
  // Declared before every other layout effect, so a restore frame always reads the latest rows.
  useLayoutEffect(() => {
    rowsRef.current = rows;
  }, [rows]);
  const [momentHeight, setMomentHeight] = useState(ESTIMATE_MOMENT_PX);

  const cancelFindAlign = () => {
    findAlignNeedlesRef.current = null;
    if (findAlignFrameRef.current === null) return;
    cancelAnimationFrame(findAlignFrameRef.current);
    findAlignFrameRef.current = null;
  };
  const syncEndState = (viewport: HTMLElement) => {
    const atEndNow = isNearEnd(viewport);
    readingStateRef.current.atEnd = atEndNow;
    readingStateRef.current.nearEndNow = atEndNow;
  };
  useEffect(() => {
    const viewport = viewportRef.current;
    const detachGestures = viewport
      ? attachDrawerScrollGestures(viewport, scrollGestureRef.current, () => {
          anchorCaptureWidthRef.current = viewport.clientWidth;
          if (viewportRestoreRef.current === null) syncEndState(viewport);
        })
      : undefined;
    return () => {
      detachGestures?.();
      cancelFindAlign();
      cancelViewportRestore(viewportRestoreRef);
    };
  }, []);

  const captureLocalAnchor = (viewport: HTMLElement, content: HTMLElement) => {
    readingStateRef.current.anchor = captureFirstVisibleAnchor(viewport, content);
    anchorCaptureWidthRef.current = viewport.clientWidth;
  };
  const captureAnchorOrWidth = (viewport: HTMLElement, content: HTMLElement | null) => {
    if (content) captureLocalAnchor(viewport, content);
    else anchorCaptureWidthRef.current = viewport.clientWidth;
  };
  const isSameCaptureWidth = (viewport: HTMLElement) =>
    anchorCaptureWidthRef.current === null ||
    anchorCaptureWidthRef.current === viewport.clientWidth;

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
  const targetStickyHeight =
    targetIndex >= 0 && activeMomentIndexFor(rows, targetIndex) >= 0 ? momentHeight : 0;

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

  const beginViewportRestore = (
    viewport: HTMLElement,
    spec: ViewportRestoreSpec,
    targetVirtualizer: typeof virtualizer,
    hostReadingRef: typeof readingPositionRef
  ) => {
    startViewportRestore(viewportRestoreRef, spec, {
      viewport,
      getContent: () => contentRef.current,
      virtualizer: targetVirtualizer,
      getLastIndex: () => rowsRef.current.length - 1,
      getAnchorIndex: itemKey =>
        rowsRef.current.findIndex(row => row.kind === "item" && row.key === itemKey),
      local: readingStateRef.current,
      captureAnchor: captureLocalAnchor,
      readingPositionRef: hostReadingRef,
      lastReportedViewRef,
      runProgrammatic: runProgrammaticScroll,
    });
  };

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
      if (restored.restore && viewport) {
        beginViewportRestore(viewport, restored.restore, virtualizer, readingPositionRef);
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
    if (targetIndex < 0 || local.jumpedSeq === target.seq) {
      if (local.jumpedSeq !== target.seq || needlesChanged) cancelFindAlign();
      return undefined;
    }
    local.jumpedSeq = target.seq;
    local.movedAfterJump = false;
    clearDrawerScrollGesture(scrollGestureRef.current);
    cancelFindAlign();
    cancelViewportRestore(viewportRestoreRef);
    pendingFollowViewRef.current = false;
    lastReportedViewRef.current = target.itemKey;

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
      syncEndState(viewport);
      captureAnchorOrWidth(viewport, contentRef.current);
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
      captureAnchor: captureLocalAnchor,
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

    if (viewportRestoreRef.current?.kind === "end") {
      scrollGestureRef.current.armedUntil = 0;
      if (viewport) {
        beginViewportRestore(viewport, { kind: "end" }, virtualizer, readingPositionRef);
      }
      return;
    }

    const resolved = resolvePrependAnchor(
      rows,
      viewportRestoreRef.current,
      local.anchor,
      previousFirst,
      momentHeight
    );
    cancelViewportRestore(viewportRestoreRef);
    scrollGestureRef.current.armedUntil = 0;
    if (!resolved) return;

    const pendingRestore = restoreAnchorInViewport(
      viewport,
      content,
      virtualizer,
      resolved.anchor,
      resolved.index,
      runProgrammaticScroll
    );
    if (pendingRestore && viewport) {
      beginViewportRestore(viewport, pendingRestore, virtualizer, readingPositionRef);
    } else if (viewport && content) {
      captureLocalAnchor(viewport, content);
      commitReadingPosition(readingPositionRef, local, lastReportedViewRef.current);
    }
  }, [firstItemKey, leadingRowsKey, momentHeight, readingPositionRef, rows, virtualizer]);

  // Refine the prepend/remount anchor or end pin after virtual mount and variable-height settles.
  useLayoutEffect(() => {
    const viewport = viewportRef.current;
    const content = contentRef.current;
    const local = readingStateRef.current;

    if (viewportRestoreRef.current !== null) {
      stepViewportRestore(viewportRestoreRef, false);
      return;
    }

    if (viewport && content) {
      if (isSameCaptureWidth(viewport)) {
        captureLocalAnchor(viewport, content);
      }
      if (pendingFollowViewRef.current && lastItemKey && findBubbleByKey(content, lastItemKey)) {
        pendingFollowViewRef.current = false;
        reportVisibleBubble(viewport, content, lastItemKey, lastReportedViewRef, onView);
      }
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
      if (viewport && viewportRestoreRef.current === null) {
        const atEndNow = isNearEnd(viewport);
        local.nearEndNow = atEndNow;
        if (isSameCaptureWidth(viewport)) {
          local.atEnd = atEndNow;
          commitReadingPosition(readingPositionRef, local, lastReportedViewRef.current);
        }
      }
      return;
    }
    const hasPendingJump = targetIndex >= 0 && local.jumpedSeq !== target.seq;
    if (!viewport || hasPendingJump || findAlignFrameRef.current !== null) return;
    const shouldFollow = isSameCaptureWidth(viewport)
      ? local.atEnd
      : local.atEnd || local.nearEndNow;
    if (!shouldFollow) return;

    cancelViewportRestore(viewportRestoreRef);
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
      local.atEnd = true;
      captureAnchorOrWidth(viewport, content);
      if (content && findBubbleByKey(content, lastItemKey)) {
        pendingFollowViewRef.current = false;
        reportVisibleBubble(viewport, content, lastItemKey, lastReportedViewRef, onView);
      } else {
        pendingFollowViewRef.current = true;
      }
    }
    local.nearEndNow = true;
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

    if (isRestoreEchoScroll(viewportRestoreRef.current, viewport.scrollTop)) return;

    if (!claimReaderScrollGesture(scrollGestureRef.current)) {
      if (viewportRestoreRef.current !== null) return;
      const atEndNow = isNearEnd(viewport);
      local.nearEndNow = atEndNow;
      if (!isSameCaptureWidth(viewport)) return;
      local.atEnd = atEndNow;
      if (!local.anchor) {
        captureLocalAnchor(viewport, content);
      }
      commitReadingPosition(readingPositionRef, local, lastReportedViewRef.current);
      return;
    }

    cancelFindAlign();
    cancelViewportRestore(viewportRestoreRef);
    pendingFollowViewRef.current = false;
    local.movedAfterJump = true;
    syncEndState(viewport);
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
    if (viewport && content && viewportRestoreRef.current === null && isSameCaptureWidth(viewport))
      captureLocalAnchor(viewport, content);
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
