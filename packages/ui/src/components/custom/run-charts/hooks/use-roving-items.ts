import { useState, type FocusEvent, type KeyboardEvent } from "react";

import { hasKeyModifier } from "../../../../lib/key-modifier";

const STEP: Partial<Record<string, number>> = {
  ArrowRight: 1,
  ArrowDown: 1,
  ArrowLeft: -1,
  ArrowUp: -1,
};

/**
 * One tab stop for a row of items. The arrow keys, Home and End move between them. Each item has
 * `data-rove` with its index, and the container gets `rovingProps`.
 */
export function useRovingItems(count: number) {
  const [current, setCurrent] = useState(0);
  const stop = Math.min(current, Math.max(0, count - 1));

  return {
    tabIndexFor: (index: number): 0 | -1 => (index === stop ? 0 : -1),
    rovingProps: {
      onFocus: (event: FocusEvent<HTMLElement>) => {
        const index = event.target.closest("[data-rove]")?.getAttribute("data-rove");
        if (index) setCurrent(Number(index));
      },
      onKeyDown: (event: KeyboardEvent<HTMLElement>) => {
        if (hasKeyModifier(event)) return;
        const step = STEP[event.key];
        const wanted =
          event.key === "Home"
            ? 0
            : event.key === "End"
              ? count - 1
              : step === undefined
                ? null
                : stop + step;
        if (wanted === null || count === 0) return;
        event.preventDefault();
        const next = Math.min(count - 1, Math.max(0, wanted));
        event.currentTarget.querySelector<HTMLElement>(`[data-rove="${next}"]`)?.focus();
      },
    },
  };
}
