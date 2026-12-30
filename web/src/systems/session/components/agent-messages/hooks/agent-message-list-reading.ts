import type { AgentMessageDrawerRow } from "../agent-message-rows";
import {
  captureFirstVisibleAnchor,
  findBubbleByKey,
  findRangeLayoutChanged,
  findRangeScrollTop,
  isNearEnd,
  restoreMountedPrependAnchor,
  sameFindNeedles,
  type FindRangeAlignment,
  type PrependAnchor,
} from "./agent-message-list-dom";

const END_RESTORE_STABLE_FRAMES = 2;
const END_RESTORE_MAX_PASSES = 8;
const FIND_ALIGN_STABLE_FRAMES = 4;
const FIND_ALIGN_MAX_FRAMES = 90;

export interface PendingPrependAnchor extends PrependAnchor {
  passes: number;
}

export interface PendingEndRestore {
  frameId: number | null;
  remaining: number;
  stableFrames: number;
  lastHeight: number;
  ctx: EndRestoreContext;
}

/**
 * Reading position owned outside the remounted drawer body so resizing across the inline/overlay
 * breakpoint preserves scroll position, consumed jump sequence, unfinished Find, and live-follow.
 */
export interface AgentMessageListReadingPosition {
  /** Identity token of the mounted list instance currently owning writes. */
  owner: object;
  /** Latest `target.seq` whose intentional jump has already been consumed. */
  jumpedSeq: number | null;
  /** First visible bubble and its pixel offset from the viewport top. */
  anchor: PrependAnchor | null;
  /** Whether the reader was within the live-follow band at the end of the list. */
  atEnd: boolean;
  /** Last middle-of-screen item key reported through `onView`. */
  reportedViewKey: string | null;
  /** Active Find needles still awaiting alignment settlement; `null` once settled or cancelled. */
  pendingFindNeedles: readonly string[] | null;
}

export interface LocalReadingState {
  owner: object;
  jumpedSeq: number | null;
  anchor: PrependAnchor | null;
  atEnd: boolean;
  pendingFindNeedles: readonly string[] | null;
}

export interface AnchorVirtualizerHandle {
  measurementsCache: readonly { start: number; size: number }[];
  scrollOffset: number | null;
  cancelScroll: () => void;
  getTotalSize: () => number;
  getOffsetForIndex: (
    index: number,
    align?: "auto" | "start" | "center" | "end"
  ) => readonly [number, string] | undefined;
  scrollToOffset: (
    toOffset: number,
    options?: { align?: "auto" | "start" | "center" | "end" }
  ) => void;
  scrollToIndex: (index: number, options?: { align?: "auto" | "start" | "center" | "end" }) => void;
}

export interface MountReadingRestoreResult {
  reportedViewKey: string | null;
  pendingAnchor: PendingPrependAnchor | null;
  startEndRestore: boolean;
  resumePendingFind: boolean;
}

export interface EndRestoreContext {
  viewport: HTMLElement;
  getContent: () => HTMLElement | null;
  virtualizer: AnchorVirtualizerHandle;
  getLastIndex: () => number;
  local: LocalReadingState;
  readingPositionRef?: { current: AgentMessageListReadingPosition | null };
  lastReportedViewRef: { current: string | null };
  runProgrammatic: (action: () => void) => void;
}

export function commitReadingPosition(
  ref: { current: AgentMessageListReadingPosition | null } | undefined,
  local: LocalReadingState,
  reportedViewKey: string | null,
  claim = false
): void {
  if (!ref) return;
  const current = ref.current;
  if (!claim && current !== null && current.owner !== local.owner) return;
  ref.current = {
    owner: local.owner,
    jumpedSeq: local.jumpedSeq,
    anchor: local.anchor,
    atEnd: local.atEnd,
    reportedViewKey,
    pendingFindNeedles: local.pendingFindNeedles,
  };
}

/**
 * Scrolls the virtualizer to `anchorIndex` aligned at `"start"` so the anchor row mounts and
 * measures before applying any saved offset (required when a long message has a negative offset).
 */
