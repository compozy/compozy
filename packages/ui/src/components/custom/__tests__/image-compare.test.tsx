import { act, fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { ImageCompare, type ImageCompareSide } from "../image-compare";

const EARLIER: ImageCompareSide = {
  src: "data:image/png;base64,AAAA",
  alt: "Billing page, earlier",
  label: "Earlier",
  width: 1440,
  height: 900,
};

const LATER: ImageCompareSide = {
  src: "data:image/png;base64,BBBB",
  alt: "Billing page, later",
  label: "Later",
  width: 1440,
  height: 900,
};

describe("ImageCompare", () => {
  // UT-047: the divider is one keyboard control. Arrows move one step, Home and End reach the
  // ends, and the spoken value names the share of the earlier image.
  it("Should move the divider by one step with the arrows and to the ends with Home and End", async () => {
    const onValueChange = vi.fn();
    const user = userEvent.setup();
    render(
      <ImageCompare
        after={LATER}
        before={EARLIER}
        defaultValue={40}
        onValueChange={onValueChange}
      />
    );

    const divider = screen.getByLabelText("Image comparison divider");
    expect(divider).toHaveAttribute("aria-valuetext", "Showing 40% of the earlier image");

    // jsdom has no layout, so Base UI keeps the unmeasured thumb out of tab order.
    await act(async () => divider.focus());
    await user.keyboard("{ArrowRight}");
    expect(onValueChange).toHaveBeenLastCalledWith(45);
    expect(divider).toHaveAttribute("aria-valuetext", "Showing 45% of the earlier image");

    await user.keyboard("{ArrowLeft}");
    expect(onValueChange).toHaveBeenLastCalledWith(40);

    await user.keyboard("{Home}");
    expect(onValueChange).toHaveBeenLastCalledWith(0);

    await user.keyboard("{End}");
    expect(onValueChange).toHaveBeenLastCalledWith(100);
  });

  // UT-047: images of different sizes share one stage, aligned top left, and the operator is
  // told why the smaller one does not fill it.
  it("Should fit images of different sizes into the same box aligned at the top-left corner", () => {
    const smaller: ImageCompareSide = { ...LATER, width: 1280, height: 800 };
    const { container } = render(<ImageCompare after={smaller} before={EARLIER} />);

    const root = container.querySelector('[data-slot="image-compare"]');
    expect(root).toHaveAttribute("data-sizes-differ", "true");
    expect(container.querySelectorAll('[data-slot="image-compare-stage"]')).toHaveLength(1);
    expect(screen.getByRole("status")).toHaveTextContent(
      "Sizes differ (1440 × 900 vs 1280 × 800) · aligned top left"
    );

    const before = screen.getByAltText("Billing page, earlier");
    const after = screen.getByAltText("Billing page, later");
    expect(before).toHaveStyle({ width: "100%", height: "100%" });
    expect(after.style.width).toMatch(/^88\.88/);
    expect(after.style.height).toMatch(/^88\.88/);
    expect(after).toHaveClass("top-0", "left-0", "object-left-top");
  });

  it("Should fill the stage and show no size notice when both images have the same size", () => {
    const { container } = render(<ImageCompare after={LATER} before={EARLIER} />);

    expect(container.querySelector('[data-slot="image-compare"]')).not.toHaveAttribute(
      "data-sizes-differ"
    );
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
    expect(screen.getByAltText("Billing page, later")).toHaveClass("size-full");
  });

  it("Should replace a failed side with a failure plate and keep the other image", () => {
    render(<ImageCompare after={LATER} before={{ ...EARLIER, state: "error" }} />);

    expect(screen.getByText("Earlier image failed to load")).toBeInTheDocument();
    expect(screen.queryByAltText("Billing page, earlier")).not.toBeInTheDocument();
    expect(screen.getByAltText("Billing page, later")).toBeInTheDocument();
  });

  // The divider cuts the plate of a failed side, so its text has only the part in view.
  it("Should fit the failure text into the part of its side that the divider leaves in view", () => {
    const { container } = render(
      <ImageCompare
        after={{ ...LATER, state: "error" }}
        before={{ ...EARLIER, state: "error" }}
        defaultValue={40}
      />
    );

    const boxes = Array.from(
      container.querySelectorAll<HTMLElement>('[data-slot="image-compare-failed"] > div'),
      box => [box.textContent, box.style.width]
    );
    expect(boxes).toEqual([
      ["Later image failed to load", "60%"],
      ["Earlier image failed to load", "40%"],
    ]);
  });

  it("Should show the failure plate when an image fails to load at runtime", () => {
    render(<ImageCompare after={LATER} before={EARLIER} />);

    fireEvent.error(screen.getByAltText("Billing page, later"));

    expect(screen.getByText("Later image failed to load")).toBeInTheDocument();
    expect(screen.queryByAltText("Billing page, later")).not.toBeInTheDocument();
    expect(screen.getByAltText("Billing page, earlier")).toBeInTheDocument();
  });

  it("Should center the divider from the reset button", async () => {
    const onValueChange = vi.fn();
    const user = userEvent.setup();
    render(
      <ImageCompare
        after={LATER}
        before={EARLIER}
        defaultValue={20}
        onValueChange={onValueChange}
      />
    );

    await user.click(screen.getByRole("button", { name: "Center comparison divider" }));

    expect(onValueChange).toHaveBeenLastCalledWith(50);
    expect(
      screen.queryByRole("button", { name: "Center comparison divider" })
    ).not.toBeInTheDocument();
  });
});
