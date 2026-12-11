// Invariant: a streamed or paged series can replace items without changing its ID. The
// selection, comparison and open viewer must never silently transfer to new captures.
// Boundary: registry and real media controls in a panel host. Transport and storage are outside.
import { UIProvider } from "@compozy/ui";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { PanelBlockList } from "../components/blocks/panel-block-view";
import { PanelBlockHostContext, type PanelBlockHost } from "../contexts/panel-block-context";
import { createPanelActionStore } from "../stores/panel-action-store";
import type { PanelBlock } from "../types";

type Capture = string | { name: string; asset: string };

function renderWindow(...initial: Capture[]) {
  const sendEvent = vi.fn();
  const host: PanelBlockHost = {
    extensionName: "release-checks",
    actions: createPanelActionStore(),
    runAction: vi.fn(async () => true),
    renderBlocks: blocks => <PanelBlockList blocks={blocks} />,
    headerCondensed: false,
    assetUrl: asset => (asset ? `/assets/${asset}` : null),
    sendEvent,
  };
  const view = (captures: Capture[]) => {
    const items = captures.map(capture =>
      typeof capture === "string" ? { name: capture, asset: capture } : capture
    );
    const block: PanelBlock = {
      type: "media_strip",
      id: "captures",
      series: [
        {
          id: "checkout",
          title: "Checkout",
          items: items.map(({ name, asset }) => ({
            asset: `${asset}-thumb.png`,
            caption: name,
            // One message can contain multiple distinct attachments.
            time: "2026-12-11T19:30:00Z",
            ref: name === "Cart" || name === "Order" ? "42" : "43",
          })),
          originals: items.map(({ asset }) => `${asset}.png`),
        },
      ],
    };
    return (
      <UIProvider skipAnimations>
        <PanelBlockHostContext value={host}>
          <PanelBlockList blocks={[block]} />
        </PanelBlockHostContext>
      </UIProvider>
    );
  };
  const result = render(view(initial));
  return { replace: (...names: Capture[]) => result.rerender(view(names)), sendEvent };
}

describe("media strip window changes", () => {
  it("Should move the preview by keyboard and only load originals on inspection", () => {
    renderWindow("Cart", "Order", "Receipt");
    const region = within(screen.getByRole("region", { name: "Checkout, 3 images" }));
    const receipt = region.getByRole("button", { name: "Receipt, 3 of 3" });
    expect(region.getByRole("img", { name: "Receipt" })).toHaveAttribute(
      "src",
      "/assets/Receipt-thumb.png"
    );
    fireEvent.keyDown(receipt, { key: "ArrowLeft" });
    const order = region.getByRole("button", { name: "Order, 2 of 3" });
    expect(order).toHaveFocus();
    expect(region.getByRole("img", { name: "Order" })).toHaveAttribute(
      "src",
      "/assets/Order-thumb.png"
    );
    expect(region.queryByRole("img", { name: "Receipt" })).toBeNull();
    expect(document.querySelector('img[src="/assets/Order.png"]')).toBeNull();
    fireEvent.click(region.getByRole("button", { name: "Compare" }));
    expect(region.getByRole("img", { name: "Order" })).toHaveAttribute("src", "/assets/Order.png");
    expect(region.getByRole("img", { name: "Cart" })).toHaveAttribute("src", "/assets/Cart.png");
  });

  it("Should retain selection and swapped comparison by original and stop comparing if a side leaves", () => {
    const series = renderWindow("Cart", "Order", "Receipt");
    fireEvent.click(screen.getByRole("button", { name: "Previous capture" }));
    fireEvent.click(screen.getByRole("button", { name: "Compare" }));
    fireEvent.click(screen.getByRole("button", { name: "Swap before and after captures" }));

    series.replace("Address", "Cart", "Order");
    expect(screen.getByRole("button", { name: "Before capture" })).toHaveTextContent("Order");
    expect(screen.getByRole("button", { name: "After capture" })).toHaveTextContent("Cart");
    expect(screen.getByRole("button", { name: "Before, Order, 3 of 3" })).toHaveAttribute(
      "aria-current",
      "true"
    );

    series.replace("Order", "Receipt");
    expect(screen.getByRole("button", { name: "Compare" })).toHaveAttribute(
      "aria-pressed",
      "false"
    );
    expect(screen.getByRole("button", { name: "Order, 1 of 2" })).toHaveAttribute(
      "aria-current",
      "true"
    );

    series.replace("Address", "Receipt");
    expect(screen.getByRole("button", { name: "Receipt, 2 of 2" })).toHaveAttribute(
      "aria-current",
      "true"
    );
    series.replace("Cart", "Order", "Receipt");
    expect(screen.getByRole("button", { name: "Receipt, 3 of 3" })).toHaveAttribute(
      "aria-current",
      "true"
    );
    expect(screen.queryByRole("button", { name: "Before capture" })).toBeNull();
  });

  it("Should close the viewer and comparison when a shared asset loses the selected caption", () => {
    const cart = { name: "Cart", asset: "shared" };
    const order = { name: "Order", asset: "shared" };
    const series = renderWindow(cart, order, "Receipt");
    fireEvent.click(screen.getByRole("button", { name: "Cart, 1 of 3" }));
    fireEvent.click(screen.getByRole("button", { name: "Compare" }));
    fireEvent.click(screen.getByRole("button", { name: "Full size" }));
    expect(within(screen.getByRole("dialog")).getByRole("img", { name: "Cart" })).toHaveAttribute(
      "src",
      "/assets/shared.png"
    );

    series.replace(order, "Receipt");
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(screen.getByRole("button", { name: "Compare" })).toHaveAttribute(
      "aria-pressed",
      "false"
    );
    expect(screen.getByRole("button", { name: "Receipt, 2 of 2" })).toHaveAttribute(
      "aria-current",
      "true"
    );
  });

  it("Should keep the second caption open when the first copy of its asset leaves", () => {
    const cart = { name: "Cart", asset: "shared" };
    const order = { name: "Order", asset: "shared" };
    const series = renderWindow(cart, order, "Receipt");
    fireEvent.click(screen.getByRole("button", { name: "Previous capture" }));
    fireEvent.click(screen.getByRole("button", { name: "Full size" }));

    series.replace(order, "Receipt");
    const viewer = within(screen.getByRole("dialog"));
    expect(viewer.getByRole("img", { name: "Order" })).toHaveAttribute("src", "/assets/shared.png");
    expect(viewer.getByRole("button", { name: "Previous" })).toBeDisabled();
  });

  it("Should follow an open original across shifts and close without reopening when it leaves", () => {
    const series = renderWindow("Cart", "Order", "Receipt");
    fireEvent.click(screen.getByRole("button", { name: "Full size" }));
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Previous" }));

    series.replace("Order", "Receipt", "Archive");
    const viewer = within(screen.getByRole("dialog"));
    expect(viewer.getByRole("img", { name: "Order" })).toHaveAttribute("src", "/assets/Order.png");
    expect(viewer.getByRole("button", { name: "Previous" })).toBeDisabled();
    fireEvent.click(viewer.getByRole("button", { name: "Go to #42" }));
    expect(series.sendEvent).toHaveBeenCalledWith("focus", [{ block: "captures", ref: "42" }]);

    series.replace("Receipt", "Archive");
    expect(screen.queryByRole("dialog")).toBeNull();
    series.replace("Cart", "Order", "Receipt");
    expect(screen.queryByRole("dialog")).toBeNull();
  });
});
