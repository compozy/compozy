import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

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

  describe("keyboard heatmap inspection", () => {
    afterEach(() => {
      vi.restoreAllMocks();
      vi.unstubAllGlobals();
    });

    it("Should keep the same cell visible on resize and release its measurements on close and unmount", () => {
      const observers = new Map<Element, () => void>();
      vi.stubGlobal(
        "ResizeObserver",
        class {
          private readonly targets = new Set<Element>();
          private readonly notify: () => void;
          constructor(notify: () => void) {
            this.notify = notify;
          }
          observe(target: Element) {
            this.targets.add(target);
            observers.set(target, this.notify);
          }
          disconnect() {
            for (const target of this.targets) observers.delete(target);
            this.targets.clear();
          }
        }
      );

      const label = "integration-worker-europe-west-production-003";
      const { unmount } = render(
        <Chart
          ariaLabel="Requests by worker"
          kind="heatmap"
          labels={["Monday", "Tuesday"]}
          series={[{ label, values: [25, 17] }]}
        />
      );
      const group = screen.getByRole("group", { name: /Requests by worker/ });
      group.focus();
      fireEvent.keyDown(group, { key: "ArrowLeft" });
      const tooltip = screen.getByRole("status");
      const root = group.closest<HTMLElement>('[data-slot="chart"]')!;
      const plot = tooltip.parentElement!;
      const bounds = vi
        .spyOn(root, "getBoundingClientRect")
        .mockReturnValue(new DOMRect(0, 0, 300, 60));
      const matrix = vi
        .spyOn(plot, "getBoundingClientRect")
        .mockReturnValue(new DOMRect(100, 0, 200, 20));
      const width = vi.spyOn(tooltip, "offsetWidth", "get").mockReturnValue(192);
      fireEvent.keyDown(group, { key: "ArrowLeft" });
      expect(tooltip).toHaveTextContent(label);
      expect(tooltip).toHaveTextContent("Monday");
      // The first column is centered one quarter of the way across the matrix.
      // The tooltip starts 14 px after the cell and must end 4 px inside the chart.
      const rightEdge = () => {
        const rect = plot.getBoundingClientRect();
        const shift = Number.parseFloat(tooltip.style.getPropertyValue("--chart-tip-nudge"));
        return rect.left + rect.width / 4 + 14 + shift + tooltip.offsetWidth;
      };
      expect(rightEdge()).toBe(296);
      bounds.mockReturnValue(new DOMRect(0, 0, 260, 60));
      observers.get(root)?.();
      expect(rightEdge()).toBe(256);
      matrix.mockReturnValue(new DOMRect(100, 0, 160, 20));
      observers.get(plot)?.();
      expect(rightEdge()).toBe(256);
      width.mockReturnValue(168);
      observers.get(tooltip)?.();
      expect(rightEdge()).toBe(256);
      expect(group).toHaveFocus();
      expect(tooltip).toHaveTextContent("Monday");

      fireEvent.keyDown(group, { key: "Escape" });
      expect(screen.queryByRole("status")).not.toBeInTheDocument();
      expect(observers.size).toBe(0);
      fireEvent.keyDown(group, { key: "ArrowRight" });
      expect(observers.size).toBe(3);
      unmount();
      expect(observers.size).toBe(0);
    });
  });
});
