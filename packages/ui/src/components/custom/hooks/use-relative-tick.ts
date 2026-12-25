import * as React from "react";

interface ClockReading {
  key: string;
  now: number;
}

interface SharedClockBucket {
  listeners: Set<() => void>;
  timer: ReturnType<typeof setInterval> | null;
}

const sharedClocks = new Map<number, SharedClockBucket>();
let visibilityListening = false;

function isDocumentHidden() {
  return typeof document !== "undefined" && document.visibilityState === "hidden";
}

function startBucket(refreshMs: number, bucket: SharedClockBucket) {
  if (bucket.timer !== null || isDocumentHidden()) return;
  bucket.timer = setInterval(() => {
    for (const listener of bucket.listeners) listener();
  }, refreshMs);
}

function stopBucket(bucket: SharedClockBucket) {
  if (bucket.timer === null) return;
  clearInterval(bucket.timer);
  bucket.timer = null;
}

function handleVisibilityChange() {
  if (isDocumentHidden()) {
    for (const bucket of sharedClocks.values()) stopBucket(bucket);
    return;
  }
  for (const [refreshMs, bucket] of sharedClocks) {
    for (const listener of bucket.listeners) listener();
    startBucket(refreshMs, bucket);
  }
}

function subscribeClock(refreshMs: number, listener: () => void) {
  let bucket = sharedClocks.get(refreshMs);
  if (!bucket) {
    bucket = { listeners: new Set(), timer: null };
    sharedClocks.set(refreshMs, bucket);
  }
  bucket.listeners.add(listener);
  startBucket(refreshMs, bucket);
  if (!visibilityListening && typeof document !== "undefined") {
    document.addEventListener("visibilitychange", handleVisibilityChange);
    visibilityListening = true;
  }
  return () => {
    bucket.listeners.delete(listener);
    if (bucket.listeners.size === 0) {
      stopBucket(bucket);
      sharedClocks.delete(refreshMs);
    }
    if (sharedClocks.size === 0 && visibilityListening && typeof document !== "undefined") {
      document.removeEventListener("visibilitychange", handleVisibilityChange);
      visibilityListening = false;
    }
  };
}

/** Often enough for a text that counts minutes. */
const RELATIVE_REFRESH_MS = 30_000;

function readClock(key: string): ClockReading {
  return { key, now: Date.now() };
}

/**
 * Returns the clock reading of the latest tick. Callers pass it to their formatters so the
 * React Compiler sees the changing input; a bare re-render would reuse the memoized output.
 * A new `key` (the formatted timestamp) reads the clock again, so a value that arrives between
 * ticks is not measured against an old reading.
 *
 * A visible time on its own is a `<Time>`. Use this hook for a relative time inside a sentence or
 * an accessible label.
 */
export function useRelativeTick(key: string, refreshMs: number = RELATIVE_REFRESH_MS): number {
  const [reading, setReading] = React.useState(() => readClock(key));
  // Adjusting state during render: React discards this render and re-renders at once.
  if (reading.key !== key) setReading(readClock(key));
  React.useEffect(
    () => subscribeClock(refreshMs, () => setReading(current => readClock(current.key))),
    [refreshMs]
  );
  return reading.now;
}
