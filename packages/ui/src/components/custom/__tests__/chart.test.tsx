import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { Chart } from "../chart/chart";

describe("Chart", () => {
  it("Should preserve the inspected point and caller labels when the language changes", () => {
    const original = getLocalePreference();
    try {
      setLocalePreference("en");
      const { container } = render(
        <Chart
          ariaLabel="Tokens per day"
          kind="area"
          labels={["Jul 16", "Jul 17"]}
          series={[{ label: "Tokens", values: [12_000, 48_000] }]}
        />
      );
      const plot = screen.getByRole("group", { name: /Tokens per day/ });
      fireEvent.keyDown(plot, { key: "End" });
      const tooltip = () => container.querySelector('[data-slot="chart-tooltip"]');
      expect(tooltip()).toHaveTextContent("48,000");
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(screen.getByRole("group", { name: /Tokens per day.*consultar os pontos/ })).toBe(plot);
      expect(tooltip()).toHaveTextContent("Jul 17");
      expect(tooltip()).toHaveTextContent("48.000");
    } finally {
      act(() => {
        setLocalePreference(original);
      });
    }
  });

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

  it.each(["stacked", "area", "sparkline"] as const)(
    "Should announce only the point under inspection in a %s chart",
    kind => {
      render(
        <Chart
          ariaLabel="Requests"
          kind={kind}
          labels={["Monday", "Tuesday"]}
          series={[{ label: "Requests", values: [12, 48] }]}
        />
      );
      const plot = screen.getByRole("group", { name: /Requests/ });
      const region = plot.querySelector('[aria-live="polite"]');
      expect(region).toBeEmptyDOMElement();
      expect(screen.queryByRole("status", { hidden: true })).not.toBeInTheDocument();

      fireEvent.pointerMove(plot, { clientX: 0, pointerType: "mouse" });
      expect(screen.getByRole("status")).toBe(region);
      expect(screen.getByRole("status")).toHaveTextContent("12");
      expect(screen.getByRole("status")).toHaveAttribute("aria-live", "polite");
      fireEvent.pointerLeave(plot, { pointerType: "mouse" });
      expect(screen.queryByRole("status", { hidden: true })).not.toBeInTheDocument();

      expect(region).toBeEmptyDOMElement();
      plot.focus();
      fireEvent.keyDown(plot, { key: "End" });
      expect(screen.getByRole("status")).toBe(region);
      expect(screen.getByRole("status")).toHaveTextContent("48");
      expect(screen.getByRole("status")).toHaveAttribute("aria-live", "polite");
      fireEvent.blur(plot);
      expect(region).toBeEmptyDOMElement();
      expect(screen.queryByRole("status", { hidden: true })).not.toBeInTheDocument();
    }
  );

  it.each(["line", "bar"] as const)("Should name the limit beside the plot of a %s chart", kind => {
    const { container } = render(
      <Chart
        ariaLabel="Spend per day"
        kind={kind}
        labels={["Monday", "Tuesday"]}
        limit={{ value: 600, label: "Daily cap" }}
        series={[{ label: "Spend", values: [420, 640] }]}
      />
    );

    const names = container.querySelector('[data-slot="chart-end-labels"]');
    expect(names).toHaveTextContent(/^Daily cap$/);
    expect(container.querySelector('[data-slot="chart-limit"]')).toBeEmptyDOMElement();
  });

  it("Should keep the names beside the plot apart when their lines meet at the bottom", () => {
    const { container } = render(
      <Chart
        ariaLabel="Requests per day"
        kind="line"
        labels={["Monday", "Tuesday"]}
        limit={{ value: 3, label: "Quota" }}
        series={[{ label: "Requests", values: [100, 1], previous: [80, 2] }]}
      />
    );

    const names = container.querySelectorAll<HTMLElement>('[data-slot="chart-end-labels"] > span');
    const tops = Array.from(names, name => Number.parseFloat(name.style.top)).sort((a, b) => a - b);
    expect(tops).toHaveLength(3);
    // One 14 px line of text in the default plot height of 152 px.
    const line = (14 / 152) * 100;
    const gaps = tops.slice(1).map((top, index) => top - (tops[index] ?? 0));
    expect(Math.min(...gaps)).toBeGreaterThanOrEqual(line);
    expect(Math.max(...tops)).toBeLessThanOrEqual(100);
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
      const region = group.querySelector('[aria-live="polite"]');
      expect(region).toBeEmptyDOMElement();
      expect(screen.queryByRole("status")).not.toBeInTheDocument();
      group.focus();
      fireEvent.keyDown(group, { key: "ArrowLeft" });
      const tooltip = screen.getByRole("status");
      expect(tooltip).toBe(region);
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
      expect(region).toBeEmptyDOMElement();
      expect(screen.queryByRole("status")).not.toBeInTheDocument();
      expect(observers.size).toBe(0);
      fireEvent.keyDown(group, { key: "ArrowRight" });
      expect(observers.size).toBe(3);
      unmount();
      expect(observers.size).toBe(0);
    });
  });
});
