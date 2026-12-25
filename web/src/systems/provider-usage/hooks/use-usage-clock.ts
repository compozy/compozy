"use client";

import { useSyncExternalStore } from "react";

export const PROVIDER_USAGE_CLOCK_INTERVAL_MS = 30_000;

// One ticker for every countdown on screen. It only re-renders text derived
// from absolute reset times; it never triggers a fetch. Pauses while the tab is hidden.
const listeners = new Set<() => void>();
let now = Date.now();
let timer: ReturnType<typeof setInterval> | null = null;

function isHidden(): boolean {
  return typeof document !== "undefined" && document.visibilityState === "hidden";
}

function tick() {
  now = Date.now();
  for (const listener of listeners) listener();
}

function startTimer() {
  if (timer !== null || listeners.size === 0 || isHidden()) return;
  timer = setInterval(tick, PROVIDER_USAGE_CLOCK_INTERVAL_MS);
}

function stopTimer() {
  if (timer === null) return;
  clearInterval(timer);
  timer = null;
}

function handleVisibilityChange() {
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
    now = Date.now();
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

function getSnapshot(): number {
  return now;
}

/** Client time for usage countdowns, advanced every 30 s while visible and subscribed. */
export function useUsageClock(): number {
  return useSyncExternalStore(subscribe, getSnapshot, getSnapshot);
}
