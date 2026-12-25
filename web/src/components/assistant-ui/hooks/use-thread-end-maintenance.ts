import { type RefObject, useEffect } from "react";

import { isRenderedElement } from "@/lib/scroll-owner";

import { FOLLOW_REARM_BAND_PX, shouldMaintainEnd } from "../timeline-scroll-anchoring";
import type { ThreadScrollStore } from "./thread-scroll-context";
import { distanceFromEnd, pinToEnd } from "./use-thread-scroll-gestures";

/**
 * End-maintenance (ADR-007): streaming growth (content) and composer growth (viewport shrink) keep
 * the pin while following, and only then; a disclosure holds it for two frames so opening a fold
 * never yanks. Growth below a reader in control sends no scroll event, so the distance it leaves
 * to the end is reported from here: the pill appears as soon as there is something to return to.
 */
export function useThreadEndMaintenance(
  viewportRef: RefObject<HTMLDivElement | null>,
  contentRef: RefObject<HTMLDivElement | null>,
  store: ThreadScrollStore
): void {
  useEffect(() => {
    const viewport = viewportRef.current;
    const content = contentRef.current;
    if (!viewport || !content) return undefined;
    const maintain = () => {
      if (!isRenderedElement(viewport)) return;
      if (shouldMaintainEnd(store.getSnapshot().context.ownership)) {
        pinToEnd(viewport, store);
        return;
      }
      store.trigger.endDistanceObserved({
        awayFromEnd: distanceFromEnd(viewport) > FOLLOW_REARM_BAND_PX,
      });
    };
    const observer = new ResizeObserver(maintain);
    observer.observe(content);
    observer.observe(viewport);
    return () => observer.disconnect();
  }, [contentRef, store, viewportRef]);
}
