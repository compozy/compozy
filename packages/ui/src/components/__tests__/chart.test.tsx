import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { Chart } from "../chart";
import { chartScale, chartY } from "../../lib/chart-scale";

describe("Chart", () => {
  it("Should normalize a shared scale across series", () => {
    expect(
      chartScale([
        { name: "a", values: [-2, 4] },
        { name: "b", values: [1, 8] },
      ])
    ).toEqual({
      min: -2,
      max: 8,
    });
    expect(chartScale([])).toEqual({ min: 0, max: 1 });
  });

  it("Should place the minimum at the plot floor and the maximum at the top", () => {
    const scale = { min: 0, max: 10 };
    expect(chartY(0, scale)).toBe(34);
    expect(chartY(10, scale)).toBe(4);
  });

  it("Should render bars for every series point with an accessible summary", () => {
    render(
      <Chart
        categories={["Mon", "Tue"]}
        data-testid="chart"
        kind="bar"
        series={[{ name: "Spend", values: [2, 5] }]}
        valueLabel="Daily spend"
      />
    );
    const chart = screen.getByTestId("chart");
    expect(chart.querySelectorAll("rect")).toHaveLength(2);
    expect(screen.getByRole("img")).toHaveAccessibleName(/Daily spend/);
    expect(screen.getByText("Mon")).toBeInTheDocument();
    expect(screen.getByText("Spend")).toBeInTheDocument();
  });

  it("Should render a polyline per line series", () => {
    render(<Chart kind="line" series={[{ name: "Load", values: [1, 3, 2] }]} />);
    expect(document.querySelectorAll("polyline")).toHaveLength(1);
  });
});
