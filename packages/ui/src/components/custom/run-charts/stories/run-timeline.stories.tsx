import type { Meta, StoryObj } from "@storybook/react-vite";
import { useEffect, useState } from "react";

import {
  RunTimeline,
  type RunTimelineEdge,
  type RunTimelineLane,
  type RunTimelineSpan,
} from "../run-timeline";

const START = new Date(2026, 11, 9, 13, 16).getTime();
const at = (minute: number) => START + minute * 60_000;
const RANGE = { from: at(0), to: at(180) };

const mark = (name: string) => (
  <span className="grid size-5.5 place-items-center rounded-pill bg-elevated text-micro font-medium text-fg-2">
    {name.slice(0, 1).toUpperCase()}
  </span>
);

const LANES: readonly RunTimelineLane[] = [
  { id: "lead", title: "Lead", color: "brand", mark: mark("Lead") },
  { id: "research", title: "Research", color: "group-1", mark: mark("Research") },
  { id: "stream", title: "s1-stream", color: "group-2", mark: mark("stream") },
  { id: "window", title: "s5-window-with-a-long-name", color: "group-2", mark: mark("window") },
  { id: "review", title: "Review", color: "group-3", mark: mark("Review"), canOpen: false },
];

const SPANS: readonly RunTimelineSpan[] = [
  { id: "l1", lane: "lead", state: "work", from: at(0), to: at(12), label: "Planned the work" },
  { id: "l2", lane: "lead", state: "wait", from: at(12), to: at(70) },
  { id: "l3", lane: "lead", state: "work", from: at(70), to: at(82), label: "Read the reports" },
  { id: "r1", lane: "research", state: "work", from: at(12), to: at(58), label: "Read two apps" },
  { id: "s1", lane: "stream", state: "work", from: at(20), to: at(93), label: "First live view" },
  { id: "s2", lane: "stream", state: "failed", from: at(93), to: at(101), label: "Check failed" },
  { id: "s3", lane: "stream", state: "work", from: at(124), to: null, label: "Fixing the blur" },
  { id: "s4", lane: "stream", state: "work", from: at(60), to: at(112), label: "Helper process" },
  { id: "w1", lane: "window", state: "work", from: at(22), to: at(90), label: "Window parts" },
  { id: "w2", lane: "window", state: "wait", from: at(90), to: at(135), label: "Needs the size" },
  { id: "w3", lane: "window", state: "attention", from: at(135), to: null, label: "Asked you" },
  { id: "v1", lane: "review", state: "work", from: at(96), to: at(121), label: "Checked the view" },
];

const EDGES: readonly RunTimelineEdge[] = [
  { id: "e1", source: "lead", target: "research", at: at(12), label: "Read these two apps" },
  { id: "e2", source: "research", target: "lead", at: at(58), label: "The report is ready" },
  { id: "e3", source: "stream", target: "review", at: at(95) },
  { id: "e4", source: "review", target: "stream", at: at(121), label: "The text is soft" },
];

const meta: Meta<typeof RunTimeline> = {
  title: "components/custom/run-charts/RunTimeline",
  component: RunTimeline,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "Lanes on one clock. The arrow keys move between periods and messages, Enter selects one. `position` is the clock: later items are hidden and an open period ends there.",
      },
    },
  },
  args: {
    title: "Who worked when",
    summary: "3 h 0 min",
    lanes: LANES,
    spans: SPANS,
    edges: EDGES,
    range: RANGE,
    onOpenLane: () => {},
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Live: Story = { args: { position: RANGE.to, live: true } };

export const Past: Story = { args: { position: at(98), selectedId: "s1" } };

export const WithoutClock: Story = {};

export const Empty: Story = { args: { spans: [], edges: [] } };

export const Narrow: Story = {
  ...Live,
  decorators: [
    Story => (
      <div className="w-80">
        <Story />
      </div>
    ),
  ],
};

function Replay() {
  const [minute, setMinute] = useState(0);
  useEffect(() => {
    let frame = requestAnimationFrame(function step() {
      setMinute(value => (value >= 180 ? 0 : value + 0.25));
      frame = requestAnimationFrame(step);
    });
    return () => cancelAnimationFrame(frame);
  }, []);
  return (
    <RunTimeline
      edges={EDGES}
      lanes={LANES}
      position={at(minute)}
      range={RANGE}
      spans={SPANS}
      title="Who worked when"
    />
  );
}

export const Playing: Story = { render: () => <Replay />, tags: ["!test"] };
