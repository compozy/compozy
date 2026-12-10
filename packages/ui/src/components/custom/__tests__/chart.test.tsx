import { fireEvent, render } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { Chart } from "../chart/chart";

describe("Chart", () => {
  it("Should paint stacked segments with the caller's series colors", () => {
    const { container } = render(
      <Chart
        ariaLabel="Run outcomes per day"
        height={90}
        kind="stacked"
        labels={["Jul 16", "Jul 17"]}
        legend={false}
        series={[
          { label: "Completed", values: [3, 5], color: "var(--color-success)" },
          { label: "Failed", values: [1, 0], color: "var(--color-destructive)" },
        ]}
      />
    );

    const plot = container.querySelector<HTMLElement>('[role="group"]');
    expect(plot?.getAttribute("aria-label")).toContain("Run outcomes per day");
    expect(plot?.style.height).toBe("90px");
    const fills = Array.from(
      container.querySelectorAll<HTMLElement>('[data-slot="chart-stacks"] span[style]'),
      node => node.style.backgroundColor
    );
    expect(fills).toContain("var(--color-success)");
    expect(fills).toContain("var(--color-destructive)");
  });

  it("Should show the caller's value format in the tooltip of the inspected point", () => {
    const { container } = render(
      <Chart
        ariaLabel="Tokens per day"
        format={value => `${value / 1000}K tokens`}
        kind="area"
        labels={["Jul 16", "Jul 17"]}
        series={[{ label: "Tokens", values: [12_000, 48_000] }]}
      />
    );

    const plot = container.querySelector<HTMLElement>('[role="group"]');
    expect(plot).not.toBeNull();
    fireEvent.keyDown(plot as HTMLElement, { key: "End" });
    const tooltip = container.querySelector('[data-slot="chart-tooltip"]');
    expect(tooltip).toHaveTextContent("Jul 17");
    expect(tooltip).toHaveTextContent("48K tokens");
  });
});
