import { navigationKeyTarget } from "@/components/assistant-ui/hooks/thread-scroll-landing";
import { navigationKeyDirection } from "@/components/assistant-ui/timeline-scroll-anchoring";

import type { AgentMessageDrawerRow } from "../agent-message-rows";
import {
  captureFirstVisibleAnchor,
  findRangeLayoutChanged,
  findRangeScrollTop,
  isNearEnd,
  restoreMountedPrependAnchor,
  type FindRangeAlignment,
  type PrependAnchor,
} from "./agent-message-list-dom";

const END_RESTORE_STABLE_FRAMES = 2;
const END_RESTORE_MAX_PASSES = 8;
const FIND_ALIGN_STABLE_FRAMES = 4;
const FIND_ALIGN_MAX_FRAMES = 90;
/** Window in which a wheel, touch, key, or momentum gesture claims an incoming scroll event. */
const GESTURE_SCROLL_WINDOW_MS = 500;
/** Interactive controls whose pointer presses are activations, never scroll gestures. */
const NON_SCROLL_POINTER_SELECTOR =
  'button, a[href], summary, input, textarea, select, [role="button"], [role="link"]';

export interface DrawerScrollGestureState {
  /** Timestamp until which an armed wheel, touch, key, or momentum gesture claims scroll events. */
  armedUntil: number;
  /** Whether a non-interactive pointer press is currently held on the viewport (scrollbar/drag). */
  pointerHeld: boolean;
}

export function clearDrawerScrollGesture(state: DrawerScrollGestureState): void {
  state.armedUntil = 0;
  state.pointerHeld = false;
}

/**
 * Claims an incoming non-programmatic `scroll` event as a reader scroll when a viewport gesture
 * is active, extending the window so momentum scrolls and scrollbar drags stay recognized until
 * a jump clears the gesture.
 */
export function claimReaderScrollGesture(state: DrawerScrollGestureState): boolean {
  const now = performance.now();
  if (!state.pointerHeld && now > state.armedUntil) return false;
  state.armedUntil = now + GESTURE_SCROLL_WINDOW_MS;
  return true;
}

/**
 * Attaches viewport-only gesture listeners (`wheel`, `touchstart`, `touchmove`, `pointerdown`,
 * `pointerup`, `pointercancel`, `pointermove`, `keydown`) so browser-driven clamp and measurement
 * scrolls never look like reader input. A gesture counts only when a scroll follows it.
 */
export function attachDrawerScrollGestures(
  viewport: HTMLElement,
  state: DrawerScrollGestureState
): () => void {
  const controller = new AbortController();
  const passiveCapture = { capture: true, passive: true, signal: controller.signal };
  const arm = () => {
    state.armedUntil = performance.now() + GESTURE_SCROLL_WINDOW_MS;
  };
  const releasePointer = () => {
    state.pointerHeld = false;
  };
  const onPointerDown = (event: PointerEvent) => {
    if (event.target instanceof Element && event.target.closest(NON_SCROLL_POINTER_SELECTOR)) {
      return;
    }
    state.pointerHeld = true;
    if (event.target === viewport) arm();
  };
  const onPointerMove = (event: PointerEvent) => {
    if (state.pointerHeld && event.buttons === 0) state.pointerHeld = false;
  };
  const onKeyDown = (event: KeyboardEvent) => {
    if (event.defaultPrevented) return;
    if (event.key === "Tab" && !event.altKey && !event.ctrlKey && !event.metaKey) {
      arm();
      return;
    }
    const direction = navigationKeyDirection({
      key: event.key,
      shiftKey: event.shiftKey,
      defaultPrevented: false,
      target: navigationKeyTarget(event.target),
    });
    if (direction !== null) arm();
  };
  viewport.addEventListener("wheel", arm, passiveCapture);
  viewport.addEventListener("touchstart", arm, passiveCapture);
  viewport.addEventListener("touchmove", arm, passiveCapture);
  viewport.addEventListener("pointerdown", onPointerDown, passiveCapture);
  viewport.addEventListener("pointerup", releasePointer, passiveCapture);
  viewport.addEventListener("pointercancel", releasePointer, passiveCapture);
  viewport.addEventListener("pointermove", onPointerMove, passiveCapture);
  viewport.addEventListener("keydown", onKeyDown, { capture: true, signal: controller.signal });
  return () => controller.abort();
}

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
}

export interface AnchorVirtualizerHandle {
  measurementsCache: readonly { start: number }[];
  scrollOffset: number | null;
  cancelScroll: () => void;
  getTotalSize: () => number;
  getOffsetForIndex: (
    index: number,
    align?: "auto" | "start" | "center" | "end"
  ) => readonly [number, string] | undefined;
  scrollToIndex: (index: number, options?: { align?: "auto" | "start" | "center" | "end" }) => void;
}

export interface MountReadingRestoreResult {
  reportedViewKey: string | null;
  pendingAnchor: PendingPrependAnchor | null;
  startEndRestore: boolean;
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
    movedAfterJump: local.movedAfterJump,
    anchor: local.anchor,
    atEnd: local.atEnd,
    reportedViewKey,
  };
}

/**
 * Scrolls the virtualizer to `anchorIndex` aligned at `"start"` so the anchor row mounts and
 * measures before applying any saved offset (required for long messages scrolled past their top).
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
    return { reportedViewKey: saved.reportedViewKey, pendingAnchor: null, startEndRestore: false };
  }

  if (saved.atEnd) {
    local.anchor = saved.anchor;
    local.atEnd = true;
    scrollViewportToEnd(
      viewport,
      virtualizer,
      rows.length - 1,
      virtualTotalSize,
      options.runProgrammatic
    );
    return { reportedViewKey: saved.reportedViewKey, pendingAnchor: null, startEndRestore: true };
  }

  if (!saved.anchor) {
    local.anchor = null;
    local.atEnd = false;
    return { reportedViewKey: saved.reportedViewKey, pendingAnchor: null, startEndRestore: false };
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
  const pendingAnchor = restoreAnchorInViewport(
    viewport,
    content,
    virtualizer,
    saved.anchor,
    anchorIndex,
    options.runProgrammatic
  );
  return { reportedViewKey: saved.reportedViewKey, pendingAnchor, startEndRestore: false };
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
      needlesRef.current = null;
    }
  };

  needlesRef.current = needles;
  alignRange();
}
