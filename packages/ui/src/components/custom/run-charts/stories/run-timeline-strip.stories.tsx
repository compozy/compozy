import type { Meta, StoryObj } from "@storybook/react-vite";

import { RunTimelineStrip } from "../run-timeline-strip";

const START = new Date(2026, 11, 9, 13, 16).getTime();
const at = (minute: number) => START + minute * 60_000;

const meta: Meta<typeof RunTimelineStrip> = {
  title: "components/custom/run-charts/RunTimelineStrip",
  component: RunTimelineStrip,
  parameters: { layout: "padded" },
  args: {
    color: "group-2",
    range: { from: at(0), to: at(180) },
    spans: [
      { id: "a", state: "work", from: at(10), to: at(70), label: "First live view" },
      { id: "b", state: "wait", from: at(70), to: at(100), label: "Waited for a review" },
      { id: "c", state: "attention", from: at(100), to: at(112), label: "Asked you" },
      { id: "d", state: "work", from: at(112), to: null, label: "Fixing the blur" },
    ],
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Live: Story = { args: { live: true } };

export const Labels: Story = { args: { showLabels: true, className: "h-7", position: at(90) } };
