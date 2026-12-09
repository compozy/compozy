/**
 * Single clock authority for Activity lanes and mention graph replay.
 * Ported from AffectUI `handoff-relay-clean.tsx` playback model: zero `Date.now()` reads,
 * operator-driven Play/Pause/Restart/Speed/Scrub, and discrete stepping under reduced motion.
 */
import { useEffect, useRef, useState } from "react";

import type { ReplaySpeed } from "../activity-model";

export interface UseActivityClockOptions {
  fromMs: number;
  toMs: number;
  initialPlayheadMs?: number;
  initialPlaying?: boolean;
  initialSpeed?: ReplaySpeed;
  reducedMotion?: boolean;
}

export interface ActivityClockState {
  playheadMs: number;
  playheadIso: string;
  elapsedMs: number;
  totalMs: number;
  playing: boolean;
  speed: ReplaySpeed;
  isAtStart: boolean;
  isAtLive: boolean;
  togglePlay: () => void;
  restart: () => void;
  jumpToLive: () => void;
  scrubToElapsed: (nextElapsedMs: number) => void;
  seekToMs: (nextMs: number) => void;
  cycleSpeed: () => void;
}

/** Real-time multiplier: 1x replays 1 swarm minute per second (48m run in 48s; 2x/4x faster). */
const BASE_REPLAY_MULTIPLIER = 60;
const REDUCED_STEP_INTERVAL_MS = 650;
const SPEED_CYCLE: readonly ReplaySpeed[] = [1, 2, 4];

function clampPlayhead(value: number, fromMs: number, toMs: number): number {
  return Math.min(toMs, Math.max(fromMs, value));
}

export function useActivityClock({
  fromMs,
  toMs,
  initialPlayheadMs,
  initialPlaying = false,
  initialSpeed = 1,
  reducedMotion = false,
}: UseActivityClockOptions): ActivityClockState {
  const totalMs = Math.max(1_000, toMs - fromMs);
  const [playheadMs, setPlayheadMs] = useState(() =>
    clampPlayhead(initialPlayheadMs ?? toMs, fromMs, toMs)
  );
  const [playing, setPlaying] = useState(initialPlaying);
  const [speed, setSpeed] = useState<ReplaySpeed>(initialSpeed);
  const playheadRef = useRef(playheadMs);

  useEffect(() => {
    playheadRef.current = playheadMs;
  }, [playheadMs]);

  useEffect(() => {
    if (!playing) return undefined;

    if (reducedMotion) {
      const stepDelta = Math.max(60_000, Math.round(totalMs / 16)) * speed;
      let cursor = playheadRef.current;
      const timerId = window.setInterval(() => {
        cursor = Math.min(toMs, cursor + stepDelta);
        setPlayheadMs(cursor);
        if (cursor >= toMs) {
          window.clearInterval(timerId);
          setPlaying(false);
        }
      }, REDUCED_STEP_INTERVAL_MS);
      return () => window.clearInterval(timerId);
    }

    let rafId = 0;
    let lastFrame = performance.now();
    let cursor = playheadRef.current;

    const frame = (frameNow: number) => {
      const dt = Math.min(100, Math.max(0, frameNow - lastFrame));
      lastFrame = frameNow;
      cursor = Math.min(toMs, cursor + dt * BASE_REPLAY_MULTIPLIER * speed);
      setPlayheadMs(cursor);
      if (cursor >= toMs) {
        setPlaying(false);
        return;
      }
      rafId = requestAnimationFrame(frame);
    };

    rafId = requestAnimationFrame(frame);
    return () => cancelAnimationFrame(rafId);
  }, [playing, reducedMotion, speed, toMs, totalMs]);

  const elapsedMs = Math.max(0, Math.min(totalMs, playheadMs - fromMs));
  const isAtStart = playheadMs <= fromMs + 1;
  const isAtLive = playheadMs >= toMs - 1;

  const togglePlay = () => {
    if (isAtLive) {
      setPlayheadMs(fromMs);
      setPlaying(true);
      return;
    }
    setPlaying(prev => !prev);
  };

  const restart = () => {
    setPlayheadMs(fromMs);
    setPlaying(true);
  };

  const jumpToLive = () => {
    setPlaying(false);
    setPlayheadMs(toMs);
  };

  const scrubToElapsed = (nextElapsedMs: number) => {
    setPlaying(false);
    setPlayheadMs(clampPlayhead(fromMs + nextElapsedMs, fromMs, toMs));
  };

  const seekToMs = (nextMs: number) => {
    setPlaying(false);
    setPlayheadMs(clampPlayhead(nextMs, fromMs, toMs));
  };

  const cycleSpeed = () => {
    setSpeed(prev => {
      const idx = SPEED_CYCLE.indexOf(prev);
      return SPEED_CYCLE[(idx + 1) % SPEED_CYCLE.length] ?? 1;
    });
  };

  return {
    playheadMs,
    playheadIso: new Date(Math.round(playheadMs)).toISOString(),
    elapsedMs,
    totalMs,
    playing,
    speed,
    isAtStart,
    isAtLive,
    togglePlay,
    restart,
    jumpToLive,
    scrubToElapsed,
    seekToMs,
    cycleSpeed,
  };
}
