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
});
