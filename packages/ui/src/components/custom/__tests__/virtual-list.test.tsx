import { act, fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { useVirtualList, type VirtualListInitialScroll } from "../hooks/use-virtual-list";
import { VirtualList } from "../virtual-list";

interface Row {
  id: string;
  text: string;
}

const ROW_PX = 50;
const rows = (from: number, to: number): Row[] =>
  Array.from({ length: to - from }, (_, offset) => ({
    id: `r${from + offset}`,
    text: `Row ${from + offset}`,
  }));

function Harness({
  items,
  initialScroll = "start",
  listElement,
  pinnedKeys,
}: {
  items: readonly Row[];
  pinnedKeys?: ReadonlySet<string>;
  initialScroll?: VirtualListInitialScroll;
  listElement?: "ol" | "ul";
}) {
  const list = useVirtualList({
    items,
    pinnedKeys,
    getKey: row => row.id,
    estimateSize: () => ROW_PX,
    initialScroll,
  });
  const [lastJump, setLastJump] = useState<string>("none");
  return (
    <>
      <output aria-label="New below">{list.newBelowCount}</output>
      <output aria-label="At end">{String(list.isAtEnd)}</output>
      <output aria-label="Last jump">{lastJump}</output>
      <button
        onClick={() => {
          setLastJump(String(list.scrollToKey("r5")));
        }}
        type="button"
      >
        Jump to r5
      </button>
      <button
        onClick={() => {
          setLastJump(String(list.scrollToKey("missing")));
        }}
        type="button"
      >
        Jump to missing
      </button>
      <VirtualList
        aria-label="Rows"
        data-testid="viewport"
        list={list}
        listElement={listElement}
        renderItem={row => <p>{row.text}</p>}
      />
    </>
  );
}

const VIEWPORT_PX = 500;
const scrollTops = new WeakMap<Element, number>();
const restorers: Array<() => void> = [];

function patch(target: object, key: string, descriptor: PropertyDescriptor) {
  const original = Object.getOwnPropertyDescriptor(target, key);
  Object.defineProperty(target, key, { configurable: true, ...descriptor });
  restorers.push(() => {
    if (original) Object.defineProperty(target, key, original);
    else delete (target as Record<string, unknown>)[key];
  });
}

const isViewport = (element: Element) => element.getAttribute("data-slot") === "virtual-list";

/**
 * jsdom has no layout: the viewport gets a fixed height and a writable scroll position, and each
 * row measures at its estimate.
 */
function installLayout() {
  const size = (fallback: number) =>
    function (this: HTMLElement) {
      if (isViewport(this)) return VIEWPORT_PX;
      return this.hasAttribute("data-index") ? ROW_PX : fallback;
    };
  patch(HTMLElement.prototype, "offsetHeight", { get: size(0) });
  patch(HTMLElement.prototype, "offsetWidth", { get: size(0) });
  patch(Element.prototype, "clientHeight", {
    get(this: Element) {
      return isViewport(this) ? VIEWPORT_PX : 0;
    },
  });
  patch(Element.prototype, "scrollTop", {
    get(this: Element) {
      return scrollTops.get(this) ?? 0;
    },
    set(this: Element, value: number) {
      scrollTops.set(this, value);
    },
  });
  patch(Element.prototype, "scrollTo", {
    value(this: Element, options?: ScrollToOptions) {
      if (typeof options?.top === "number") scrollTops.set(this, options.top);
    },
  });
}

describe("VirtualList", () => {
  beforeEach(installLayout);
  afterEach(() => {
    for (const restore of restorers.splice(0).reverse()) restore();
  });

  it("Should retain pinned rows outside the viewport until the owner releases them", () => {
    const items = rows(0, 500);
    const { rerender } = render(
      <Harness items={items} pinnedKeys={new Set(["r0", "r420", "r499"])} />
    );
    expect(screen.getAllByText("Row 0")).toHaveLength(1);
    expect(screen.getByText("Row 420")).toBeInTheDocument();
    expect(screen.queryByText("Row 419")).not.toBeInTheDocument();
    rerender(<Harness items={items} pinnedKeys={new Set(["r499"])} />);
    expect(screen.queryByText("Row 420")).not.toBeInTheDocument();
    expect(screen.getByText("Row 499")).toBeInTheDocument();
  });

  it("Should mount only a window of rows, not the whole list", () => {
    render(<Harness items={rows(0, 500)} />);

    expect(screen.getByText("Row 0")).toBeInTheDocument();
    expect(screen.queryByText("Row 499")).not.toBeInTheDocument();
    expect(
      screen.getByTestId("viewport").querySelectorAll('[data-slot="virtual-list-row"]').length
    ).toBeLessThan(50);
  });

  it.each(["ol", "ul"] as const)(
    "Should position virtual rows inside one native %s",
    listElement => {
      render(<Harness items={rows(0, 500)} listElement={listElement} />);
      const list = screen.getByRole("list", { name: "Rows" });
      expect(list.localName).toBe(listElement);
      const items = screen.getAllByRole("listitem");
      expect(items.length).toBeLessThan(50);
      expect(items[1]?.parentElement).toBe(list);
      expect(items[1]).toHaveTextContent("Row 1");
      expect(items[1]).toHaveStyle({ transform: "translateY(" + ROW_PX + "px)" });
    }
  );

  it("Should jump to a row by key and report a key that is not in the list", () => {
    render(<Harness items={rows(0, 20)} />);

    fireEvent.click(screen.getByRole("button", { name: "Jump to missing" }));
    expect(screen.getByLabelText("Last jump")).toHaveTextContent("false");

    fireEvent.click(screen.getByRole("button", { name: "Jump to r5" }));
    expect(screen.getByLabelText("Last jump")).toHaveTextContent("true");
  });

  it("Should count rows appended while the viewport is away from the end", () => {
    const { rerender } = render(<Harness items={rows(0, 10)} />);
    expect(screen.getByLabelText("At end")).toHaveTextContent("false");
    expect(screen.getByLabelText("New below")).toHaveTextContent("0");

    rerender(<Harness items={rows(0, 13)} />);
    expect(screen.getByLabelText("New below")).toHaveTextContent("3");
  });

  it("Should not count appended rows while the viewport is at the end", () => {
    const { rerender } = render(<Harness initialScroll="end" items={rows(0, 10)} />);
    expect(screen.getByLabelText("At end")).toHaveTextContent("true");

    rerender(<Harness initialScroll="end" items={rows(0, 13)} />);
    expect(screen.getByLabelText("New below")).toHaveTextContent("0");
  });

  // Loading older rows must not move what the reader is looking at: the view shifts down by the
  // height of the rows added above.
  it("Should keep the rows in view in place when rows are prepended", () => {
    const { rerender } = render(<Harness items={rows(10, 30)} />);
    const viewport = screen.getByTestId("viewport");
    viewport.scrollTop = 120;

    // A user gesture ends the opening phase, after which prepends are anchored.
    fireEvent.wheel(viewport);
    act(() => rerender(<Harness items={rows(7, 30)} />));

    expect(viewport.scrollTop).toBe(120 + 3 * ROW_PX);
  });
});
