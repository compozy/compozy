import { act, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

let initializeAttempts = 0;

const mermaidMock = {
  initialize: vi.fn(),
  render: vi.fn(),
};

vi.mock("mermaid", () => ({
  default: mermaidMock,
}));

import { Mermaid } from "../mermaid";

const originalIntersectionObserver = globalThis.IntersectionObserver;
let observerCallback: IntersectionObserverCallback | null = null;

function installIntersectionObserver() {
  observerCallback = null;
  globalThis.IntersectionObserver = class {
    readonly root = null;
    readonly rootMargin = "";
    readonly thresholds = [];
    constructor(callback: IntersectionObserverCallback) {
      observerCallback = callback;
    }
    observe() {}
    unobserve() {}
    disconnect() {}
    takeRecords() {
      return [];
    }
  } as unknown as typeof IntersectionObserver;
}

function triggerIntersect() {
  act(() => {
    observerCallback?.(
      [{ isIntersecting: true } as IntersectionObserverEntry],
      {} as IntersectionObserver
    );
  });
}

describe("Mermaid", () => {
  beforeEach(() => {
    installIntersectionObserver();
    initializeAttempts = 0;
    mermaidMock.initialize.mockReset();
    mermaidMock.initialize.mockImplementation(() => {
      initializeAttempts += 1;
      if (initializeAttempts === 1) {
        throw new Error("transient initialization failure");
      }
    });
    mermaidMock.render.mockReset();
    mermaidMock.render.mockImplementation(async (id: string) => ({
      // Mermaid output already carries a class; the renderer must still parse it.
      svg: `<svg id="${id}" class="flowchart"><title>diagram</title></svg>`,
    }));
  });

  afterEach(() => {
    globalThis.IntersectionObserver = originalIntersectionObserver;
  });

  it("defers loading until near the viewport and retries after a transient failure", async () => {
    const { rerender } = render(<Mermaid chart="graph TD; A-->B" />);

    expect(mermaidMock.initialize).not.toHaveBeenCalled();
    expect(mermaidMock.render).not.toHaveBeenCalled();

    triggerIntersect();

    await screen.findByText(
      "Mermaid could not render this diagram in the current browser session."
    );
    expect(mermaidMock.initialize).toHaveBeenCalledTimes(1);
    expect(mermaidMock.render).not.toHaveBeenCalled();

    rerender(<Mermaid chart="graph TD; B-->C" />);

    await waitFor(() => {
      expect(screen.getByLabelText("Mermaid diagram").querySelector("svg.flowchart")).toBeTruthy();
    });
    expect(mermaidMock.initialize).toHaveBeenCalledTimes(2);
    expect(mermaidMock.initialize).toHaveBeenNthCalledWith(
      2,
      expect.objectContaining({
        securityLevel: "strict",
        theme: "base",
        themeVariables: expect.objectContaining({
          background: "#0d0d0d",
          primaryTextColor: "#ececec",
          lineColor: "#1f87fc",
          signalColor: "#1f87fc",
        }),
      })
    );
    expect(mermaidMock.render).toHaveBeenCalledWith(
      expect.stringContaining("compozy-mermaid-"),
      "graph TD; B-->C"
    );
  });
});
