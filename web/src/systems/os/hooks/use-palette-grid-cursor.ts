import { useId, useState } from "react";

/**
 * The selected tile of a grid. A new text selects the first tile, as a list view does, and an
 * answer with fewer tiles keeps one of them selected.
 */
export function usePaletteGridCursor(query: string, count: number) {
  const gridId = useId();
  const [cursor, setCursor] = useState({ index: 0, query: "" });
  const index = cursor.query === query ? cursor.index : 0;
  return {
    /** The prefix of the cell ids: the grid names its selected cell with one. */
    gridId,
    selected: Math.min(index, Math.max(count - 1, 0)),
    setSelected: (next: number) => setCursor({ index: next, query }),
  };
}
