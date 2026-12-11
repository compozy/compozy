import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { TickMeter, type TickMeterSegment } from "../tick-meter";
import {
  computeTickAllocation,
  formatSharePercent,
  resolveSegmentTone,
  type TickSlot,
} from "../tick-meter-math";

const SEGMENTS: readonly TickMeterSegment[] = [
  { id: "build", label: "Building", value: 600, formatted: "600" },
  { id: "review", label: "Reviewing", value: 300, formatted: "300" },
  { id: "lead", label: "Coordinating", value: 100, formatted: "100" },
];

function ticksOf(slots: readonly TickSlot[], segmentId: string | null): number {
  return slots.filter(slot => slot.segmentId === segmentId).length;
}

describe("computeTickAllocation", () => {
  it("Should split every tick by share when there is no limit", () => {
    const result = computeTickAllocation(SEGMENTS, 20, null, 0.8, false);

    expect(result.slots).toHaveLength(20);
    expect(ticksOf(result.slots, "build")).toBe(12);
    expect(ticksOf(result.slots, "review")).toBe(6);
    expect(ticksOf(result.slots, "lead")).toBe(2);
    expect(result.usedTotal).toBe(1000);
    expect(result.ratio).toBeNull();
    expect(result.state).toBe("ok");
    expect(result.limitTickIndex).toBeNull();
  });

  it("Should fill ticks up to the share of the limit and leave the rest empty", () => {
    const result = computeTickAllocation(SEGMENTS, 20, 2000, 0.8, false);

    expect(ticksOf(result.slots, null)).toBe(10);
    expect(ticksOf(result.slots, "build")).toBe(6);
    expect(result.ratio).toBe(0.5);
    expect(result.state).toBe("ok");
    expect(result.limitTickIndex).toBe(20);
  });

  it("Should warn near the limit and mark ticks past it", () => {
    expect(computeTickAllocation(SEGMENTS, 20, 1200, 0.8, false).state).toBe("warn");

    const over = computeTickAllocation(SEGMENTS, 20, 800, 0.8, false);
    expect(over.state).toBe("limit");
    expect(over.limitTickIndex).toBe(16);
    expect(over.slots.filter(slot => slot.overLimit)).toHaveLength(4);
    expect(over.slots.slice(0, 16).every(slot => !slot.overLimit)).toBe(true);
  });

  it("Should give every positive part at least one tick and ignore invalid values", () => {
    const result = computeTickAllocation(
      [
        { id: "big", label: "Big", value: 1_000_000 },
        { id: "tiny", label: "Tiny", value: 1 },
        { id: "bad", label: "Bad", value: Number.NaN },
        { id: "neg", label: "Negative", value: -5 },
      ],
      12,
      null,
      0.8,
      false
    );

    expect(ticksOf(result.slots, "tiny")).toBe(1);
    expect(ticksOf(result.slots, "big")).toBe(11);
    expect(ticksOf(result.slots, "bad")).toBe(0);
    expect(ticksOf(result.slots, "neg")).toBe(0);
  });

  it("Should clamp the tick count and mark the live edge on the last used tick", () => {
    expect(computeTickAllocation(SEGMENTS, 5, null, 0.8, false).slots).toHaveLength(12);
    expect(computeTickAllocation(SEGMENTS, 500, null, 0.8, false).slots).toHaveLength(120);

    const live = computeTickAllocation(SEGMENTS, 20, 2000, 0.8, true);
    expect(live.slots.findIndex(slot => slot.isLiveEdge)).toBe(9);
    expect(live.slots.filter(slot => slot.isLiveEdge)).toHaveLength(1);
  });

  it("Should return only empty ticks when nothing was used", () => {
    const result = computeTickAllocation([], 12, 100, 0.8, true);

    expect(ticksOf(result.slots, null)).toBe(12);
    expect(result.slots.some(slot => slot.isLiveEdge)).toBe(false);
    expect(result.state).toBe("ok");
  });
});

