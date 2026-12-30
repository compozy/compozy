import { firstFindRange } from "@/components/assistant-ui/session-find-ranges";

const FOLLOW_END_BAND_PX = 40;

export interface PrependAnchor {
  itemKey: string;
  offsetTop: number;
}

export type PrependRestoreState = "missing" | "adjusted" | "settled";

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
      return { itemKey, offsetTop: rect.top - viewportRect.top };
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
  runProgrammatic: (action: () => void) => void
): PrependRestoreState {
  if (!viewport || !content || !anchor) return "missing";
  const bubble = findBubbleByKey(content, anchor.itemKey);
  if (!bubble) return "missing";
  const currentOffset = bubble.getBoundingClientRect().top - viewport.getBoundingClientRect().top;
  const delta = currentOffset - anchor.offsetTop;
  if (Math.abs(delta) <= 0.5) return "settled";
  runProgrammatic(() => {
    viewport.scrollTop = Math.max(0, viewport.scrollTop + delta);
    viewport.dispatchEvent(new Event("scroll"));
  });
  return "adjusted";
}

/**
 * The scroll offset that shows the first match of `needles` in a bubble: the current offset when
 * the match is on screen, or `null` while the bubble is not mounted.
 */
export function findRangeScrollTop(
  viewport: HTMLElement,
  content: HTMLElement,
  itemKey: string,
  needles: readonly string[]
): number | null {
  const bubble = findBubbleByKey(content, itemKey);
  if (!bubble) return null;
  const body = bubble.querySelector<HTMLElement>('[data-testid="agent-message-body"]') ?? bubble;
  const range = firstFindRange(body, needles) ?? firstFindRange(bubble, needles);
  const viewportRect = viewport.getBoundingClientRect();
  if (!range || viewportRect.height <= 0) return viewport.scrollTop;
  const rangeRect = range.getBoundingClientRect();
  if (rangeRect.height <= 0 && rangeRect.top === 0 && rangeRect.bottom === 0) {
    return viewport.scrollTop;
  }
  const visibleTop = viewportRect.top + activeStickyInset(viewport, content);
  if (rangeRect.top >= visibleTop && rangeRect.bottom <= viewportRect.bottom) {
    return viewport.scrollTop;
  }
  const visibleHeight = Math.max(0, viewportRect.bottom - visibleTop);
  const desiredTop = visibleTop + Math.max(0, (visibleHeight - rangeRect.height) / 2);
  return Math.max(0, viewport.scrollTop + rangeRect.top - desiredTop);
}
