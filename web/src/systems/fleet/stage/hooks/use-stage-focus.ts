/** The character with the keyboard focus. Keys and the pill move the focus, and the camera goes along. */
import { useEffect, useRef, useState, type FocusEvent, type RefObject } from "react";

import type { Camera } from "../camera";
import type { SceneSeat } from "../scene";

/** Screen pixels from a side of the view. Nearer to it, a focused character moves the camera. */
const FOCUS_MARGIN = 120;

/** Each step is a new object, so the same session can take the focus again. */
export interface Visit {
  seatId: string;
}

export interface StageFocus {
  focusId: string | null;
  focusOn: (seat: SceneSeat) => void;
  onFocus: (event: FocusEvent<HTMLElement>) => void;
  onBlur: (event: FocusEvent<HTMLElement>) => void;
}

export function useStageFocus(
  stageRef: RefObject<HTMLElement | null>,
  camera: Camera,
  visit: Visit | null
): StageFocus {
  const [focusId, setFocusId] = useState<string | null>(null);
  /** The last step of the focus, and the last one that reached its character. */
  const [step, setStep] = useState<Visit | null>(null);
  const reached = useRef<Visit | null>(null);
  const [seenVisit, setSeenVisit] = useState<Visit | null>(null);
  if (visit !== seenVisit) {
    setSeenVisit(visit);
    if (visit) {
      setFocusId(visit.seatId);
      setStep(visit);
    }
  }

  useEffect(() => {
    if (!step || reached.current === step) return;
    const node = stageRef.current?.querySelector<HTMLElement>(
      `.fv-hit[data-seat=${JSON.stringify(step.seatId)}]`
    );
    node?.focus({ preventScroll: true });
    reached.current = step;
  }, [stageRef, step]);

  return {
    focusId,
    focusOn: seat => {
      setFocusId(seat.id);
      setStep({ seatId: seat.id });
      const at = camera.toScreen(seat.feet, camera.aim());
      const { width, height } = camera.viewport;
      const seen =
        at.x > FOCUS_MARGIN &&
        at.x < width - FOCUS_MARGIN &&
        at.y > FOCUS_MARGIN &&
        at.y < height - FOCUS_MARGIN;
      if (!seen) camera.center(seat.feet);
    },
    onFocus: event => {
      const { target } = event;
      if (!target.matches(".fv-hit")) return;
      // A click gives the focus too, but it does not light a family.
      const byKey = reached.current !== step || target.matches(":focus-visible");
      setFocusId(byKey ? (target.dataset.seat ?? null) : null);
    },
    onBlur: event => {
      const next = event.relatedTarget;
      if (next instanceof Element && next.matches(".fv-hit")) return;
      if (reached.current === step) setFocusId(null);
    },
  };
}
