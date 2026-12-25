import type { Meta, StoryObj } from "@storybook/react-vite";

import { TimeSplit } from "../time-split";

const HOUR = 3_600_000;

const meta: Meta<typeof TimeSplit> = {
  title: "components/custom/run-charts/TimeSplit",
  component: TimeSplit,
  parameters: { layout: "padded" },
  args: {
    title: "Time of all members",
    parts: [
      { id: "work", label: "Working", value: 12.4 * HOUR, color: "brand" },
      { id: "wait", label: "Waiting for a member", value: 5.2 * HOUR, color: "neutral" },
      { id: "attention", label: "Waiting for you", value: 1.1 * HOUR, color: "attention" },
      { id: "failed", label: "Stopped", value: 0.05 * HOUR, color: "danger" },
    ],
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const LongLabels: Story = {};

export const Legend: Story = {
  args: {
    live: true,
    parts: [
      { id: "work", label: "Working", value: 12.4 * HOUR, color: "brand" },
      { id: "wait", label: "Waiting", value: 5.2 * HOUR, color: "neutral" },
      { id: "attention", label: "Needs you", value: 1.1 * HOUR, color: "attention" },
    ],
  },
};

export const Narrow: Story = {
  decorators: [
    Story => (
      <div className="w-80">
        <Story />
      </div>
    ),
  ],
};

export const Empty: Story = { args: { parts: [] } };
