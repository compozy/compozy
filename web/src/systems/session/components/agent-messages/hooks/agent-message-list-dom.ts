import type { AgentMessageDrawerRow } from "@compozy/client-core/transcript";
import { defaultRangeExtractor, type Range } from "@tanstack/react-virtual";

import { navigationKeyTarget } from "@/components/assistant-ui/hooks/thread-scroll-landing";
import { firstFindRange } from "@/components/assistant-ui/session-find-ranges";
import { navigationKeyDirection } from "@/components/assistant-ui/timeline-scroll-anchoring";

const FOLLOW_END_BAND_PX = 40;
/** Window in which a wheel, touch, key, or momentum gesture claims an incoming scroll event. */
const GESTURE_SCROLL_WINDOW_MS = 500;
/** Interactive controls whose pointer presses are activations, never scroll gestures. */
const NON_SCROLL_POINTER_SELECTOR =
  'button, a[href], summary, input, textarea, select, [role="button"], [role="link"]';
const ESTIMATE_OLDER_PX = 48;
export const ESTIMATE_MOMENT_PX = 36;
const ESTIMATE_CONTINUED_BUBBLE_PX = 64;
const ESTIMATE_BUBBLE_PX = 112;
const ESTIMATE_SECTION_END_PX = 20;

export interface PrependAnchor {
  itemKey: string;
  offsetTop: number;
  /** Fraction of the bubble height above the viewport top when `offsetTop < 0`. */
  offsetFraction?: number;
}

export type PrependRestoreState = "missing" | "clamped" | "adjusted" | "settled";

export interface AnchorVirtualizerHandle {
  measurementsCache: readonly { start: number; size?: number }[];
  scrollOffset: number | null;
  cancelScroll: () => void;
  getTotalSize: () => number;
  getOffsetForIndex: (
    index: number,
    align?: "auto" | "start" | "center" | "end"
  ) => readonly [number, string] | undefined;
  scrollToIndex: (index: number, options?: { align?: "auto" | "start" | "center" | "end" }) => void;
}

export function estimateDrawerRow(row: AgentMessageDrawerRow | undefined): number {
  if (!row) return ESTIMATE_BUBBLE_PX;
  if (row.kind === "older") return ESTIMATE_OLDER_PX;
  if (row.kind === "moment") return ESTIMATE_MOMENT_PX;
  const base = row.continues ? ESTIMATE_CONTINUED_BUBBLE_PX : ESTIMATE_BUBBLE_PX;
  return row.endsSection ? base + ESTIMATE_SECTION_END_PX : base;
}

export function firstItemKeyOf(rows: readonly AgentMessageDrawerRow[]): string | null {
  for (const row of rows) {
    if (row.kind === "item") return row.key;
  }
  return null;
}

/**
 * Everything above and including the first bubble. A page of plain conversation adds only a moment
 * line here, which moves the bubble although the first item key stays the same.
 */
export function leadingRowsKeyOf(rows: readonly AgentMessageDrawerRow[]): string {
  const keys: string[] = [];
  for (const row of rows) {
    keys.push(row.key);
    if (row.kind === "item") break;
  }
  return keys.join("\n");
}

