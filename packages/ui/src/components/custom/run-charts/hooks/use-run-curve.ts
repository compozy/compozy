import type { KeyboardEvent, PointerEvent } from "react";

import { hasKeyModifier } from "../../../../lib/key-modifier";
import { clampToRange, type RunChartRange } from "../shared/time-scale";

/** Steps of the arrow keys from one end to the other. */
const KEY_STEPS = 40;

interface UseRunCurveInput {
  range: RunChartRange;
  position: number | null;
  onSeek: (at: number) => void;
  onLive: () => void;
  onPreview?: (at: number | null) => void;
}

/** A press, a drag or an arrow key seeks. Escape goes back to the newest moment. */
export function useRunCurve({ range, position, onSeek, onLive, onPreview }: UseRunCurveInput) {
  const length = range.to - range.from;

  const momentAt = (event: PointerEvent<HTMLElement>) => {
    const box = event.currentTarget.getBoundingClientRect();
    if (box.width <= 0) return range.to;
    const share = (event.clientX - box.left) / box.width;
    return clampToRange(Math.round(range.from + share * length), range);
  };

  const seek = (at: number) => onSeek(clampToRange(Math.round(at), range));

  return {
    onKeyDown: (event: KeyboardEvent<HTMLElement>) => {
      if (hasKeyModifier(event)) return;
      const at = position ?? range.to;
      const step = Math.max(1, length / KEY_STEPS);
      if (event.key === "ArrowLeft" || event.key === "ArrowDown") seek(at - step);
      else if (event.key === "ArrowRight" || event.key === "ArrowUp") seek(at + step);
      else if (event.key === "Home") seek(range.from);
      else if (event.key === "End") seek(range.to);
      else if (event.key === "Escape" && position !== null) onLive();
      else return;
      event.preventDefault();
      // Escape also closes the view around the chart.
      event.stopPropagation();
    },
    onPointerDown: (event: PointerEvent<HTMLElement>) => {
      event.currentTarget.setPointerCapture?.(event.pointerId);
      onSeek(momentAt(event));
    },
    onPointerLeave: () => onPreview?.(null),
    onPointerMove: (event: PointerEvent<HTMLElement>) => {
      if (event.buttons > 0) onSeek(momentAt(event));
      else onPreview?.(momentAt(event));
    },
  };
}
