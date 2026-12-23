/** Arrow keys over a windowed list: a row that is not mounted scrolls into view first. */
import { useRef, useState, type KeyboardEvent } from "react";

import type { VirtualListController } from "@compozy/ui";

import type { ListItem } from "./query";

const SCROLL_FRAMES = 120;

export function useRowKeys(list: VirtualListController<ListItem>, rows: readonly ListItem[]) {
  const region = useRef<HTMLDivElement>(null);
  const [active, setActive] = useState(0);
  const cases = rows.filter(row => row.kind === "case");
  const stop = Math.min(active, Math.max(0, cases.length - 1));

  // The list scrolls smoothly, so a far row takes a while to mount.
  const focus = (position: number, tries = SCROLL_FRAMES) => {
    const row = region.current?.querySelector<HTMLElement>(`[data-row="${position}"]`);
    if (row) {
      row.focus();
      return;
    }
    if (tries > 0) requestAnimationFrame(() => focus(position, tries - 1));
  };
  const onKeyDown = (event: KeyboardEvent<HTMLElement>) => {
    const moves: Record<string, number> = {
      ArrowDown: stop + 1,
      ArrowUp: stop - 1,
      Home: 0,
      End: cases.length - 1,
    };
    const next = moves[event.key];
    const target = event.target instanceof HTMLElement ? event.target.dataset.row : undefined;
    if (next === undefined || target === undefined) return;
    event.preventDefault();
    const position = Math.max(0, Math.min(cases.length - 1, next));
    const row = cases[position];
    if (!row) return;
    setActive(position);
    const mounted = region.current?.querySelector(`[data-row="${position}"]`);
    if (!mounted) list.scrollToKey(row.id, "center");
    focus(position);
  };
  return { region, stop, onKeyDown, onFocusRow: setActive };
}
