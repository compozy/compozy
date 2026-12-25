import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { MetaLine } from "../meta-line";

describe("MetaLine", () => {
  it("Should read as its facts alone, in order, without a separator", () => {
    render(
      <p>
        <MetaLine data-testid="line">
          <MetaLine.Item>On a schedule</MetaLine.Item>
          <MetaLine.Item data-testid="next">
            Next run <a href="#next">in 14h</a>
          </MetaLine.Item>
        </MetaLine>
      </p>
    );

    const line = screen.getByTestId("line");
    const items = line.querySelectorAll('[data-slot="meta-line-item"]');
    expect(Array.from(items, item => item.textContent)).toEqual([
      "On a schedule",
      "Next run in 14h",
    ]);
    expect(line.textContent).toBe("On a scheduleNext run in 14h");
    expect(screen.getByTestId("next")).toContainElement(
      screen.getByRole("link", { name: "in 14h" })
    );
  });
});