export function scrollAnchorIndexToStart(
  viewport: HTMLElement | null,
  virtualizer: AnchorVirtualizerHandle,
  anchorIndex: number,
  runProgrammatic: (action: () => void) => void
): void {
  const anchorStart =
    virtualizer.getOffsetForIndex(anchorIndex, "start")?.[0] ??
    virtualizer.measurementsCache[anchorIndex]?.start;
  runProgrammatic(() => {
    virtualizer.scrollToIndex(anchorIndex, { align: "start" });
    if (!viewport) return;
    if (
      anchorStart !== undefined &&
      Math.abs(viewport.scrollTop - Math.max(0, anchorStart)) > 0.5
    ) {
      viewport.scrollTop = Math.max(0, anchorStart);
    }
    if (virtualizer.scrollOffset !== viewport.scrollTop) {
      viewport.dispatchEvent(new Event("scroll"));
    }
  });
}

/**
 * Whether applying a negative `anchor.offsetTop` right now would scroll past the row's stale
 * virtualizer estimate and unmount it before `ResizeObserver` records its real taller height.
 */
export function isAnchorAwaitingMeasurement(
  content: HTMLElement | null,
  virtualizer: AnchorVirtualizerHandle,
  anchor: PrependAnchor,
  anchorIndex: number
): boolean {
  if (!content || anchor.offsetTop >= 0 || anchorIndex < 0) return false;
  const bubble = findBubbleByKey(content, anchor.itemKey);
  if (!bubble) return false;
  const bubbleHeight = bubble.getBoundingClientRect().height;
  const cachedSize = virtualizer.measurementsCache[anchorIndex]?.size ?? 0;
  return bubbleHeight + anchor.offsetTop > 0 && cachedSize + anchor.offsetTop <= 0;
}

/**
 * Restores `anchor` inside `viewport`, either adjusting immediately when its bubble is mounted or
 * mounting the anchor row first at `"start"` so follow-up settle passes apply its measured offset.
 */
export function restoreAnchorInViewport(
  viewport: HTMLElement | null,
  content: HTMLElement | null,
  virtualizer: AnchorVirtualizerHandle,
  anchor: PrependAnchor,
  anchorIndex: number,
  runProgrammatic: (action: () => void) => void
): PendingPrependAnchor | null {
  if (isAnchorAwaitingMeasurement(content, virtualizer, anchor, anchorIndex)) {
    return { ...anchor, passes: 0 };
  }
  const immediate = restoreMountedPrependAnchor(viewport, content, anchor, runProgrammatic);
  if (immediate === "settled") return null;
  if (immediate === "adjusted") return { ...anchor, passes: 1 };

  scrollAnchorIndexToStart(viewport, virtualizer, anchorIndex, runProgrammatic);
  return { ...anchor, passes: 0 };
}

/** Scrolls the virtualized drawer viewport to the bottom edge for live-follow or end restore. */
export function scrollViewportToEnd(
  viewport: HTMLElement,
  virtualizer: AnchorVirtualizerHandle,
  lastIndex: number,
  virtualTotalSize: number,
  runProgrammatic: (action: () => void) => void
): void {
  const targetTop = Math.max(
    0,
    Math.max(viewport.scrollHeight, virtualTotalSize) - viewport.clientHeight
  );
  runProgrammatic(() => {
    if (lastIndex >= 0) {
      virtualizer.scrollToIndex(lastIndex, { align: "end" });
    }
    viewport.scrollTop = targetTop;
    viewport.dispatchEvent(new Event("scroll"));
  });
}

export interface PendingFindAlignRefs {
  frameRef: { current: number | null };
  needlesRef: { current: readonly string[] | null };
}

export function stopFindAlignFrame(refs: PendingFindAlignRefs): void {
  refs.needlesRef.current = null;
  if (refs.frameRef.current === null) return;
  cancelAnimationFrame(refs.frameRef.current);
  refs.frameRef.current = null;
}

