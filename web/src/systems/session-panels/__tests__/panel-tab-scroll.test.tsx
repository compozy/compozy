// Suite: panel tab scrolling and physical overflow edges shared with feed filters.
// Invariant: reveal the selected tab without moving focus and fade only edges hiding content.
// Boundary IN: selection, motion preference, layout and native scrolling in both directions.
// Boundary OUT: LaneTabs keyboard handling and browser layout.

import { UIProvider } from "@compozy/ui";
import { fireEvent, render, renderHook, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { usePanelTabScroll } from "../hooks/use-panel-tab-scroll";

function renderTabs(direction: "ltr" | "rtl", reducedMotion: "always" | "never") {
  const { container } = render(
    <div data-slot="tabs-list" role="tablist" style={{ direction }}>
      <button data-slot="tabs-trigger" role="tab" aria-selected="false" type="button">
        Overview
      </button>
      <button data-slot="tabs-trigger" role="tab" aria-selected="true" type="button">
        Progress
      </button>
    </div>
  );
  const list = screen.getByRole("tablist");
  const first = screen.getByRole("tab", { name: "Overview" });
  const last = screen.getByRole("tab", { name: "Progress" });
  const scrollTo = vi.fn();
  // jsdom has no layout. Place a 100px tab at either end of a 400px strip.
  Object.defineProperties(list, {
    clientWidth: { value: 240, configurable: true },
    scrollWidth: { value: 400 },
    scrollTo: { value: scrollTo },
  });
  const rect = (offset: number) => {
    const left = direction === "rtl" ? list.clientWidth - 100 - offset : offset;
    return new DOMRect(left - list.scrollLeft, 0, 100, 32);
  };
  first.getBoundingClientRect = () => rect(0);
  last.getBoundingClientRect = () => rect(300);
  last.focus();
  const ref = { current: container };
  const { result, rerender } = renderHook(
    ({ key, layout }) => usePanelTabScroll(ref, key, layout),
    {
      initialProps: { key: "progress", layout: "initial" },
      wrapper: ({ children }) => <UIProvider reducedMotion={reducedMotion}>{children}</UIProvider>,
    }
  );
  return {
    list,
    first,
    last,
    result,
    scrollTo,
    resize(width: number) {
      Object.defineProperty(list, "clientWidth", { value: width });
      rerender({ key: "progress", layout: String(width) });
    },
    selectFirst() {
      last.setAttribute("aria-selected", "false");
      first.setAttribute("aria-selected", "true");
      first.focus();
      rerender({ key: "overview", layout: "initial" });
    },
  };
}

describe("Panel tab overflow", () => {
  it.each(["ltr", "rtl"] as const)(
    "Should reveal the last tab and track both physical edges in %s",
    direction => {
      const { list, first, last, result, selectFirst, scrollTo } = renderTabs(direction, "always");
      const rtl = direction === "rtl";
      expect(list.scrollLeft).toBe(rtl ? -160 : 160);
      expect(result.current).toEqual({ canScrollLeft: !rtl, canScrollRight: rtl });
      expect(last).toHaveFocus();

      list.scrollLeft /= 2;
      fireEvent.scroll(list);
      expect(result.current).toEqual({ canScrollLeft: true, canScrollRight: true });

      selectFirst();
      expect(scrollTo).not.toHaveBeenCalled();
      expect(list.scrollLeft).toBe(0);
      expect(result.current).toEqual({ canScrollLeft: rtl, canScrollRight: !rtl });
      expect(first).toHaveFocus();
    }
  );

  it("Should clear both fades when the tabs fit and reveal Progress again on a narrow RTL layout", () => {
    const { list, resize, result, last } = renderTabs("rtl", "always");
    resize(400);
    expect(list.scrollLeft).toBe(0);
    expect(result.current).toEqual({ canScrollLeft: false, canScrollRight: false });
    resize(320);
    expect(list.scrollLeft).toBe(-80);
    expect(result.current).toEqual({ canScrollLeft: false, canScrollRight: true });
    expect(last).toHaveFocus();
  });

  it("Should use a native smooth scroll on selection when motion is enabled", () => {
    const { selectFirst, scrollTo } = renderTabs("rtl", "never");
    expect(scrollTo).not.toHaveBeenCalled();
    selectFirst();
    expect(scrollTo).toHaveBeenCalledWith({ left: 0, behavior: "smooth" });
  });
});