export function lastItemKeyOf(rows: readonly AgentMessageDrawerRow[]): string | null {
  for (let index = rows.length - 1; index >= 0; index -= 1) {
    const row = rows[index];
    if (row?.kind === "item") return row.key;
  }
  return null;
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

export function distanceFromEnd(viewport: HTMLElement): number {
  return viewport.scrollHeight - viewport.clientHeight - viewport.scrollTop;
}

export function isNearEnd(viewport: HTMLElement): boolean {
  if (viewport.scrollHeight <= viewport.clientHeight) return true;
  return distanceFromEnd(viewport) <= FOLLOW_END_BAND_PX;
}

export function activeStickyInset(viewport: HTMLElement, content: HTMLElement): number {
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

export function findMiddleBubbleKey(viewport: HTMLElement, content: HTMLElement): string | null {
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

export function captureFirstVisibleAnchor(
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
      const offsetTop = rect.top - viewportRect.top;
      const offsetFraction =
        offsetTop < 0 && rect.height > 0
          ? Math.min(1, Math.max(0, -offsetTop / rect.height))
          : undefined;
      return offsetFraction !== undefined
        ? { itemKey, offsetTop, offsetFraction }
        : { itemKey, offsetTop };
    }
  }
  return null;
}

export function findBubbleByKey(content: HTMLElement, itemKey: string): HTMLElement | null {
  for (const bubble of content.querySelectorAll<HTMLElement>(
    '[data-testid="agent-message-bubble"]'
  )) {
    if (bubble.dataset.itemKey === itemKey) return bubble;
  }
  return null;
}

export function restoreMountedPrependAnchor(
  viewport: HTMLElement | null,
  content: HTMLElement | null,
  anchor: PrependAnchor | null,
  runProgrammatic: (action: () => void) => void,
  cancelScroll?: () => void
): PrependRestoreState {
  if (!viewport || !content || !anchor) return "missing";
  const bubble = findBubbleByKey(content, anchor.itemKey);
  if (!bubble) return "missing";
  cancelScroll?.();
  const viewportRect = viewport.getBoundingClientRect();
  const bubbleRect = bubble.getBoundingClientRect();
  const targetOffset =
    anchor.offsetFraction !== undefined && bubbleRect.height > 0
      ? -anchor.offsetFraction * bubbleRect.height
      : anchor.offsetTop;
  const currentOffset = bubbleRect.top - viewportRect.top;
  const delta = currentOffset - targetOffset;
  if (Math.abs(delta) <= 0.5) return "settled";
  const targetTop = Math.max(0, Math.round(viewport.scrollTop + delta));
  runProgrammatic(() => {
    viewport.scrollTop = targetTop;
    viewport.dispatchEvent(new Event("scroll"));
  });
  return viewport.scrollTop < targetTop - 0.5 ? "clamped" : "adjusted";
}

/**
 * Scrolls the virtualizer to `anchorIndex` aligned at `"start"` so the anchor row mounts and
 * measures before applying any saved offset. Returns whether the browser clamped `scrollTop`.
 */
export function scrollAnchorIndexToStart(
  viewport: HTMLElement | null,
  virtualizer: AnchorVirtualizerHandle,
  anchorIndex: number,
  runProgrammatic: (action: () => void) => void
): boolean {
  const anchorStart =
    virtualizer.measurementsCache[anchorIndex]?.start ??
    virtualizer.getOffsetForIndex(anchorIndex, "start")?.[0];
  const targetTop = anchorStart !== undefined ? Math.max(0, Math.round(anchorStart)) : null;
  runProgrammatic(() => {
    virtualizer.scrollToIndex(anchorIndex, { align: "start" });
    if (!viewport) return;
    if (targetTop !== null && Math.abs(viewport.scrollTop - targetTop) > 0.5) {
      viewport.scrollTop = targetTop;
    }
    if (virtualizer.scrollOffset !== viewport.scrollTop) {
      viewport.dispatchEvent(new Event("scroll"));
    }
  });
  return viewport !== null && targetTop !== null && viewport.scrollTop < targetTop - 0.5;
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

export interface FindRangeAlignment {
  /** Scroll offset that brings the match into view, or current `scrollTop` when already visible. */
  top: number;
  /** Whether the match currently sits inside the visible viewport band below any sticky moment. */
  visible: boolean;
  /** Layout geometry tracked across frames so alignment waits until opening/measurement settles. */
  scrollHeight: number;
  viewportTop: number;
  viewportLeft: number;
  viewportHeight: number;
  rangeTop: number;
}

/**
 * Measures the first match of `needles` in `itemKey` against `viewport`.
 * Returns `null` while the bubble is unmounted, the range does not exist yet, the viewport has
 * no height, or the range has an empty rect — none of those "not ready" frames count as stable.
 */
export function findRangeScrollTop(
  viewport: HTMLElement,
  content: HTMLElement,
  itemKey: string,
  needles: readonly string[]
): FindRangeAlignment | null {
  const bubble = findBubbleByKey(content, itemKey);
  if (!bubble) return null;
  const body = bubble.querySelector<HTMLElement>('[data-testid="agent-message-body"]') ?? bubble;
  const range = firstFindRange(body, needles) ?? firstFindRange(bubble, needles);
  if (!range) return null;
  const viewportRect = viewport.getBoundingClientRect();
  if (viewportRect.height <= 0) return null;
  const rangeRect = range.getBoundingClientRect();
  if (rangeRect.height <= 0) return null;
  const visibleTop = viewportRect.top + activeStickyInset(viewport, content);
  const visible = rangeRect.top >= visibleTop && rangeRect.bottom <= viewportRect.bottom;
  const visibleHeight = Math.max(0, viewportRect.bottom - visibleTop);
  const desiredTop = visibleTop + Math.max(0, (visibleHeight - rangeRect.height) / 2);
  const top = visible
    ? viewport.scrollTop
    : Math.max(0, viewport.scrollTop + rangeRect.top - desiredTop);
  return {
    top,
    visible,
    scrollHeight: viewport.scrollHeight,
    viewportTop: viewportRect.top,
    viewportLeft: viewportRect.left,
    viewportHeight: viewportRect.height,
    rangeTop: rangeRect.top,
  };
}

/** Whether layout or sheet geometry moved since the previous Find alignment frame. */
export function findRangeLayoutChanged(
  previous: FindRangeAlignment | null,
  current: FindRangeAlignment
): boolean {
  if (previous === null) return true;
  return (
    Math.abs(current.scrollHeight - previous.scrollHeight) > 0.5 ||
    Math.abs(current.viewportTop - previous.viewportTop) > 0.5 ||
    Math.abs(current.viewportLeft - previous.viewportLeft) > 0.5 ||
    Math.abs(current.viewportHeight - previous.viewportHeight) > 0.5 ||
    Math.abs(current.rangeTop - previous.rangeTop) > 0.5
  );
}

export function reportVisibleBubble(
  viewport: HTMLElement | null,
  content: HTMLElement | null,
  fallbackKey: string,
  lastReportedRef: { current: string | null },
  onView: (itemKey: string) => void
): void {
  if (!viewport || !content) return;
  const visibleKey = findMiddleBubbleKey(viewport, content) ?? fallbackKey;
  if (visibleKey && visibleKey !== lastReportedRef.current) {
    lastReportedRef.current = visibleKey;
    onView(visibleKey);
  }
}

/** Whether `next` still matches the active Find alignment needles (`null` means no active pass). */
export function sameFindNeedles(
  active: readonly string[] | null,
  next: readonly string[] | undefined
): boolean {
  if (active === null) return true;
  if (!next || active.length !== next.length) return false;
  return active.every((value, index) => value === next[index]);
}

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
 * Attaches viewport gesture listeners (`wheel`, `touchstart`, `touchmove`, `pointerdown`,
 * `keydown`) and document-level pointer release listeners (`pointerup`, `pointercancel`) so
 * browser-driven clamp and measurement scrolls never look like reader input.
 */
export function attachDrawerScrollGestures(
  viewport: HTMLElement,
  state: DrawerScrollGestureState,
  onReaderAction?: () => void
): () => void {
  const controller = new AbortController();
  const passiveCapture = { capture: true, passive: true, signal: controller.signal };
  const doc = viewport.ownerDocument;
  const arm = () => {
    state.armedUntil = performance.now() + GESTURE_SCROLL_WINDOW_MS;
  };
  const releasePointer = () => {
    state.pointerHeld = false;
  };
  const onPointerDown = (event: PointerEvent) => {
    onReaderAction?.();
    if (event.target instanceof Element && event.target.closest(NON_SCROLL_POINTER_SELECTOR)) {
      return;
    }
    state.pointerHeld = true;
    if (event.target === viewport) arm();
  };
  const onKeyDown = (event: KeyboardEvent) => {
    onReaderAction?.();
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
  doc.addEventListener("pointerup", releasePointer, passiveCapture);
  doc.addEventListener("pointercancel", releasePointer, passiveCapture);
  viewport.addEventListener("keydown", onKeyDown, { capture: true, signal: controller.signal });
  return () => controller.abort();
}
