import type { AgentMessageDrawerRow } from "@compozy/client-core/transcript";

import {
  activeMomentIndexFor,
  findBubbleByKey,
  findRangeLayoutChanged,
  findRangeScrollTop,
  isNearEnd,
  restoreMountedPrependAnchor,
  scrollAnchorIndexToStart,
  scrollViewportToEnd,
  type AnchorVirtualizerHandle,
  type FindRangeAlignment,
  type PrependAnchor,
} from "./agent-message-list-dom";

const RESTORE_STABLE_FRAMES = 2;
const END_RESTORE_MAX_PASSES = 8;
const ANCHOR_RESTORE_MAX_PASSES = 6;
const ANCHOR_RESTORE_MAX_FRAMES = 30;
const FIND_ALIGN_STABLE_FRAMES = 4;
const FIND_ALIGN_MAX_FRAMES = 90;
const RESTORE_ECHO_TOLERANCE_PX = 1;

export type ViewportRestoreSpec =
  | { kind: "end" }
  | { kind: "anchor"; anchor: PrependAnchor; passes: number };

export interface PendingViewportRestore {
  frameId: number | null;
  kind: "end" | "anchor";
  anchor: PrependAnchor | null;
  passes: number;
  remainingFrames: number;
  stableFrames: number;
  lastHeight: number;
  lastWrittenScrollTop: number | null;
  ctx: ViewportRestoreContext;
}

/**
 * Reading position owned outside the remounted drawer body so resizing across the inline/overlay
 * breakpoint replays unmoved jumps/Find and preserves reader-scrolled anchors and live-follow.
 */
export interface AgentMessageListReadingPosition {
  /** Identity token of the mounted list instance currently owning writes. */
  owner: object;
  /** Latest `target.seq` whose intentional jump has been handled. */
  jumpedSeq: number | null;
  /** Whether reader scroll or live follow moved the list since the last jump. */
  movedAfterJump: boolean;
  /** First visible bubble and its viewport offset (plus height fraction when scrolled above top). */
  anchor: PrependAnchor | null;
  /** Whether the reader was within the live-follow band at the end of the list. */
  atEnd: boolean;
  /** Last middle-of-screen item key reported through `onView`. */
  reportedViewKey: string | null;
}

export interface LocalReadingState {
  owner: object;
  jumpedSeq: number | null;
  movedAfterJump: boolean;
  anchor: PrependAnchor | null;
  atEnd: boolean;
  /** Whether the viewport is within the end band at its current width; never committed to host. */
  nearEndNow: boolean;
}

export interface MountReadingRestoreResult {
  reportedViewKey: string | null;
  restore: ViewportRestoreSpec | null;
}

export interface ViewportRestoreContext {
  viewport: HTMLElement;
  getContent: () => HTMLElement | null;
  virtualizer: AnchorVirtualizerHandle;
  getLastIndex: () => number;
  getAnchorIndex: (itemKey: string) => number;
  local: LocalReadingState;
  captureAnchor: (viewport: HTMLElement, content: HTMLElement) => void;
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
    movedAfterJump: local.movedAfterJump,
    anchor: local.anchor,
    atEnd: local.atEnd,
    reportedViewKey,
  };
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
): ViewportRestoreSpec | null {
  const immediate = restoreMountedPrependAnchor(viewport, content, anchor, runProgrammatic, () =>
    virtualizer.cancelScroll()
  );
  if (immediate === "settled") return null;
  if (immediate === "adjusted") return { kind: "anchor", anchor, passes: 1 };
  if (immediate === "clamped") return { kind: "anchor", anchor, passes: 0 };

  scrollAnchorIndexToStart(viewport, virtualizer, anchorIndex, runProgrammatic);
  return { kind: "anchor", anchor, passes: 0 };
}

/**
 * Resolves the anchor to hold across a prepend above the first bubble, keeping any pending
 * restore's anchor (including its height fraction) intact when older history arrives mid-restore.
 */
export function resolvePrependAnchor(
  rows: readonly AgentMessageDrawerRow[],
  pendingRestore: PendingViewportRestore | null,
  localAnchor: PrependAnchor | null,
  previousFirst: string,
  momentHeight: number
): { anchor: PrependAnchor; index: number } | null {
  const pendingAnchor = pendingRestore?.kind === "anchor" ? pendingRestore.anchor : null;
  const anchor = pendingAnchor ?? localAnchor;
  const anchorKey = anchor?.itemKey ?? previousFirst;
  const index = rows.findIndex(row => row.kind === "item" && row.key === anchorKey);
  if (index < 0) return null;
  if (pendingAnchor) return { anchor: pendingAnchor, index };
  if (anchor) return { anchor: { itemKey: anchor.itemKey, offsetTop: anchor.offsetTop }, index };
  const hasMoment = activeMomentIndexFor(rows, index) >= 0;
  return { anchor: { itemKey: anchorKey, offsetTop: hasMoment ? momentHeight : 0 }, index };
}

