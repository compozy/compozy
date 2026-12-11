import { useReducedMotionConfig } from "motion/react";
import { useEffect, useEffectEvent, useState } from "react";

export type PanelReplayPreset = "start" | "mid" | "live";

const PRESET_RATIO: Record<PanelReplayPreset, number> = { start: 0, mid: 0.5, live: 1 };

function presetAt(ratio: number): PanelReplayPreset | null {
  for (const preset of ["start", "mid", "live"] as const) {
    if (ratio === PRESET_RATIO[preset]) return preset;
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
 * after the first, from the event or the playback step that moved the cursor.
 */
export function usePanelReplay(
  onChange?: (ratio: number, historicalJump: boolean) => void,
  initialRatio = 1
) {
  const reducedMotion = useReducedMotionConfig();
  const [ratio, setRatio] = useState(() => clampRatio(initialRatio));
  const [playing, setPlaying] = useState(false);
  const [speed, setSpeed] = useState<1 | 2>(1);

  // A historical window can open at its end before the program has a replay cutoff.
  // An explicit jump establishes the cutoff even when the cursor is already there.
  const moveTo = (next: number, historicalJump = false) => {
    const clamped = clampRatio(next);
    if (clamped === ratio && !historicalJump) return;
    setRatio(clamped);
    onChange?.(clamped, historicalJump);
  };

  const step = useEffectEvent((delta: number) => {
    const next = clampRatio(ratio + delta);
    moveTo(next);
    if (next >= 1) setPlaying(false);
  });
  useEffect(() => {
    if (!playing) return;
    const stepMs = reducedMotion ? 450 : 120;
    const delta = (reducedMotion ? 0.06 : 0.015) * speed;
    const timer = window.setInterval(() => step(delta), stepMs);
    return () => window.clearInterval(timer);
  }, [playing, speed, reducedMotion]);

  const selectPreset = (preset: PanelReplayPreset) => {
    setPlaying(false);
    moveTo(PRESET_RATIO[preset]);
  };

  const togglePlay = () => {
    if (!playing && ratio >= 1) moveTo(0);
    setPlaying(prev => !prev);
  };

  const scrubTo = (next: number) => {
    setPlaying(false);
    moveTo(next);
  };

  const jumpToHistory = (next: number) => {
    setPlaying(false);
    moveTo(next, true);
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
    jumpToHistory,
    toggleSpeed,
  };
}
