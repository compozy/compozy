import { act, renderHook } from "@testing-library/react";
import { useEffect } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { useDisplayScale } from "../use-display-scale";

function setup() {
  vi.useFakeTimers();
  vi.stubGlobal("devicePixelRatio", 1);
  let media = new EventTarget();
  vi.stubGlobal(
    "matchMedia",
    vi.fn(() => {
      media = new EventTarget();
      return media;
    })
  );
  const disconnect = vi.fn();
  let observed: ResizeObserverCallback = () => {};
  vi.stubGlobal(
    "ResizeObserver",
    class {
      constructor(callback: ResizeObserverCallback) {
        observed = callback;
      }
      observe() {}
      disconnect = disconnect;
    }
  );
  const el = document.createElement("div");
  vi.spyOn(el, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 320.5, 200));
  const report = vi.fn();
  const measure = vi.fn();
  const hook = renderHook(() => {
    const display = useDisplayScale(el, measure);
    useEffect(() => {
      if (display) report(display);
    }, [display]);
    return display;
  });
  const move = (scale: number) => {
    vi.stubGlobal("devicePixelRatio", scale);
    media.dispatchEvent(new Event("change"));
  };
  /** Chromium gives CSS pixels here when a tool emulates the density. */
  const observeEmulated = () => {
    const contentRect = new DOMRect(0, 0, 320.5, 200);
    const size = [{ inlineSize: 320, blockSize: 200 }];
    const entry = { target: el, contentRect, devicePixelContentBoxSize: size };
    observed([entry as unknown as ResizeObserverEntry], {} as ResizeObserver);
  };
  return { ...hook, move, observeEmulated, report, measure, disconnect };
}

describe("useDisplayScale", () => {
  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    vi.useRealTimers();
  });
  it("reports density changes at a fixed CSS size and arms the next resolution query", () => {
    const { move, result, report } = setup();
    expect(result.current?.deviceWidth).toBe(321);
    move(2);
    act(() => {
      vi.advanceTimersByTime(150);
    });
    expect(result.current).toEqual({
      cssWidth: 320.5,
      cssHeight: 200,
      deviceWidth: 641,
      deviceHeight: 400,
      dpr: 2,
    });
    expect(window.matchMedia).toHaveBeenLastCalledWith("(resolution: 2dppx)");
    move(1);
    act(() => {
      vi.advanceTimersByTime(150);
    });
    expect(report.mock.calls.map(([display]) => display.dpr)).toEqual([1, 2, 1]);
  });
  it("keeps the density of the display when the observer reports CSS pixels", () => {
    const { move, observeEmulated, result } = setup();
    move(2);
    observeEmulated();
    act(() => {
      vi.advanceTimersByTime(150);
    });
    expect(result.current).toMatchObject({ deviceWidth: 641, deviceHeight: 400, dpr: 2 });
  });
  it("coalesces a burst and ignores a reverted change or an unmounted box", () => {
    const { move, report, measure, unmount, disconnect } = setup();
    for (let i = 1; i <= 10; i++) {
      move(1 + i / 10);
      act(() => {
        vi.advanceTimersByTime(10);
      });
    }
    expect(report).toHaveBeenCalledTimes(1);
    // The last picture follows the pane without the wait.
    expect(measure).toHaveBeenCalledTimes(11);
    expect(measure).toHaveBeenLastCalledWith(expect.objectContaining({ dpr: 2 }));
    act(() => {
      vi.advanceTimersByTime(140);
    });
    expect(report).toHaveBeenCalledTimes(2);
    move(1);
    move(2);
    act(() => {
      vi.advanceTimersByTime(150);
    });
    expect(report).toHaveBeenCalledTimes(2);
    move(1);
    unmount();
    act(() => {
      vi.advanceTimersByTime(150);
    });
    expect(report).toHaveBeenCalledTimes(2);
    expect(disconnect).toHaveBeenCalled();
  });
});
