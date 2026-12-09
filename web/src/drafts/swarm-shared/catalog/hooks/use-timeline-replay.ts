/**
 * Operator-controlled replay clock for `TimelineBlock`.
 * Never runs a wall-clock `Date.now()` loop; starts paused at the requested sub-position
 * (`start`, `mid`, or `live`) and advances only when the operator presses Play.
 */
import { useReducedMotionConfig } from "motion/react";
import { useEffect, useState } from "react";

export type TimelinePositionPreset = "start" | "mid" | "live";

const PRESET_RATIO: Record<TimelinePositionPreset, number> = {
  start: 0.16,
  mid: 0.58,
  live: 1,
};

export function useTimelineReplay(initialPosition: TimelinePositionPreset = "live") {
  const reducedMotion = useReducedMotionConfig();
  const [ratio, setRatio] = useState<number>(PRESET_RATIO[initialPosition]);
  const [playing, setPlaying] = useState(false);
  const [speed, setSpeed] = useState<1 | 2>(1);
  // Replay stops at the live edge: the clock is playing only while it has room to advance.
  const isPlaying = playing && ratio < 1;

  useEffect(() => {
    if (!isPlaying) return;
    const stepMs = reducedMotion ? 450 : 120;
    const delta = (reducedMotion ? 0.06 : 0.015) * speed;
    const timer = window.setInterval(() => {
      setRatio(prev => Math.min(1, prev + delta));
    }, stepMs);
    return () => window.clearInterval(timer);
  }, [isPlaying, speed, reducedMotion]);

  const activePreset: TimelinePositionPreset | null =
    ratio <= 0.2 ? "start" : ratio >= 0.98 ? "live" : Math.abs(ratio - 0.58) < 0.08 ? "mid" : null;

  const selectPreset = (preset: TimelinePositionPreset) => {
    setPlaying(false);
    setRatio(PRESET_RATIO[preset]);
  };

  const togglePlay = () => {
    if (ratio >= 0.99) setRatio(0.05);
    setPlaying(!isPlaying);
  };

  const scrubTo = (nextRatio: number) => {
    setPlaying(false);
    setRatio(Math.max(0, Math.min(1, nextRatio)));
  };

  const toggleSpeed = () => setSpeed(prev => (prev === 1 ? 2 : 1));

  return {
    ratio,
    playing: isPlaying,
    speed,
    activePreset,
    selectPreset,
    togglePlay,
    scrubTo,
    toggleSpeed,
  };
}
