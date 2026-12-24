import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";

import { RunCurve, type RunCurveProps } from "../run-curve";

const MINUTE = 60_000;
const START = Date.UTC(2026, 11, 23, 13, 16);
const at = (minute: number) => START + minute * MINUTE;

const COUNTS = [0, 4, 4, 4, 2, 0, 1, 1, 3, 4, 4, 4, 4, 4, 5, 6, 5, 6, 4, 5, 4, 3, 3, 4, 4, 3, 3];

function Slider(args: RunCurveProps) {
  const [held, setHeld] = useState(args.position);
  const [preview, setPreview] = useState<number | null>(null);
  return (
    <RunCurve
      {...args}
      onLive={() => setHeld(null)}
      onPreview={setPreview}
      onSeek={setHeld}
      position={preview ?? held}
    />
  );
}

const meta: Meta<typeof RunCurve> = {
  title: "components/custom/run-charts/RunCurve",
  component: RunCurve,
  parameters: { layout: "padded" },
  args: {
    counts: COUNTS,
    label: "Members working over time",
    live: true,
    onLive: () => undefined,
    onSeek: () => undefined,
    position: null,
    range: { from: START, to: at(194) },
    valueText: "Now, 3 members working",
  },
  render: args => <Slider {...args} />,
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Live: Story = {};

export const PastMoment: Story = {
  args: { position: at(111), valueText: "15:07, 6 members working" },
};

export const Compact: Story = { args: { compact: true } };

export const Empty: Story = { args: { counts: [], valueText: "Now, 0 members working" } };