describe("tick meter format helpers", () => {
  it("Should format shares as whole percents with a floor marker", () => {
    expect(formatSharePercent(0, 100)).toBe("0%");
    expect(formatSharePercent(5, 0)).toBe("0%");
    expect(formatSharePercent(1, 1000)).toBe("<1%");
    expect(formatSharePercent(333, 1000)).toBe("33%");
  });

  it("Should pick an explicit tone or fall back to the default order", () => {
    expect(resolveSegmentTone({ id: "a", label: "A", value: 1, tone: "attention" }, 0)).toBe(
      "attention"
    );
    expect(resolveSegmentTone({ id: "a", label: "A", value: 1 }, 0)).toBe("strong");
    expect(resolveSegmentTone({ id: "a", label: "A", value: 1 }, 1)).toBe("mid");
    expect(resolveSegmentTone({ id: "a", label: "A", value: 1 }, 9)).toBe("soft");
  });
});

describe("TickMeter", () => {
  it("Should show the total, the limit share and one row per used part", () => {
    const { container } = render(
      <TickMeter
        limit={2000}
        limitLabel="2,000"
        segments={[...SEGMENTS, { id: "idle", label: "Idle", value: 0 }]}
        title="Usage"
        totalLabel="1,000"
      />
    );

    const region = screen.getByRole("region", { name: "Usage breakdown" });
    expect(region).toHaveTextContent("1,000");
    expect(region).toHaveTextContent("of 2,000");
    expect(region).toHaveTextContent("(50%)");
    expect(container.querySelector("meter")).toHaveAttribute("value", "1000");

    const parts = screen.getByRole("list", { name: "Usage breakdown parts" });
    expect(within(parts).getAllByRole("listitem")).toHaveLength(3);
    expect(within(parts).queryByText("Idle")).not.toBeInTheDocument();
  });

  it("Should say when the limit is reached", () => {
    render(<TickMeter limit={800} segments={SEGMENTS} totalLabel="1,000" />);

    expect(screen.getByText("Limit reached")).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Usage breakdown" })).toHaveAttribute(
      "data-state",
      "limit"
    );
  });

  it("Should show a partial total without a bar when a source did not report", () => {
    render(
      <TickMeter
        complete={false}
        missingSources={["Reviewer"]}
        segments={SEGMENTS}
        totalLabel="1,000"
      />
    );

    expect(screen.getByRole("region", { name: "Usage breakdown" })).toHaveAttribute(
      "data-state",
      "partial"
    );
    expect(screen.getByRole("button", { name: "partial" })).toBeInTheDocument();
    expect(screen.queryByRole("list")).not.toBeInTheDocument();
  });

  it("Should pin a part on click and release it on a second click", async () => {
    const user = userEvent.setup();
    render(<TickMeter segments={SEGMENTS} totalLabel="1,000" />);

    const building = screen.getByText("Building").closest("button");
    expect(building).not.toBeNull();
    expect(building).toHaveAttribute("aria-pressed", "false");

    await user.click(building!);
    expect(building).toHaveAttribute("aria-pressed", "true");

    await user.click(building!);
    expect(building).toHaveAttribute("aria-pressed", "false");
  });

  it("Should ignore a pinned part that a live update removed", async () => {
    const user = userEvent.setup();
    const { container, rerender } = render(<TickMeter segments={SEGMENTS} totalLabel="1,000" />);

    await user.click(screen.getByText("Coordinating").closest("button")!);
    expect(container.querySelectorAll("[data-muted]").length).toBeGreaterThan(0);

    rerender(<TickMeter segments={SEGMENTS.slice(0, 2)} totalLabel="900" />);
    expect(container.querySelectorAll("[data-muted]")).toHaveLength(0);
    for (const button of screen.getAllByRole("button")) {
      expect(button).toHaveAttribute("aria-pressed", "false");
    }
  });
});
