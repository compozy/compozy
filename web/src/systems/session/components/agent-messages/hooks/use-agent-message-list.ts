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
  findRangeLayoutChanged,
  findRangeScrollTop,
  firstItemKeyOf,
  isNearEnd,
  isProgrammaticScrollMatch,
  lastItemKeyOf,
  leadingRowsKeyOf,
  reportVisibleBubble,
  restoreMountedPrependAnchor,
  sameFindNeedles,
  type FindRangeAlignment,
  type PrependAnchor,
} from "./agent-message-list-dom";
import {
  commitReadingPosition,
  restoreAnchorInViewport,
  restoreReadingPositionOnMount,
  scrollViewportToEnd,
  type AgentMessageListReadingPosition,
  type LocalReadingState,
  type PendingPrependAnchor,
} from "./agent-message-list-reading";

export { activeMomentIndexFor, extractDrawerRange };

const INITIAL_VIEWPORT_RECT = { width: 540, height: 640 };
const VIRTUAL_OVERSCAN = 6;
const EMPTY_NEEDLES: readonly string[] = [];
const MAX_PREPEND_SETTLE_PASSES = 6;
const FIND_ALIGN_STABLE_FRAMES = 4;
const FIND_ALIGN_MAX_FRAMES = 90;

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
  });
  const restoredOnMountRef = useRef(false);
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
  const pendingEndRestorePassesRef = useRef(0);
  const [momentHeight, setMomentHeight] = useState(ESTIMATE_MOMENT_PX);

  // Rows re-render while they are measured, so the frame outlives one effect run. A new jump, a
  // scroll by the reader and unmount end it.
  const cancelFindAlign = () => {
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
      rows,
      viewport,
      content: contentRef.current,
      virtualizer,
      virtualTotalSize,
      maxSettlePasses: MAX_PREPEND_SETTLE_PASSES,
      runProgrammatic: action => runProgrammaticScroll(viewport, action),
    });
    if (restored) {
      lastReportedViewRef.current = restored.reportedViewKey;
      pendingPrependAnchorRef.current = restored.pendingAnchor;
      pendingEndRestorePassesRef.current = restored.pendingEndPasses;
    }
    commitReadingPosition(
      readingPositionRef,
      readingStateRef.current,
      lastReportedViewRef.current,
      true
    );
  }, [readingPositionRef, rows, target.seq, virtualTotalSize, virtualizer]);

  // Land on the target item ONLY on an intentional jump (`seq` changes; highlight-only
  // updates preserve `seq` and leave reader scroll untouched).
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
    cancelFindAlign();
    pendingFollowViewRef.current = false;
    pendingEndRestorePassesRef.current = 0;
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
      local.atEnd = isNearEnd(viewport);
      if (contentRef.current) {
        local.anchor = captureFirstVisibleAnchor(viewport, contentRef.current);
      }
    }
    commitReadingPosition(readingPositionRef, local, lastReportedViewRef.current);

    const needles = target.needles;
    if (!viewport || !needles || needles.length === 0) return undefined;

    // Cancel the initial index command once the range takes control so stale reconciles cannot
    // undo alignment while size compensations keep DOM and virtualizer offsets in lockstep.
    let frames = 0;
    let stableFrames = 0;
    let cancelledIndexCommand = false;
    let previousLayout: FindRangeAlignment | null = null;
    const alignRange = () => {
      findAlignFrameRef.current = null;
      const content = contentRef.current;
      const alignment = content
        ? findRangeScrollTop(viewport, content, target.itemKey, needles)
        : null;
      if (alignment === null) {
        stableFrames = 0;
        previousLayout = null;
      } else {
        const moved = Math.abs(alignment.top - viewport.scrollTop) > 0.5;
        const layoutChanged = findRangeLayoutChanged(previousLayout, alignment);
        if (!cancelledIndexCommand) {
          cancelledIndexCommand = true;
          virtualizer.cancelScroll();
        }
        if (moved || virtualizer.scrollOffset !== viewport.scrollTop) {
          runProgrammaticScroll(viewport, () => {
            if (moved) viewport.scrollTop = alignment.top;
            viewport.dispatchEvent(new Event("scroll"));
          });
          local.atEnd = isNearEnd(viewport);
          if (content) {
            local.anchor = captureFirstVisibleAnchor(viewport, content);
          }
          commitReadingPosition(readingPositionRef, local, lastReportedViewRef.current);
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
        // react-doctor-disable-next-line react-doctor/effect-raf-loop-needs-cancel -- `cancelFindAlign` ends the bounded loop on unmount, a new jump and a reader scroll; an effect cleanup would end it on each measured row.
        findAlignFrameRef.current = requestAnimationFrame(alignRange);
      } else {
        findAlignNeedlesRef.current = null;
      }
    };
    findAlignNeedlesRef.current = needles;
    alignRange();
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

    pendingEndRestorePassesRef.current = 0;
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

    if (pendingEndRestorePassesRef.current > 0 && viewport) {
      if (!isNearEnd(viewport)) {
        scrollViewportToEnd(viewport, virtualizer, rows.length - 1, virtualTotalSize, action =>
          runProgrammaticScroll(viewport, action)
        );
        pendingEndRestorePassesRef.current -= 1;
      }
      local.atEnd = true;
      if (content) local.anchor = captureFirstVisibleAnchor(viewport, content);
      commitReadingPosition(readingPositionRef, local, lastReportedViewRef.current);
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

    const status = restoreMountedPrependAnchor(viewport, content, pending, action =>
      runProgrammaticScroll(viewport, action)
    );
    if (status === "settled" || status === "adjusted") {
      pendingPrependAnchorRef.current =
        status === "settled" || pending.passes >= MAX_PREPEND_SETTLE_PASSES
          ? null
          : { ...pending, passes: pending.passes + 1 };
      if (viewport && content) {
        local.anchor = captureFirstVisibleAnchor(viewport, content);
        local.atEnd = isNearEnd(viewport);
        commitReadingPosition(readingPositionRef, local, lastReportedViewRef.current);
      }
    }
  }, [
    lastItemKey,
    onView,
    readingPositionRef,
    rows.length,
    virtualItems,
    virtualTotalSize,
    virtualizer,
  ]);

  // Follow newly appended items when the reader is already at the end (<= 40 px), including the
  // first overflow from a short list before any scroll event; never move when reading above.
  useLayoutEffect(() => {
    const viewport = viewportRef.current;
    const content = contentRef.current;
    const local = readingStateRef.current;
    const previousLast = previousLastKeyRef.current;
    previousLastKeyRef.current = lastItemKey;

    if (!previousLast || !lastItemKey || lastItemKey === previousLast) {
      if (viewport && pendingEndRestorePassesRef.current === 0) {
        local.atEnd = isNearEnd(viewport);
        commitReadingPosition(readingPositionRef, local, lastReportedViewRef.current);
      }
      return;
    }
    const hasPendingJump = targetIndex >= 0 && local.jumpedSeq !== target.seq;
    if (!viewport || !local.atEnd || hasPendingJump || findAlignFrameRef.current !== null) {
      return;
    }

    pendingEndRestorePassesRef.current = 0;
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
      if (pendingEndRestorePassesRef.current === 0) local.atEnd = isNearEnd(viewport);
      if (!pendingPrependAnchorRef.current) {
        local.anchor = captureFirstVisibleAnchor(viewport, content);
      }
      commitReadingPosition(readingPositionRef, local, lastReportedViewRef.current);
      return;
    }

    programmaticScrollTopRef.current = null;
    cancelFindAlign();
    pendingFollowViewRef.current = false;
    pendingPrependAnchorRef.current = null;
    pendingEndRestorePassesRef.current = 0;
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
