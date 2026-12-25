/** Keeps the scroll of one case in its window, for the way back from a session (US-009 AC-3). */
import { useState, type UIEvent } from "react";

import { caseMemory, placeKey, placeOf } from "../lib/view-memory";
import { useCaseMemory } from "./use-case-memory";

// Both are outside the hook, so the callback ref stays the same and scrolls only on mount.
function restoreScroll(node: HTMLElement | null) {
  const place = node?.dataset.place;
  if (node && place) node.scrollTop = placeOf(place).scroll ?? 0;
}

function keepScroll({ currentTarget }: UIEvent<HTMLElement>) {
  const { place } = currentTarget.dataset;
  if (place) caseMemory.trigger.scrollKept({ place, scroll: currentTarget.scrollTop });
}

export function useCasePlace(caseId: string, selectedId: string | null) {
  const { window } = useCaseMemory();
  const place = placeKey(window, caseId);
  // The reader is back where they were: the selection must not pull the scroll to itself.
  const [restored] = useState(() => {
    const kept = placeOf(place);
    return kept.scroll !== undefined && kept.selected === selectedId;
  });
  return {
    restored,
    scroller: { "data-place": place, onScroll: keepScroll, ref: restoreScroll },
  };
}
