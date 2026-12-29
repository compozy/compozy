/** The character with the keyboard focus. Keys and the pill move the focus, and the camera goes along. */
import { useEffect, useRef, useState, type FocusEvent, type RefObject } from "react";

import type { Camera } from "../camera";
import { hitSelector, seatIdOf } from "../focus-target";
import type { SceneSeat } from "../scene";

/** Screen pixels from a side of the view. Nearer to it, a focused character moves the camera. */
const FOCUS_MARGIN = 120;

/** Each step is a new object, so the same session can take the focus again. */
export interface Visit {
  seatId: string;
}

export interface StageFocus {
  /** The seat that the keyboard or the pill went to. Its family is lit and its card opens. */
  focusId: string | null;
  /** The seat with the focus of the page, in its button or its card. A click gives it too. */
  heldId: string | null;
  /** The last seat with the focus. Tab comes back to it. */
  lastId: string | null;
  /** The seat whose opened card the owner closed. It opens again after the focus went away. */
  closedId: string | null;
  focusOn: (seat: SceneSeat) => void;
  /** Moves the focus without the camera, for a seat that appears with this change. */
  focusSeat: (seatId: string) => void;
  closeCard: () => void;
  /** Gives the focus back to the map. */
  leave: () => void;
  onFocus: (event: FocusEvent<HTMLElement>) => void;
  onBlur: (event: FocusEvent<HTMLElement>) => void;
}

export function useStageFocus(
  stageRef: RefObject<HTMLElement | null>,
  camera: Camera,
  visit: Visit | null
): StageFocus {
  const [focusId, setFocusId] = useState<string | null>(null);
  const [heldId, setHeldId] = useState<string | null>(null);
  const [lastId, setLastId] = useState<string | null>(null);
  const [closedId, setClosedId] = useState<string | null>(null);
  /** The last step of the focus, and the last one that reached its character. */
  const [step, setStep] = useState<Visit | null>(null);
  const reached = useRef<Visit | null>(null);
  const [seenVisit, setSeenVisit] = useState<Visit | null>(null);
  if (visit !== seenVisit) {
    setSeenVisit(visit);
    if (visit) {
      setFocusId(visit.seatId);
      setClosedId(null);
      setStep(visit);
    }
  }

  useEffect(() => {
    if (!step || reached.current === step) return;
    const node = stageRef.current?.querySelector<HTMLElement>(hitSelector(step.seatId));
    node?.focus({ preventScroll: true });
    reached.current = step;
  }, [stageRef, step]);

  const focusSeat = (seatId: string) => {
    setFocusId(seatId);
    setStep({ seatId });
  };

  return {
    focusId,
    heldId,
    lastId,
    closedId,
    focusSeat,
    focusOn: seat => {
      focusSeat(seat.id);
      const at = camera.toScreen(seat.feet, camera.aim());
      const { width, height } = camera.viewport;
      const seen =
        at.x > FOCUS_MARGIN &&
        at.x < width - FOCUS_MARGIN &&
        at.y > FOCUS_MARGIN &&
        at.y < height - FOCUS_MARGIN;
      if (!seen) camera.center(seat.feet);
    },
    closeCard: () => setClosedId(focusId),
    leave: () => stageRef.current?.focus({ preventScroll: true }),
    onFocus: event => {
      const { target } = event;
      const seatId = seatIdOf(target);
      if (!seatId) return;
      setHeldId(seatId);
      setLastId(seatId);
      if (seatId !== closedId) setClosedId(null);
      // A click gives the focus too, but it does not light a family.
      const byKey = reached.current !== step || target.matches(":focus-visible");
      if (byKey) setFocusId(seatId);
      else if (target.matches(".fv-hit")) setFocusId(null);
    },
    onBlur: event => {
      // The window lost the focus, not the character.
      if (document.activeElement === event.target) return;
      const next = event.relatedTarget;
      if (next instanceof Element && seatIdOf(next)) return;
      setHeldId(null);
      setClosedId(null);
      if (reached.current === step) setFocusId(null);
    },
  };
}
