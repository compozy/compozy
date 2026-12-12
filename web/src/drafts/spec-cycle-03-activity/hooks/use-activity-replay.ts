import { useReducedMotionConfig } from "motion/react";
import { useEffect, useState } from "react";

const SPEEDS = [1, 2, 4] as const;

export type ReplaySpeed = (typeof SPEEDS)[number];

/** Deterministic replay scrubber state for `spec-cycle-03-activity` (never reads `Date.now()`). */
export function useActivityReplay(initialCursor = 1) {
  const reduced = useReducedMotionConfig() === true;
  const [panelOpen, setPanelOpen] = useState(true);
  const [filesOpen, setFilesOpen] = useState(false);
  const [cursor, setCursor] = useState(initialCursor);
  const [playRequested, setPlayRequested] = useState(false);
  const [speedIndex, setSpeedIndex] = useState(0);

  const speed = SPEEDS[speedIndex]!;
  // Playback stops by itself at the end: the cursor reaching 1 ends `playing` without a setter.
  const playing = playRequested && cursor < 1;

  useEffect(() => {
    if (!playing) return undefined;
    const stepMs = reduced ? 400 : 120;
    const increment = (reduced ? 0.08 : 0.02) * speed;
    const id = window.setInterval(() => {
      setCursor(prev => Math.min(1, prev + increment));
    }, stepMs);
    return () => window.clearInterval(id);
  }, [playing, speed, reduced]);

  const togglePlay = () => {
    const nextPlaying = !playing;
    if (cursor >= 0.99) setCursor(0.05);
    setPlayRequested(nextPlaying);
  };

  const jumpTo = (fraction: number) => {
    setPlayRequested(false);
    setCursor(fraction);
  };

  const cycleSpeed = () => {
    setSpeedIndex(prev => (prev + 1) % SPEEDS.length);
  };

  return {
    panelOpen,
    setPanelOpen,
    filesOpen,
    setFilesOpen,
    cursor,
    setCursor: (next: number) => {
      setPlayRequested(false);
      setCursor(next);
    },
    playing,
    speed,
    togglePlay,
    jumpTo,
    cycleSpeed,
  };
}
