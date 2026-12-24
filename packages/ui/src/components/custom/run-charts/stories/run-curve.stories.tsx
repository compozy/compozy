import type { Meta, StoryObj } from "@storybook/react-vite";

import { RunCurve } from "../run-curve";

const START = new Date(2026, 11, 9, 13, 16).getTime();
const COUNTS = [0, 1, 2, 4, 6, 7, 7, 6, 5, 6, 8, 9, 9, 8, 6, 5, 5, 4, 6, 7, 6];

const meta: Meta<typeof RunCurve> = {
  title: "components/custom/run-charts/RunCurve",
  component: RunCurve,
  parameters: { layout: "padded" },
  args: {
    counts: COUNTS,
    label: "Members working over time",
    live: true,
    position: null,
    range: { from: START, to: START + 194 * 60_000 },
    valueText: "Now",
    onSeek: () => undefined,
    onLive: () => undefined,
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Live: Story = {};

export const HeldMoment: Story = {
  args: { compact: true, position: START + 111 * 60_000, valueText: "15:07, 6 members working" },
};
