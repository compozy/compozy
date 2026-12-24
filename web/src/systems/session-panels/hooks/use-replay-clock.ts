import { useReducedMotionConfig } from "motion/react";
import { useEffect, useEffectEvent, type RefObject } from "react";

import { useElementShown } from "./use-element-shown";

/** A whole run plays in this time at normal speed. */
const PLAY_MS = 48_000;
/** Shortest time between two moves of the clock. The playhead needs no more. */
const FRAME_MS = 33;
/** With reduced motion, the clock moves in clear steps and not as an animation. */
const STEP_MS = 1_000;

export interface UseReplayClockOptions {
  playing: boolean;
  speed: number;
  /** Length of the played time, in milliseconds of the run. */
  length: number;
  /** The clock runs only while this element is on the screen. */
  ref: RefObject<HTMLElement | null>;
  /** Moves the clock by this many milliseconds of the run. */
  onTick: (by: number) => void;
}

/** Moves a replay clock. It uses no frame while the element is hidden or the replay stands still. */
export function useReplayClock({ playing, speed, length, ref, onTick }: UseReplayClockOptions) {
  const still = useReducedMotionConfig() === true;
  const shown = useElementShown(ref);
  const running = playing && shown;
  const move = useEffectEvent((elapsed: number) => onTick((elapsed / PLAY_MS) * length * speed));

  useEffect(() => {
    if (!running) return undefined;
    if (still) {
      const timer = window.setInterval(() => move(STEP_MS), STEP_MS);
      return () => window.clearInterval(timer);
    }
    let last = performance.now();
    let frame = requestAnimationFrame(function step(now) {
      const elapsed = now - last;
      if (elapsed >= FRAME_MS) {
        last = now;
        move(elapsed);
      }
      frame = requestAnimationFrame(step);
    });
    return () => cancelAnimationFrame(frame);
  }, [running, still]);
}
