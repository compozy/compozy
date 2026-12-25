import { useSyncExternalStore } from "react";

const TICK_MS = 1_000;
const listeners = new Set<() => void>();
let timer: ReturnType<typeof setInterval> | null = null;
let nowMs = Date.now();

function isHidden(): boolean {
  return typeof document !== "undefined" && document.visibilityState === "hidden";
}

function publishTick(): void {
  nowMs = Date.now();
  for (const listener of listeners) listener();
}

function startTimer(): void {
  if (timer !== null || listeners.size === 0 || isHidden()) return;
  timer = setInterval(publishTick, TICK_MS);
}

function stopTimer(): void {
  if (timer === null) return;
  clearInterval(timer);
  timer = null;
}

function handleVisibilityChange(): void {
  if (isHidden()) {
    stopTimer();
    return;
  }
  if (listeners.size === 0) return;
  publishTick();
  startTimer();
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  if (listeners.size === 1) {
    nowMs = Date.now();
    if (typeof document !== "undefined") {
      document.addEventListener("visibilitychange", handleVisibilityChange);
    }
    startTimer();
  }
  return () => {
    listeners.delete(listener);
    if (listeners.size === 0) {
      stopTimer();
      if (typeof document !== "undefined") {
        document.removeEventListener("visibilitychange", handleVisibilityChange);
      }
    }
  };
}

/**
 * The same 1 Hz clock for non-React consumers (labels that write their own
 * text): the listener reads the shared instant, so every live label on the
 * page ticks in phase with `useSecondClock`.
 */
export function subscribeSecondClock(listener: (nowMs: number) => void): () => void {
  return subscribe(() => listener(nowMs));
}

function subscribePaused(): () => void {
  return () => undefined;
}

function snapshot(): number {
  return nowMs;
}

/** One process-wide 1 Hz browser clock, active only while a visible consumer subscribes. */
export function useSecondClock(enabled = true): number {
  return useSyncExternalStore(enabled ? subscribe : subscribePaused, snapshot, snapshot);
}
