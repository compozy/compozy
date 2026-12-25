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

afterEach(() => {
  document.body.replaceChildren();
});

describe("observeEdgeFade", () => {
  it("Should fade only the end that hides content", () => {
    const element = rail({ client: 300, scroll: 500 });
    const stop = observeEdgeFade(element);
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
    const widths = { client: 300, scroll: 500 };
    const element = rail(widths);
    const stop = observeEdgeFade(element);
    expect(element.style.maskImage).not.toBe("");

    widths.scroll = 300;
    element.replaceChildren(document.createElement("span"));
    await vi.waitFor(() => expect(element.style.maskImage).toBe(""));
    stop?.();
  });
});
