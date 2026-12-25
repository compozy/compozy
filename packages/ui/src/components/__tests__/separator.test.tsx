import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { Separator } from "../separator";

describe("Separator", () => {
  it("Should render a plain horizontal separator by default", () => {
    const { container } = render(<Separator />);
    const separator = container.querySelector('[data-slot="separator"]');
    expect(separator).toHaveAttribute("data-orientation", "horizontal");
    expect(separator).not.toHaveTextContent("Replies");
  });

  it("Should render a centered label between two decorative rules", () => {
    const { container } = render(<Separator label="Replies" />);
    const separator = container.querySelector('[data-slot="separator"]');
    const label = container.querySelector('[data-slot="separator-label"]');
    const lines = container.querySelectorAll('[aria-hidden="true"]');

    expect(separator).toHaveAttribute("data-orientation", "horizontal");
    expect(label).toHaveTextContent("Replies");
    expect(lines).toHaveLength(2);
  });

  // The children of a separator role are presentational, so a labelled divider is a plain
  // element, or a group when it has a name.
  it("Should keep the text and the actions of a label available to assistive technology", () => {
    const { rerender } = render(<Separator label="Replies" />);
    expect(screen.queryByRole("separator")).not.toBeInTheDocument();
    expect(screen.queryByRole("group")).not.toBeInTheDocument();

    rerender(
      <Separator
        aria-label="Forked from Ship checkout"
        label={<button type="button">Ship checkout</button>}
      />
    );
    const divider = screen.getByRole("group", { name: "Forked from Ship checkout" });
    expect(within(divider).getByRole("button", { name: "Ship checkout" })).toBeInTheDocument();
    expect(screen.queryByRole("separator")).not.toBeInTheDocument();
  });
});