export function cancelFindAlignment(
  refs: PendingFindAlignRefs,
  local: LocalReadingState,
  readingPositionRef: { current: AgentMessageListReadingPosition | null } | undefined,
  lastReportedViewRef: { current: string | null }
): void {
  stopFindAlignFrame(refs);
  if (local.pendingFindNeedles !== null) {
    local.pendingFindNeedles = null;
    commitReadingPosition(readingPositionRef, local, lastReportedViewRef.current);
  }
}

export function cancelEndRestore(ref: { current: PendingEndRestore | null }): void {
  const active = ref.current;
  if (!active) return;
  if (active.frameId !== null) {
    cancelAnimationFrame(active.frameId);
  }
  ref.current = null;
}

/**
 * Runs one bounded end-restore check. Decrements `remaining` on every pass regardless of movement
 * so the restore always finishes once layout settles (leaving `local.atEnd` intact for live follow).
 */
export function stepEndRestore(
  ref: { current: PendingEndRestore | null },
  countStableFrame: boolean
): boolean {
  const active = ref.current;
  if (!active) return false;
  const { ctx } = active;
  active.remaining -= 1;

  const totalSize = ctx.virtualizer.getTotalSize();
  const height = Math.max(ctx.viewport.scrollHeight, totalSize);
  const nearEnd = isNearEnd(ctx.viewport);

  if (!nearEnd) {
    scrollViewportToEnd(
      ctx.viewport,
      ctx.virtualizer,
      ctx.getLastIndex(),
      totalSize,
      ctx.runProgrammatic
    );
    active.stableFrames = 0;
  } else if (Math.abs(height - active.lastHeight) > 0.5) {
    active.stableFrames = 0;
  } else if (countStableFrame) {
    active.stableFrames += 1;
  }
  active.lastHeight = height;

  ctx.local.atEnd = true;
  const content = ctx.getContent();
  if (content) ctx.local.anchor = captureFirstVisibleAnchor(ctx.viewport, content);
  commitReadingPosition(ctx.readingPositionRef, ctx.local, ctx.lastReportedViewRef.current);

  if (active.stableFrames >= END_RESTORE_STABLE_FRAMES || active.remaining <= 0) {
    cancelEndRestore(ref);
    return false;
  }
  return true;
}

/** Starts a bounded animation-frame settle window for remount end-restore. */
export function startEndRestore(
  ref: { current: PendingEndRestore | null },
  ctx: EndRestoreContext
): void {
  cancelEndRestore(ref);
  const state: PendingEndRestore = {
    frameId: null,
    remaining: END_RESTORE_MAX_PASSES,
    stableFrames: 0,
    lastHeight: Math.max(ctx.viewport.scrollHeight, ctx.virtualizer.getTotalSize()),
    ctx,
  };
  ref.current = state;

  const tick = () => {
    if (ref.current !== state) return;
    state.frameId = null;
    if (stepEndRestore(ref, true) && ref.current === state) {
      state.frameId = requestAnimationFrame(tick);
    }
  };
  state.frameId = requestAnimationFrame(tick);
}

/**
 * Restores a host-owned reading position into `local` on body remount when `targetSeq` matches
 * the already consumed jump sequence; returns `null` when a normal initial/new jump should run.
 */
