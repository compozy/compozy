import { fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { RunCurve } from "../run-curve";
import { RunTimeline, type RunTimelineLane, type RunTimelineSpan } from "../run-timeline";
import { buildTimelineLayout } from "../run-timeline-model";

const START = new Date(2026, 11, 9, 13, 0).getTime();
const at = (minute: number) => START + minute * 60_000;
const RANGE = { from: at(0), to: at(120) };

const LANES: readonly RunTimelineLane[] = [
  { id: "build", title: "s1-stream", color: "group-2" },
  { id: "review", title: "review-fable", color: "group-3" },
];

const TURNS: readonly RunTimelineSpan[] = [
  { id: "t1", lane: "build", state: "work", from: at(0), to: at(30), label: "First version" },
  { id: "t2", lane: "build", state: "work", from: at(40), to: at(80), label: "Second version" },
  { id: "t3", lane: "review", state: "work", from: at(45), to: at(60), label: "Check" },
];

describe("RunTimeline", () => {
  it("Should put two overlapping turns of one lane in two rows (UT-040)", () => {
    const overlap: RunTimelineSpan = {
      id: "t4",
      lane: "build",
      state: "work",
      from: at(20),
      to: at(50),
    };
    const layout = buildTimelineLayout(LANES, [...TURNS, overlap], [], RANGE);
    const baseOf = (id: string) => layout.spans.find(item => item.span.id === id)?.base;

    expect(layout.lanes.map(({ lane, row, rows }) => [lane.id, row, rows])).toEqual([
      ["build", 0, 2],
      ["review", 2, 1],
    ]);
    expect(baseOf("t4")).not.toBe(baseOf("t1"));
    expect(baseOf("t2")).toBe(baseOf("t1"));
  });

  it("Should show the empty state for a run without turns (UT-040)", () => {
    render(<RunTimeline lanes={LANES} range={RANGE} spans={[]} title="Who worked when" />);

    expect(screen.getByText("Nothing happened yet.")).toBeInTheDocument();
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });

  it("Should move between turns with the arrow keys and select one with Enter (UT-041)", async () => {
    const user = userEvent.setup();
    const onSelectSpan = vi.fn();
    render(
      <RunTimeline
        lanes={LANES}
        onSelectSpan={onSelectSpan}
        range={RANGE}
        spans={TURNS}
        title="Who worked when"
      />
    );
    const plot = screen.getByRole("list", { name: /^Who worked when/ });
    const turn = (name: RegExp) => within(plot).getByRole("button", { name });

    await user.tab();
    const first = turn(/First version/);
    expect(first).toHaveFocus();
    expect(first).toHaveAccessibleName("s1-stream, Working, First version, from 13:00 for 30 min");

    await user.keyboard("{ArrowRight}");
    expect(turn(/Second version/)).toHaveFocus();
    await user.keyboard("{ArrowDown}");
    expect(turn(/review-fable/)).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(onSelectSpan).toHaveBeenCalledExactlyOnceWith("t3");
  });
});

describe("RunCurve", () => {
  function renderCurve(position: number | null) {
    const onSeek = vi.fn();
    const onLive = vi.fn();
    const onOuterKey = vi.fn();
    render(
      <div onKeyDown={onOuterKey} role="presentation">
        <RunCurve
          counts={[0, 2, 1]}
          label="Members at work"
          onLive={onLive}
          onSeek={onSeek}
          position={position}
          range={RANGE}
          valueText="14:00, 2 members at work"
        />
      </div>
    );
    const slider = screen.getByRole("slider", { name: "Members at work" });
    return { slider, onSeek, onLive, onOuterKey };
  }

  it("Should move the moment with the keys and stay inside the range", () => {
    const { slider, onSeek } = renderCurve(at(60));

    expect(slider).toHaveAttribute("aria-valuetext", "14:00, 2 members at work");
    for (const key of ["ArrowLeft", "ArrowRight", "Home", "End"]) {
      fireEvent.keyDown(slider, { key });
    }
    expect(onSeek.mock.calls.flat()).toEqual([at(57), at(63), at(0), at(120)]);
  });

  it("Should not pass the newest moment", () => {
    const { slider, onSeek } = renderCurve(null);

    fireEvent.keyDown(slider, { key: "ArrowRight" });
    expect(onSeek).toHaveBeenCalledExactlyOnceWith(at(120));
  });

  it("Should go back to the newest moment with Escape and close nothing around it", () => {
    const { slider, onLive, onOuterKey } = renderCurve(at(60));

    fireEvent.keyDown(slider, { key: "Escape" });
    expect(onLive).toHaveBeenCalledOnce();
    expect(onOuterKey).not.toHaveBeenCalled();
  });

  it("Should leave Escape to the view around it when it holds no moment", () => {
    const { slider, onLive, onOuterKey } = renderCurve(null);

    fireEvent.keyDown(slider, { key: "Escape" });
    expect(onLive).not.toHaveBeenCalled();
    expect(onOuterKey).toHaveBeenCalledOnce();
  });
});
