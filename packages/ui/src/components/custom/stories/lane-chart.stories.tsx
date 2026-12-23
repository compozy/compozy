import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import { expect, userEvent, within } from "storybook/test";

import { Button } from "../../button";
import { RotateCcw } from "../../../icons";
import { AgentAvatar } from "../agent-avatar";
import {
  LaneChart,
  type LaneChartArc,
  type LaneChartLane,
  type LaneChartMark,
  type LaneChartMilestone,
  type LaneChartSpan,
} from "../lane-chart";

const at = (minute: number) => new Date(Date.UTC(2026, 11, 9, 13, minute)).toISOString();

const LANES: readonly LaneChartLane[] = [
  { id: "plan", title: "Planner", subtitle: "Lead" },
  { id: "api", title: "API worker" },
  { id: "web", title: "Web worker" },
  { id: "qa", title: "QA runner", subtitle: "Helper" },
];

const SPANS: readonly LaneChartSpan[] = [
  { id: "p1", lane: "plan", from: at(0), to: at(6), tone: "done", label: "Split work" },
  { id: "p2", lane: "plan", from: at(6), to: at(14), tone: "waiting", label: "Waiting on API" },
  { id: "a1", lane: "api", from: at(2), to: at(12), tone: "done", label: "Schema change" },
  { id: "a2", lane: "api", from: at(48), to: at(58), tone: "running", label: "Handlers" },
  { id: "w1", lane: "web", from: at(3), to: at(9), tone: "attention", label: "Needs approval" },
  { id: "w2", lane: "web", from: at(50), to: at(60), tone: "running", label: "Table view" },
  { id: "q1", lane: "qa", from: at(9), to: at(13), tone: "failed", label: "Smoke failed" },
];

const MARKS: readonly LaneChartMark[] = [
  { id: "m1", lane: "plan", at: at(4), label: "Plan posted" },
  { id: "m2", lane: "web", at: at(8), label: "Approval asked", tone: "attention" },
  { id: "m3", lane: "qa", at: at(13), label: "Smoke report", tone: "failed" },
];

const ARCS: readonly LaneChartArc[] = [
  { id: "h1", fromLane: "plan", toLane: "api", at: at(2), label: "Started API work" },
  { id: "h2", fromLane: "plan", toLane: "web", at: at(3) },
  { id: "r1", fromLane: "qa", toLane: "web", at: at(13), kind: "return", label: "Smoke failed" },
];

const MILESTONES: readonly LaneChartMilestone[] = [
  { id: "c1", lane: "api", at: at(12), label: "Landed schema", code: "e12f94b" },
];

const LEGEND = [
  { tone: "running" as const, label: "Running" },
  { tone: "waiting" as const, label: "Waiting" },
  { tone: "attention" as const, label: "Needs you" },
  { tone: "failed" as const, label: "Failed" },
];

const meta: Meta<typeof LaneChart> = {
  title: "components/custom/LaneChart",
  component: LaneChart,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "Horizontal lanes over one time axis: toned spans, point marks and a playhead. Long idle stretches collapse into fixed `//` gaps. Click a span or mark for its detail line. With `onCursorChange`, a scrubber moves the playhead and hides what comes after it.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="w-[560px] bg-background p-4">
        <Story />
      </div>
    ),
  ],
  args: { lanes: LANES, spans: SPANS, marks: MARKS, range: { from: at(0), to: at(60) } },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const CollapsedIdleGap: Story = {
  args: { legend: LEGEND, axisCaption: "3 marks" },
};

export const WithLeadingIdentity: Story = {
  args: {
    lanes: LANES.map(lane => ({
      ...lane,
      leading: (
        <AgentAvatar
          appearance={{ avatar: "generated", seed: lane.title }}
          label={lane.title}
          quietIdle
          size={22}
        />
      ),
    })),
  },
  parameters: {
    docs: {
      description: {
        story: "Below 22rem of chart width, only the `leading` slot labels each lane.",
      },
    },
  },
};

export const Scrubber: Story = {
  tags: ["play-fn"],
  render: args => {
    const [cursor, setCursor] = useState(0.2);
    return (
      <LaneChart
        {...args}
        cursor={cursor}
        legend={LEGEND}
        onCursorChange={setCursor}
        scrubberLabel="Replay cursor"
        scrubberLeading={
          <Button
            aria-label="Reset replay to start"
            onClick={() => setCursor(0)}
            size="icon-xs"
            type="button"
            variant="quiet"
          >
            <RotateCcw aria-hidden="true" className="size-3" />
          </Button>
        }
      />
    );
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.queryByRole("button", { name: "Web worker: Table view" })).toBeNull();
    canvas.getByLabelText("Replay cursor").focus();
    await userEvent.keyboard("{End}");
    await expect(canvas.getByRole("button", { name: "Web worker: Table view" })).toBeVisible();
  },
};

