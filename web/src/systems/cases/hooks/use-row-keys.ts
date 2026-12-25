/** Arrow keys over a windowed list: a row that is not mounted scrolls into view first. */
import { useRef, useState, type KeyboardEvent } from "react";

import { hasKeyModifier, type VirtualListController } from "@compozy/ui";

import type { CaseSummary } from "../types";

const SCROLL_FRAMES = 120;

/** Rows inside the viewport. The list also mounts rows above and below it, which nobody sees. */
function inSight(list: VirtualListController<CaseSummary>): number[] {
  const top = list.virtualizer.scrollOffset ?? 0;
  const height = list.virtualizer.scrollRect?.height ?? 0;
  return list.virtualItems.flatMap(item =>
    height === 0 || (item.start >= top && item.end <= top + height) ? [item.index] : []
  );
}

export function useRowKeys(list: VirtualListController<CaseSummary>, rows: readonly CaseSummary[]) {
  const region = useRef<HTMLDivElement>(null);
  /** The frame that looks for a row still to come. `null`: no key waits for one. */
  const pending = useRef<number | null>(null);
  const [active, setActive] = useState(0);
  const current = Math.min(active, Math.max(0, rows.length - 1));
  // Without its row in sight, the tab stop goes to the first row that shows.
  const visible = inSight(list);
  const stop = visible.includes(current) ? current : (visible[0] ?? current);

  // The list scrolls smoothly, so a far row takes a while to mount. Only the last key counts.
  const focus = (position: number, tries = SCROLL_FRAMES) => {
    if (pending.current !== null) cancelAnimationFrame(pending.current);
    pending.current = null;
    const row = region.current?.querySelector<HTMLElement>(`[data-row="${position}"]`);
    if (row) {
      row.focus();
      return;
    }
    if (tries > 0) pending.current = requestAnimationFrame(() => focus(position, tries - 1));
  };
  const onKeyDown = (event: KeyboardEvent<HTMLElement>) => {
    if (hasKeyModifier(event)) return;
    const moves: Record<string, number> = {
      ArrowDown: current + 1,
      ArrowUp: current - 1,
      Home: 0,
      End: rows.length - 1,
    };
    const next = moves[event.key];
    const target = event.target instanceof HTMLElement ? event.target.dataset.row : undefined;
    if (next === undefined || target === undefined) return;
    event.preventDefault();
    const position = Math.max(0, Math.min(rows.length - 1, next));
    const row = rows[position];
    if (!row) return;
    setActive(position);
    const mounted = region.current?.querySelector(`[data-row="${position}"]`);
    // A key that still waits also still scrolls, and would carry a mounted row out of the list.
    if (!mounted || pending.current !== null) list.scrollToKey(row.id, "center");
    focus(position);
  };
  return { region, stop, onKeyDown, onFocusRow: setActive };
}
