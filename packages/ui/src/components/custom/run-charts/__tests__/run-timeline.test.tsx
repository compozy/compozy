import { fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { RunCurve } from "../run-curve";
import { RunMonitor } from "../run-monitor";
import { RunTimeline, type RunTimelineLane, type RunTimelineSpan } from "../run-timeline";
import { buildTimelineLayout } from "../run-timeline-model";
import { RunTimelineStrip, type RunTimelineStripSpan } from "../run-timeline-strip";
import { TimeSplit } from "../time-split";
import { WaitsMap, type WaitsMapNode } from "../waits-map";
import { buildWaitsLayout, measureWaits } from "../waits-map-model";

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

describe("RunTimelineStrip", () => {
  const periods: readonly RunTimelineStripSpan[] = [
    { id: "before", state: "work", from: at(-30), to: at(-10), label: "Earlier run" },
    { id: "done", state: "work", from: at(0), to: at(30), label: "First version" },
    { id: "open", state: "wait", from: at(40), to: null },
  ];

  it("Should tell each period inside the range, and use the state when it has no label", () => {
    render(
      <RunTimelineStrip color="group-2" label="Work of s1-stream" range={RANGE} spans={periods} />
    );

    const strip = within(screen.getByRole("img", { name: "Work of s1-stream" }));
    expect(strip.getByTitle("First version, 13:00 to 13:30")).toBeInTheDocument();
    expect(strip.getByTitle("Waiting, since 13:40")).toBeInTheDocument();
    expect(strip.queryByTitle(/Earlier run/)).not.toBeInTheDocument();
  });

  it("Should be decoration without a label", () => {
    render(<RunTimelineStrip color="group-2" range={RANGE} spans={periods} />);

    expect(screen.queryByRole("img")).not.toBeInTheDocument();
  });
});

describe("RunMonitor", () => {
  it("Should tell the state, the line and the length and result of each step", () => {
    render(
      <RunMonitor
        elapsed={65 * 60_000}
        line="Fixing the check"
        state="work"
        stateLabel="Working"
        steps={[
          { id: "1", label: "First version", length: 30 * 60_000, state: "done" },
          { id: "2", label: "Check", length: 12_000, state: "failed" },
          { id: "3", label: "Repair", length: 5 * 60_000, state: "open" },
        ]}
        title="What s1-stream does now"
      />
    );

    const card = within(screen.getByRole("region", { name: "What s1-stream does now" }));
    for (const text of ["Working", "Fixing the check", "1 h 5 min"]) {
      expect(card.getByText(text)).toBeInTheDocument();
    }
    const steps = within(card.getByRole("list", { name: "Steps" })).getAllByRole("listitem");
    expect(steps.map(step => step.textContent)).toEqual([
      "First version, 30 min",
      "Check, failed, 12 s",
      "Repair, 5 min",
    ]);
  });
});

describe("TimeSplit", () => {
  const partsOf = (work: number, wait: number) => [
    { id: "work", label: "Work", value: work * 60_000, color: "brand" as const },
    { id: "wait", label: "Waiting", value: wait * 60_000, color: "neutral" as const },
  ];

  it("Should tell the total and the time and share of each part, and move with the arrow keys", async () => {
    const user = userEvent.setup();
    render(<TimeSplit parts={partsOf(90, 30)} title="Where the time went" />);

    const list = within(screen.getByRole("list", { name: "Where the time went: 2 h" }));
    const work = list.getByRole("listitem", { name: "Work: 1 h 30 min, 75%" });
    const wait = list.getByRole("listitem", { name: "Waiting: 30 min, 25%" });

    await user.tab();
    expect(work).toHaveFocus();
    await user.keyboard("{ArrowRight}");
    expect(wait).toHaveFocus();
  });

  it("Should say that a run without time has none", () => {
    render(<TimeSplit parts={partsOf(0, 0)} title="Where the time went" />);

    expect(screen.getByText("No time yet")).toBeInTheDocument();
  });
});

describe("WaitsMap", () => {
  const nodes: readonly WaitsMapNode[] = ["api", "web", "docs", "review"].map(id => ({
    id,
    title: id,
    text: `Task of ${id}`,
  }));

  it("Should put a chain in order and tell the target of each wait", () => {
    const onSelect = vi.fn();
    render(
      <WaitsMap
        links={[
          { from: "web", to: "api" },
          { from: "docs", to: "web" },
        ]}
        nodes={nodes}
        onSelect={onSelect}
      />
    );

    const list = within(screen.getByRole("list", { name: "Who waits for whom" }));
    const [docs, web, api, ...others] = list.getAllByRole("listitem");
    expect(others).toEqual([]);
    expect(within(docs!).getByText("Waits for web")).toBeInTheDocument();
    expect(within(web!).getByText("Waits for api")).toBeInTheDocument();
    expect(within(api!).queryByText(/^Waits for/)).not.toBeInTheDocument();

    fireEvent.click(within(api!).getByRole("button", { name: /^api/ }));
    expect(onSelect).toHaveBeenCalledExactlyOnceWith("api");
  });

  it("Should mark the members of a loop, and not the one that waits for them", () => {
    render(
      <WaitsMap
        links={[
          { from: "web", to: "api" },
          { from: "api", to: "web" },
          { from: "docs", to: "web" },
        ]}
        nodes={nodes}
      />
    );

    const card = (name: RegExp) => screen.getByRole("button", { name });
    expect(card(/^web/)).toHaveAttribute("data-blocked", "true");
    expect(card(/^api/)).toHaveAttribute("data-blocked", "true");
    expect(card(/^docs/)).not.toHaveAttribute("data-blocked");
  });

  it.each([
    { name: "short names", long: false, width: 487, stacked: false, cardHeight: 76 },
    { name: "a long name in wide cards", long: true, width: 772, stacked: false, cardHeight: 96 },
    { name: "a long name in narrow cards", long: true, width: 487, stacked: true, cardHeight: 76 },
    {
      name: "a long name in a narrow panel",
      long: true,
      width: 287,
      stacked: true,
      cardHeight: 96,
    },
  ])("Should make room for the full name with $name", ({ long, width, stacked, cardHeight }) => {
    const titles = [
      "s6-home",
      "s5-window",
      long ? "s4-media-journal-moving-pictures" : "s1-stream",
    ];
    const layout = buildWaitsLayout(
      titles.map(title => ({ id: title, title, text: "Task" })),
      [
        { from: titles[0]!, to: titles[1]! },
        { from: titles[1]!, to: titles[2]! },
      ]
    );

    expect(measureWaits(layout, width)).toMatchObject({ stacked, cardHeight });
  });

  it("Should show nothing when nobody waits", () => {
    const { container } = render(<WaitsMap links={[]} nodes={nodes} />);

    expect(container).toBeEmptyDOMElement();
  });
});
