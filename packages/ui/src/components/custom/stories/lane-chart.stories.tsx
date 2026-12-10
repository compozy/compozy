import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import { expect, userEvent, within } from "storybook/test";

import { Button } from "../../button";
import { RotateCcw } from "../../../icons";
import { AgentAvatar } from "../agent-avatar";
import {
  LaneChart,
  type LaneChartLane,
  type LaneChartMark,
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
