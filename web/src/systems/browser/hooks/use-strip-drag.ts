import {
  useEffect,
  useEffectEvent,
  useRef,
  useState,
  type DragEvent,
  type PointerEvent,
} from "react";
import type { BrowserPageTab } from "../lib/browser-tab-groups";

/** A press becomes a drag after this distance, so a click with a small movement still selects. */
const DRAG_DISTANCE = 5;

interface Press {
  id: string;
  x: number;
}

interface Drag {
  id: string;
  /** The tabs that can change places with this one, in the order that shows. */
  ids: string[];
  /** The tab was dropped. The order stays until the move settles. */
  dropped?: boolean;
}

/** A tab moves among the tabs of its own group that have the same pin state. */
function peers(tabs: readonly BrowserPageTab[], id: string) {
  const moved = tabs.find(tab => tab.id === id);
  return tabs.flatMap(tab =>
    tab.group.key === moved?.group.key && tab.pinned === moved.pinned ? [tab.id] : []
  );
}

/** Puts `id` after each peer whose middle is before `x`. */
function reorder(root: HTMLElement, ids: readonly string[], id: string, x: number) {
  const others = ids.filter(other => other !== id);
  const known = new Set(others);
  let before = 0;
  for (const box of root.querySelectorAll<HTMLElement>("[data-tab-id]")) {
    if (!known.has(box.dataset.tabId ?? "")) continue;
    const { left, width } = box.getBoundingClientRect();
    if (left + width / 2 < x) before += 1;
  }
  return [...others.slice(0, before), id, ...others.slice(before)];
}

export interface StripDragOptions {
  /** The tabs in strip order. */
  tabs: readonly BrowserPageTab[];
  /** Absent when tabs cannot move. A rejected move returns the tab to its place. */
  onMove?: (id: string, afterId: string) => Promise<unknown> | void;
}

/** Drag of a tab inside its group. The strip shows the new order before the drop. */
export function useStripDrag({ tabs, onMove }: StripDragOptions) {
  const press = useRef<Press | null>(null);
  const [drag, setDrag] = useState<Drag | null>(null);
  const active = drag !== null && !drag.dropped && tabs.some(tab => tab.id === drag.id);

  const cancel = () => {
    press.current = null;
    setDrag(null);
  };
  const cancelOnEscape = useEffectEvent((event: KeyboardEvent) => {
    if (event.key !== "Escape") return;
    event.preventDefault();
    event.stopPropagation();
    cancel();
  });
  useEffect(() => {
    if (!active) return;
    const listener = (event: KeyboardEvent) => cancelOnEscape(event);
    window.addEventListener("keydown", listener, true);
    return () => window.removeEventListener("keydown", listener, true);
  }, [active]);

  /** The tabs in the order that shows during a drag. */
  function arrange<Tab extends BrowserPageTab>(list: Tab[]): Tab[] {
    if (!drag || !list.some(tab => tab.id === drag.id)) return list;
    const run = new Set(drag.ids);
    const moved = drag.ids.flatMap(id => list.find(tab => tab.id === id) ?? []).values();
    return list.map(tab => (run.has(tab.id) ? (moved.next().value ?? tab) : tab));
  }

  async function drop({ id, ids }: Drag) {
    const open = new Set(tabs.map(tab => tab.id));
    const order = ids.filter(other => open.has(other));
    const from = peers(tabs, id);
    if (!open.has(id) || order.every((other, index) => other === from[index])) return cancel();
    const held: Drag = { id, ids, dropped: true };
    setDrag(held);
    try {
      await onMove?.(id, order[order.indexOf(id) - 1] ?? "");
    } catch {
      // The owner of the data reports the failure. The tab returns to its place.
    }
    setDrag(current => (current === held ? null : current));
  }

  const dragProps = onMove && {
    onPointerDown: (event: PointerEvent<HTMLElement>) => {
      const box = event.target instanceof Element && event.target.closest("[data-tab-id]");
      if (!(box instanceof HTMLElement) || !event.currentTarget.contains(box)) return;
      // The window head would move the window with the same press.
      event.stopPropagation();
      if (event.button !== 0 || event.ctrlKey || event.pointerType === "touch") return;
      press.current = { id: box.dataset.tabId ?? "", x: event.clientX };
    },
    onPointerMove: (event: PointerEvent<HTMLElement>) => {
      const from = press.current;
      if (!from) return;
      if (event.buttons === 0) return cancel();
      const root = event.currentTarget;
      if (!active) {
        if (Math.abs(event.clientX - from.x) < DRAG_DISTANCE) return;
        const ids = peers(tabs, from.id);
        if (ids.length < 2) return;
        // The strip gets the rest of the pointer events, also the click after the drop.
        root.setPointerCapture?.(event.pointerId);
        setDrag({ id: from.id, ids: reorder(root, ids, from.id, event.clientX) });
        return;
      }
      const ids = reorder(root, drag.ids, drag.id, event.clientX);
      if (ids.some((id, index) => id !== drag.ids[index])) setDrag({ id: drag.id, ids });
    },
    onPointerUp: () => {
      press.current = null;
      if (drag && !drag.dropped) void drop(drag);
    },
    onPointerCancel: cancel,
    onDragStart: (event: DragEvent) => event.preventDefault(),
  };

  return { arrange, draggingId: active ? drag.id : undefined, dragProps };
}
