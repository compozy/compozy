import { act, fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { MediaStrip, type MediaStripItem } from "../media-strip";

const ITEMS: readonly MediaStripItem[] = [
  { id: "a", src: "data:image/png;base64,AAAA", alt: "Home, 09:00", caption: "Home" },
  { id: "b", src: "data:image/png;base64,BBBB", alt: "Billing, 09:10", caption: "Billing" },
  { id: "c", src: "data:image/png;base64,CCCC", alt: "Settings, 09:20", caption: "Settings" },
];

describe("MediaStrip", () => {
  it("Should select the last item by default and keep one tab stop on it", () => {
    render(<MediaStrip ariaLabel="Captures" items={ITEMS} />);

    const last = screen.getByRole("button", { name: "Settings, 3 of 3" });
    expect(last).toHaveAttribute("aria-current", "true");
    expect(last).toHaveAttribute("tabindex", "0");
    expect(screen.getByRole("button", { name: "Home, 1 of 3" })).toHaveAttribute("tabindex", "-1");
  });

  it("Should move the selection with the arrows, Home and End, and activate it with Enter", async () => {
    const onSelectIndex = vi.fn();
    const onActivateItem = vi.fn();
    const user = userEvent.setup();
    render(
      <MediaStrip
        ariaLabel="Captures"
        defaultSelectedIndex={1}
        items={ITEMS}
        onActivateItem={onActivateItem}
        onSelectIndex={onSelectIndex}
      />
    );

    await act(async () => screen.getByRole("button", { name: "Billing, 2 of 3" }).focus());
    await user.keyboard("{ArrowLeft}");
    expect(onSelectIndex).toHaveBeenLastCalledWith(0, ITEMS[0]);
    expect(screen.getByRole("button", { name: "Home, 1 of 3" })).toHaveFocus();
    expect(screen.getByRole("button", { name: "Home, 1 of 3" })).toHaveAttribute(
      "aria-current",
      "true"
    );

    await user.keyboard("{End}");
    expect(onSelectIndex).toHaveBeenLastCalledWith(2, ITEMS[2]);

    await user.keyboard("{Home}");
    expect(onSelectIndex).toHaveBeenLastCalledWith(0, ITEMS[0]);

    await user.keyboard("{Enter}");
    expect(onActivateItem).toHaveBeenCalledWith(0, ITEMS[0]);
  });

  it("Should show a failed image as a failure plate with Retry", async () => {
    const onRetryItem = vi.fn();
    const user = userEvent.setup();
    render(<MediaStrip ariaLabel="Captures" items={ITEMS} onRetryItem={onRetryItem} />);

    // A runtime load failure turns a ready tile into a failed one.
    fireEvent.error(screen.getByAltText("Billing, 09:10"));
    expect(
      screen.getByRole("button", { name: "Billing, 2 of 3, failed to load" })
    ).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Retry loading Billing" }));
    expect(onRetryItem).toHaveBeenCalledWith(ITEMS[1]);
    expect(screen.getByAltText("Billing, 09:10")).toBeInTheDocument();
  });

  it("Should render loading and unavailable items as plates without an image", () => {
    render(
      <MediaStrip
        ariaLabel="Captures"
        items={[
          { id: "l", alt: "Pending capture", state: "loading" },
          { id: "u", alt: "Missing capture" },
        ]}
      />
    );

    expect(screen.getByRole("button", { name: "Pending capture, 1 of 2, loading" })).toBeVisible();
    expect(
      screen.getByRole("button", { name: "Missing capture, 2 of 2, unavailable" })
    ).toBeVisible();
    expect(screen.queryByRole("img")).not.toBeInTheDocument();
  });

  it("Should render nothing for an empty list", () => {
    const { container } = render(<MediaStrip ariaLabel="Captures" items={[]} />);
    expect(container).toBeEmptyDOMElement();
  });
});
