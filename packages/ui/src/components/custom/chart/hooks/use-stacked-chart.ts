import { useState, type KeyboardEvent, type PointerEvent } from "react";

import { hasKeyModifier } from "../../../../lib/key-modifier";
import { indexAtRatio } from "../trend-chart-model";

interface StackedHover {
  active: number | null;
  shown: number;
}

/**
 * Hover, keyboard inspection, and legend toggles for the stacked chart. A legend toggle never
 * hides the last visible series.
 */
export function useStackedChart(count: number, seriesCount: number) {
  const [hidden, setHidden] = useState<ReadonlySet<number>>(() => new Set());
  const [hover, setHover] = useState<StackedHover>({ active: null, shown: 0 });

  const inspect = (index: number | null) => {
    setHover(prev => ({ active: index, shown: index ?? prev.shown }));
  };

  const toggle = (index: number) => {
    setHidden(prev => {
      const next = new Set(prev);
      if (next.has(index)) next.delete(index);
      else if (next.size < seriesCount - 1) next.add(index);
      return next;
    });
  };

  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (count === 0 || hasKeyModifier(event)) return;
    const from = hover.active ?? (event.key === "ArrowLeft" ? count : -1);
    if (event.key === "ArrowRight") inspect(Math.min(count - 1, from + 1));
    else if (event.key === "ArrowLeft") inspect(Math.max(0, from - 1));
    else if (event.key === "Home") inspect(0);
    else if (event.key === "End") inspect(count - 1);
    else if (event.key === "Escape") inspect(null);
    else return;
    event.preventDefault();
  };

  return {
    hidden,
    active: hover.active,
    cur: Math.min(hover.shown, Math.max(0, count - 1)),
    toggle,
    showAll: () => setHidden(new Set()),
    onKeyDown,
    onPointer: (event: PointerEvent<HTMLDivElement>) => {
      const box = event.currentTarget.getBoundingClientRect();
      inspect(indexAtRatio((event.clientX - box.left) / (box.width || 1), count, true));
    },
    clear: () => inspect(null),
  };
}