export const HandoffsAndReturns: Story = {
  tags: ["play-fn"],
  args: { arcs: ARCS, milestones: MILESTONES, legend: LEGEND },
  parameters: {
    docs: {
      description: {
        story:
          "Arcs link lanes at one moment. Returns draw dashed. Milestones render as neutral marks with their short code. Click an arc handle for its detail.",
      },
    },
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole("button", { name: /^Smoke failed: QA runner to Web/ }));
    await expect(canvas.getByRole("status")).toHaveTextContent("QA runner to Web worker");
  },
};

const LIVE_LANES: readonly LaneChartLane[] = [
  { id: "lead", title: "Conductor" },
  { id: "s1", title: "Export job schema and SQLite migration", shortTitle: "Export job schema" },
  { id: "s2", title: "Streaming CSV and Parquet writer", shortTitle: "Streaming CSV" },
  { id: "s3", title: "Audit ledger event emitter", shortTitle: "Audit ledger event" },
  { id: "s4", title: "Async export queue runner", shortTitle: "Async export queue" },
];

const LIVE_SPANS: readonly LaneChartSpan[] = [
  {
    id: "l1",
    lane: "lead",
    from: at(0),
    to: at(60),
    tone: "running",
    open: true,
    label: "Orchestrating",
  },
  { id: "l2", lane: "s1", from: at(1), to: at(20), tone: "done" },
  { id: "l3", lane: "s2", from: at(2), to: at(26), tone: "done" },
  { id: "l4", lane: "s3", from: at(3), to: at(30), tone: "attention" },
  { id: "l5", lane: "s4", from: at(40), to: at(40), tone: "running", open: true },
];

const LIVE_ARCS: readonly LaneChartArc[] = [
  { id: "d1", fromLane: "lead", toLane: "s1", at: at(1), label: "Dispatched" },
  { id: "d2", fromLane: "lead", toLane: "s2", at: at(2), label: "Dispatched" },
  { id: "d3", fromLane: "lead", toLane: "s3", at: at(3), label: "Dispatched" },
  { id: "d4", fromLane: "lead", toLane: "s4", at: at(40), label: "Dispatched" },
  { id: "b1", fromLane: "lead", toLane: "s4", at: at(50), kind: "return" },
];

export const LiveWorkAndShortNames: Story = {
  tags: ["play-fn"],
  args: {
    lanes: LIVE_LANES,
    spans: LIVE_SPANS,
    marks: [],
    arcs: LIVE_ARCS,
    legend: [
      { tone: "running", label: "Active" },
      { tone: "done", label: "Done" },
      { tone: "attention", label: "Needs you" },
    ],
  },
  parameters: {
    docs: {
      description: {
        story:
          "Open spans run to the playhead with the working glyph. Lanes show their short name, and the full name shows in the tooltip. Close dispatches from one lane join one connector with a count.",
      },
    },
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(
      canvas.getByRole("button", { name: "Async export queue, Async export queue runner" })
    ).toBeVisible();
    await expect(
      canvas.getByRole("button", { name: /^Dispatched: Conductor to Export job schema, / })
    ).toHaveTextContent("3");
  },
};

export const LanesThatOpen: Story = {
  render: args => {
    const [open, setOpen] = useState<ReadonlySet<string>>(new Set());
    const [selected, setSelected] = useState<string | null>(null);
    return (
      <LaneChart
        {...args}
        onSelectSpan={setSelected}
        onToggleLane={id =>
          setOpen(previous => {
            const next = new Set(previous);
            if (!next.delete(id)) next.add(id);
            return next;
          })
        }
        openLanes={open}
        selectedSpanId={selected}
      />
    );
  },
  args: {
    wideLabels: true,
    stackNarrow: true,
    playhead: false,
    decorativeArcs: true,
    marks: [],
    lanes: [
      { id: "plan", title: "Planner" },
      { id: "build", title: "Builder", summary: "2 attempts, 1 failed" },
      { id: "first", title: "First try", parent: "build" },
      { id: "second", title: "Second try", parent: "build" },
    ],
    spans: [
      { id: "p", lane: "plan", from: at(0), to: at(6), tone: "done", label: "Split work" },
      { id: "f", lane: "first", from: at(6), to: at(14), tone: "failed", label: "Failed" },
      { id: "s", lane: "second", from: at(48), to: at(48), tone: "waiting", endUnknown: true },
    ],
    arcs: [
      { id: "h", fromLane: "plan", toLane: "first", at: at(6), line: "solid" },
      { id: "l", toLane: "second", at: at(48), line: "dotted", label: "No record" },
    ],
    folds: [{ id: "g", from: at(15), to: at(47), label: "32m with no recorded work" }],
  },
  parameters: {
    docs: {
      description: {
        story:
          "A parent lane holds the bars of its children until it opens. The caller folds the stretches and names them, owns the selection, and draws a missing source as a loose end. Below 30rem each label sits above its track.",
      },
    },
  },
};

export const Empty: Story = {
  args: { lanes: [], spans: [], marks: [], axisCaption: "No lanes yet" },
};
