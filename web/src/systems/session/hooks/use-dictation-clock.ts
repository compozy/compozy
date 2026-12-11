import { useCallback, useRef, useState } from "react";

/**
 * Recorded time of a dictation, on the monotonic clock. Pauses and transcription do not count, and
 * the values live in refs too because recorder callbacks read them outside React renders.
 */
export function useDictationClock() {
  const [recordedMs, setRecordedMs] = useState(0);
  const [segmentStartedAt, setSegmentStartedAt] = useState<number | null>(null);
  const recordedMsRef = useRef(0);
  const segmentStartedAtRef = useRef<number | null>(null);

  /** Starts or ends a timed segment. */
  const setSegment = useCallback((running: boolean) => {
    const startedAt = segmentStartedAtRef.current;
    if (startedAt !== null) recordedMsRef.current += performance.now() - startedAt;
    segmentStartedAtRef.current = running ? performance.now() : null;
    setRecordedMs(recordedMsRef.current);
    setSegmentStartedAt(segmentStartedAtRef.current);
  }, []);

  const resetClock = useCallback(() => {
    recordedMsRef.current = 0;
    segmentStartedAtRef.current = null;
    setRecordedMs(0);
    setSegmentStartedAt(null);
  }, []);

  const elapsedNow = useCallback(() => {
    const startedAt = segmentStartedAtRef.current;
    return recordedMsRef.current + (startedAt === null ? 0 : performance.now() - startedAt);
  }, []);

  return { recordedMs, segmentStartedAt, recordedMsRef, setSegment, resetClock, elapsedNow };
}
