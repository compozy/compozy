/**
 * One tab stop for a region with items of several kinds. `useRovingRows` covers a flat list; a path
 * also has groups that open, rows inside them and a detail that closes.
 *
 * Items carry `data-nav`. A child of a group carries `data-nav-group` with the id of its trigger.
 */
import { useEffect, useRef, type KeyboardEvent, type RefObject } from "react";

import { hasKeyModifier } from "@compozy/ui";

/** A row that opens nothing is disabled and cannot take the focus. */
const ITEM = "[data-nav]:not(:disabled)";
/** The attempt that another view selected. */
const SELECTED = '[data-attempt][aria-expanded="true"], [data-attempt][aria-pressed="true"]';

const itemsOf = (region: HTMLElement) => [...region.querySelectorAll<HTMLElement>(ITEM)];

function makeStop(items: readonly HTMLElement[], stop: HTMLElement) {
  for (const item of items) item.tabIndex = item === stop ? 0 : -1;
}

/** Right opens a closed group. Left closes an open one, or goes from a child to its group. */
function moveSideways(region: HTMLElement, item: HTMLElement, open: boolean): HTMLElement | null {
  const expanded = item.getAttribute("aria-expanded");
  if (expanded === (open ? "false" : "true")) {
    item.click();
    return item;
  }
  if (open || !item.dataset.navGroup) return null;
  return region.querySelector<HTMLElement>(`[data-nav="${CSS.escape(item.dataset.navGroup)}"]`);
}

export interface RovingRegion<T extends HTMLElement> {
  ref: RefObject<T | null>;
  onKeyDown: (event: KeyboardEvent<T>) => void;
}

export function useRovingRegion<T extends HTMLElement>(
  onEscape?: () => void,
  /** Left on a child whose group is outside the region. */
  onLeave?: (groupId: string) => void
): RovingRegion<T> {
  const ref = useRef<T>(null);
  /** The reader moved with the arrows, so the stop is theirs and no longer the selection. */
  const moved = useRef(false);

  // Items come and go with groups and pages, so the stop is checked after every render.
  useEffect(() => {
    if (!ref.current) return;
    const items = itemsOf(ref.current);
    const stop =
      items.find(item => item === document.activeElement) ??
      (moved.current ? undefined : items.find(item => item.matches(SELECTED))) ??
      items.find(item => item.tabIndex === 0 && item.hasAttribute("tabindex")) ??
      items[0];
    if (stop) makeStop(items, stop);
  });

  const onKeyDown = (event: KeyboardEvent<T>) => {
    const region = ref.current;
    if (!region || !(event.target instanceof HTMLElement) || hasKeyModifier(event)) return;
    const items = itemsOf(region);
    if (event.key === "Escape" && onEscape) {
      const owner = event.target.closest<HTMLElement>("[data-nav-owner]")?.dataset.navOwner;
      const item = owner
        ? items.find(candidate => candidate.dataset.nav === owner)
        : event.target.closest<HTMLElement>(ITEM);
      onEscape();
      if (item) {
        event.preventDefault();
        item.focus();
      }
      return;
    }
    const current = event.target.closest<HTMLElement>(ITEM);
    if (!current) return;
    const index = items.indexOf(current);
    const moves: Record<string, () => HTMLElement | null | undefined> = {
      ArrowDown: () => items[index + 1],
      ArrowUp: () => items[index - 1],
      Home: () => items[0],
      End: () => items.at(-1),
      ArrowRight: () => moveSideways(region, current, true),
      ArrowLeft: () => moveSideways(region, current, false),
    };
    const move = moves[event.key];
    if (!move) return;
    event.preventDefault();
    const next = move();
    if (!next) {
      const { navGroup } = current.dataset;
      if (event.key === "ArrowLeft" && navGroup) onLeave?.(navGroup);
      return;
    }
    moved.current = true;
    makeStop(items, next);
    next.focus();
  };

  return { ref, onKeyDown };
}
