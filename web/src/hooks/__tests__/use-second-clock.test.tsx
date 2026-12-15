// Suite: process-wide second clock visibility gating
// Invariant: the shared 1 Hz clock stops ticking while the document is hidden and publishes
// a fresh instant immediately when the document returns to visible.
// Owning layer: `use-second-clock`.
import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { subscribeSecondClock, useSecondClock } from "../use-second-clock";

describe("useSecondClock", () => {
  const originalVisibility = Object.getOwnPropertyDescriptor(document, "visibilityState");
  let visibility: DocumentVisibilityState = "visible";

  beforeEach(() => {
    vi.useFakeTimers();
    visibility = "visible";
    Object.defineProperty(document, "visibilityState", {
      configurable: true,
      get: () => visibility,
    });
  });

  afterEach(() => {
    vi.useRealTimers();
    if (originalVisibility) Object.defineProperty(document, "visibilityState", originalVisibility);
    else Reflect.deleteProperty(document, "visibilityState");
  });

  it("Should pause ticks when hidden and publish immediately when visible again", () => {
    const ticks: number[] = [];
    const unsubscribe = subscribeSecondClock(now => ticks.push(now));
    const { result, unmount } = renderHook(() => useSecondClock(true));
    try {
      const initial = result.current;
      act(() => {
        vi.advanceTimersByTime(2_000);
      });
      expect(ticks).toHaveLength(2);
      expect(result.current).toBeGreaterThan(initial);

      visibility = "hidden";
      document.dispatchEvent(new Event("visibilitychange"));
      act(() => {
        vi.advanceTimersByTime(10_000);
      });
      expect(ticks).toHaveLength(2);

      visibility = "visible";
      act(() => {
        document.dispatchEvent(new Event("visibilitychange"));
      });
      expect(ticks).toHaveLength(3);
      act(() => {
        vi.advanceTimersByTime(1_000);
      });
      expect(ticks).toHaveLength(4);
    } finally {
      unsubscribe();
      unmount();
    }
  });
});