/** Whether a browser scroll event matches the last `scrollTop` written by a pending restore. */
export function isRestoreEchoScroll(
  active: PendingViewportRestore | null,
  scrollTop: number
): boolean {
  return (
    active !== null &&
    active.lastWrittenScrollTop !== null &&
    Math.abs(scrollTop - active.lastWrittenScrollTop) <= RESTORE_ECHO_TOLERANCE_PX
  );
}

export function cancelViewportRestore(ref: { current: PendingViewportRestore | null }): void {
  const active = ref.current;
  if (!active) return;
  if (active.frameId !== null) cancelAnimationFrame(active.frameId);
  ref.current = null;
}

function finalizeViewportRestore(
  ref: { current: PendingViewportRestore | null },
  ctx: ViewportRestoreContext,
  atEnd: boolean
): void {
  cancelViewportRestore(ref);
  ctx.local.atEnd = atEnd;
  ctx.local.nearEndNow = atEnd;
  const content = ctx.getContent();
  if (content) ctx.captureAnchor(ctx.viewport, content);
  commitReadingPosition(ctx.readingPositionRef, ctx.local, ctx.lastReportedViewRef.current);
}

function isAnchorAwaitingVirtualMeasure(
  ctx: ViewportRestoreContext,
  anchor: PrependAnchor
): boolean {
  const content = ctx.getContent();
  const anchorIndex = ctx.getAnchorIndex(anchor.itemKey);
  const cachedSize = anchorIndex >= 0 ? ctx.virtualizer.measurementsCache[anchorIndex]?.size : null;
  if (!content || cachedSize == null) return false;
  const bubble = findBubbleByKey(content, anchor.itemKey);
  if (!bubble) return false;
  const height = bubble.getBoundingClientRect().height;
  const desiredDepth =
    anchor.offsetFraction !== undefined && height > 0
      ? anchor.offsetFraction * height
      : -anchor.offsetTop;
  return desiredDepth > cachedSize;
}

/**
 * Runs one bounded pass for either an end-pin or anchor restore. Clamped writes do not consume
 * anchor passes and wait for content height growth within the total frame budget without
 * overwriting the host reading position mid-restore.
 */
export function stepViewportRestore(
  ref: { current: PendingViewportRestore | null },
  fromFrame: boolean
): boolean {
  const active = ref.current;
  if (!active) return false;
  const { ctx } = active;
  if (fromFrame) active.remainingFrames -= 1;

  const totalSize = ctx.virtualizer.getTotalSize();
  const height = Math.max(ctx.viewport.scrollHeight, totalSize);

  if (active.kind === "end") {
    active.passes += 1;
    if (!isNearEnd(ctx.viewport)) {
      scrollViewportToEnd(
        ctx.viewport,
        ctx.virtualizer,
        ctx.getLastIndex(),
        totalSize,
        ctx.runProgrammatic
      );
      active.lastWrittenScrollTop = ctx.viewport.scrollTop;
      active.stableFrames = 0;
    } else if (Math.abs(height - active.lastHeight) > 0.5) {
      active.stableFrames = 0;
    } else if (fromFrame) {
      active.stableFrames += 1;
    }
    active.lastHeight = height;

    if (
      active.stableFrames >= RESTORE_STABLE_FRAMES ||
      active.passes >= END_RESTORE_MAX_PASSES ||
      active.remainingFrames <= 0
    ) {
      finalizeViewportRestore(ref, ctx, true);
      return false;
    }
    return true;
  }

  const heightChanged = Math.abs(height - active.lastHeight) > 0.5;
  active.lastHeight = height;
  const anchor = active.anchor;
  if (!anchor) {
    cancelViewportRestore(ref);
    return false;
  }
  if (!fromFrame && isAnchorAwaitingVirtualMeasure(ctx, anchor)) {
    return true;
  }

  const status = restoreMountedPrependAnchor(
    ctx.viewport,
    ctx.getContent(),
    anchor,
    ctx.runProgrammatic,
    () => ctx.virtualizer.cancelScroll()
  );
  if (status === "adjusted" || status === "clamped") {
    active.lastWrittenScrollTop = ctx.viewport.scrollTop;
  }
  if (status === "settled") {
    if (heightChanged) {
      active.stableFrames = 0;
    } else if (fromFrame) {
      active.stableFrames += 1;
    }
    if (active.stableFrames >= RESTORE_STABLE_FRAMES || active.remainingFrames <= 0) {
      finalizeViewportRestore(ref, ctx, isNearEnd(ctx.viewport));
      return false;
    }
    return true;
  }

  active.stableFrames = 0;
  if (status === "missing") {
    const anchorIndex = ctx.getAnchorIndex(anchor.itemKey);
    if (anchorIndex < 0) {
      cancelViewportRestore(ref);
      return false;
    }
    const clamped = scrollAnchorIndexToStart(
      ctx.viewport,
      ctx.virtualizer,
      anchorIndex,
      ctx.runProgrammatic
    );
    active.lastWrittenScrollTop = ctx.viewport.scrollTop;
    if (!clamped) active.passes += 1;
  } else if (status === "adjusted") {
    active.passes += 1;
  }

  if (active.passes >= ANCHOR_RESTORE_MAX_PASSES || active.remainingFrames <= 0) {
    finalizeViewportRestore(ref, ctx, isNearEnd(ctx.viewport));
    return false;
  }
  return true;
}

