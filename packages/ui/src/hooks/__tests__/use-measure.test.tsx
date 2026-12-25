import { fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { useMeasure } from "../use-measure";

function MeasureHarness() {
  const [renderCount, setRenderCount] = useState(0);
  const [measureRef] = useMeasure<HTMLDivElement>();
  return (
    <div>
      <div ref={measureRef}>Measured</div>
      <button type="button" onClick={() => setRenderCount(count => count + 1)}>
        Rerender {renderCount}
      </button>
    </div>
  );
}

function BoundsHarness() {
  const [measureRef, { width, height }] = useMeasure<HTMLDivElement>();
  return (
    <div
      ref={measureRef}
      style={{ paddingTop: 4, paddingRight: 12, paddingBottom: 4, paddingLeft: 8 }}
    >
      {width} by {height}
    </div>
  );
}

describe("useMeasure", () => {
  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it("Should keep one ResizeObserver attached across consumer rerenders", () => {
    const disconnect = vi.fn();
    const observe = vi.fn();
    const ResizeObserverMock = vi.fn(function ResizeObserverMock() {
      return { disconnect, observe, unobserve: vi.fn() };
    });
    vi.stubGlobal("ResizeObserver", ResizeObserverMock);

    render(<MeasureHarness />);
    expect(ResizeObserverMock).toHaveBeenCalledTimes(1);
    expect(observe).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByRole("button", { name: "Rerender 0" }));

    expect(screen.getByRole("button", { name: "Rerender 1" })).toBeInTheDocument();
    expect(ResizeObserverMock).toHaveBeenCalledTimes(1);
    expect(disconnect).not.toHaveBeenCalled();
  });

  it("Should give the content size before the observer reports", () => {
    vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(320);
    vi.spyOn(Element.prototype, "clientHeight", "get").mockReturnValue(48);

    // The ResizeObserver of the test setup never reports.
    render(<BoundsHarness />);

    expect(screen.getByText("300 by 40")).toBeInTheDocument();
  });
});
