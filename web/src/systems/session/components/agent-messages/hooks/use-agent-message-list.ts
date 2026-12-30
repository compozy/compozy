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
  isProgrammaticScrollMatch,
  lastItemKeyOf,
  leadingRowsKeyOf,
  reportVisibleBubble,
  restoreMountedPrependAnchor,
  sameFindNeedles,
  type PrependAnchor,
} from "./agent-message-list-dom";
import {
  cancelEndRestore,
  cancelFindAlignment,
  commitReadingPosition,
  isAnchorAwaitingMeasurement,
  restoreAnchorInViewport,
  restoreReadingPositionOnMount,
  scrollAnchorIndexToStart,
  scrollViewportToEnd,
  startEndRestore,
  startFindRangeAlignment,
  stepEndRestore,
  stopFindAlignFrame,
  type AgentMessageListReadingPosition,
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
    anchor: null,
    atEnd: true,
    pendingFindNeedles: null,
  });
  const restoredOnMountRef = useRef(false);
  const resumePendingFindRef = useRef(false);
  const programmaticDepthRef = useRef(0);
  const programmaticScrollTopRef = useRef<number | null>(null);
  const lastReportedViewRef = useRef<string | null>(null);
  const previousFirstKeyRef = useRef<string | null>(null);
  const previousLeadingKeyRef = useRef<string | null>(null);
  const previousLastKeyRef = useRef<string | null>(null);
  const findAlignFrameRef = useRef<number | null>(null);
  const findAlignNeedlesRef = useRef<readonly string[] | null>(null);
  const pendingFollowViewRef = useRef(false);
  const pendingPrependAnchorRef = useRef<PendingPrependAnchor | null>(null);
  const endRestoreRef = useRef<PendingEndRestore | null>(null);
  const rowCountRef = useRef(rows.length);
  rowCountRef.current = rows.length;
  const [momentHeight, setMomentHeight] = useState(ESTIMATE_MOMENT_PX);

  // Unmount stops only the animation frame so host `pendingFindNeedles` survives breakpoint remount.
  useEffect(
    () => () => {
      stopFindAlignFrame({ frameRef: findAlignFrameRef, needlesRef: findAlignNeedlesRef });
      cancelEndRestore(endRestoreRef);
    },
    []
  );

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
    // Route virtualizer-driven writes through `runProgrammaticScroll` so size compensations and
    // scroll commands never look like reader scrolls.
    scrollToFn: (offset, options, instance) => {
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

  // Restore reading position when the list remounts under another dialog root (e.g. breakpoint
  // resize) while the same target jump is still active.
  useLayoutEffect(() => {
    if (restoredOnMountRef.current) return;
    restoredOnMountRef.current = true;

    const viewport = viewportRef.current;
    const restored = restoreReadingPositionOnMount({
      saved: readingPositionRef?.current ?? null,
      local: readingStateRef.current,
      targetSeq: target.seq,
      targetNeedles: target.needles,
      rows,
      viewport,
      content: contentRef.current,
      virtualizer,
      virtualTotalSize,
      runProgrammatic: action => runProgrammaticScroll(viewport, action),
    });
    if (restored) {
      lastReportedViewRef.current = restored.reportedViewKey;
      pendingPrependAnchorRef.current = restored.pendingAnchor;
      resumePendingFindRef.current = restored.resumePendingFind;
      if (restored.startEndRestore && viewport) {
        startEndRestore(endRestoreRef, {
          viewport,
          getContent: () => contentRef.current,
          virtualizer,
          getLastIndex: () => rowCountRef.current - 1,
          local: readingStateRef.current,
          readingPositionRef,
          lastReportedViewRef,
          runProgrammatic: action => runProgrammaticScroll(viewport, action),
        });
      }
    }
    commitReadingPosition(
      readingPositionRef,
      readingStateRef.current,
      lastReportedViewRef.current,
      true
    );
  }, [readingPositionRef, rows, target.needles, target.seq, virtualTotalSize, virtualizer]);

  // Land on the target item ONLY on an intentional jump (`seq` changes; highlight-only
  // updates preserve `seq` and leave reader scroll untouched), or resume an unfinished Find.
  useEffect(() => {
    const local = readingStateRef.current;
    const findRefs = { frameRef: findAlignFrameRef, needlesRef: findAlignNeedlesRef };
    const needlesChanged = !sameFindNeedles(findAlignNeedlesRef.current, target.needles);
    const resumingFind = resumePendingFindRef.current && local.jumpedSeq === target.seq;
    if (targetIndex < 0) {
      if (local.jumpedSeq !== target.seq || needlesChanged) {
        resumePendingFindRef.current = false;
        cancelFindAlignment(findRefs, local, readingPositionRef, lastReportedViewRef);
      }
      return undefined;
    }
    if (local.jumpedSeq === target.seq && !resumingFind) {
      if (needlesChanged) {
        cancelFindAlignment(findRefs, local, readingPositionRef, lastReportedViewRef);
      }
      return undefined;
    }
    resumePendingFindRef.current = false;

    const viewport = viewportRef.current;
    const viewportHeight = viewport?.clientHeight || INITIAL_VIEWPORT_RECT.height;
    const itemSize =
      virtualizer.measurementsCache[targetIndex]?.size ?? estimateDrawerRow(rows[targetIndex]);
    const align =
      target.ring && itemSize <= Math.max(0, viewportHeight - targetStickyHeight)
        ? "center"
        : "start";

    if (!resumingFind) {
      local.jumpedSeq = target.seq;
      cancelFindAlignment(findRefs, local, readingPositionRef, lastReportedViewRef);
      cancelEndRestore(endRestoreRef);
      pendingFollowViewRef.current = false;
      lastReportedViewRef.current = target.itemKey;
      pendingPrependAnchorRef.current = null;
      runProgrammaticScroll(viewport, () => {
        virtualizer.scrollToIndex(targetIndex, { align });
      });
    } else if (!contentRef.current || !findBubbleByKey(contentRef.current, target.itemKey)) {
      runProgrammaticScroll(viewport, () => {
        virtualizer.scrollToIndex(targetIndex, { align });
      });
    }

    const needles = target.needles;
    const hasNeedles = Boolean(viewport && needles && needles.length > 0);
    local.pendingFindNeedles = hasNeedles ? (needles ?? null) : null;
    if (viewport) {
      local.atEnd = isNearEnd(viewport);
      if (contentRef.current) {
        local.anchor = captureFirstVisibleAnchor(viewport, contentRef.current);
      }
    }
    commitReadingPosition(readingPositionRef, local, lastReportedViewRef.current);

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
      runProgrammatic: action => runProgrammaticScroll(viewport, action),
      onFinish: () => cancelFindAlignment(findRefs, local, readingPositionRef, lastReportedViewRef),
    });
    return undefined;
  }, [readingPositionRef, rows, target, targetIndex, targetStickyHeight, virtualizer]);

  // Detect a change above the first bubble (older items, a moment, the button) using the
  // latest visible anchor so an older no-item or failed request can never leave a stale anchor.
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
    const anchor = local.anchor;
    const anchorKey = anchor?.itemKey ?? previousFirst;
    const anchorIndex = rows.findIndex(row => row.kind === "item" && row.key === anchorKey);
    if (anchorIndex < 0) return;

    const anchorHasMoment = activeMomentIndexFor(rows, anchorIndex) >= 0;
    const resolvedAnchor: PrependAnchor = anchor ?? {
      itemKey: anchorKey,
      offsetTop: anchorHasMoment ? momentHeight : 0,
    };

    pendingPrependAnchorRef.current = restoreAnchorInViewport(
      viewport,
      content,
      virtualizer,
      resolvedAnchor,
      anchorIndex,
      action => runProgrammaticScroll(viewport, action)
    );
    if (!pendingPrependAnchorRef.current && viewport && content) {
      local.anchor = captureFirstVisibleAnchor(viewport, content);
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
        local.anchor = captureFirstVisibleAnchor(viewport, content);
        if (pendingFollowViewRef.current && lastItemKey && findBubbleByKey(content, lastItemKey)) {
          pendingFollowViewRef.current = false;
          reportVisibleBubble(viewport, content, lastItemKey, lastReportedViewRef, onView);
        }
        commitReadingPosition(readingPositionRef, local, lastReportedViewRef.current);
      }
      return;
    }

    const anchorIndex = rows.findIndex(row => row.kind === "item" && row.key === pending.itemKey);
    if (isAnchorAwaitingMeasurement(content, virtualizer, pending, anchorIndex)) {
      return;
    }

    const status = restoreMountedPrependAnchor(viewport, content, pending, action =>
      runProgrammaticScroll(viewport, action)
    );
    if (status === "missing") {
      if (pending.passes >= MAX_PREPEND_SETTLE_PASSES || anchorIndex < 0) {
        pendingPrependAnchorRef.current = null;
        return;
      }
      scrollAnchorIndexToStart(viewport, virtualizer, anchorIndex, action =>
        runProgrammaticScroll(viewport, action)
      );
      pendingPrependAnchorRef.current = { ...pending, passes: pending.passes + 1 };
      return;
    }

    pendingPrependAnchorRef.current =
      status === "settled" || pending.passes >= MAX_PREPEND_SETTLE_PASSES
        ? null
        : { ...pending, passes: pending.passes + 1 };
    if (viewport && content) {
      local.anchor = captureFirstVisibleAnchor(viewport, content);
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
    scrollViewportToEnd(viewport, virtualizer, rows.length - 1, virtualTotalSize, action =>
      runProgrammaticScroll(viewport, action)
    );
    local.atEnd = true;
    if (content && findBubbleByKey(content, lastItemKey)) {
      pendingFollowViewRef.current = false;
      reportVisibleBubble(viewport, content, lastItemKey, lastReportedViewRef, onView);
    } else {
      pendingFollowViewRef.current = true;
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

    if (isProgrammaticScrollMatch(viewport, programmaticScrollTopRef.current)) {
      if (endRestoreRef.current === null) local.atEnd = isNearEnd(viewport);
      if (!pendingPrependAnchorRef.current) {
        local.anchor = captureFirstVisibleAnchor(viewport, content);
      }
      commitReadingPosition(readingPositionRef, local, lastReportedViewRef.current);
      return;
    }

    programmaticScrollTopRef.current = null;
    cancelFindAlignment(
      { frameRef: findAlignFrameRef, needlesRef: findAlignNeedlesRef },
      local,
      readingPositionRef,
      lastReportedViewRef
    );
    cancelEndRestore(endRestoreRef);
    pendingFollowViewRef.current = false;
    pendingPrependAnchorRef.current = null;
    local.atEnd = isNearEnd(viewport);
    local.anchor = captureFirstVisibleAnchor(viewport, content);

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
      readingStateRef.current.anchor = captureFirstVisibleAnchor(viewport, content);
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