export function restoreReadingPositionOnMount(options: {
  saved: AgentMessageListReadingPosition | null;
  local: LocalReadingState;
  targetSeq: number;
  targetNeedles: readonly string[] | undefined;
  rows: readonly AgentMessageDrawerRow[];
  viewport: HTMLElement | null;
  content: HTMLElement | null;
  virtualizer: AnchorVirtualizerHandle;
  virtualTotalSize: number;
  runProgrammatic: (action: () => void) => void;
}): MountReadingRestoreResult | null {
  const {
    saved,
    local,
    targetSeq,
    targetNeedles,
    rows,
    viewport,
    content,
    virtualizer,
    virtualTotalSize,
  } = options;
  if (!saved || saved.jumpedSeq !== targetSeq) return null;

  const hasPendingFind =
    saved.pendingFindNeedles !== null &&
    saved.pendingFindNeedles.length > 0 &&
    sameFindNeedles(saved.pendingFindNeedles, targetNeedles);
  if (hasPendingFind) {
    local.jumpedSeq = saved.jumpedSeq;
    local.anchor = saved.anchor;
    local.atEnd = saved.atEnd;
    local.pendingFindNeedles = saved.pendingFindNeedles;
    return {
      reportedViewKey: saved.reportedViewKey,
      pendingAnchor: null,
      startEndRestore: false,
      resumePendingFind: true,
    };
  }

  local.pendingFindNeedles = null;
  if (!viewport) {
    local.jumpedSeq = saved.jumpedSeq;
    local.anchor = saved.anchor;
    local.atEnd = saved.atEnd;
    return {
      reportedViewKey: saved.reportedViewKey,
      pendingAnchor: null,
      startEndRestore: false,
      resumePendingFind: false,
    };
  }

  if (saved.atEnd) {
    local.jumpedSeq = saved.jumpedSeq;
    local.anchor = saved.anchor;
    local.atEnd = true;
    scrollViewportToEnd(
      viewport,
      virtualizer,
      rows.length - 1,
      virtualTotalSize,
      options.runProgrammatic
    );
    return {
      reportedViewKey: saved.reportedViewKey,
      pendingAnchor: null,
      startEndRestore: true,
      resumePendingFind: false,
    };
  }

  if (!saved.anchor) {
    local.jumpedSeq = saved.jumpedSeq;
    local.anchor = null;
    local.atEnd = false;
    return {
      reportedViewKey: saved.reportedViewKey,
      pendingAnchor: null,
      startEndRestore: false,
      resumePendingFind: false,
    };
  }

  const anchorIndex = rows.findIndex(
    row => row.kind === "item" && row.key === saved.anchor?.itemKey
  );
  if (anchorIndex < 0) return null;

  local.jumpedSeq = saved.jumpedSeq;
  local.anchor = saved.anchor;
  local.atEnd = false;
  const pendingAnchor = restoreAnchorInViewport(
    viewport,
    content,
    virtualizer,
    saved.anchor,
    anchorIndex,
    options.runProgrammatic
  );
  return {
    reportedViewKey: saved.reportedViewKey,
    pendingAnchor,
    startEndRestore: false,
    resumePendingFind: false,
  };
}

/**
 * Runs the bounded Find range alignment loop until the matched text sits visibly and stably in
 * `viewport`, then calls `onFinish` to clear pending Find state.
 */
export function startFindRangeAlignment(options: {
  viewport: HTMLElement;
  getContent: () => HTMLElement | null;
  virtualizer: AnchorVirtualizerHandle;
  itemKey: string;
  needles: readonly string[];
  local: LocalReadingState;
  readingPositionRef?: { current: AgentMessageListReadingPosition | null };
  lastReportedViewRef: { current: string | null };
  frameRef: { current: number | null };
  needlesRef: { current: readonly string[] | null };
  runProgrammatic: (action: () => void) => void;
  onFinish: () => void;
}): void {
  const {
    viewport,
    getContent,
    virtualizer,
    itemKey,
    needles,
    local,
    readingPositionRef,
    lastReportedViewRef,
    frameRef,
    needlesRef,
    runProgrammatic,
    onFinish,
  } = options;

  let frames = 0;
  let stableFrames = 0;
  let cancelledIndexCommand = false;
  let previousLayout: FindRangeAlignment | null = null;

  const alignRange = () => {
    frameRef.current = null;
    const content = getContent();
    const alignment = content ? findRangeScrollTop(viewport, content, itemKey, needles) : null;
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
        runProgrammatic(() => {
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
      frameRef.current = requestAnimationFrame(alignRange);
    } else {
      onFinish();
    }
  };

  needlesRef.current = needles;
  alignRange();
}
