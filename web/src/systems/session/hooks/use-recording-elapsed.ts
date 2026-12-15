import { useEffect, useState } from "react";

/**
 * Recorded milliseconds: what earlier segments added up to plus the running segment, refreshed
 * twice a second while one runs. A paused recording keeps its time without ticking.
 */
export function useRecordingElapsed(recordedMs: number, segmentStartedAt: number | null): number {
  const [now, setNow] = useState(() => performance.now());
  useEffect(() => {
    if (segmentStartedAt === null) return;
    const timer = window.setInterval(() => setNow(performance.now()), 500);
    return () => window.clearInterval(timer);
  }, [segmentStartedAt]);
  if (segmentStartedAt === null) return recordedMs;
  // Before the first tick `now` can predate the segment; the clock holds until then.
  return recordedMs + Math.max(0, now - segmentStartedAt);
}
