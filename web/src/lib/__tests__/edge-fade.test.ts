// Suite: edge fade of a row that scrolls to the side
// Invariant: only an end that hides content fades, also after the content changes in place.
// Boundary IN: the rail's scroll geometry, a scroll, and a change of its content.
// Boundary OUT: the mask on the rail.

import { afterEach, describe, expect, it, vi } from "vitest";

import { observeEdgeFade } from "../edge-fade";

/** jsdom has no layout, so the rail reports the widths of the case. */
function rail(widths: { client: number; scroll: number }) {
  const element = document.createElement("div");
  element.append(document.createElement("button"));
  Object.defineProperties(element, {
    clientWidth: { get: () => widths.client },
    scrollWidth: { get: () => widths.scroll },
  });
  document.body.append(element);
  return element;
}

/** A new observation reports once even if neither box changed size. */
function browserLayout() {
  const targets = new Set<Element>();
  let pending = false;
  let notify: () => void;
  class Observer implements ResizeObserver {
    constructor(callback: ResizeObserverCallback) {
      notify = () => callback([], this);
    }
    observe(target: Element) {
      if (!targets.has(target)) pending = true;
      targets.add(target);
    }
    unobserve(target: Element) {
      targets.delete(target);
    }
    disconnect() {
      targets.clear();
      pending = false;
    }
  }
  vi.stubGlobal("ResizeObserver", Observer);
  return {
    targets,
    layout(resized?: Element) {
      if (!pending && (!resized || !targets.has(resized))) return;
      pending = false;
      notify();
    },
  };
}

afterEach(() => {
  vi.unstubAllGlobals();
  document.body.replaceChildren();
});

describe("observeEdgeFade", () => {
  it.each(["browser", "fallback"])("Should fade only the end that hides content (%s)", mode => {
    const browser = mode === "browser" ? browserLayout() : null;
    if (!browser) vi.stubGlobal("ResizeObserver", undefined);
    const element = rail({ client: 300, scroll: 500 });
    const stop = observeEdgeFade(element);
    browser?.layout();
    expect(element.style.maskImage).toBe(
      "linear-gradient(to right, black, black calc(100% - 20px), transparent)"
    );

    element.scrollLeft = 200;
    element.dispatchEvent(new Event("scroll"));
    expect(element.style.maskImage).toBe(
      "linear-gradient(to right, transparent, black 20px, black)"
    );
    stop?.();
  });

  it("Should drop the fade when new content fits, without a scroll or a resize", async () => {
    vi.stubGlobal("ResizeObserver", undefined);
    const widths = { client: 300, scroll: 500 };
    const element = rail(widths);
    const stop = observeEdgeFade(element);
    expect(element.style.maskImage).not.toBe("");

    widths.scroll = 300;
    element.replaceChildren(document.createElement("span"));
    await vi.waitFor(() => expect(element.style.maskImage).toBe(""));
    stop?.();
  });

  it("Should wait for layout on mount and when text changes inside a fixed-width row", async () => {
    const browser = browserLayout();
    const readWidth = vi.fn(() => 500);
    const element = rail({
      client: 300,
      get scroll() {
        return readWidth();
      },
    });
    const label = document.createTextNode("Long label");
    element.firstElementChild?.append(label);
    const stop = observeEdgeFade(element);
    expect(readWidth).not.toHaveBeenCalled();
    browser.layout();
    expect(element.style.maskImage).not.toBe("");

    readWidth.mockClear().mockReturnValue(300);
    label.data = "Short";
    await Promise.resolve();
    expect(readWidth).not.toHaveBeenCalled();
    browser.layout();
    expect(element.style.maskImage).toBe("");
    stop?.();
  });

  it("Should follow the replacement row and stop all updates after cleanup", async () => {
    const browser = browserLayout();
    const widths = { client: 300, scroll: 500 };
    const element = rail(widths);
    const stop = observeEdgeFade(element);
    browser.layout();
    expect(element.style.maskImage).not.toBe("");

    const replacement = document.createElement("span");
    widths.scroll = 300;
    element.replaceChildren(replacement);
    await Promise.resolve();
    expect(browser.targets).toEqual(new Set([element, replacement]));
    browser.layout();
    expect(element.style.maskImage).toBe("");

    widths.scroll = 500;
    browser.layout(replacement);
    expect(element.style.maskImage).not.toBe("");
    stop?.();
    widths.scroll = 300;
    element.replaceChildren();
    element.dispatchEvent(new Event("scroll"));
    await Promise.resolve();
    expect(browser.targets.size).toBe(0);
    browser.layout(element);
    expect(element.style.maskImage).not.toBe("");
  });
});
