// Suite: recorded time of a dictation
// Invariant: recorded time follows the monotonic clock, so a system clock change neither erases a
// recording nor stretches it; paused time never counts.
// Boundary IN: useDictationClock.
// Boundary OUT: the recorder and the dictation phases.
import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { useDictationClock } from "../use-dictation-clock";

describe("useDictationClock", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it("Should keep the recorded time when the system clock moves back", () => {
    const { result } = renderHook(() => useDictationClock());

    act(() => result.current.setSegment(true));
    void act(() => vi.advanceTimersByTime(10_000));
    vi.setSystemTime(Date.now() - 60_000);
    act(() => result.current.setSegment(false));

    expect(result.current.recordedMs).toBe(10_000);
    expect(result.current.elapsedNow()).toBe(10_000);
  });

  it("Should leave paused time out", () => {
    const { result } = renderHook(() => useDictationClock());

    act(() => result.current.setSegment(true));
    void act(() => vi.advanceTimersByTime(4_000));
    act(() => result.current.setSegment(false));
    void act(() => vi.advanceTimersByTime(30_000));

    expect(result.current.elapsedNow()).toBe(4_000);
  });
});
