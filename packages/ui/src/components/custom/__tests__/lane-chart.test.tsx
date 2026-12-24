import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import {
  LaneChart,
  type LaneChartArc,
  type LaneChartLane,
  type LaneChartMark,
  type LaneChartSpan,
} from "../lane-chart";
import { spacedLaneAxisTicks } from "../lane-chart-axis";

const at = (minute: number) => new Date(Date.UTC(2026, 11, 9, 12, minute)).toISOString();

const LANES: readonly LaneChartLane[] = [
  { id: "build", title: "Build" },
  { id: "review", title: "Review", subtitle: "Second pass" },
];

const SPANS: readonly LaneChartSpan[] = [
  { id: "s1", lane: "build", from: at(0), to: at(10), tone: "done", label: "Compile" },
  { id: "s2", lane: "review", from: at(5), to: at(12), tone: "attention", label: "Approval" },
  { id: "s3", lane: "build", from: at(50), to: at(60), tone: "running", label: "Package" },
];

const MARKS: readonly LaneChartMark[] = [
  { id: "m1", lane: "review", at: at(11), label: "Comment posted" },
];

const RANGE = { from: at(0), to: at(60) };

const ARCS: readonly LaneChartArc[] = [
  { id: "a1", fromLane: "build", toLane: "review", at: at(5), label: "Ready for review" },
  { id: "a2", fromLane: "review", toLane: "build", at: at(12), kind: "return" },
  {
    id: "a3",
    fromLane: "review",
    toLane: "build",
    at: at(55),
    label: "Late return",
    kind: "return",
  },
  { id: "a4", fromLane: "build", toLane: "nowhere", at: at(6), label: "Lost" },
];

