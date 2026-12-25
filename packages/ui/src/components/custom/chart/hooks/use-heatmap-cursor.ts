import { useState, type KeyboardEvent, type PointerEvent } from "react";

import { hasKeyModifier } from "../../../../lib/key-modifier";

export interface HeatmapCell {
  row: number;
  column: number;
}

const MOVES: Record<string, [number, number]> = {
  ArrowLeft: [0, -1],
  ArrowRight: [0, 1],
  ArrowUp: [-1, 0],
  ArrowDown: [1, 0],
};

function clampIndex(value: number, count: number): number {
  return Math.max(0, Math.min(count - 1, value));
}

/** Pointer and four-way keyboard inspection of one heatmap cell. */
export function useHeatmapCursor(rows: number, columns: number) {
  const [active, setActive] = useState<HeatmapCell | null>(null);

  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (rows === 0 || columns === 0 || hasKeyModifier(event)) return;
    const delta = MOVES[event.key];
    if (delta) {
      event.preventDefault();
      const [dr, dc] = active ? delta : [0, 0];
      const at = active ?? { row: 0, column: columns - 1 };
      setActive({
        row: clampIndex(at.row + dr, rows),
        column: clampIndex(at.column + dc, columns),
      });
    } else if (event.key === "Escape") {
      setActive(null);
    }
  };

  const onPointer = (event: PointerEvent<HTMLDivElement>) => {
    if (rows === 0 || columns === 0) return;
    const box = event.currentTarget.getBoundingClientRect();
    const column = Math.floor(((event.clientX - box.left) / (box.width || 1)) * columns);
    const row = Math.floor(((event.clientY - box.top) / (box.height || 1)) * rows);
    setActive({ row: clampIndex(row, rows), column: clampIndex(column, columns) });
  };

  return {
    active: active && active.row < rows && active.column < columns ? active : null,
    onKeyDown,
    onPointer,
    clear: () => setActive(null),
  };
}
