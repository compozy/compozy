import { useCallback, useEffect, useState } from "react";
import { AppState } from "react-native";
import {
  useFrameCallback,
  useReducedMotion,
  useSharedValue,
  type FrameInfo,
  type SharedValue,
} from "react-native-reanimated";

import { STILL_MS } from "./scene-math";

/** False while the app is in the background. */
function useAppVisible(): boolean {
  const [visible, setVisible] = useState(AppState.currentState !== "background");
  useEffect(() => {
    const subscription = AppState.addEventListener("change", state =>
      setVisible(state !== "background")
    );
    return () => subscription.remove();
  }, []);
  return visible;
}

/**
 * The time of the scene in ms, on the UI thread. With an entrance it starts at zero. Without one,
 * it starts where the scene is complete. A fixed `time` and Reduce Motion give one still frame. The
 * time stands still while the clock does not run, so the scene continues with no jump.
 */
export function useSceneClock({
  time,
  entrance = false,
  running,
}: {
  time?: number;
  entrance?: boolean;
  running: boolean;
}): SharedValue<number> {
  const reduceMotion = useReducedMotion();
  const visible = useAppVisible();
  const still = time ?? (reduceMotion ? STILL_MS : null);
  const ms = useSharedValue(still ?? (entrance ? 0 : STILL_MS));

  const step = useCallback(
    (frame: FrameInfo) => {
      "worklet";
      // The first frame after a pause has no previous frame.
      ms.set(ms.get() + (frame.timeSincePreviousFrame ?? 0));
    },
    [ms]
  );
  const frames = useFrameCallback(step, false);
  const active = running && visible && still === null;

  useEffect(() => {
    if (still !== null) ms.set(still);
  }, [ms, still]);

  useEffect(() => {
    if (!active) return;
    frames.setActive(true);
    return () => frames.setActive(false);
  }, [active, frames]);

  return ms;
}