describe("LaneChart", () => {
  it("Should draw each lane with its spans and marks up to the cursor", () => {
    render(<LaneChart lanes={LANES} marks={MARKS} range={RANGE} spans={SPANS} />);

    expect(screen.getAllByRole("listitem")).toHaveLength(2);
    expect(screen.getByRole("button", { name: "Build: Compile" })).toHaveAttribute(
      "data-tone",
      "done"
    );
    expect(screen.getByRole("button", { name: "Build: Package" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Comment posted" })).toBeInTheDocument();
  });

  it("Should hide spans and marks that start after the cursor", () => {
    render(<LaneChart cursor={0.15} lanes={LANES} marks={MARKS} range={RANGE} spans={SPANS} />);

    expect(screen.getByRole("button", { name: "Build: Compile" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Review: Approval" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Build: Package" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Comment posted" })).not.toBeInTheDocument();
  });

  // The idle stretch between minute 12 and minute 50 is longer than twice the median activity
  // and than 22% of the range, so it collapses into one fixed gap.
  it("Should collapse a long idle stretch into one gap per lane", () => {
    const { container } = render(<LaneChart lanes={LANES} range={RANGE} spans={SPANS} />);

    expect(container.querySelectorAll('[data-slot="lane-chart-break"]')).toHaveLength(2);
  });

  it("Should open the detail of a span on click and close it again", async () => {
    const user = userEvent.setup();
    render(<LaneChart lanes={LANES} range={RANGE} spans={SPANS} />);

    const span = screen.getByRole("button", { name: "Review: Approval" });
    await user.click(span);
    expect(span).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("status")).toHaveTextContent("Review · Approval");

    await user.click(screen.getByRole("button", { name: "Close detail" }));
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
    expect(span).toHaveAttribute("aria-pressed", "false");
  });

  it("Should render the scrubber only with a cursor handler and report a fraction", async () => {
    const onCursorChange = vi.fn();
    const user = userEvent.setup();
    const { rerender } = render(<LaneChart lanes={LANES} range={RANGE} spans={SPANS} />);
    expect(screen.queryByLabelText("Replay cursor")).not.toBeInTheDocument();

    rerender(
      <LaneChart
        cursor={0.5}
        lanes={LANES}
        onCursorChange={onCursorChange}
        range={RANGE}
        scrubberLabel="Replay cursor"
        spans={SPANS}
      />
    );
    const scrubber = screen.getByLabelText("Replay cursor");
    await act(async () => scrubber.focus());
    await user.keyboard("{End}");
    expect(onCursorChange).toHaveBeenLastCalledWith(1);
  });

  it("Should show the legend items it is given", () => {
    render(
      <LaneChart
        lanes={LANES}
        legend={[
          { tone: "running", label: "Running" },
          { tone: "failed", label: "Failed" },
        ]}
        range={RANGE}
        spans={SPANS}
      />
    );

    expect(screen.getByText("Running")).toBeInTheDocument();
    expect(screen.getByText("Failed")).toBeInTheDocument();
  });

  it("Should draw cross-lane arcs up to the cursor and skip unknown lanes", () => {
    render(<LaneChart arcs={ARCS} cursor={0.5} lanes={LANES} range={RANGE} spans={SPANS} />);

    expect(
      screen.getByRole("button", { name: /^Ready for review: Build to Review at / })
    ).toHaveAttribute("data-arc-kind", "handoff");
    expect(screen.getByRole("button", { name: /^Sent back: Review to Build at / })).toHaveAttribute(
      "data-arc-kind",
      "return"
    );
    expect(screen.queryByRole("button", { name: /^Late return/ })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^Lost/ })).not.toBeInTheDocument();
  });

  it("Should open the detail of an arc on click", async () => {
    const user = userEvent.setup();
    render(<LaneChart arcs={ARCS} lanes={LANES} range={RANGE} spans={SPANS} />);

    const arc = screen.getByRole("button", { name: /^Sent back: Review to Build at / });
    await user.click(arc);

    expect(arc).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("status")).toHaveTextContent("Review to Build · Sent back");
  });

  it("Should show a lane's short name with its full name in the label's accessible name", () => {
    render(
      <LaneChart
        lanes={[{ id: "queue", title: "Async export queue runner", shortTitle: "Queue" }]}
        range={RANGE}
        spans={[]}
      />
    );

    expect(
      screen.getByRole("button", { name: "Queue, Async export queue runner" })
    ).toHaveTextContent("Queue");
  });

  it("Should draw an open span to the playhead with the working glyph even without an end", () => {
    render(
      <LaneChart
        lanes={LANES}
        range={RANGE}
        spans={[
          ...SPANS,
          {
            id: "live",
            lane: "review",
            from: at(40),
            to: at(40),
            tone: "running",
            open: true,
            label: "Live",
          },
          { id: "point", lane: "build", from: at(41), to: at(41), tone: "done", label: "Point" },
        ]}
      />
    );

    const live = screen.getByRole("button", { name: "Review: Live" });
    expect(live).toHaveAttribute("data-open", "true");
    expect(live.querySelector("svg")).toBeInTheDocument();
    // A closed span with no length still draws nothing.
    expect(screen.queryByRole("button", { name: "Build: Point" })).not.toBeInTheDocument();
  });

  it("Should give Active, Done and Needs you distinct legend swatches", () => {
    const { container } = render(
      <LaneChart
        lanes={LANES}
        legend={[
          { tone: "running", label: "Active" },
          { tone: "done", label: "Done" },
          { tone: "attention", label: "Needs you" },
        ]}
        range={RANGE}
        spans={SPANS}
      />
    );

    const swatches = [
      ...container.querySelectorAll<HTMLElement>('[data-slot="lane-chart-legend-swatch"]'),
    ];
    expect(swatches.map(swatch => swatch.dataset.tone)).toEqual(["running", "done", "attention"]);
    expect(new Set(swatches.map(swatch => swatch.className)).size).toBe(3);
  });

  it("Should join close handoffs from one lane into one connector with a count", () => {
    const lanes: LaneChartLane[] = [
      { id: "lead", title: "Lead" },
      { id: "a", title: "Alpha" },
      { id: "b", title: "Beta" },
      { id: "c", title: "Gamma" },
    ];
    const { container } = render(
      <LaneChart
        arcs={[
          { id: "d1", fromLane: "lead", toLane: "a", at: at(1), label: "Dispatched" },
          { id: "d2", fromLane: "lead", toLane: "b", at: at(2), label: "Dispatched" },
          { id: "d3", fromLane: "lead", toLane: "c", at: at(3), label: "Dispatched" },
          { id: "d4", fromLane: "lead", toLane: "c", at: at(40), label: "Dispatched" },
        ]}
        lanes={lanes}
        range={RANGE}
        // One span over the whole range, so no idle gap collapses and the axis stays linear.
        spans={[{ id: "w", lane: "lead", from: at(0), to: at(60), tone: "done" }]}
      />
    );

    const burst = screen.getByRole("button", {
      name: /^Dispatched: Lead to Alpha, Beta, Gamma at /,
    });
    expect(burst).toHaveAttribute("data-arc-count", "3");
    expect(
      screen.getByRole("button", { name: /^Dispatched: Lead to Gamma at / })
    ).not.toHaveAttribute("data-arc-count");
    expect(container.querySelectorAll('[data-slot="lane-chart-arcs"] path')).toHaveLength(2);
  });

  it("Should space long ticks by their place when a fold took one of them", () => {
    const ticks = [0, 0.5, 0.75, 1].map(frac => ({
      id: `t${frac}`,
      at: frac,
      label: "24 Dec, 16:19",
      point: { frac, breaks: 0 },
    }));

    expect([...spacedLaneAxisTicks(ticks, 0.35)].sort()).toEqual(["t0", "t0.5", "t1"]);
    expect([...spacedLaneAxisTicks(ticks, 0.18)].sort()).toEqual(["t0", "t0.5", "t0.75", "t1"]);
    expect(spacedLaneAxisTicks([], 0.35).size).toBe(0);
  });

  it("Should show milestones as marks with their short code", () => {
    render(
      <LaneChart
        lanes={LANES}
        milestones={[{ id: "ms1", lane: "build", at: at(11), label: "Landed", code: "e12f94b" }]}
        range={RANGE}
        spans={SPANS}
      />
    );

    expect(screen.getByRole("button", { name: "Landed (e12f94b)" })).toBeInTheDocument();
  });

  const OPENING: readonly LaneChartLane[] = [
    { id: "team", title: "Team", summary: "2 attempts" },
    { id: "first", title: "First try", parent: "team" },
    { id: "second", title: "Second try", parent: "team" },
  ];
  const TRIES: readonly LaneChartSpan[] = [
    { id: "t1", lane: "first", from: at(0), to: at(10), tone: "failed", label: "One" },
    { id: "t2", lane: "second", from: at(20), to: at(30), tone: "done", label: "Two" },
  ];

  it("Should draw the bars of a closed lane on it and hand them to its children when open", async () => {
    const user = userEvent.setup();
    const toggle = vi.fn();
    const { rerender } = render(
      <LaneChart lanes={OPENING} onToggleLane={toggle} range={RANGE} spans={TRIES} />
    );

    expect(screen.getAllByRole("listitem")).toHaveLength(1);
    expect(screen.getByRole("button", { name: "Team: One" })).toBeInTheDocument();
    const label = screen.getByRole("button", { name: "Team", expanded: false });
    await user.click(label);
    expect(toggle).toHaveBeenCalledWith("team");

    rerender(
      <LaneChart lanes={OPENING} openLanes={new Set(["team"])} range={RANGE} spans={TRIES} />
    );

    expect(screen.getAllByRole("listitem")).toHaveLength(3);
    expect(screen.getByRole("button", { name: "First try: One" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Team: One" })).not.toBeInTheDocument();
  });

  it("Should draw a bar with an unknown end as an open stub", () => {
    const spans: LaneChartSpan[] = [
      { id: "u", lane: "build", from: at(5), to: at(5), tone: "waiting", endUnknown: true },
    ];
    render(<LaneChart lanes={LANES} range={RANGE} spans={spans} />);

    const bar = screen.getByRole("button", { name: /^Build:/ });
    expect(bar).toHaveAttribute("data-end-unknown", "true");
    expect(bar).not.toHaveAttribute("data-open");
    expect(bar.style.width).toBe("44px");
  });

  it("Should fold only what the caller folds, in the words of the caller", () => {
    const { container, rerender } = render(
      <LaneChart
        folds={[{ id: "f", from: at(20), to: at(40), label: "20m with nothing", uncertain: true }]}
        lanes={LANES}
        range={RANGE}
        spans={SPANS}
      />
    );

    expect(screen.getByText("20m with nothing")).toBeInTheDocument();
    expect(container.querySelectorAll('[data-slot="lane-chart-fold"]')).toHaveLength(2);
    expect(container.querySelector('[data-slot="lane-chart-break"]')).toBeNull();

    rerender(<LaneChart folds={[]} lanes={LANES} range={RANGE} spans={SPANS} />);

    expect(container.querySelector('[data-slot="lane-chart-fold"]')).toBeNull();
    expect(container.querySelector('[data-slot="lane-chart-break"]')).toBeNull();
  });

  it("Should draw arcs by line style, with a loose end for an arc without a source", () => {
    const { container } = render(
      <LaneChart
        arcs={[
          { id: "d", fromLane: "build", toLane: "review", at: at(5), line: "dotted" },
          { id: "l", toLane: "review", at: at(40), line: "dotted", label: "No record" },
        ]}
        decorativeArcs
        lanes={LANES}
        range={RANGE}
        spans={SPANS}
      />
    );

    expect(container.querySelector('[data-arc-group="d"]')).toHaveAttribute(
      "stroke-dasharray",
      "1 4"
    );
    expect(container.querySelector('[data-slot="lane-chart-arc-handle"]')).toBeNull();
    expect(container.querySelector('[data-slot="lane-chart-loose-end"]')).toHaveTextContent("?");
  });

  it("Should report a point to a caller that owns the selection", async () => {
    const user = userEvent.setup();
    const select = vi.fn();
    render(
      <LaneChart
        lanes={LANES}
        marks={[{ id: "point-1", lane: LANES[0].id, at: RANGE.from, label: "Result reached" }]}
        onSelectSpan={select}
        range={RANGE}
        spans={SPANS}
      />
    );

    await user.click(screen.getByRole("button", { name: "Result reached" }));

    expect(select).toHaveBeenCalledWith("point-1");
  });

  it("Should report the selection to a caller that owns it and open no detail", async () => {
    const user = userEvent.setup();
    const select = vi.fn();
    render(
      <LaneChart
        lanes={LANES}
        onSelectSpan={select}
        range={RANGE}
        selectedSpanId="s1"
        spans={SPANS}
      />
    );

    expect(screen.getByRole("button", { name: "Build: Compile" })).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    await user.click(screen.getByRole("button", { name: "Review: Approval" }));
    await user.click(screen.getByRole("button", { name: "Build: Compile" }));

    expect(select.mock.calls).toEqual([["s2"], [null]]);
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
  });
});
