import { useEffect, useState } from "react";

import { STUDIO } from "../computers";
import { SCENES, type Overlay, type Place } from "../move-scenes";

const STEP_MS = 1100;

export function useMove(state: string) {
  const scene = SCENES[state] ?? SCENES.plan!;
  const [place, setPlace] = useState<Place>(scene.place);
  const [overlay, setOverlay] = useState<Overlay>(scene.overlay ?? null);
  const [step, setStep] = useState(scene.step ?? 0);
  const [target, setTarget] = useState(STUDIO);
  /** Only a move that starts in the prototype runs to its end. The states stay still. */
  const [live, setLive] = useState(false);
  const [asking, setAsking] = useState(false);

  useEffect(() => {
    if (!live) return;
    const timer = window.setTimeout(() => {
      if (step < 3) {
        setStep(current => current + 1);
        return;
      }
      setLive(false);
      setPlace("moved");
      setOverlay(null);
    }, STEP_MS);
    return () => window.clearTimeout(timer);
  }, [live, step]);

  useEffect(() => {
    if (!asking) return;
    const timer = window.setTimeout(() => {
      setAsking(false);
      setPlace("moved");
    }, STEP_MS);
    return () => window.clearTimeout(timer);
  }, [asking]);

  const start = () => {
    setStep(0);
    setLive(true);
    setPlace("moving");
    setOverlay("progress");
  };
  const stop = () => {
    setLive(false);
    setPlace("here");
    setOverlay(null);
  };
  return {
    place,
    overlay,
    step,
    target,
    asking,
    setOverlay,
    setTarget,
    setPlace,
    setAsking,
    start,
    stop,
  };
}

export type Move = ReturnType<typeof useMove>;
