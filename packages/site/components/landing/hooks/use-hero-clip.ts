"use client";

import { useEffect, useState } from "react";

import { useReducedMotionSafe } from "@/components/site/hooks/use-reduced-motion-safe";

/** How long each frame of the hero clip stays. */
export const STEP_MS = 5600;
/** The camera rests on a new frame before it moves. */
const SETTLE_MS = 500;

/**
 * Which of the `length` frames the hero window shows. The clip repeats without end, so the reader
 * can pause it. With reduced motion it stands still on the last frame.
 */
export function useHeroClip(length: number) {
  const reduced = useReducedMotionSafe();
  const [frame, setFrame] = useState(0);
  const [settled, setSettled] = useState(false);
  const [paused, setPaused] = useState(false);
  useEffect(() => {
    if (reduced || paused) return;
    const timer = window.setInterval(() => {
      setSettled(false);
      setFrame(current => (current + 1) % length);
    }, STEP_MS);
    return () => window.clearInterval(timer);
  }, [reduced, paused, length]);
  useEffect(() => {
    if (reduced) return;
    const settle = window.setTimeout(() => setSettled(true), SETTLE_MS);
    return () => window.clearTimeout(settle);
  }, [frame, reduced]);
  return {
    frame: reduced ? length - 1 : frame,
    settled: settled || reduced,
    reduced,
    paused,
    togglePaused: () => setPaused(current => !current),
  };
}
