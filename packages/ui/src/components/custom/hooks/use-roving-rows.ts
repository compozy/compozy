import { useRef, useState, type KeyboardEvent } from "react";

import { hasKeyModifier } from "../../../lib/key-modifier";

export interface UseRovingRowsOptions {
  /** Number of focusable rows in visual order. */
  count: number;
  /** Called on Escape. Return `true` when the key was handled (for example a row collapsed). */
  onEscape?: () => boolean;
}

export interface RovingRows<T extends HTMLElement> {
  /** `0` for the one row that sits in the tab order, `-1` for the others. */
  tabIndexFor: (index: number) => 0 | -1;
  /** Ref callback that records the DOM node of row `index`. */
  registerRow: (index: number) => (element: T | null) => void;
  /** Makes row `index` the tab stop without moving focus (for example after a click). */
  setActiveIndex: (index: number) => void;
  /** Arrow Up/Down, Home and End move focus between rows. Escape calls `onEscape`. */
  handleKeyDown: (event: KeyboardEvent<T>, index: number) => void;
}

function clampIndex(index: number, count: number): number {
  return Math.max(0, Math.min(count - 1, index));
}

/**
 * Roving tab stop for a vertical list of row buttons: one row is in the tab order, the arrow keys,
 * Home and End move focus between rows, and Escape is handed to the owner.
 */
export function useRovingRows<T extends HTMLElement = HTMLButtonElement>({
  count,
  onEscape,
}: UseRovingRowsOptions): RovingRows<T> {
  const [activeIndex, setActiveIndex] = useState(0);
  const rowRefs = useRef<(T | null)[]>([]);
  const tabStop = count > 0 ? clampIndex(activeIndex, count) : -1;

  const handleKeyDown = (event: KeyboardEvent<T>, index: number) => {
    if (hasKeyModifier(event)) return;
    if (event.key === "Escape") {
      if (onEscape?.()) event.preventDefault();
      return;
    }
    const moves: Record<string, number> = {
      ArrowDown: index + 1,
      ArrowUp: index - 1,
      Home: 0,
      End: count - 1,
    };
    const next = moves[event.key];
    if (next === undefined || count === 0) return;
    event.preventDefault();
    const clamped = clampIndex(next, count);
    setActiveIndex(clamped);
    rowRefs.current[clamped]?.focus();
  };

  return {
    tabIndexFor: index => (index === tabStop ? 0 : -1),
    registerRow: index => element => {
      rowRefs.current[index] = element;
    },
    setActiveIndex,
    handleKeyDown,
  };
}
