/**
 * The seat and the place under the pointer, after a short rest, so a fast move does not flash the
 * map.
 */
import { useEffect, useState, type RefObject } from "react";

const REST_MS = 110;

export interface Hovered {
  seatId: string | null;
  computerId: string | null;
}

const NOTHING: Hovered = { seatId: null, computerId: null };

export function useHovered(stageRef: RefObject<HTMLElement | null>): Hovered {
  const [hovered, setHovered] = useState(NOTHING);
  useEffect(() => {
    const stage = stageRef.current;
    if (!stage) return;
    let timer = 0;
    let waiting = NOTHING;
    let shown = NOTHING;
    const plan = (next: Hovered) => {
      if (next.seatId === waiting.seatId && next.computerId === waiting.computerId) return;
      waiting = next;
      window.clearTimeout(timer);
      timer = window.setTimeout(() => {
        // A drag began during the rest. The map moves now, so nothing lights up.
        if (stage.hasAttribute("data-fv-dragging")) {
          waiting = shown;
          return;
        }
        shown = next;
        setHovered(next);
      }, REST_MS);
    };
    const read = (target: Element) =>
      plan({
        seatId: target.closest<HTMLElement>("[data-seat]")?.dataset.seat ?? null,
        computerId: target.closest<HTMLElement>("[data-computer]")?.dataset.computer ?? null,
      });
    const onOver = (event: PointerEvent) => {
      if (event.pointerType === "touch" || stage.hasAttribute("data-fv-dragging")) return;
      read(event.target as Element);
    };
    // The name button of a place lights its lines for the keyboard too.
    const onFocus = (event: FocusEvent) => {
      const target = event.target as Element;
      if (target.matches(".fv-place-label button:focus-visible")) read(target);
    };
    const onLeave = () => plan(NOTHING);
    stage.addEventListener("pointerover", onOver);
    stage.addEventListener("focusin", onFocus);
    stage.addEventListener("pointerleave", onLeave);
    return () => {
      window.clearTimeout(timer);
      stage.removeEventListener("pointerover", onOver);
      stage.removeEventListener("focusin", onFocus);
      stage.removeEventListener("pointerleave", onLeave);
    };
  }, [stageRef]);
  return hovered;
}
