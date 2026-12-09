import { useReducedMotionConfig } from "motion/react";
import { useEffect, useEffectEvent, useRef, useState } from "react";

export type PanelReplayPreset = "start" | "mid" | "live";

const PRESET_RATIO: Record<PanelReplayPreset, number> = { start: 0, mid: 0.5, live: 1 };
const PRESET_TOLERANCE = 0.02;

function presetAt(ratio: number): PanelReplayPreset | null {
  for (const preset of ["start", "mid", "live"] as const) {
    if (Math.abs(ratio - PRESET_RATIO[preset]) <= PRESET_TOLERANCE) return preset;
  }
  return null;
}

function clampRatio(value: number): number {
  return Math.max(0, Math.min(1, value));
}

/**
 * The operator-driven replay cursor of a timeline (US-023 AC-2). It starts live and never moves
 * by itself: it advances only after Play, and Pause, a scrub or a preset stops it. With reduced
 * motion it moves in larger steps, without animation (EC-3). `onChange` hears every new position
 * after the first.
 */
export function usePanelReplay(onChange?: (ratio: number) => void, initialRatio = 1) {
  const reducedMotion = useReducedMotionConfig();
  const [ratio, setRatio] = useState(() => clampRatio(initialRatio));
  const [playing, setPlaying] = useState(false);
  const [speed, setSpeed] = useState<1 | 2>(1);
  const reported = useRef(clampRatio(initialRatio));

  useEffect(() => {
    if (!playing) return;
    const stepMs = reducedMotion ? 450 : 120;
    const delta = (reducedMotion ? 0.06 : 0.015) * speed;
    const timer = window.setInterval(() => {
      setRatio(prev => {
        const next = clampRatio(prev + delta);
        if (next >= 1) setPlaying(false);
        return next;
      });
    }, stepMs);
    return () => window.clearInterval(timer);
  }, [playing, speed, reducedMotion]);

  // The program renders the state at the cursor: tell it each new position once.
  const report = useEffectEvent((next: number) => {
    if (next === reported.current) return;
    reported.current = next;
    onChange?.(next);
  });
  useEffect(() => {
    report(ratio);
  }, [ratio]);

  const selectPreset = (preset: PanelReplayPreset) => {
    setPlaying(false);
    setRatio(PRESET_RATIO[preset]);
  };

  const togglePlay = () => {
    if (!playing && ratio >= 1) setRatio(0);
    setPlaying(prev => !prev);
  };

  const scrubTo = (next: number) => {
    setPlaying(false);
    setRatio(clampRatio(next));
  };

  const toggleSpeed = () => setSpeed(prev => (prev === 1 ? 2 : 1));

  return {
    ratio,
    playing,
    speed,
    activePreset: presetAt(ratio),
    selectPreset,
    togglePlay,
    scrubTo,
    toggleSpeed,
  };
}
