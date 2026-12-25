import { useSyncExternalStore } from "react";

const MINUTE_MS = 60_000;
const listeners = new Set<() => void>();
let current = new Date();
let timer: ReturnType<typeof setInterval> | null = null;

function isHidden(): boolean {
  return typeof document !== "undefined" && document.visibilityState === "hidden";
}

function tick(): void {
  current = new Date();
  for (const listener of listeners) listener();
}

function startTimer(): void {
  if (timer !== null || listeners.size === 0 || isHidden()) return;
  timer = setInterval(tick, MINUTE_MS);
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
  tick();
  startTimer();
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  if (listeners.size === 1) {
    current = new Date();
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

function subscribePinned(): () => void {
  return () => undefined;
}

function getSnapshot(): Date {
  return current;
}

/** The real time of day, refreshed each minute while visible; `initial` pins it for stories and tests. */
export function useMinuteClock(initial?: Date): Date {
  const live = useSyncExternalStore(
    initial ? subscribePinned : subscribe,
    getSnapshot,
    getSnapshot
  );
  return initial ?? live;
}
