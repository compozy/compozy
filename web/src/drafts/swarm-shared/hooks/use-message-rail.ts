/**
 * Position rail geometry and keyboard roving hook ported from Worqio
 * `ui/message-trail.tsx` and `ui/message-trail-model.ts`.
 */
import { useEffect, useState, type KeyboardEvent, type RefObject } from "react";

export const TRAIL_MIN_ENTRIES = 2;
export const TRAIL_TICK_HEIGHT_PX = 2;
export const TRAIL_HIT_HEIGHT_PX = 8;
const TRAIL_MAX_GAP_PX = 9;
const TRAIL_MIN_GAP_PX = 3;
const TRAIL_COMPRESS_FROM = 12;
const TRAIL_MAX_HEIGHT_SHARE = 0.85;
export const TRAIL_TICK_WIDTH_PX = 6;
export const TRAIL_TICK_WIDTH_HOVER_PX = 16;
export const TRAIL_TICK_WIDTH_ANCHOR_PX = 12;

export interface TrailLayout {
  readonly offsets: readonly number[];
  readonly compressed: boolean;
  readonly pitch: number;
  readonly height: number;
}

export function computeTrailLayout(count: number, paneHeight: number | null): TrailLayout {
  if (count <= 0) return { offsets: [], compressed: false, pitch: 0, height: 0 };
  const progress =
    count <= TRAIL_COMPRESS_FROM
      ? 0
      : Math.min(1, (count - TRAIL_COMPRESS_FROM) / (TRAIL_COMPRESS_FROM * 3));
  const gap = Math.round(TRAIL_MAX_GAP_PX - (TRAIL_MAX_GAP_PX - TRAIL_MIN_GAP_PX) * progress);
  const naturalPitch = TRAIL_HIT_HEIGHT_PX + gap;
  const naturalHeight = naturalPitch * count - gap;
  const limit =
    paneHeight === null || !Number.isFinite(paneHeight) || paneHeight <= 0
      ? Number.POSITIVE_INFINITY
      : Math.max(TRAIL_HIT_HEIGHT_PX, Math.floor(paneHeight * TRAIL_MAX_HEIGHT_SHARE));

  if (naturalHeight <= limit || count === 1) {
    return {
      offsets: Array.from({ length: count }, (_, idx) => idx * naturalPitch),
      compressed: false,
      pitch: naturalPitch,
      height: naturalHeight,
    };
  }
  const pitch = (limit - TRAIL_HIT_HEIGHT_PX) / (count - 1);
  return {
    offsets: Array.from({ length: count }, (_, idx) => Math.round(idx * pitch)),
    compressed: true,
    pitch,
    height: limit,
  };
}

export function computeTrailTickWidth(
  offset: number,
  hoveredOffset: number | null,
  pitch: number
): number {
  if (hoveredOffset === null) return TRAIL_TICK_WIDTH_PX;
  const sigma = Math.min(22, Math.max(8, pitch * 1.5));
  const dist = Math.abs(offset - hoveredOffset);
  const weight = Math.exp(-(dist * dist) / (2 * sigma * sigma));
  return Math.round(
    TRAIL_TICK_WIDTH_PX + (TRAIL_TICK_WIDTH_HOVER_PX - TRAIL_TICK_WIDTH_PX) * weight
  );
}

export function useMessageRail(
  rootRef: RefObject<HTMLElement | null>,
  entryCount: number,
  onJumpAt: (index: number) => void
) {
  const [paneHeight, setPaneHeight] = useState<number | null>(null);
  const [hoveredIndex, setHoveredIndex] = useState<number | null>(null);
  const [focusedIndex, setFocusedIndex] = useState<number | null>(null);

  useEffect(() => {
    const el = rootRef.current;
    if (!el || typeof ResizeObserver === "undefined") return undefined;
    const observer = new ResizeObserver(([entry]) => {
      const next = entry ? Math.round(entry.contentRect.height) : 0;
      setPaneHeight(next > 0 ? next : null);
    });
    observer.observe(el);
    return () => observer.disconnect();
  }, [rootRef]);

  const layout = computeTrailLayout(entryCount, paneHeight);

  const focusTick = (index: number) => {
    setFocusedIndex(index);
    rootRef.current?.querySelector<HTMLElement>(`[data-trail-index="${index}"]`)?.focus();
  };

  const handleTickKeyDown = (event: KeyboardEvent<HTMLButtonElement>, index: number) => {
    if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
    if (event.key === "Escape") {
      event.currentTarget.blur();
      setFocusedIndex(null);
      return;
    }
    if (event.key === "Enter" || event.key === " ") {
      event.preventDefault();
      onJumpAt(index);
      return;
    }
    const next =
      event.key === "ArrowDown" || event.key === "ArrowRight"
        ? Math.min(entryCount - 1, index + 1)
        : event.key === "ArrowUp" || event.key === "ArrowLeft"
          ? Math.max(0, index - 1)
          : event.key === "Home"
            ? 0
            : event.key === "End"
              ? entryCount - 1
              : null;
    if (next === null) return;
    event.preventDefault();
    focusTick(next);
  };

  return {
    layout,
    hoveredIndex,
    focusedIndex,
    setHoveredIndex,
    setFocusedIndex,
    handleTickKeyDown,
  };
}
