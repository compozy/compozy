import { useState, type KeyboardEvent, type PointerEvent } from "react";

import { hasKeyModifier } from "../../../../lib/key-modifier";
import { indexAtRatio } from "../trend-chart-model";

interface HoverPoint {
  /** Index under the pointer or keyboard cursor; `null` when nothing is inspected. */
  active: number | null;
  /** Last inspected index, kept so the tooltip keeps its content while it fades out. */
  shown: number;
}

/** Pointer and keyboard inspection of one data index for line, area, bar, and sparkline charts. */
export function useChartHover(count: number, bars: boolean, empty: boolean) {
  const [point, setPoint] = useState<HoverPoint>({ active: null, shown: 0 });

  const inspect = (index: number | null) => {
    setPoint(prev => ({ active: index, shown: index ?? prev.shown }));
  };

  const onPointer = (event: PointerEvent<HTMLDivElement>) => {
    const box = event.currentTarget.getBoundingClientRect();
    inspect(indexAtRatio((event.clientX - box.left) / (box.width || 1), count, bars));
  };

  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (count === 0 || empty || hasKeyModifier(event)) return;
    const from = point.active ?? (event.key === "ArrowLeft" ? count : -1);
    if (event.key === "ArrowRight") inspect(Math.min(count - 1, from + 1));
    else if (event.key === "ArrowLeft") inspect(Math.max(0, from - 1));
    else if (event.key === "Home") inspect(0);
    else if (event.key === "End") inspect(count - 1);
    else if (event.key === "Escape") inspect(null);
    else return;
    event.preventDefault();
  };

  const active = empty ? null : point.active;
  return {
    active,
    cur: Math.min(point.shown, Math.max(0, count - 1)),
    onKeyDown,
    onPointer,
    onPointerLeave: (event: PointerEvent<HTMLDivElement>) => {
      if (event.pointerType === "mouse") inspect(null);
    },
    clear: () => inspect(null),
  };
}
