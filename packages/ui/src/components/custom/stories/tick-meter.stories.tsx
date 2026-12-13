import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, within } from "storybook/test";

import { HelpTip } from "../help-tip";
import { TickMeter, type TickMeterSegment } from "../tick-meter";

const SEGMENTS: readonly TickMeterSegment[] = [
  { id: "build", label: "Building", value: 940_000, formatted: "940k", secondary: "$11.20" },
  { id: "review", label: "Reviewing", value: 140_000, formatted: "140k", secondary: "$1.70" },
  { id: "lead", label: "Coordinating", value: 60_000, formatted: "60k", secondary: "$0.90" },
];

const MANY_SEGMENTS: readonly TickMeterSegment[] = Array.from({ length: 9 }, (_, index) => ({
  id: `role-${index}`,
  label: `Role ${index + 1} with a long name`,
  value: 40_000 + index * 15_000,
  formatted: `${40 + index * 15}k`,
}));

const meta: Meta<typeof TickMeter> = {
  title: "components/custom/TickMeter",
  component: TickMeter,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "Proportional tick strip with a breakdown below it. Every used part gets at least one tick. An optional limit draws a line, warns near it, and marks ticks past it. Hover or focus a part to isolate it. Click to pin it. With `complete={false}` the meter shows the total as partial and draws no bar.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="w-[480px] bg-background p-4">
        <Story />
      </div>
    ),
  ],
  args: {
    title: "Usage",
    headerAccessory: <HelpTip label="About usage">Tokens each role used during this run.</HelpTip>,
    segments: SEGMENTS,
    totalLabel: "1.14M",
    summaryNote: "$13.80",
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Totals: Story = {};

export const WithLimit: Story = {
  args: { limit: 2_000_000, limitLabel: "2M" },
};

export const NearLimit: Story = {
  args: { limit: 1_350_000, limitLabel: "1.35M", live: true },
};

export const LimitReached: Story = {
  args: { limit: 1_000_000, limitLabel: "1M" },
};

export const Partial: Story = {
  args: { complete: false, missingSources: ["Reviewer two"] },
};

export const ManyParts: Story = {
  args: { segments: MANY_SEGMENTS, totalLabel: "900k", ticks: 96 },
};

export const Empty: Story = {
  args: { segments: [], totalLabel: "0", summaryNote: undefined },
};

export const PinPart: Story = {
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const part = canvas.getByText("Reviewing").closest("button");
    await expect(part).not.toBeNull();
    await userEvent.click(part!);
    await expect(part).toHaveAttribute("aria-pressed", "true");
  },
};