/** Starts one bounded animation-frame settle loop shared by end and anchor restores. */
export function startViewportRestore(
  ref: { current: PendingViewportRestore | null },
  spec: ViewportRestoreSpec,
  ctx: ViewportRestoreContext
): void {
  cancelViewportRestore(ref);
  const state: PendingViewportRestore = {
    frameId: null,
    kind: spec.kind,
    anchor: spec.kind === "anchor" ? spec.anchor : null,
    passes: spec.kind === "anchor" ? spec.passes : 0,
    remainingFrames: spec.kind === "anchor" ? ANCHOR_RESTORE_MAX_FRAMES : END_RESTORE_MAX_PASSES,
    stableFrames: 0,
    lastHeight: Math.max(ctx.viewport.scrollHeight, ctx.virtualizer.getTotalSize()),
    lastWrittenScrollTop: ctx.viewport.scrollTop,
    ctx,
  };
  ref.current = state;

  const tick = () => {
    if (ref.current !== state) return;
    state.frameId = null;
    if (stepViewportRestore(ref, true) && ref.current === state) {
      state.frameId = requestAnimationFrame(tick);
    }
  };
  state.frameId = requestAnimationFrame(tick);
}

/**
 * Restores a host-owned reading position on body remount when the list moved after `targetSeq`.
 * When the list did not move after the last jump, returns `null` so the jump and its Find
 * alignment replay cleanly at the new width.
 */
export function restoreReadingPositionOnMount(options: {
  saved: AgentMessageListReadingPosition | null;
  local: LocalReadingState;
  targetSeq: number;
  rows: readonly AgentMessageDrawerRow[];
  viewport: HTMLElement | null;
  content: HTMLElement | null;
  virtualizer: AnchorVirtualizerHandle;
  virtualTotalSize: number;
  runProgrammatic: (action: () => void) => void;
}): MountReadingRestoreResult | null {
  const { saved, local, targetSeq, rows, viewport, content, virtualizer, virtualTotalSize } =
    options;
  if (!saved || saved.jumpedSeq !== targetSeq || !saved.movedAfterJump) return null;

  local.jumpedSeq = saved.jumpedSeq;
  local.movedAfterJump = true;

  if (!viewport) {
    local.anchor = saved.anchor;
    local.atEnd = saved.atEnd;
    local.nearEndNow = saved.atEnd;
    return { reportedViewKey: saved.reportedViewKey, restore: null };
  }

  if (saved.atEnd) {
    local.anchor = saved.anchor;
    local.atEnd = true;
    local.nearEndNow = true;
    scrollViewportToEnd(
      viewport,
      virtualizer,
      rows.length - 1,
      virtualTotalSize,
      options.runProgrammatic
    );
    return { reportedViewKey: saved.reportedViewKey, restore: { kind: "end" } };
  }

  if (!saved.anchor) {
    local.anchor = null;
    local.atEnd = false;
    local.nearEndNow = false;
    return { reportedViewKey: saved.reportedViewKey, restore: null };
  }

  const anchorIndex = rows.findIndex(
    row => row.kind === "item" && row.key === saved.anchor?.itemKey
  );
  if (anchorIndex < 0) {
    local.jumpedSeq = null;
    local.movedAfterJump = false;
    return null;
  }

  local.anchor = saved.anchor;
  local.atEnd = false;
  local.nearEndNow = false;
  const restore = restoreAnchorInViewport(
    viewport,
    content,
    virtualizer,
    saved.anchor,
    anchorIndex,
    options.runProgrammatic
  );
  return { reportedViewKey: saved.reportedViewKey, restore };
}

/**
 * Runs the bounded Find range alignment loop until the matched text sits visibly and stably in
 * `viewport`.
 */
export function startFindRangeAlignment(options: {
  viewport: HTMLElement;
  getContent: () => HTMLElement | null;
  virtualizer: AnchorVirtualizerHandle;
  itemKey: string;
  needles: readonly string[];
  local: LocalReadingState;
  captureAnchor: (viewport: HTMLElement, content: HTMLElement) => void;
  readingPositionRef?: { current: AgentMessageListReadingPosition | null };
  lastReportedViewRef: { current: string | null };
  frameRef: { current: number | null };
  needlesRef: { current: readonly string[] | null };
  runProgrammatic: (action: () => void) => void;
}): void {
  const {
    viewport,
    getContent,
    virtualizer,
    itemKey,
    needles,
    local,
    captureAnchor,
    readingPositionRef,
    lastReportedViewRef,
    frameRef,
    needlesRef,
    runProgrammatic,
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
        const atEndNow = isNearEnd(viewport);
        local.atEnd = atEndNow;
        local.nearEndNow = atEndNow;
        if (content) captureAnchor(viewport, content);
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
      needlesRef.current = null;
    }
  };

  needlesRef.current = needles;
  alignRange();
}
